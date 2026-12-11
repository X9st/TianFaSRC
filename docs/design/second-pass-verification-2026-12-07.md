# 天罚 v0.1.4 二次深度复核

> **复核对象**：`/Users/asialee/TianFaSRC`，HEAD `6cce4c0`（release: 可审计的授权渗透测试 Agent（v0.1.4））
> **复核目的**：对前次评审（v0.1.3 基线）的 5 条致命/高危结论逐条复验，补全其标注为"信息不足"的 12 个模块，并对 `/Users/asialee/TianFaSRC/ARTEX-0.3.15` 做源码级三方对标
> **方法**：每条断言 → 定位到具体文件:行 → 判定「成立 / 部分成立 / 已修复 / 不成立」。不做推测，读不到的标"未覆盖"
> **结论**：前次评审 5 条中 **4 条仍成立、1 条部分成立**；但**根因定位有一处偏差**（详见 §三.4）；本次新增 8 条前次未覆盖的问题（§五）

---

## 一、复核基线的变化（必须先说清楚）

前次评审基于 v0.1.3 且多处因"设备连接超时"未读源码。本次复核发现基线已经变了：

| 项 | 前次评审认知 | v0.1.4 实际 |
| --- | --- | --- |
| ARTEX 对标 | `/Users/asialee/ARTEX/ARTEX-0.3.15` 不在授权目录，无法对标 | **已在工作区内**：`/Users/asialee/TianFaSRC/ARTEX-0.3.15`，可源码级对标（§六） |
| 内置工具数 | 38 | **仍是 38**（`internal/tool/dispatcher.go:73` 精确计数），另加 `custom__*`、`mcp__*`、MCP 浏览器 |
| 工具集构成 | 无 JS 端点、无 OAST | 新增 `js.endpoints`、`ssrf.canary`/`ssrf.poll`（DNSLog/Webhook OAST，`internal/oast/`）、`source.diff`、`traffic.coverage`、`skill.load`、`finding.verify` |
| fact.write | 只校验 a.task_id + a.organization_id | **已加 `run_id` 校验**（`fact_write.go:60`），否定结论需 ≥2 条证据 |
| finding.report 前置 | "本 Run 任意一次 HTTP 调用即可" | **收紧为同 intent 的 `http.read/exchange/replay/bash.run` 或同 intent traffic**（`dispatcher.go:772`） |
| 经验沉淀触发 | 从架构文档推测 | 已确认：`scheduler.go:196-203` 收到 `finding.reviewed` 后**自动 goroutine** 调 `experience.Propose`，无人工门 |
| capability 级联 | "需确认 scheduler 是否实现" | **已实现**，但在 `capability.Store.Invalidate`（`capability.go:219-243`），不在 scheduler |

**这份"基线漂移"本身就是一个结论**：前次评审的部分"代码证据"在 v0.1.4 已不准确，直接照抄行号做整改会把已经修好的东西再修一遍。

---

## 二、前次 5 条优先级结论的复验结果

| 前次优先级 | 结论 | v0.1.4 判定 | 关键证据 | 变化 |
| --- | --- | --- | --- | --- |
| 1（致命）复核闭环可自证绕过并自动 confirmed + 污染经验库 | **仍成立，且已升级** | `review.go:221-231` 自动置 `status='confirmed'`；证据只校验"是本复核 intent 产出的 confirmed fact"，**不校验三事实是否来自三个不同请求** | 前次只到 review.go 为止，本次打通了 review → scheduler → experience 的完整污染链（§五.N2） |
| 2（高危）policy.Authorize 全局封杀 `..` 与 `%2e/%2f/%25/%00` | **仍成立** | `scope.go:70-80` 在**任何 scope 条目匹配之前**无条件 reject，对 domain/service/url_prefix 一视同仁 | 无变化 |
| 3（高危）discovery.compare 依赖响应体 SHA256 精确相等 | **仍成立** | `discovery.go:221-241` 仍要求 `a.ResponseBodySHA256 == b.ResponseBodySHA256` | 有三处收紧（§三.3），但核心失效模式未改 |
| 4（高危）identityHeaders 随原始请求进入录制链路 | **部分成立，根因需修正** | `store.go:139-150` 原始字节进 blob、原始 header 进 DB 列；但 `store.go:185-188` **读时脱敏**（`Get(reveal=false)`） | 见 §三.4：**模型侧头部已脱敏**，真正的漏洞在 blob 明文 + `traffic.blob` 可回读正文 |
| 5（中高）无限速/熔断/请求去重 | **仍成立** | `go.mod` **无任何限速依赖**，`internal/` 无 `semaphore`/`x/time/rate`；429 只在 `llm/provider.go:192`（对 LLM 的退避） | 无变化 |

---

## 三、逐条详述（含本次新读到的边界）

### 三.1 复核自证：仍是致命问题，且利用成本比前次描述的更低

前次认为需要"调 3 次工具 + 写 3 条 fact"。实际最小路径**只需 1 次请求**：

1. `http.exchange` 发一次任意请求（哪怕返回首页 HTML 或 404），拿到一个 `tool_call_id`；该调用 `status='succeeded'` 即满足 `fact_write.go:60` 的全部条件。
2. 连续 3 次 `fact.write`，`evidence_ids` **都填同一个 tool_call_id**，summary 分别编为"基线/证明/负对照"。`fact_write.go:95` 的去重只按 `(task, polarity, summary)` 合并，summary 不同就是 3 个独立 fact。
3. `review.verify(verdict=verified, baseline/proof/control=上述 3 个 fact_id)`。`review.go:193` 只要求 `kind='fact' && state='confirmed' && source_intent_id=本复核 intent`——3 条全满足。
4. `review.go:226` 落 `status='confirmed'`，同时写 `notification_outbox` + `domain_events`。
5. `scheduler.go:196-203` 捕获 `finding.reviewed` 事件，`go captureExperience(...)` → `experience.Propose`。
6. `experience.go:129` 只校验 `status='confirmed'`；`:169-172` 因 `review_state='verified'` **直接置 `state='ready'`**，跳过 candidate 观察期。
7. `experience.go:221` 的检索条件 `state='ready' AND expires_at>now() AND source_task_id<>$2` → **立即对组织内其他任务可见**。

**这条链的脆弱点只有一处可以低成本加固**：`review.Submit` 必须校验三条 fact 对应的 `tool_call_id` 与 `traffic_id` 互不相同、指向同一 method+host+path，并且满足最小语义区分度。不需要动模型、不需要改 Prompt，只加一段 SQL 校验即可关闭整条链。

**注意**：`review.go:198-213` 已经做了 `verified 必须 3 条、not_reproduced 必须 baseline+control（缺 proof 不算修好）` 这类"防偷懒"设计，说明作者清楚风险；缺的只是**证据粒度的下钻**。

### 三.2 Scope 误杀：确认是"规范化检查放错了位置"

`scope.go:70-80`：

```go
if strings.ContainsAny(raw, "\\\x00") || strings.ContainsAny(u.EscapedPath(), "\\") {
    return deny(..., "ambiguous_path")
}
lowerPath := strings.ToLower(u.EscapedPath())
for _, fragment := range []string{"%2f", "%5c", "%25", "%2e", "%00"} { if strings.Contains(lowerPath, fragment) { ... } }
for _, segment := range strings.Split(u.EscapedPath(), "/") { if segment == "." || segment == ".." { ... } }
```

这段在 `for _, entry := range entries`（`:124`）**之前**执行。所以：

- `domain` / `service` 级授权（"这个域名的所有路径都可以测"）下，`/../../etc/passwd`、`%2e%2e%2f`、`%00` 一律被拒；
- 只有 `url_prefix` 才真正需要防"前缀逃逸"。

后果是**平台在门禁层就把路径穿越/任意文件读取/双编码绕过/空字节截断整类测掉了**，且 Agent 收到的是 `ErrOutOfScope`，与"目标确实没这个洞"在语义上不可区分——这是比误报更难发现的**系统性漏报**。

修法在 `matches()`（`scope.go:194-215`）里已有基础：`url_prefix` 分支单独做前缀比对。把 70-80 行的检查移到 `url_prefix` 分支内、并在比对前做 `path.Clean` 即可，风险面小。

### 三.3 差分引擎：核心没改，但有三处值得记录的正确收紧

`discovery.go` 本次读到三处前次未记的**正面**设计，评分时应予体现：

1. `:188-190` 强制三条流量 `sameDiscoveryTarget`（同 scheme+host+method；IDOR 族还把数字段归一化为 `{id}` 再比），避免拿不同接口瞎比。
2. `:221-224` 要求三个请求的 `RequestSHA256` 互不相同——把"同一请求重放三次"挡在门外。
3. `:231-235` 对 authorization/idor 要求 `identities[0] != identities[1]`，即基线必须与探针是**不同认证身份**，堵住"自己和自己比"。
4. `:45` 输出枚举只有 `review_required` / `inconclusive`，**结构上不可能返回 confirmed**。

但失效模式原封不动：`:236` 仍要求 `a.ResponseBodySHA256 == b.ResponseBodySHA256`（字节级全等）。任何带 `request_id`/`trace_id`/时间戳/CSRF token/广告位的响应都会落到 inconclusive。`discovery.compare` 在真实目标上基本等于"恒 inconclusive"，于是 Worker 只能回去靠 Prompt 自由发挥。

### 三.4 凭据落盘：结论成立，但前次把根因说错了一层

前次的表述是"注入的真实 identityHeaders 随原始请求进入流量录制链路，若未脱敏则凭据经 traffic.blob 回流进模型上下文"。实际代码是：

| 位置 | 行为 | 是否泄露 |
| --- | --- | --- |
| `proxy.go:295-305` | identityHeaders 写入 outbound，`DumpRequestOut(outbound, true)` | 上游真实凭据随原始报文进 `Record` |
| `store.go:139-150` | `json.Marshal(input.RequestHeaders)` 原样入库；`Blobs.Put(RequestRaw)` 原样落盘 | **DB 列与 blob 均为明文** |
| `store.go:185-188` | `Get(..., reveal=false)` 时 `mask()` 掉 authorization/cookie/set-cookie/x-api-key | **模型侧 `traffic.get`/`traffic.search` 头部已脱敏** ✅ |
| `traffic_tools.go:158` + `store.go:235-247` | `traffic.blob` → `ReadBody` → `Get(reveal=true)` → 直接返回 blob 原始字节 | **正文里的凭据/会话/表单密码可被模型读到** ❌ |
| `traffic_tools.go:134` | `traffic.get` 的 `response_body_preview` 同样来自原始 body | 同上（正文未脱敏） |

所以：

- **"凭据明文落盘"成立**（合规/数据面风险，备份、日志、pg_dump 都会带出去）；
- **"凭据必然回流模型上下文"只在正文里才有，头部已被 mask**；
- 真正需要补的是 **blob 写入前的 header 区脱敏 + `ReadBody` 的敏感字段掩码**，而不是前次建议的"确认 traffic.Record 是否脱敏"——那一步在 `Get` 侧已经做了。

另外 `recordproxy` 自己在 `proxy.go:180-196,256` 显式拒绝所有 `Upgrade`/`Sec-WebSocket-Key` 请求，所以 WS 流量不进库；这条前次判断正确。

### 三.5 限速/熔断：确认完全缺失

- `go.mod` 无 `golang.org/x/time`，`internal/` 无令牌桶、无 `semaphore`、无按 Host 的并发闸门。
- `internal/llm/provider.go:192` 的 `case 408, 429` 是**对 LLM 服务商**的退避，与目标无关。
- `internal/agent/brakes_integration_test.go` 名字容易误导：它测的是 `backoffSeconds` 与 **Planner 连续失败自动暂停**（`maxPlannerFailures`），属于调度器自保，不是目标侧熔断。

结论：多 Worker 并发打同一个 Host 仍然无节制；WAF 返回 429 时 Worker 只会继续烧预算，直到 `worker_run_budgets` 耗尽。

---

## 四、前次标注"信息不足"的 12 项：补全答案

这是本次复核最大的增量。前次因连接超时未读的文件，本次全部读到。

| # | 前次"信息不足"项 | v0.1.4 实际结论 |
| --- | --- | --- |
| 1 | `engine.go` 单 Worker ReAct 终止条件 | **硬编码 8 轮上限**（`worker_tools.go:340` `for round := 0; round < 8`）；预算由 `budget.MaxToolCalls` 二次封顶（`:405`）；模型无 tool_call 且 `facts==0` → `blocked("没有可验证的真实网络或源码观察")`，有 facts → `done` |
| 2 | 工具失败后的重试/回滚 | **无自动重试**。工具失败直接 `appendToolObservation` 记录并继续下一轮；`tool_calls` 靠 `idempotency_key`（`intent/generation/tool`）防重复发包，失败不回滚已写事实 |
| 3 | 目标漂移（Goal Drift）检测 | **代码中不存在**（`internal/agent` 全文无 drift/漂移相关逻辑）。只有 `terminal.go` 的终态归因与 `calibration.go` 的校准，没有"当前探索是否偏离 objective"的运行时判定 |
| 4 | `compaction.go` Token 阈值计算 | `available := (ContextWindow - MaxOutputTokens - 1024) * 4`（`compaction.go:27`，按 4 字符/token 估算）；单条观测预算 `observationBudget = 8000`（`:80`） |
| 5 | `budget.go` Refuel 触发阈值 | `BudgetDecision.Valid()` 硬边界：rounds 1-8、tools 1-12、tokens 1k-120k、seconds 15-300（`budget.go:23-29`）；默认 4/6/30k/120s，优先级≥8 且首次 → 5/8/45k/180s，`attempt>=2` → **收紧**为 3/4/20k/90s（`:31-44`）；续期走 `maybeRefuel`（`worker_tools.go:96`） |
| 6 | `capability` 级联失效 | **已实现**：`Invalidate` 同时 `SET state='stale'` 并把该任务的 `open/paused` intent 全部 `state='blocked', blocked_reason='capability_stale', assessment_state='requires_review'`（`capability.go:238-243`） |
| 7 | `strategy/score.go` 调度模型 | 仍为**单分数**，无车道权重、无 branch 聚合、无 revisit 条件（与 `docs/design/three-way-improvement-plan.md` P1-1 的判断一致） |
| 8 | `experience.go` 脱敏完备性 | `secretPattern`（`:68`）覆盖 URL、IPv4、Bearer/Basic、password/cookie/token/key 赋值、`-----BEGIN`、≥40 位 base64；命中即**拒绝整个字段**（`safeText`），不是替换；标题/步骤/前提/成功条件全部过此闸 |
| 9 | `experience.go` 去重与分组 | 唯一键 `(organization_id, source_task_id, method_key)`，`method_key = worker:<finding_id>:<evidence_version>`；**没有按"方法+前提+适用范围"分组**，高频同类洞各占一条 |
| 10 | 经验撤回传播（Retraction） | **无反证驱动的撤回**，只有：3 次 `contradicted` 自动 retire（`:427-440`）、`expires_at` 过期（`Propose` 默认有效期）、人工 `SetEnabled`。来源 finding 被修正时**不会**连带下架经验 |
| 11 | `traffic` 脱敏 | 见 §三.4：读头部已 mask，写库/blob 明文，正文可回读 |
| 12 | `retest/executor.go` 自动重放 | **存在且可用**：取 proof 绑定的原始请求字节 → `BuildReplayExchange` → 经 `HTTPExchange`（走 Enforcer + 身份注入）重放 → 记录新流量 → 以 body 哈希对比给出 `still_vulnerable`/`fixed`/`inconclusive`（`executor.go:96-181`）。但**只用于"修没修好"，不用于"确认前"**，也没有 PoC 最小化（剥离多余 header/参数） |
| 13 | `bench.go` 指标公式 | `Recall = Hits/Positives`；`Precision = Hits/(Hits+FalsePositives)`，且 FP 按 **negative host 上的 finding 条数**计（`bench.go:69-70,263-267`）；`cmd/bench` 有 `-min-recall`（默认 0.8）CI 门禁。**Stats 结构里没有 Token/成本/耗时/去重唯一洞**（`:78-90`） |

**对前次评分的影响**：第 6 项（capability 级联）实现得比前次估计好，第 12 项（复测）也比前次估计好；第 3 项（目标漂移）确认完全缺失，比前次"信息不足"更严重。

---

## 五、本次新增发现（前次未覆盖）

### N1（中高）`experience.Deliver` 的"最近 3 条"回退**绕过认证上下文硬过滤**

`experience.go:255-263` 的 `recent` 回退分支里直接 `continue`，位置在 `:265-267` 的 `auth_context == "authenticated" && !hasIdentity → continue` **之前**：

```go
if len(hit) == 0 {
    if len(matches) < 3 {
        matches = append(matches, scored{entry: item, score: 1, tags: []string{"recent"}})
    }
    continue          // ← 跳过了下面的 auth_context 检查
}
if item.AuthContext == "authenticated" && !hasIdentity { continue }
```

后果：一个**需要登录态**才成立的方法（如"跨账号 IDOR"）会被投递给一个**没有任何 identity capability** 的匿名任务。这比前次说的"引入噪声"更硬：它让 Planner 在不可能成立的条件下按剧本推进，浪费整轮预算。

### N2（致命，补充证据）误报污染链已打通到"跨任务可见"

详见 §三.1 第 5-7 步。前次只推断"会进入经验库"，本次确认：**事件驱动、无人工门、直接 ready、立即可跨任务检索**。同时 `Propose` 的唯一键包含 `source_task_id`，所以一条误报会在**每个**产生类似洞的任务里各沉淀一条"经验"。

### N3（高）三条复核事实可共用同一个 `tool_call_id`

`review.go:185-196` 只校验 fact 的 `kind/state/source_intent_id`，不校验 fact 的 `tool_call_id`（`fact_write.go:111` 写入）是否互不相同。即使把 §三.1 的"1 次请求"补成"3 次请求"，仍可用同一个 tool_call 写 3 条 fact 过闸。**这是 P0 修复的最小充分条件**：`review.Submit` 必须 join `exploration_nodes.tool_call_id → traffic`，要求 3 条 fact 的 traffic 互不相同且同 endpoint。

### N4（高）`enrich` 存在 DNS 时间差（TOCTOU），代理层的"固定 IP 防 Rebinding"没有覆盖富化路径

- `enrich.go:49` 用 `Enforcer.Authorize` 解析并校验 IP；
- `:65` 起却新建 `&http.Client{Timeout: timeout}` 走**默认 Transport**，`Authorize` 阶段解析出的 IP **没有被绑定到 dial**；
- `:140` 的 `tls.DialWithDialer` 同样按域名重解析。

而 `recordproxy/proxy.go:318-330` 是**先取 `target.Addresses[0]` 再固定 dial**——这套防 DNS Rebinding 的机制只在代理路径生效。攻击面：授权域名下的 DNS 记录在两次解析之间被改成内网地址，`enrich` 会直连内网且**不进 traffic 表**（前次"不走 egressd"的结论成立，但真正的风险是 IP 未绑定，而不只是审计缺失）。

### N5（中）`finding.report` 在 `bound==0` 时不阻断，但会**白烧一整份复核预算**

`reportFinding`（`finding_report.go:199-210`）无论 `bound` 是否为 0，只要 `!input.Hypothesis` 就 `CreateForFinding`。复核 intent 的预算是 8 轮/12 次工具/60k token/240s（`review.go:43-46`）。也就是说：一条**零证据**的草稿会触发一次比大多数 Worker 方向都贵的独立复核。这既是误报放大器，也是成本漏洞。

### N6（中）仍然没有 per-intent 工具裁剪，且 `settlement` 有白名单而 `worker` 没有

- `AvailableForRun`（`dispatcher.go:90-130`）只按**组织级** `tool_bindings`、`custom__*`、`mcp__*`（且要求 run 已加载对应 skill）过滤，**完全不看 intent 类型**；
- 对比之下 `settlement.go` 有 `settlementToolAllowlist = {finding.report, asset.upsert}` 且只给 1 轮/2 次工具。
- 结论：同一套"按角色裁剪"的能力已经实现过一次（settlement），只是没推广到 Worker/复核 Worker。P1 那条建议的工作量因此被前次高估了——**机制现成，缺的是配置**。

### N7（中）`bench` 指标结构缺成本维度，"追平 Gatyusha"无法证伪

`bench.Stats` 只有 `Positives/Hits/Misses/WrongFamily/FalsePositives/TrueNegatives/Unattributed/Recall/Precision/TotalFindings`。没有 `Tokens`、`CostUSD`、`WallClock`、`UniqueValidFindings`、多次运行方差。`cmd/bench` 的 `-min-recall` 只能守召回，守不住"用 3 倍 Token 换 1 个洞"。

### N8（纠正前次对标结论）ARTEX 的授权边界**弱于**天罚，不该被当作合规标杆

`ARTEX-0.3.15/guard/guard.go:1-8` 的包注释原话：

> `(The RoE authorization-scope mechanism was removed; a replacement may be added later.) Destructive/exfil gating is no longer hard-coded here — it lives in the DB intercept rules...`

即 ARTEX **没有授权范围强制**，靠 DB 里的可删除拦截规则做破坏性动作防护。天罚在 `recordproxy` + `policy.Enforcer` 上有 DNS 解析后校验、私网/元数据 IP 阻断、解析 IP 绑定、`scope_version` 变更丢弃结果。

**因此"合规与安全"这一维不能拿 ARTEX 当基准**：天罚在此项是**领先的**，真实差距在技能库与发现引擎（`ARTEX skills/` 有 5 套可执行剧本：`api-recon`、`src-hunt`、`scopesentry`、`clown-src-6k`、`playwright-cli`；天罚 `skills/` 只有 `.gitkeep`）。

---

## 六、天罚 vs ARTEX-0.3.15 源码级对标（前次无法完成的部分）

| 能力 | ARTEX-0.3.15 | 天罚 v0.1.4 | 判定 |
| --- | --- | --- | --- |
| 授权范围强制 | 已移除 RoE scope（`guard/guard.go` 注释自述），仅 DB intercept 规则 | `policy.Enforcer`：DNS 后校验、私网/元数据 IP 阻断、固定 IP dial、`scope_version` 失效 | **天罚领先** |
| 破坏性动作审批 | `intercept` 规则库 + 审批 UI（可删除的内置规则） | `needsApproval` 仅 approval/graded 模式，autonomous 全放行（`dispatcher.go:762-767`） | **ARTEX 领先** |
| 技能/剧本库 | 5 套 SKILL 包（含 src-hunt 完整方法论 + 兼容性说明） | `skills/` 空 | **ARTEX 领先（差距最大项）** |
| 流量/证据 | `evidence/store.go`、`traffic/`、`agent/finding_recorder.go` | 内容寻址 blob + `traffic` 表 + `finding_reviews` 版本化 | 大致对等，天罚证据链更结构 |
| 独立复核 | `agent/finding_workflow.go`、`retester.go` | `review.Store` 独立 intent + 三事实契约 | 天罚设计更硬，但**被自证绕过抵消**（§三.1） |
| 差分/对比 | `agent/HintTrafficSchema`、参数剥离 | `discovery.compare` 字节级 SHA 相等 | **两者都弱**，天罚更弱（有结构但失效模式明确） |
| 成本治理 | `llmpool` provider 级共享限流 + 配额分类（`IsQuotaExhaustedMessage`） | LLM 侧仅 `provider.go:192` 的 408/429 退避，无共享限流 | **ARTEX 领先** |
| 评测 | `docker-compose.bench.yml` | 12 个合成用例 + `-min-recall` 门禁 | 天罚有成体系但规模小；ARTEX 有编排无数据佐证（未深读） |

**对标结论（修正前次的一句话结论）**：
前次说"天罚在攻击深度与推理可靠性上尚未达到追平 Gatyusha 的门槛"——方向对，但**坐标错了**。天罚在"授权合规边界"上已经超过 ARTEX，在"评测框架"上有雏形；真正被拉开代差的是 **①可执行剧本库（0 vs 5）②差分引擎（字节相等 vs 语义）③成本治理（无共享限流 vs provider 级共享限流）**。这三项都不需要重写架构。

---

## 七、修正后的评分表

| 维度 | 前次 | 本次 | 变化理由（只写变动项） |
| --- | --- | --- | --- |
| a. 定位与边界 | 3.5 | **3.0** | 工具从"38 个"确认仍是 38 个且**无 per-intent 裁剪**；Worker 职责过载未缓解；但 `settlement` 白名单与 6 类终态归因是加分，故不至于更低 |
| b. 资产与攻击面建模 | 2.0 | **2.0** | `js.endpoints` 只是把 `extractJSPaths` 单独开成工具，**仍是字面量提取**（`crawl.go:294` 自述"不解析拼接与转义"）；指纹仍 16 条硬编码；WS 仍拒 |
| c. 推理与工具编排 | 3.0 | **3.5** | `capability.Invalidate` 的级联阻断已实现且质量不错；但**目标漂移检测确认完全缺失**，budget 收紧策略合理 |
| d. 漏洞发现能力 | 1.5 | **2.0** | 新增 `ssrf.canary/poll`（真实 OAST）、`source.diff`；但 discovery.plan 仍 3 条正则、skills 仍为空 |
| e. 验证与误报抑制 | 2.0 | **2.0** | fact.write 加了 run_id、finding.report 收紧到同 intent、`not_reproduced` 需 baseline+control——都是真进步；然而 **自证链只差一层 join 未补**，净持平 |
| f. 记忆与知识沉淀 | 2.5 | **2.5** | 脱敏（`secretPattern` 硬拒）、反馈证据门禁（同 intent + 采用后新证据 + helpful 需三角色）都强于前次估计；但 recent-3 回退仍在且新增绕过 auth 过滤的 bug（N1） |
| g. 成本与效率 | 2.0 | **2.0** | 无任何限速依赖；无跨 Worker 去重（仅 idempotency_key）；复核预算 8/12/60k/240s |
| h. 可评测性 | 2.0 | **2.0** | 12 用例、有 `-min-recall` 门禁；Stats 无成本/唯一洞/方差 |
| i. 合规与安全 | 3.0 | **3.0** | Scope 误杀与 MCP 出口未修；但确认读时头部脱敏、WS 硬拒、私网阻断扎实（相对 ARTEX 领先） |
| **均值** | 2.5 | **2.5** | 结构性短板未动，但多处"看起来是空壳"的模块实测有真东西 |

---

## 八、修订后的 P0 / P1 / P2（只列与前次的差异）

### P0（前次 3 项全部保留，工作量下修）

| 项 | 变化 | 最小改动点 |
| --- | --- | --- |
| P0-1 封堵复核自证 | **具体化为一段 SQL** | `review.Submit` 在 `review.go:196` 之后加：3 条 fact 的 `exploration_nodes.tool_call_id` 互不相同 → join `traffic` 得 3 条 `traffic_id`，要求同 host+method+path 且互不相同；SSRF 族要求存在 `ssrf_canary_hits`。**1 人天**（前次估 2-3） |
| P0-2 Scope 误杀 + MCP 出口 | 定位更精确 | 把 `scope.go:70-80` 的三段检查移入 `matches()` 的 `url_prefix` 分支；`forwardMCP` 增加私网/元数据 IP 阻断与解析 IP 绑定。**1.5 人天** |
| P0-3 限速/熔断/写护栏 | 不变 | `recordproxy` 按 Host 令牌桶（需引入 `golang.org/x/time/rate`）+ 连续 429/503 指数退避 + `enrich` 改走固定 IP dial。**3 人天** |

### P1（调整顺序，新增 N1/N4）

1. **语义差分引擎**（原 P1-1，仍最高优先）：动态字段剥离 → JSON 结构 diff → 耗时基线 → 报错指纹。
2. **技能库**（**从 P2 提到 P1**）：ARTEX 已有 5 套可读的 SKILL 包可直接作为结构参考；`skills/` 为空是当前最不对称的短板。**3-5 人天**，投入产出比高于任何模型侧调优。
3. **per-intent 工具裁剪**（工作量下修）：`settlement.go` 的白名单机制已存在，抽成 `intentKind → allowlist` 配置即可。**1-2 人天**（前次估含在 7-10 人天内）。
4. **修 N1 + N4**（新增）：`experience.Deliver` 把 recent-3 回退移到 `auth_context` 过滤之后（宁缺毋滥可另外讨论，但**不能绕过硬过滤**）；`enrich` 绑定 `Authorize` 解析出的 IP。

### P2（保留，补充成本维度）

1. 评测扩容：12 → 40+ 用例，`bench.Stats` 增加 `Tokens/CostUSD/WallClock/UniqueValidFindings`，≥3 次重复取均值。
2. 状态机演进：车道权重、branch 聚合、revisit 条件（`three-way-improvement-plan.md` P1-1/P1-2 已给出方案）。
3. 经验撤回传播：来源 finding 被 `fact.correct` 修正时，连带把派生经验转 `stale` 并触发重核。

---

## 九、仍缺的材料（真正剩余的缺口）

前次列的 4 类，本次已补 3 类（源码全部自读，ARTEX 已对标）。**真正还缺的只有运行数据**：

1. 最近 2-3 次真实运行/靶场跑的 `cmd/bench -json` 输出（含 `tasks`、`findings`、`tool_calls`、token 汇总）——没有它，h 维只能按"用例数少"静态判分，无法验证"误报主要来自哪一层"。
2. `experience_entries` 与 `experience_deliveries` 的实际分布——用来验证 N1（recent 回退）在真实数据里的命中率是否显著。
3. WAF/429 的真实遭遇记录——用来校准 P0-3 的限速默认值（当前无任何可调参数）。

其余项（engine/scheduler/compaction/budget/capability/score/experience/store/retest/bench + ARTEX 对标）本次均已闭环，不需要再补。
