# 工程侧待办：问题清单与优先级（2026-12-10）

范围：TianFaSRC 平台本身（不含具体目标的挖洞进度）。依据：本地测试、CI 配置、代码扫描、线上数据（101MB / 15,564 条消息 / 5,211 次模型调用）。

## P0 正确性（影响交付可信度）

### 1. ~~CI 是红的：2 个集成测试长期失败~~ ✅ 已修复（2026-12-10）

- 根因：夹具过期（advisory 角色加入后 run 数 3→5），以及 experience 投递改为按词匹配后夹具任务标题不含 idor/越权。
- 顺带修出三个真 bug：`done` 路径重申事实不计入 recorded；目标达成后未派发方向悬挂（calibration 并发插入）；intent.finish 后零事实直接 done 被判非法。
- 现在 `go test ./...` 全绿、`go vet` 干净。

- 证据：`go test ./internal/agent` 稳定失败两条
  - `TestPlanIntentFactAndQuotaFailover`：`runs=5`（期望值不同）
  - `TestExperienceLoopDeliversToWorkerAndRecordsContradiction`：`worker delivery=[]`
- 影响：CI 里 `go test ./...` + `-race` 都会红，等于整条质量门禁失效；后续任何回归都被这两条噪声掩盖。
- 做法：定位是夹具（fixture）还是真实逻辑回归；若是夹具，修夹具；若短期无法修，显式 `t.Skip("理由")` 并在 issue 里跟踪，不要让它一直红。
- 成本：0.5–1 天。

### 2. ~~人工创建的 Finding 永远无法复核~~ ✅ 已完成（2026-12-11）

- 证据：`Store.Confirm` 要求 `evidence_bindings` 里至少一条 `role='proof'`；手工 `POST /findings`（本次 XSS）没有绑定，`evidence_version=0`，`confirm` 必然 400「缺少 proof 证据」。
- 影响：人工复核发现的漏洞只能停在 draft，进不了报告与经验沉淀。
- 落地：`POST /findings/{id}/evidence` 新增 `manual{method,url,status,request,response}`；后端 `finding.BindManual` 落成 content-addressed 快照（迁移 050 放宽 `evidence_one_source` 允许手工来源）；前端证据页新增「粘贴手工证据」表单。
- 验收：新建一条 XSS Finding → 绑定手工证据 → `:confirm` 成功（status=confirmed，evidence_version=1），正文可通过 `/evidence-bindings/{id}/body?part=response` 回读。
- 成本：1 天（后端 0.5 + 前端 0.5）。

### 3. ~~提示词与运行时契约漂移（已造成 12 次静默丢弃）~~ ✅ 已完成（2026-12-11）

- 证据：`prompt_templates` 按组织存 v1，代码 `defaultBodies` 更新后不会同步；该组织的 planner 仍按 Token 契约发 `budget_adjustment`，被新校验判 invalid 丢弃（线上 12 次 `plan_skipped`，`kept:0`）。
- 现状补丁：`BudgetDecision.Normalized()` 兜底，但提示词本身仍是旧的。
- 落地：新增 `prompt_defaults`（按版本的出厂正文注册表）与 `prompt_drifts`；`prompt_templates.default_version` 标识该行等于哪个出厂版本。
- 启动 `SyncPromptDefaults`：出厂正文有变 → 未定制的组织自动升版（`prompt.upgraded`）；已定制的只记一条 `prompt_drifts`，绝不覆盖。
- 接口/UI：`GET /agent-prompts/{role}` 返回 `drifted/default_version/default_body`；`POST /agent-prompts/{role}:apply-default` 一键应用（已为默认时幂等，不新增版本）；管理页提示条 + 按钮。
- 实测：启动同步登记 5 个角色、报 3 条漂移；对 5 个角色应用默认后 `drifted=false`，规划器正文切到含「时长由服务端固定」的新不变量。
- 成本：1 天。

### 4. 成本上限没有落地

- 证据：Token 预算已退役，`task_budgets` 仍记账；`TIANFA_TASK_TOKEN_ALERT` 只是一条警告线，不是上限；没有按日/按组织的花费上限。
- 影响：单任务可跑出 16.9M 输入 token（复盘实测），没有任何硬闸。
- 做法：保留 `task_budgets.cost_minor` 累计，加 `org_daily_cost_cap` 与 `task_cost_cap`（超限暂停并告警）；dashboard 增加今日花费。
- 成本：1 天。

## P1 可靠性与可观测性

### 5. ~~优雅关闭只覆盖 Worker~~ ✅ 已完成（2026-12-11）

- 证据：`Drain` 只处理 `role='worker'`；实测重启后仍有 `planner|interrupted`。
- 影响：统计噪声，规划轮白跑（每次 12.8s）。
- 落地：Drain 无 worker 时也会中断 planner/counter_planner/business_logic 并把 `planner_wakes` 重新置为 pending/due；重启路径 `RecoverBootRuns` 同样处理。`TestDrainInterruptsPlannerRoundAndRependsWake` 覆盖。
- 成本：0.5 天。

### 6. ~~终止原因语义混乱~~ ✅ 已完成（2026-12-11）

- 证据：同一批方向里出现 `terminal_reason=max_turns`，但实际是时长耗尽；`settle()` 的 cause 与 `terminal_reason` 两套词表未统一。
- 落地：收尾时按预算行判定真实耗尽项，写入 `cause: 人类说明`；`classifyTerminal` 先解析前缀（time_exhausted / round_limit / tool_limit / budget_exhausted / model_error / deadline），再回落旧文案；`max_turns` 旧值经迁移 052 归一为 `round_limit`。
- 成本：0.5 天。

### 7. 185 处 `_ =` 忽略错误

- 证据：`grep -rn "_ = " internal cmd`（排除测试）185 处。多数是清理动作，但 `saveMessageFull`、`event()`、`tool_calls` 状态写入也在其中。
- 影响：关键时刻的落库失败被吞，事后只能从缺数据反推。
- 做法：分级——清理类保留；状态写入类改为 `slog.Warn` 带 run_id/任务；每类给出允许忽略的理由。
- 成本：1 天。

### 8. ~~长任务的过程数据被截断且不可翻页~~ ✅ 已完成（2026-12-11）

- 证据：`conversation` 上限 400 条、`tool-calls` 200 条；实测 15,564 条消息的任务，方向视图只能看到最近一部分。
- 落地：`/conversation?before=RFC3339` 与 `/tool-calls?before=RFC3339` 支持游标，满页时返回 `X-Next-Before`；工作台时间线新增「加载更早的过程」，按游标同时拉消息与工具调用并去重前置。
- 成本：1 天。

### 9. ~~没有指标与追踪~~ ✅ 已完成（2026-12-11）

- 证据：仓库无 `/metrics`、无 prometheus/tracing 依赖；可观测性只有 slog 与 `domain_events`。
- 需要的最小指标：run 时长/轮次、每轮 token、工具失败率（按工具）、沙箱启动耗时与失败、egress 拒绝数、drain 中断数、planner 轮次与间隔。
- 落地：自建轻量 `internal/metrics`（counter + 固定桶直方图，Prometheus 文本格式），`GET /metrics` 仅回环/私网或 `TIANFA_METRICS_TOKEN` bearer；已埋点：HTTP 请求、工具调用（按工具/状态）、Worker/Planner 轮次与耗时、沙箱 Ensure 成功/失败与耗时、drain 计数、登录限速命中、保留清理计数。
- 成本：1–1.5 天。

### 10. ~~登录没有失败限速~~ ✅ 已完成（2026-12-11）

- 证据：`internal/api` 无 login 限流/锁定；仅 argon2id 的固有成本。
- 落地：内存滑动窗口（10 次/15 分钟，按 email+IP），失败计数、成功清零、窗口过期自清；超限返回 429 + Retry-After，并计 `login_throttled_total`。实测第 11 次错误返回 429。
- 成本：0.5 天。

## P2 数据、体验与长期债务

### 11. ~~数据体量与归档~~ ✅ 已完成（2026-12-11，转录层）

- 证据：DB 101MB、messages 15,564、llm_attempts 5,211；`evidence` 有 purge 迁移，但 messages/attempts 无 TTL。
- 落地：`task.Retention` 每 6 小时清理 `agent_messages`（默认 30 天，跳过 running Run）与 `llm_attempts`（默认 90 天），`TIANFA_MESSAGE_RETENTION_DAYS` / `TIANFA_ATTEMPT_RETENTION_DAYS` 可调，0 关闭；facts/findings/evidence 不动。`TestRetentionPrunesOnlyOldTranscripts` 覆盖旧行删除、新行保留、running Run 保留。

### 12. 手工 Finding 与自动 Finding 的证据口径不一致

- 自动路径有 `evidence_ids` → `evidence_bindings`；手工路径只有自由文本。建议统一：Finding 详情必须能看到"证据列表（流量/快照/artifacts）"，否则复核无从下手。

### 13. 前端质量（部分完成 2026-12-11：错误上报 + E2E 冒烟）

- 无单元/E2E（只有 Go 侧浏览器冒烟）、无错误边界、无前端错误上报；`npm audit` 已在 CI。
- 已落地：`POST /api/v1/client-errors`（限流、截断、`client_errors_total`）+ 前端 `window.onerror`/`unhandledrejection` 上报与 `ErrorBoundary`；浏览器验收扩展到登录表单字段与 `/findings/` 页面不触发错误边界。
- 仍待：Playwright 级别的多页交互用例（任务详情、方向过滤、Finding 复核连线）。

### 14. 沙箱仍是"每 Run 预创建"，不是池

- 现状：预热已做（Run 启动并行 Ensure），每次仍要起容器；镜像 501MB。
- 若追求体验：按 worker slot 维护 warm pool + `/work` reset + 换代理 token。

### 15. 迁移与备份演练

- 45 个 forward-only 迁移，无 baseline；`scripts/restore-drill.sh` 存在但未进 CI。
- 建议：夜间 job 跑一次 restore-drill；提供 fresh-install baseline（可选）。

### 16. negative 复核缺制度化流程

- 本次漏报 XSS 的根因是"否定一类时没检查另一类"。已加一条 Worker 规则，但更稳的是：每条 negative 必须声明排除的类别（注入/回显/穿越/SSRF/越权），缺项自动生成复核方向。

## 建议的下一步（按收益/成本）

| 顺序 | 事项 | 成本 | 收益 |
|---|---|---|---|
| 1 | 修 CI 两条失败测试 | 0.5–1d | 恢复质量门禁，之后所有改动才可信 |
| 2 | 手工 Finding 证据绑定 + 复核闭环 | 1d | 让刚发现的 XSS 能确认、能进报告 |
| 3 | 提示词版本同步机制 | 1d | 消除 planner 契约漂移这类静默失效 |
| 4 | 成本上限 | 1d | 防止单任务烧 16.9M token 无闸 |
| 5 | `/metrics` + 关键指标 | 1–1.5d | 之后调优有数据依据 |
| 6 | drain 覆盖 planner / 终止原因统一 / 登录限速 | 1.5d | 运维与统计变干净 |

前两项建议立刻做：一个决定"改动是否可信"，一个决定"这次挖到的洞能不能交付"。
