# 天罚最优方案 v2（Gatyusha × ARTEX × 天罚）

> 依据：Gatyusha 读到 `domains/{llm,strategic,tools,findings,exploration}` + `pi/{budget,session-host}` + `tasks/engine.ts`；ARTEX 读到 `agent/{planner,constraints,finding_workflow,toolcatalog,mainagent,compaction}` + `provider.go`。
> 原则：**不照搬，逐项选型**。每项写清"选谁、为什么、怎么落地"。

## 0. 三方最强项

| 项目 | 最强的东西 | 一句话 |
| --- | --- | --- |
| Gatyusha | **调度经济学** | 车道权重 + 时间记账 + 租约 + 完成判定，把"谁先跑、跑多久"算清楚 |
| ARTEX | **约束与交接** | 约束凌驾于启发式、planner scratchpad、kill/steer、发现交接契约 |
| 天罚 | **证据约束** | 独立复核（三角证据）、事实纠错、能力层、经验库——Gatyusha/ARTEX 都没有同级 |

天罚的差异化是"证据"，所以**借鉴的重点是让证据链路更稳**，而不是把 Gatyusha 的调度全盘搬来。

## 1. 逐项决策

### 1.1 限流与重试 —— 取 ARTEX 分层 + Gatyusha 退避

| | 方案 |
| --- | --- |
| ARTEX | `RetryPolicy` 五层：connect / empty / stream / breaker / intent，每层独立 attempts + interval |
| Gatyusha | `HealthRegistry`：软熔断 3 次，退避阶梯 60s / 300s / 1800s |
| 天罚现状 | 单一 `retry_policy` JSON；`reserve` 失败即跳过（已改为 ≤3s 等待重试） |

**决策**：三层（connect / empty / stream）+ 退避阶梯。
- `empty`（空响应重试）是 ARTEX 独有，**天罚缺**，planner 空输出直接失败
- `breaker` / `intent` 层对天罚意义不大（天罚的熔断在 profile 字段里）

**落地**：`llm_profiles.retry` 从单层改三层；Router 按失败类型选层；空响应重试 1 次。

### 1.2 调度 —— 取 Gatyusha 车道权重，保留天罚评分

| | 方案 |
| --- | --- |
| Gatyusha | 车道 = authored_by（business_logic / counter / planner），权重 25 / 15 / 60；排序 = aging → 已消耗时间/权重 |
| 天罚现状 | 单节点评分 DESC → priority；`strategy_dispatch` 有表但没记 source_role |

**决策**：**评分决定"值不值得做"，车道权重决定"该轮到谁"**。两者不冲突，叠加使用。
- 保留天罚的 `score`（信息增益、前提、能力解锁）
- 排序改为：`aging → 评分段位 → 车道已消耗时间/权重`
- `strategy_dispatch` 加 `source_role`，claim 时写入

**不采纳**：Gatyusha 的 `max_rounds=24` 硬上限——天罚按任务 deadline 与 token 熔断控制，不设轮次死限。

### 1.3 意图契约 —— 取 Gatyusha 四字段

| | 方案 |
| --- | --- |
| Gatyusha | `validation_contract`：surface / action / invariant / identity_context，各 ≤500 字，NFKC 归一化 |
| 天罚现状 | 只有 objective + success_criteria |

**决策**：**采纳，但降级为"必填两字段 + 可选两字段"**。
- 必填：`surface`（打哪个面）、`action`（做什么动作）
- 可选：`invariant`（什么不变量）、`identity_context`（什么身份）
- 理由：天罚的 worker 预算紧，四字段全必填会让模型花费大量 token 在格式化上

**落地**：`task_intents.contract JSONB`；`insertIntents` 校验；缺 contract 的方向降级为 `low_frequency` 而非拒绝（避免整轮失败）。

### 1.4 约束注入 —— 取 ARTEX 的"最高优先级块"

| | 方案 |
| --- | --- |
| ARTEX | `constraintBlock()` 把 allow/deny 渲染成"最高优先级，凌驾于探索启发式"的块，追加到 planner/worker 系统提示 |
| 天罚现状 | constraints 只在 context JSON 里，模型容易忽略 |

**决策**：**直接采纳**。这是天罚当前最便宜、收益最高的一项。
- 约束写在 system prompt 末尾（注意力最强位置）
- 明确"约束之外的新目标不等于授权"
- 与 policy enforcer 双保险（提示 + 强制）

### 1.5 Planner 草稿本 —— 取 ARTEX 的 todos

| | 方案 |
| --- | --- |
| ARTEX | `todos map[int64]*TodoStore`：每任务一份 plan-scratchpad，跨唤醒保留，支持"串行利用链分步派发" |
| 天罚现状 | 有 `task_todos` 表，但 planner 每轮重新生成，没有跨轮草稿 |

**决策**：**采纳**。这是"多步利用链"能否跑通的关键——没有草稿本，planner 每轮都从头想，链路永远串不起来。

### 1.6 Worker 终止/引导 —— 取 ARTEX 的 kill/steer

| | 方案 |
| --- | --- |
| ARTEX | `killWork(intentID)` / `steerWork(intentID, msg)` 引擎回调，planner 可终止或中途引导运行中的 worker |
| 天罚现状 | 有 `worker_steers`（写入后 worker 下轮读取），**没有 kill** |

**决策**：**补 kill**。场景：planner 发现某方向已无价值（比如目标已达成），需要立刻停掉正在跑的 worker，不能等它烧完预算。

### 1.7 结算 —— 天罚已实现，取 Gatyusha 的独立截止

| | 方案 |
| --- | --- |
| Gatyusha | settlement 有独立 `settlementDeadline`（默认 60s），防结算自身无限循环 |
| 天罚现状 | `settlementToolAllowlist` + 1 轮 + 2 工具，但**没有独立的秒级截止** |

**决策**：补 `settlementDeadline`（60 秒），防止模型在结算轮里长时间生成。

### 1.8 完成判定 —— 取 Gatyusha 的 strategyCompletionReady

| | 方案 |
| --- | --- |
| Gatyusha | 所有角色 idle + 目标达成或超轮次或临近 deadline → 完成 |
| 天罚现状 | 只有 `activeGoals == 0` 时置 completed |

**决策**：**采纳判定逻辑**（角色 idle + 无 open intent + 目标达成/临近 deadline），但不引入 max_rounds。
- 天罚现在会在"所有方向都 blocked 但目标未达成"时一直空转

## 2. 不采纳清单（明确说不）

| 项 | 原因 |
| --- | --- |
| Gatyusha 的 `max_rounds=24` | 天罚按 deadline + token 熔断，硬轮次限制会截断长任务 |
| Gatyusha 的 `pending_per_role=4` | 天罚的方向数由评分控制，硬上限会让低分方向占位 |
| Gatyusha 的 `intents_per_round=2` | 同上，天罚 planner 已按 worker_limit 限制 |
| ARTEX 的 `finding_id` / `node_id` 双编号 | 天罚的 finding 与 node 是 1:1，没有这个歧义 |
| ARTEX 的流量绑定交接 | 天罚没有"报告 Agent"角色，流量证据直接进 finding |

## 3. 实施路线

| 阶段 | 内容 | 预期收益 | 工作量 |
| --- | --- | --- | --- |
| **A** | 约束注入（1.4） | 最高，成本最低 | 0.5 天 |
| **B** | 空响应重试 + 三层 retry（1.1） | planner 不再因空输出失败 | 0.5 天 |
| **C** | 意图契约两字段（1.3） | 方向可执行性提升 | 1 天 |
| **D** | planner 草稿本（1.5） | 多步链能串起来 | 1 天 |
| **E** | 车道权重 + source_role（1.2） | 专项不再抢 planner 时间 | 1 天 |
| **F** | worker kill（1.6） | 无价值方向能立刻停 | 0.5 天 |
| **G** | 完成判定 + 结算截止（1.7/1.8） | 不再空转 | 0.5 天 |

合计约 5 天。顺序按"收益/成本"排，A、B 先做。

## 4. 与天罚现有设计的冲突检查

- **评分 vs 车道权重**：不冲突，评分是节点级，车道是角色级
- **约束注入 vs policy enforcer**：不冲突，前者是提示层，后者是强制层，双保险
- **意图契约 vs 现有 objective**：契约是 objective 的结构化补充，不是替代
- **完成判定 vs 目标驱动**：完成判定是"何时收尾"，目标仍是"做到什么"

## 5. 未覆盖

- Gatyusha `tasks/engine.ts` 1286 行只读了结构，未逐函数对比
- Gatyusha 126 个迁移、65 个 builtin-skills、web 前端未展开
- ARTEX `mainagent.go` / `toolcatalog.go` 只读了签名
