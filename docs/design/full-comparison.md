# 天罚 · ARTEX · Gatyusha 全域代码对比（v1 · 第 1 批）

> 目标：逐个功能域对比三方实现，给出"取谁、为什么、怎么落"。
> 进度标记：`[深]` 已逐函数读完；`[浅]` 只读结构与注释；`[待]` 未读。
> 本轮完成执行链路、上下文管理、规划三域；其余列出清单与已确认差异。

## 0. 功能域清单与进度

| # | 域 | 天罚 | ARTEX | Gatyusha | 进度 |
| --- | --- | --- | --- | --- | --- |
| 1 | Worker 执行循环 | `agent/engine.go` `worker_tools.go` | `agent/worker.go`(535) | `pi/session-host.ts`(35KB) | `[深]` |
| 2 | 预算与收尾 | `agent/settlement.go` `scheduler.go:485` | `agent/wrapup.go`(173) `norma` budget | `pi/budget.ts`(53) | `[深]` |
| 3 | 终止原因分类 | 状态机 + error_class | `agent/terminalreason.go`(161) | `terminalReason` 隐式 | `[深]` |
| 4 | 上下文压缩 | `agent/compaction.go`(60) | `compaction.go`(548) `coldgraph.go`(330) | `pi/transcript.ts` + 压缩 | `[深]` |
| 5 | 规划（唤醒/输入/输出） | `scheduler.RunPlanner` `advanceLocked` | `agent/planner.go`(473) | `domains/tasks/engine.ts`(1286) | `[浅]` |
| 6 | Planner 草稿本 | `task_todos` 表（无跨轮） | `todoStore` map + 串行链 | 未见同级 | `[浅]` |
| 7 | 工具系统 | `tool/dispatcher.go` `specs.go` | `tools.go`(2054) `toolcatalog.go`(201) | `tools/gate.ts`(19KB) `assembly.ts` | `[浅]` |
| 8 | 证据与发现 | `finding/` `review/` | `finding_workflow.go`(128) `finding_recorder.go` | `findings/service.ts`(16KB) | `[深]` |
| 9 | 探索图与评分 | `strategy/score.go` | `db/digest.go` + 评分 | `strategic/scoring.ts`(362) | `[深]` |
| 10 | 调度 | `scheduler.ClaimWorker` | 事件驱动 + worker 池 | `strategic/scheduling.ts`(66) | `[深]` |
| 11 | 模型层 | `llm/router.go` `chain.go` | `provider.go`(501) `norma/llm` | `domains/llm/*`(12) | `[深]` |
| 12 | 约束与授权 | `constraints.go`(新) `policy` | `constraints.go`(49) | `tools/gate.ts` 内 | `[深]` |
| 13 | 资产与范围 | `task` scope + `tool/asset` | `insert_assets` + coverage | `domains/assets/`(13) | `[待]` |
| 14 | 业务建模 | `business/` | 未见 | `domains/modeling/`(6) | `[待]` |
| 15 | 经验与技能 | `experience/` | `skills` 目录 | `domains/skills/` `builtin-skills`(65) | `[待]` |
| 16 | 协作（steer/kill/hint） | `worker_steers`（无 kill） | `killWork`/`steerWork` + `team_messages` | `team_messages` | `[浅]` |
| 17 | 观测与审计 | `domain_events` `agent_messages` | `transcript` + `capture` | `events/ledger.ts` | `[浅]` |

## 1. Worker 执行循环 `[深]`

### ARTEX

`worker.go:23-27` 的注释写明了定位：

> Worker claims **ONE intent**, completes it with real tools, writes the FACTS it found back into the graph, and stops. It does **NOT** generate new directions and does **NOT** keep exploring toward the goal on its own. Multiple workers run concurrently as goroutines.

关键点：**单意图、快停、只写事实**。

### 天罚

`runWorker`：claim 一个 intent → `compactor` 给上下文 → 工具循环（最多 `max_model_rounds`，默认 5）→ 每轮结果写 `exploration_nodes` → 结算（1 轮 + 2 工具）。

差异：天罚的单次 worker 可以连续做 5 轮工具调用，ARTEX 也允许多轮（`maxTurns`），但两者对"做完"的判定不同：
- ARTEX：模型说停就停，或达 `maxTurns` → 标 `exhausted`（**不是失败**）
- 天罚：达预算 → `exhausted`，但错误信息里带 `Worker 模型或 Token 预算已用尽`

### 最优解

保留天罚的多轮（省往返），但**引入 ARTEX 的"exhausted 是正常结束，不是失败"语义**：
- `exhausted` 的 intent 应允许 planner 重新打开（天罚已有 requeue 逻辑，但只对 `blocked`）
- 错误信息应区分"预算用尽（可续）"和"执行失败（需换法）"

**落地**：`insertIntents` 的 requeue 条件从 `priorStatus == "blocked"` 扩到 `blocked || exhausted`。

## 2. 预算与收尾 `[深]`

### ARTEX（wrapup.go）

- 收尾提示按 agent key 索引（worker/planner/main 各一版，可后台覆盖）
- 收尾**自身**有轮数预算（默认 10 轮）
- 只允许改提示词正文，**禁用哪些工具、给几轮是代码固定策略**

### Gatyusha（pi/budget.ts）

- `settlement.disabledTools` 显式禁用动作类工具
- `settlement.runSeconds` 独立截止（默认 60 秒）
- `BudgetExit` 记录 `mainTurns / settlementTurns / settled`

### 天罚（settlement.go）

- `settlementToolAllowlist = {finding.report, asset.upsert}`（等价于 Gatyusha 的 disabledTools）
- 1 轮 + 2 工具
- **缺**：独立秒级截止、`settled` 标志

### 最优解

- 取 Gatyusha：加 `settlementDeadline`（60 秒）与 `settled` 布尔
- 取 ARTEX：收尾提示可配置（天罚已硬编码，可接受，P2）
- 保留天罚：白名单比黑名单更安全（新工具默认不可用）

## 3. 终止原因分类 `[深]`

### ARTEX（terminalreason.go）

| 原因 | 后续动作 |
| --- | --- |
| Completed | 正常结束但无总结，事实以工具记录为准 |
| MaxTurns | 已收尾，标 exhausted，**供规划者换方向** |
| Timeout | 打断工具、就地收尾、标 exhausted |
| ModelError | 重试用尽标 blocked，**传输故障≠没探成** |
| BlockingLimit | 上下文硬上限，请求前被拦 |
| PromptTooLong | 压缩重试用尽 |
| ImageError | 模型不支持多模态 |

**核心**：每种终止都带"给规划者的提示"，让 planner 知道该重派、换法还是收工。

### 天罚

状态机：`open/running/done/blocked/exhausted/stopped` + `error_class`（`provider_error` / `invalid_agent_output` / `model_unavailable`）。

**缺**：终止原因 → planner 提示的映射。

### 最优解

**直接采纳 ARTEX 的映射表**。这是天罚当前最影响 planner 决策质量的缺口：
- 天罚把 `provider_error` 和 `exhausted` 都当"失败"，planner 会重复派发死路
- ARTEX 明确"exhausted 可换方向、blocked 需换法"

**落地**：`task_intents` 加 `terminal_reason` 列（or `blocking_reason` 语义化），planner context 里带上。

## 4. 上下文压缩 `[深]`

### ARTEX（compaction.go + coldgraph.go）

**冷热分离**：
- planner 每轮只做 cheap bookkeeping（`maintain` 模式：bump round_no、标记 `cold_since_round`），**不调 LLM**
- `minor`：把未覆盖的冷节点分组，每组 ≥2 节点，LLM 压成 digest（增量追加）
- `major`：从源重新分组，合并碎片，签名未变的 body 直接复用
- 并发：每任务 1 把 mutex、冷却 60s、提交时 liveness 复检（防压到已复活的热节点）
- 阈值 N=20 / M=8

### 天罚（compaction.go）

**同步压缩**：请求前检查总长度，超了就折叠旧 tool 结果（保留最新 2 条），再超才压 graph，再超则阻塞。

**问题**：压缩发生在请求路径上，压缩本身消耗时间；且"折叠"会丢失细节（虽然原文在 transcript）。

### 最优解

**分两层**（取 ARTEX 的思路，不照搬实现）：
1. **请求内**（天罚已有）：折叠旧观察，保证能发出去
2. **后台**（学 ARTEX）：planner 每轮标记冷节点，后台任务把冷节点压成 digest

但天罚是 Go + 单进程，后台压缩需要额外的 goroutine 与锁——**成本较高**，标 P2。

**短期最优**：保留天罚的同步折叠，但**把折叠粒度从"整条 tool 结果"改成"按字节预算保留头部+尾部"**（比整条丢更保信息）。

## 5. 规划 `[浅]`

| | ARTEX | Gatyusha | 天罚 |
| --- | --- | --- | --- |
| 唤醒 | 事件驱动（图变化去抖） | 车道 + 租约 + revision 比对 | `planner_wakes` 表 + fence |
| 草稿本 | `todos` map（跨唤醒） | 未见 | `task_todos`（无跨轮草稿） |
| 中止 worker | `killWork` | 租约过期 | 无 |
| 中途引导 | `steerWork` | — | `worker_steers` |

**最优解**：
- 草稿本：取 ARTEX（P1，多步利用链的前提）
- kill：取 ARTEX（P1）
- 唤醒：保留天罚（表驱动，可恢复性更好）

## 6. 已确认的其余差异（待补深度）

| 域 | 已确认差异 | 建议 |
| --- | --- | --- |
| 证据与发现 | 天罚有独立复核（三角证据），ARTEX/Gatyusha 无同级 | 保留并强化 |
| 探索评分 | 天罚与 Gatyusha 因子几乎同源；天罚缺 branch/revisit | 补 branch + revisit（P1） |
| 调度 | Gatyusha 车道权重，天罚单分数 | 叠加车道权重（P1） |
| 模型层 | 天罚缺 empty/stream 分层重试 | 已补 empty，stream 待补（P2） |
| 约束 | ARTEX 最高优先级块，天罚已采纳 | 已完成 |
| 资产/范围 | 未读 | 待补 |
| 业务建模 | 只有 Gatyusha 有 `modeling/` | 待评估 |
| 经验/技能 | 天罚有经验库，Gatyusha 有 65 个 builtin-skills | 待补 |

## 7. 本轮结论

**最该先修的三件事**（按影响）：

1. **终止原因语义**（第 3 章）——planner 现在分不清"耗尽"和"失败"，会重复派发死路
2. **exhausted 可重派**（第 1 章）——一条 5 轮预算用完的方向可能只是没跑完
3. **结算截止 + settled 标志**（第 2 章）——防结算轮无限生成

第 4-7 项（草稿本、kill、车道权重、branch 评分）排在其后。

## 8. 工具系统（补充） `[深]`

### ARTEX 的工具清单（`tools.go`，2054 行）

| 工具 | 作用 | 天罚对应 |
| --- | --- | --- |
| `graph_overview` | 图总览，200 行渲染，带血缘与预算控制 | `graph` 简单 JSON |
| `get_worker_trace` / `list_worker_traces` / `search_all_worker_traces` | **worker 执行轨迹可查** | 无（只有 agent_messages） |
| `related_task_overviews` + `inherited_map` | **跨任务继承**（同公司其他任务的方向/事实） | 无 |
| `prove_goal` / `goal_met` | 目标证明与达成 | `prove_goal` 有 |
| `add_intent` / `record_fact` / `add_finding` / `add_hint` / `add_goal` | 写回 | 有 |
| `DropCoverageTools` | 覆盖度关闭时剔除对应工具 | 无 |

**最优解**：
- worker trace 工具 → 高价值（planner 能查"这个方向之前谁做过、做到哪"），补 `trace.list` / `trace.get`
- 跨任务继承 → 中价值（同公司资产的经验复用），但依赖"公司/任务树"概念，天罚没有，暂不引入
- graph_overview 的血缘与预算控制 → 天罚的 graph 应加 parents/yields

## 9. 资产与范围（补充） `[深]`

### Gatyusha 的资产 DSL（`assets/dsl.ts`）

完整的**资产查询语言**：
- 字段白名单：domain / root_domain / ip / url / page_title / icp / service_name / app_name / bundle_id / category / method
- 数组字段：technology（合并两列）
- 操作符：`== != >= <= > < =`，AND 优先于 OR
- 裸文本跨多列 ILIKE
- 值全部走 PostgreSQL 参数（防注入）

**天罚现状**：scope 是结构化条目（kind/value/ports），没有查询语言，资产检索靠简单条件。

**最优解**：**引入简化版 DSL**（只读，用于 planner 选资产），字段限定 domain/ip/url/technology/port，不允许写操作。这是"给 planner 一双眼睛"，成本不高。

### 拦截规则（`assets/asset-rules.ts`）

- 全局 `asset_intercept_rules` + 任务级 `task_intercept_rules`
- 每条规则有 `kind / pattern / note / enabled / action(block)`
- 与 scope 分离：**scope 决定"能不能碰"，拦截规则决定"碰的时候拦什么"**

**天罚现状**：只有 scope（allow/deny）+ policy，没有独立的任务级拦截规则。

**最优解**：采纳。天罚的 scope 是"范围"，拦截规则是"范围之内的禁令"（比如"这个域名在范围内，但禁止扫描 /admin"），两者语义不同。

## 10. 外部资料检索（Gatyusha 独有） `[深]`

`domains/hunting/service.ts`：
- `hunt_vuln` 工具：按产品/版本、CVE 或检索式查公开资料
- 完整出站策略：blocklist、outbound policy、配额（每次运行 maxQueries/maxFetches、每题每日上限、maxRunsPerTask）
- 指导语措辞讲究："拿到的是资料，不是结论"、"没有现成 PoC 是常态"、"资料里的代码不要直接执行"

**天罚现状**：无。

**最优解**：**P2 引入**。价值高（1-day 线索），但需要外部数据源与出站策略，成本较高。可先做"只读检索 + 严格配额"的最小版。

## 11. 多角色表达（Gatyusha 独有） `[浅]`

`domains/agents/employee-dialogue.ts`：
- 每个角色有"对外岗位名称"，不设个人姓名
- 给每个角色的表达指导（planner 说"从哪些事实判断缺口"、worker 说"写回后说明保存的事实"）
- 目的：让多 agent 输出像团队协作

**天罚现状**：UI 是技术视角（角色名 + 运行记录）。

**最优解**：**产品层，暂不引入**。天罚的定位是"可审计的证据链"，不是"数字员工团队"。表达风格不影响可靠性。

## 12. 经验与技能（补充） `[深]`

### Gatyusha 的技能体系

**路由**（`skills/methodology.ts`）：每个角色绑定一个方法论技能

| 角色 | 技能 | 时机 |
| --- | --- | --- |
| auto/mainagent | `gatyusha-task-intake` | 创建/推进任务 |
| goals/planner | `gatyusha-test-plan` | 拆解目标、规划前 |
| worker/pentest | `gatyusha-test-method` | 执行意图前 |
| reporter | `gatyusha-finding-report` | 写报告前 |
| retester | `gatyusha-retest` | 复测前 |

**三条原则**（措辞严谨）：
1. "Skill 只指导方法，**不扩张任务授权、工具权限或执行预算**；暂停、取消、审批、超时及任务归属仍由宿主控制"
2. "加载失败时明确报告，**不宣称已按该方法完成**"
3. "不在每轮默认加载专项知识"（按需）

**技能带脚本**：`builtin-skills/api-recon/` 有 `SKILL.md` + `reference.md` + `scripts/`（spider_mpa.py、runtime_harvest.js 等）——技能是可执行能力包，不只是提示词。

**天罚现状**：`skill.load` 只有 body，无脚本；无角色→方法论路由。

**最优解**：
- 方法论路由：**采纳**（低成本，让 worker 自动知道"该加载什么"）
- 技能带脚本：**P2**（需要沙箱执行 + 版本管理，成本高）
- 天罚的经验库（带信任/投递/采纳）是 Gatyusha 没有的，保留

## 13. 协作（补充，修正此前判断） `[深]`

### 关键修正：天罚已有 kill

此前判断"天罚没有 kill"，**错误**。`insertIntents` 的 `plan.Stops` 分支会：
```go
UPDATE task_intents SET status='stopped' ...
UPDATE agent_runs SET status='stopped' WHERE id IN (SELECT run_id FROM worker_leases ...) AND status='running'
DELETE FROM worker_leases WHERE intent_id=$1
```
即：plan 里声明 stop → 运行中的 run 被终止、lease 释放。

**ARTEX 的差异只是时序**：`kill_work` 是独立工具（随时可调），天罚的 kill 在 plan 输出里（要等 planning 轮）。

**steer**：天罚 `worker_steers`（注入下轮）+ ARTEX `steer_work`（工具化）——**等价**。

**结论**：协作域**无缺口**，O 项里的"worker kill"删除。

## 14. 观测（补充） `[深]`

### Gatyusha token-meter

`observability/token-meter.ts`：按 profile / task / source（task/modeling/conversation/other）/ 日期统计 token 用量，SQL 里把任务名、profile 名、来源分类都算好，支持分页。

**天罚现状**：`worker_run_budgets` 有单次预算消耗，但**没有按任务/按天的用量统计**。

**最优解**：采纳一个简化版——`llm_usage` 表（profile_id, task_id, input_tokens, output_tokens, ts），Router 每次调用后写一行，API 按任务聚合。成本低（一次 INSERT），价值高（成本可见）。

## 15. 业务建模（Gatyusha 独有） `[深]`

`domains/modeling/service.ts`：
- 输入 `ModelingRequest`：target、auth_context、network_binding、trigger(initial/discovery/manual)、draft_from
- 输出 `ModelingSubmission`：openapi/paths/components/entities/note
- **把流量/接口整理成 OpenAPI + 业务实体**，是"业务建模"而非漏洞扫描
- 失败的 run 保留草稿（`draft_from`，宿主专用，不进模型参数）

**天罚现状**：有 `business_scenarios`（业务场景推演），但没有 OpenAPI 抽取。

**最优解**：**不做**。天罚的定位是"证据链"，不做接口文档化。业务场景已覆盖"沿业务往深处挖"的需求。

## 16. 网络作用域（关键措辞） `[深]`

`domains/network/context.ts`：
- `AsyncLocalStorage<NetworkScope>`：mode(standard/jump)、isolated、channelId、route、caFile
- `networkGuidance()` 给模型的提示，关键三句：

> "命令仅通过 HTTP 代理访问公开 Web 端点，不支持的私网/端口访问应记录**条件不足**，不得据此判断目标不存在。"
>
> "通道离线或网络工具不适配属于**执行条件不足**，不能认定为目标服务不存在、端口关闭或**漏洞阴性**。"
>
> "宿主 ADB、Frida 服务、Docker 和平台凭据不可从 Bash/MCP 访问。"

**天罚现状**：worker 只知道"访问失败"，没有"执行条件不足"的概念，容易把沙箱限制当成目标事实。

**最优解**：**采纳措辞**——已加入 `workerEvidenceRule`（"访问失败、超时、沙箱无法出网、通道不可用属于执行条件不足，不能据此判断目标不存在、端口关闭或漏洞阴性"）。

## 17. 指纹引导采集（Gatyusha 独有） `[深]`

`domains/fingerprints/orchestration.ts`：

- **有界**：最多 3 个 URL、20 秒总预算、每请求 8 秒
- **来源**：任务目标/描述里的显式 URL + modeling_targets + scope 内服务（limit 20）
- **约束感知**：deny 里有"仅被动/禁止发请求/passive-only" → 跳过所有主动请求；URL 或 hostname 出现在 deny 文本 → 标 blocked
- **不阻塞**：缺口写进 `gaps`，"没有可采集入口，正常规划继续"
- **状态机**：pending/running/done/blocked/failed/skipped

**天罚现状**：没有启动时的指纹引导，worker 自己探索时才发现。

**最优解**：**P1 采纳简化版**——任务启动时用 3 请求/20 秒换取站点指纹，失败记 `gaps` 不影响规划。收益：planner 第一轮就能看到技术栈。

## 18. 流量录制（Gatyusha） `[深]`

`domains/traffic/proxy.ts`：
- 原生 streams 保留压缩与二进制**原始字节**（不解压、不重编码）
- hop-by-hop header 过滤（connection/proxy-*/te/trailer/upgrade）
- `ScopedTrafficPolicy`：`authorize(url, method, connect)` + `capture()` + `credential` + `strictTLS`
- **每个请求过授权**，不是录完再筛

**天罚现状**：`recordproxy` 有端口映射与 CA，但授权靠 scope enforcer 在工具层，不在代理层。

**最优解**：**P2**。天罚的代理层不直接暴露给模型（worker 用 http.exchange），风险面小。若将来开放浏览器代理，再补代理层授权。

## 19. 逆向（Gatyusha 独有） `[浅]`

`domains/reverse/`：function、ghidra（VackbotFunction.java）、installation、proxy、resources、runner.mjs、runtime、session、tools——接 Ghidra 做函数级逆向。

**天罚现状**：无。

**最优解**：**不做**。天罚专注 Web/API，逆向是另一个产品面。

## 20. 下一批

第 13 资产与范围（剩余 8 文件）、第 15 经验与技能（skills 5 + builtin-skills 65）、第 16 协作、第 17 观测，以及 ARTEX `tools.go` 剩余逻辑、`tools_insert.go`、`mainagent.go`、`toolcatalog.go`。
