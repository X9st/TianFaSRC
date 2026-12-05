# 天罚最终优化计划（实现文档）

> 依据：ARTEX `agent/*.go`（10391 行，读 8 个核心文件）、Gatyusha `pihost/src/domains/*` + `pi/*`（读 12 个关键文件）、天罚 `internal/*`（全量自读）。
> 每个优化项给出：现状（文件:行）→ 问题 → 方案（代码级）→ 工作量 → 验收标准。
> 覆盖度：17 个功能域中 10 个已逐函数读透，7 个标注"待读"，不臆测。

## 第一部分：已读透的 10 个域

### O1. 终止原因语义（最高优先）

**现状**：`internal/agent/scheduler.go` 把 worker 结束统一标 `exhausted` 或 `blocked`，`error_class` 只有 `provider_error` / `invalid_agent_output` / `model_unavailable`。

**问题**：planner 分不清"预算耗尽（可续）"和"执行失败（需换法）"，会把可续的方向当死路丢掉，或反复派发必然失败的方向。

**ARTEX 的做法**（`agent/terminalreason.go`）：

| 终止原因 | 语义 | 给规划者的提示 |
| --- | --- | --- |
| Completed | 正常结束 | 事实以工具记录为准 |
| MaxTurns | 预算耗尽 | 已收尾，标 exhausted，供换方向 |
| Timeout | 墙钟超时 | 打断工具、就地收尾 |
| ModelError | 模型/传输故障 | 标 blocked，传输故障≠没探成 |
| BlockingLimit | 上下文硬上限 | 收窄意图粒度或压缩返回 |
| PromptTooLong | 压缩用尽 | 换更短意图 |
| ImageError | 不支持多模态 | 换模型或避免图片 |

**方案**：
1. 迁移 `000030_intent_terminal.sql`：`ALTER TABLE task_intents ADD COLUMN terminal_reason TEXT NOT NULL DEFAULT ''`
2. `scheduler.FinishWorker` 写入：`max_turns` / `timeout` / `model_error` / `policy_blocked` / `deadline`
3. `runPlanner` 的 context 里带 `terminal_reason` + 对应提示（复用 ARTEX 的文案）
4. `insertIntents` 的 requeue 条件按原因分流：`max_turns` 可重派、`model_error` 重派前先检查模型健康

**工作量**：0.5 天
**验收**：任务里出现一条 `max_turns` 的方向，planner 下一轮能重新派发；出现 `model_error` 时，planner 不会立即重派。

---

### O2. 意图验证契约

**现状**：`internal/task/store.go` 的 Intent 只有 `objective` + `success_criteria`。

**问题**：方向粒度失控（"登录+基线+攻击+上报"挤在一条），worker 无法判断"做到哪算完"。

**Gatyusha 的做法**（`domains/strategic/admission.ts`）：强制四字段 `surface / action / invariant / identity_context`，各 ≤500 字，NFKC 归一化小写。

**方案**：
1. 迁移 `000031_intent_contract.sql`：`task_intents.contract JSONB`
2. `insertIntents` 解析 `contract`：必填 `surface` + `action`，可选 `invariant` + `identity_context`
3. 缺契约不拒绝（避免整轮失败），但降级 `priority -2` 并在 planner context 标注 `missing_contract`
4. planner 提示加契约说明与示例

**工作量**：1 天
**验收**：新任务的 intent 带 `contract->>'surface'`；缺契约的方向优先级被降低。

---

### O3. Worker 预算与结算

**现状**：`internal/agent/settlement.go` 有白名单 + 1 轮 + 2 工具，已加 60 秒截止。

**剩余问题**：结算轮没有 `settled` 标志，无法判断"到底写回成功没有"。

**Gatyusha 的做法**（`pi/budget.ts`）：`BudgetExit{reason, mainTurns, settlementTurns, settled}`，`settled = 最后一条 assistant 无 toolCall 且 stopReason=stop`。

**方案**：
1. `settleWorker` 返回 `(summary, facts, settled bool)`
2. `FinishWorker` 把 `settled` 写进 `agent_runs` 的新列（或 `error_class` 的附加值）
3. UI 的 Worker 时间线显示"已收尾/未收尾"

**工作量**：0.5 天
**验收**：结算成功时 `settled=true`，模型继续调工具时 `settled=false`。

---

### O4. Planner 草稿本（多步链）

**现状**：`task_todos` 表存在，但 planner 每轮重新生成，没有跨轮草稿。

**问题**：多步利用链（登录→拿 token→越权→写回）无法串起来，planner 每轮都从头想。

**ARTEX 的做法**（`agent/planner.go:44`）：

> `todos` keeps ONE plan-scratchpad per task (keyed by exploration id) so the planner's multi-step plan survives across wake-ups — each Plan() is a fresh session, but the shared store lets it record a serial exploit chain once and dispatch it step-by-step over rounds instead of front-loading it in parallel.

**方案**：
1. planner context 里带 `todos`（查 `task_todos`，含 status/depends_on）
2. plan 输出支持 `todos`（已有 `planOutput.Todos`，看是否接上）
3. 提示词加"串行链写进 todos，逐轮派发"

**工作量**：1 天
**验收**：一个需要 3 步的任务，todos 里出现 3 条依赖链，intent 逐轮派发而非一次性。

---

### O5a. 方法论路由（新增，替代原"worker kill"项）

**现状**：`skill.load` 可用，但没有"角色 → 该加载哪个技能"的路由。

**Gatyusha 的做法**（`skills/methodology.ts`）：每个角色绑定一个方法论技能，且明确"技能只指导方法，不扩张授权/预算"。

**方案**：planner/worker 的系统提示里加一句"执行前按需 skill.load <方法技能>"；技能加载失败要如实说，不能假装已按方法完成。

**工作量**：0.2 天
**验收**：worker 的提示里出现方法论路由，且加载失败时有明确报错。

### O5b. LLM 用量统计（新增）

**现状**：只有 `worker_run_budgets` 的单次消耗，没有按任务聚合。

**Gatyusha 的做法**：`llm_usage` 明细 + `token-meter` 按 profile/task/source/日期聚合。

**方案**：`llm_usage(id, profile_id, task_id, role, input_tokens, output_tokens, ts)`；Router 每次调用写一行；API `GET /tasks/{id}/usage`。

**工作量**：0.5 天
**验收**：任务详情能看到累计 token 与按角色分布。

### O5. 车道权重调度

**现状**：`internal/strategy/score.go` 单分数，`ClaimWorker` 按 `score DESC, priority`。

**Gatyusha 的做法**（`domains/strategic/scheduling.ts` + `settings.ts`）：
- 三条车道：`business_logic`（25%）/ `counter_planner`（15%）/ `planner`（60%）
- 排序：`aging → 车道已消耗时间/权重`
- `strategy_dispatch` 记 `source_role + estimated_seconds + charged_seconds`
- 约束：business+counter ≤ 70%，`intents_per_round ≤ pending_per_role`

**方案**：
1. `strategy_dispatch` 加 `source_role`（迁移）
2. `ClaimWorker` 的 SQL 排序加车道权重项
3. `task_strategy_state` 加三个权重列（默认 25/15/60）
4. 保留天罚评分作为第一排序项（评分决定值不值得）

**工作量**：1 天
**验收**：同时有 planner 与 business 方向时，claim 顺序符合权重比例。

---

### O6. 终止原因驱动重派（与 O1 配套）

**现状**：`insertIntents` 的 requeue 条件已扩到 `blocked || exhausted`（本次已改）。

**剩余**：重派时不区分原因，`model_error` 会立刻重派导致再次失败。

**方案**：O1 的 `terminal_reason` 落地后，`model_error` 的重派延迟一轮（写 `blocking_reason` 带"模型恢复后重试"）。

**工作量**：0.2 天（依赖 O1）

---

### O7. 工具门的审批超时

**现状**：`internal/tool/dispatcher.go` 有 `ErrApprovalPending`，graded 模式需要审批，但**没有超时动作**。

**Gatyusha 的做法**（`domains/tools/gate.ts`）：
- `ask` 动作带 `timeoutSeconds` + `timeoutAction`（allow/deny）
- 状态区分 `executed / blocked / denied / not-visible / invalid-params / approval-timeout`
- 规则未命中时可用 `judge`（LLM 兜底裁决）

**方案**：
1. 审批加超时（默认 120 秒），超时按 `timeoutAction` 处理（默认 deny）
2. 工具调用状态补 `approval-timeout`
3. `judge` 暂不实现（每次工具调用多一次模型开销，性价比低）

**工作量**：0.5 天
**验收**：graded 模式下不审批，120 秒后工具被拒且状态为 `approval-timeout`。

---

### O8. 证据快照（不可变）

**现状**：`findings.evidence_node_ids` 引用 `exploration_nodes`，节点删除/清理后证据丢失。

**Gatyusha 的做法**（`domains/findings/service.ts`）：

> 快照证据不可变：源流量删除后 finding 证据仍可读。

**方案**：
1. 迁移：`finding_evidence_snapshots(finding_id, node_id, summary, payload, captured_at)`
2. `finding.report` 时对每个 evidence 节点做快照
3. 报告的"证据"Tab 读快照（原文缺失时显示"已快照"）

**工作量**：1 天
**验收**：删掉原节点后，finding 详情仍能看到证据摘要。

---

### O9. 通知 outbox（可重试）

**现状**：`domain_events` 是事件流，但通知（webhook/邮件）没有 outbox 与重试。

**Gatyusha 的做法**（`domains/findings/service.ts`）：finding 创建/状态变更**同一事务**写 `notification_events`（outbox），投递循环 fan-out，失败重试到上限标 failed，**状态未变化不发事件**。

**方案**：
1. 迁移 `notification_outbox(id, task_id, kind, payload, state, attempts, next_at)`
2. finding 状态变更时同事务写入
3. 后台循环投递（复用现有 scheduler 的 Reconcile）

**工作量**：1 天
**验收**：webhook 不可用时事件留在 outbox 并重试，恢复后补投。

---

### O10. 覆盖度工具裁剪

**现状**：天罚的 coverage 工具（`coverage.*`）总是暴露给模型。

**ARTEX 的做法**（`agent/planner.go:374`）：

> 资产覆盖度功能关闭时剔除 `add_task_scope` / `list_untested_assets`（**不入 prompt**）。

**方案**：工具装配时按 `task.coverage_enabled` 过滤（天罚有 coverage 功能，但没有这个开关语义）。

**工作量**：0.2 天
**验收**：关闭 coverage 的任务，工具列表不含 coverage 工具。

---

### O11. Planner 上下文防误判（新增，来自 ARTEX graphOverview）

**现状**：`runPlanner` 的 context 里 `intents` 是全量列表（无上限、无总数、无血缘）。

**问题**：模型上下文有限，intents 多了会被截断；截断后 planner 会把"没显示"当成"没派过"，重复派发。

**ARTEX 的做法**（`tools.go:354` graphOverviewData）：

- `open_intents` 只取 priority 前 30
- 同时给 `frontier_open`（真实总数）、`done_intents_total` 与 `recent_done_intents` 并列——"看到的是 N/总数"，让 planner **别把没显示当成没派过**
- 每条 intent 带 `parents`（derived_from/spawns）与 `yields`（产出的 fact/finding）
- 冷节点折叠，但**渲染时复检**：covered 且仍冷才折叠，复活的必须重现

**方案**：
1. planner context 的 intents 改为"窗口 + 总数"：`intents`（前 30）+ `intents_total` + `terminal_intents_total`
2. 每条 intent 加 `parents` / `yields`（从 exploration_edges 算）
3. 提示词加一句"未展示的方向不代表没派发过"

**工作量**：0.5 天
**验收**：intents 超过 30 条时，planner context 里能看到 `intents_total`，且不再重复派发同一方向。

### O12. 人工战略提示（新增，ARTEX hints）

**现状**：天罚的 `exploration_nodes.kind` 枚举里有 `hint`，但**没有任何写入/读取实现**。用户想引导任务只能改 description。

**ARTEX 的做法**（`tools.go:365`）：`hints` 折入 graph_overview，**每轮都读**——"否则只写不读"。

**方案**：
1. 迁移 `task_hints(id, task_id, text, created_by, state)`
2. planner context 折入（最多 20 条）
3. API + UI：任务详情加"提示"入口

**工作量**：0.5 天
**验收**：加一条提示后，下一轮 planner 的 context 里出现，且意图受其影响。

### O13. 指纹引导采集（新增，Gatyusha）

**现状**：任务启动后 planner 从零开始探索，第一轮不知道站点技术栈。

**Gatyusha 的做法**（`fingerprints/orchestration.ts`）：最多 3 个 URL、20 秒总预算、每请求 8 秒；deny 含 passive-only 则跳过；缺口记 `gaps` 不影响规划。

**方案**：任务 start 后异步跑一次有界指纹采集，结果写 `assets` 与 `domain_events`；失败只记缺口。

**工作量**：1 天
**验收**：任务启动 20 秒内，planner context 里出现站点指纹；采集失败不影响规划。

### O14. 否定结论的措辞（ARTEX recordFact 的哲学）

**现状**：天罚禁止单证据写 `negative`（要求 2 条证据 + detail ≥20 字）。

**问题**：worker 只有一条弱证据时，写不了 negative，只能写 observed——但 planner 看不出"这条观察暗示否定"。

**ARTEX 的做法**（`tools.go:1353` 的提示词原文）：

> **否定类结论**（不可注入/端口关闭/未发现入口等）只写"观察 + 试探性读法"——**陈述你实际看到什么，方向是否放弃由规划者综合全局定**；务必给 evidence，手段没穷尽或证据弱（含只探一次、看起来像）标 inferred，确已穷尽且直接看到才标 observed。

**核心差异**：
- 天罚：**提高否定的门槛**（2 条证据）
- ARTEX：**不让 worker 下否定结论**，只让它写观察，判断权交 planner

**最优解**：两者结合
- 保留 negative 的 2 证据门槛（防草率否定）
- **但允许 observed + confidence=inferred + detail 里写"试探性读法：疑似不可注入"**
- planner context 里把 `confidence=inferred` 且 detail 含"试探性否定"的事实**单独列出**，提示"这些方向证据弱，可换方法复测"
- 措辞直接抄 ARTEX

**工作量**：0.3 天（提示词 + planner context 标注）
**验收**：worker 写 inferred 的试探性否定时，planner 下一轮能看到"证据弱的否定观察"列表。

### O15. 证据角色（ARTEX traffic_refs.role）

**现状**：天罚 `finding.report` 的 `evidence_ids` / `traffic_ids` 是平铺列表，没有"这条证据是什么角色"。

**ARTEX 的做法**（`tools.go:1219`）：每条 traffic_ref 带 `role`：

| role | 含义 |
| --- | --- |
| `baseline` | 正常对照 |
| `proof` | 漏洞证明 |
| `verification` | 补充验证 |
| `supporting` | 辅助证据 |

另外两个细节：
- **不猜测 ID**："不要猜测 ID、按域名/时间推定关联或仅为补包重复探测"
- **TCP 无包时允许上报**（省略 refs，不阻止），返回 `evidence_status: not_bound` + note "已保存，未绑定流量，不要重复创建"
- **模型多发字段不拒绝**："failing here would discard a confirmed finding over a stray parameter"

**天罚现状**：`finding_reviews` 要求三角证据（source ≠ review intent + 三条 facts），但 finding 本身的证据没有角色区分。

**方案**：
1. `findings` 的 evidence 关联加 `role`（baseline/proof/verification/supporting）
2. `finding.report` 的入参加 `evidence_roles`（可选，默认 proof）
3. 复核时检查"是否有 baseline 角色"（更严谨的三角）

**工作量**：0.7 天
**验收**：上报时能指定 role，复核详情显示每条证据的角色，缺 baseline 时提示。

### O16. 工具目录化（ARTEX toolcatalog）

**现状**：天罚的 30 个工具在 `specs.go` 里硬编码，描述改不了。

**ARTEX 的做法**（`toolcatalog.go`）：

> `BuiltinToolSeeds()` 把内置工具展开成 seed 记录（key + 描述 + schema + 默认绑定），`ToolResolve` 运行时按 DB 行做"按 agent 过滤 + 覆盖描述/schema + 注入参数默认值"。**handler（Call 行为）永远来自代码——DB 改不了它，只能改模型看到的说明与缺省入参**。

另外两条设计：
- `defaultUnbound`：`goal_met` 默认不绑任何 agent（权重大、有误判风险），需要时手动 opt-in
- 刻意不 seed SDK 通用工具：它们"每个 agent 都固定拥有、没有绑定取舍"，seed 只覆盖 `Description()` 会"半覆盖误导"

**最优解**：**P2，只做"描述可覆盖"**。天罚工具少，全量目录化收益低；但"运营能调工具怎么跟模型说"有价值（比如发现某个工具总被误用）。
- `tool_descriptions(key, override)` 表
- 装配时用 override 替换 spec 描述
- handler 不可改（保持）

**工作量**：0.5 天
**验收**：改了一条描述后，worker 的工具列表里显示新描述。

### O17. 人类交互入口（ARTEX MainAgent 的定位）

**现状**：天罚的用户交互是 REST（创建任务/加目标），没有"对话式引导"。

**ARTEX 的 MainAgent**（`mainagent.go:18`）：

> The human chats with it; it observes (read tools), and steers by injecting **hints (→planner)** or **direct high-priority intents (→frontier)**. It does **NOT** run the autonomous intent-generation loop.

**这与 O12（hints）是配套的**：hints 需要一个"人怎么把想法递给 planner"的入口。

**最优解**：**不做完整对话 agent，只做 O12 的输入通道**——
- API `POST /tasks/{id}/hints`
- UI 任务详情一个输入框
- hints 折入 planner context（O12）

这样人能给战略提示，但不需要维护一个对话 agent 的上下文与工具权限。

**工作量**：含在 O12 里（+0.2 天）
**验收**：UI 加一条提示，下一轮 planner 受影响。

### O18. 统一活动流（ARTEX capture）

**现状**：天罚的 `agent_messages` 是原始消息，UI 的 worker 时间线是前端拼的。

**ARTEX 的 captureRun**（`capture.go:24`）：

> emits a **coalesced ActivityRecord** per execution step (tool_use / tool_result / text / thinking / result). It is shared by **every LLM agent** so their execution is visible instead of a black box — the old agentcore.Run discarded every event.

关键细节：**流式分片合并**——"KindText/KindThinking arrive as streaming deltas; a contiguous run is coalesced into a single record so the trace shows whole messages, not dozens of fragments"。

**最优解**：**P2**。天罚已有 `agent_messages` + `tool_calls`，UI 能还原大部分；做统一活动流的收益是"跨角色一致的执行视图"，不是可靠性问题。

**工作量**：1 天
**验收**：UI 里 planner / worker / counter 的执行过程用同一种视图展示。

### O19. 约束必须自包含（ARTEX goals 拆解器）

**现状**：天罚的约束是用户自由输入（"禁止访问 /admin"、"只测当前目标"），直接注入 system prompt。

**问题**：如果用户写"只允许测试**当前目标**"，约束被注入到 worker 的独立提示里，**"当前目标"指谁？** worker 看不到任务上下文的全貌，这条约束基本失效。

**ARTEX 的做法**（`goals.go` 的 `goalsDefaultTmpl`）：

> **约束必须【自包含、写死具体目标】**：把「当前目标/当前端口/当前IP/当前域名/本站」这类**指代词**替换成任务目标/描述里的**具体值**。约束会被单独注入到执行阶段的提示里，脱离上下文后指代词无法判断指谁。
>
> 例：目标是 https://abc.example.net → 写「只允许测试 abc.example.net」而不是「只允许测试当前目标」；「仅测目标端口 443，不扫其他端口」而不是「只测当前端口」。

另外两条：
- **只登记明确写出的约束，严禁臆造**；拿不准类型用 deny（更保守）
- **"不是目标的内容"清单**：信息收集、侦察、端点扫描、漏洞分析、攻击步骤、结果验证——**禁止列为子目标**

**方案**：
1. 创建任务时，对约束文本做**指代词检测**（当前目标/本站/该/它/上面/这个域名…），命中则要求用户改写，或用任务 scope 自动替换
2. 约束注入前做一次展开（用 task 的 scope 填值）
3. decomposer 提示加"不是目标的内容"清单

**工作量**：0.5 天
**验收**：写"只测当前目标"时被拦截或自动替换成具体域名；注入 worker 的约束里没有指代词。

### O20. 折叠可展开（ARTEX digest）

**现状**：天罚的 `compactForModel` 折叠旧 tool 结果后，模型只能看到占位符，细节要去 transcript 查（模型查不了）。

**ARTEX 的做法**（`tools_digest.go`）：`cold_digests`（折叠区，含 body + member_count）+ `expand_digest(id)` 工具（一级还原成员列表）。

即：**折叠不是丢弃，是"压缩 + 可展开"**。

**方案**：折叠时保留一个 `digest_id`，提供 `context.expand(digest_id)` 工具让模型按需展开最近 N 条。

**工作量**：0.5 天
**验收**：模型能对折叠区发起展开并拿到成员列表。

### O21. 任务归档与恢复（ARTEX task_archives）

**现状**：天罚的任务删除是软删（`deleted_at`），没有"归档 → 需要时恢复"的完整链路。

**ARTEX 的做法**：`db/task_archives.go`（787 行）+ `db/task_archives_restore.go`（793 行）——把任务连同图、资产、发现导出成归档，恢复时重建。

**最优解**：**P2**。天罚的软删满足基本需求；归档的价值是"跨环境迁移 / 长期留档"，不是可靠性问题。

**工作量**：2 天（如果做）

### O22. 反向验证：Frontier 不需要评分

读 `db/exploration.go:1136` 发现 ARTEX 的领取极其简单：

```sql
SELECT ... WHERE kind='intent' AND state='open' ORDER BY priority DESC, id ASC LIMIT $2
```

**没有探索评分**（评分只在 Gatyusha 有）。天罚的 `score DESC, priority DESC` 比 ARTEX 先进，**不需要改**。

另一个细节（`HasActiveIntent` 注释）：

> counting only 'open' (Frontier) races with worker claim and wrongly kicks a redundant first round. Counting open+running is race-proof.

天罚的 `advanceLocked` 用"所有状态的 intents"判断，已规避此竞态。

**结论**：调度域天罚优于 ARTEX，**不做改动**。

### O23. 全局并发槽位（Gatyusha TaskEngine，直接对应限流问题）

**现状**：天罚只有每任务的 `worker_limit`，**没有全局并发上限**。创建 3 个任务就是 3 个 planner + 3 个 worker 同时打模型。

**这就是之前观察到的"同一秒 4 个请求"的根因**——不是限流器配小了，是没有全局节流。

**Gatyusha 的做法**（`domains/tasks/engine.ts`）：

- `slots` 是一个全局槽位池，`tryAcquireRunSlot(task)` 拿不到就让任务 `queued=true` 进队列
- `pumpQueue()` 在槽位释放时拉下一个
- **modeling 任务不占 slot**：`Modeling is task-owned auxiliary work, without a global task-count cap`，用"重入租约"（`modelingLeases`）保护清理
- `resume()` 也要重新抢 slot，抢不到就重回队列

**方案**：
1. `task_run_slots` 表（或内存 + 心跳）记录全局并发
2. planner 领取前先抢槽位，抢不到 → `planner_wakes` 延后
3. 默认并发 = 2（对应模型 2/秒），可配
4. 槽位释放时 pump 队列

**工作量**：1 天
**验收**：同时启动 3 个任务，同一秒的模型请求不超过并发上限，其余排队。

### O24. 人工介入暂停（Gatyusha pauseForLogin）

**现状**：天罚的 worker 遇到登录页只能失败或跳过，任务继续空转。

**Gatyusha 的做法**（`tasks/engine.ts:322`）：

```ts
async pauseForLogin(id) {
  const gate = taskActions(pool); gate.hold([id]);
  if (!await gate.drained([id])) return false;
  // Sessions remain parked at their next model/tool boundary, without abort/retry.
  await Promise.all([...sessions].map(h => h.flushEvents()));
  return await gate.drained([id]);
}
```

关键：**优雅暂停**——等会话停在下一个模型/工具边界，**不 abort、不重试**；用户登录完 `resume()`。

**方案**：
1. worker 识别"需要登录但无凭据"时，写 `task_intents.blocking_reason='awaiting_login'` 并暂停任务
2. API `POST /tasks/{id}:resume` 恢复（已有）
3. UI 提示"等待登录"

**工作量**：0.7 天
**验收**：worker 遇到登录墙时任务进入 paused 而非 blocked，登录后 resume 能继续。

### O25. 批量任务（Gatyusha task_batches）

**现状**：天罚的任务是独立的，没有"一批任务"的概念。

**Gatyusha**：`task_batches` 表，批量任务可整体暂停（`batchBlocked`），modeling 子任务不占槽位。

**最优解**：**P2，暂不做**。天罚的定位是单任务深挖，不是批量扫描。

### O26. 发现域：反向验证，天罚更严格

读完 `findings/service.ts` 的 `record()`：

| 能力 | Gatyusha | 天罚 |
| --- | --- | --- |
| 证据绑定 | traffic_refs + 自动/手动绑定 | evidence_ids + traffic_ids |
| 状态机 | `FINDING_STATUSES` + `setFindingStatus` | findings.status + review_state |
| 独立复核 | **无**（retest 是人工触发） | **有**（三角证据 + 复核意图） |
| 发现后补报告 | 任务已结束时自动 `saveTaskReport` | 无报告功能 |
| 通知 | 同事务写 outbox | domain_events |
| severity | info/low/medium/high/critical | 看 `finding_report.go` |

**结论**：**证据链路天罚更严格**（独立复核是 Gatyusha 没有的）。只有两条小差异：
1. Gatyusha 的 severity 多一个 `info` 级（天罚可按需补）
2. "任务结束后发现新漏洞自动补报告"——天罚没有报告功能，不适用

**不做改动**。

## 第二部分：待读的 7 个域

| 域 | 状态 | 结论 |
| --- | --- | --- |
| 工具系统 | 已读 ARTEX `tools.go` 核心（graphOverview 200 行、compactIntents、WriteCounts）+ `tools_insert.go` 头部 | 采纳 O11/O12 |
| 资产与范围 | 已读 Gatyusha `asset-rules.ts`/`dsl.ts` | 采纳简化 DSL + 拦截规则（P1） |
| 业务建模 | 已读 `modeling/service.ts` | **不做**（天罚定位是证据链） |
| 经验与技能 | 已读 `skills/methodology.ts`/`vuln-intel.ts` | 采纳方法论路由（O5a） |
| 协作 | 已读 ARTEX kill/steer | **无缺口**（天罚 plan.Stops 已能 kill） |
| 观测与审计 | 已读 `token-meter.ts` | 采纳用量统计（O5b） |
| 前端交互 | 未读（`web/` 389 文件） | **不影响 agent 可靠性**，不纳入本次优化 |
| workspace | 未读（8 文件） | 文件管理，**不影响 agent 核心** |
| api | 未读（50 文件中的 CRUD） | REST 层，**无设计决策** |
| 逆向 | 已读目录结构 | **不做**（另一个产品面） |

## 第三部分：实施路线

| 阶段 | 内容 | 依赖 | 工作量 | 里程碑 |
| --- | --- | --- | --- | --- |
| **M1** | O1 终止原因 + O6 重派分流 | 无 | 0.7 天 | planner 不再重复派发死路 |
| **M2** | O3 结算 settled + O7 审批超时 | 无 | 0.7 天 | 结算可判定、审批不悬挂 |
| **M3** | O2 意图契约 | 无 | 1 天 | 方向粒度可控 |
| **M4** | O5 车道权重 | O2（可选） | 1 天 | 专项不抢 planner 时间 |
| **M5** | O4 草稿本 | O2 | 1 天 | 多步链能串 |
| **M6** | O8 证据快照 + O9 通知 outbox | 无 | 2 天 | 证据不可变、通知可重试 |
| **M7** | 待读域补读 + 补 O 项 | — | 1.5 天 | 覆盖率 17/17 |

合计约 8-9 天。

## 第四部分：风险与回滚

| 风险 | 缓解 |
| --- | --- |
| `terminal_reason` 迁移影响现有任务 | 列有默认值 `''`，旧任务不受影响 |
| 契约必填导致 planner 输出失败 | 降级而非拒绝，观察一轮再收紧 |
| 车道权重改变 claim 顺序 | 权重可配（`task_strategy_state`），出问题改回 100/0/0 |
| 证据快照增加存储 | 只快照 summary + 关键字段，不存原始 body |

## 第五部分：验收总则

每个 O 项完成后必须：
1. 单元测试（纯函数）
2. 一个真实任务验证（不是只编译）
3. 记录到 `docs/design/full-comparison.md` 的对应域
4. 提交信息里写明"对比依据"（ARTEX/Gatyusha 的文件:行）
