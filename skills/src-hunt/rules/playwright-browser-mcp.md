# 浏览器工具 — 什么时候用、怎么用

适用于**每个会话**。天罚自带的浏览器由 `browserd`（Chromium + Playwright CLI）驱动，
流量经任务代理录制，人工接管与 Worker 共用同一个页面。

## 工具面

| 工具 | 作用 |
| --- | --- |
| `browser.navigate{url}` | 打开一个已授权 URL |
| `browser.snapshot` | 返回可访问性树 + `ref`（如 `e12`、`f1e57`） |
| `browser.click{target}` | target 填快照里的 ref |
| `browser.type{target,text}` | 同上，向输入框填文本 |
| `browser.press{key}` | 按键，如 `Enter`、`ArrowDown` |
| `browser.wait{target|text}` | 等元素可见或等文本出现 |
| `browser.screenshot` | 截图存 artifact，可绑到 finding |
| `browser.back` | 返回上一页 |
| `browser.run{url,actions[]}` | 同一后端的一次多动作通道（≤12 个），批量场景用 |
| `browser.exec{verb,args[]}` | 其余全部 Playwright CLI 命令，按 CLI 原样传参 |

## `browser.exec` 能干什么

固定工具只覆盖最高频的五六个动作，**表单类与检查类都走 exec**：

```
select  e42 "北京"           下拉框
check / uncheck  e18         复选框、单选框
upload  note.txt            上传（见下方「文件上传」三步）
hover / dblclick  e7         悬停、双击
drag  e1 e2                  拖拽
eval  document.cookie        读 JS 结果
cookie-list / cookie-get     看 Cookie
localstorage-list / get      看 localStorage
requests / request 3         看这次加载发了什么
response-body 3              取响应体
pdf / screenshot e9          存证
tab-new / tab-select / tab-list
resize 1280 800              改视口
dialog-accept / dialog-dismiss
state-save auth.json / state-load auth.json
```

### 文件上传是三步，不是一步

```
1. browser.upload{name:"shell.php", content_base64:"PD9waHA..."}
   → 文件落到浏览器容器的 /tmp/tianfa-browser/files/shell.php
2. browser.click{target:"e3"}            ← 点"选择文件"，必须先触发文件选择器
3. browser.exec{verb:"upload", args:["shell.php"]}
```

第 2 步漏了会报 `upload requires an open file chooser`——这是 Playwright 的要求，
不是我们的限制。上传后用 `browser.snapshot` 看页面上是否出现了文件名，作为成功判据。

**四个命令被禁用**：`open` / `attach` / `close` / `detach`——浏览器由运行时拉起（代理、录制、接管都挂在它上面），自行开或关会绕过这些。

## 强制顺序

1. **先 `browser.snapshot`，再 `browser.click/type`**，target 用快照里的 ref。
2. **不要猜 CSS 选择器。** ref 比选择器稳，而且页面改版后仍能对齐。
3. ref 与页面绑定：**页面变了（导航、弹窗、人工接管）旧 ref 立刻失效**，重新 snapshot 即可，
   不要拿旧 ref 重试。
4. 同一 URL 不要反复 `navigate`——会话保留当前页，重复导航会丢掉刚拿到的 ref。
5. 遇到带遮罩的弹窗（cookie 同意、欢迎横幅）先关掉，否则点击会被判「被其他元素遮挡」。

## 什么时候不要用浏览器

- 纯静态请求、已知接口、不需要 JS 渲染 → `http.exchange`（更快、更省、录制更干净）
- 只看响应头/状态码 → `traffic.get` 或 `http.read`
- 源码与字典 → `source.*` / `skill.kb_search`

浏览器的价值在四件事：JS 渲染后的 DOM、需要登录的页面、点击才发的请求、截图证据。

## 验证码与滑块

出现验证码、滑块、短信码时：

- 工具会返回 `needs_operator`，**该方向被挂起**（不烧预算、不自动重试）
- **不要重试同一动作**，也不要换选择器硬试——过不去就是过不去
- 等操作员接管并交还后方向自动恢复；恢复后**先重新 snapshot** 再继续

## 身份与凭据

**浏览器登录 ≠ HTTP 能用了。** 登录后必须导出：

```
1. 用 browser.* 在页面上完成登录（这是唯一合法的拿会话方式）
2. browser.session-export{name:"admin", token_key:"token"}
   → Cookie（含 HttpOnly）与 localStorage 令牌存成本任务的 HTTP 身份
3. http.exchange{url:..., auth_profile_id:"<上一步返回的 id>"}
```

`token_key` 只在令牌放在 localStorage 时给（如 Juice Shop 的 `token`），
它会变成 `Authorization: Bearer …`。

**不要手填 `Authorization` / `Cookie` 头**——会被拒，且理由就是让你走上面这条路。
反过来，带 `auth_profile_id` 打开浏览器时，身份里的 Cookie 会在导航前注入，
省掉重复登录。

## 失败时

| 报错 | 处理 |
| --- | --- |
| `浏览器正被人工接管中` | 该方向暂停，等交还，别重试 |
| `页面在快照之后被操作过` | 重新 snapshot 拿新 ref |
| `Ref ... not found in the current page snapshot` | 同上 |
| 浏览器服务不可用 | 报「浏览器不可用，已降级为 HTTP 面测试」，继续用 `http.exchange`，不要卡住整轮 |
