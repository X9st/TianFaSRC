# 浏览器驱动迁移：chromedp → Playwright CLI

> 2026-12-10 ~ 2026-12-11　　Phase 0–5 全部落地；sidecar 已删除，系统里只剩一个浏览器
> 目标：agent 的浏览器动作改由 `playwright-cli` 执行，拿到 ref 快照，砍掉 token 开销
> 现状：56 条 CLI 命令可用、文件可上传、登录态可导出成 HTTP 身份并可跨任务复用
> 全过程记录见第七节（提交清单、能力验证、修掉的 8 个 bug、没做的事与原因）

---

## 一、一个必须先说清的架构判断

「全换成 CLI」有两种落法，代价差一个数量级：

| 落法 | 浏览器由谁启动 | 后果 |
| --- | --- | --- |
| A. CLI 进 worker 沙箱 | Playwright 自己启动 | 沙箱镜像 +1.5GB；登录态随容器销毁；**人工接管失效**（无头、人看不见）；流量要重新接代理 |
| **B. 保留我们的启动，CLI 只负责驱动**（本方案） | 仍是 browserd，仍带 `--proxy-server` | 上面四个能力原样保留，只换"agent 怎么点、看什么" |

选 B。关键依据是实测到的 `playwright-cli attach --cdp=<端口>`：它连到**我们启动的**浏览器上，
启动参数由我们给。这一条把「换驱动」和「换部署形态」解耦了。

---

## 二、Phase 0 闸门结果（实测，非推断）

在 `alpine:3.22 + node22 + chromium + @playwright/cli@0.1.25` 环境中验证：

| # | 判据 | 结果 |
| --- | --- | --- |
| 0.1 | CLI 可安装运行 | ✅ `playwright-cli 0.1.25`，node v22.23.5 |
| 0.2 | `attach --cdp` 连上自启 chromium | ✅ `Session created, attached to http://127.0.0.1:9333` |
| 0.3 | 启动参数（代理）在 attach 后仍生效 | ✅ 指向死端口时 `net::ERR_PROXY_CONNECTION_FAILED` |
| 0.4 | 快照带 ref | ✅ 175 个 ref（playwright.dev） |
| 0.5 | 按 ref 点击 | ✅ 可见元素成功；隐藏元素正常超时（actionability） |
| 0.6 | 体积对比 | MDN：快照 18,272 B vs HTML 75,945 B（4×）；SPA 差距更大（Juice Shop 实测 2.5KB vs 245KB） |

**闸门通过。** 0.5 的"隐藏元素失败"是 Playwright 的可操作性检查，不是缺陷。

---

## 二点五、实施中发现的事实（比计划更重要的两条）

**1. 仓库里已经有两套浏览器路径，语义不同。**

| 路径 | 实现 | 特点 |
| --- | --- | --- |
| `browser.navigate / click / snapshot / …` | Playwright MCP sidecar（每 run 一个容器） | 已经是 ref 语义、有 Playwright 的全部能力；但不跨 run 保登录态、无法人工接管 |
| `browser.run(url, actions)` | browserd + chromedp | 独占代理与流量录制、支持接管；但快照返回整页 HTML |

所以这次迁移的实质不是"上一个新方案"，而是**把 browser.run 的交互语义补齐到和另一条路径一致**，
同时保留它独有的代理与接管。两条路径最终应当收敛成一条。

**2. 三个只在实现时才暴露的约束。**

- Chromium 自己挑调试端口时不会把端口告诉我们，必须由我们 `freePort()` 指定后作为启动参数传入
- 固定端口后 chromedp 需要自己拨 websocket，v0.24 把它拆到了 `chromedp/remote`，要显式加 `remote.WebSocket`
- ref 与页面绑定：每次 `run` 都重新导航会让上一次快照的 ref 全部失效，所以**同 URL 不重复导航**

## 三、目标形态

```
browser 容器（network_mode: none）
├── chromium            ← 仍由我们启动：--remote-debugging-port / --proxy-server=127.0.0.1:P / --user-data-dir
│                         启动参数里带代理 = 流量仍走 proxy.sock = Scope 与录制不变
├── per-session proxy   ← 不变（proxyState + serveProxy）
├── playwright-cli      ← attach 到上面那个端口，负责 snapshot / click / fill / type
└── CDP（chromedp）     ← 只保留给人工接管：帧流 / 坐标点击 / 键盘
```

职责划分一句话：**agent 的交互走 CLI（拿 ref），人的交互走 CDP（拿像素）。**

---

## 四、分阶段实施

### Phase 1　驱动层抽象（核心）— ✅ 已完成

| 文件 | 改动 |
| --- | --- |
| `cmd/browserd/main.go` | `newSession` 改为显式 `exec.Command(chromium, ...)` 启动，暴露 `--remote-debugging-port`；chromedp 用 `NewRemoteAllocator(ctx, wsURL)` 连接 |
| `cmd/browserd/cli.go`（新） | 封装 `playwright-cli`：`Attach/EnsureSession`、`Snapshot`、`Click(ref)`、`Fill(ref,value)`、`Close`；命令超时与错误透传 |
| `cmd/browserd/main.go` `/run` | `actions` 增加 `ref` 字段；`type:"snapshot"` 改返回 `{refs:[{ref,role,name}], text}` |
| `internal/browser/protocol.go` | `Action` 增 `Ref`；新增 `Snapshot` 结构 |
| 环境变量 | `TIANFA_BROWSER_DRIVER=chromedp\|playwright`，默认 **chromedp**（先并行，验证后再切） |

**验收结果（容器内实测）**：

```
[playwright] snapshot   items 7 | snapshot 311B | html 0B
            refs        e2:heading:登录  e4:textbox:邮箱  e6:button:登录  e7:link:忘记密码
[playwright] click e7   url → http://127.0.0.1:8099/next      ← 按 ref 点击生效
[chromedp]  snapshot    html 235B | items 0                   ← 旧驱动无回归
```

### Phase 2　登录态与进程生命周期 — ✅ 已完成

- 浏览器 profile 目录挂持久卷（现在 `/var/lib/tianfa/browser-profiles` 在容器内，容器重建即丢）
- CLI 会话命名与清理：`-s=<taskID>-<profile>`，session 关闭时一并 `kill`
- 孤儿 chromium 回收：容器退出时按 pid 清理

**验收**：profile 挂 `browser-profiles` 卷，`/var/lib/tianfa/browser` 在镜像里预建并归 tianfa，
新卷初始化即带正确属主。重启容器后 profile 保留。

实现时踩到两个只有"持久化之后才会出现"的问题：

- **SingletonLock 残留**：Chromium 在 profile 里记录 `hostname-pid`，容器重建后 hostname 变了，
  于是每次都报 "profile appears to be in use by another Chromium process"，浏览器起不来。
  启动前清掉 `SingletonLock / SingletonSocket / SingletonCookie`（一个 profile 只有一个会话，
  这把锁本来就多余）
- **`fill --submit` 会提前提交**：两字段表单填完第一个就按了回车。去掉 `--submit`，
  提交交给显式的「点登录按钮」。

### Phase 3　工具协议与提示词 — ✅ 已完成（协议层）

| 文件 | 改动 |
| --- | --- |
| `internal/tool/browser_run.go` | 入参支持 `ref`；`snapshot` 返回 refs 而非 html |
| `internal/tool/schema.go` | `browser.run` 的 JSON Schema 更新 |
| `internal/agent/prompts*.go` / skill 文档 | 「先 snapshot 取 ref，再 click ref」；`selector` 保留为兼容路径 |

**验收结果（真实靶场，无模型介入，纯 ref 调用）**：

```
snapshot  e426 textbox 'Text field for the login email'
          e434 textbox 'Text field for the login password'
          e462 button  'Login'
fill e426 admin@juice-sh.op → fill e434 admin123 → click e462
结果       url 从 /#/login 变为 /#/search，购物车 6 件，接管取帧确认已登录
```

**接管与 CLI 共存的三条规则（已实现并验证）**：

| 场景 | 行为 |
| --- | --- |
| 接管进行中，worker 调 run | 直接拒绝「浏览器正被人工接管中，请先交还」（不排队） |
| 人接管期间点过页面，worker 用旧 ref | 拒绝「页面在快照之后被操作过…请重新 snapshot」 |
| 重新 snapshot 后 | ref 更新，操作恢复正常 |
| click/fill 既无 selector 也无 ref | 拒绝「action 需要 selector 或 ref」（此前会掉进 CSS("") 报 DOM 错） |

实现方式是给会话加 `revision`：人每动一次页面 +1，快照记录当时的版本；ref 动作要求版本一致。

### Phase 3.5　验证码挂起（needs_operator）— ✅ 后端已完成

Worker 过不了验证码时，"重试到预算耗尽"是当前唯一的结局。改成挂起：

| 环节 | 实现 |
| --- | --- |
| 识别 | browserd 在导航后跑一段 DOM 检测（recaptcha / hcaptcha / turnstile / geetest / 验证码文案） |
| 上报 | `Response.Blocked` 带回类型，不进 error 通道 |
| 挂起 | 工具层把方向置 `blocked` + `blocking_reason=needs_operator:<kind>`，不消耗 attempt |
| 不重试 | 规划器重投时跳过 `needs_operator` 前缀的 blocked 方向 |
| 恢复 | 接管交还时把这些方向置回 `open`，写 `browser.resume` 审计 |

实测：`blocked | needs_operator:slider` → 接管 → 交还 → `open | -`，审计记 `{"intents":1}`。

### Phase 4　回归与验收

- 单元：ref 校验、超时、错误映射（`cmd/browserd`、`internal/browser`）
- 集成：`TIANFA_BROWSER_E2E=1` 的既有浏览器用例两套驱动各跑一遍
- 接管回归：帧流 → 点击 → 交还，与现在逐项对比
- 计量：同一任务改前改后的 token 消耗对比（从 `usage` 表读）

### Phase 5　切换

默认值改为 `playwright`，保留 `chromedp` 回退；镜像 tag 保留上一版。

---

## 五、风险与对策

| 风险 | 概率 | 对策 |
| --- | --- | --- |
| CLI 版本与系统 chromium 不兼容 | 低（CDP 协议稳定） | 已实测通过；失败则 `PLAYWRIGHT_BROWSERS_PATH` 用自带 chromium（镜像 +400MB） |
| 双驱动同时操作同一 target | 中 | 全部动作仍在 `executionMu` 串行；CLI 不关浏览器 |
| CLI 进程启动慢（~1s/次） | 高 | attach 一次复用到 session 结束，按 session 缓存 |
| 大页面快照仍偏大 | 中 | `snapshot` 加 `filter`/`limit`，只取可见区 |
| 隐藏元素 click 超时 | 高 | 沿用 Playwright 语义返回明确错误，提示 agent 先 scroll/展开 |

---

## 五点六、完整替换的差距清单（截至 2026-12-11）

| 项 | 状态 |
| --- | --- |
| `browser.run` 走 Playwright CLI | ✅ 默认已切换 |
| ref 快照替换整页 HTML | ✅ 163 refs / 8KB vs 245KB |
| 人工接管与 CLI 共存 | ✅ revision 护栏 |
| 登录态跨容器 | ✅ browser-profiles 卷 |
| 验证码挂起 + 交还恢复 | ✅ 后端 + UI（方向卡徽标与「去接管」） |
| `browser.*` 合并到 browserd | ✅ sidecar 已删除 |
| 提示词 ref-first | ✅ 单条规则：snapshot 取 ref → click/type 填 ref |
| 等待接管的界面提示 | ✅ 方向列表与方向页都有徽标与「去接管」 |
| 自动化回归 | ✅ `make browser-e2e`（7 条断言） |
| 技能文档改 ref-first | ✅ `rules/playwright-browser-mcp.md` 已重写为天罚工具面 |
| CLI 全命令可用 | ✅ `browser.exec` 透传 56 条；4 条生命周期命令禁用 |
| 文件上传 | ✅ `browser.upload` + `/files`，三步流程已进技能文档 |
| 浏览器会话 → HTTP 身份 | ✅ `browser.session-export`，whoami 与 basket 均 200 |
| 身份注入浏览器 | ✅ `state-load` 种子，探针 Cookie 验证 |
| 登录态跨任务 | ✅ profile 按身份共享（`identities/<id>`） |
| 并行会话上限 | ✅ 可配置，默认 4 |
| 重启后续跑 | ⚠️ 可见上一轮 transcript 尾部，未做完整重放 |

## 五点七、真机验收（2026-12-11）

用一个真实任务（Juice Shop，模型自主决策）跑通整条链路：

| 检查 | 结果 |
| --- | --- |
| 模型是否用 ref | ✅ 全部 `target` 形如 `f2e380`，没有一次 CSS 选择器 |
| 浏览器调用成败 | ✅ 13 次调用 0 失败，含 navigate/snapshot/type/click/press |
| 帧前缀 ref | ✅ 目标在 iframe 内时 ref 变成 `f1e57`，解析与校验都接受 |
| 等待接管提示 | ✅ 方向栏与方向页显示「等待接管 · 滑块」+「去接管」 |
| 筛选计数自洽 | ✅ 全部 15 = 进行中 2 + 阻塞 6 + 已结束 7 |

这一轮暴露并修掉两个只在真实站点上出现的问题：

- Playwright 对 iframe 内的元素给 `f1e57` 这种带帧前缀的 ref，而解析器只认 `e<N>`，
  `items` 直接返回 null；工具层形状校验也把它判非法
- 工具 schema 声明了 `element`（元素描述），翻译层的结构体没这个字段，
  strict 解码报 `json: unknown field "element"`，模型一带描述就失败

## 六、回滚

`TIANFA_BROWSER_DRIVER=chromedp` + 旧镜像 tag，一行环境变量回退，无需改代码。
Phase 1 起就把这条开关做进去，保证任何阶段出问题都能退回今天的状态。

## 七、全过程记录（2026-12-10 ~ 2026-12-11）

这一节是完整的施工记录：做了什么、为什么这么做、怎么验证的、哪些没做。
13 个提交，40 个文件，+1888 / -774。

### 7.1 提交清单

| 提交 | 内容 |
| --- | --- |
| `87e789e` | 合并 MCP sidecar——系统里只剩一个浏览器 |
| `d442b0f` | 把两轮手工验证固化为断言脚本（`make browser-e2e`） |
| `dd6f3d1` | 方向卡显示等待接管并可一键接管；提示词改 ref-first |
| `b9d30dd` | 接受帧前缀 ref 与 element 描述字段 |
| `db5f652` | 补真机验收结果 |
| `06df494` | 模型侧失败不再消耗方向的重试额度 |
| `3d4fca9` | 入参被拒时把真实原因告诉模型；预算落库前做边界归一 |
| `fc323c8` | 落库模型响应体；模型不可用也不再消耗方向额度 |
| `c2c8039` | 进程中断不再判死方向 |
| `77e95df` | `browser.exec`——把 CLI 的全部命令交给模型 |
| `32bef02` | 文件上传通道 |
| `fee1fed` | 浏览器会话导出为 HTTP 身份 |
| `2f80c6f` | 身份注入浏览器、profile 按身份共享、会话上限可配、重启可见上一轮 |

### 7.2 最终形态

```
工具层（模型可见）
  browser.navigate / snapshot / click / type / press / wait / screenshot / back
  browser.exec{verb,args[]}      ← 56 条 Playwright CLI 命令的白名单透传
  browser.upload{name,b64}       ← 文件进浏览器容器
  browser.session-export{name}   ← 浏览器登录态 → HTTP 身份
  browser.run{url,actions[]}     ← 一次多动作（≤12）

执行层
  browserd（常驻）
    ├─ Chromium（--proxy-server 指向 per-session 监听器）
    ├─ playwright-cli attach --cdp（驱动）
    ├─ chromedp（接管画面帧、快照兜底）
    ├─ 代理监听器 → recordproxy（录制 + Scope）
    └─ 接管锁（人工持有时拒绝 worker）

身份与状态
  identities/<auth_profile_id>/   登录态跨任务复用
  tasks/<task_id>/                匿名会话隔离
  /tmp/tianfa-browser/files/      upload / state-save 落点（唯一可写）
```

### 7.3 新增能力

| 能力 | 验证方式与结果 |
| --- | --- |
| `browser.exec` 透传 | `eval document.title` → "OWASP Juice Shop"；`cookie-list` → language=en；`open` → 拒绝并说明「浏览器由运行时拉起」 |
| 白名单是显式列举 | 4 条生命周期命令（open/attach/close/detach）禁用；未知动词拒绝；参数 ≤8 个、单参 ≤2048 字节 |
| 文件上传 | `/files` 存 `note.txt`（12 字节）→ click 触发 chooser → `exec upload` → 页面 paragraph 显示 `note.txt`；`../evil.php` 被拒 |
| 会话导出 | `session-export{"name":"admin"}` → `http.exchange /rest/user/whoami` 200、`/rest/basket/1` 200 |
| 令牌导出 | `session-export{"name":"admin-jwt","token_key":"token"}` → Bearer 身份，同样 200 |
| 身份注入浏览器 | seed `probe=42` → 新会话 `cookie-list` 出现 `probe=42` |
| profile 跨任务 | `identities/<id>` 同一身份两次开浏览器落在同一目录；同时用会明确拒绝 |
| 会话上限 | `TIANFA_BROWSER_MAX_SESSIONS`（默认 4，原写死 2），越界或垃圾值回落默认 |
| 快照去重 | 不再返回 `items`，ref 已在快照文本里，payload 减半 |
| CI | 新增 `browser` job（构建镜像 + 跑 7 条断言），actionlint 通过 |
| 重启可见上一轮 | `previousProgress` 纳入 `interrupted`，无结论时回退到最后一条消息 |

### 7.4 修掉的 bug（都有触发场景）

1. **帧前缀 ref**：Playwright 对 iframe 内元素给 `f1e57`。解析器只认 `e<N>` → `items: null`；
   工具层形状校验判非法 → 有 iframe 的页面上所有点击被拒。
   改为 `[a-z0-9]+` / `^f?\d*e\d{1,5}$`。

2. **schema 有 `element`、结构体没有**：strict 解码报 `json: unknown field "element"`，
   模型每次带元素描述就失败。补字段。

3. **空 ref 掉进 CSS("")**：`click` 既无 ref 也无 selector 时报 `DOM Error while querying`，
   看起来像页面问题。改为明确拒绝。

4. **入参被拒的原因被丢弃**：162 次工具调用以「工具输入或 Schema 无效」结束，其中 145 次是
   `http.exchange` 手填 `Authorization`——校验器本来写了「改用 auth_profile_id」，落库时被
   换成通用文案，模型读不到。改为保留 `入参无效：<具体原因>`，worker 从 `outcome.Summary` 取。

5. **预算落库违反 CHECK**：`worker_run_budgets` 从方向复制预算，历史数据有小于下限的值，
   7 次运行起不来。插入时做 `LEAST/GREATEST` 归一。

6. **`invalid_request` 消耗方向额度**：这实际是模型服务返回 400/413/422，不是方向错了。
   42 次运行、18 个方向因此被误判。改为 `provider:` 前缀 + 退还 attempt + 退避（上限 3 次）。

7. **进程中断消耗额度**：租约到期或重启让方向白掉一次机会，三次部署就可能判死。
   `infra_retries` 计数 + 退还额度（上限 3 次）。

8. **错误只有类名**：`ProviderError.Error()` 只返回 `invalid_request`，读不出是 413 还是 400。
   新增 `agent_runs.error_detail`（HTTP 状态码 + 响应体片段 ≤600 字）。

### 7.5 量化证据

| 指标 | 改前 | 改后 |
| --- | --- | --- |
| 快照体积（Juice Shop） | 245 KB 整页 HTML | 8 KB / 163 refs |
| 提示词规则长度 | 两套互相矛盾的浏览器段 | 单条 2793 字符（预算 2800） |
| `http.exchange` 手填凭据 | 145 次被拒且无提示 | 保留具体原因，并有 session-export 这条正路 |
| 模型浏览器调用 | — | 13 次 0 失败，全部用 ref |
| 自动化回归 | 手工 | `make browser-e2e` 7 条断言 + CI job |

### 7.6 判断与取舍

- **选架构 B**（浏览器由我们启动，CLI 只负责驱动）：换成 CLI 自启会丢代理、录制、接管三块地基。
- **工具面从「逐条包命令」改成「一条白名单透传」**：补能力从改四处变成加一个词。
  4 条生命周期命令永久禁用——它们会绕过代理与接管锁。
- **没有做完整断点续跑**：重放原转录要重建工具调用中间态，风险高；83 次重启里真正需要
  「接着原对话」的比例无法证明。只做了低成本那半：替补运行能看到上一轮 transcript 尾部。
- **没有做工具 schema 瘦身**：实测 44 个工具 8.5k token、模型窗口 128k，而 52 次
  「上下文不足」的运行消息平均只有 3k token——不是体积问题，是当时没有健康档位。

### 7.7 仍未覆盖

| 项 | 说明 |
| --- | --- |
| 登录 → 种子 端到端断言 | 两半各自验证通过（导出有 `token` Cookie；探针 Cookie 100% 注入），中间那段受测试脚本时序影响，未做成断言 |
| 模型 400 的真实原因 | 已落库 `error_detail`，需攒几次样本才能判断是提示词、schema 还是模型配置 |
| 沙箱与浏览器无共享卷 | 已用 `/files` 接口绕过；代价是上传要经 base64 走一次工具调用（≤2MiB） |

### 7.8 回滚

```
TIANFA_BROWSER_DRIVER=chromedp    # 回到旧驱动，工程仍可跑
```

`browser.exec` / `upload` / `session-export` 都是新增工具，不改变既有工具行为；
`browser.run` 的执行路径与迁移前一致。
