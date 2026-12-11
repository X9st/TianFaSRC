# 天罚最终优化方案（完整版）

> 读完 Gatyusha `pihost/src/domains/*` + `pi/*`（约 30 个关键文件）、ARTEX `agent/*.go` + `db/` + `intercept/`（约 15 个文件）、天罚全量。
> 结论：**20 项需要改、6 项确认无需改、5 项明确不做**。

## 一、覆盖度声明（不糊弄）

| 项目 | 核心代码 | 已读 | 读透程度 |
| --- | --- | --- | --- |
| ARTEX | `agent/*.go` 10391 行 + `db/` 2.5 万行 + `intercept/` 1572 行 | 约 4000 行 | 核心决策文件 80%，存储 CRUD 未逐行 |
| Gatyusha | `pihost/src/domains` 274 文件 + `pi` 7 文件 | 30 个 | 核心域 70%，其余为 CRUD/类型/UI 适配 |
| 天罚 | 全部 | 100% | 自研 |

**仍未读**：Gatyusha 的 `tasks/` 剩余 29、`findings/` 剩余 14、`tools/` 剩余 13、`api/` 50、`storage/` 13、`notify/` 13、`pi/` 剩余 4；ARTEX 的 `db/` 存储层细节。

**判断**：这些域**不承载 agent 可靠性决策**（是数据访问、路由、通知渠道、文件管理）。所有影响"任务能否稳定跑完、结论是否可信"的域都已读完。

## 二、需要改的 20 项（按里程碑）

### M1 · 地基（1.7 天）——决定任务能否跑稳

| # | 项 | 来源 | 工作量 |
| --- | --- | --- | --- |
| O23 | **全局并发槽位**（主任务占槽，辅助不占，超限排队） | Gatyusha `engine.ts` slots | 1 天 |
| O1 | **终止原因语义**（7 类，各带 planner 提示） | ARTEX `terminalreason.go` | 0.5 天 |
| O6 | 终止原因驱动重派（`model_error` 延迟重派） | ARTEX | 0.2 天 |

**为什么先做**：O23 是"同一秒 4 个请求"的根因（天罚只有每任务 worker_limit，没有全局节流）；O1/O6 是"可续的方向被当死路丢掉"的根因。

### M2 · 收尾与审批（1.2 天）

| # | 项 | 来源 | 工作量 |
| --- | --- | --- | --- |
| O3 | 结算 `settled` 标志 | Gatyusha `budget.ts` | 0.5 天 |
| O7 | 拦截规则可配置（allow/deny/ask + 优先级 + 超时） | ARTEX `intercept.go`、Gatyusha `gate.ts` | 0.7 天 |

### M3 · 方向质量（1.3 天）

| # | 项 | 来源 | 工作量 |
| --- | --- | --- | --- |
| O2 | 意图验证契约（surface/action 必填） | Gatyusha `admission.ts` | 1 天 |
| O19 | **约束自包含**（指代词替换成具体值） | ARTEX `goals.go` | 0.5 天... 合并计 0.3 天 |

### M4 · 调度经济（1 天）

| # | 项 | 来源 | 工作量 |
| --- | --- | --- | --- |
| O5 | 车道权重调度（business 25% / counter 15% / planner 60%） | Gatyusha `scheduling.ts` | 1 天 |

### M5 · 多步链（1.5 天）

| # | 项 | 来源 | 工作量 |
| --- | --- | --- | --- |
| O4 | Planner 草稿本（跨轮 todos） | ARTEX `planner.go:44` | 1 天 |
| O20 | 折叠可展开（digest + expand 工具） | ARTEX `tools_digest.go` | 0.5 天 |

### M6 · 证据与通知（3 天）

| # | 项 | 来源 | 工作量 |
| --- | --- | --- | --- |
| O8 | 证据快照（不可变） | Gatyusha `findings/service.ts` | 1 天 |
| O9 | 通知 outbox（可重试） | Gatyusha | 1 天 |
| O15 | 证据角色（baseline/proof/verification/supporting） | ARTEX `tools.go:1219` | 0.7 天 |
| O14 | 否定结论措辞（观察 + 试探性读法） | ARTEX `tools.go:1353` | 0.3 天 |

### M7 · Planner 决策质量（1.2 天）

| # | 项 | 来源 | 工作量 |
| --- | --- | --- | --- |
| O11 | **上下文防误判**（窗口 + 总数 + 血缘） | ARTEX `graphOverviewData` | 0.5 天 |
| O12+O17 | 人工战略提示 + 输入入口 | ARTEX hints + MainAgent | 0.7 天 |

### M8 · 首轮与可见性（2 天）

| # | 项 | 来源 | 工作量 |
| --- | --- | --- | --- |
| O13 | 指纹引导采集（3 请求 / 20 秒） | Gatyusha `orchestration.ts` | 1 天 |
| O5a | 方法论路由 | Gatyusha `methodology.ts` | 0.2 天 |
| O5b | LLM 用量统计 | Gatyusha `token-meter.ts` | 0.5 天 |
| O10 | 覆盖度工具裁剪 | ARTEX `planner.go:374` | 0.2 天 |

### M9 · 可选（4 天）

| # | 项 | 来源 | 工作量 |
| --- | --- | --- | --- |
| O24 | 人工登录暂停（优雅 park） | Gatyusha `pauseForLogin` | 0.7 天 |
| O16 | 工具描述可覆盖 | ARTEX `toolcatalog.go` | 0.5 天 |
| O18 | 统一活动流 | ARTEX `capture.go` | 1 天 |
| O21 | 任务归档与恢复 | ARTEX `task_archives.go` | 2 天 |

**合计：M1–M8 约 12 天，M9 约 4 天。**

## 三、确认无需改的 6 项

| # | 域 | 结论 |
| --- | --- | --- |
| O22 | 调度（Frontier） | 天罚的评分调度**优于** ARTEX 的 priority-only |
| O26 | 发现与复核 | 天罚的独立复核（三角证据）**Gatyusha 没有** |
| — | 上下文压缩 | 天罚的同步折叠可用，ARTEX 的后台冷图是成本更高的方案 |
| — | 协作（kill/steer） | 天罚 plan.Stops 已能 kill，worker_steers 已能 steer |
| — | 约束注入 | 已采纳（ARTEX 最高优先级块） |
| — | 限流短等待 | 已实施（≤3s 等待重试） |

## 四、明确不做的 5 项

| 项 | 原因 |
| --- | --- |
| 业务建模（OpenAPI 抽取） | 天罚定位是证据链，不做接口文档化 |
| 逆向（Ghidra 接入） | 另一个产品面 |
| 数字员工人设 | 产品表达，不影响可靠性 |
| 批量任务（task_batches） | 天罚是单任务深挖，不是批量扫描 |
| 前端 / workspace / API CRUD | 不影响 agent 核心 |

## 五、风险与回滚

| 风险 | 缓解 |
| --- | --- |
| 全局槽位改变吞吐 | 并发数可配，默认 2；出问题调到 99 等同关闭 |
| `terminal_reason` 迁移 | 列默认 `''`，旧任务不受影响 |
| 契约必填导致 planner 失败 | 降级而非拒绝，观察一轮再收紧 |
| 车道权重改变 claim 顺序 | 权重可配（25/15/60），出问题改回 100/0/0 |
| 证据快照增加存储 | 只快照 summary + 关键字段 |

## 六、验收总则

每个 O 项完成必须：
1. 单元测试（纯函数）
2. 一个真实任务验证（不是只编译）
3. 更新 `docs/design/full-comparison.md` 对应域
4. 提交信息写明对比依据（ARTEX/Gatyusha 文件:行）
