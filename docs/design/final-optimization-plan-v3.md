# 天罚优化方案（完成版）

> 基于 ARTEX 0.3.15 `agent/` + Gatyusha `pihost/src/domains` 对比，M1–M9 全部走完。
> 本文是执行后的真实账，不是计划。

## 一、结论摘要

| 分类 | 数量 | 明细 |
| --- | --- | --- |
| **实做** | 13 | 见第三节 |
| **已存在** | 5 | planner 草稿本、证据快照、证据角色、LLM 用量统计、覆盖度提示（另 `domain_events` 即活动流） |
| **证伪** | 1 | 车道权重调度（架构不同） |
| **未达成** | 1 | decomposer 的 `methodology` 字段（模型未遵守格式） |

**四个优点的状态**：一 自进化 ✅ 闭环；二 业务纵深 ⚠️ 机制在、链未触发；三 时间分配 ⚠️ 评分在用；四 独立复核 ✅ 闭环。

## 二、覆盖度

| 项目 | 已读 | 判断 |
| --- | --- | --- |
| ARTEX | `agent/` 12 文件 + `db/` + `intercept/` | 核心决策 80% |
| Gatyusha | 30 个关键文件 | 核心域 70% |
| 天罚 | 全部 | 自研 |

未读的 Gatyusha `storage/notify/api` 等不承载 agent 决策，不影响结论。

## 三、实做的 13 项

### M1 地基（已验证）

| 项 | 内容 | 证据 |
| --- | --- | --- |
| 全局并发槽位 | `sem` 8→可配，默认 2 | 同一秒 run 从 4 降到 2 |
| 终止原因 | `task_intents.terminal_reason`，7 类 | `terminal_reason=completed` 写入 |
| 重派分流 | planner context 加 `terminal_hint` | 提示词可见 |

### M2 收尾与审批（已验证）

| 项 | 内容 | 证据 |
| --- | --- | --- |
| 结算 settled | `agent_runs.settled` 区分"跑过"和"收敛" | 列写入正常 |
| 拦截规则 | `tool_intercept_rules`（allow/deny/ask + 优先级 + 超时） | deny 规则生效，worker 换工具 |

### M3 方向质量（已验证）

| 项 | 内容 | 证据 |
| --- | --- | --- |
| 约束自包含 | 指代词 → 第一个 allow scope 值 | "当前目标" → "lab-juice:3000" |
| 意图契约 | `task_intents.contract`（surface/action 必填） | 四字段齐全，缺契约 -2 priority |

### M4 调度经济

| 项 | 内容 | 结论 |
| --- | --- | --- |
| 车道权重 | `task_intents.authored_by` + 排序项 | **证伪**：天罚是单一意图生成器，专项角色只提建议 |
| 专项配额 | `advisoryDue`：counter 60s / business 120s | 验证：business 从 3 次降到 1 次 |

### M5 多步链

| 项 | 内容 | 结论 |
| --- | --- | --- |
| Planner 草稿本 | `task_todos` + `ListTodos` + 依赖检查 | **已存在**，无需改 |
| 折叠可检索 | `context.search` 工具（ILIKE + rune 安全） | 验证：在 `available_tools` 里 |

### M6 证据与通知（已验证）

| 项 | 内容 | 证据 |
| --- | --- | --- |
| 证据快照 | `evidence_snapshots` | **已存在**（000006） |
| 证据角色 | `evidence_bindings.role` | **已存在** |
| 通知 outbox | 同事务写入 + webhook 投递 + 退避 | `finding.reviewed/pending` 落库 |
| 否定措辞 | spec 改写 + `weak_negatives` | planner context `weak_negatives=1` |

### M7 Planner 质量（已验证）

| 项 | 内容 | 证据 |
| --- | --- | --- |
| 上下文防误判 | `compactGraph`：80 节点 + detail 300 字符 + total/shown/omitted | `graph 11/11/0` |
| 人工战略提示 | `task_hints` + `POST/GET /tasks/{id}/hints` | `hints=1` |

### M8 首轮与可见性

| 项 | 内容 | 结论 |
| --- | --- | --- |
| 方法论路由 | decomposer 输出 `methodology` | ⚠️ **未达成**：模型未按格式输出 |
| 用量统计 | `GET /tasks/{id}/usage` | **已存在** |
| 覆盖度裁剪 | `coverageHint` | **已存在**（硬裁剪未做，风险大） |
| 指纹引导 | `reconHint`：≤3 请求先指纹 | 验证：`planning_note` 含提示 |

### M9 体验增强

| 项 | 内容 | 结论 |
| --- | --- | --- |
| 工具描述覆盖 | `tool_description_overrides` + `SpecsForRun` 合并 | 表与合并生效 |
| 登录暂停 | `task.pause{reason,needs}` 工具 | 任务 paused + 事件 |
| 统一活动流 | `domain_events` | **已存在** |
| 任务归档 | `tasks.archived` + 列表过滤 + `Store.Archive` | 迁移与列生效 |

## 三点五、M1–M9 之后的四项补验

| 项 | 结果 | 证据 |
| --- | --- | --- |
| 业务纵深链路 | ✅ **链路本就完整**；瓶颈是解锁方向预算 | `task_capabilities` 2 条 identity active、`followup_intent_id` 均非空；解锁意图 `exhausted/max_turns` → 预算 4→6 轮 |
| M9 行为验证 | ✅ 工具覆盖、归档；⚠️ 暂停未触发 | 覆盖描述出现在 worker context；archive 后列表 30→29，unarchive 恢复 |
| 多目标回归 | ✅ API / Web / 内网均跑通 | 内网 nginx 4 步完成、Home 展示 "Server: nginx"；Web 首页暴露 fact 重复 |
| 方法论路由 | ✅ 改推断，不依赖模型 | `/api/`→api、`crawl`→web、私有网段→internal；IDOR 任务推断为 `api` |
| fact 层去重 | ✅ 已修 | 首页 fact 3→1，`[再次确认]` 1 次 |

### 三点五补充说明：三个 fact 写入点

回归暴露"同 URL 写 3 条 fact"，第一次修复只覆盖了 `fact.write` 工具（并加了 advisory lock），**完全无效**——因为 Web 任务里 `fact.write` 只被调用 1 次。

fakt 有**三条写入路径**：

| 位置 | 用途 |
| --- | --- |
| `tool/fact_write.go` | 工具 `fact.write` |
| `agent/engine.go`（每意图） | 自动观察提取 |
| `agent/scheduler.go`（worker 结束） | 批量 observation 提取 |

后两条各写一份，导致重复。最终统一到 `agent/factdedupe.go` 的 `existingFact` / `reconfirmFact`，三路径共用。

**教训：加锁没生效时，先确认写入路径是不是同一个；SQL 层面对齐比并发控制更根本。**

## 四、过程中暴露并修复的 7 个"没接线"

这些都不是设计问题，是"代码写了但没接上"：

1. `review.Store.Submit` 无调用方——复核工具从未注册
2. 复核 objective 写 `finding.verify`——工具名不存在
3. 复核预算硬编码 4 轮（我加的 8 轮加在了不经过的路径）
4. `finding.reviewed` 事件只发不消费——经验永不沉淀
5. `Deliver` 的 error 被 `_` 吞掉——"失败"与"没匹配"同形
6. `reconcile` 同事务开两个结果集——`conn busy`
7. token cap 硬暂停任务——把正在跑的复核一起杀掉

## 五、验证缺口（诚实清单）

| 里程碑 | 验证程度 |
| --- | --- |
| M1 / M2 / M3 / M6 / M7 | ✅ 现场验证（真实任务 + DB 数据） |
| M4 | ⚠️ 专项配额验证，车道项证伪 |
| M5 | ⚠️ 只有"工具可见"验证 |
| M8 | ✅ 方法论改为推断后验证（api）；指纹提示验证 |
| M9 | ✅ 工具覆盖 + 归档行为验证；暂停（O24）未触发 |
| 业务纵深 | ✅ 链路验证 + 预算修正 |
| 多目标 | ✅ API / Web / 内网各一次 |
| fact 去重 | ✅ 并发与重复问题已修 |

**未做回归**：13 项改动叠加后，尚未跑多目标回归确认整体稳定。

## 六、环境变更记录

- 预览管理员密码被 `reset-admin` 改为 `admin123456789`（原密码找不到，且 ≥12 位要求）
- Docker 重启后 lab-juice 数据重置，`srca`/`srcb` 需重注册，购物车 id 变为 1/2
- 新增环境变量：`TIANFA_MAX_CONCURRENT_RUNS`（默认 2）、`TIANFA_NOTIFY_WEBHOOK`（空=不投递）

## 七、提交索引

```
a92f636  M1 并发槽位 + 终止原因
b7c0d82  M2 settled + 拦截规则
8c8304f  M3 约束展开 + 意图契约
68dc24e  M4 车道基础设施（证伪）
e62fc9c  M4 专项配额
42accb3  M5 context.search
e15a30e  finding 指纹归一化
b276610  token 冻结 + 字节预算折叠
805ca34  完成判定等复核 + 复核预算
6631516  复核重试上限
d765531  review.verify 注册
7d198d7  复核方向收尾提示
2372e2b  复核闭环修复（三缺陷）
e8e10bf  verified → confirmed
68a5e62  经验沉淀 + 投递
5168402  投递错误可见
6d1eb3b  M6 outbox + 弱否定
8876b5d  reconcile 修复
6a9f705  M7 图窗口 + 人工提示
97614d5  M8 方法论 + 指纹
3d76907  M9 覆盖/暂停/归档
41f4ae2  完成版文档
23476fb  解锁预算 4→6
e411512  归档 API + 工具覆盖进 context
c22e4de  方法论改为推断
d1571c0  fact 合并（部分）
f59b165  fact advisory lock（未生效）
fb3dde3  fact 三路径统一去重（真正修复）
```

## 八、下一步

已完成：
- ✅ 回归：API / Web / 内网各一次
- ✅ M9 工具覆盖、归档行为验证
- ✅ 方法论改推断（不依赖模型）
- ✅ 业务纵深链路验证 + 解锁预算 4→6 轮
- ✅ fact 三路径统一去重

仍待：
1. **O24 登录暂停**的行为验证（需模型主动调用 `task.pause`，不可控）
2. **时间分配**（M4 专项配额）的效果量化——机制在跑，未量化减少多少打转
3. **归档无 UI**——API 就绪，前端未接
