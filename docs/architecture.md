# 天罚（TianFa）整体架构设计文档

> 版本：v0.1.1 · 依据：`internal/**`、`cmd/**`、`web/**`、`compose*.yaml`、`internal/store/postgres/migrations/*.sql`
> 读者：需要理解或修改系统的工程师。本文描述"系统如何分层、模块边界在哪、关键数据长什么样、为什么这样设计"。

---

## 一、系统分层

```
┌─────────────────────────────────────────────────────────────┐
│ 工作台 web/ (Next.js 16 App Router)                          │
│  app/{tasks,task,findings,assets,tools,models,system,...}    │
└───────────────────────────┬─────────────────────────────────┘
                            │ HTTPS + Cookie + CSRF
┌───────────────────────────▼─────────────────────────────────┐
│ API internal/api (Go net/http)                               │
│  phase1..6 路由组 · 鉴权 · 审计 · 报告 · OpenAPI             │
└───────────────────────────┬─────────────────────────────────┘
                            │ 直接调用（同进程）
┌───────────────────────────▼─────────────────────────────────┐
│ 编排 internal/agent                                          │
│  Engine（Advance/runDecomposer/runWorker）                   │
│  Scheduler（Claim/Reconcile/PumpEvents/预算/冻结）           │
│  Planner·Worker·Counter·Reviewer 提示与上下文                │
└───────────────────────────┬─────────────────────────────────┘
                            │
┌───────────────────────────▼─────────────────────────────────┐
│ 工具 internal/tool（Dispatcher）                             │
│  Schema · 幂等 · Scope · 拦截 · 预算 · 结果归档              │
└───┬──────────┬──────────┬──────────┬──────────┬─────────────┘
    │          │          │          │          │
┌───▼───┐ ┌────▼────┐ ┌───▼────┐ ┌───▼────┐ ┌──▼─────┐
│http.* │ │bash.run │ │browser │ │source.*│ │mcp/custom│
└───┬───┘ └────┬────┘ └───┬────┘ └────────┘ └─────────┘
    │          │          │
┌───▼──────────▼──────────▼───────────────────────────────────┐
│ egressd（记录型代理）→ 目标                                  │
└───────────────────────────┬─────────────────────────────────┘
                            │
┌───────────────────────────▼─────────────────────────────────┐
│ 存储 PostgreSQL（元数据/状态） + Blob（内容寻址）             │
└─────────────────────────────────────────────────────────────┘
```

对应代码：
- 工作台：`web/app/page.tsx`（总览）、`web/app/tasks/page.tsx`、`web/app/task/page.tsx`、`web/app/findings/page.tsx`
- API：`internal/api/phase1.go` … `phase6.go`，路由注册在各自 `routes(mux)`
- 编排：`internal/agent/engine.go`、`scheduler.go`、`worker_tools.go`、`budget.go`
- 工具：`internal/tool/dispatcher.go`、`specs.go`
- 代理：`cmd/egressd`、`internal/recordproxy`
- 存储：`internal/store/postgres/migrate.go`、`internal/blob`

---

## 二、模块边界（34 个包）

| 包 | 职责 | 关键类型/函数 | 依赖方向 |
| --- | --- | --- | --- |
| `agent` | 编排：任务推进、规划、执行、调度、预算、事件消费 | `Engine.Advance`、`Scheduler.RunPlanner`/`ClaimWorker`/`Reconcile`/`PumpEvents` | 依赖 task/tool/llm/experience/capability/strategy |
| `tool` | 工具调度与执行 | `Dispatcher.Execute`、`AvailableForRun`、`SpecsForRun` | 依赖 policy/sandbox/browsermcp/mcpclient/secret/traffic/blob |
| `api` | HTTP 接口与 OpenAPI | `phase1API.routes` 等 | 依赖 task/agent/tool/finding/report |
| `task` | 任务、目标、范围、约束、图、资产、草稿本、活动流 | `Store.Create`/`Start`/`Graph`/`ExpandConstraint`/`Archive` | 依赖 store |
| `llm` | 模型配置、链、调用、提示词 | `Store.ResolvedChain`、`runRole` 在 agent 内 | 依赖 secret |
| `finding` | 发现、证据绑定、指纹、CVSS | `Store.Record`、`BindEvidence`、`findingFingerprint` | 依赖 blob/traffic |
| `review` | 独立复核 | `CreateForFinding`、`Submit` | 依赖 task |
| `experience` | 经验沉淀与投递 | `Propose`、`Deliver`、`Adopt`、`Feedback` | 依赖 task |
| `capability` | 能力登记与解锁意图 | `Publish`（内含解锁） | 依赖 task/identity |
| `strategy` | 方向评分、覆盖、纠偏 | `Refresh`、`Score` | 依赖 task |
| `policy` | Scope/目标域判定 | `Enforcer` | 独立 |
| `traffic` | 流量读写、覆盖矩阵 | `Store.Insert`/`Search`/`Blob` | 依赖 blob |
| `sandbox` | 容器执行 | `Runner` | 依赖 docker |
| `source` | 源码快照 | `Store` | 依赖 blob |
| `skill` | 技能加载 | `Store` | 独立 |
| `secret` | 凭据加密 | `Vault` | 依赖配置 |
| `auth` | 会话与密码 | `Store` | 依赖 secret |
| `store` | 迁移与连接池 | `postgres.Migrate`、`Pool` | 基础 |
| `recordproxy` | egressd 的记录与转发 | `Proxy` | 依赖 traffic/blob |
| `blob` | 内容寻址存储 | `Store.Put`/`Get` | 基础 |
| `oast` | 带外检测（SSRF 回调） | `Provider` | 依赖 recordproxy |
| `browsermcp` | 浏览器 MCP 客户端 | `Manager` | 依赖 mcpclient |
| `mcpclient` | MCP 协议 | `Client` | 独立 |
| `assetimport` | 批量资产导入 | `Parse`/`Authorize` | 依赖 task |
| `enrich` | 资产富化 | `Enricher` | 依赖 tool |
| `business` | 业务场景 | `Store` | 依赖 task |
| `correction` | 事实纠错 | `Store` | 依赖 task |
| `retest` | 复测 | `Store` | 依赖 finding/traffic |
| `report` | 报告生成与导出 | `Builder` | 依赖 finding/task/blob |
| `system` | 系统指标 | `Store` | 基础 |
| `identity` | UUID 生成 | `NewID()` | 基础 |
| `config` | 配置解析 | `Load()` | 基础 |
| `webui` | 前端资源托管 | `Handler` | 基础 |
| `enrich` | 资产富化（DNS/证书/指纹） | `Enricher` | 依赖 tool |
| `business` | 业务场景登记 | `Store` | 依赖 task |
| `system` | 系统指标与自检 | `Store` | 基础 |

**边界规则**：
- `agent` 不直接写 SQL，除少量调度状态（`planner_wakes`、`worker_leases`、`agent_runs`）外都经 `task`/`finding`/`review`/`experience` 的 Store。
- `tool` 不感知 Planner，只按 `Call` 执行，路由与上下文由 `agent` 提供。
- `api` **不调用** `dispatcher.Execute`（真正的工具执行只发生在 Worker Run 内），但会复用 `tool` 包的类型与存储接口——例如 `internal/api/phase4.go` 的 `httpIdentityStore()` 返回 `tool.HTTPIdentityStore`。
- `policy` 不依赖任何业务包，保证 Scope 判定可单测。

---

## 三、关键数据结构

### 3.1 数据库（90 张表，按域分组）

| 域 | 表 | 说明 |
| --- | --- | --- |
| **组织与用户** | `organizations` `users` `sessions` `audit_log` | 多租户基础 |
| **任务** | `tasks` `task_goals` `task_scopes` `task_constraints` `task_assertions` `task_conflicts` `task_budgets` `task_reports` `task_conversation` `task_hints` `task_skills` `task_capabilities` `task_http_identities` `task_agent_profile_routes` `task_llm_chain` `task_strategy_state` `task_asset_links` | 任务配置与状态 |
| **意图与执行** | `task_intents` `intent_dependencies` `intent_leads` `task_todos` `agent_runs` `agent_messages` `agent_context_digests` `worker_leases` `worker_run_budgets` `worker_observations` `worker_steers` `planner_wakes` `scheduler_capacity` `strategy_dispatch` `strategy_reviews` `exploration_scores` | 方向、运行、预算、唤醒 |
| **探索图** | `exploration_nodes` `exploration_edges` `exploration_anchors` `fact_revisions` `goal_proofs` | 推理层（假设/事实/排除） |
| **资产图** | `assets` `artifact_bindings`(关联) | 客观层（域名/IP/端口/端点） |
| **工具与流量** | `tool_calls` `tool_approvals` `tool_bindings` `tool_intercept_rules` `tool_description_overrides` `custom_http_tools` `traffic` `blobs` `browser_observations` | 调用、审批、策略、流量、内容寻址 |
| **源码** | `source_snapshots` `source_files` `finding_sources` `finding_source_quotes` | 白盒依据 |
| **发现与证据** | `findings` `evidence_snapshots` `evidence_bindings` `evidence_artifacts` `finding_assets` `finding_reviews` `retests` `retest_evidence` | 结论与可复核证据 |
| **能力与经验** | `experience_entries` `experience_deliveries` `experience_uses` `experience_jobs` | 自进化 |
| **场景与业务** | `business_scenarios` | 业务纵深 |
| **模型** | `llm_profiles` `llm_default_chain` `llm_attempts` `prompt_templates` `active_prompt_templates` | 模型与提示词 |
| **外部集成** | `mcp_servers` `mcp_tools` `mcp_proxy_tokens` `proxy_tokens` `secret_values` `skills` `run_loaded_skills` `ssrf_canaries` `ssrf_canary_hits` | MCP、凭据、技能、带外 |
| **事件与通知** | `domain_events` `event_consumptions` `notification_outbox` `activities` `system_metadata` `schema_migrations` | 事件总线与通知 |

### 3.2 关键表结构要点

**`tasks`**（`000001`+）：`status`（draft/queued/running/paused/completed/failed/cancelled/timeout）、`version`（乐观锁）、`deadline_at`、`settling_at`、`max_intents`、`archived`、`created_by`、`organization_id`。

**`task_intents`**：`objective`、`success_criteria`、`dedup_key`（防同方向重复）、`priority`、`budget_*`（4 个）、`status`、`attempt`/`max_attempts`、`terminal_reason`（13 值：completed / max_turns / budget_denied / timeout / model_error / prompt_too_long / approval_pending / out_of_scope / tool_blocked / tool_unsupported / interrupted / stopped / paused，见 `internal/agent/terminal.go`）、`contract`（surface/action/invariant/identity_context）。

**`exploration_nodes`**：`kind`（intent/todo/fact/digest/anchor）、`state`、`summary`、`detail`、`confidence`、`polarity`（observed/negative）、`source_intent_id`、`run_id`、`tool_call_id`。事实节点的三条写入路径见 `tool/fact_write.go`、`agent/engine.go`、`agent/scheduler.go`，统一经 `agent/factdedupe.go` 合并。

**`findings`**：`fingerprint`（sha256(org+assetKey+vulnFamily+normalizedLocation)）、`status`（draft/confirmed/fixed）、`review_state`（pending/verified/not_reproduced/needs_evidence/unverifiable）、`evidence_version`、`version`。

**`finding_reviews`**：`state`、`verdict`、`baseline_id`/`proof_id`/`control_id`（三条 fact）、`attempts`、`source_intent_id`、`review_intent_id`。

**`worker_run_budgets`**：`max_model_rounds`/`max_tool_calls`/`max_tokens`/`max_seconds` + `*_used`，`reason`。

**`tool_calls`**：`idempotency_key`、`name`、`input`、`status`、`output`、`scope_version`、`run_id`/`intent_id`/`task_id`。

---

### 3.3 五个薄包的实际实现

| 包 | 文件 | 关键接口 | 行为要点 |
| --- | --- | --- | --- |
| `assetimport` | `parser.go` | `Parse(Input) ([]Asset, error)`、`inferKind`、`allowedKind` | 支持 ScopeSentry JSON 与通用 CSV；拒绝含凭据的 URL 与歧义行；kind 由值推断（域名/IP/URL） |
| `enrich` | `enrich.go` | `Enricher.Enrich(ctx, raw, scopes, version)`、`tlsInfo`、`technologies` | 只对 Scope 内目标发起网络请求（`TestEnrichOutOfScopeSkipsNetwork`）；抓 server/header 技术指纹与证书元数据；`htmlText` 去标签 |
| `webui` | `embed.go` | 嵌入 `web/out` 静态资源 | 前端构建产物随二进制发布，无独立 web 容器也能量 |
| `system` | `readiness.go` | `Readiness.Checks(ctx) map[string]Check`、`AllUp` | 检查数据库 Ping 与可写目录；`Check` 含 name/ok/detail |
| `business` | `scenario.go` | `Store.Save`、`ListByTask`、`cleanList` | 业务场景（注册/登录/下单等）按任务登记，列表去重且限长 |

### 3.4 前端结构

`web/` 是 Next.js 16 App Router，**页面是薄壳，逻辑在组件**：

- 页面：`web/app/{page,tasks,task,findings,assets,tools,models,approvals,conversation,system,login,tasks/new}/page.tsx`（7–34 行）
- 组件：`web/components/wb/` 19 个（`Dashboard`、`TaskWorkbench`、`Findings`、`Timeline`、`IntentTree`、`Inspector`、`Traffic`、`Approvals`、`Assets`、`Tools`、`Models`、`System`、`TaskCreate`、`TasksList`、`Composer`、`Rail`、`SettingsTab`、`tabs`、`Login`）
- 数据访问：`web/lib/api.ts` 的 `api<T>(path)` 统一拼 `/api/v1` 并带 Cookie；`web/components/wb/types.ts` 定义前端类型；`format.ts` 负责时间/字节格式化
- 页面与接口的映射通过组件内 `api("/tasks")` 等调用完成，例如 `findings/page.tsx` 先取 `/tasks` 列表再进 `Findings`

## 四、核心链路

### 4.1 任务推进（Engine.Advance）

```
Advance(orgID, actorID, taskID)
  ├─ 取任务详情（task.Store.Get）
  ├─ 若 draft → 需 start
  ├─ 若 running → 等 Scheduler
  └─ 若 queued → runDecomposer → insertIntents → runWorker × N
```

代码：`internal/agent/engine.go` 的 `Advance`（约 200-300 行），内部持 `pg_advisory_lock(731, hashtext(taskID))` 防并发推进。

### 4.2 调度（Scheduler）

| 函数 | 频率 | 职责 |
| --- | --- | --- |
| `ClaimPlanner` | 每次 tick | 领取到期 `planner_wakes`，加 lease 与 fence |
| `RunPlanner` | 被领取后 | 组装上下文 → 调模型 → `insertIntents` → 更新 `planner_wakes` |
| `ClaimWorker` | 每次 tick | 领取 `open` 意图，建 `agent_runs` + `worker_run_budgets` |
| `FinishWorker` | Worker 结束 | 写 observation/facts、更新意图终态、`terminal_reason` |
| `Reconcile` | 每次 tick | 回收过期 lease、deadline 进入收尾（`settling_at`）并落终态、token 告警、**完成判定** |
| `CompactCold` | 每 30 秒 | 把长 transcript 的冷段压成 `agent_context_digests` 一行；请求路径只做替换 |
| `PumpEvents` | 每次 tick | 消费 `domain_events` → 唤醒 Planner；`finding.reviewed` 触发经验提案 |

代码：`internal/agent/scheduler.go`，主循环在 `cmd/server/main.go` 的 ticker。

### 4.3 Planner 上下文（决定方向质量）

`RunPlanner` 组装（`scheduler.go` 约 1000-1040 行）：

| 字段 | 来源 | 作用 |
| --- | --- | --- |
| `experiences` | `experience.Deliver` | 历史经验（最多 3 条） |
| `graph` | `compactGraph`（80 节点、detail 300 字、total/shown/omitted） | 推理图窗口 |
| `intents` | `ListIntents` | 已有方向与状态 |
| `todos` | `ListTodos` | 草稿本 |
| `coverage_gaps` / `coverage_note` | `coverage` 包 | 覆盖提示 |
| `intent_budget` | `tasks.max_intents` + 已建方向数 | 剩余方向额度 |
| `asset.query`（工具） | `internal/assetquery` + `task_scopes` | 只读过滤表达式选目标：`kind`/`value`/`tech`/`server`/`title`/`status`/`port` 等字段，值全部参数化；范围 = 本任务资产 ∪ 同组织内落在本任务授权范围内的历史资产（`from_earlier_task`）；`port` 由 `asset.upsert` 从规范键解析 |
| `open_leads` / `lead_rule` | `strategy` | 评分选出的线索 |
| `weak_negatives` | 查 detail 含试探词的 observed fact | 避免把弱观察当排除 |
| `hints` | `task_hints` 最近 5 条 | 人工战略指示 |
| `methodology` / `methodology_note` | `inferMethodology` | 主攻面（api/web/internal/mobile） |
| `contract_hint` | 静态 | 要求每个 intent 附 surface/action |
| `terminal_hint` | `terminalHintFor(intents)`：只列本任务已出现的原因 + 各自的重派建议 | 告知为何方向结束、下一步该重派还是换法 |
| `exploration_frozen` | `tasks.exploration_frozen` | 人工冻结：不再派发新方向（`insertIntents` 硬拦截） |
| `budget_policy` / `worker_budgets` | `budget.go` | 预算规则与各 Run 用量 |

### 4.4 工具执行（Dispatcher.Execute）

```
校验入参 → 幂等查重 → 运行态校验 → 拦截规则
  → 预算预留 → 执行 → 落流量/Blob → 更新 tool_calls
```

异常分支（`dispatcher.go`）：
- 输入 >1MiB / 幂等键长度不符 → `ErrInvalid`
- 同幂等键但入参/归属不同 → `ErrConflict`
- 历史状态 running → `ErrInProgress`；failed/blocked → `ErrToolBlocked`
- 运行态不符（task/intent/run 非 running）→ `ErrConflict`
- 预算行缺失或超时 → `ErrWorkerBudgetExhausted`
- 拦截规则 deny → 直接返回带原因的 Outcome

### 4.5 复核闭环

见 `requirements.md` 4.4。代码路径：
`finding_report.go` → `review.CreateForFinding` → 复核意图 → Worker → `review_verify.go` → `review.Submit` → `notification_outbox` + `finding.reviewed` → `scheduler.PumpEvents` → `captureExperience` → `experience.Propose`。

### 4.6 经验投递

`Deliver`（`experience.go`）：
1. 汇总任务标题/描述/目标/意图文本 → `terms()` 提取中英文词；
2. 取同组织 `state='ready'` 且未过期的经验（排除本任务来源）；
3. 标签与标题词做交集；交集为空时最多收 3 条最近经验（`recent` 标记）；
4. 写 `experience_deliveries` 并返回条目。

调用点有两处，对应两种消费者：

| 阶段 | 调用位置 | 消费者 | 用途 |
| --- | --- | --- | --- |
| `planning` | `engine.go` 两处 planner 上下文 | Planner | 方向参考；附 `experience_note` 说明「方法可以借，结论不能借」 |
| `worker` | `worker_tools.go` 的 contextMap | Worker | 可执行的方法；配 `workerExperienceRule` 说明 adopt / feedback 的门槛 |

**闭环**：`Propose`（confirmed finding）→ `Deliver`（planning + worker）→ `Adopt`（需本意图的适用性 fact）→ `Feedback`（helpful 需采用后新取得的三条证据；contradicted 写入 `validation_note`，3 个不同任务反证后转 `needs_review`）→ 下一轮投递带上反证原因。

---

## 五、设计决策

| 决策 | 选择 | 理由 | 代价 |
| --- | --- | --- | --- |
| **双图分离** | 资产图（客观）+ 探索图（推理） | Planner 不会把"猜的"当"已知的"；资产可复用，推理可推翻 | 两套图需同步锚点（`exploration_anchors`） |
| **意图级预算** | 每 Intent 独立 Run + 预算 | 一个方向失败不污染其他；成本可归因 | 方向拆细后调度开销增加 |
| **证据优先** | 发现必须绑本 Run 的真实观察 | 结论可复核，模型无法编造 | 复核需要额外一次独立取证 |
| **幂等工具调用** | `idempotency_key` + 入参哈希 | 重试不产生重复流量与重复证据 | 每次调用要查一次历史 |
| **事件总线** | `domain_events` + `event_consumptions` | Planner 唤醒、经验沉淀、通知解耦 | 需要消费者去重 |
| **用时间与方向数封顶，token 只告警** | `tasks.deadline_at` + `tasks.max_intents` + `task.token_alert` | token 消耗随模型/页面体积/重试次数波动一个数量级，事前不可知；时间与方向数是可预测、可解释的上限 | 到点进入收尾并落 `completed`/`timeout`；方向数到顶后只能收尾，不能再开新面 |
| **复核独立意图** | 复核不共用发现意图的会话 | 防止"自己验自己" | 多一次模型调用成本 |
| **经验投递宽松** | 匹配失败也投最近 3 条 | 跨语言/同义表达下精确匹配不可靠 | 可能投不相关经验，靠 Planner 判断 |
| **方法论推断** | 从方向文本推断而非要求模型输出 | 模型不遵守额外字段 | 推断规则需维护 |
| **工具描述可覆盖** | 组织级 `tool_description_overrides` | 运维能写"什么时候别用"而不改代码 | 描述与实际行为可能不一致 |

---

## 六、扩展点

| 扩展点 | 方式 | 代码 |
| --- | --- | --- |
| **新工具** | 在 `builtinSpecs` 注册 + `dispatcher` 加 case | `internal/tool/specs.go`、`dispatcher.go` |
| **自定义 HTTP 工具** | `PUT /api/v1/custom-tools/{name}`，走同一调度 | `internal/tool/custom.go` |
| **MCP 工具** | 注册 server → discover → 工具以 `mcp__` 前缀出现 | `internal/mcpclient`、`mcp_servers` |
| **技能** | 放 `skills/` 或 API 创建，`skill.load` 读入 | `internal/skill` |
| **提示词** | `PUT /api/v1/agent-prompts/{role}` 覆盖 | `prompt_templates` |
| **模型链** | 组织默认链 + 任务级覆盖 + 角色级路由 | `llm_profiles`、`task_llm_chain`、`task_agent_profile_routes` |
| **拦截规则** | `tool_intercept_rules`（allow/deny/ask + 优先级 + 超时） | `dispatcher.evaluateIntercept` |
| **业务场景** | `POST /tasks/{id}/scenarios` 登记业务对象 | `internal/business` |
| **带外检测** | `TIANFA_OAST_PROVIDER=webhook|dnslog` | `internal/oast` |

---

## 七、部署与运行关系

### 7.1 进程

| 进程 | 镜像/来源 | 端口 | 依赖 |
| --- | --- | --- | --- |
| `server` | `Dockerfile` / `build/Dockerfile.app` | 8080（内部） | PostgreSQL、egressd、browserd |
| `egressd` | `build/Dockerfile.egressd` | 8888 | Blob 目录 |
| `browserd` | `build/Dockerfile.browser-mcp` | 由 compose 内部 | 无 |
| `postgres` | `postgres:16` | 5432 | 卷 |
| `web` | `web/` 构建产物 | 由 server 托管 | server |

### 7.2 compose 拓扑

```
compose.yaml（生产）
  ├─ postgres  卷持久化
  ├─ app       ← 挂 egressd.sock、blob 目录
  ├─ egressd
  └─ web

compose.lab.yaml（实验，叠加）
  ├─ TIANFA_LAB_ALLOW_PRIVATE=1  允许私网
  ├─ TIANFA_DEFAULT_TASK_HOURS=24
  └─ lab-juice 等靶场服务
```

### 7.3 数据流

```
Worker → dispatcher → http.* → egressd（记录）→ 目标
                                  ├─ traffic 元数据 → PostgreSQL
                                  └─ 请求/响应正文 → Blob（内容寻址）
Worker → bash.run → 一次性容器 → 输出 → Artifact → Blob
Worker → browser.run → browserd → 截图 → Blob
```

### 7.4 启动顺序与恢复

1. `postgres` 就绪 → `server` 跑迁移（`internal/store/postgres/migrate.go`）；
2. `server` 启动 ticker（默认 1s）：`Reconcile` → `ClaimPlanner` → `ClaimWorker` → `PumpEvents` → `drainNotifications`；
3. 崩溃恢复：`worker_leases` 过期回收，`planner_wakes.pending` 重新唤醒，`agent_runs` 标 `interrupted` 后可重跑；
4. 任务级 `deadline_at`、`max_intents` 与 `token_alerted` 在 `Reconcile` / `insertIntents` 中持续检查。

---

## 八、已知边界与风险

| 项 | 现状 | 影响 |
| --- | --- | --- |
| fact 重复 | 三路径已统一去重（`factdedupe.go`） | 并发下仍可能漏（无唯一索引） |
| 复核预算 | 8 轮/12 工具，两次失败置 `unverifiable` | 复杂复核仍可能未完成 |
| 方法论推断 | 正则匹配方向文本 | 混合面目标可能推断偏差 |
| 经验投递 | 匹配失败回退最近 3 条 | 可能投不相关经验 |
| 工具描述覆盖 | 只影响 `SpecsForRun` 与 worker context | native 模式以外的提示词未同步 |
| 归档 | 仅列表过滤，无 UI 入口 | 需要 API 调用 |
| 时间分配 | 评分与专项配额在跑 | 效果未量化 |
| 浏览器 MCP | 依赖外部镜像 | 无镜像时 `browser.*` 不可用 |

---

## 八点五、OpenAPI 契约与代码的差异

`cmd/openapi` 生成 `api/openapi.yaml`（92 条路径），但**契约落后于代码**：

| 代码有、契约缺 | 说明 |
| --- | --- |
| `POST /tasks/{id}/hints`、`GET /tasks/{id}/hints` | M7 新增，未进 OpenAPI |
| `POST /tasks/{id}/assets:import` | 批量导入，未进 OpenAPI |
| `POST /tasks/{id}/scope:validate` | 范围预校验，未进 OpenAPI |
| `POST /findings/{action}`、`POST /retests/{action}` | 动作后缀形式，契约未展开 |

| 契约有、代码参数名不同 | 说明 |
| --- | --- |
| `/approvals/{id}` vs 代码 `{action}` | 同一路由，参数名不一致 |
| `/tasks/{id}/intents/{intent}` vs `{action}` | 同上 |
| `/tasks/{id}/todos/{todo}` vs `{action}` | 同上 |

**`cmd/openapi -check` 会校验契约是否为最新**，可作为 CI 门禁，但目前这 3 条真实缺失说明它没被纳入流程。

## 九、阅读路线（给新同学）

1. 先读 `README.md` 的"一条链"与"架构"两节，建立整体印象；
2. 读 `internal/task/store.go` 的 `Create`/`Start`/`Graph`，理解任务与图；
3. 读 `internal/agent/engine.go` 的 `Advance`，理解一次推进做了什么；
4. 读 `internal/agent/scheduler.go` 的 `RunPlanner`/`ClaimWorker`/`Reconcile`，理解调度循环；
5. 读 `internal/tool/dispatcher.go` 的 `Execute`，理解一次工具调用的全部校验；
6. 读 `internal/tool/fact_write.go` 与 `finding_report.go`，理解结论如何落库；
7. 读 `internal/review/review.go` 的 `Submit`，理解复核为什么需要三条新事实；
8. 读 `internal/experience/experience.go` 的 `Propose`/`Deliver`，理解自进化闭环；
9. 最后读 `internal/api/phase1.go` 的 `routes`，把接口与上面的机制对应起来。
