# 2026-12-10 → 12-11 变更记录

范围：`cc9a4f7`（12-10 起点）之后的全部提交，含合并的 30 个远端提交。
当前 HEAD：`8947395`，已推送 `origin/main`，部署镜像同源。

---

## 一、修复 CI 长期红灯（`8c7c227`）

**问题**：`TestPlanIntentFactAndQuotaFailover`、`TestExperienceLoopDeliversToWorkerAndRecordsContradiction` 长期失败。

**做法**
- 夹具按角色取 run（advisory 角色使单次 Start 的 run 数 3→5），补 `backupCalls/measured` 期望。
- 夹具任务标题补 idor/越权领域词（投递改为按标题/标签词匹配）。

**顺带修出的真 bug**
- `done` 路径命中 `existingFact` 只 `reconfirm`、不计 `recorded` → `done` 被判 `ErrInvalid`。
- 目标 `met` 后未派发方向悬挂：calibration 在 SELECT 与 INSERT 之间目标被 prove → 方向永远 open，任务无法 completed。改为原子 `INSERT ... SELECT WHERE g.state='open'`，`ProveGoal` 达成时停止该目标下 open/leased/blocked 方向并清租约，`Reconcile` 兜底清理。
- `intent.finish` 成功后零事实直接 done 被拒：用收口调用本身作为 evidence 补一条事实。

**验证**：`go test ./...` 全绿，`go vet` 干净。

---

## 二、预算对齐 ARTEX（`372cebe`）

**问题**：方向跑 5 分钟就"单次运行时长用尽"，收尾还写"未返回结论"。

**根因（三处叠加把 1800s 压回 300s）**
1. 规划器 `worker_budget_adjustment` 可下调 `max_seconds`（300）覆盖 claim 的 1800。
2. `maybeRefuel` 沿用旧上限（8 轮/12 工具/300 秒），补油把 1800 写成 300。
3. 数据库约束仍是 `rounds<=8 / tools<=12 / seconds<=1800`，收尾 `+10 轮` 违反约束 → settle 抛错。

**做法**
- 服务端固定 `TIANFA_WORKER_RUN_SECONDS`（默认 1800）、`TIANFA_WORKER_MAX_TURNS`（0=不限）。
- 调整只能延长（`GREATEST(请求值, 下限)`），规划侧 rounds/tools 一律忽略。
- refuel 只加不减（+50%，至少 +300s，上限 86400）。
- 收尾 10 轮 / 300 秒（ARTEX `wrapupTurnDefaults=10`）。
- 迁移 `000046` 放宽边界（rounds→500、tools→5000、seconds→86400）。
- `Reconcile` 把在跑 Run 的预算抬回下限；`fact.write` 自动补 `evidence_ids`。

**验证**：新 Run `max_seconds=1800`，补油后 2700/4050 且不再回落；新增"调整不得低于下限"回归测试。

---

## 三、手工证据绑定（`ca8dcc1`）

**问题**：`Confirm` 要求至少一条 `proof` 绑定，人工创建的 Finding 无任何证据来源 → 永远 draft。

**做法**
- `finding.BindManual`：粘贴的请求/响应写成 content-addressed 快照，绑定 role 并递增 `evidence_version`；空响应/非 http URL/非法 role 拒绝。
- 迁移 `000050`：`evidence_one_source` 允许 `metadata.kind='manual'` 的快照无录制来源。
- `POST /findings/{id}/evidence` 增加 `manual` 分支。
- 前端证据页新增「没有录制流量？粘贴手工证据」表单。

**验证**：`TestManualEvidenceUnblocksConfirmation`；实测新建 XSS Finding → 绑定 → `:confirm` 成功（`confirmed`, `evidence_version=1`），`/evidence-bindings/{id}/body` 可回读原文。

---

## 四、提示词漂移机制（`920a4d3`）

**问题**：每个组织把默认提示词复制进库后不再跟随代码；planner 一直按已退役的「8 轮/300 秒」契约发预算，被静默丢弃（线上 12 次 `plan_skipped`）。

**做法**
- `prompt_defaults`：出厂正文按版本注册（hash 相同则版本不变）；`prompt_drifts`：每组织/角色/出厂版本一条；`prompt_templates.default_version` 标识来源。
- 启动 `SyncPromptDefaults`：未定制且出厂版本前进 → 自动升版；已定制 → 只记 drift，绝不覆盖。
- `GET /agent-prompts/{role}` 返回 `drifted/default_version/default_body`；`POST /agent-prompts/{role}:apply-default` 一键应用（已是默认时幂等）。
- 规划器不变量同步改写为「时长由服务端固定，`worker_budget` 仅为建议」。

**验证**：3 条集成测试；实测启动报 3 条漂移，对 5 个角色应用默认后 `drifted=false`。

---

## 五、运维三件（`6d7a5e8`）

| 能力 | 做法 | 验证 |
|---|---|---|
| `/metrics` | 轻量 `internal/metrics`（counter + 固定桶直方图，Prometheus 文本）；仅回环/私网，或 `TIANFA_METRICS_TOKEN` bearer | `curl /metrics` 200，含 `http_requests_total`、`tianfa_build_info` |
| 登录限速 | email+IP 15 分钟窗口，10 次失败后 429 + Retry-After，成功清零 | 第 11 次错误返回 429，`login_throttled_total` +1 |
| 转录保留 | `task.Retention` 启动即跑、每 6 小时；`agent_messages` 30 天（跳过 running Run）、`llm_attempts` 90 天；0 关闭 | `TestRetentionPrunesOnlyOldTranscripts` |

埋点覆盖：HTTP、工具调用（tool/status）、Worker/Planner 轮次与耗时、沙箱 Ensure、drain、登录限速、保留清理。

---

## 六、planner drain / 终止语义 / 分页 / 前端质量（`8947395`）

- **drain 覆盖规划轮**：无 worker 时也中断 `planner/counter_planner/business_logic` 并重挂 `planner_wakes`；重启恢复同样处理。
- **终止原因归一**：收尾按预算行判定真实耗尽项，写 `cause: 人类说明`；`classifyTerminal` 先解析前缀（time_exhausted / round_limit / tool_limit / budget_exhausted / model_error / deadline），旧 `max_turns` 经迁移 `052` 归一为 `round_limit`。
- **过程分页**：`/conversation`、`/tool-calls` 支持 `?before=RFC3339`，满页返回 `X-Next-Before`；工作台新增「加载更早的过程」，消息与工具调用合并去重。
- **前端质量**：`POST /api/v1/client-errors`（限流/截断/指标）+ `window.onerror`、`unhandledrejection`、`ErrorBoundary`；浏览器验收扩展为登录表单字段 + `/findings/` 不触发错误边界。

**验证**：drain 规划轮用例、终止分类、客户端错误接口、浏览器冒烟均通过；迁移到 `052`；实测错误上报 204 且指标 +1，无效游标 400、有效游标 200。

---

## 七、合并远端 30 个提交（`6837a9f` 及之前）

浏览器能力：`browser.exec`（Playwright CLI 全命令）、文件上传通道、身份注入 + profile 按身份共享、会话导出为 HTTP 身份、重启可见上一轮、接管视图。
Agent 修复：进程中断不再判死方向（`infra_retries` 退还额度）、模型失败不再消耗方向额度、入参被拒时把真实原因告诉模型、预算落库前边界归一。
规则/字典：`playwright-browser-mcp.md` 大改、`spring-boot-paths.txt`、`system-paths.txt`。

**部署**：沙箱镜像重建（534MB，新增 `file/sqlite/binutils`）、browser sidecar 新增 profile 卷与 `TIANFA_BROWSER_DRIVER=playwright`、app/dockerproxy 同镜像、egress `172.30.0.2`、迁移到 `052`、`health=200`。

---

## 八、迁移一览

| 版本 | 内容 |
|---|---|
| `000046` | 预算边界放宽（rounds/tools/seconds） |
| `000047`-`000049` | 远端：intent provider 重试、run error detail、infra 重试 |
| `000050` | 手工证据快照允许无录制来源 |
| `000051` | 提示词漂移（defaults/drifts/default_version） |
| `000052` | `max_turns` → `round_limit` |

## 九、当前状态与待办

- 代码：`main` = `8947395`，工作区干净；`go test ./...` 全绿、`go vet` 干净、OpenAPI `-check` 通过。
- 部署：app 镜像同源运行，`/metrics`、`/health/live` 正常。
- 工程清单（`2026-12-10-engineering-backlog.md`）P0/P1 已全部关闭；剩余为体验型项：Playwright 级多页交互用例、沙箱 warm pool、前端骨架屏与可访问性。
