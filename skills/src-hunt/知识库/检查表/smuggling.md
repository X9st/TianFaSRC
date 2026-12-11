# 覆盖检查：HTTP Request Smuggling（阶段二按需加载）

> 仅在用户要求"做覆盖检查"且目标存在前后端架构（反向代理 / CDN / WAF / 负载均衡）时读取。阶段一不加载。
>
> **前置约束**：Smuggling 会污染其他用户的请求/缓存，生产环境须用时间延迟验证（非破坏性），危害利用须用户授权（SKILL.md 铁律 #5/#7）；测后须清理注入的缓存投毒（铁律 #6）。

## CL.TE（前端 Content-Length，后端 Transfer-Encoding）

- [ ] 构造 CL.TE payload：`Content-Length` + `Transfer-Encoding: chunked`（前端按 CL 截断，后端按 TE 处理）
- [ ] 时间延迟验证（非破坏性）：
  ```
  POST / HTTP/1.1
  Content-Length: 4
  Transfer-Encoding: chunked

  1
  A
  X
  ```
  （后端因 `X` 非合法 chunk 等待超时 → 时间延迟）
- [ ] 利用：前端走私请求（下一个用户请求被拼接到走私请求中）
- [ ] 确认前端用 CL、后端用 TE（反向代理 + Tomcat/Nginx 组合常见）

## TE.CL（前端 Transfer-Encoding，后端 Content-Length）

- [ ] 构造 TE.CL payload（前端按 TE 处理，后端按 CL 截断）
- [ ] 时间延迟验证：
  ```
  POST / HTTP/1.1
  Content-Length: 3
  Transfer-Encoding: chunked

  8
  SMUGGLED
  0


  ```
- [ ] 利用：后端残留字节拼接到下一请求
- [ ] 确认前端用 TE、后端用 CL（较少见，但部分代理组合存在）

## TE.TE（混淆 Transfer-Encoding）

- [ ] 前后端均支持 TE，但通过混淆使其一端忽略 TE（回退到 CL）
- [ ] Transfer-Encoding 变体（大小写）：`Transfer-encoding: chunked` / `transfer-Encoding: chunked`
- [ ] `Transfer-Encoding: xchunked`（非法值，前端忽略后端接受或反之）
- [ ] `Transfer-Encoding : chunked`（冒号前空格）
- [ ] `Transfer-Encoding:\tchunked`（Tab 替代空格）
- [ ] `Transfer-Encoding: chunked\r\nX:`（第二行续行混淆）
- [ ] 重复头：两个 `Transfer-Encoding` 头，一正常一混淆
- [ ] 混合头：同时存在 `Content-Length` 和 `Transfer-Encoding`，配合上述变体
- [ ] 逐个变体测试，找到前端接受 / 后端忽略（或反之）的组合

## HTTP/2 Smuggling

- [ ] H2.CL（HTTP/2 降级到 HTTP/1.1，Content-Length 走私）
  - 前端 HTTP/2 不校验 CL，后端 HTTP/1.1 按处理 CL → 走私
- [ ] H2.TE（HTTP/2 降级到 HTTP/1.1，Transfer-Encoding 走私）
  - HTTP/2 规范禁止 TE，但降级时部分后端仍解析
- [ ] HTTP/2 Connection Coalescing（连接合并）
  - 同一 IP 的多域名复用 HTTP/2 连接 → 跨域走私
- [ ] H2.CL 验证：时间延迟（注入超长 body 让后端等待）
- [ ] H2 头部注入（HTTP/2 二进制头降级为 HTTP/1.1 文本头时注入 `\r\n`）

## 利用场景

- [ ] 绕过前端 WAF / 代理（前端过滤的请求走私到后端执行）
- [ ] 绕过访问控制（前端白名单路径走私到后端受限接口）
- [ ] 缓存投毒（走私请求污染缓存 → 其他用户访问到恶意内容）
- [ ] 窃取其他用户请求（走私请求的响应包含下一用户的请求体 → 含 cookie/token）
- [ ] Web 缓存欺骗（走私请求让前端缓存敏感页面到公开路径）
- [ ] 绕过前端限速（走私请求不经过前端的限速计数）
- [ ] XSS 持久化（通过缓存投毒让 XSS 存活到缓存过期）

## 验证安全（非破坏性）

- [ ] 优先使用时间延迟 payload 验证（不污染其他用户）
- [ ] 避免在生产环境使用窃取请求 / 缓存投毒（破坏性）
- [ ] 确认走私存在后，PoC 仅用时间延迟 + 一次无害走私证明
- [ ] 测后若有缓存投毒，必须等待缓存过期或联系运维刷新（铁律 #6）
