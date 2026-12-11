# 天罚（TianFa）需求文档

> 版本：v0.1.1 · 依据：`README.md`、`docs/design/*`、`internal/**`、`web/**` 实际代码
> 读者：未参与本项目的开发/测试/运维人员。本文描述"系统应当满足什么"，实现细节见 `architecture.md` 与 `api.md`。

---

## 一、业务背景

### 1.1 问题

授权安全团队做漏洞挖掘时，常见状态是：

- 侦察、验证、取证、出报告分散在多个工具与人的记忆里，**结论无法回溯**；
- 一个目标做了几十次请求，**说不清哪次是基线、哪次是证据**；
- 模型或人"觉得"某处有漏洞，**但没有可复核的最小验证**；
- 多人协作时，**谁在哪个方向做了什么**无法审计。

### 1.2 定位

天罚是一套**面向授权目标的自主漏洞挖掘平台**：给定目标与 Scope，系统拆解方向、并行执行真实工具、把资产/探索/流量/证据/发现写进同一条可追溯链路，最终产出经过复核的报告。

核心主张（`README.md` "设计取向"）：

| 主张 | 含义 | 代码落点 |
| --- | --- | --- |
| **证据优先** | 结论必须来自真实工具结果，不可由模型复述 | `internal/tool/dispatcher.go` 的 `Call`/`Outcome`；`internal/finding/store.go` 的证据绑定 |
| **双图血缘** | 资产图存客观事实，探索图存推理过程 | `assets` / `asset_links` 表；`exploration_nodes` / `exploration_edges` 表 |
| **可暂停可纠偏** | 方向（Intent）级调度，不是单一长任务 | `task_intents` 表；`internal/agent/scheduler.go` |
| **预算治理** | 每方向独立预算，按证据增量续期 | `worker_run_budgets`、`task_budgets`；`internal/agent/budget.go` |

### 1.3 使用边界

- 只允许在**已获书面授权**的目标上使用（`README.md` 顶部 WARNING）。
- 平台在工具边界强制执行 Scope（`internal/policy`、`internal/tool/dispatcher.go` 的 `evaluateIntercept`），但**授权判断由使用者负责**。
- 实验模式（`TIANFA_LAB_ALLOW_PRIVATE=1`）才允许访问内网/回环地址，见 `internal/config/config.go`。

---

## 二、角色

| 角色 | 能做什么 | 代码中的权限判定 |
| --- | --- | --- |
| **管理员 admin** | 用户管理、模型配置、策略、全部任务 | `internal/api` 各 handler 的 `principal(w, r, "admin", ...)` |
| **操作员 operator** | 创建/启动/暂停任务、补充身份、复核发现、导出报告 | 同上，含 `"operator"` |
| **复核员 reviewer** | 管理任务 HTTP 身份（`/tasks/{id}/http-identities*`），参与发现复核 | `internal/api/http_identities.go:14` 的 `principal(w, r, "admin", "operator", "reviewer")` |
| **观察者 viewer** | 只读：任务、图、流量、发现、报告 | `principal(w, r, "admin", "operator", "viewer")` |
| **自动化角色**（非人类） | | |
| └ Decomposer | 把用户目标拆成方向 | `internal/agent/engine.go` 的 `runDecomposer` / `runRole(..., "decomposer", ...)` |
| └ Planner | 决定下一批方向、评估目标达成 | `internal/agent/scheduler.go` 的 `RunPlanner` |
| └ Worker | 在单个方向内调用工具、产出观察与发现 | `internal/agent/worker_tools.go` 的 `runWorker` |
| └ Counter Planner | 复查被排除的判断 | `internal/agent` 的 counter 角色；`internal/strategy` 评分 |
| └ Reviewer | 独立复核 Finding | `internal/review/review.go` 的 `CreateForFinding` + `Submit` |
| └ Rigger（reviewer 角色的人类） | 为任务补充登录身份 | `internal/api/http_identities.go` |

---

## 三、功能范围

功能按"一条链"组织（`README.md` "一条链"），每一环都有明确输入输出与约束。

### 3.1 任务与范围管理

| 功能 | 需求描述 | 实现位置 |
| --- | --- | --- |
| 创建任务 | 输入标题、目标描述、目标（goals）、Scope 条目、执行策略 | `POST /api/v1/tasks` → `internal/api/phase1.go` 的 `createTask` → `internal/task/store.go` 的 `Create` |
| 范围条目 | 支持 `service`/`host`/`endpoint`/`url` 等 kind，允许/拒绝两种 effect | `task_scopes` 表；`internal/task` 的 Scope 校验 |
| 范围校验 | 启动前可预校验 URL 是否落在 Scope 内 | `POST /api/v1/tasks/{id}/scope:validate` → `phase1.go` |
| 目标（Goal） | 一个任务可有多个可判定目标，Planner 据此判断完成 | `task_goals` 表；`scheduler.go` 的 `activeGoals` 查询 |
| 约束（Constraint） | 自然语言限制，含指代时自动展开到具体 Scope 值 | `task_constraints` 表；`internal/task/store.go` 的 `ExpandConstraint` / `expandPronouns` |
| 战略提示（Hint） | 操作员给 Planner 的长期指示，最近 5 条进入规划上下文 | `task_hints` 表；`internal/agent/hints.go` 的 `AddHint` / `recentHints` |
| 归档 | 完成的任务从列表移走但数据保留 | `tasks.archived`；`internal/task/store.go` 的 `Archive` |

**边界与异常**：
- 任务创建后处于 `draft`，必须 `POST /api/v1/tasks/{id}:start` 才进入 `queued/running`（`task.Start`，带版本校验，冲突返回 409）。
- 无 Scope 的任务不允许启动（`internal/task/store.go` 的 `Start` 校验）。
- 约束文本超过 2000 字被拒（`phase1.go` 的 `addConstraint`）。

### 3.2 侦察与工具执行

| 功能 | 需求描述 | 实现位置 |
| --- | --- | --- |
| HTTP 请求 | 单请求、不自动跟随重定向、可带任务身份（`auth_profile_id`） | `internal/tool/http_exchange.go`、`http_read`、`http_replay` |
| 任务身份 | 身份存 `task_http_identities`，请求时按 id 注入 Cookie/Header | `internal/tool/http_identity.go` |
| 命令执行 | 在一次性容器内跑 `bash.run`，输出落 Artifact | `internal/tool/bash.go`；`internal/sandbox` |
| 浏览器 | 通过 browser MCP 驱动真实浏览器，截图落 Blob | `internal/tool/browser_run.go`、`internal/browsermcp` |
| 源码快照 | 拉取文件/目录快照，供白盒分析 | `internal/tool/source.go`；`source_snapshots`、`source_files` |
| 流量回看 | 按 host/path/状态码检索，取正文分片 | `internal/tool/traffic_tools.go`、`traffic_coverage.go` |
| 资产登记 | 把真实请求过的端点写进资产图 | `internal/tool/asset_enrich.go`；`assets`、`asset_links` |
| 浏览器接管 | 操作员可接管任务浏览器会话：帧流查看视口、回放鼠标与键盘事件、交还后 Worker 继续；接管期间 Worker 的浏览器调用直接失败而非排队；人的请求同样过 Scope 与录制 | `cmd/browserd`（`/frame` `/input` `/takeover` `/release`）；`internal/api/browser_takeover.go`；`recordproxy.TokenStore.IssueTakeover` |
| 二进制静态分析 | 拿到编译产物后可在沙箱内做结构识别、字符串与导入提取、符号与反汇编；结论必须绑定样本 sha256 与函数地址，不提供反编译 | `skills/binary-analysis/SKILL.md`；沙箱镜像 `file` / `binutils` / `sqlite`；`bash.run` |
| 资产查询 | Planner 用只读过滤表达式选目标（`kind=endpoint AND tech~nginx`、`port=8080`、`status>=400`），不必拉全量再自己筛；**同时覆盖同组织内、落在本任务授权范围内的历史资产**（结果标 `from_earlier_task`），避免同目标重复发现；端口在 `asset.upsert` 时由规范键解析写入 | `internal/assetquery`；Planner 工具 `asset.query`；`task.assetPort` |
| 自定义工具 | 用户定义的 HTTP 工具，走同一调度与审计 | `internal/tool/custom.go`；`custom_http_tools` |
| MCP 工具 | 外部 MCP server 的工具经代理接入 | `internal/tool/*` + `internal/mcpclient`；`mcp_servers`、`mcp_tools` |

**边界与异常**（`internal/tool/dispatcher.go` 的 `Execute`，逐条对应代码）：
1. `browser.run` 在浏览器已启用时拒绝走旧路径（返回 `task.ErrInvalid`）。
2. 输入为空、超过 1 MiB、幂等键长度不在 8..240 → 拒。
3. **幂等**：同 `idempotency_key` 重复调用，若工具名/入参/任务/意图/组织任一不同 → 409；已成功直接返旧结果；仍在跑返回 `ErrInProgress`；已失败/阻断返回 `ErrToolBlocked`。
4. **运行态**：必须存在 `agent_runs.role='worker' AND status='running'`，且任务与意图均为 `running`，否则 409。
5. **拦截规则**先于内置策略执行（`evaluateIntercept`），命中 deny/ask 时阻断。
6. **预算**：`worker_run_budgets` 行不存在或超时 → `ErrWorkerBudgetExhausted`（提示可用 `budget.extend`）。

### 3.3 假设与最小验证

| 功能 | 需求描述 | 实现位置 |
| --- | --- | --- |
| 假设规划 | 按漏洞族生成候选与三步验证路径 | `internal/tool/discovery.go` 的 `discovery.plan` |
| 三面对比 | 基线与探针与负对照的结果对照 | `discovery.compare`；`goal_proofs` 表 |
| 事实写入 | 每次观察到的事实落库，否定结论需两条独立证据 | `internal/tool/fact_write.go` |
| 事实纠错 | 旧事实被新证据推翻时保留修订历史 | `internal/tool/fact_correct.go`；`fact_revisions` 表 |
| 能力登记 | 拿到身份/角色/租户等能力后自动派发"登录后增量测绘" | `internal/tool/capability.go` → `internal/capability/capability.go` 的 `Publish`（内部创建 follow-up 意图） |

**规则约束**（`fact_write.go` 逐行可查）：
- `polarity=negative` 需 ≥2 条本 Run 证据，且 `detail` ≥20 字；否则报错并提示改用 `polariy=observed` 记录单次弱观察。
- 证据必须属于本 Run 且已成功（`owned != len(evidence)` → 拒）。
- **同源事实合并**：同 `task_id + kind=fact + polarity + summary` 已存在时，追加 `[再次确认]` 并连边，不新增节点（`internal/agent/factdedupe.go`）。

### 3.4 证据与发现

| 功能 | 需求描述 | 实现位置 |
| --- | --- | --- |
| 发现上报 | 标题、类型、位置、严重度、影响、复现步骤、观察结果、建议 | `internal/tool/finding_report.go` |
| 证据绑定 | 把流量/截图/源码行/文件绑定到发现，带角色（baseline/proof/control） | `evidence_bindings`、`evidence_snapshots`、`finding_source_quotes` |
| 指纹去重 | 同组织+资产+漏洞族+归一化位置 → 同一指纹，重复上报走更新 | `internal/finding/fingerprint.go` 的 `findingFingerprint` / `normalizeFindingLocation` |
| 严重度 | CVSS 3.1 向量与分数必须一致 | `internal/finding` 的 CVSS 校验 |
| 复核 | 独立意图重新取三条新事实，给出 verified/not_reproduced/needs_evidence | `internal/review/review.go` 的 `CreateForFinding` / `Submit`；工具 `review.verify` |
| 复测 | 新旧观察对照，判断漏洞是否仍成立 | `internal/retest`；`retests`、`retest_evidence` |

**规则约束**：
- `finding.report` 的 `evidence_ids` 必须是**本 Run** 的 tool_call id（`finding_report.go` 校验）。
- 复核的 baseline/proof/control **必须是本复核意图新产生的 confirmed fact**（`review.Submit` 的 `kind='fact' && state='confirmed' && source_intent_id=intentID` 校验）。
- 复核 verified 时，`findings.status` 置 `confirmed`（`review.Submit` 同事务）。
- 指纹归一化会剥离 location 里的中文注释，避免同一漏洞多种写法产生多条记录（`normalizeFindingLocation`）。

### 3.5 经验沉淀（自进化）

| 功能 | 需求描述 | 实现位置 |
| --- | --- | --- |
| 提案 | verified 的发现自动生成可迁移经验（标题、标签、步骤、前提、成功/失败条件） | `internal/experience/experience.go` 的 `Propose`；由 `scheduler.PumpEvents` 在事务提交后**异步**触发（goroutine + 30 秒超时，不阻塞事件泵） |
| 投递 | 规划阶段与 Worker 阶段都投递，最多 3 条；Worker 拿到的是可执行的方法，Planner 拿到的是方向参考 | `Deliver(stage=planning|worker)`；`agent/worker_tools.go` 写入 `experiences` |
| 采纳与反馈 | Worker 先用本意图产出的 confirmed fact 证明前提成立，再 adopt；采用后按结果回填 helpful / inconclusive / not_applicable / contradicted | `experience.adopt` / `experience.feedback`；`experience_uses` 表 |
| 反证留痕 | contradicted 时把原因写入条目 `validation_note`，下一次投递可见；3 个不同任务反证后条目转 `needs_review` | `Feedback` |
| 启用/停用 | 操作员可关闭某条经验 | `PUT /api/v1/experiences/{id}` |

**规则约束**：
- 至少两步可迁移方法，否则拒绝提案（`len(cleanSteps) < 2`）。
- 文本经 `safeText` 过滤，禁止含目标 URL 或凭据。
- 投递匹配：标签与标题词对任务标题/描述/目标/意图做交集；匹配为空时回退最近 3 条（可靠性优先于精确性）。
- 事件驱动：`finding.reviewed`（verdict=verified）由 `scheduler.PumpEvents` 消费并调 `Propose`（`internal/agent/scheduler.go` 的 `captureExperience`）。
- 采用门槛：条目必须是 `ready` 且版本一致，且本任务已收到过该条投递；适用性证明必须是本意图产出的 confirmed fact，否则 `Adopt` 拒绝。
- 反馈门槛：`helpful` 要求 baseline / proof / control 三条互不相同的 confirmed fact，且产生时间晚于采用时间。
- 角色分工：Planner 只能读到经验，不能采用；采用是 Worker 动作。规划上下文附 `experience_note` 说明「方法可以借，结论不能借」。

### 3.6 报告与审计

| 功能 | 需求描述 | 实现位置 |
| --- | --- | --- |
| 报告生成 | 按任务/发现组织 JSON、Markdown、证据 ZIP | `internal/report`；`task_reports` 表；`GET/PUT /api/v1/tasks/{id}/report`、`/export` |
| 审计日志 | 登录、任务操作、资产导入、策略变更等落 `audit_log` | `internal/api/phase4.go` 的 `auditAssetImport` 等 |
| 统一活动流 | 用户/agent/工具/系统事件按时间线展示 | `domain_events` 表；`GET /api/v1/tasks/{id}/activities`、`/events` |

---

## 四、核心流程

### 4.1 一条链（Intent → Run → ToolCall → Exchange → Artifact → Finding）

```
用户创建任务(draft)
  → start(queued)
  → Decomposer 拆方向
  → Planner 派发 Intent(open)
  → ClaimWorker 领取 → Run(running) + 预算
  → Worker 调工具 → ToolCall + Exchange(流量) + Artifact
  → fact.write / finding.report
  → 复核意图(独立) → review.verify
  → verified → finding confirmed → 经验提案
  → 报告导出
```

对应代码：
- 状态机：`internal/agent/scheduler.go` 的 `Reconcile`、`ClaimPlanner`、`ClaimWorker`
- 预算：`internal/agent/budget.go` 的 `WorkerBudget`、`GetWorkerBudget`
- 执行：`internal/tool/dispatcher.go` 的 `Execute`

### 4.2 任务生命周期

| 状态 | 进入条件 | 退出条件 | 代码 |
| --- | --- | --- | --- |
| `draft` | 创建 | `:start` 且版本匹配 | `task.Start` |
| `queued` | start | 被 Claim | `ClaimPlanner` |
| `running` | Planner/Worker 领取 | 完成/暂停/失败/取消/进入收尾 | `Reconcile` |
| `running` + `settling_at` | 到达 `deadline_at` | 在跑 run 结束且无 open 方向 → `completed` / `timeout` | `Reconcile` 收尾段 |
| `paused` | 人工暂停、worker 主动请求、规划连续失败 | `:resume` | `scheduler.go` 的 `Reconcile` |
| `completed` | 所有目标达成 + 无 open 意图 + **无 pending 复核** | — | `scheduler.go` 完成判定 |
| `timeout` | 收尾结束时仍有 open 目标 | `:retry`（重新给一个完整时限） | `Reconcile` 收尾段 |
| `running` + 延长 | 操作者 `:extend` 加时或加方向额度 | 继续运行；若正在收尾则撤销收尾并重开被截止停掉的方向 | `agent/extend.go` |
| `failed` / `cancelled` | 人工或不可恢复错误 | `:retry` | `controlTask` |

**关键规则**：
- 有 pending 复核的任务不判完成（`scheduler.go` 完成 SQL 的 `NOT EXISTS(finding_reviews state='pending')`）。
- **到截止时间不再直接暂停**：任务进入 `settling_at` 收尾——未开始的方向关闭（`stopped`）、在跑方向自然结束、排队最后一轮规划判定目标，然后落 `completed` 或 `timeout`。收尾 20 分钟内必然落终态。
- 收尾时仍未完成的复核置 `unverifiable`，避免任务永远卡在"等复核"。

### 4.3 预算与暂停

| 层级 | 粒度 | 上限来源 | 达到后的行为 |
| --- | --- | --- | --- |
| 单次 Run | 模型轮次/工具次数/Token/秒 | `worker_run_budgets` | `exhausted`，可 `budget.extend` |
| **任务方向数** | 全部 Run 累计创建的 Intent | `tasks.max_intents`（默认 50） | `insertIntents` **硬拒新方向** + `task.intent_limit` 事件；已有方向与复核继续 |
| 任务截止时间 | 绝对时间 | `tasks.deadline_at`（未填时按 `TIANFA_DEFAULT_TASK_HOURS` 默认 24 小时） | 进入收尾（`settling_at`）：停派新方向 → 等在跑方向结束 → 最后一轮判定 → `completed` / `timeout` |
| 任务累计 Token | 全部 Run | `TIANFA_TASK_TOKEN_ALERT` | **只发一次 `task.token_alert` 告警，不冻结、不暂停**（token 事前不可知，不作为闸门） |
| 全局并发 | 同时运行的 Planner+Worker | `TIANFA_MAX_CONCURRENT_RUNS`（默认 2） | 排队 |

### 4.4 复核闭环（关键流程）

```
finding.report
  → CreateForFinding：写 finding_reviews(pending) + 复核意图(open)
  → Worker 领取复核意图（独立 Run、独立预算 8 轮/12 工具）
  → 用本方向会话重新请求 baseline/proof/control，各 fact.write
  → review.verify{finding_id, verdict, baseline_fact_id, proof_fact_id, control_fact_id, note}
  → verified: finding.review_state=verified + status=confirmed + 经验提案
     not_reproduced / needs_evidence: 只更新 review_state
  → finding.reviewed 事件 → PumpEvents → experience.Propose
```

**复核预算**（`internal/review/review.go:43-46`）：`reviewBudgetRounds=8`、`reviewBudgetTools=12`、`reviewBudgetTokens=60000`、`reviewBudgetSeconds=240`。

预算耗尽时：复核意图 `terminal_reason=max_turns`，`finding_reviews.attempts+1`；两次后置 `unverifiable`，不再阻塞任务完成。

### 4.5 方向结束原因（13 值，`internal/agent/terminal.go`）

每个方向结束时写一个 `task_intents.terminal_reason`，Planner 据此决定"重派 / 换法 / 放弃"。规划上下文里的 `terminal_hint` **只列本任务已出现的原因**，不刷全量词表。

| 原因 | 含义 | 给 Planner 的建议 |
| --- | --- | --- |
| `completed` | 正常完成并写回事实 | 不要重派 |
| `max_turns` | 轮次/工具/时长预算用完 | 可重派，给足预算 |
| `budget_denied` | 预算在模型调用前就被拒 | 先调大预算，否则同样失败 |
| `timeout` | 任务到截止时间被收尾 | 不要原样重派；新开任务或延长时限 |
| `model_error` | 模型/传输故障 | 确认模型恢复再重派，不能据此判断目标不可行 |
| `prompt_too_long` | 上下文超硬上限 | 拆小方向或换大窗口模型 |
| `approval_pending` | 等人工审批 | 审批通过后再派 |
| `out_of_scope` | 越界被拒 | 永不重派，也不换写法绕过 |
| `tool_blocked` | 策略/拦截拒绝或工具失败 | 换方法 |
| `tool_unsupported` | 工具不可用或模型不支持原生工具调用 | 换模型或换工具 |
| `interrupted` | 进程中断/租约过期 | 可直接重派，先查 trace |
| `stopped` | 人工或规划主动停止 | 不要重派 |
| `paused` | 随任务暂停中止 | 恢复后可重新打开 |

---

## 五、规则约束汇总

| 规则 | 违反时 | 代码 |
| --- | --- | --- |
| 请求必须在 Scope 内 | 工具返回 policy 拒绝 | `internal/policy`、`dispatcher.Execute` |
| 拦截规则优先于内置策略 | deny → `ErrToolBlocked`；ask → 审批 | `evaluateIntercept`、`tool_intercept_rules` |
| 发现必须带本 Run 证据 | 上报被拒 | `finding_report.go` |
| 否定结论需两条独立证据 | 写入被拒并提示 | `fact_write.go` |
| 复核证据必须是本方向新事实 | 提交被拒 | `review.Submit` |
| 经验至少两步 | 提案被拒 | `experience.Propose` |
| 经验不得含目标/凭据 | 提案被拒或字段剔除 | `experience.safeText` |
| 严重度与 CVSS 向量一致 | 上报被拒 | `internal/finding` |
| 归档不删除数据 | 仅列表过滤 | `task.Archive` |

---

## 六、非功能需求

| 维度 | 要求 | 实现 |
| --- | --- | --- |
| **安全** | 私网/回环默认禁止；容器内执行；凭据加密存储 | `internal/config`（`LAB_ALLOW_PRIVATE`）、`internal/sandbox`、`internal/secret` |
| **可追溯** | 每次工具调用、流量、证据、状态变更都有记录 | `tool_calls`、`traffic`、`domain_events`、`audit_log` |
| **幂等** | 同幂等键重复调用不产生副作用 | `dispatcher.Execute` 的 prior 查询 |
| **可恢复** | 进程重启后按 `worker_leases` + `planner_wakes` 续跑 | `Reconcile`、`PumpEvents` |
| **可审计** | 谁在何时做了什么 | `audit_log`、`agent_messages` |
| **可扩展** | 新工具/MCP/技能不改核心 | `specs.go` 注册、`mcpclient`、`skill` |
| **成本可控** | 三层预算 + 证据增量续期 | `budget.go`、`scheduler.Reconcile` |
| **性能** | 图视图上限 80 节点、详情截断 300 字、上下文折叠按字节预算 | `internal/agent/graphview.go`、`compaction.go` |
| **冷热分层** | 老消息由后台压成一条 digest（每 run 每分钟一次、带事务级 advisory lock），请求路径只在接近窗口时换上；边界若会拆散 tool 调用对则拒绝替换并回退到截断阶梯 | `internal/agent/coldgraph.go` |

---

## 七、术语表

| 术语 | 含义 |
| --- | --- |
| Intent（意图/方向） | 一个可独立执行、可暂停的验证方向 |
| Run | 一次角色执行（Planner/Worker/Reviewer 各算一次） |
| ToolCall | 一次工具调用，含入参、状态、输出 |
| Exchange / Traffic | 一次真实 HTTP 请求与响应 |
| Artifact / Blob | 内容寻址的证据文件（响应正文、截图、命令输出） |
| Fact | 一条经工具结果支撑的观察，带 polarity（observed/negative） |
| Finding | 一个待复核的漏洞结论，带指纹与证据绑定 |
| Capability | 已获得的身份/角色/租户等能力，可解锁新面 |
| Experience | 可迁移的方法总结，跨任务投递 |
| Scope | 授权范围，工具执行前逐次判定 |
