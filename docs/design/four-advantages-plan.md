# 天罚补齐「四个优点」设计方案

> 对照对象：`moyunseclab/Gatyusha`（喀秋莎）
> 日期：2026-12-04　状态：待评审

## 1. 结论摘要

先说判断：**天罚目前一个都不完整，但底子比其他三项好补**。

| 优点 | 天罚现状 | 评分 | 主要缺口 |
| --- | --- | --- | --- |
| 一、有证据约束的自进化 | 只有任务内负事实与方向去重 | 2/10 | 没有跨任务经验库、适用条件、采纳反馈、失效撤回 |
| 二、沿业务往深处挖 | 有目标/方向/步骤依赖，方向由模型自由生成 | 4/10 | 没有业务模型（角色/状态/不变量）、没有"能力"作为显式前提 |
| 三、知道时间花在哪 | 有优先级、预算、容量，但没有价值评分 | 3/10 | 没有探索评分、分支聚合、低频回访、多视角份额 |
| 四、有人挑战已有判断 | 有 negative fact、线索否决、方向相似去重 | 3/10 | 没有独立挑战角色、独立假设先行、独立复核、事实纠错传播 |

天罚已有的、可以直接复用的地基：

- `exploration_nodes` / `exploration_edges`：图节点（goal/intent/fact/finding/hint）与边（spawns/derived_from/yields/proves/covers）
- `exploration_nodes.polarity`（observed/negative）+ `confidence`：事实已带极性和强度
- `task_intents`（status/attempt/dedup_key）、`task_todos.depends_on`
- `intent_leads`：线索池，planner 可 consume/decline
- `goal_proofs`：目标证明
- `worker_budgets` / `scheduler_capacity`：预算与并发
- `findings` + `evidence_bindings` + `retests`：证据与复测
- `activities` / `domain_events`：事件流

**结论**：不需要重写引擎，在现有图上加四层：经验层、业务能力层、评分调度层、独立挑战层。

## 2. 喀秋莎这四个优点是怎么实现的

### 2.1 优点一：有证据约束的自进化（`pihost/src/domains/tasks/experience.ts`）

**数据模型（经验条目）**

```ts
experience_entries {
  id, revision,                          // revision 每次启停/更新 +1
  title, tags[], prerequisites,          // 适用前提（最长 600）
  steps[], success_condition, failure_condition,
  auth_context: "any" | "anonymous" | "authenticated",
  source_task_id, source_intent_id, source_finding_id,
  source_version,                        // = finding.evidence_version
  source_kind: "worker" | "verification",
  method_key,                            // 去重键
  scope: "general" | "application", company_id, application_roots[],
  state: "candidate" | "ready" | "needs_review" | "disabled",
  evidence_ids[], source_snapshot,       // 证据快照：proof 至少 3 条、hash 必须 64 hex
  validation_note, expires_at
}
experience_uses {                        // 采用与反馈
  task_id, intent_id, entry_id, entry_revision,
  applicability_fact_id,                 // 证明"适用前提在本任务成立"的事实
  plan, outcome: "unassessed"|"helpful"|"not_applicable"|"inconclusive"|"contradicted",
  result_evidence_ids[], result_roles { baseline_id, proof_id, control_id },
  feedback
}
experience_deliveries { task_id, intent_id, stage, entry_id, entry_revision, match_reasons }
experience_jobs { task_id, state, attempts, available_at }
```

**状态机**

```
候选(candidate) --独立复核通过--> 可用(ready) --停用--> disabled
       ↑                              │
       └── 复核不足，写 validation_note └── 3 个不同任务给出 contradicted --> needs_review
```

**关键约束（这是"证据约束"的核心）**

1. **投递前**：`valid()` 逐项校验——来源任务已终态、`expires_at` 未过、finding 仍 `verified`、`evidence_version` 未变、每条证据 fact 的 payload 哈希未变、归档任务档案 ready。
2. **采纳前**：必须已有投递记录；必须提交一条**本任务当前意图产出的 observed fact** 作为适用性证明；`authenticated` 类经验还要求当前任务已有 identity 能力。
3. **反馈前**：`helpful` 必须给 3 条互不相同的证据（baseline/proof/control），且都产生于**采纳之后**、由**当前意图**独立取得；条目 revision 变了就拒绝计入。
4. **矛盾累积**：≥3 个不同任务给出 contradicted → `needs_review`，不再自动投递。
5. **防污染**：所有文本过 `safeText`，禁止 URL、IP、Authorization、Cookie、Token、PEM、长 base64——经验只保存方法，不保存目标与凭据。

**匹配与排序**

```ts
score = 命中 tag 数 * 3
      + min(2, helpful 数)
      - min(6, contradicted 数 * 2)
      + (scope === "application" ? 2 : 0)
```

再按 scope（同公司 + 根路径有包含关系）与 auth_context 过滤。

### 2.2 优点二：沿业务往深处挖（`adaptive.ts` + `business_logic_scenarios`）

**能力（capability）——把"已验证的身份/角色/租户/解密链"变成显式前提**

```ts
task_capabilities {
  task_id, kind: "identity"|"role"|"tenant"|"decryption"|"endpoint",
  context_key,          // digest(scope + principal + roles + tenants)
  scope_url, principal, description,
  evidence_id,          // 必须是本意图产出的 observed fact
  source_intent_id, session_ref,
  revision, state: "active" | "stale",
  followup_intent_id
}
intent_dependencies { task_id, intent_id, capability_id, capability_revision }
```

三个关键动作：

1. **发布即触发增量测绘**：能力发布时自动生成一个 `scheduling_class='unlock'` 的意图，要求"复用同任务会话，核对新身份下新增的菜单、接口、角色、租户、业务对象与状态转换，只验证相对匿名阶段新增的可达面"。
2. **绑定版本**：后续意图通过 `intent_dependencies` 绑定到能力的**具体 revision**，能力更新后需按新版本重新派单。
3. **失效即阻断**：能力 `stale` 时，所有依赖它的排队意图被置为 `blocked`、`blocked_reason='capability_stale'`、`assessment_state='requires_review'`，保留原始证据。

**业务场景（business_logic）**

```ts
business_logic_scenarios {
  task_id, system_id, scenario_key, title,
  hypothesis, invariant,            // 业务假设 + 必须成立的不变量
  actors[], steps[], preconditions[],
  basis_fact_ids[],
  state: "hypothesis" | "needs_evidence" | "supported" | "refuted"
}
```

- 只有 `business_logic` 角色能写；
- 置为 `supported`/`refuted` 时必须引用 observed 事实，否则拒绝；
- 场景由独立业务建模模块（`task_business_models`）的模型草稿驱动，模型与任务解耦。

**"往深处挖"的本质**：把"下单 → 支付 → 退款 → 权益变化"这类链路，变成"角色 × 状态转换 × 不变量"的场景，每个场景对应可验证的意图；换身份、换顺序就是换场景，而不是靠模型随机发散。

### 2.3 优点三：知道时间该花在哪（`scoring.ts` + `scheduling.ts`）

**评分因子（节点级，0–100）**

| 节点类型 | 因子 | 分值 |
| --- | --- | --- |
| 通用 | 基础探索机会 | intent 40 / finding 35 / fact 25 |
| intent | 派发优先级 | priority × 2 |
| intent | 预期判别信息 | information_gain × 4（0–3） |
| intent | 已有有效事实前提 | min(12, observed 前提数 × 4) |
| intent | 已解锁后续能力 | +12 |
| intent | 仍可推进 | +8 |
| intent | 已完成 | −18 |
| intent | 受阻/耗尽 | −22 |
| intent | 重复尝试成本 | −min(16, (attempts−1)×4) |
| intent | 已消耗执行时间 | −min(12, floor(seconds/120)) |
| fact | observed / inferred | +18 / +5 |
| fact | 可追溯记录 | +7 |
| fact | 可复用能力 | +22 |
| fact | 可支撑后续检查 | min(12, 后继意图数 × 4) |
| finding | 影响级别 | critical 20 / high 15 / medium 8 / low 3 |
| finding | 独立复核 | verified +20 / not_reproduced −22 / 未复核 +5 |
| 任意 | 依据失效待校准 | −30 |
| 任意 | 已删除 | −100 |

**分支聚合**：把同一 `scenario_id` / `branch_key` 的意图聚成假设分支，分支分 = max(前沿意图分) + 已复核发现影响；根/目标取"当前可推进分支的最高价值"，不累加。

**策略档位**：`score ≥ 70 → priority`，`< 35 → low_frequency`，其余 normal。

**调度顺序（`strategicOrder`）**

```
1. 等待补偿优先：created_at 早于 revisit_seconds 窗口的，先回访
2. 校准/解锁类优先（host 第一序）
3. 按"已消耗秒数 / 角色权重"升序：weight = business_weight / counter_weight / 其余
4. 派发时写 strategy_dispatch，结算 charged_seconds（含运行中按分钟累计）
```

要点：**评分是调度启发式，不是证据**——评分变化不会唤醒规划，只有新的观察事实才会。

### 2.4 优点四：有人挑战已有判断（`service.ts` 的 counter_planner + `adaptive.ts` 的独立复核）

**反向规划者（counter_planner）的两阶段闸门**

```ts
// 必须先生成独立假设，才能对照主方向
if (phase === "final" && !exists(strategy_reviews WHERE round_token=token AND phase='independent'))
  throw Error("缺少本轮独立假设");
```

复盘内容固定为可证伪结构：

```ts
{
  summary,
  hypotheses[],            // 可证伪假设
  refutation_signals[],    // 反驳信号
  revisit_conditions[],    // 回访条件
  basis_ids[]              // 证据事实
}
```

主方向（`authored_by='planner'`）只在 `compareMain` 时可见，且必须先冻结独立假设——防锚定偏误。

**独立复核（finding_verifications）**

```ts
finding_verifications {
  finding_id, evidence_version,
  review_intent_id,        // 必须 ≠ source_intent_id
  state: "pending" | "running",
  verdict: "verified" | "not_reproduced" | "needs_evidence",
  baseline_id, proof_id, control_id   // 三个互不相同、且都是复核意图新取得的事实
}
```

硬约束：

- `verified` 必须给齐 baseline / proof / control 三个**不同**事实，且全部由复核意图独立取得；
- `not_reproduced` 至少要有基线 + 对照，且"未复现 ≠ 已修复"；
- 复核意图的 `evidence_version` 必须与 finding 当前版本一致，否则重做。

**事实纠错与传播**

```
新证据与旧事实冲突
  → 旧事实 assessment_state='superseded'，content_version+1
  → 递归找出下游（derived_from / yields / proves / resolves）
  → 下游：assessment_state='requires_review'，排队中的意图 blocked('evidence_superseded')
  → 受影响 finding.verification_status='needs_evidence'
  → 受影响 capability.state='stale'
  → 生成 scheduling_class='calibration' 的复核意图
```

这就是"发现旧经验不对，也能纠正或停用"在任务内的对应物。

## 3. 天罚差距对照

| 能力 | 天罚现状 | 喀秋莎对应 | 差距 |
| --- | --- | --- | --- |
| 事实模型 | `exploration_nodes(kind='fact', polarity, confidence)` | fact + `assessment_state` + `content_version` + `blocked_reason` | 缺有效性状态与版本，事实被推翻时无法传播 |
| 能力/前提 | 无 | `task_capabilities` + `intent_dependencies` | 身份/租户/会话无法作为显式前提，登录后业务面靠模型自觉 |
| 业务场景 | 无 | `business_logic_scenarios` + 业务模型 | 无角色/状态/不变量建模，深度靠 prompt 自由发挥 |
| 独立复核 | `retests`（复测是否修复） | `finding_verifications`（独立 intent + 三角证据） | 复核与原始发现可能同一 Worker，无法防自证 |
| 反向挑战 | negative fact + lead decline | `counter_planner` 两阶段 + 复盘表 | 没有"专门唱反调"的角色与防锚定机制 |
| 探索评分 | priority + 预算 | `exploration_scores` + 分支 + policy | 分配靠预算上限与模型优先级，不按价值排序 |
| 低频回访 | 无 | `revisit_seconds` aging | 冷门方向可能饿死或反复打转 |
| 经验库 | 无 | `experience_*` 四张表 | 任务结束即归零，跨任务不积累 |
| 调度账本 | `worker_budgets` | `strategy_dispatch`（charged_seconds） | 只记预算消耗，不记"方向级"时间成本 |

## 4. 改造方案

### 4.0 原则

1. **增量叠加**：不推翻 `exploration_nodes/edges`、`task_intents`、`worker_budgets`，只加列和卫星表。
2. **元信息不当证据**：评分、经验、复盘只影响调度与提示词，不写入事实、不触发目标证明。
3. **一切判断可追溯**：每个"已确认/已排除"都必须指向 observed fact 或 finding。
4. **先跑通再调参**：评分权重先给保守默认值，用活动数据回看再调。

### 4.1 数据模型（迁移 000025 起）

**A. 图节点扩展**

```sql
ALTER TABLE exploration_nodes
  ADD COLUMN assessment_state TEXT NOT NULL DEFAULT 'active'
    CHECK (assessment_state IN ('active','superseded','requires_review')),
  ADD COLUMN content_version BIGINT NOT NULL DEFAULT 1,
  ADD COLUMN blocked_reason TEXT,
  ADD COLUMN authored_by TEXT NOT NULL DEFAULT 'planner'
    CHECK (authored_by IN ('planner','business_logic','counter_planner','worker','system')),
  ADD COLUMN information_gain SMALLINT NOT NULL DEFAULT 0
    CHECK (information_gain BETWEEN 0 AND 3);
```

**B. 能力与依赖**

```sql
CREATE TABLE task_capabilities (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id),
  kind TEXT NOT NULL CHECK (kind IN ('identity','role','tenant','decryption','endpoint')),
  context_key TEXT NOT NULL,
  scope_url TEXT NOT NULL,
  principal TEXT NOT NULL DEFAULT '',
  description TEXT NOT NULL DEFAULT '',
  evidence_id UUID NOT NULL REFERENCES exploration_nodes(id),
  source_intent_id UUID NOT NULL REFERENCES task_intents(id),
  session_ref TEXT,
  revision INTEGER NOT NULL DEFAULT 1,
  state TEXT NOT NULL DEFAULT 'active' CHECK (state IN ('active','stale')),
  followup_intent_id UUID REFERENCES task_intents(id),
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (task_id, kind, context_key)
);

CREATE TABLE intent_dependencies (
  task_id UUID NOT NULL REFERENCES tasks(id),
  intent_id UUID NOT NULL REFERENCES task_intents(id),
  capability_id UUID NOT NULL REFERENCES task_capabilities(id),
  capability_revision INTEGER NOT NULL,
  PRIMARY KEY (intent_id, capability_id)
);
```

**C. 业务场景**

```sql
CREATE TABLE business_scenarios (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id),
  scenario_key TEXT NOT NULL,
  title TEXT NOT NULL,
  hypothesis TEXT NOT NULL,
  invariant TEXT NOT NULL,
  actors TEXT[] NOT NULL DEFAULT '{}',
  steps TEXT[] NOT NULL DEFAULT '{}',
  preconditions TEXT[] NOT NULL DEFAULT '{}',
  basis_fact_ids UUID[] NOT NULL DEFAULT '{}',
  state TEXT NOT NULL DEFAULT 'hypothesis'
    CHECK (state IN ('hypothesis','needs_evidence','supported','refuted')),
  review TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (task_id, scenario_key)
);
```

**D. 独立复核**

```sql
CREATE TABLE finding_reviews (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id),
  finding_id UUID NOT NULL REFERENCES findings(id),
  evidence_version INTEGER NOT NULL,
  source_intent_id UUID NOT NULL,
  review_intent_id UUID NOT NULL REFERENCES task_intents(id),
  state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','running','done')),
  verdict TEXT CHECK (verdict IN ('verified','not_reproduced','needs_evidence')),
  baseline_id UUID REFERENCES exploration_nodes(id),
  proof_id UUID REFERENCES exploration_nodes(id),
  control_id UUID REFERENCES exploration_nodes(id),
  note TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  finished_at TIMESTAMPTZ,
  CHECK (review_intent_id <> source_intent_id)
);
```

**E. 探索评分与调度**

```sql
CREATE TABLE exploration_scores (
  task_id UUID NOT NULL REFERENCES tasks(id),
  node_id UUID NOT NULL,
  score SMALLINT NOT NULL,
  previous_score SMALLINT,
  delta SMALLINT NOT NULL DEFAULT 0,
  revision TEXT NOT NULL,
  details JSONB NOT NULL,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (node_id)
);

CREATE TABLE strategy_dispatch (
  node_id UUID PRIMARY KEY,
  task_id UUID NOT NULL REFERENCES tasks(id),
  source_role TEXT NOT NULL,
  estimated_seconds INTEGER NOT NULL DEFAULT 60,
  claimed_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  charged_seconds INTEGER NOT NULL DEFAULT 0,
  finished_at TIMESTAMPTZ
);

CREATE TABLE task_strategy_state (
  task_id UUID PRIMARY KEY REFERENCES tasks(id),
  enabled BOOLEAN NOT NULL DEFAULT true,
  score_revision TEXT,
  score_updated_at TIMESTAMPTZ
);
```

**F. 经验库（P1）**

```sql
CREATE TABLE experience_entries (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  revision INTEGER NOT NULL DEFAULT 1,
  title TEXT NOT NULL,
  tags TEXT[] NOT NULL DEFAULT '{}',
  prerequisites TEXT NOT NULL,
  steps TEXT[] NOT NULL,
  success_condition TEXT NOT NULL,
  failure_condition TEXT NOT NULL,
  auth_context TEXT NOT NULL DEFAULT 'any' CHECK (auth_context IN ('any','anonymous','authenticated')),
  scope TEXT NOT NULL DEFAULT 'general' CHECK (scope IN ('general','application')),
  app_roots TEXT[] NOT NULL DEFAULT '{}',
  source_task_id UUID NOT NULL REFERENCES tasks(id),
  source_intent_id UUID NOT NULL,
  source_finding_id UUID REFERENCES findings(id),
  source_version INTEGER,
  source_kind TEXT NOT NULL CHECK (source_kind IN ('worker','verification')),
  method_key TEXT NOT NULL,
  evidence_ids UUID[] NOT NULL DEFAULT '{}',
  source_snapshot JSONB,
  state TEXT NOT NULL DEFAULT 'candidate'
    CHECK (state IN ('candidate','ready','needs_review','disabled')),
  validation_note TEXT NOT NULL DEFAULT '',
  expires_at TIMESTAMPTZ,
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (organization_id, source_task_id, method_key)
);

CREATE TABLE experience_uses (
  id UUID PRIMARY KEY,
  organization_id UUID NOT NULL REFERENCES organizations(id),
  task_id UUID NOT NULL REFERENCES tasks(id),
  intent_id UUID NOT NULL,
  entry_id UUID NOT NULL REFERENCES experience_entries(id),
  entry_revision INTEGER NOT NULL,
  applicability_fact_id UUID NOT NULL REFERENCES exploration_nodes(id),
  plan TEXT NOT NULL,
  outcome TEXT NOT NULL DEFAULT 'unassessed'
    CHECK (outcome IN ('unassessed','helpful','not_applicable','inconclusive','contradicted')),
  result_evidence_ids UUID[] NOT NULL DEFAULT '{}',
  result_roles JSONB NOT NULL DEFAULT '{}',
  feedback TEXT NOT NULL DEFAULT '',
  adopted_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  finished_at TIMESTAMPTZ,
  UNIQUE (task_id, intent_id, entry_id, entry_revision)
);

CREATE TABLE experience_deliveries (
  id UUID PRIMARY KEY,
  task_id UUID NOT NULL REFERENCES tasks(id),
  intent_id UUID,
  stage TEXT NOT NULL,
  entry_id UUID NOT NULL REFERENCES experience_entries(id),
  entry_revision INTEGER NOT NULL,
  match_reasons JSONB NOT NULL DEFAULT '{}',
  created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (task_id, intent_id, entry_id, entry_revision)
);

CREATE TABLE experience_jobs (
  task_id UUID PRIMARY KEY REFERENCES tasks(id),
  state TEXT NOT NULL DEFAULT 'queued' CHECK (state IN ('queued','done','failed')),
  attempts INTEGER NOT NULL DEFAULT 0,
  error TEXT NOT NULL DEFAULT '',
  available_at TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
```

### 4.2 代码模块

新增包（贴合现有结构）：

| 包 | 职责 | 主要文件 |
| --- | --- | --- |
| `internal/capability` | 能力发布/失效、依赖绑定、增量意图生成 | `store.go`、`publish.go`、`invalidate.go` |
| `internal/business` | 业务场景 CRUD、不变量校验 | `scenario.go` |
| `internal/strategy` | 评分计算、分支聚合、调度排序、dispatch 结算 | `score.go`、`order.go`、`dispatch.go` |
| `internal/experience` | 经验提议/整合/投递/采纳/反馈/失效 | `store.go`、`deliver.go`、`feedback.go`、`safe.go` |
| `internal/review` | 独立复核：意图创建、三角证据校验、结论落库 | `review.go` |
| `internal/agent`（改） | 三角色 → 五角色；工具协议扩展 | `engine.go`、`planning.go`、`planner_tools.go` |

### 4.3 角色与提示词

在 `prompt_templates` 增加三个角色：

| 角色 | 职责 | 输出 |
| --- | --- | --- |
| `business_logic` | 维护业务场景：角色、状态转换、不变量 | `scenario.save`（hypothesis/invariant/actors/steps/preconditions/basis） |
| `counter_planner` | 两阶段复盘：先独立假设，再对照主方向 | `strategy.review`（independent / final） |
| `calibrator`（可并入 counter） | 冲突/纠错后的复核意图 | `finding.verify` / `fact.correct` |

提示词要点（每条都写成硬约束，不靠模型自觉）：

- **counter_planner**：`final` 之前必须先提交 `independent`；复盘必须给出可证伪假设、反驳信号、回访条件；不得引用尚未落地的事实。
- **business_logic**：场景标 `supported`/`refuted` 必须引用 observed 事实；禁止把"管理员正常权限"当越权。
- **worker**：每完成一个方向，必须显式回答"是否取得新能力/新事实/新发现"，分别调用对应工具，不允许只在文字里描述。

### 4.4 引擎流程改造

```
规划轮次
  ├─ planner（常规）        ─┐
  ├─ business_logic（业务）  ├─→ 统一转为 intent（带 authored_by / basis / stop_condition）
  └─ counter_planner（反向）─┘
        │
        ▼
  评分刷新（score.go）→ 调度排序（lane 权重 + aging + charged_seconds）
        │
        ▼
  Worker 执行
        ├─ 产出 fact → 更新 assessment_state
        ├─ 取得 capability → publish → 自动生成 unlock 意图
        ├─ 产出 finding → 自动创建 finding_reviews（review_intent ≠ source_intent）
        └─ 完成后写 experience_jobs（后台提议候选经验）
```

关键时序约束：

1. 能力发布必须在同一 intent 内完成，证据必须是本 intent 的 observed fact。
2. 复核意图必须由调度器**单独派发**，不能复用原 Worker 的会话。
3. 经验投递只发生在 planning / search 阶段，执行中不插队。
4. 评分刷新用 advisory lock，按 task 串行，避免并发写冲突。

### 4.5 工具协议扩展

在现有 JSON 决策协议上新增（保持 `additionalProperties:false`、长度上限）：

| 工具 | 入参 | 校验 |
| --- | --- | --- |
| `capability.publish` | kind/scope_url/principal/description/evidence_id/session_ref | evidence 必须本 intent 的 observed fact |
| `capability.invalidate` | capability_id/reason | 只能失效 active 能力 |
| `experience.search` | query/tags | 只读，返回命中与分数 |
| `experience.adopt` | entry_id/revision/applicability_fact_id/plan | 必须先有投递记录 |
| `experience.feedback` | outcome/evidence_ids/roles/feedback | helpful 需三角证据且晚于采纳时间 |
| `finding.verify` | verdict/baseline_id/proof_id/control_id/note | verified 需三个互异的新事实 |
| `scenario.save` | scenario_key/title/hypothesis/invariant/actors/steps/preconditions/basis | supported/refuted 需 observed 事实 |
| `strategy.review` | phase/summary/hypotheses/refutation_signals/revisit_conditions/basis | final 前必须有 independent |
| `fact.correct`（P2） | fact_id/evidence_id/reason | 新证据须本 intent 独立取得，禁止自证 |

### 4.6 前端

1. **工作台新增「策略」Tab**：评分榜（按分数/分支）、能力列表（active/stale）、业务场景（四态）、复盘记录（independent/final）、调度账本（方向级耗时）。
2. **方向 Tab 增列**：`authored_by`（planner/business/counter）、评分、分支、回访窗口。
3. **证据 Tab**：Finding 增加「独立复核」区块（复核意图、三角证据、结论）。
4. **新页 `/experience`**：经验库列表（state/scope/来源/命中率）、详情（前提/步骤/成功失败条件/证据链）、启停。
5. **首页**：增加"经验命中率""能力解锁数""被推翻判断数"三个指标。

### 4.7 分期

| 阶段 | 内容 | 预估 | 验收 |
| --- | --- | --- | --- |
| **P0** | 图字段扩展、能力表+发布/失效、独立复核、counter_planner 两阶段、业务场景 | 2–3 周 | 一个登录后任务能自动产出 unlock 意图；每条 finding 必须有独立复核记录才能进报告 |
| **P1** | 经验库四表 + 提议/整合/投递/采纳/反馈 + 评分调度 | 2 周 | 第二个相似任务能命中经验且必须提交适用性事实；评分改变调度顺序但不改变证据 |
| **P2** | 断言/冲突/纠错传播、校准 checkpoint、前端策略页完善 | 1–2 周 | 推翻一条旧事实后，下游意图被 blocked、相关 finding 变 needs_evidence |

### 4.8 验收指标

| 维度 | 指标 | 目标 |
| --- | --- | --- |
| 自进化 | ready 经验数 / 被采纳率 / helpful 率 | 采纳率 > 30%，helpful > 50% |
| 自进化 | 3 次矛盾自动降级 | 100% 触发 needs_review |
| 业务纵深 | 每任务业务场景数（角色×状态） | 登录类任务 ≥ 5 |
| 业务纵深 | 能力解锁的后续意图占比 | > 20% |
| 时间分配 | 重复方向占比（SameDirection 命中） | 下降 30% |
| 时间分配 | 低价值方向回访间隔 | 不超过 revisit_seconds × 2 |
| 反向挑战 | 每轮独立假设数 / 被推翻判断数 | 每轮 ≥ 3 条假设 |
| 反向挑战 | 复核通过率（verified / 总复核） | 可观测，不设目标值 |

## 5. 风险与边界

1. **成本上升**：多角色 + 多轮复核会显著增加 Token。用 `worker_budgets` 的硬上限 + 评分档位控制，先在小任务上验证。
2. **评分误导**：评分是启发式，不是概率。必须在 UI 和提示词里明确"分数不代表漏洞存在"。
3. **经验污染**：只允许 `ready` 且 `valid()` 通过的条目投递；文本必须过 `safeText`；3 次矛盾即降级。
4. **复核形式化**：如果复核意图仍由同一模型、同一上下文生成，等于自证。必须用独立会话 + 独立 intent + 三角证据。
5. **业务模型缺失**：天罚没有独立建模模块，P0 先用 `business_scenarios` 承载，后续再评估是否引入独立的业务建模任务。

## 6. 与喀秋莎的取舍

| 喀秋莎做法 | 天罚是否照搬 | 原因 |
| --- | --- | --- |
| 四张经验表 + 后台 job | 照搬 | 结构清晰，证据链完整 |
| 能力 + intent_dependencies | 照搬 | 直接解决"登录后业务面"问题 |
| 评分 0–100 + 分支聚合 | 照搬因子，简化分支 | 天罚图规模小，先不做复杂分支 |
| counter_planner 两阶段 | 照搬 | 防锚定是关键 |
| finding_verifications 三角证据 | 照搬 | 防自证的核心 |
| 独立业务建模模块 | P1 再评估 | 天罚暂无建模任务体系 |
| 多语言 / 更新器 / 回传 | 不搬 | 与四个优点无关 |

---

一句话总结：**天罚缺的不是引擎，是"证据之上的四层状态"——经验的版本与失效、能力的依赖与解锁、评分的价值与成本、挑战的独立与复核。** 按 P0 → P1 → P2 叠加，不需要重写现有图与调度。
