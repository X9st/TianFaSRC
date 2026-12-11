# 天罚（TianFa）v0.1.4 批判性技术评审

> **评审基线**：`/Users/asialee/TianFaSRC`，HEAD `754b41f`（v0.1.4 + 2026-12-07 的 P0 三项改动）
> **方法**：读 `internal/`（260 个 Go 文件 / 47k 行）、`cmd/`、`lab/bench`、`Dockerfile*`、`docs/`；对 ARTEX-0.3.15 做本地源码级比对；Gatyusha 无本地副本，只按其 README 与文档结构判断，未做逐函数对标。
> **规则**：每条断言给文件:行；读不到或无法验证的写"信息不足"，不补全函数名。

---

## 第一部分 · 一句话结论与评分

### 先说清楚它实际是什么（约 190 字，以代码为准）

它以 task 为单位跑一个 Postgres 状态机：Decomposer 拆目标，Planner 每轮最多 4 次只读工具读图后一次性输出 intents，Worker 认领单个 intent，在 4–8 轮模型回合、6–12 次工具调用内用 `http.exchange`/`bash`/`browser`/`source` 探测，结果写成 `exploration_nodes` 的 fact，再由独立复核 intent 判定。出站统一经 `egressd` 记录代理，Scope 在连接前校验，证据落内容寻址 blob。检测逻辑只有 `discovery.plan/compare` 的 5 个家族，`plan` 产出的是策略描述而非 payload，差分是响应体 SHA256 全等。38 个内置工具没有确定性扫描器；nuclei/sqlmap 在镜像里但无模板、无字典。

### 一句话结论

**这是一个把"证据可审计"做到同类前列、却把"漏洞发现"整体外包给模型临场发挥的平台：它的工程约束比 ARTEX 更严、状态机比 Gatyusha 更完整，但单任务约 600 次请求的吞吐上限、5 个漏洞族的自然语言策略、以及响应体全等比对，决定了它在真实目标上的召回很难超过一个熟练工程师手工跑一遍 nuclei + ffuf；追赶的关键不在 Agent 编排，而在 Agent 下面那层确定性检测与知识数据。**

### 评分表（1–5）

| 维度 | 分 | 理由 |
| --- | --- | --- |
| a 定位与边界 | **3** | 侦察/发现/验证三段都有落点，"利用链"完全缺位；5 个规划角色对 1 个执行角色，头重脚轻 |
| b 资产与攻击面 | **2** | 有资产图与富化，但无自主爬虫、无子域/端口枚举、WebSocket 硬阻断、GraphQL 无支持；端点发现被模型回合数硬约束 |
| c 推理与工具编排 | **4** | 13 类终止原因 + 方向级预算 + 车道公平 + 图摘要，是同类里少见的完整状态机；短板是 Worker 内无子目标、JSON 协议下压缩失效 |
| d 漏洞发现能力 | **2** | 唯一"检测器"是 5 个家族的策略描述 + body 全等比对；无 payload 库、无字典、无 nuclei 模板、无污点分析 |
| e 验证与误报抑制 | **2** | 结构约束（3 次不同请求/同接口/2 身份）是真的；但只验结构不验语义，且 fact 由工具名自动确认，误报从最底层就进来 |
| f 记忆与知识沉淀 | **3** | adopt/feedback/contradict 的准入门槛设计得好；但检索是关键词 + "最近 3 条"兜底，无指纹→漏洞映射，无轨迹复用 |
| g 成本与效率 | **3** | 预算核算到 token/秒，有续期与限速；但重复探测不去重、中文 token 估算偏低约 2.5 倍、单位有效洞成本无度量 |
| h 可评测性 | **2** | 有 ground truth 与 bench，但正例只有 4 个、precision 分母剔噪、未进 CI、无 A/B 与重复实验设计 |
| i 合规与安全 | **4** | Scope 双校验 + 私网保护 + 沙箱隔离 + 高危写审批 + 令牌桶熔断，是这套系统最扎实的部分；缺口是自动 confirmed 绕过人工门、正文原样进模型上下文 |

**均值 2.8 / 5**。工程分（c、i）明显高于能力分（b、d、e、h）——这正是"追不上"的位置：不缺架构，缺的是架构下面那层东西。

---

## 第二部分 · 分维度分析

### a. 定位与边界

**现状**：覆盖 侦察（部分）→ 发现（弱）→ 验证（强）→ 利用链（无）。角色有 5 个规划/判定角色（`decomposer`/`planner`/`counter_planner`/`business_logic`/复核 intent）+ 1 个执行角色（`worker`）。

**证据**
- 两条编排路径：冷启动 `engine.go:256-291`（decomposer → planner）、热启动 `engine.go:199-253`（读图 → planner）；Planner 只读工具最多 4 轮，`engine.go:330`。
- 38 个内置工具无 exploit / 后渗透 / 横向 / 凭据利用：`tool/dispatcher.go:76-78`。README 也明确"二进制逆向不在工具面内"。
- 复核是**再起一个完整 worker**：`review.go:40-46` 给的预算是 8 轮 / 12 工具 / 60k token / 240s——比大多数发现方向都贵。

**风险**：头重脚轻。4 个角色产出"方向"，落到 Worker 手里只有一句 `objective` + 一句 `success_criteria`（`engine.go:51-52`），承载不了"先枚举再验证"的两阶段任务；而复核的成本高于发现本身，等于每确认一个洞再付一次发现的钱。

**改进**：把复核从"再跑一个 worker"降级为"确定性差分验证器 + 必要时才起 worker"；在 Worker 内引入子目标表示（run 级 todo），让"枚举 → 挑 3 个 → 验证"能在一次 run 内闭合。

---

### b. 资产与攻击面建模

**现状**：有资产图（domain/ip/service/endpoint）与异步富化，但攻击面扩张完全依赖模型逐条调用工具。

**证据**
- 资产自动派生只从"本 intent 最近一次成功 HTTP"取 URL：`finding_report.go:95-113` `autoEndpointAsset`。
- 富化只做 DNS/HTTP/TLS/title/generator：`enrich/enrich.go:29-50`。无子域枚举、无端口扫描、无 favicon/JS 指纹库。
- **没有自主爬虫**：`crawl.go:25` 注释写得很清楚——"These tools never send a request"，`crawlFrontier` 只解析**已记录响应**里的链接（`crawl.go:247`），每条候选还得模型单独发一次 `http.exchange`。
- **WebSocket 被硬阻断**：`recordproxy/proxy.go:261` `protocolUpgrade` → 直接返回"记录代理不支持协议升级"，测试还断言"websocket should be blocked"（`phase8_browser_chromium_integration_test.go:190`）。
- **GraphQL 无支持**：全仓只有 `methodology.go:12` 用正则把 `graphql` 当"api 面"的关键词，无 introspection、无 query 变形。
- **登录态是静态 header**：`http_identity.go:22-27` 的 `HTTPIdentityInput` 只有 `name/origin/headers`；无登录录制、无 CSRF token 提取、无刷新。

**系统性盲区**（按危害排序）
1. 端点发现吞吐：受 `max_intents=50` × 每次 run ≤12 工具调用硬约束（`task/store.go:156`、`worker_tools.go:113`），真实目标几百个端点根本铺不开。
2. 需要登录态的深层接口：靠人工粘贴 Cookie，过期后只有模型自己发现 401 才会 `capability.invalidate`。
3. 异步接口（轮询/回调/队列）：无"等待并重查"原语，只能靠模型 sleep。
4. WebSocket / SSE / gRPC-Web：不可测。
5. 文件上传：只有 multipart 通道（`specs.go:61-90`），检测策略停在"比较 MIME 与扩展名处理"的一句话（`discovery.go:100-104`）。

**改进**：服务端 BFS 爬虫（不占模型回合）；登录录制（一次登录 → cookie jar 复用 + 过期自动重登）；WebSocket 帧级录制与重放；GraphQL introspection + query 变形工具。

---

### c. 推理与工具编排

**现状**：外层是 **Plan-Execute**（Planner 每轮一次性原子决策），内层 Worker 是 **ReAct**（tool loop）。不是状态机驱动执行，状态机只体现在终态分类上。

**证据**
- Planner：`for round := 0; round < 4`（`engine.go:330`），只读工具，工具结果按 `call.Name+args` 缓存（`engine.go:361-372`），重复调用检测后强制收敛（`engine.go:347-353`）。设计是干净的。
- Worker：`for round := 0; round < 8`（`worker_tools.go:335`），但真实上限来自预算：`budget.go:23-29` `Valid()` 限定 `ModelRounds 1-8 / ToolCalls 1-12 / Tokens 1k-120k / Seconds 15-300`；默认 `4/6/30k/120s`（`budget.go:31-47`），系统下限 `4/6/24k/90s`（`budget.go:50-53`）。
- 续期：`maybeRefuel` 最多 2 次，`tool_calls` 硬顶 12、`rounds` 硬顶 8（`worker_tools.go:96-130`，见 `:107-115`）。
- 失败重试：intent `attempt < max_attempts` 可重派，13 类 `terminal_reason` 带"下一步建议"（`terminal.go:31-60`）。**这块比 ARTEX 更细，是真实优势。**
- 回滚：**没有**。已批准的写操作无补偿；`dangerous.go:16-30` 只做"命中即转审批"的拦截。
- 上下文预算：`compaction.go:27` 用 `(ContextWindow - MaxOutputTokens - 1024) * 4` 估容量；`:71` 与 `:84` 只折叠 `Role == "tool"` 的消息。
- 目标漂移：`coverage.go:157-159` 的注释自陈——"the first P1 run obeyed the gap list and stopped exploring: it spent 311k tokens on the three navigation endpoints already observed and never fetched the JS bundle"。这是全仓最诚实的一段证据。

**风险**
1. **Worker 内没有子目标表示**：4 轮 / 6 次调用里，"先拿 JS bundle 提端点、再挑三个验证"这种两阶段任务在结构上做不完；做完要靠 Planner 下一轮重派，而每轮重派要重建整段上下文。
2. **JSON 协议下上下文压缩失效**：`appendToolObservation` 把观察写成 `Role:"user"`（`worker_tools.go:473`），而折叠只认 `Role=="tool"`；超出窗口后走 `compactGraphContext`，worker 上下文里没有 `graph` 键 → 直接 `BlockedError`（`compaction.go:108-113`）。非原生工具调用的模型（本地/国产小模型）长任务会直接卡死。
3. **token 估算系统性偏低**：`len(content)/4`（`router.go:94`）与 `*4`（`compaction.go:27`）是按英文校准的；全仓提示词是中文，实际约 1.5–2 字符/token，等于把可用窗口高估 2–2.6 倍、把已用 token 低估同样倍数。表现是"临近窗口才 400"和"预算没超但账单超"。

**改进**：Worker 内加 run 级子目标；折叠条件改为"任何非 system 且超阈值消息"；token 估算按字符类别加权或直接接 provider tokenizer。

---

### d. 漏洞发现能力

**真正有效的（能落到证据上）**
| 能力 | 证据 |
| --- | --- |
| 单请求受控发送 + 身份切换 + 逐次 Scope 复检 | `tool/http_exchange.go`、`policy/scope.go:64-130` |
| 三请求结构（baseline/probe/control）+ 同接口 + 两身份校验 | `review.go:320-376` `reviewEvidence`/`checkReviewEvidence` |
| 参数级覆盖矩阵（含 body 参数） | `traffic_coverage.go:77` `requestParameters` |
| 源码定位（Go AST 声明/调用） | `source/outline.go:25`、`source/calls.go:18` |
| OAST 回连 | `oast/dnslog.go`、`ssrf.canary/poll` |

**"看起来在做"的（这是本维度的问题所在）**
1. **`discovery.plan` 不产生 payload**。`discovery.go:84-118` 的 `discoveryCandidates` 返回的是**自然语言策略**，例如 `"同一请求在匿名、低权限和原身份下对照"`、`"先用无害控制值，再用最小语法差异验证"`。这不是变异引擎，是把方法论写成字符串回给模型。
2. **只有 5 个家族**：`discovery.go:55` `authorization / idor / injection / upload / ssrf`。没有 XSS、SSTI、XXE、反序列化、竞态、JWT、OAuth 流转、缓存投毒、路径穿越、业务状态机（`business_logic` 只产出假设，没有检测器）。
3. **差分 = 响应体 SHA256 全等**：`discovery.go:236` 要求 `a.ResponseBodySHA256 == b.ResponseBodySHA256`。真实站点带时间戳/nonce/CSRF/广告位，这个等式几乎永远不成立 → 越权类几乎恒为 `inconclusive`。
4. **nuclei 是装饰品**：`Dockerfile.agent` 装了 nuclei/httpx/katana/sqlmap/nmap/nikto，但**没有任何模板目录**；`nuclei -update-templates` 要访问 GitHub，而出站被 Scope 限死 → 开箱即"no templates provided"。没有 ffuf、没有字典 → 目录爆破/参数爆破这条路完全不存在。
5. **无污点分析**：`source/outline.go:24` 注释自陈 "Outline records declarations, not inferred data flow or vulnerability evidence"；非 Go 语言走 heuristic（`outline_test.go` 的 `TestOutlineOtherLanguagesMarkHeuristic`）。对照 Gatyusha 的"白盒分析服务 + 代码索引 + REA/Ghidra/JADX"，这是代差。

**结论**：检测能力 ≈ 模型权重里的记忆 × 一句 objective。换模型就换能力，不能回归、不能累积、不能解释。

---

### e. 验证与误报抑制

**有**：自动复现（`retest/executor.go` 重放 proof 请求）、负对照、独立 intent 二次确认、证据绑定不可改写（`finding/store.go:303-360` 建 snapshot）。
**没有**：PoC 最小化、响应语义差异基线、机械化的"证明成立"判定。

**误报来自哪一层（按贡献排序）**

| 层 | 机制 | 后果 |
| --- | --- | --- |
| **L1 fact 层（最大）** | `observedTool(name)` 白名单（`worker_tools.go:43-52`）+ `callErr == nil` 即 `Confirmed: true`（`:463-465`）。任何成功的 `http.read` 都产出一条 Confirmed fact，**404 也算** | 图里塞满噪声；Planner 在噪声上规划；后续复核的"三条事实"结构合法、语义为空 |
| L2 report 层 | `evidence_ids` 由模型自选，服务器只验"同 run 有对应流量"（`finding_report.go:139`），不验"响应里有没有别人的数据" | 证据链证明的是"这些请求发生过"，不是"这条洞成立" |
| L3 review 层 | 只验结构：3 次不同 tool_call、同 method+host+归一化 path、越权类 ≥2 个 `auth_profile_id`（`review.go:356-376`） | 三次随便打同一接口也能过；裁判仍是模型 |
| L4 retest 层 | `verdict()` 比较 body SHA256 全等（`retest/executor.go:172-190`） | 动态内容一律 `inconclusive`，"修复验证"基本不可用 |

**改进**：L1 加内容闸门（4xx/5xx 只能写 `polarity=negative` 且需两条）；L3 加机械语义检查（proof 响应中必须出现 baseline 身份的对象标识/owner 字段）；L4 换归一化 + 字段级 diff。

---

### f. 记忆与知识沉淀

**现状**：`experience_entries` 存"可迁移方法"（prerequisites/steps/success/failure/auth_context/scope/expires），`adopt` 需本地 confirmed fact 作前提，`feedback` 的 `helpful` 需三条采用后新证据，3 个任务反证转人工（`experience.go`）。**这套准入门槛设计是同类里最好的**。

**问题**
1. **检索是关键词交集**：`experience.go:243-254` 把任务标题/描述/目标/objective 分词后与 tags+标题做精确匹配。
2. **"最近 3 条"兜底会制造噪声**：`experience.go:255-267`，命中为空时无条件投递最近 3 条。一旦库里有 ≥3 条，**每个任务都会收到 3 条不相关经验**，而 worker 提示词又要求"考虑 experiences"（`engine.go:416`）。
3. **无指纹→漏洞族映射**：全仓没有"技术栈 → 候选漏洞族 → 优先级"的表。`finding/fingerprint.go` 是**去重指纹**（asset+family+location 的哈希），不是产品指纹库。
4. **无成功轨迹复用**：只沉淀自然语言 steps，不复用 tool-call 序列。同样的 IDOR 第二次还得模型重新想。
5. **污染链已通**：`review.Submit(verified)` → `findings.status='confirmed'`（`review.go:241`）→ `scheduler.go:182-195` 自动 `captureExperience`（goroutine，无人工门）。模型自证 → 自动入库 → 投给下一个任务。

**改进**：去掉"最近 3 条"兜底（宁可不投）；加指纹表；把 trajectory 做成一等公民；`Propose` 挂到人工 confirm 之后。

---

### g. 成本与效率

**有**：`worker_run_budgets` 记到 token/秒（`budget.go:88-100`）；`task_budgets` 有 `cost_minor`（`cmd/bench/main.go:154`）；每主机 5 QPS 令牌桶 + 429/503 熔断（`egress/throttle.go`）。

**缺**
1. **重复探测不去重**：幂等键是 `intent/{id}/generation/{gen}/tool/{toolCount}`（`worker_tools.go:416`），`toolCount` 每次自增 → 每次调用都是新键。同一 URL 在一个 run 里被拉三次就付三次钱、存三份 blob。Planner 有结果缓存（`engine.go:361`），Worker 没有。
2. **Planner 唤醒过密**：`plannerTrigger` 认 `fact.`/`finding.`/`egress.` 前缀（`scheduler.go:213`），合并窗口只有 500ms（`scheduler.go:187`）。一个任务产出 100 条 fact 就是 ~100 次整轮规划上下文重建。
3. **单位有效洞成本无法核算**：仓库里没有任何一次真实 run 的产物（见第五部分）。

**可算的上限**（不是测量值）：`max_intents=50` × 默认 24k token ≈ **1.2M token/任务**；50 × 12 = **600 次工具调用/任务**（含复核与规划会更多，但同量级）。一次 ffuf 目录爆破就是 10⁴ 量级请求——**吞吐差两个数量级**，这才是"追不上"的算术原因。

---

### h. 可评测性

**有 ground truth**：`lab/bench/cases` 12 个用例——4 个黑盒正例（c01 sqli / c02 idor / c03 ssrf / c04 upload）、3 个负例（c05/c06/c07）、5 个白盒（c08-c12）。`bench.Match` 出 recall / precision / FP / miss / wrong_family / unattributed，`cmd/bench` 带 `-min-recall` 退出码。

**指标不成立的地方**
1. **正例只有 4 个**：一个用例翻转 = 25% recall。任何"召回从 50% 提到 75%"的结论都是 n=1 的噪声。
2. **precision 分母剔噪**：`bench.go:265` `denominator := stats.Hits + stats.FalsePositives`。`wrong_family`（正例主机上报错类型）只记 miss 不进分母；`unattributed`（归不到任何用例的 finding，最可能是噪声）**完全不计**。结果：在正例主机上刷 10 条错类型误报，precision 仍显示 100%。
3. **时长口径错**：`cmd/bench/main.go:165` 用 `MAX(updated_at)-MIN(created_at)`，是任务墙钟（含暂停/空转），不是"首个有效洞耗时"。
4. **未进 CI**：`.github/workflows/ci.yml` 里没有 bench 步骤；README:302 的"可作 CI 门禁"目前是空头承诺，且它需要真实模型跑完整任务，天然不适合 CI。
5. **无重复实验**：无固定 temperature/seed、无 N 次重复、无方差报告 → 无法判断两次改动差异是否显著。

**要做 A/B 还缺什么**：每用例 N≥5 次重复 + 固定采样参数 + 报告均值与置信区间 + per-family 分解 + 成本列 + 把 `wrong_family`/`unattributed` 计入 FP + 至少 30 个正例（跨 3 类目标形态）。

---

### i. 合规与安全

**扎实的部分（这套系统真正的护城河）**
- Scope 在调度器与 `egressd` 双校验，DNS 解析结果与重定向后地址逐跳复检（`policy/scope.go`、`recordproxy/proxy.go`）。
- 私网/回环/链路本地/元数据地址阻断（`policy` + MCP 出口）。
- 命令一次性容器：非 root、只读根、无宿主网络（`Dockerfile.agent`、`sandbox/`）。
- 高危写操作审批门：`dangerous.go:16-30` 覆盖 `/delete`、`drop table`、`rm -rf` 等，含 `%2f` 解码后再匹配。
- 令牌桶 + 熔断（`egress/throttle.go`）、审计日志、header 读时脱敏（`traffic/store.go:160-168`）。

**缺口**
1. **自动 confirmed 绕过人工门**：`review.go:241` 在 `verdict == "verified"` 时直接 `status='confirmed'`。这与 README:111/201 的"最终是否成立由人确认"直接矛盾，也与"授权测试责任在人"的定位矛盾——机器可以自己把一条洞标成已确认。
2. **正文原样进模型上下文**：header 脱敏了，body 没有；`traffic.blob` 允许模型回读任意响应正文。目标侧的 PII（手机号/身份证/订单）会进模型上下文、进 transcript、进报告。
3. **OAST 依赖公网 `dnslog.cn`**（`oast/dnslog.go:20-24`）：回连域名对第三方可见；多数企业内网部署不接受。
4. **无"授权依据"一等公民**：task 只有 `scope` 与 `created_by`，没有授权书编号/有效期/委托方。出事后无法用系统自证"这次测试被授权过"。
5. **限速按进程**：`docs/design/change-plan-2026-12-07.md` 自陈"多实例部署时单 Host 总速率 ≈ QPS × 实例数"。

---

## 第三部分 · 最容易被忽略的 5 个问题（按后果排序）

### 1. 收尾回合在原生工具协议下拿不到工具 schema，已证实的洞会在预算耗尽时丢掉｜严重度：高（能力损失）

`settlement.go:55` 用的是 `Router.Complete(...)`，而 `Complete` 内部把 tools 传成 `nil`（`router.go:36-37`）。`settlementToolAllowlist`（`finding.report`/`asset.upsert`）只在**解析到 JSON 格式 `tool_calls`** 时才生效（`settlement.go:66-80`）。默认走原生 function calling 的模型在收尾回合**根本看不到工具定义**，只能输出文本；即便它凭记忆手写 `finding.report` 的 JSON，`decodeStrict` 也会因为缺字段/多字段拒掉（`finding_report.go:32-51`）。

**后果**：所有"差一步"的方向——已经拿到基线+探针、只差落库的那次 run——在预算耗尽时把证据丢在 transcript 里。损失恰好发生在最贵的时刻。这个 bug 不会在任何正常测试里暴露，因为只有预算边界才触发。

### 2. "事实"由工具名生成，不由观察内容生成｜严重度：高（污染整条链）

`observedTool` 是硬编码白名单（`worker_tools.go:43-52`），`callErr == nil` 且 `Summary` 非空就写 `Confirmed: true`（`:463-465`）。`http.read` 一个 404 页面 → 一条 Confirmed fact；`http.exchange` 返回 500 → 一条 Confirmed fact。

**后果**：这不是"复核自证"的下游问题，是它的上游。复核只验结构（三条事实、三次请求、同接口），而事实本身就是噪声——结构合法、语义为空。同时 Planner 的上下文被噪声填满，`digestFacts` 折叠掉的正是"已确认"的垃圾，`negative` 极性判断也建立在噪声上。经验库再从这些 fact 沉淀方法，噪声变成"最佳实践"。

### 3. 单任务约 600 次请求的吞吐上限，是"追不上"的真正原因｜严重度：高（战略）

`max_intents = 50`（`task/store.go:156`）× 每 run `tool_calls ≤ 12`（`budget.go:23-29`，`maybeRefuel` 硬顶也是 12）≈ **600 次工具调用/任务**，其中还要扣掉复核 intent 与规划只读调用。真实 SRC 目标动辄几百个端点，一次目录爆破就是 10⁴ 请求。

**后果**：不是"模型不够聪明"，是"手不够多"。在这个上限下，再怎么优化 Planner 的措辞、怎么加反向假设角色，都不可能覆盖一个中等目标的攻击面。**这也解释了为什么 README 里最强的证据是"三个导航端点烧了 311k token"——不是规划错，是每次决策能支配的请求太少，模型只能在少量端点上反复摩擦。**

### 4. bench 的 precision 分母剔除了 `wrong_family` 与 `unattributed`｜严重度：中高（元问题，会让所有改进判断失效）

`bench.go:265`：`denominator := stats.Hits + stats.FalsePositives`。`wrong_family` 只进 `Misses`（`:253-256`），`unattributed` 只在开头 `continue`（`:220-222`）后不再出现。

**后果**：一个系统可以一边在正例主机上产出 10 条错类型误报、一边在别的资产上刷一堆归不上的 finding，而 precision 显示 100%。这意味着**当前所有"改完变好了"的判断都缺少可信的度量**——包括 `docs/design/change-plan-2026-12-07.md` 里那些"已完成"的结论。

### 5. 中文 token 估算按 4 字符/token，窗口与预算同时被高估约 2.5 倍｜严重度：中

`compaction.go:27`：`available := (ContextWindow - MaxOutputTokens - 1024) * 4`；`router.go:94`：`estimatedTokens += len(message.Content)/4 + 8`。全仓提示词、事实摘要、报告模板都是中文。

**后果**：系统以为窗口还剩 2.5 倍空间，实际已接近上限 → 长任务在临界点收到 provider 400（`prompt_too_long`），而这恰好发生在证据最多的 run 上；同时 token 预算记账偏低，`max_tokens` 拦不住真实成本。这是系统性偏差，不是偶发。

---

## 第四部分 · 改进路线（P0 / P1 / P2）

### P0 —— 不做会出错（合计约 4 人天）

| # | 改动点 | 预期收益 | 验证方式（怎么证明真的变好） | 工作量 |
| --- | --- | --- | --- | --- |
| **P0-1** | 收尾回合改 `CompleteTools` 并把工具白名单下沉到 dispatcher（按 run 阶段拒绝非白名单），不再依赖模型手写 JSON | 预算耗尽时已证实的洞能落库，估计挽回 10–20% 的"差一步"方向 | 集成测试：造一个"预算耗尽但已拿到 baseline+proof"的 run，断言 `finding` 存在且 `evidence_bound > 0`；反向用例：收尾阶段调 `http.exchange` 必须被拒 | 1 人天 |
| **P0-2** | fact 内容闸门：`worker_tools.go:463` 增加 (a) 4xx/5xx 或空响应只能写 `polarity=negative` 且需 2 条不同请求；(b) `summary` 必须含可核对字段（状态码/字节数/关键字段名）；(c) 同一 `tool_call_id` 只产 1 条 fact | 图噪声大幅下降，Planner 决策与经验沉淀的地基变干净 | 用例：404 / 500 / 空 body 三种响应各跑一次，断言 `exploration_nodes` 中 `kind='fact' AND state='confirmed'` 计数为 0 | 1.5 人天 |
| **P0-3** | 人工确认门：`review.go:241` 只写 `review_state='verified'`，不改 `status`；新增 `POST /findings/{id}/confirm`；`experience.Propose` 从 `scheduler.go:195` 移到该端点 | 兑现 README 的"由人确认"，切断"模型自证 → 自动入库 → 投给下个任务"的污染链 | 集成测试：`verified` 后 `status` 仍为 `draft` 且无 experience 条目；人工 confirm 后才 `confirmed` 且生成提案 | 1 人天 |
| **P0-4** | bench 指标修正：precision 分母改为"全部 findings"，`wrong_family` 与 `unattributed` 计入 FP；新增 `unique_hits`、`time_to_first_hit`；`Seconds` 改口径 | 让"改完是否变好"第一次可判定 | 合成 findings 集（正例主机 10 条错类型 + 5 条无归属），断言 precision < 20% 且 `wrong_family` 进分母 | 0.5 人天 |

### P1 —— 显著提升效果（合计约 11–13 人天）

| # | 改动点 | 预期收益 | 验证方式 | 工作量 |
| --- | --- | --- | --- | --- |
| **P1-1** | 服务端自主爬虫 `crawl.run(seed, depth, max_requests)`：BFS 在服务端循环 fetch→extract→enqueue，受 Scope/QPS/预算约束，产出 endpoint 资产 + 候选队列，不占模型回合 | 单任务端点数从 ~10 量级到 200+；把"发现"从模型回合里解耦出来 | lab 放一个 3 层链接靶场，断言 depth=3 全部发现、请求数 ≤ 预算、Scope 外链接被拒 | 3–5 人天 |
| **P1-2** | 语义差分：响应归一化（去时间戳/nonce/CSRF/长度抖动/动态 id）后做字段级 diff，替换 `discovery.go:236` 的 body SHA256 全等 | 越权/IDOR 从"几乎恒 inconclusive"变成"可判定"；这是当前最大的漏报来源 | 端到端：c02 断言 `review_required` 且 diff 指出 owner 字段变化；c05（负例）仍 `inconclusive`；同一页面连续两次请求归一化后 hash 相同 | 3 人天 |
| **P1-3** | 确定性检测层：`nuclei-templates` 打包进镜像 + 加 ffuf + 常用字典；nuclei/ffuf 输出解析成 candidate（含 URL/参数/证据摘要），再由模型 `http.exchange` 复核 | 把"模型凭记忆发 payload"换成"确定性扫描 + 模型判定"；首次具备目录爆破与模板化检测 | c01/c04 跑 nuclei 命中 → 生成 candidate → 最终 finding 的 `reproduction_steps` 能指回该 candidate | 3 人天 |
| **P1-4** | token 估算校准：按字符类别加权（CJK ≈1.7 字符/token）或接 provider tokenizer；`compaction.go:71/84` 折叠条件改为"任何非 system 且超阈值消息" | 消除 `prompt_too_long` 的临界失败；JSON 协议模型的压缩链路恢复 | 中文长 transcript 单测：估算误差 <15%；JSON 协议模式下构造超窗 run，断言折叠发生且不 Blocked | 1.5 人天 |
| **P1-5** | Worker 侧请求去重：同 `(method,url,body_sha256,auth_profile)` 在 run 内复用上次 outcome | 直接省 15–30% 工具调用与 blob 存储 | 构造模型重复调用同一 URL 的 run，断言第二次不再发真实请求且 `traffic` 只增 1 条 | 1 人天 |

### P2 —— 长期演进

| # | 改动点 | 说明 |
| --- | --- | --- |
| P2-1 | 指纹→漏洞族映射表 | 技术栈指纹（title/generator/header/JS 特征）→ 候选漏洞族 + 优先级，喂给 Planner；把 `coverage_gaps` 从"参数维度"扩到"技术栈维度" |
| P2-2 | 成功轨迹复用 | 把成功 run 的 tool-call 序列抽象为可执行模板（含参数占位与断言），替代自然语言 steps |
| P2-3 | WebSocket / GraphQL 通道 | proxy 支持 Upgrade 透传 + 帧级录制；GraphQL introspection + query 变形 + 批量绕过 |
| P2-4 | A/B 评测框架 | 固定采样参数、N≥5 次重复、置信区间、per-family 分解、成本列；扩到 ≥30 个正例、≥3 类目标形态 |
| P2-5 | 自建 OAST + 正文脱敏 | 摆脱公网 `dnslog.cn`；按 PII 规则脱敏后再给模型读 |
| P2-6 | 授权依据建模 | task 挂 `authorization_ref`（委托方/授权书编号/有效期），进审计与报告首页 |

**关于"超越"的判断**：按上面顺序做，P0 是"止损"（不改会把已有的东西丢掉），P1-1/P1-2/P1-3 是"补齐代差"（爬虫、语义差分、确定性扫描——这三项是 Gatyusha 与 ARTEX 都已具备或部分具备的），P2 才是"拉开差距"。**如果只能做一件事，做 P1-1 自主爬虫**：它同时缓解吞吐上限、攻击面覆盖与目标漂移三个问题，单位人天收益最高。

---

## 第五部分 · 需要补充的材料

| # | 缺什么 | 为什么影响判断 |
| --- | --- | --- |
| 1 | **任意一次真实 run 的产物**（recall / precision / token per finding / 首洞耗时） | 仓库里没有任何跑分记录。`budget.go:48` 引用的 `docs/experiments/2026-11-30-p0-unknown-lab.md` **不存在**，而它是 `minWorkerBudget` 唯一的实证依据。没有这个，g/h 两维只能给"结构判断"不能给"效果判断" |
| 2 | **默认模型配置**（哪个模型、上下文窗口、单价） | 无法核算单位有效洞成本；也无法判断 `*4` 估算偏差的实际后果 |
| 3 | **Gatyusha 源码**（本地无副本） | 只能按 README/文档判断其"PoC/指纹独立导入、白盒分析服务、分析镜像、65 个内置 skills"等能力，无法逐函数对标，也无法判断其真实成熟度 |
| 4 | **人工复核的真实流程**（谁 confirm、SLA、是否有人工二次验证） | 决定 P0-3 是"补一个端点"还是"改整套工作流" |
| 5 | **生产部署形态**（单实例/多实例） | 令牌桶与熔断语义按进程，多实例时实际限速 = 配置 × 实例数 |
| 6 | **白盒用例 c08-c12 的跑法**：源码快照是自动导入还是人工准备 | 决定"白盒能力"是产品能力还是演示脚本 |
| 7 | **目标侧数据保留策略**（blob 保留期、PII 处理约定） | 影响 i 维的评分；当前代码里看不到保留期配置 |
| 8 | **`docs/design/` 下三份计划的实际完成度核对表** | `change-plan` 标"✅ 完成"的项与代码一致，但 `final-optimization-plan` 与 `three-way-improvement-plan` 的落地情况无法从代码反推 |
