# 共享浏览器接管：设计说明

> 2026-12-10　　状态：**第 1–2 步已实施**（browserd 动作 + API），前端待做
> 目的：解决"必须人工登录"的场景。当前靠 `http_identities` 按 Origin 预注入 cookie，遇到滑块、短信、扫码、多步 OAuth 就卡死。

---

## 一、现状

`browserd`（`cmd/browserd/main.go`）在独立容器里跑 Chromium：

- 容器 `network_mode: none`、`read_only`、`cap_drop: ALL`，只通过 unix socket 与 app 通信
- 动作只有四个：`snapshot` / `screenshot` / `click` / `fill`（外加 `wait`）
- 每 Run 一个会话，走 chromedp，流量经 per-session 监听器转给出口代理

问题不在浏览器本身，在**控制面只有 agent 一个用户**。人没有任何入口。

## 二、方案选择

| 方案 | 做法 | 代价 | 结论 |
| --- | --- | --- | --- |
| A. VNC / noVNC | 镜像加 Xvfb + x11vnc + websockify，UI 嵌 iframe | 镜像 +150MB，要处理 X 会话与容器生命周期，认证另做一套 | 重，且和现有 socket 架构并行 |
| B. CDP 直连 | 把 Chromium 的调试端口暴露给操作员本机 | 要让操作员能连到容器端口，与 `network_mode: none` 冲突 | 不做 |
| **C. 帧流 + 输入回放** | 复用现有 CDP：定时截图推给 UI，UI 把鼠标/键盘事件回放成 `Input.dispatch*` | 无新镜像，2–5 fps 足够登录用 | **选这个** |

选 C 的理由：登录、验证码、点授权按钮这些操作对帧率要求极低，但对**状态连续性**要求极高；C 直接复用同一个 page context，不新建会话，不复制 profile。

## 三、设计

### 3.1 browserd 新增三个动作

| 动作 | 请求 | 返回 | 说明 |
| --- | --- | --- | --- |
| `frame` | `{session, quality}` | `{jpeg_b64, width, height, url}` | 当前视口截图，JPEG q=60，缩放后 ≤ 1280 宽 |
| `input` | `{session, events:[{type,x,y,button,key,text}]}` | `{ok}` | 回放成 CDP `Input.dispatchMouseEvent` / `dispatchKeyEvent` / `insertText` |
| `navigate` | `{session, url}` | `{ok}` | 仅允许 Scope 内 URL，复用现有代理校验 |

`frame` 必须是**幂等只读**：不推进页面状态，不改 session 的 `lastUsed` 之外的任何东西。

### 3.2 会话归属与互斥

接管不是一个新会话，是**给现有 session 加锁**：

```go
// browserSession 增加
takeoverAt  time.Time   // 非零表示人工接管中
takeoverBy  string      // 操作员 user id
```

规则：
1. `takeover` 开始时写 `takeoverAt`，agent 的 `click` / `fill` **直接返回 `ErrLocked`**，不是排队；
2. 接管期间 worker 不阻塞——它该做的其他方向照常，只有这个 session 的工具调用会失败（返回明确原因，agent 可以换方向）；
3. 超过 15 分钟无输入自动释放（防止操作员忘记交还）；
4. 交还时记录一条 `browser.takeover` 事件，带操作员 id、时长、期间产生的 network events 数量。

### 3.3 认证与权限

- 只有 `admin` / `operator` 能接管；
- 复用现有 session cookie；`frame` / `input` 走与其它 API 相同的 CSRF 校验（POST）；
- `frame` 返回的图片**不进证据库**——它是操作员视图，不是 agent 观察。要留证据由 agent 自己 `screenshot`。

### 3.4 前端

工作台新增「浏览器」标签页（与执行流、双图画布、流量同级）。原来的右侧检查器在 v0.2 的前端重构中已被标签页取代，接管不能再挂在检查器上。

```
[接管]  → 帧流轮询（700ms）+ 点击透传 + 文本/回车/Tab + [交还]
```

实现要点（已落地在 `web/features/workbench/BrowserTakeoverView.tsx`）：
- 坐标按 `渲染宽度 : frame.width` 换算回 CSS 像素，图片缩放不影响点击位置；
- 文本走 `insertText`，回车与 Tab 走 `key` 事件，一次请求批量提交；
- 未接管时画面只读（点击不下发），避免误操作；
- 帧里 `taken_over=false` 表示接管已过期，前端自动退出接管态。

### 3.5 流量归属

接管期间人在浏览器里产生的请求，仍然经 per-session 监听器走出口代理——**自动进流量库**，不需要额外开关。这是相对 ARTEX「装浏览器扩展」的优势：我们的浏览器本来就在代理后面。

## 四、实施顺序与验证

| 步骤 | 内容 | 验证 |
| --- | --- | --- |
| 1 | browserd 加 `frame` / `input` / `takeover` / `release` | ✅ `go test ./cmd/browserd`（输入校验、接管状态、空闲回收跳过接管会话） |
| 2 | app 侧加 `/api/v1/tasks/{id}/browser:takeover` / `:frame` / `:input` / `:release` | ✅ `go test ./internal/browser`（客户端契约、错误透传、令牌转发） |
| 3 | 前端接管面板 | ✅ 工作台「浏览器」标签页（类型检查通过，生产构建待环境） |
| 4 | 超时释放 + 审计事件 | ⏳ 待做（超时逻辑已在 browserd，事件未落库） |

**验收标准**：目标站点需要短信验证码，操作员接管完成登录，交还后 agent 能继续访问登录后页面，且登录请求出现在流量库中。

## 五、风险

| 风险 | 影响 | 缓解 |
| --- | --- | --- |
| 操作员接管时 agent 并发操作同一页面 | 状态错乱 | ✅ 已实现：`run()` 检测到接管直接返回「浏览器正被人工接管中，请先交还」 |
| 帧流暴露敏感页面（含凭据） | 泄露给非授权者 | 仅 admin/operator；帧不落盘、不进证据 |
| 接管后会话超时 | agent 后续请求 401 | 交还时校验一次登录态，失败则记 fact 并提示重新接管 |
| Chromium 单会话被长时间占用 | 该 Run 卡住 | 15 分钟自动释放 + 事件告警 |

## 六、与二进制分析的关系

两者独立，可以并行。二进制分析（沙箱工具链 + `binary-analysis` 技能）本轮已完成；接管按上表四步推进，预计 2–3 天。
