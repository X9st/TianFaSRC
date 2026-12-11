# zp.hbucm.edu.cn 任务复盘：为什么跑了 16.9M Token 却没有一条漏洞

- 任务：`01a25d75-3af3-7f9a-b3ae-eb6609c50d89`（湖北中医药大学招聘平台）
- 统计口径：截至 2026-12-10 10:23（任务 paused），数据取自 task_intents / agent_runs / llm_attempts / tool_calls / exploration_nodes / domain_events

## 一、数据快照

| 指标 | 数值 |
|---|---|
| 方向（intent） | 26：1 done、7 exhausted、11 stopped、6 paused、1 blocked |
| Worker Run | 23：1 succeeded、8 exhausted、7 interrupted、3 blocked、2 paused、2 stopped |
| 规划角色 | planner 25 轮、counter_planner 24 轮、business_logic 4、decomposer 2 |
| 工具调用 | bash.run 206、http.exchange 43、traffic.search 29、http.read 28 …；bash 失败 6 |
| 事实节点 | 153，其中 **139 条是「bash 退出码 0（N 字节）」** |
| 漏洞 | **0 条**；finding.report 调用 **0 次** |
| Goal | 6 个，**0 个 met** |
| Token | 输入 16.9M / 输出 0.52M / 缓存命中 14.8M（88%） |
| 单次 Worker | 354 次模型调用、12.4M 输入，最长单 Run 1.5M、36 轮 |
| 平均延迟 | worker 5.8s、planner 12.8s、counter_planner 25.8s |

结论先行：**不是目标没洞，而是"观察"没有变成"结论"的通道断了**——153 个事实里 139 个只是命令回执，23 次 Worker 没有一次调用 `finding.report`，6 个 Goal 全部 open。

## 二、问题清单（现象 → 与设计的偏差 → ARTEX 对照 → 方案）

### P0-1 事实库被"命令执行回执"污染（根因）

- 现象：`exploration_nodes` 里 153 条 fact，139 条长这样：`bash 退出码 0（961 字节，26.412s）`。
- 来源：`qualifyToolObservation()` 把每个成功的 bash 结果自动生成 Observation 并落成 fact；`outcome.Summary` 对 bash 就是回执，真正有价值的 stdout 留在 message/artifact 里。
- 偏差：设计里 fact 应当是"可核对的观察结论"，实际变成了"命令跑过了"的心跳。Planner 拿它当证据、Worker 的 `fact_count` 虚高、`ProveGoal` 永远无据可依。
- ARTEX：`record_fact` 必须由模型写 `summary`、`detail`、`evidence`（一行命令＋关键输出）、`confidence`，并明确"negative results 也记事实"。没有自动回执入库。
- 方案：
  1. 停止对 bash 自动写 fact；自动记录只进 traffic / artifact。
  2. `fact.write` 强制 `evidence` 字段（命令 + 关键输出行），后端校验非空、可含 artifact id。
  3. Planner 上下文只投喂"有 evidence 的 fact"，其余降级为 observation 计数。
  4. 存量 `bash 退出码%` 事实做一次清洗（归档为 observation，不进图）。

### P0-2 Worker 没有"收口义务"，所以 0 findings

- 现象：206 次 bash、43 次 http.exchange，`finding.report` 0 次，`intent.finish` 仅 3 次（2 成功、1 schema 失败）。
- 偏差：`finding.report` 在工具表里是"可选能力"，提示词只说"上报必须带 evidence_ids"，没有说"什么时候必须上报/必须否定"。模型于是无限探索到超时。
- ARTEX：收尾提示词第一条就是"把确认漏洞用 report_finding 落库"，且 `report_finding` 与 `record_fact` 同属写回工具，模型在收尾阶段必被要求二选一。
- 方案：
  1. Intent 合同加 `decision`：每轮输出必须三选一 `report` / `negative` / `continue`。
  2. 剩余时长 <25% 时强制 `report|negative`，`negative` 需两种方法交叉并写 fact（含 evidence）。
  3. 工具返回里显式提示剩余时间与"必须收口"。

### P0-3 收尾只有 1 轮 / 60 秒，空返回被直接接受

- 现象：8 个 exhausted Run 中 **5 个**结论是「收尾回合未返回结论」；`settleWorker` 单次调用，空文本即返回 ""。
- 偏差：一次 18s 的调用遇上大上下文经常返回空；我们却把它当成"模型不想说"，直接把 Run 标 exhausted。
- ARTEX：wrap-up 默认 **10 轮**预算，提示词明确"先落库、最后单独一句话总结"。
- 方案：
  1. 收尾给 3 轮 / 120s，第一轮失败重试一次（上下文裁剪到最近 12 条 + fact 摘要）。
  2. 仍为空则由代码合成结论（"已执行 N 次观察，无 confirmed 证据"）写入 run summary，禁止空结论落库。
  3. 收尾阶段允许 `finding.report`/`fact.write`（现状已允许），并提示"必须先落库"。

### P1-1 方向重复靠事后停

- 现象：26 个方向里 5 条因"完全重复"被 planner 停（如两条"注册+IMAP+jsencrypt"、两条"匿名面 ID 采集"），只有 1 条 done。
- 偏差：去重发生在 planner 复盘阶段，等于先花一个 Run 再停掉；并行同目标还会触发风控。
- ARTEX：`add_intent` 按探索图键去重，支持批量提交，重复方向不会落库。
- 方案：Intent 创建时做指纹去重（goal + 归一化 objective + 目标 URL/参数），命中则转成对已有方向的 `steer`，不新建；同目标并发上限 1。

### P1-2 Planner 的预算调整全部被丢弃

- 现象：12 次 `agent.plan_skipped`，`{"kept":0,"reasons":["budget_adjustment"]}`——planner 提的调整一个没生效。
- 偏差：库里 planner 提示词还是 12-01 的 v1，仍教模型写 `tokens`；而新 `BudgetDecision.Valid()` 要 `seconds`，Token 字段被忽略、seconds 缺失 → 整条 invalid，静默丢弃。
- ARTEX：预算由 SDK/agent 管理（maxTurns + runTimeout），planner 从不写 Token。
- 方案：
  1. 校验只认 `seconds`；缺省时用默认值而不是丢弃；`tokens` 字段忽略。
  2. 把该组织 prompt 升级到 v2（去掉 Token 契约），或提供"提示词与运行时契约一致性"检查。

### P1-3 steer 风暴 + planner 高频

- 现象：23 个 Run 收到 56 条 `intent.steered`（平均 2.4 条），planner 25 轮、counter_planner 24 轮（每次 26s），`strategy.reviewed` 12 次。
- 偏差：规划层把"盯人"当成了推进；每条 steer 都进 Worker 上下文，越纠偏越贵、越容易打断证据链。
- ARTEX：steer 由主 agent 按需注入，planning 由事件驱动而非固定节奏。
- 方案：每 intent 10 分钟内最多 1 条 steer，多条合并；planner 冷却 120s 或事件驱动；counter_planner 每 3 轮/关键节点一次。

### P2-1 上下文成本失控

- 现象：Worker 每轮平均 35k 输入（单 Run 1.5M），task 总量 16.9M；cold digest 61 次。
- 偏差：工具观察全量进上下文，压缩只在阈值触发且不裁剪单条大小。
- ARTEX：按 context window 做 compaction，工具输出走 artifact 摘要。
- 方案：观察裁剪（保留最近 8 条、单条 ≤2KB，长输出只留摘要+artifact id）；system+tools 前缀稳定以提升缓存命中；60% 窗口触发摘要。

### P2-2 角色模型未分层

- 现象：planner 12.8s/次、counter_planner 25.8s/次，都是用同一档模型跑长上下文。
- 方案：给 planner/counter_planner 配更便宜/更快的 profile（role chain 已支持），worker 保持强模型。

### P2-3 部署中断无 drain

- 现象：7 个 worker Run `interrupted`，全部来自今天的多次重建容器。
- 偏差：SIGTERM 直接杀进程，租约到期后 intent 才被重排，浪费一次 attempt。
- 方案：SIGTERM 后停止领取、等在跑的 Run 收尾（≤10s），未完成标 interrupted 并回 open 不计 attempt。

### P3 其他缺陷

- `intent.finish` 1 次因 schema 无效被 block —— 写回工具的错误提示需要回显字段约束。
- bash CA 注入失败 5 次（`GET /exec/{id}/json` 被代理拒），已修。
- 方向视图只有工具卡、没有"为什么继续/为什么停"的决策轨迹，复盘靠翻 planner JSON。
- 概览统计包含已删除任务的 54 条线索，已修。

## 三、优先级计划

| 优先级 | 事项 | 改动量 | 预期效果 |
|---|---|---|---|
| P0 | 事实语义化（停自动 fact + evidence 必填 + 存量清洗） | 0.5d | 图可信，goal 可证明 |
| P0 | Intent 收口决策（report/negative/continue + 25% 强制） | 0.5d | 从 0 findings 到"每个方向都有结论" |
| P0 | 收尾 3 轮/120s + 空返回重试 + 代码兜底结论 | 0.5d | 消灭"收尾未返回结论" |
| P1 | 方向指纹去重 + 同目标并发 1 | 0.5d | 方向数减 30%，风控风险下降 |
| P1 | 预算校验兼容旧字段 + prompt v2 | 0.2d | 12 次无效调整归零 |
| P1 | steer 限流 + planner 冷却 | 0.3d | 规划成本 -50% |
| P2 | 上下文裁剪 + 稳定前缀 | 1d | 单 Run 成本 -40% |
| ~~P2~~ | ~~planner/counter_planner 模型分层~~ | — | 不做：单模型部署 |
| ~~P2~~ | ~~部署 drain~~ | ✅ 已做 | 重启不再消耗 attempt |

**如果只做三件**：P0-1、P0-2、P0-3。它们决定"能不能产出结论"，其余是效率与成本。

## 四、落地记录（2026-12-10 下午）

| 项 | 状态 | 落地方式 |
|---|---|---|
| P0-1 事实语义化 | ✅ | 停止对 bash.run/command.run 自动写 fact；只保留模型 fact.write（evidence_ids 必填）；已有 139 条回执事实不再新增 |
| P0-2 收口义务 | ✅ | Worker 工具规则新增"收口"条款；时间过 75% 注入强制收口提示（只许 finding.report / intent.finish） |
| P0-3 收尾强化 | ✅ | 收尾预算 3 轮/120s、空返回重试一次、仍空则生成"累计 N 条观察"结论；不再出现空结论 |
| P1-1 方向重复 | ✅（保守版） | 每 Goal 同时 active 方向 ≤2，超出的要求 Planner 用 steer；未做模糊去重（真实 26 个方向里"复查"与"授权域"两条相似度 0.83，模糊规则会误杀） |
| P1-2 预算调整丢弃 | ✅ | `BudgetDecision.Normalized()`：忽略 tokens、缺失 seconds 补默认，不再整条丢弃 |
| P1-3 steer 风暴 | ✅ | 同一 intent 10 分钟内最多 1 条 steer |
| P2-1 上下文成本 | ✅（部分） | 工具观察超 4000 字符截断并指向 artifact；更激进的压缩策略仍待做 |
| P2-2 规划模型分层 | ✖ 不做 | 部署约定：全平台只用同一个模型；role chain 仅保留给主备故障切换，不做能力分层 |
| P2-3 部署 drain | ✅ | SIGTERM 后停止领取、等在跑 Worker 收尾（15s），超时则标 interrupted/shutdown 并把方向回 open 且不计 attempt；进程崩溃遗留由启动 Reconciliation 兜底 |

未做模糊方向去重的原因：真实数据里"复查已排除的判断…"与"在授权域…复查…"相似度 0.83，任何能覆盖 0.84 真实重复的阈值都会同时误杀它们，改用并发上限更稳。

## 五、第二轮验收（finding.report 与 negative 复核）

- 续跑 ~25 分钟：方向 done 4 → 5；新增 negative 2 条（FM_SYS_ID SQLi 0.92、verfication.jsp date 0.90），均带随机键/同指纹负对照；`finding.report` 仍为 0 次。
- 人工复核 **negative 清单**发现一处漏报：`RecruitResetNew.jsp` 的 `userId`/`icode` 被原样写入内联 `<script>` 的 `params` 对象（`'userId':'1'+alert(1)+''`），单引号未被 JS 转义、无 CSP → **反射型 XSS**。系统当时只把它当 SQLi 排除（0.80），没有换漏洞类别复核。
- 已按人工复核结论创建 Finding：`01a25e46-09ba-76af-aea7-3ca39ef87b80`（medium，draft，关联资产 RecruitResetNew.jsp）。
- 规则修正：Worker 工具契约新增「参数回显到页面/内联 JS 时先测反射型 XSS，别只测注入」，防止同类漏报。
- 结论：negative 本身证据充分（有负对照），真正的缺口是**漏洞类别假设空间太窄**——否定一个类别时没有强制检查"回显类"问题。
