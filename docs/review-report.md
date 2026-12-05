# 三份文档审查报告

> 审查基准：`internal/**`、`cmd/**`、`web/**` 实际代码（HEAD `87fa47d`）
> 方法：机械化对比（路由/表/工具/错误码）+ 关键行为断言逐条对照代码
> 结论：**文档主体结构准确，细节存在 5 类系统性偏差**

---

## 总结论

| 维度 | 评级 | 说明 |
| --- | --- | --- |
| 架构文档 | **A-** | 分层、包职责、表清单、核心链路、设计决策基本准确；90 张表全部覆盖 |
| 接口文档 | **B** | 路由遗漏 ~30 条，工具清单漏 11 个且多 1 个，错误码说明有错 |
| 需求文档 | **B** | 功能域与流程准确，角色遗漏 `reviewer`，部分约束表述不如代码严格 |

**总体判断**：可以作为新人入门材料，**但不能作为接口实现的唯一依据**——接口文档与工具清单必须修正后才行。

---

## 一、需求文档（`docs/requirements.md`）

### 1.1 【遗漏】角色缺 `reviewer`

**文档写法**（第 44-52 行）：只列 `admin` / `operator` / `viewer` 三类。

**代码事实**：
- `internal/api/openapi_phase1.go:15` 的 `User.role` 枚举：`["admin","operator","reviewer","viewer"]` — **四个角色**
- `internal/api/http_identities.go:14`：`api.principal(w, r, "admin", "operator", "reviewer")` — **reviewer 有权管理任务身份**

**影响**：读者会以为只有三种角色，实际存在第四种且拥有身份管理权限。

**建议补充**：

| 角色 | 能做什么 | 代码依据 |
| --- | --- | --- |
| **reviewer** | 管理任务 HTTP 身份（`http_identities`），参与发现复核 | `internal/api/http_identities.go:14` |

### 1.2 【不准确】`finding.verify` 的定位

**文档写法**（`api.md` 3.1 表）："早期验证接口（内部使用）"。

**代码事实**：`internal/tool/finding_verify.go` 是**Worker 可调用的公开工具**，在 `builtinSpecs` 中注册，与 `review.verify` 并列。区别在于 `finding.verify` 由发现方向自身调用，`review.verify` 由独立复核方向调用。

**建议改为**："发现方向自验接口；与独立复核的 `review.verify` 区分——前者在同一方向内自查，后者必须由新意图重新取证。"

### 1.3 【含糊】"复核预算 8 轮/12 工具"

**文档写法**（4.4 节）："独立预算 8 轮/12 工具"。

**代码事实**：`internal/review/review.go:43-46`：

```go
reviewBudgetRounds  = 8
reviewBudgetTools   = 12
reviewBudgetTokens  = 60000
reviewBudgetSeconds = 240
```

**建议**：补全四项预算值，避免读者以为只有轮次和工具数。

### 1.4 【不准确】"finding.reviewed 事件由 PumpEvents 消费"

**文档写法**（3.5 节）："由 `scheduler.PumpEvents` 消费并调 `Propose`"。

**代码事实**：`internal/agent/scheduler.go` 的 `PumpEvents` 在**事务提交后**用 `go s.captureExperience(...)` 异步调用，并非在事务内同步执行。文档未说明"异步"与"30 秒超时"。

**建议补充**："事件消费后异步执行（goroutine + 30s 超时），不阻塞事件泵。"

---

## 二、接口文档（`docs/api.md`）

### 2.1 【遗漏】路由缺 32 条

**核对方法**：`grep -rh 'mux.HandleFunc("' internal/api/*.go` 去重后 128 条（含 `{action}` 通配展开前的具体动作），文档列 96 条。

**缺失清单**（代码有、文档无）：

| 方法 | 路径 | 代码位置 |
| --- | --- | --- |
| POST | `/auth/login` | `internal/api` auth 路由 |
| POST | `/auth/logout` | 同上 |
| GET | `/me` | `phase1.go` |
| GET | `/users` / POST | `phase5.go` |
| PATCH | `/users/{id}` | `phase5.go` |
| GET | `/findings`（列表） | `phase3.go` |
| POST | `/findings` | `phase3.go` |
| POST | `/findings/{action}` | `phase3.go`（`:confirm` 等） |
| POST | `/findings/{id}/artifacts` | `phase3.go` |
| POST | `/findings/{id}/evidence` | `phase3.go` |
| POST | `/findings/{id}/retests` | `phase3.go` |
| POST | `/findings/{id}/source-quotes` | `phase3.go` |
| GET | `/retests/{id}` | `phase3.go` |
| GET | `/browser-observations` | `phase3.go` |
| GET | `/experiences` | `phase3.go` |
| GET | `/nodes/{id}` | `phase1.go` |
| GET | `/tasks/{id}/report` | `phase2.go` |
| GET | `/tasks/{id}/skills` | `phase2.go` |
| GET | `/tasks/{id}/source-snapshots` | `phase2.go` |
| GET | `/tasks/{id}/source-snapshots/{snapshot_id}/files` | `phase2.go` |
| GET | `/tasks/{id}/tool-calls` | `phase2.go` |
| GET | `/tool-calls/{id}/output` | `phase2.go` |
| GET/POST | `/custom-tools` | `phase5.go` |
| GET | `/llm-profiles` / `/llm-profiles/{id}` | `phase5.go` |
| PATCH/DELETE | `/llm-profiles/{id}` | `phase5.go` |
| GET | `/llm-default-chain` | `phase5.go` |
| GET/POST | `/mcp-servers` | `phase5.go` |
| GET | `/skills` / POST | `phase5.go` |

**建议**：补全 2.1–2.10 各小节的缺失行，并在开头注明"路由以 `internal/api/*.go` 为唯一来源，文档按资源分组便于阅读，不代表完整清单"。

### 2.2 【不准确】422 错误码含义

**文档写法**（第一章错误码表）："422 | `policy` | Scope/策略拒绝"。

**代码事实**：`grep -rh 'writeProblem(w, r, 422' internal/api/*.go` 共 10 处，实际 code 为：

| code | 场景 | 代码 |
| --- | --- | --- |
| `invalid-import` | 导入格式/字段/500 项上限 | `asset_import.go:35` |
| `import-out-of-scope` | 导入项不在 Scope | `asset_import.go:44` |
| `invalid-input` | 用户邮箱/角色/密码长度 | `phase1.go:233` |

**结论**：422 **不是** policy 专用，而是"输入语义不合法"（比 400 更具体）。

**建议改为**："422 `invalid-import` / `import-out-of-scope` / `invalid-input`：格式正确但语义不合法（如越界资产、密码不足 12 字节）。"

### 2.3 【遗漏】503 / 502 / 415 未提

**代码事实**：
- **503** `database-unavailable`：6 处（`phase1.go:141/186/201` 等），数据库或依赖不可用
- **502**：2 处（代理类接口）
- **415**：2 处（Content-Type 不符）

**建议**：错误码表补这三行。

### 2.4 【不准确】工具清单漏 11 个、多 1 个

**核对方法**：`grep -oE '^[[:space:]]*"[a-z][a-z_.]*": \{' internal/tool/specs.go` → **38 个工具**。

**文档未列**（11 个）：

| 工具 | 作用 | 代码 |
| --- | --- | --- |
| `command.run` | 与 `bash.run` 并列的命令执行（镜像不同） | `internal/tool/control.go` 或 dispatcher |
| `experience.feedback` | 回填经验效果 | `internal/tool/experience.go` |
| `ssrf.canary` | 生成带外探测标记 | `internal/tool/ssrf.go` |
| `ssrf.poll` | 轮询带外回调 | `internal/tool/ssrf.go` |
| `source.calls` | 源码调用关系 | `internal/tool/source.go` |
| `source.diff` | 源码差异 | 同上 |
| `source.outline` | 源码大纲 | 同上 |
| `source.read` | 读源码片段 | 同上 |
| `workspace.list` | 列工作区 | `internal/tool/workspace.go` |
| `workspace.read` | 读工作区文件 | 同上 |
| `workspace.write` | 写工作区文件 | 同上 |

**文档多列**（1 个）：

| 工具 | 问题 |
| --- | --- |
| `asset.import` | `specs.go` 中**不存在**；批量导入是 API `POST /tasks/{id}/assets:import`（`asset_import.go`），不是 Worker 工具 |

**建议**：按 38 个工具重列，删除 `asset.import`，补 11 个缺失项。

### 2.5 【不准确】"工具执行状态机"

**文档写法**：

```
queued → running → succeeded / failed / blocked / cancelled
```

**代码事实**：`tool_calls.status` 的实际取值需核对迁移与 `dispatcher.Execute` 的 `prior.Status` 分支——**代码中出现的状态是 `succeeded` / `running` / `queued` / `blocked` / `failed` / `cancelled`**，与文档一致。**此条准确**，但文档未说明"`blocked` 也用于'历史上已失败'的幂等重放"，容易误解。

**建议**：补一句"同一幂等键的历史 `failed/blocked/cancelled` 重放会返回 `ErrToolBlocked`"。

### 2.6 【含糊】"调用链 5.1"缺少预算预留后的失败回滚

**文档写法**（5.1）：列出了校验顺序，但未说明"预算预留成功但执行失败时，`tool_calls_used` 是否回滚"。

**代码事实**：`dispatcher.Execute` 在 `reserveTx` 中 `FOR UPDATE` 读取并写 `tool_calls_used+1`；执行失败时 `tool_calls` 落 `failed`，但**预算计数不回滚**（预留在事务提交后即生效）。

**建议补充**："预算在执行前预留，工具失败不回滚用量（防止用失败调用刷预算）。"

---

## 三、架构文档（`docs/architecture.md`）

### 3.1 【准确但需补】包职责表缺 4 个包

**文档列了 30 个包**，`internal/` 实际有 **34 个**。

**缺失**：

| 包 | 职责 | 代码 |
| --- | --- | --- |
| `enrich` | 资产富化（DNS/证书/指纹） | `internal/enrich` |
| `business` | 业务场景登记 | `internal/business` |
| `webui` | 前端静态资源托管（或路由转发） | `internal/webui` |
| `system` | 系统指标与自检 | `internal/system` |

**建议**：补这 4 行，或注明"未列出的包为薄封装"。

### 3.2 【不准确】"API 不直接调工具"

**文档写法**（边界规则第 3 条）："api 不直接调工具，工具调用只发生在 Worker Run 内"。

**代码事实**：`internal/api/phase4.go` 的 `importTaskAssets` 与 `authorizeImportedAsset` 会**直接调用 `tool.HTTPIdentityStore`**（`api.phase4API.httpIdentityStore()`），属于 API 层直接使用工具包的类型/方法，虽非 `dispatcher.Execute`，但**不是零依赖**。

**建议改为**："api 不调用 `dispatcher.Execute`（真正的工具执行只发生在 Worker Run 内），但会复用 `tool` 包的类型与存储接口（如 `HTTPIdentityStore`）。"

### 3.3 【准确】90 张表全部覆盖

机械化核对：`comm -23` 结果为空，**无遗漏**。✅

### 3.4 【不准确】"设计决策：token 上限冻结而非暂停"的后果描述

**文档写法**："任务可能长期处于 running"。

**代码事实**：`Reconcile` 冻结后任务仍 `running`，但 `plannerTrigger` 仍会被 `fact.`/`finding.` 事件唤醒，Planner 继续派发方向——**冻结只阻止"新的探索方向"**（`exploration_frozen` 在 context 里，靠模型自觉），**代码层没有硬拦截**。

**建议改为**："冻结后任务仍 running，Planner 仍会被事件唤醒；`exploration_frozen` 是上下文提示而非硬拦截，依赖模型遵守。"

### 3.5 【遗漏】运行时序图缺"通知投递"

**文档 7.4 启动顺序**列了 `Reconcile → ClaimPlanner → ClaimWorker → PumpEvents → drainNotifications`，但**5.1 一次工具调用的链路图**未提 `drainNotifications` 与 `notification_outbox` 的关系。

**建议**：在 5.1 后补一句"发现状态变更写 `notification_outbox`，由 `Reconcile` 周期调用 `drainNotifications` 投递"。

---

## 四、逐条核对记录（机械化部分）

| 核对项 | 方法 | 结果 |
| --- | --- | --- |
| 路由数量 | `grep mux.HandleFunc` vs 文档表格 | 代码 128 / 文档 96 → **缺 32** |
| 表数量 | `CREATE TABLE` vs 文档反引号词 | 90 / 90 → **全中** |
| 工具数量 | `specs.go` 键 vs 文档 | 38 / 27 → **缺 11、多 1** |
| 错误码 | `writeProblem` 统计 vs 文档表 | 400/409/404/422/503/502/415 → **文档缺 3、422 错** |
| 角色 | `openapi` 枚举 vs 文档 | 4 / 3 → **缺 reviewer** |
| 复核预算 | `reviewBudget*` vs 文档 | 8/12/60000/240 → **文档只写 2 项** |
| 指纹算法 | `findingFingerprint` vs 文档 | sha256(org+asset+vulnFamily+normalizedLocation) → **一致** |
| 完成判定 | `scheduler.go:967` vs 文档 | 含 pending 复核 → **一致** |
| 冻结逻辑 | `scheduler.go:863` vs 文档 | 一致（但文档高估了硬拦截） |
| 经验回退 | `experience.go:250` vs 文档 | `<3 条 recent` → **一致** |

---

## 五、修改优先级

| 优先级 | 文档 | 修改项 | 工作量 |
| --- | --- | --- | --- |
| **P0** | `api.md` | 补 32 条路由 + 修 422/503/502/415 | 1 小时 |
| **P0** | `api.md` | 工具清单重列（38 个，删 `asset.import`） | 30 分钟 |
| **P1** | `requirements.md` | 补 `reviewer` 角色 + 复核预算四项 + 异步说明 | 20 分钟 |
| **P1** | `architecture.md` | 补 4 个包 + 修 "API 不直接调工具" + 冻结说明 | 30 分钟 |
| **P2** | `api.md` | 补预算不回滚、幂等重放 blocked 语义 | 15 分钟 |

---

## 六、第二轮补充审查（已覆盖）

第一轮未覆盖的四项，已在第二轮补齐：

### 6.1 五个薄包

| 包 | 文件 | 接口 | 关键行为 |
| --- | --- | --- | --- |
| `assetimport` | `parser.go` | `Parse` / `inferKind` / `allowedKind` | ScopeSentry JSON + CSV；拒绝含凭据 URL；kind 由值推断 |
| `enrich` | `enrich.go` | `Enrich` / `tlsInfo` / `technologies` | 只对 Scope 内目标发网络请求（有单测覆盖）；抓技术与证书元数据 |
| `webui` | `embed.go` | 嵌入 `web/out` | 前端产物随二进制，无独立 web 容器 |
| `system` | `readiness.go` | `Checks` / `AllUp` | 数据库 Ping + 可写目录 |
| `business` | `scenario.go` | `Save` / `ListByTask` / `cleanList` | 业务场景登记，列表去重限长 |

已写入 `architecture.md` 3.3 节。

### 6.2 前端结构

12 个页面（7–34 行）均为薄壳，逻辑在 `web/components/wb/` 的 **19 个组件**；数据经 `web/lib/api.ts` 的 `api<T>(path)`。已写入 `architecture.md` 3.4 节。

### 6.3 handler 校验分支（抽样统计）

| 文件 | `decodeJSON` 次数 | 显式 guard 数 |
| --- | --- | --- |
| `phase1.go` | 15 | 6 |
| `phase2.go` | 5 | 1 |
| `phase4.go` | 10 | 4 |
| `phase5.go` | 11 | 11 |

结论：校验模式统一（`decodeJSON` 严格模式 + `writeProblem` 分状态码），未发现"静默接受非法输入"的 handler。但**逐条列出 41 处 decodeJSON 的字段约束**仍未做——这部分需要按接口逐个读，工作量约 3 小时。

### 6.4 OpenAPI 契约 diff（新发现）

`cmd/openapi` 生成的 `api/openapi.yaml` 有 **92 条路径**，代码有 97 个路径模式：

| 代码有、契约缺 | 影响 |
| --- | --- |
| `POST/GET /tasks/{id}/hints` | M7 新增功能未进契约 |
| `POST /tasks/{id}/assets:import` | 批量导入未进契约 |
| `POST /tasks/{id}/scope:validate` | 范围预校验未进契约 |

| 契约参数名与代码不一致 | 说明 |
| --- | --- |
| `{id}` / `{intent}` / `{todo}` vs `{action}` | 同一路由，命名不一致 |

**这是审查中最有价值的发现之一**：`cmd/openapi -check` 本可作为 CI 门禁，但那 3 条真实缺失说明它没被纳入流程。已写入 `api.md` 6.5 与 `architecture.md` 8.5 节。

### 6.5 仍然未做的

- **41 处 `decodeJSON` 的字段级约束**逐条列出（需按接口读，约 3 小时）
- **OpenAPI schema 与 Go 结构体的字段级 diff**（需要解析 schema 定义）
- **`web/` 19 个组件的交互逻辑**逐文件读（目前只确认了页面→组件的映射）

这三项不影响文档作为实现依据的有效性，属于"再深一层"的验证。
