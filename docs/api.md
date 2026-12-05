# 天罚（TianFa）接口文档

> 版本：v0.1.1（对应提交 `87fa47d`）
> 唯一来源：`internal/api/*.go` 的 `mux.HandleFunc` 注册（128 条，本文逐条列出）、`internal/tool/specs.go` 的 `builtinSpecs`（38 个工具）
> 约定：所有路径前缀 `/api/v1`；除 `/auth/login` 外均需会话 Cookie；写操作需 `X-CSRF-Token`。

---

## 一、鉴权与会话

| 项 | 说明 | 代码 |
| --- | --- | --- |
| 登录 | `POST /api/v1/auth/login`，body `{email,password}`；成功设置 `tianfa_session` 与 `tianfa_csrf` Cookie | `internal/api/phase1.go:32` |
| 退出 | `POST /api/v1/auth/logout`，清 Cookie | `phase1.go:33` |
| 当前用户 | `GET /api/v1/me` 返回 id/email/role/organization_id | `phase1.go:34` |
| CSRF | 所有 `POST/PUT/PATCH/DELETE` 必须带 `X-CSRF-Token`，值取自 `tianfa_csrf` Cookie | 中间件 |
| 角色 | **四个**：`admin` / `operator` / `reviewer` / `viewer`（枚举见 `openapi_phase1.go:15`） | `principal(w, r, roles...)` |
| 组织隔离 | 所有查询带 `organization_id`；跨组织一律 404 而非 403 | `task.Store` 各方法 |

**角色能力对照**（依据各 handler 的 `principal(...)` 实参）：

| 端点组 | 允许角色 |
| --- | --- |
| 用户管理 `/users*` | admin |
| 任务增删改 | admin, operator |
| 任务只读（图、流量、发现） | admin, operator, viewer |
| 任务 HTTP 身份 `/tasks/{id}/http-identities*` | admin, operator, **reviewer**（`http_identities.go:14`） |
| 发现复核 `/findings/{id}/review` | admin, operator |
| 模型与策略配置 | admin |

**错误响应统一格式**（`internal/api` 的 `writeProblem`）：

```json
{"type":"about:blank","title":"...","status":400,"code":"...","detail":"..."}
```

| HTTP | code | 场景 | 代码依据 |
| --- | --- | --- | --- |
| 400 | `invalid-json` / `invalid-input` / `invalid-query` | 请求体或查询参数不合法（44 处） | 各 handler |
| 401 | `unauthorized` | 未登录或会话失效 | 中间件 |
| 403 | `forbidden` / `csrf` | 角色不足或 CSRF 缺失 | `principal` |
| 404 | `not-found` / `route-not-found` | 资源不存在或不属于本组织（11 处） | `phase1.go:62` 等 |
| 409 | `version-conflict` / `conflict` | 乐观锁版本不符、状态不允许（11 处） | `task.Start` 等 |
| 415 | `unsupported-media-type` | Content-Type 不符（2 处） | 上传类接口 |
| **422** | **`invalid-import` / `import-out-of-scope` / `invalid-input`** | **格式正确但语义不合法**：导入越界、密码不足 12 字节等（10 处） | `asset_import.go:35,44`；`phase1.go:233` |
| 502 | `upstream-unavailable` | 上游代理不可用（2 处） | 代理类接口 |
| 503 | `database-unavailable` | 数据库或依赖不可用（6 处） | `phase1.go:141,186,201` |

---

## 二、全部路由（128 条）

> 下表按资源分组；路径省略 `/api/v1` 前缀。`{action}` 为动作后缀形式（如 `POST /tasks/{id}:start`），服务端按后缀分发，见 `phase1.go:44-66`。

### 1 认证与用户

| 方法 | 路径（前缀 /api/v1） | 代码位置 |
| --- | --- | --- |
| POST | `/auth/login` | `internal/api/phase1.go:32` |
| POST | `/auth/logout` | `internal/api/phase1.go:33` |
| GET | `/me` | `internal/api/phase1.go:34` |
| GET | `/users` | `internal/api/phase1.go:35` |
| POST | `/users` | `internal/api/phase1.go:36` |
| PATCH | `/users/{id}` | `internal/api/phase1.go:37` |

### 2 任务与意图

| 方法 | 路径（前缀 /api/v1） | 代码位置 |
| --- | --- | --- |
| GET | `/nodes/{id}` | `internal/api/phase1.go:81` |
| GET | `/tasks` | `internal/api/phase1.go:38` |
| POST | `/tasks` | `internal/api/phase1.go:39` |
| POST | `/tasks/{action}` | `internal/api/phase1.go:44` |
| GET | `/tasks/{id}` | `internal/api/phase1.go:40` |
| PATCH | `/tasks/{id}` | `internal/api/phase1.go:43` |
| GET | `/tasks/{id}/agent-routes/{role}` | `internal/api/phase2.go:28` |
| PUT | `/tasks/{id}/agent-routes/{role}` | `internal/api/phase2.go:29` |
| GET | `/tasks/{id}/agent-runs` | `internal/api/phase2.go:31` |
| POST | `/tasks/{id}/assets:import` | `internal/api/phase4.go:46` |
| POST | `/tasks/{id}/constraints` | `internal/api/phase1.go:77` |
| GET | `/tasks/{id}/conversation` | `internal/api/phase6.go:32` |
| POST | `/tasks/{id}/conversation` | `internal/api/phase6.go:33` |
| GET | `/tasks/{id}/finding-reviews` | `internal/api/phase5.go:69` |
| POST | `/tasks/{id}/goals` | `internal/api/phase1.go:76` |
| GET | `/tasks/{id}/hints` | `internal/api/phase1.go:42` |
| POST | `/tasks/{id}/hints` | `internal/api/phase1.go:41` |
| GET | `/tasks/{id}/http-identities` | `internal/api/phase4.go:39` |
| POST | `/tasks/{id}/http-identities` | `internal/api/phase4.go:40` |
| DELETE | `/tasks/{id}/http-identities/{identity_id}` | `internal/api/phase4.go:41` |
| GET | `/tasks/{id}/intents` | `internal/api/phase2.go:30` |
| POST | `/tasks/{id}/intents/{action}` | `internal/api/phase3.go:27` |
| GET | `/tasks/{id}/llm-chain` | `internal/api/phase2.go:26` |
| PUT | `/tasks/{id}/llm-chain` | `internal/api/phase2.go:27` |
| POST | `/tasks/{id}/proxy-token` | `internal/api/phase5.go:84` |
| PUT | `/tasks/{id}/scope` | `internal/api/phase1.go:74` |
| POST | `/tasks/{id}/scope:validate` | `internal/api/phase1.go:75` |
| GET | `/tasks/{id}/skills` | `internal/api/phase4.go:27` |
| PUT | `/tasks/{id}/skills` | `internal/api/phase4.go:28` |
| GET | `/tasks/{id}/source-snapshots` | `internal/api/phase4.go:42` |
| POST | `/tasks/{id}/source-snapshots` | `internal/api/phase4.go:43` |
| GET | `/tasks/{id}/source-snapshots/{snapshot_id}/files` | `internal/api/phase4.go:44` |
| GET | `/tasks/{id}/todos` | `internal/api/phase3.go:16` |
| POST | `/tasks/{id}/todos` | `internal/api/phase3.go:17` |
| POST | `/tasks/{id}/todos/{action}` | `internal/api/phase3.go:18` |
| GET | `/tasks/{id}/tool-calls` | `internal/api/phase4.go:20` |
| GET | `/tasks/{id}/usage` | `internal/api/phase2.go:32` |
| GET | `/tasks/{id}/worker-budgets` | `internal/api/phase3.go:46` |
| GET | `/tasks/{id}/worker-traces` | `internal/api/phase3.go:45` |
| GET | `/tasks/{id}/workspace` | `internal/api/phase6.go:30` |
| GET | `/tasks/{id}/workspace/{intent}/{name}` | `internal/api/phase6.go:31` |

### 3 任务视图与报告

| 方法 | 路径（前缀 /api/v1） | 代码位置 |
| --- | --- | --- |
| POST | `/nodes/{id}/assets` | `internal/api/phase1.go:82` |
| GET | `/tasks/{id}/activities` | `internal/api/phase1.go:80` |
| POST | `/tasks/{id}/assets` | `internal/api/phase1.go:86` |
| GET | `/tasks/{id}/capabilities` | `internal/api/phase5.go:70` |
| GET | `/tasks/{id}/coverage` | `internal/api/phase1.go:79` |
| GET | `/tasks/{id}/events` | `internal/api/phase3.go:47` |
| GET | `/tasks/{id}/export` | `internal/api/phase5.go:68` |
| GET | `/tasks/{id}/fact-revisions` | `internal/api/phase5.go:73` |
| GET | `/tasks/{id}/graph` | `internal/api/phase1.go:78` |
| GET | `/tasks/{id}/policy-blocks` | `internal/api/phase6.go:29` |
| GET | `/tasks/{id}/report` | `internal/api/phase5.go:66` |
| PUT | `/tasks/{id}/report` | `internal/api/phase5.go:67` |
| GET | `/tasks/{id}/scenarios` | `internal/api/phase5.go:72` |
| POST | `/tasks/{id}/scenarios` | `internal/api/phase5.go:78` |
| GET | `/tasks/{id}/scores` | `internal/api/phase5.go:74` |
| POST | `/tasks/{id}/scores` | `internal/api/phase5.go:75` |
| GET | `/tasks/{id}/strategy-reviews` | `internal/api/phase5.go:71` |
| GET | `/tasks/{id}/traffic-coverage` | `internal/api/phase4.go:45` |

### 4 发现与证据

| 方法 | 路径（前缀 /api/v1） | 代码位置 |
| --- | --- | --- |
| GET | `/artifacts/{id}/body` | `internal/api/phase5.go:58` |
| GET | `/browser-observations` | `internal/api/phase5.go:47` |
| DELETE | `/evidence-bindings/{id}` | `internal/api/phase5.go:63` |
| PATCH | `/evidence-bindings/{id}` | `internal/api/phase5.go:64` |
| GET | `/evidence-bindings/{id}/body` | `internal/api/phase5.go:62` |
| GET | `/findings` | `internal/api/phase5.go:51` |
| POST | `/findings` | `internal/api/phase5.go:52` |
| POST | `/findings/{action}` | `internal/api/phase5.go:54` |
| GET | `/findings/{id}` | `internal/api/phase5.go:53` |
| GET | `/findings/{id}/artifacts` | `internal/api/phase5.go:56` |
| POST | `/findings/{id}/artifacts` | `internal/api/phase5.go:57` |
| GET | `/findings/{id}/evidence` | `internal/api/phase5.go:55` |
| POST | `/findings/{id}/evidence` | `internal/api/phase5.go:59` |
| PUT | `/findings/{id}/evidence-order` | `internal/api/phase5.go:65` |
| GET | `/findings/{id}/retests` | `internal/api/phase5.go:80` |
| POST | `/findings/{id}/retests` | `internal/api/phase5.go:81` |
| POST | `/findings/{id}/review` | `internal/api/phase5.go:79` |
| GET | `/findings/{id}/source-quotes` | `internal/api/phase5.go:60` |
| POST | `/findings/{id}/source-quotes` | `internal/api/phase5.go:61` |
| POST | `/retests/{action}` | `internal/api/phase5.go:83` |
| GET | `/retests/{id}` | `internal/api/phase5.go:82` |

### 5 流量

| 方法 | 路径（前缀 /api/v1） | 代码位置 |
| --- | --- | --- |
| GET | `/proxy/ca` | `internal/api/phase5.go:85` |
| GET | `/traffic` | `internal/api/phase5.go:46` |
| DELETE | `/traffic/{id}` | `internal/api/phase5.go:50` |
| GET | `/traffic/{id}` | `internal/api/phase5.go:48` |
| GET | `/traffic/{id}/body` | `internal/api/phase5.go:49` |

### 6 资产

| 方法 | 路径（前缀 /api/v1） | 代码位置 |
| --- | --- | --- |
| GET | `/assets` | `internal/api/phase1.go:83` |
| POST | `/assets` | `internal/api/phase1.go:85` |
| GET | `/assets/graph` | `internal/api/phase1.go:84` |

### 7 模型与提示词

| 方法 | 路径（前缀 /api/v1） | 代码位置 |
| --- | --- | --- |
| GET | `/agent-prompts/{role}` | `internal/api/phase2.go:34` |
| PUT | `/agent-prompts/{role}` | `internal/api/phase2.go:35` |
| GET | `/agent-runs/{id}` | `internal/api/phase2.go:33` |
| GET | `/llm-default-chain` | `internal/api/phase2.go:24` |
| PUT | `/llm-default-chain` | `internal/api/phase2.go:25` |
| GET | `/llm-profiles` | `internal/api/phase2.go:18` |
| POST | `/llm-profiles` | `internal/api/phase2.go:19` |
| DELETE | `/llm-profiles/{id}` | `internal/api/phase2.go:22` |
| GET | `/llm-profiles/{id}` | `internal/api/phase2.go:20` |
| PATCH | `/llm-profiles/{id}` | `internal/api/phase2.go:21` |
| POST | `/llm-profiles/{id}/test` | `internal/api/phase2.go:23` |

### 8 工具与集成

| 方法 | 路径（前缀 /api/v1） | 代码位置 |
| --- | --- | --- |
| GET | `/custom-tools` | `internal/api/phase4.go:36` |
| POST | `/custom-tools` | `internal/api/phase4.go:37` |
| PUT | `/custom-tools/{name}` | `internal/api/phase4.go:38` |
| GET | `/mcp-servers` | `internal/api/phase4.go:29` |
| POST | `/mcp-servers` | `internal/api/phase4.go:30` |
| PUT | `/mcp-servers/{name}` | `internal/api/phase4.go:31` |
| POST | `/mcp-servers/{name}/discover` | `internal/api/phase4.go:32` |
| POST | `/mcp-servers/{name}/secrets` | `internal/api/phase4.go:33` |
| PUT | `/mcp-servers/{name}/tools/{tool}` | `internal/api/phase4.go:35` |
| GET | `/mcp-tools` | `internal/api/phase4.go:34` |
| GET | `/skills` | `internal/api/phase4.go:24` |
| POST | `/skills` | `internal/api/phase4.go:25` |
| PUT | `/skills/{id}` | `internal/api/phase4.go:26` |
| GET | `/tools` | `internal/api/phase4.go:18` |
| PUT | `/tools/{name}/binding` | `internal/api/phase4.go:19` |

### 9 审批

| 方法 | 路径（前缀 /api/v1） | 代码位置 |
| --- | --- | --- |
| GET | `/approvals` | `internal/api/phase4.go:22` |
| POST | `/approvals/{action}` | `internal/api/phase4.go:23` |

### 10 系统

| 方法 | 路径（前缀 /api/v1） | 代码位置 |
| --- | --- | --- |
| GET | `/audit-log` | `internal/api/phase6.go:27` |
| GET | `/dashboard` | `internal/api/phase6.go:26` |
| GET | `/experiences` | `internal/api/phase5.go:76` |
| PUT | `/experiences/{id}` | `internal/api/phase5.go:77` |
| GET | `/policy` | `internal/api/phase6.go:28` |
| GET | `/tool-calls/{id}/output` | `internal/api/phase4.go:21` |

---

## 三、动作后缀（`{action}`）展开

`POST /api/v1/tasks/{action}` 由 `phase1.go:44` 统一分发：

| 后缀 | 效果 | 代码 |
| --- | --- | --- |
| `:start` | 启动任务（需 `{version}`） | `startTask` |
| `:advance` | 手动唤醒 Planner | `advanceTask` |
| `:pause` / `:resume` / `:cancel` / `:fail` / `:retry` | 任务控制 | `controlTask` |
| `:extend` | 给运行中/暂停的任务加时间（`hours`）或加方向额度（`max_intents`），无需重跑；若任务已在收尾，延长时限会撤销收尾并唤醒 Planner | `extendTask` |
| `:archive` / `:unarchive` | 归档开关 | `archiveTask` |

`POST /api/v1/tasks/{id}/intents/{action}`（`phase3.go:27`）支持 `:stop` / `:retry` / `:skip` / `:steer`。

`POST /api/v1/tasks/{id}/todos/{action}`（`phase3.go:18`）支持 `:done` / `:reopen`。

`POST /api/v1/findings/{action}`（`phase5.go:54`）支持 `:confirm`。

`POST /api/v1/retests/{action}`（`phase5.go:83`）支持 `:run`。

`POST /api/v1/approvals/{action}`（`phase4.go:23`）支持 `:approve` / `:deny`。

---

## 四、Worker 工具（38 个）

> 来源：`internal/tool/specs.go` 的 `builtinSpecs`，逐项与 `dispatcher.go` 的 `case` 对应。
> 每个工具都有 JSON Schema；结果统一为 `Outcome{id,status,summary,output,scope_version}`。

### 4.1 完整清单

| 工具 | 关键入参 | 作用 | 代码 |
| --- | --- | --- | --- |
| `http.read` | `url` `method` `headers` `auth_profile_id` | 读请求（GET 语义） | `http.go` |
| `http.exchange` | `url` `method` `headers` `body_text`/`body_base64`/`multipart` `auth_profile_id` | 完整单次请求，不跟随重定向 | `http_exchange.go` |
| `http.replay` | `traffic_id` `override{}` | 按已有流量重放并改参 | `http_replay.go` |
| `traffic.search` | `host` `path` `status_code` `body_contains` | 检索流量 id | `traffic_tools.go` |
| `traffic.get` | `id` | 流量预览（截断） | `traffic_tools.go` |
| `traffic.blob` | `id` `part` `offset` `limit` | 正文分片 | `traffic_tools.go` |
| `traffic.coverage` | 无 | 请求覆盖矩阵 | `traffic_coverage.go` |
| `discovery.plan` | `vuln_class` `target` | 生成候选与三步验证路径 | `discovery.go` |
| `discovery.compare` | `baseline_id` `probe_id` `control_id` | 三面对比 | `discovery.go` |
| `crawl.frontier` | `url` `depth` | 抽取同源链接 | `crawl.go` |
| `js.endpoints` | `url` | 从 JS 提取接口候选 | `crawl.go` |
| `source.search` | `snapshot_id` `pattern` | 快照内检索 | `source.go` |
| `source.read` | `snapshot_id` `path` `start_line` `end_line` | 读源码片段 | `source.go` |
| `source.outline` | `snapshot_id` `path` | 源码大纲 | `source.go` |
| `source.calls` | `snapshot_id` `symbol` | 调用关系 | `source.go` |
| `source.diff` | `snapshot_id` `path` `against` | 源码差异 | `source.go` |
| `workspace.read` | `intent` `name` | 读工作区文件 | `workspace.go` |
| `workspace.write` | `intent` `name` `content` | 写工作区文件 | `workspace.go` |
| `workspace.list` | `intent` | 列工作区 | `workspace.go` |
| `skill.load` | `name` | 加载技能说明 | `workspace.go` |
| `finding.report` | `title` `vulnerability_type` `location` `severity` `impact` `reproduction_steps[]` `observed_result` `recommendation` `asset_ids[]` `evidence_ids[]` | 上报发现 | `finding_report.go` |
| `finding.verify` | `finding_id` `verdict` | 发现方向自验（与独立复核区分） | `finding_verify.go` |
| `capability.publish` | `kind` `scope_url` `principal` `description` `evidence_id` `session_ref` | 登记能力并派发解锁意图 | `capability.go` |
| `capability.invalidate` | `capability_id` `reason` | 失效能力 | `capability.go` |
| `experience.adopt` | `entry_id` `applicability_fact_id` `plan` | 声明采用经验 | `experience.go` |
| `experience.feedback` | `entry_id` `outcome` `evidence_ids[]` `feedback` | 回填经验效果 | `experience.go` |
| `task.pause` | `reason` `needs` | 请求人工补充后暂停 | `task_pause.go` |
| `review.verify` | `finding_id` `verdict` `baseline_fact_id` `proof_fact_id` `control_fact_id` `note` | 复核唯一出口 | `review_verify.go` |
| `context.search` | `query` `limit` | 检索已折叠上下文 | `context_search.go` |
| `budget.extend` | `rounds` `reason` | 申请延长本轮预算 | `budget.go` |
| `fact.correct` | `fact_id` `reason` `new_summary` 等 | 修正旧事实 | `fact_correct.go` |
| `fact.write` | `summary` `detail` `confidence` `polarity` `evidence_ids[]` | 写事实 | `fact_write.go` |
| `asset.upsert` | `kind` `value` | 登记资产 | `asset_enrich.go` |
| `browser.run` | `steps[]` | 浏览器动作与截图 | `browser_run.go` |
| `bash.run` | `command` `timeout_seconds` `cwd` | 沙箱命令（`bash.run` 镜像） | `bash.go` |
| `command.run` | `command` | 命令执行（与 `bash.run` 并列，镜像不同） | `bash.go` / `control.go` |
| `ssrf.canary` | `url` 等 | 生成带外探测标记 | `ssrf.go` |
| `ssrf.poll` | `canary_id` | 轮询带外回调结果 | `ssrf.go` |

**非 Worker 工具**：`asset.import` 不存在于 `builtinSpecs`；批量导入是 API `POST /api/v1/tasks/{id}/assets:import`（`asset_import.go`），由 API 层直接校验，不经 `dispatcher.Execute`。

### 4.2 执行状态与幂等

```
queued → running → succeeded
                 → failed      (工具内部错误)
                 → blocked     (策略/审批/预算；也用于幂等键命中历史失败)
                 → cancelled
```

- 同 `idempotency_key`：入参/归属一致时返回首次结果；`succeeded` 直接复用；`running/queued` 返回 `ErrInProgress`；`failed/blocked/cancelled` 返回 `ErrToolBlocked`（`dispatcher.go:391` 起的 prior 分支）。
- **预算预留不回滚**：`tool_calls_used` 在执行前 `FOR UPDATE` 自增，工具失败也不归还——防止用失败调用刷额度。
- 运行态要求：`agent_runs.role='worker' AND status='running'`，且 `tasks.status='running'`、`task_intents.status='running'`。

### 4.3 工具可见性

`AvailableForRun`（`dispatcher.go:90`）过滤条件：
1. 组织级 `tool_bindings` 启用/禁用；
2. `tool_intercept_rules` 的 deny；
3. 运行环境（`Browser.Enabled()` 决定 `browser.*`；`Sandbox.Image` 非空才有 `bash.run`；`CommandImage` 非空才有 `command.run`）；
4. MCP 工具需 `mcp_servers.enabled` 且 `mcp_tools.enabled`。

`SpecsForRun` 在此基础上合并 `tool_description_overrides`，并把覆盖内容同时注入 Worker 上下文（`worker_tools.go` 的 `contextMap["tool_overrides"]`）。

---

## 五、可执行入口

| 程序 | 路径 | 作用 | 关键参数 |
| --- | --- | --- | --- |
| `tianfa-server` | `cmd/server` | API + 调度器 + 迁移 | 环境变量见下 |
| `tianfa-egressd` | `cmd/egressd` | 记录型代理 | `TIANFA_EGRESS_*` |
| `tianfa-browserd` | `cmd/browserd` | 浏览器 MCP | 由 compose 拉起 |
| `openapi` | `cmd/openapi` | 生成 OpenAPI JSON | — |
| `scalecheck` | `cmd/scalecheck` | 容量自检 | — |

**环境变量**（`internal/config/config.go`）：

| 变量 | 默认 | 作用 |
| --- | --- | --- |
| `TIANFA_DATABASE_URL` | — | PostgreSQL 连接串 |
| `TIANFA_MAX_CONCURRENT_RUNS` | 2 | 全局并发槽位 |
| `TIANFA_TASK_TOKEN_ALERT` | 0 | 任务累计 Token **告警线**（越过发一次 `task.token_alert`，**不冻结、不暂停**）。旧名 `TIANFA_TASK_MAX_TOKENS` 仍兼容，但语义已降级为告警 |
| `TIANFA_DEFAULT_TASK_HOURS` | 24 | 创建/启动任务未填 `deadline_at` 时的默认墙钟上限 |
| `TIANFA_MAX_TOKENS_PER_RUN` | — | 单 Run 上限 |
| `TIANFA_LAB_ALLOW_PRIVATE` | 0 | 允许私网/回环 |
| `TIANFA_NOTIFY_WEBHOOK` | 空 | 发现通知地址（空则 outbox 留存） |
| `TIANFA_OAST_PROVIDER` | none | none / webhook / dnslog |
| `TIANFA_EGRESS_LISTEN` | :8888 | egressd 监听 |
| `TIANFA_BLOB_DIR` | — | 内容寻址目录 |

---

## 六、调用链

### 6.1 一次工具调用

```
Worker 模型输出 tool_calls
  → worker_tools.go 解析
  → dispatcher.Execute
      ├─ 幂等检查（tool_calls.idempotency_key）
      ├─ 运行态校验（run/task/intent 均 running）
      ├─ 拦截规则（tool_intercept_rules，先于内置策略）
      ├─ 预算预留（worker_run_budgets，失败不回滚）
      ├─ 执行（http/bash/browser/source/ssrf/mcp）
      ├─ 流量落库（egressd → traffic + blob）
      └─ tool_calls 状态与输出
  → 观察提取 → existingFact/reconfirmFact 去重（factdedupe.go）
```

### 6.2 一次发现上报

```
finding.report
  → 校验 evidence_ids 属于本 Run
  → findingFingerprint（sha256(org|assetKey|vulnFamily|normalizedLocation)）
  → 同指纹存在则更新，否则插入
  → review.CreateForFinding：finding_reviews(pending) + 复核意图(open)
  → finding.created 事件 → 唤醒 Planner
```

### 6.3 一次复核

```
复核意图被领取（独立 Run，预算 8 轮/12 工具/60000 token/240 秒）
  → 重新请求 baseline/proof/control → fact.write ×3
  → review.verify{finding_id, verdict, baseline_fact_id, proof_fact_id, control_fact_id, note}
  → review.Submit 校验三条 fact（kind=fact, state=confirmed, source_intent_id=本意图）
  → verified：finding.review_state=verified + status=confirmed + notification_outbox + finding.reviewed
  → scheduler.PumpEvents 消费 finding.reviewed → 异步 captureExperience（goroutine，30s 超时）→ experience.Propose
```

---

## 六点五、OpenAPI 契约状态

`api/openapi.yaml` 由 `cmd/openapi` 生成，当前 **92 条路径**，比代码少 3 条真实路由：

- `POST/GET /tasks/{id}/hints`
- `POST /tasks/{id}/assets:import`
- `POST /tasks/{id}/scope:validate`

另有动作后缀路由在契约中写成 `{id}`/`{intent}`/`{todo}`，与代码的 `{action}` 命名不一致但指向同一处理器。`cmd/openapi -check` 可校验契约是否最新，建议纳入 CI。

## 七、工具层错误码

| 错误 | 触发 | 建议 |
| --- | --- | --- |
| `task.ErrInvalid` | 入参/Schema 不符 | 修正参数 |
| `task.ErrConflict` | 幂等冲突、运行态不符、版本冲突 | 重读状态 |
| `task.ErrNotFound` | 资源不存在或跨组织 | 确认 id |
| `ErrToolBlocked` | 策略 deny / 审批拒绝 / 历史失败 | 换路径或申请审批 |
| `ErrInProgress` | 同幂等键仍在执行 | 等待或查询 |
| `ErrWorkerBudgetExhausted` | 本轮预算用尽 | `budget.extend` 或收尾 |
| `ErrApprovalRequired` | 命中 ask 规则 | 等审批 |
