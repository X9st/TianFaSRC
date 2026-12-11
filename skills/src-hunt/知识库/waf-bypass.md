# waf-bypass

# WAF Bypass Techniques — Evasion Playbook

> **先分清：** 接口本身 403/401 → `401-403-bypass.md`；正常请求 200、带 payload 才被拦 → 本篇。  
> 新增 §0 分诊、§2.11 换位置、§3.4 解析器差异、§3.5 Unicode、§3.6 语义等价、§3.7 源站、§5.5 验证、附件二国内 WAF；来自 class01/02/04 整理，来源方实测标转述。  
> **红线：** 每个方向 1-2 个变种，3 次无差分换方向；不批量/不压测/不慢速 DoS；只打自己的测试号；**WAF 绕过本身不是洞**，必须落到应用层差分。

## 0. 先分清：WAF 拦 payload / 接口 403 / 429 / 应用校验

| 现象 | 判 | 走 |
|---|---|---|
| 正常请求 200，带 `'`/`<`/`union` 才 403/拦截页 | WAF 拦 payload | 本篇 |
| 正常请求也 403/401，换方法/路径/头才变 | 接口/网关鉴权 | `401-403-bypass.md` |
| 429 / `Retry-After` / 滑块 | 限速/风控 | 降速/换测试号；不是 WAF payload |
| 200 但 payload 被剥/转义/不回显 | 应用校验或 WAF 静默 | 先做应用层差分，不盲换编码 |
| 连接重置/超时 | 可能 WAF/IPS/源站 | 基线对照；不反复打 |

**三请求基线：** ① 正常值 ② 恶意 payload ③ 同 payload 换位置/编码。只改一个变量，看状态/头/块页/响应体/应用效果。  
**识别厂商：** `cf-ray`/`__cf_bm`/`acw_tc`/`SafeDog`/`ModSecurity`/`x-amzn-waf`/`x-akamai`/`incap_ses`/`BIGipServer`/`X-Sucuri-ID`；块页文案、rule id。  
**铁律：** 每次失败换方向（位置→编码→语义→解析器→源站→通道），不要同方向刷 20 个变种；每方向 1-2 个，3 次无差分换向。  
**WAF 绕过不是洞：** 必须证明应用层 SQLi/XSS/RCE/越权真的成立；状态码 200/403 本身不是 impact。

## 1. PHASE 0 — IDENTIFY THE WAF

Before bypassing, know what you're fighting.

### 1.1 Tools

| Tool | Usage |
|---|---|
| `wafw00f target.com` | Fingerprint WAF vendor from response headers/behavior |
| `nmap --script=http-waf-detect` | NSE script for WAF detection |
| Manual header inspection | `Server`, `X-CDN`, `X-Cache`, `cf-ray` (Cloudflare), `x-sucuri-id`, `x-akamai-*` |

### 1.2 Behavioral Fingerprinting

```
1. Send benign request → record baseline response (status, headers, body size)
2. Send obvious attack: /?q=<script>alert(1)</script>
3. Compare: 403? Custom block page? Redirect? Connection reset?
4. Block page content reveals WAF: "Cloudflare", "Access Denied (Imperva)", "ModSecurity"
5. If transparent proxy: check response time difference (WAF adds latency)
```

---

## 2. GENERIC BYPASS CATEGORIES

### 2.1 Encoding Bypasses

| Technique | Example | Bypasses |
|---|---|---|
| URL encoding | `%3Cscript%3E` | Basic string matching |
| Double URL encoding | `%253Cscript%253E` | WAFs that decode once, app decodes twice |
| Unicode encoding | `%u003Cscript%u003E` | IIS-specific Unicode normalization |
| HTML entities | `&#60;script&#62;` or `&#x3c;script&#x3e;` | WAFs not performing HTML entity decoding |
| Hex encoding (SQL) | `0x756E696F6E` = `union` | WAFs matching SQL keywords |
| Octal encoding | `\74script\76` | Rare but some parsers handle it |
| Overlong UTF-8 | `%C0%BC` (invalid encoding for `<`) | Legacy parsers with loose UTF-8 handling |
| Mixed case | `SeLeCt`, `uNiOn` | Case-sensitive rule matching |
| Null byte | `sel%00ect` | WAFs that stop parsing at null |

### 2.2 Chunked Transfer Encoding

Split the payload across HTTP chunks so no single chunk contains the blocked pattern:

```http
POST /search HTTP/1.1
Transfer-Encoding: chunked

3
sel
3
ect
1
 
4
from
0

```

WAFs that inspect the full body may not reassemble chunks before matching.

### 2.3 HTTP/2 Binary Format Bypasses

HTTP/2 transmits headers as binary HPACK-encoded frames. Some WAFs only inspect after downgrading to HTTP/1.1:

- Header names can contain characters illegal in HTTP/1.1
- Pseudo-headers (`:method`, `:path`) bypass header-based WAF rules
- H2 → H1 downgrade may introduce request smuggling (see [request-smuggling](http-smuggling-test.md))

### 2.4 HTTP Parameter Pollution (HPP)

Different servers handle duplicate parameters differently:

| Server | Behavior for `?a=1&a=2` |
|---|---|
| PHP/Apache | Last value: `a=2` |
| ASP.NET/IIS | Concatenated: `a=1,2` |
| Python/Flask | First value: `a=1` |
| Node.js/Express | Array: `a=[1,2]` |

WAF checks `a=1` (benign), app uses `a=2` (malicious). Or combine: `a=sel&a=ect` → ASP.NET sees `a=sel,ect`.

### 2.5 IP Source Spoofing (Bypass IP-Based Rules)

Headers trusted by some WAFs/apps for client IP:

```
X-Forwarded-For: 127.0.0.1
X-Real-IP: 127.0.0.1
X-Originating-IP: 127.0.0.1
True-Client-IP: 127.0.0.1
CF-Connecting-IP: 127.0.0.1
X-Client-IP: 127.0.0.1
Forwarded: for=127.0.0.1
```

Use case: WAF whitelists internal IPs or has different rule sets per source.

### 2.6 Path Normalization Tricks

| Technique | Example | Effect |
|---|---|---|
| Dot segments | `/./admin` or `/../target/admin` | WAF sees different path than app |
| Double slash | `//admin` | Some normalizers collapse, WAFs may not |
| URL encoding path | `/%61dmin` | WAF sees encoded, app decodes |
| Null byte in path | `/admin%00.jpg` | Legacy: app truncates at null, WAF sees .jpg |
| Backslash (IIS) | `/admin\..\/secret` | IIS treats `\` as `/` |
| Trailing dot/space | `/admin.` or `/admin%20` | OS-level normalization (Windows) |
| Semicolon (Tomcat) | `/admin;jsessionid=x` | Tomcat strips after `;`, WAF may not |

### 2.7 Content-Type Manipulation

WAFs often have format-specific parsers. Switching Content-Type can bypass rules:

```
Default:  Content-Type: application/x-www-form-urlencoded  → WAF parses params
Switch:   Content-Type: application/json  → WAF may not parse JSON body
Switch:   Content-Type: multipart/form-data  → WAF may not inspect all parts
Switch:   Content-Type: text/xml  → WAF expects XML, payload in different format
```

**Trick**: If app accepts both JSON and form-urlencoded, use JSON — WAFs often have weaker JSON inspection rules.

### 2.8 Multipart Boundary Abuse

```http
Content-Type: multipart/form-data; boundary=----WAFBypass

------WAFBypass
Content-Disposition: form-data; name="q"

<script>alert(1)</script>
------WAFBypass--
```

Variations: long boundary strings, boundary with special characters, missing final boundary, nested multipart.

### 2.9 Newline & Whitespace Injection

```sql
-- SQL keyword splitting
SEL
ECT * FROM users

-- SQL comment insertion
SEL/**/ECT * FR/**/OM users
UN/**/ION SEL/**/ECT 1,2,3

-- Tab/vertical tab as separator
SELECT\t*\tFROM\tusers
```

### 2.10 Keyword Splitting & Alternative Syntax

| Blocked | Alternative |
|---|---|
| `UNION SELECT` | `UNION ALL SELECT`, `UNION DISTINCT SELECT` |
| `OR 1=1` | `OR 2>1`, `OR 'a'='a'`, `\|\|1` |
| `<script>` | `<svg/onload=alert(1)>`, `<img src=x onerror=alert(1)>` |
| `alert(1)` | `prompt(1)`, `confirm(1)`, `print()` (Chrome) |
| `eval()` | `Function('code')()`, `setTimeout('code',0)` |
| `' OR '1'='1` | `' OR 1-- -`, `'\|\|'1` |
| `SLEEP(5)` | `BENCHMARK(5000000,SHA1('x'))`, `pg_sleep(5)` |

### 2.11 换位置优先（先换通道，再换编码）

WAF 常只审 URL/表单，body/JSON/multipart/header/cookie 覆盖不同。按顺序试：

1. **GET query → POST body**（form/JSON）；同接口常直接放行。  
2. **Content-Type**：form ↔ JSON ↔ multipart ↔ XML；加 `;charset`、改大小写、加空格。  
3. **JSON**：嵌套/数组/重复 key；`{"q":"safe","q":"payload"}`（WAF 取首/后端取末）。  
4. **multipart**：`Multipart/Form-Data` 混合大小写、boundary 空格/超长、文件字段内容、filename。  
5. **header/cookie/Referer/UA/XFF/参数名/路径段**；WAF 常不审参数名和冷门头。  
6. **GraphQL** variables / batch / aliases。  
7. **gzip/Content-Encoding、chunked、CL/TE**（见 §3.4）。

**证明：** 换位置后应用层差分（SQL 真/假、XSS 执行、命令输出），不是只看 200。  
**假点：** 换位置仍 WAF；应用不解析该格式；只 200 但 payload 被剥。

---

## 3. PROTOCOL-LEVEL BYPASS TECHNIQUES

### 3.1 Request Line Abuse

```http
GET /path?q=attack HTTP/1.1    ← WAF inspects
```

vs.

```http
GET http://target.com/path?q=attack HTTP/1.1   ← Absolute URI: some WAFs miss the path
```

### 3.2 Header Injection via CRLF

If WAF inspects original headers but app processes injected ones:

```
X-Custom: value\r\nX-Forwarded-For: 127.0.0.1
```

### 3.3 Connection-State Bypass

```
1. Establish connection through WAF (normal request)
2. On same keep-alive connection, send attack request
3. Some WAFs reduce inspection on subsequent requests in same connection
```

## 3.4 解析器差异（WAF vs 应用）

> 提高 paranoia 对“语法变形”有效，但对“WAF 与应用解析同一请求得到不同结果”基本无效。每个点只试 1-2 次，别把走私当扫描。

| 差异点 | WAF 可能看到 | 应用可能看到 |
|---|---|---|
| `Content-Length` + `Transfer-Encoding` 同存 | 取 CL，body 被跳过 | 取 TE，解析 chunked |
| 重复 `Content-Length` / 重复 Header | 第一个 | 最后一个/拼接 |
| `Transfer-Encoding: chunked` | 不解 chunked body | Tomcat/后端正常解析参数 |
| `multipart/form-data` body | 不审计 part 内容 | 解析 part 为参数/文件 |
| `Multipart/Form-Data` 大小写 | 纯小写被连接重置，混合大小写可过（来源方实战） | 解析器不区分大小写 |
| `Content-Type` 大小写/空格/`;charset` | 识别不了 → 不查 body | 正常解析 |
| multipart boundary 空格/长 boundary | 解析失败/跳过 | 正常解析 |
| URL `%00` | 看到完整路径/无害后缀 | 截断到 `%00` |
| JSON 重复 key | 取首/只查一个 | 取末/合并 |
| H2 伪头/大小写头 | 只按 H1 规则查 | H2 正常路由 |
| `X-HTTP-Method-Override` / `_method` | 只按原方法查 | 覆盖成 PUT/DELETE |

**优先试：** ① GET→POST body/JSON ② chunked body ③ multipart body ④ `Multipart/Form-Data` 大小写 ⑤ Content-Type 混淆 ⑥ JSON 重复 key。  
**红线：** CL/TE 走私只在自己的测试连接上验证，不污染共享连接/他人请求；细节走 `http-smuggling-test.md`。  
**假点：** WAF 也解析 chunked/multipart；后端不解析该格式；只 200 但应用无差分。

## 3.5 Unicode / 字符规范化

- **全角/半角**：`＜`（U+FF1C）→ `<`、`＞` → `>`；部分后端 NFKC 还原，WAF 不还原。  
- **NFC/NFD**：WAF 做 NFD 匹配、后端 NFC 还原；组合字符（`e` + `´`）可绕关键字。  
- **零宽/组合符**：`​`/`‌`/`‍` 插在关键字中；后端剥离后仍执行。  
- **Overlong UTF-8**：`%c0%bc` = `<`、`%c0%ae` = `.`（老解析器）。  
- **GBK 宽字节**：`%bf%27`、`%df%27` 闭合引号（老 PHP/数据库）。  
- **`%u` / HTML 实体 / JS 转义**：`%u003c`、`&#x3c;`、`<`；按上下文选。  
- **大小写/注释**：`UnIoN`、`un/**/ion`、`/*!50000union*/`。

**证明：** 后端规范化后真的执行/出数据；只被 WAF 放行但应用不解析 = 假点。

## 3.6 语义等价变异（按类型路由）

| 类型 | 等价替换 | 细节 |
|---|---|---|
| SQL | `OR 1=1` → `OR 'a' LIKE 'a'`、`UNION ALL`、`BENCHMARK`/`pg_sleep`、`char()`/hex | `injection-test.md` |
| XSS | `<script>` → `<svg onload>`、`<details open ontoggle>`、冷门事件、HTML 实体 | `xss-test.md` |
| CMDi | `;` → `\|`/`&&`/`%0a`、`${IFS}`、`$@`、通配符、`printf`/`base64` | `injection-test.md` |
| SSTI | `{{7*7}}` → `${7*7}`/`#{7*7}`/`*{7*7}`/`<%=7*7%>` | `injection-test.md` |
| NoSQL | `$ne`/`$regex`/`$where` → 数组/对象/`$gt` | `injection-test.md` |
| LDAP/XPath | 通配 `*`、布尔/时间盲、编码 | `injection-test.md` |
| 路径 | `../` → `..%2f`/`..%252f`/`..;/`/Unicode/反斜杠 | `path-traversal-lfi-test.md` |
| SSRF | IP 变形/短写/IPv6/重定向/DNS rebinding | `ssrf-test.md` |
| 上传 | 后缀/CT/magic/解析链 | `file-upload-test.md` |

> 只换“语法表面”，保持功能语义；每个类型先试 1-2 个等价式，失败换方向，不背字典。

## 3.7 源站 IP / CDN 绕过

- **找源站：** DNS 历史/被动 DNS、证书 SAN/CN、FOFA `cert="目标"`、favicon hash、邮件头 `Received`、未上 CDN 的子域、旧 DNS/IPv6。  
- **验证：** 直连 IP 带 `Host: target.com`，对比页面/接口与 WAF 前置是否一致；看 WAF 头（`cf-ray`/`x-akamai` 等）是否消失。  
- **算成：** 源站同应用且无 WAF 拦截；只 ping 通/默认页/403 不算。  
- **假点：** IP 是 CDN 节点；证书不匹配；源站只默认页；IPv6/旧域仍走 WAF。  
- **红线：** 只访问目标资产，不扫段、不爆破、不压测。

---

## 4. WAF BYPASS DECISION TREE

```
Payload blocked by WAF?
├── Identify WAF (wafw00f, response headers, block page)
│
├── Try encoding bypasses
│   ├── URL encode payload → still blocked?
│   ├── Double URL encode → still blocked?
│   ├── Unicode/overlong UTF-8 → still blocked?
│   ├── Mixed case keywords → still blocked?
│   └── HTML entities (for XSS) → still blocked?
│
├── Try protocol-level bypasses
│   ├── Switch Content-Type (JSON, multipart, XML)
│   │   └── App accepts alternate format? → re-send payload
│   ├── HTTP Parameter Pollution (duplicate params)
│   ├── Chunked Transfer-Encoding to split payload
│   ├── HTTP/2 direct if available (binary framing bypass)
│   └── Request line: absolute URI format
│
├── Try path-based bypasses
│   ├── Path normalization (/./path, //path, ;param)
│   ├── Different HTTP method (POST vs PUT vs PATCH)
│   └── Alternate endpoint serving same function
│
├── Try payload mutation
│   ├── SQL: comments (/**/), alternative functions, hex literals
│   ├── XSS: alternative tags/events, JS template literals
│   ├── RCE: wildcard abuse, string concatenation, variable expansion
│   └── Check WAF_PRODUCT_MATRIX.md for vendor-specific mutations
│
├── Try IP-source bypass
│   ├── X-Forwarded-For / True-Client-IP spoofing
│   ├── Access origin server directly (bypass CDN)
│   └── Find origin IP (Shodan, historical DNS, email headers)
│
└── Try request smuggling to skip WAF entirely
    └── See http-smuggling-test.md
```

---

## 5. COMMON MISTAKES & TRICK NOTES

1. **Test bypass with actual exploitation, not just 200 OK**: WAF may return 200 but strip the payload silently.
2. **WAFs often have size limits**: Very large request bodies (>8KB–128KB depending on WAF) may bypass inspection entirely.
3. **Rate limiting ≠ WAF**: Getting 429s is rate limiting, not payload blocking. Different bypass needed.
4. **CDN caching**: If the WAF is at CDN level, cached responses bypass WAF on subsequent requests. Poison cache with clean request, exploit cache.
5. **Origin server direct access**: If you find the origin IP behind CDN/WAF, connect directly — WAF is bypassed completely.
6. **Multipart file upload fields**: WAFs often skip inspection of file content in multipart uploads — embed payload in filename or file content if reflected.

### 5.5 验证 / 证据 / 红线

**验证三步：**
1. 基线：正常值 → 200/正常业务。  
2. 恶意：同位置原 payload → 403/拦截页，确认是 WAF。  
3. 变异：只改一个变量（位置/编码/解析器）→ 看**应用层差分**：SQL 真/假、XSS 真执行、命令输出、越权数据；不是只看 200。

**WAF 静默剥离：** 200 但 payload 被删/转义/不回显 → 用布尔/时间/带外（DNS/HTTP）确认应用是否真执行；只 200 不算绕过。  
**证据：** 基线/变异请求响应、WAF 块页/头/rule id、应用层差分结果；不贴大段 payload 字典。  
**假点：** 429 限速；接口本身 403；WAF 放行但应用校验；CDN 缓存旧响应；只回显原文。  
**红线：** 不批量/不压测/不慢速 DoS/不滥用 IP 轮换；CL/TE 走私不污染共享连接；只打自己的测试号；不做破坏性利用。  
**报告：** WAF 绕过本身不是洞；按 `vuln-report-format` 报底层 SQLi/XSS/RCE/越权，写清“WAF 存在但被绕过”的证据链。

---

## 6. DEFENSE PERSPECTIVE

| Measure | Notes |
|---|---|
| WAF + application-level input validation | WAF is a layer, not a fix |
| Parameterized queries | Eliminates SQLi regardless of WAF |
| CSP + output encoding | Eliminates XSS regardless of WAF |
| Regularly update WAF rules | Vendor signatures lag behind new bypasses |
| Deny by default, not block-list | Allowlist valid input patterns |
| Log and alert on WAF blocks | Bypass attempts are visible in logs |


---


## 附件：WAF_PRODUCT_MATRIX

# WAF Product Bypass Matrix


## 1. Cloudflare WAF

### Detection

- `cf-ray` header, `Server: cloudflare`, block page references "Cloudflare"
- Cookie: `__cfduid`, `__cf_bm`

### Known Bypass Techniques

| Category | Technique |
|---|---|
| Unicode normalization | Cloudflare normalizes Unicode differently than backend — `＜script＞` (fullwidth) may pass WAF but render as `<script>` |
| Chunked body | Split payloads across HTTP chunks; Cloudflare may not reassemble before inspection |
| Payload mutation (SQLi) | `/*!50000UniOn*/SeLeCt` — MySQL version comments bypass keyword matching |
| Payload mutation (XSS) | `<svg/onload=alert&#40;1&#41;>`, `<details open ontoggle=alert(1)>` |
| Origin direct access | Find origin IP via DNS history, Shodan `ssl.cert.subject.cn:target.com`, email headers |
| JSON body | Switch from form-urlencoded to JSON — different parser, weaker rules |
| Super-long parameter names | Parameter name >128 chars may cause Cloudflare to skip inspection |

### Cloudflare-Specific Notes

- Cloudflare has multiple WAF modes: "Managed Rules" (Cloudflare-authored) and "OWASP ModSecurity Core Rule Set". Each has different bypass surfaces.
- Cloudflare's free-tier WAF has significantly fewer rules than Business/Enterprise.
- Browser Integrity Check and Bot Management are separate from WAF — don't confuse them.

---

## 2. AWS WAF

### Detection

- `x-amzn-requestid` header, runs in front of ALB/CloudFront/API Gateway
- Block response often returns 403 with JSON body or custom error page

### Known Bypass Techniques

| Category | Technique |
|---|---|
| Regex complexity | AWS WAF regex rules have execution time limits — complex input can cause regex to timeout → request passes |
| Size limits | AWS WAF inspects first 8KB of body (16KB for CloudFront). Payload after this boundary is uninspected |
| Custom rule gaps | Default AWS Managed Rules miss many edge cases; custom rules often have logic errors |
| JSON depth | Deeply nested JSON objects may exceed parser depth limits |
| Base64 in parameters | AWS WAF doesn't auto-decode Base64 in parameter values (unless custom transform configured) |
| URI vs body rules | Rules may cover URI but not body, or vice versa — test both |

### AWS WAF-Specific Notes

- AWS WAF v2 (WAFV2) has `SizeConstraintStatement` — bodies over the size limit are either blocked or allowed, depending on config. If "allow on oversize", pad payload beyond 8KB.
- AWS Managed Rule Groups update regularly but lag behind novel attack patterns.
- IP reputation lists may be stale — new IPs from cloud providers often aren't listed.

---

## 3. ModSecurity + OWASP CRS

### Detection

- `Server: Apache` or `nginx` with ModSecurity module
- Block page: "ModSecurity" reference, or generic 403
- Error contains rule ID (e.g., `id:942100`)

### Known Bypass Techniques

| Category | Technique |
|---|---|
| Paranoia Level (PL) gaps | PL1 (default) has minimal rules; PL2-4 progressively stricter. Most deployments run PL1-2, missing many attack patterns |
| Rule ID specific bypass | Each rule targets specific patterns — identify blocking rule ID from error, craft bypass for that specific regex |
| SQL comment injection | `/*! ... */` MySQL conditional comments bypass many CRS SQLi rules |
| Unicode in PL1 | PL1 doesn't check Unicode-encoded payloads: `%u0027` for `'` |
| Transformation order | CRS applies `t:urlDecodeUni,t:htmlEntityDecode` but not all transformations on all rules |
| Multipart parser | CRS multipart parsing can be confused by malformed boundaries |
| Request body limit | `SecRequestBodyLimit` default is 13MB — but `SecRequestBodyNoFilesLimit` is only 128KB (changeable). Payloads in file upload fields bypass body rules if only `NoFiles` limit is enforced |

### CRS-Specific Notes

- CRS v4 (2023+) significantly improved coverage vs v3. Check target's CRS version.
- Anomaly scoring mode: individual rule violations add to score, blocked only if total exceeds threshold. Keep individual violations below detection but accumulate effect.
- `SecRuleRemoveById` directives in config may disable specific rules — test for holes.

---

## 4. Akamai (Kona Site Defender / App & API Protector)

### Detection

- `Server: AkamaiGHost`, `x-akamai-*` headers
- Error reference number in block page

### Known Bypass Techniques

| Category | Technique |
|---|---|
| Header injection | Akamai processes certain headers differently; `X-Forwarded-Host` injection can confuse routing |
| Encoding chains | Triple encoding or mixed encoding (URL + Unicode + HTML) |
| JSON body bypass | Akamai's JSON parser may not inspect deeply nested objects |
| Slow POST | Akamai has timeout-based protections; slow delivery may cause incomplete inspection |
| HTTP/2 push | H2 server push responses may bypass WAF inspection |
| IP rotation | Akamai rate limits per IP; rotating source IPs avoids behavioral blocks |

### Akamai-Specific Notes

- Akamai has "Adaptive Security Engine" — it learns application behavior. New attack patterns that don't match learned behavior may bypass initially.
- Penalty box: after triggering Akamai WAF, your IP may be rate-limited for minutes. Use fresh IP for each test.
- Akamai Pragma headers (`Pragma: akamai-x-check-cacheable`) can leak internal routing information useful for understanding the setup.

---

## 5. Imperva / Incapsula

### Detection

- `X-CDN: Imperva`, `Set-Cookie: incap_ses_*`, `visid_incap_*`
- Block page: "Powered by Incapsula" or Imperva branding

### Known Bypass Techniques

| Category | Technique |
|---|---|
| Parameter pollution | Duplicate parameters: Imperva inspects one occurrence, app processes another |
| JSON deep nesting | `{"a":{"b":{"c":{"d":"payload"}}}}` — deeply nested JSON exceeds parser depth |
| Multipart abuse | Malformed multipart boundaries confuse Imperva's parser |
| UTF-8 BOM injection | `\xEF\xBB\xBF` at start of body may shift parser alignment |
| Large Cookie header | Extremely long Cookie headers may cause truncated inspection |
| WebSocket upgrade | After WebSocket upgrade, subsequent traffic may bypass WAF inspection |

### Imperva-Specific Notes

- Imperva has "Client Classification" — browser fingerprinting. Headless browsers may be blocked before WAF rules even apply. Use real browser fingerprints.
- Imperva's API security module is separate from web WAF — API endpoints may have weaker protection.
- Custom rules in Imperva use "IncapRule" syntax — misconfigurations are common.

---

## 6. F5 BIG-IP ASM / Advanced WAF

### Detection

- `Server: BigIP`, `BIGipServer` cookie, `TS` cookie prefix
- Block page: "The requested URL was rejected" with support ID

### Known Bypass Techniques

| Category | Technique |
|---|---|
| Serialized format bypass | ASM has weak inspection of serialized data (Java, PHP, .NET serialization) |
| JSON/XML content switching | Switch between JSON and XML — ASM may have different rule sets per content type |
| Parameter meta-characters | ASM's "meta-character enforcement" can be bypassed with double encoding |
| Cookie manipulation | ASM sets tracking cookies; modifying them can cause session tracking issues that affect rule application |
| Evasion techniques | ASM has explicit "evasion detection" for directory traversal, multiple encoding, etc. But combinations of techniques may still bypass |
| Learning mode exploitation | If ASM is in "transparent" (learning) mode, no blocking occurs — test with obviously malicious payload first |

### F5-Specific Notes

- BIG-IP ASM distinguishes between "attack signatures" and "violations". Signatures are pattern-based; violations are structural (parameter length, data type). Both must be bypassed.
- ASM's "Bot Defense" module is separate and can be detected via JavaScript challenge injection.
- The `TS` cookie contains session data — tampering with it causes ASM to treat the request as a new session.

---

## 7. Sucuri WAF

### Detection

- `Server: Sucuri/Cloudproxy`, `X-Sucuri-ID` header
- Block page: "Access Denied - Sucuri Website Firewall"

### Known Bypass Techniques

| Category | Technique |
|---|---|
| Tag/event combos | Sucuri blocks common XSS tags but may miss: `<svg/onload>`, `<details/ontoggle>`, `<marquee onstart>` |
| SQL function alternatives | `MID()` instead of `SUBSTRING()`, `CONV()` for hex conversion |
| Path traversal encoding | `..%252f..%252f` (double URL encode) for directory traversal |
| Origin direct access | Sucuri is a reverse proxy; origin IP discovery bypasses it entirely |
| HTTP method switch | Sucuri may have different rules for GET vs POST vs PUT |
| Null byte injection | `%00` in parameter values may truncate Sucuri's inspection |

### Sucuri-Specific Notes

- Sucuri is common on WordPress sites — combine with WordPress-specific attack vectors.
- Sucuri's "Hardening" features (block PHP in uploads, etc.) are separate from WAF rules.
- Free Sucuri tier has significantly weaker WAF rules than paid tiers.

---

## 8. QUICK REFERENCE — BYPASS-BY-WAF CHEAT SHEET

| WAF | Top Bypass Vector | Size Limit | Key Weakness |
|---|---|---|---|
| Cloudflare | Unicode normalization + origin IP | 128KB | Fullwidth chars, free tier gaps |
| AWS WAF | Body size > 8KB | 8KB (body) | Size limit bypass, regex timeout |
| ModSecurity CRS | PL1 gaps + MySQL comments | Configurable | Low paranoia defaults |
| Akamai | Encoding chains + slow POST | Varies | Adaptive engine learning delay |
| Imperva | HPP + JSON nesting | Unknown | Parameter pollution |
| F5 BIG-IP | Serialized data + learning mode | Configurable | Weak serialization inspection |
| Sucuri | Origin IP + alt tags | Unknown | WordPress-centric rules |

## 附件二：国内 WAF 指纹（认法，不保证绕过）

> 指纹按实际响应核对；CDN 不等于 WAF。识别后仍按通用方向：换位置 → 编码/Unicode → 解析器差异 → 源站。

| WAF/厂商 | 认什么 | 先试 |
|---|---|---|
| 阿里云 WAF | `acw_tc` cookie、`ssxmod_itna`/`x5sec`、`Error Times Exceed`、滑块、`errors.aliyun.com` | 换位置（POST/JSON/multipart）、编码、源站；滑块属风控，别当 payload 绕过 |
| 腾讯云 WAF | 块页/响应头带腾讯云 WAF 字样（按实际响应核对） | 通用位置/编码/解析差 |
| 华为云 WAF | 块页/响应头带华为云 WAF 字样 | 通用位置/编码/源站 |
| 长亭雷池 SafeLine | `Server: SafeLine` 或块页 `SafeLine`（按实际响应核对） | 通用 + 源站 |
| 安全狗 | `网站安全狗`/`SafeDog` 块页、405、`safedog.cn` | 编码/换位置/源站 |
| 云锁 | 响应头/页面带 `yunsuo`（按实际响应核对） | 通用 |
| 百度云加速 | `Server: yunjiasu-nginx`/`Yunjiasu` | 源站/换位置 |
| 创宇盾/知道创宇 | “知道创宇”块页、`yunaq.com`、加速乐 cookie | 通用 |

**国内常见策略：** URL/表单关键字检测强，body/JSON/multipart 覆盖弱；优先换位置和解析器差异，再谈编码。**不保证任何厂商绕过**，以应用层差分为准。
