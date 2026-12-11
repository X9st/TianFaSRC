# 天罚 v0.1.4 改动计划（2026-12-07）

> 依据：`docs/design/second-pass-verification-2026-12-07.md` 的复验结论。
> 原则：**只改能关掉风险链的位置，不重写架构**。P0 三项合计约 5.5 人天，全部可用现有测试框架验证；P1 四项 6-9 人天；其余明确列入"先别动"。

## 执行状态（2026-12-07 14:58）

| 项 | 状态 | 落点 |
| --- | --- | --- |
| P0-1 复核证据下钻 | ✅ 完成 | `review.go` 新增 `reviewEvidence` + `checkReviewEvidence` + `identityFamily`；复核 objective/criteria 同步改为"三次互不相同的真实请求、越权类两个身份" |
| P0-2 Scope 移位 + MCP 出口 + enrich 绑 IP | ✅ 完成 | `scope.go`（规范化移入 `url_prefix`、新增 `CheckDestination`/`blockedAddress`/`resolvePath`）、`proxy.go`（forwardMCP 解析+私网阻断+固定 dial）、`enrich.go`（HTTP/TLS 均固定 dial，重定向逐跳授权并 pin） |
| P0-3 限速/熔断/写护栏 | ✅ 完成（自审后已扩到直连路径） | 新增 `internal/egress/throttle.go`（每 Host 令牌桶 + 由 traffic 推导的熔断 + `egress.circuit_open` 事件）；**代理与 `http.read/exchange/replay`、`retest` 直连共用一个实例**；`cmd/server`/`cmd/egressd` 用 `egress.ThrottleFromEnv` 接入；`tool/dangerous.go` 接入审批门；`plannerTrigger` 认 `egress.` 前缀 |
| P1/P2 | ⬜ 未开始 | — |

**新增测试**：`review_test.go`（7 个纯逻辑用例）、`review_integration_test.go`（5 个真实库用例）、`scope_test.go` 增前缀逃逸与 `CheckDestination` 用例、`mcp_proxy_test.go` 增私网解析用例、`egress/throttle_test.go`（熔断阶梯/分主机令牌桶/死线返回 ErrRateLimited）、`egress/throttle_integration_test.go`（真实 traffic 驱动熔断）、`tool/dangerous_test.go`（11 个识别用例 + UUID 校验）、`tool/egress_limits_test.go`、`enrich_test.go` 增"拨号用解析地址而非域名"用例（已做变异验证：去掉固定 IP 该用例必失败）。

**验证结果**（临时 PostgreSQL 16 + `TIANFA_TEST_DATABASE_URL`）：`review`/`policy`/`enrich`/`recordproxy`/`tool`/`finding`/`traffic`/`agent` 全绿，除两条**改动前就存在**的失败——`internal/api TestStaticExportRoute`（静态导出版本不含预期文案）与 `internal/agent TestPlanIntentFactAndQuotaFailover`（`runs=5`）——两者在 `git stash` 后的 HEAD 上同样失败，与本次改动无关。

**行为变更（需告知用户/文档）**：

1. 域级授权（`domain`/`service`/`ip`/`cidr`）不再拒绝 `..`、`%2e`、`%2f`、`%25`、`%5c`、`%00` 的路径，只有 `url_prefix` 会规范化并拦前缀逃逸；NUL 字节仍全局拒绝。
2. `review.verify(verified)` 需要三次真实请求（各自 tool_call + traffic，同 method/host/归一化 path），越权类还需两个不同 `auth_profile_id`；`needs_evidence` 仍可空提交。
3. MCP 出口现在会解析并拒绝私网/回环/链路本地/元数据地址，且固定 dial 解析结果；`allowed_hosts` 里写 `127.0.0.1` 在测试环境需开 `TestOnlyAllowPrivate`。
4. `enrich` 的 TLS 探测与 HTTP 抓取都改用 Authorize 解析出的地址，重定向逐跳重新授权并重新 pin。
5. 出站默认限速 **5 QPS/主机**、突发 5（`TIANFA_EGRESS_QPS=0` 关闭）；连续 429/503 达 3/4-5/6+ 次分别熔断 1/5/30 分钟，熔断期间请求直接失败并写 `egress.circuit_open`（10 分钟去重）。
6. **autonomous 模式不再无条件放行高危写操作**：命中 `/delete`、`/drop`、`/logout`、`rm -rf`、`drop table` 等标记的 `http.*`/`bash.run`/`command.run`/`browser.run`/`custom__*`/`mcp__*` 一律转审批；`TIANFA_DANGEROUS_GUARD=0` 可关闭（仅限靶场）。
7. MCP 出口默认拒绝私网地址；确有内网 MCP 服务器时设 `TIANFA_MCP_ALLOW_PRIVATE=1`。
8. 令牌桶按**进程**生效，多实例部署时单 Host 总速率≈QPS×实例数；熔断状态读 `traffic`，跨实例共享。

## 自审记录（2026-12-07 15:55）

P0 三项写完后自查一轮，发现并修掉 6 处问题，其中 1 处会让限速实际失效：

| # | 问题 | 后果 | 处理 |
| --- | --- | --- | --- |
| F1 | 限速只挂在 `recordproxy`，而 `http.exchange`/`http.read`/`http.replay` 是**进程内直连**（`http_exchange.go:229-237` 自己 Authorize + 固定 dial），根本不过代理 | 最常用的发包工具完全不受限速，P0-3 只覆盖了代理路径（浏览器、bash/curl） | 限速器拆到 `internal/egress`；`tool.EgressLimits` 让两种 HTTP 工具与代理**共享同一实例**；`retest.Executor` 也接入 |
| F2 | `enrich` 新 transport 写了 `Proxy: nil` | 原本走 `http.DefaultTransport` 会用 `HTTP_PROXY`；改成 nil 后靠代理出网的生产部署直接连不通 | 改回 `Proxy: http.ProxyFromEnvironment`；固定 IP 只在直连时生效，注释写明 |
| F3 | `identityFamily` 把「未授权访问」算进越权族 | 未登录即可访问后台这类合法发现只有一个身份，会被强制要两个身份 → 永远过不了复核 | 移除该标记，并在测试里固定语义 |
| F4 | `review.verify`/`finding.verify` 没校验证据 id 是 UUID | 模型传 `baseline` 之类字符串会打到 PG，Worker 拿到驱动层报错 | 两个 decoder 前置 `uuidLike` 校验，返回 `task.ErrInvalid` |
| F5 | MCP 出口一刀切拒私网 | 内网部署的 MCP 服务器被连带拒掉 | `TIANFA_MCP_ALLOW_PRIVATE=1` 显式放行 |
| F6 | 高危护栏没有关闭手段 | 靶场 `POST /api/reset` 重置数据也被拦成待审批 | `TIANFA_DANGEROUS_GUARD=0` |

**已知未修（记录在案，不做过度工程）**：

- 任务只有一个身份时，IDOR 复核必然过不了新校验，会白烧一次复核预算（8 轮/12 工具/60k token）才以 `needs_evidence` 收尾。建议后续在 `CreateForFinding` 预检身份数。
- `findings.review_state` 有 `CHECK` 约束（`not_reviewed/pending/verified/not_reproduced/needs_evidence`），P0-1 提的 `auto_verified` 必须配迁移才能加，本次没有动状态机语义。
- 验证据粒度只到「三次不同请求 + 同接口 + 两身份」，不校验响应语义差异；语义差分仍是 P1-3。


---

## 一、总览

| 编号 | 改什么 | 文件:行 | 为什么必须改 | 工作量 | 依赖 |
| --- | --- | --- | --- | --- | --- |
| **P0-1** | 复核证据下钻到 traffic，三条事实必须来自三次不同请求 | `internal/review/review.go:196` | 关闭"1 次请求 + 3 条 fact = confirmed"的自证链，同时切断经验库污染 | 1.5 人天 | 无 |
| **P0-2** | Scope 规范化检查移入 `url_prefix` 分支；MCP 出口加私网阻断 | `internal/policy/scope.go:70-80`、`internal/recordproxy/proxy.go:376` | 恢复路径穿越/编码绕过类漏洞的挖掘能力；堵 MCP SSRF | 1.5 人天 | 无 |
| **P0-3** | 目标级令牌桶 + 429/503 熔断；`enrich` 绑定解析 IP | `internal/recordproxy/proxy.go`（新增 limiter）、`internal/enrich/enrich.go:65,140` | 避免打挂目标/被 WAF 封死后空烧预算；消除 DNS TOCTOU | 2.5 人天 | 无 |
| **P1-1** | `finding.report` 在 `bound==0` 时丢弃草稿并报错 | `internal/tool/finding_report.go:199-210` | 零证据草稿会白烧一次复核（8 轮/12 工具/60k token/240s） | 0.5 人天 | 无 |
| **P1-2** | `experience.Deliver` 的 recent-3 回退移到认证过滤之后 | `internal/experience/experience.go:255-267` | 需登录态的经验被投给匿名任务，Planner 在不可能成立的条件下推进 | 0.5 人天 | 无 |
| **P1-3** | 语义差分引擎（剥离动态字段 + 结构 diff + 耗时基线） | `internal/tool/discovery.go:218-243` | `discovery.compare` 在真实目标上恒 inconclusive，等于没有差分能力 | 4-6 人天 | 需 P0-1 先落地（否则差分结果没有可信出口） |
| **P1-4** | 填充 `skills/` 实战剧本库 | `skills/`（当前只有 `.gitkeep`） | 最不对称的短板：ARTEX 有 5 套可执行剧本，天罚 0 | 3-5 人天 | 无 |
| P2 | 评测扩容 + 成本指标；per-intent 工具裁剪；经验撤回传播 | 见 §五 | 重要但不阻塞当前风险 | 8-12 人天 | P1-3 |

**建议执行顺序**：P0-1 → P0-2 → 回归测试 → P0-3 → P1-1 → P1-2 → P1-4 → P1-3 → P2。
理由：P0-1/P0-2 改动小、收益最大、互相独立；P1-1/P1-2 各半天，顺手做掉；P1-4（技能库）不依赖任何代码改动，可以并行交给不熟悉 Go 的人做；P1-3 最大，放到信任链修好之后。

---

## 二、P0-1 复核证据下钻（最关键）

### 现状与最小利用路径

`review.Submit` 现在只校验 fact 的归属（`review.go:193`）：`kind='fact' && state='confirmed' && source_intent_id=本复核 intent`。它**不看这三条 fact 背后是哪次请求**。而 `fact_write.go:60` 只要求 evidence 是"本 Run 内 succeeded 的 tool_call"，同一条 tool_call 可以被三条不同 summary 的 fact 反复引用（去重只按 summary，`fact_write.go:95`）。

于是：**1 次 `http.exchange` → 3 次 `fact.write`（共用同一 tool_call_id）→ `review.verify(verified)`** 就能把任意猜测变成 `status='confirmed'`，再经 `scheduler.go:196-203` 自动沉淀为 `ready` 经验，跨任务可见。

### 改法

在 `internal/review/review.go` 的证据循环之后（`:196` 与 `:198` 之间）插入校验。**一条 SQL 即可拿到全部判据**：

```go
// 三条事实必须各自来自一次独立的真实请求：否则一次请求可以被拆成三条
// "事实"，复核就退化为模型自证。
var factsWithTraffic, trafficCount, methods, hosts, paths int
if err := tx.QueryRow(ctx, `
WITH f AS (
  SELECT n.id, n.tool_call_id
  FROM exploration_nodes n
  WHERE n.id = ANY($1) AND n.task_id = $2 AND n.kind = 'fact' AND n.tool_call_id IS NOT NULL
), t AS (
  SELECT f.id AS fact_id, tr.id AS traffic_id, tr.method, tr.host,
         regexp_replace(tr.path, '/[0-9]+|/[0-9a-f-]{8,}', '/{id}', 'g') AS norm_path
  FROM f JOIN traffic tr ON tr.tool_call_id = f.tool_call_id AND tr.task_id = $2
)
SELECT count(DISTINCT fact_id), count(DISTINCT traffic_id),
       count(DISTINCT method), count(DISTINCT host), count(DISTINCT norm_path)
FROM t`, ids, taskID).
    Scan(&factsWithTraffic, &trafficCount, &methods, &hosts, &paths); err != nil {
    return Review{}, err
}
if factsWithTraffic != len(ids) || trafficCount != len(ids) || methods != 1 || hosts != 1 || paths != 1 {
    return Review{}, fmt.Errorf("%w: 复核证据必须来自三次独立的真实请求，且指向同一接口（当前事实 %d、流量 %d、方法/主机/路径差异 %d/%d/%d）",
        task.ErrInvalid, factsWithTraffic, trafficCount, methods, hosts, paths)
}
```

判定条件（已包含在上面的 SQL 里）：

1. 每条 fact 都必须挂在一个非空 `tool_call_id` 上（`f` 的 WHERE 已排除 NULL）；
2. `count(DISTINCT fact_id) == len(ids)`——不允许某条 fact 没有对应流量；
3. `count(DISTINCT traffic_id) == len(ids)`——三条 fact 不能共用同一次请求；
4. `method` / `host` 各自只有 1 个取值；
5. `norm_path` 只有 1 个取值：IDOR/越权族的对象 ID 本来就要变，所以先按 `/[0-9]+|/[0-9a-f-]{8,}` → `/{id}` 归一化再比，与 `discovery.go:213` 的 `numericPath` 语义保持一致。

第二条查询（身份差异）：

```sql
SELECT count(DISTINCT COALESCE(tc.input->>'auth_profile_id',''))
FROM traffic tr JOIN tool_calls tc ON tc.id = tr.tool_call_id
WHERE tr.id = ANY($1) AND tr.task_id = $2
```

`verdict=verified` 时要求该值 `>= 2`，即基线必须与探针是不同身份——这条与 `discovery.go:232` 已有的判断保持同一口径，避免两处对"身份差异"理解不一致。

失败原因要写进返回值（`review` 未落库，不写 note），不要静默降级。

### 同时加的两处（同一次改动里做，避免二次迁移）

- `review.go:226` 的自动 `status='confirmed'` **保留**，但加一个开关：`findings.review_state` 新增取值 `auto_verified` 作为默认，`confirmed` 仅在 `tasks.policy_mode='graded'` 或人工 `finding.verify` 时写入。若不想动 schema，最小版本是保留 confirmed，但必须依赖上面 5 条校验——**先做校验，状态机后置**。
- `review.go:199-201` 的 `required = 3` 保持；不要允许 `needs_evidence` 清空证据（现在 `:202-204` 把 required 设成 0，等于可以用空证据关掉一次复核，会让 finding 永远停在 draft 且无法重开——建议改为不允许空提交，必须显式 `verdict=needs_evidence` 且带 note）。

### 验收（必须写成测试）

新增 `internal/review/review_integration_test.go`（该包目前**没有任何测试**，这是首次补）：

| 用例 | 输入 | 期望 |
| --- | --- | --- |
| 单请求三事实 | 1 个 tool_call、3 条 fact、traffic 只有 1 条 | `ErrInvalid`，finding 仍 `draft` |
| 三请求同接口不同对象 | 3 个 tool_call、3 条 traffic（path 归一化后相同）、2 个身份 | 通过，`review_state=verified` |
| 三请求不同接口 | 3 条 traffic 的 host/path 不一致 | `ErrInvalid` |
| 无 traffic（纯 workspace.list 证据） | 3 条 fact 挂 workspace.list 的 tool_call | `ErrInvalid` |
| 同一身份自比 | 3 条 traffic 但 auth_profile_id 全相同 | `ErrInvalid` |

集成测试可复用 `internal/agent/scheduler_integration_test.go` 的 fixture 建库方式（它已经在造 task/intent/finding/traffic）。

---

## 三、P0-2 Scope 误杀 + MCP 出口

### 3.1 `scope.go:70-80` 的三段检查改为"只约束 url_prefix"

现在这三段在 `for _, entry := range entries`（`:124`）**之前**执行，对 domain/service/ip/cidr 一并生效，等于在最底层门禁里废掉整类路径穿越测试。

改法：

- `strings.ContainsAny(raw, "\x00")` → **保留全局**（NUL 永远非法）；
- 反斜杠、`%2f/%5c/%25/%2e/%00`、`.`/`..` 三段 → 移入 `matches()` 的 `case "url_prefix":` 分支（`scope.go:190`），并且改成"解码 → Clean → 比前缀"：

```go
case "url_prefix":
    prefix, err := url.Parse(entry.NormalizedValue)
    if err != nil { return false }
    if prefix.Scheme != scheme || prefix.Hostname() != host || prefix.Port() != strconv.Itoa(port) { return false }
    // 只在 url_prefix 下要求路径可规范化且不逃出前缀：
    decoded, err := url.PathUnescape(requestPath)
    if err != nil || strings.ContainsAny(decoded, "\x00\\") { return false }
    cleaned := path.Clean("/" + decoded)
    return strings.HasPrefix(cleaned, path.Clean(prefix.EscapedPath()))
```

  注意 `path.Clean("/../../etc/passwd")` = `/etc/passwd`，这样 `..` 会被**解析掉**而不是被拒绝：在 domain 授权下放行（正确行为），在 url_prefix 授权下因不匹配前缀而拒绝（也是正确行为）。**同一个函数同时满足两种语义**，比"全局拒绝"精确得多。

- domain/service/ip/cidr 分支：不做任何路径检查，直接匹配 host/port/addr。

### 3.2 `proxy.go:376` `forwardMCP` 加私网阻断

现状（`:373-393`）：只有 `mcpHostAllowed` 字符串比对，**没有解析、没有 IP 判断、没有绑定**。改法：

1. 解析 host → `netip.Addr`（字面 IP 直接取，域名走 `resolveSystem`）；
2. 复用 `policy` 里已有的私网判定（`scope.go:130` 那段：`IsPrivate/IsLoopback/IsLinkLocalUnicast/IsUnspecified/IsMulticast` + `protectedHost`）；建议在 `policy` 里导出一个小函数，避免复制 20 行：

```go
// policy/allowed_egress.go
func CheckDestination(ctx context.Context, host string, protectedHosts, protectedIPs []string) ([]netip.Addr, error)
```

3. `transport` 的 `DialContext` **固定 dial 解析出的第一个 IP**（照抄 `proxy.go:318-330` 的写法），不要再用默认 Transport。

### 3.3 顺带修 `enrich` 的同一问题（属于 P0-3，但和这里同一套代码）

`enrich.go:49` 已经拿到 `Authorize` 的返回值，但用 `_` 丢掉了。改成：

```go
authorized, err := e.Enforcer.Authorize(...)
...
client := &http.Client{Timeout: timeout, Transport: &http.Transport{
    DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
        d := &net.Dialer{Timeout: timeout}
        return d.DialContext(ctx, "tcp", net.JoinHostPort(authorized.Addresses[0].String(), strconv.Itoa(authorized.Port)))
    },
}}
```

`tlsInfo`（`:140`）同理，`tls.DialWithDialer` 的地址改成 `authorized.Addresses[0]`，`ServerName` 保留域名（否则证书校验会跟 SNI 不一致）。

### 验收

`internal/policy/scope_test.go` 已有 `TestURLPrefixAndCIDR`、`TestScopeEnforcerProtectedAndAmbiguousTargets`，但**现有断言大概率是"encoder 一律拒绝"**——改完必须先改这两条旧断言，否则测试会挡住正确行为。新增：

| 用例 | Scope 类型 | 请求 | 期望 |
| --- | --- | --- | --- |
| 路径穿越 | domain `a.test` | `GET /../../etc/passwd` | **allow**，Target.URL 已规范化 |
| 双编码 | domain | `/..%2f..%2fetc/passwd` | **allow**（不再被门禁误杀，由目标自己决定） |
| 前缀逃逸 | url_prefix `http://a.test/app/` | `/app/../admin` | **deny** |
| 前缀内合法 | url_prefix 同 | `/app/x?id=..%2e` | **allow** |
| MCP 内网 | — | `http://169.254.169.254/latest/meta-data` | **deny** |
| MCP 私网域名 | — | `http://internal.corp/`（解析到 10.x） | **deny** |

---

## 四、P0-3 目标级限速 + 熔断

### 4.1 令牌桶（`x/time/rate` 已是间接依赖，无需联网新增）

`go.mod` 里 `golang.org/x/time v0.15.0 // indirect` 已存在（经 chromedp/oauth2 引入），直接 `require` 提为直接依赖即可。

在 `recordproxy.Proxy` 加：

```go
type hostLimiter struct {
    mu      sync.Mutex
    buckets map[string]*rate.Limiter
    qps     rate.Limit   // 默认 5，来自任务/组织配置
    burst   int          // 默认 5
}
```

在 `forward()` 的 `transport.RoundTrip` 之前 `Wait(ctx)`；`Wait` 失败（ctx 超时）返回 `ErrRateLimited`，并由 `auditDenied` 记录——这样 Worker 看到的是明确的"被限速"，而不是"目标超时"。

**QPS 配置来源**：优先读任务级（`tasks.rate_limit_qps`，需迁移），没有则用环境变量 `TIANFA_EGRESS_QPS`（默认 5）。不要硬编码在代码里，甲方环境差异很大。

> 实施说明：本次先做环境变量（`ThrottleFromEnv`，默认 5 QPS / 突发 5，`=0` 关闭），**没有加任务级列**——任务级覆盖需要迁移 + 创建/更新接口，等到有真实调参需求再加；`Throttle` 结构已留 `QPS/Burst` 字段，届时只需在 `forward` 里优先取任务值。

### 4.2 429/503 熔断

按 host 记录连续 429/503 次数：`>=3` 次进入 open 状态，退避 `60s → 300s → 1800s`（**直接复用 `agent/backoffSeconds` 的阶梯语义**，保持全项目一致），open 期间所有请求立即返回 `ErrCircuitOpen` 并写 `domain_events('egress.circuit_open')`，让 Planner 能被唤醒并改道。

注意：熔断状态**不能**放在 Worker 内存里——多 Worker 并行时各自熔断等于没熔断。用一张 `egress_breakers(host, state, failures, open_until)` 表，或者直接读 `traffic` 最近 N 条同 host 的状态码。

### 4.3 写操作护栏（同批做，成本很低）

`dispatcher.go:762-767` 的 `needsApproval` 现在只在 approval/graded 生效。加一条**与模式无关**的硬黑名单：路径/参数命中 `/delete`、`/drop`、`/logout`、`/remove`、`/shutdown`、`password/reset` 等，一律要求显式任务级放行（`tasks.dangerous_ops_allowed` 布尔）。这条与自主模式不冲突：它不是"审批流"，是"默认不做不可逆操作"。

### 验收

- 压测：单 Host 同时 20 个 Worker，实测出站 QPS 必须落在配置值 ±1；
- 靶场连续返回 429：第 3 次后 Worker 收到 `ErrCircuitOpen`，`domain_events` 出现 `egress.circuit_open`，且不再新增同 host traffic；
- `enrich` 在 DNS 返回两组不同 IP（测试用自定义 resolver）时，实际 dial 的 IP 必须与 `Authorize` 返回的一致。

---

## 五、P1 与 P2

### P1-1 `finding.report` 原子化（0.5 人天）

`finding_store.go` 目前没有删除/撤回能力，`findings.status` 的 CHECK 只有 `draft/confirmed/fixed`。两个选项：

- **推荐**：新增 `finding.Store.DiscardDraft(ctx, orgID, taskID, findingID)`，在同一事务里删 `finding_assets` → `exploration_nodes(kind='finding')` → `findings`，随后 `reportFinding` 在 `bound==0 && !hypothesis` 时调用它并返回错误。理由：零证据草稿没有任何保留价值，删除比新增状态更省事。
- 备选：迁移加 `withdrawn` 状态（保留审计痕迹，但要改 CHECK 约束 + 前端筛选 + 报表口径）。

调用点插在 `finding_report.go:199` 的 `if !input.Hypothesis {` 之前，顺序很重要：**先判断 bound，再决定是否 CreateForFinding**，否则又会白建一次复核。

### P1-2 `experience.Deliver` 回退位置（0.5 人天）

`experience.go:255-263` 的 `continue` 跳过了 `:265-267` 的认证过滤。最小修复：把 auth 判定提到 `len(hit)==0` 之前（对所有条目统一执行）。**顺带**把 recent 回退加一个硬条件：`item.Scope == "application"` 才允许无匹配投递——跨应用的方法在无关任务上纯属噪声。

### P1-3 语义差分（4-6 人天，改动集中在 `discovery.go:218-243`）

分三层，按顺序做，每层单独可验收：

1. **噪声剥离**（0.5 天）：对 `ResponseBody` 跑一组正则替换——UUID、ISO8601/Unix 时间戳、`etag/request-id/trace-id/nonce/csrf` 的 JSON 值、`Set-Cookie` 值、长度 ≥40 的随机串 → 统一替换为 `{{dyn}}`。先用 sha256 比对剥离后的结果，能把"仅因时间戳不同"的假阴性砍掉大半。
2. **结构 diff**（2 天）：JSON 解析成功时比对 key 集合与类型（不看值）；失败时退化为 SimHash/长度区间。判定从"全等"改为"结构相似度 ≥ 阈值且关键字段存在"。
3. **耗时与错误指纹**（1.5 天）：记录三条请求的 `responded_at - requested_at`，用时序基线判断 time-based 盲注（probe 显著高于 baseline 且 control 回落）；对响应体匹配一组错误指纹（`SQL syntax`、`ORA-`、`stack trace`、`Traceback`、`at java.`、`Fatal error`）。**这一步才让 `injection` 家族真正有判定能力**，现在它只比状态码。

输出仍需保持"永不返回 confirmed"（`discovery.go:45` 的设计是对的），只是把 `inconclusive` 的判定阈值校准到真实可用。

### P1-4 技能库（3-5 人天，可与代码并行）

`skills/` 只有 `.gitkeep`。ARTEX-0.3.15 里有 5 套可参考的目录结构（`api-recon`、`src-hunt`、`scopesentry`、`playwright-cli`、`clown-src-6k`），**先读 `SKILL.md` 的格式再写自己的**，不要重复造结构。优先补 3 个：越权/IDOR（含"对象归属如何确认"的判定清单）、注入（含 WAF 绕过与误报排除）、未授权访问路径字典。

### P2（8-12 人天，等 P1 稳定后）

- 评测扩容 12 → 40+ 例，`bench.Stats` 增加 `Tokens/CostUSD/WallClock/UniqueValidFindings`，≥3 次重复取均值；
- per-intent 工具裁剪：`settlement.go` 的白名单机制已存在，抽成 `intentKind → allowlist` 配置即可（1-2 天，不是 7-10 天）；
- 经验撤回传播：`fact.correct` 修正事实时，派生经验转 `stale`。

---

## 六、明确"先别动"的清单（避免过度工程）

| 事项 | 为什么现在不做 |
| --- | --- |
| 加 `capability_version` 列做级联失效 | **已经实现了**，在 `capability.go:238-243` 用 `state='stale'` + 阻断排队 intent 表达，`revision` 就是版本。加新列纯属重复建模 |
| 重写编排循环 / 引入 ReAct 框架 | 现有 8 轮 + budget 双层封顶没有明显缺陷；目标漂移检测缺失是真问题，但在没有可信评测集之前，加"漂移判定"只会引入新的误判 |
| GraphQL / OpenAPI 自动导入 | 收益真实，但当前 12 个合成用例无法验证收益，做完无法证明变好。等 P2 评测扩容后再做 |
| WebSocket 代理 | 记录代理显式拒绝协议升级是**安全默认值**，不是缺陷。短期只需在资产图标记 `ws://`/`wss://` 端点，交给沙箱脚本 |
| 引入 semgrep/CodeQL | 属于"发现引擎"升级，正确方向，但依赖 P1-3 的差分能力和 P2 的评测集，否则无法证明召回率提升 |
| 把 `review.verify` 改为纯人工确认 | 会让整条自动化链停摆。正确做法是先做 P0-1 的证据下钻，把"自动"限定在"可验证"上，人工只兜底 |

---

## 七、回归风险与检查清单

| 改动 | 可能弄坏什么 | 必须跑 |
| --- | --- | --- |
| P0-1 证据下钻 | 合法复核被误拒（尤其 SSRF 用 OAST 回调、bash 用 sqlmap 无结构化 traffic 的场景） | `go test ./internal/review/... ./internal/agent/...`；补 3 条"合法但特殊"的正向用例：bash+traffic_ids 直绑、ssrf canary、同一接口不同对象 |
| P0-2 Scope 移位 | 真把范围放开了（url_prefix 前缀逃逸） | `go test ./internal/policy/...`；必须手工验证 `%2e%2e%2f` 在 url_prefix 下仍被拒 |
| P0-3 限速 | 高并发目标被限得过死、正常任务超时 | 压测 + 把默认 QPS 做成可配置，先上 5 QPS 观察 |
| P1-1 丢草稿 | 误删已有证据的草稿 | 只在 `bound==0 && !hypothesis` 路径删；加 `audit_log('finding.discarded')` |
| P1-2 经验回退 | 投递数量骤降，Planner 拿不到经验 | 观察 `experience_deliveries` 计数；如果降到 0，说明上下文词表匹配太弱，那是另一个问题（需要 embedding，不是本次范围） |

**上线顺序建议**：P0-1 与 P0-2 合成一个 PR（同属"安全门禁语义修正"），跑全量集成测试再合；P0-3 单独一个 PR（引入依赖 + 配置面）；P1-1/P1-2 合成一个 PR（两处都是 5 行级别）；P1-3 单独，按三层分三次提交。

---

## 八、这份计划不做的事

- 不承诺"改完就追平 Gatyusha"——P0 三项只关闭风险链，不提升发现能力。真正的能力差距在 P1-3（差分）和 P1-4（技能库），那两项做完才轮到"追平"的话题。
- 不改评分口径。评分表在复验报告 §七，P0 完成后建议重跑并更新 a/c/e 三维。
