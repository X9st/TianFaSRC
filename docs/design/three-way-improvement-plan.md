# 天罚 · Gatyusha · ARTEX 对比与完善书 v1

> 依据：Gatyusha（moyunseclab/Gatyusha，TypeScript，1453 文件，pihost/src/domains 274 个源文件）、ARTEX-0.3.15（Go，agent/ 约 40 个源文件）、天罚（Go，internal/ 约 120 个源文件）。
> 本文只记录**有代码依据**的差异；未读到的模块标注"未覆盖"，不臆测。

## 1. 三方定位

| | Gatyusha | ARTEX | 天罚 |
| --- | --- | --- | --- |
| 语言 | TypeScript（Node + React） | Go | Go |
| 规模 | 1453 文件 / 126 迁移 / 235 测试 | 约 40 源文件 | 约 120 源文件 / 29 迁移 |
| Agent 宿主 | Pi runtime（`pihost/src/pi/`） | 自研 agentcore | 自研 Engine + Scheduler |
| 规划角色 | planner + business_logic + counter_planner（车道制） | planner + workers | planner + counter_planner + business_logic（异步） |
| 核心差异 | 车道权重调度、四字段契约、分层重试 | 共享限流器、配额分类、空响应重试 | 评分调度、证据门禁、独立复核 |

## 2. 已确认的能力差距

### P0-1 限流失败即拒绝（天罚独有缺陷）

**天罚**：`internal/llm/router.go` 的 `reserve` 返回 `!allowed` 时只 `lastClass = "rate_limit"; continue`，同一秒 4 个并发死 2 个。

**Gatyusha**：`domains/llm/policy.ts` 定义分层重试 `connect / empty / stream / breaker / intent`，每层独立 `attempts` + `interval_ms`；`health.ts` 的 `HealthRegistry` 做软熔断（默认 3 次失败）与退避阶梯 `60s / 300s / 1800s`。

**ARTEX**：`agent/provider.go` 把限流器绑定在 provider 实例，注释明确"planner + all workers + main agent 共享一个限流"；`IsQuotaExhaustedMessage` 严格区分永久配额与临时限流。

**改进**：`reserve` 被拒且 `until` 在 3 秒内时等待后重试一次；失败分类拆成 `rate_limit`（临时）/ `quota`（永久）；健康状态加退避阶梯。

### P0-2 意图缺少验证契约（天罚独有缺口）

**Gatyusha**：`domains/strategic/admission.ts` 的 `validationContract` 强制意图声明四个字段——`surface / action / invariant / identity_context`，各自 ≤500 字、NFKC 归一化、小写去噪。

**天罚**：意图只有 `objective / success_criteria`，没有"验证什么面、做什么动作、什么不变量、什么身份上下文"的结构化约束。

**改进**：`task_intents` 加四列（或 `intent_contract` JSONB），planner 输出与 `insertIntents` 校验；缺契约的方向不派发。

### P0-3 Settlement 工具隔离（天罚已实现）

**Gatyusha**：`pi/budget.ts` 的 settlement 用 `setActiveToolsByName` 禁用工具，并有独立 `settlementDeadline`（默认 60 秒）。

**天罚**：`internal/agent/settlement.go` 已有 `settlementToolAllowlist = {finding.report, asset.upsert}`，结算只给 1 轮 + 2 次工具，且失败不影响收尾。

**结论**：能力等价，仅把提示词里"不要再调用 asset.upsert 以外的其他工具"改成与白名单一致的表述。无代码缺口。

### P1-1 调度是单分数，没有车道权重

**Gatyusha**：`domains/strategic/scheduling.ts` 按 `authored_by` 分三条车道（business_logic / counter_planner / planner），权重可配；排序为 **aging 优先 → 车道已消耗时间/权重**，并写 `strategy_dispatch` 记录 `estimated_seconds / charged_seconds`。

**天罚**：`internal/strategy/score.go` 只算单节点分数，`ClaimWorker` 按 `score DESC → priority` 排序，没有车道概念，也没有"某车道已占用多少时间"。

**改进**：`strategy_dispatch` 增加 `source_role`；claim 排序改为"aging → 车道时间/权重"；三个来源的权重进 `task_strategy_state`。

### P1-2 分支聚合与回访条件是空的

**Gatyusha**：`scoreExploration` 返回 `branch_ids / branch_score / basis_ids / revisit_condition`——分支分是聚合值，回访条件是可读字符串。

**天罚**：`Score` 只有 `NodeID / Score / Policy / Factors`，没有分支、没有 basis、没有回访条件。

**改进**：`Score` 加 `BasisIDs / BranchID / BranchScore / RevisitCondition`；`exploration_scores` 加对应列；方向 Tab 显示分支分。

### P1-3 专项角色没有租约

**Gatyusha**：`specialistAdmission` 校验 `task_planning_roles` 的租约（token + lease_until + state），并限制"本轮派单数"和"专项待办数"。

**天罚**：counter / business 是裸 goroutine，没有租约、没有每轮上限（只有总数上限 12 / 8）。

**改进**：复用 `planner_wakes` 的 fence 机制给专项角色发租约；每轮最多 N 个专项意图。

### P2-1 重试策略没有分层

**Gatyusha**：`policy.ts` 五层独立配置。

**天罚**：`retry_policy` 只有一个 JSON，无分层语义。

**改进**：拆成 `connect / empty / stream` 三层，落 `llm_profiles.retry`。

### P2-2 测试覆盖不足

**Gatyusha**：235 个测试文件（pihost/tests）。

**天罚**：约 40 个 `_test.go`，新包（review / capability / business / experience / strategy / correction）多数无测试。

**改进**：每个新包至少一个边界测试（已有 capability / experience）。

## 3. 天罚已有而 Gatyusha 没有的

| 能力 | 天罚实现 | 说明 |
| --- | --- | --- |
| 独立复核（三角证据） | `finding_reviews` + `finding.verify` | Gatyusha 的 findings 有 retest，但没有"换角色重新取证"的强制三角 |
| 事实纠错传播 | `correction.Correct` + 递归下游 | Gatyusha 未在已读模块中发现同级实现 |
| 能力层 | `task_capabilities` + unlock 意图 | Gatyusha 有 skills 但没有"能力"概念 |
| 周期校准 | `runCalibration` + bucket 去重 | Gatyusha 有 revisit_condition 但没有定时校准意图 |

## 4. 实施顺序

| 阶段 | 内容 | 预期 |
| --- | --- | --- |
| 1 | P0-1 限流等待重试 + 失败分类 | 任务不再因瞬时并发中断 |
| 2 | P0-3 settlement 工具隔离 | 结算阶段不再发新请求 |
| 3 | P0-2 意图验证契约 | 方向从"要验证什么"变成"验证哪个面/动作/不变量/身份" |
| 4 | P1-1 车道权重调度 | business / counter 不再和 planner 抢同一权重 |
| 5 | P1-2 分支聚合 + 回访条件 | 方向视图能看到分支分与回访条件 |
| 6 | P1-3 专项租约 | 专项角色可控、可停 |
| 7 | P2 分层重试 + 补测试 | 长期质量 |

## 5. 未覆盖

- Gatyusha 的 `domains/tasks/engine.ts`（1286 行）只读了结构，未逐函数对比
- Gatyusha 的 126 个迁移、`builtin-skills/`（65 个）、`web/` 前端未展开
- ARTEX 的 `agent/planner.go` 只看了注释与调用关系

后续按阶段实施时再逐项补读。
