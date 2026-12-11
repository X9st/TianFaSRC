# recon-and-methodology

> **测绘节奏只认** `dig-scope` §1.0.1 / §2.1：只搜**当前这一个**种子；本种子剩余活面没挖完禁止新搜。认到短表形态只打当前站，禁止拿 Morph 去全网 FOFA。优质根域只回灌，本种子挖完才搜。
>
> **全量 nuclei 不当进度。** nuclei 只在需要已知 CVE / 暴露面（actuator、swagger、已知中间件）时辅助；禁止把「全量模板扫一遍」当本站矩阵。
>
> 调搜用 MCP `fofa`（`fofa__get_alerts` / `mcp__fofa__get_alerts`，以实际工具名为准），不要自己 curl。MCP 未连时用 `mcp-servers/fofa_MCP/fofa_cli.py`。Key 在 MCP 配置 `[mcp_servers.fofa.env]` 或本机环境变量：主号 → backup → backup2，`fofa.py` 遇 429/820041 自动切。限流闸认 `dig-scope` §2.1.4。**禁止**把 email / key 写进本文件或对话。

### FOFA 最短语法（备忘，不是开场）

```
qbase64：查询语句 UTF-8 再 Base64
fields：host,ip,port,title,server
size：先小后翻；本种子结果可翻页，不是换种子

domain="target.com"
header="application/json"
body="actuator"
port="8080"
server="nginx" && domain="target.com"
cert.subject="品牌"
icon_hash="xxx"
status_code="200"
组合 && ；排除 !=
```

**MCP `get_alerts` 参数（2026-11-20 起）：** `query` 传原样语法（优先，可写 `cert.subject` / `server` / `header` / `!=` / `||`）；也可用 `domain/ip/port/host/body/icon_hash/icp` 组合。`status_code` **默认空 = 不筛**，401/403/登录墙在 SRC 里算存活；只有明确只查 200 时才传 `status_code="200"`。`page` / `size` 翻页（size 上限 10000）；`fields` 默认 `host,ip,port,title,server`。MCP 不可用时用 `fofa_cli.py`，参数同名。

**查询纪律（防低质池）：** 不要用 `body="Error"` / `body="Exception"` / `body="404"` / `body="500"` / `body="Traceback"` / `body="at java"` 这类泛词——几乎每个页面都中，圈进来全是正常站。每个 `body=` / `title=` 必须能精准定位系统/组件/后台（`body="Swagger UI"`、`body="Druid Stat Index"`、`title="Nacos"`、`body="Whitelabel Error Page"`）。找不到精准指纹 → 换 `org` / `cert` / `icon_hash` / `domain`，不要用泛报错词充数。

Quake / 凤鸟只补**当前种子**缺口，不当开场必跑。语法对照与 ROI 过滤见下文各节；过滤仍服从 `dig-scope` 去废 / 去非存活 / 股权闸。

# Recon and Methodology

## 0. Phase 0 资产展开引擎（侦察决策硬关卡）

> **资产发现不是枚举，是展开。** 扫出来的域名/IP/端口只是种子；每个响应都问「它还告诉了我什么没注意到的？」。  
> 与 `dig-scope` §1/§4 配套：本节的输出进 `资产/` 和本站清单，不替代一种子闭环；节奏仍认 `dig-scope`。

### 0.1 五个入口判断（先看响应，再决定打哪）

| 看什么 | 怎么判 | 下一步 |
|---|---|---|
| **404 分类** | Nginx/Tomcat 裸 404 → 裸中间件；Spring Whitelabel/Django/Next → 应用活着；Kong/APISIX 网关 404 → 网关；CDN/WAF 定制页 → 找源站；软 404（200 + “不存在”）→ 用内容 hash 判 | 裸中间件打默认口令/管理端点/解析漏洞；应用打框架信息/堆栈/env；网关打路由/后端 service；CDN 找源站；软 404 用内容指纹 |
| **403 分层** | 全路径字节级一致 403 = WAF/统一拦截；路径真实存在 = 应用鉴权；反代/路由层 = 找网关管理面；全端口/全 Host/全路径 403 = 硬封锁 | 换 IP/降速/旁路；找未授权同源接口/绕鉴权；改 Host/SNI 试 vhost；标记转移，一个后端不止一个入口 |
| **活着分级** | 端口通但 HTTP 无响应/重置 = 应用没起 → **最值得打**；应用 401/403/500 = 鉴权挡着；正常响应 = 常规 | 打中间件层默认口令/未授权；绕鉴权/找未授权端点；常规矩阵 |
| **指纹去重** | favicon hash / title meta / 静态资源 / 响应头组合 / 报错页特征聚类 | 一类只深挖一个代表，其余标记同源；几千条常压到几十个真实系统 |
| **扫描前探针** | 每个入口先打 5-10 个随机不存在路径；字节级一致 404 = 可扫；不一致 = 软 404/动态，需内容二次过滤；全 403 一致 = 别扫路径 | 决定扫/不扫/先打拦截层 |

### 0.2 展开清单（每个代表种子逐项跑）

1. **架构层**：网关（Nginx/Kong/APISIX/自研）→ 微服务（路径/子域拆分）→ 管理端点（actuator/pprof/metrics/swagger）→ 中间件（Nacos/Eureka/Consul/Apollo/MQ/DB 管控台）→ 二开中间件 → 共代码/共鉴权/共 DB 环境（测试/预发/灰度）→ 供应链（前端框架/组件/SDK）。
2. **二级业务目录先读后爆**：一级目录是技术结构（字典能爆），二级以下是业务逻辑（企业自定义，字典命中率≈0）。按准确度读：JS（API 明文）→ 接口文档（Swagger `/v2/api-docs`、YApi/Apifox/Eolinker 未授权=完整接口表）→ 前端路由表 → 报错回显 → 业务语义推导（`/api/order` → list/detail/create/export/import/cancel）→ 测试号 + 抓包。**SPA 别爆，去读 JS**；爆破只留给老系统经典架构和框架默认路径。
3. **前端反推后端**：前端鉴权白名单 / 路由 / 菜单 = 后端未授权接口清单；每个异步 chunk / 微前端子应用 = 子系统入口，逐个测子系统鉴权差异（SSO 只看有无 / 独立登录 / API 层无鉴权）。
4. **影子/边缘/废弃**：历史 IP、旧版本、测试/预发/灰度、CDN 回源、对象存储、子域接管线索；老系统常最脆但同权。
5. **反代五步**：直连源站 / 改 Host / SNI / 绝对 URI / `X-Forwarded-*`；路径规范化、方法覆盖、版本回退（细节见 `api-gateway-test.md`）。
6. **C 端推 B 端**：C 端小程序/H5 的 appId、网关、接口前缀、租户字段 → 找 B 端/商家/运营后台；同一后端不同前端常鉴权更松。
7. **DevOps 视角**：Jenkins/GitLab/Harbor/Kibana/Grafana/Nacos/Swagger/Actuator/对象存储/CI 变量。
8. **关联编排**：把孤立发现串成路径（信息泄露→凭据→越权→数据；子域→网关→内部服务；C 端→B 端）。

### 0.3 落盘与收口

- 公网 URL/域名/入口 → `资产/`；本站接口清单 → `{任务}_dig/{host}/endpoints.md`
- 可选：`{任务}_dig/recon/catalog.json`（每条 `{url,404类型,403层,活着级别,指纹簇,优先级}`）与 `{任务}_dig/recon/expanded.md`（架构展开图 + 二级目录 + C/B 清单 + 关联路径）
- **收口自答（离开 Phase 0 前必答）：** 每个存活入口都定了 404/403/活着/指纹吗？每个代表种子跑完展开清单、二级目录读了 JS/接口文档、前端反推后端、子系统鉴权差异、反代、C→B、关联编排了吗？答不出 → 回补，不进测试。

## 1. RECON HIERARCHY

```
Target Selection
└── Scope Definition (in-scope assets)
    └── Asset Discovery (subdomains, IPs, domains)
        └── Tech Fingerprinting (what's running)
            └── Endpoint Discovery (attack surface)
                └── Vulnerability Testing (per vulnerability type)
```

---

## 2. SUBDOMAIN ENUMERATION (CRITICAL FIRST STEP)

### Passive (no DNS queries to target)
```bash
# Subfinder (aggregates multiple sources):
subfinder -d target.com -o subdomains.txt

# Amass passive:
amass enum -passive -d target.com

# Certsh (certificate transparency):
curl -s "https://crt.sh/?q=%.target.com&output=json" | jq -r '.[].name_value' | sort -u

# SecurityTrails API, Shodan:
# Web: https://securitytrails.com/list/apex_domain/target.com
```

### Active (DNS brute force + resolution)
```bash
# Massdns + wordlist:
massdns -r /path/to/resolvers.txt -t A -o S -w output.txt \
  <(cat wordlist.txt | sed 's/$/.target.com/')

# ffuf for subdomain brute:
ffuf -w subdomains-wordlist.txt -u https://FUZZ.target.com \
  -mc 200,301,302,403 -H "Host: FUZZ.target.com"

# DNSx for bulk resolution:
cat subdomains.txt | dnsx -a -resp -o resolved.txt

# Recommended wordlist: SecLists/Discovery/DNS/
```

### Virtual Host Discovery
```bash
# ffuf vhost mode:
ffuf -w wordlist.txt -u https://target.com \
  -H "Host: FUZZ.target.com" -mc 200,301,403

# gobuster vhost:
gobuster vhost -u https://target.com -w wordlist.txt
```

---

## 3. SERVICE AND PORT DISCOVERY

```bash
# Fast port scan (common ports):
nmap -T4 -F target.com -oN ports.txt

# Comprehensive scan on resolved subdomains:
cat resolved_ips.txt | nmap -iL - --open -p 80,443,8080,8443,8888,3000,5000 -oG scan.txt

# httpx for HTTP probing:
cat subdomains.txt | httpx -title -tech-detect -status-code -o live_hosts.txt

# masscan for speed on large IP ranges:
masscan -p 80,443,8080,8443 10.0.0.0/8 --rate=1000
```

---

## 4. WEB TECHNOLOGY FINGERPRINTING

```bash
# Wappalyzer (browser extension) or:
whatweb https://target.com

# httpx with tech detection:
httpx -u https://target.com -tech-detect

# Check headers manually:
curl -sI https://target.com | grep -i "server\|x-powered-by\|x-generator\|cf-ray"

# Fingerprint from:
- Server header: nginx/1.18, Apache/2.4, IIS/10.0
- X-Powered-By: PHP/7.4, ASP.NET
- Cookies: PHPSESSID (PHP), JSESSIONID (Java), _rails_session (Rails)
- HTML comments: <!-- Drupal 9 -->
- Meta generator: <meta name="generator" content="WordPress 6.2">
- JS framework files: /static/js/angular.min.js
```

---

## 5. ENDPOINT DISCOVERY

### Directory Brute Force
```bash
# ffuf (fastest):
ffuf -u https://target.com/FUZZ -w /usr/share/seclists/Discovery/Web-Content/raft-medium-files.txt \
  -mc 200,301,302,403 -t 50 -o dirs.txt

# Gobuster:
gobuster dir -u https://target.com -w wordlist.txt -x php,html,js,json

# feroxbuster (recursive):
feroxbuster -u https://target.com -w wordlist.txt -x php,html,txt -r
```

### Parameter Discovery
```bash
# Arjun (hidden parameter finder):
arjun -u https://target.com/api/endpoint

# x8:
x8 -u https://target.com/api/endpoint -w params-wordlist.txt
```

### JavaScript Source Mining
```bash
# Extract endpoints from JS files:
gau target.com | grep '\.js$' | httpx -mc 200 | xargs -I{} curl -s {} | \
  grep -oE '"/[a-zA-Z0-9/_-]+"' | sort -u

# LinkFinder:
python3 linkfinder.py -i https://target.com -d -o output.html

# GetAllURLs (gau):
gau target.com | sort -u > all_urls.txt

# Wayback URLs:
waybackurls target.com | sort -u > wayback_urls.txt
```

### API Endpoint Discovery
```bash
# Common API paths:
ffuf -u https://target.com/FUZZ -w /SecLists/Discovery/Web-Content/api/api-endpoints.txt

# Swagger/OpenAPI:
test: /swagger.json /api-docs /openapi.json /v2/api-docs /.well-known/ /docs/

# GraphQL:
test: /graphql /gql /v1/graphql /api/graphql
```

---

## 6. SOURCE CODE RECON

### GitHub / GitLab Exposure
```bash
# trufflehog (secret scanner in git history):
trufflehog git https://github.com/target-org/target-repo

# gitleaks:
gitleaks detect --source /path/to/cloned/repo

# Manual GitHub search:
# site:github.com "target.com" "api_key" OR "secret" OR "password"
# site:github.com "target.com" ".env" OR "config.php" OR "db_password"

# GitHub dorks:
# "target.com" extension:env
# "target.com" filename:*.config password
# org:target-org secret OR password OR apikey
```

### Exposed Environment Files
```
# Check common paths:
https://target.com/.env
https://target.com/.git/config
https://target.com/config.json
https://target.com/config.yaml
https://target.com/credentials.json
https://target.com/secrets.json
https://target.com/wp-config.php
https://target.com/backup.sql
https://target.com/backup.zip
```

---

## 7. ZSEANO'S TESTING METHODOLOGY

> **节奏不听本节。** 自由跳 / 一种子 / 力气先砸哪认 `dig-scope` + `src-value` §1.1。本节只当：参数怎么想、错误页/旧版本/移动端 API 别漏。命令和思路仍用。

### Core Philosophy
1. **Go deep on one program** rather than spread across many — learn the application thoroughly
2. **Build a profile of the company** — tech stack, developers, processes
3. **Look where others don't** — check error pages, admin paths, old versions, mobile API
4. **Follow the filter** — if input is filtered somewhere, that functionality exists and may be bypassed

### Testing Sequence (One Page / Feature)
```
For each input point:
1. Non-malicious HTML tags (<h2>, <img>) → are they reflected?
2. Incomplete tags → what happens? (<iframe src=//evil.com )
3. Encoding tests → %0d, %0a, %09, <%00
4. Observe the OUTPUT too (not just response) — where does your input appear?
5. Test same input in ALL similarly-structured pages (shared code → shared vuln)
6. Check if the same parameter exists in mobile/API endpoint (less protected)
```

### Parameter Insights
```
- Each parameter tells a story: "what does this do server-side?"
- Filename → OS interaction → Path Traversal / CMDi
- URL/location → HTTP fetch → SSRF
- Template/HTML parameter → render function → SSTI
- XML field → parser → XXE
- SQL filter → query → SQLi
- User-content → storage → Stored XSS
```

---

## 8. BUG BOUNTY PROGRAM TRIAGE (WHERE TO SPEND TIME)

> **节奏不听本节。** 自由跳种子/换站认 `dig-scope`；力气先砸哪认 `src-value` §1.1。下面 Priority 不是第二套测绘，也不是 SRC 定级。命令和参数思路仍用。

### High-Value Target Selection
```
✓ Programs with large scope (*.target.com)
✓ Programs that pay for P2/P3 (not just RCE)
✓ Programs with recent tech changes (migrations = new bugs)
✓ Programs with active development (new features = new attack surface)
× Avoid: frozen/old codebases with well-known CVEs (already claimed)
× Avoid: strict programs with narrow scope (less surface)
```

### High-Value Feature Focus (by bug probability)
```
Priority 1: Authentication, password reset, 2FA → account takeover
Priority 2: File upload, profile edit, API endpoints → stored XSS, IDOR
Priority 3: Admin panels, user management → BFLA, privilege escalation
Priority 4: Payment flows, subscription → business logic
Priority 5: Import/export, template rendering → XXE, SSTI
```

---

## 9. NUCLEI TEMPLATES (AUTOMATED SCANNING)

全量模板扫一遍不当进度。只在已知 CVE / 暴露面需要时收窄模板。

```bash
# 收窄：已知 CVE / 暴露面，不要当开场全量
nuclei -u https://target.com -t cves/ -severity critical,high
nuclei -u https://target.com -t exposures/
nuclei -u https://target.com -t misconfiguration/

# On subdomain list:
cat subdomains.txt | nuclei -t exposures/ -t misconfiguration/ -o exposed.txt
```

---

## 10. COMMON MISCONFIGURATIONS (QUICK WINS)

```
□ CORS: SRC 永久跳过（不挖不写；见 cors-vuln-report-priority）— 勿当 quick win
□ S3 bucket public: curl https://target.s3.amazonaws.com/
□ Directory listing: response contains "Index of /"
□ .git exposed: curl https://target.com/.git/config
□ .env exposed: curl https://target.com/.env
□ Debug mode: stack traces in production (source code exposure)
□ Default credentials: admin:admin, admin:password on admin panels
□ phpinfo.php: curl https://target.com/phpinfo.php
□ Backup files: config.bak, database.sql.gz, app.zip
□ GraphQL introspection enabled: POST /graphql {"query":"{__schema{types{name}}}"}
□ Admin panels: /admin /manager /console /phpmyadmin /wp-admin
```

---

## 11. QUICK REFERENCE TOOLS

| Category | Tool |
|---|---|
| Subdomain enum | subfinder, amass, massdns |
| Port scan | nmap, masscan |
| HTTP probe | httpx |
| Dir brute | ffuf, feroxbuster, gobuster |
| JS mining | LinkFinder, gau, waybackurls |
| Secret scan | trufflehog, gitleaks |
| Parameter fuzz | arjun, x8 |
| Vuln scan | nuclei |
| Proxy/intercept | Burp Suite Pro |
| JWT attacks | jwt_tool |
| SQLi | sqlmap |
| XSS | dalfox, XSStrike |
| SSRF | SSRFmap, Gopherus |

---

## 12. JAVA MIDDLEWARE FINGERPRINT MATRIX

| Middleware | Detection Path | Key Indicators |
|---|---|---|
| Apache Tomcat | `/manager/html`, `/manager/status` | Default creds: `tomcat:tomcat`, `admin:admin` |
| JBoss / WildFly | `/jmx-console/`, `/web-console/` | JMX MBean access, WAR deployment |
| WebLogic | `/console/`, `/wls-wsat/` | T3 protocol on 7001/7002, IIOP |
| Spring Boot Actuator | `/actuator/`, `/actuator/env`, `/actuator/heapdump` | JSON endpoint listing, heap dump contains secrets |
| Spring Boot (alt paths) | `/actuator/jolokia`, `/actuator/gateway/routes` | Jolokia JMX bridge, Gateway route injection |
| Jenkins | `/script`, `/manage` | Groovy console, API token in cookie |
| GlassFish | `/common/`, `/theme/` | Admin on 4848, default empty password |
| Jetty | `/jolokia/` | JMX access |
| Resin | `/resin-admin/` | Admin panel |

### Spring Boot Actuator Exploitation Priority

```
/actuator/env          → Leak environment variables (DB creds, API keys)
/actuator/heapdump     → Download JVM heap → search for passwords in memory
/actuator/jolokia      → JMX → possible RCE via MBean manipulation
/actuator/gateway/routes → Spring Cloud Gateway → SpEL injection (CVE-2022-22947)
/actuator/configprops  → All configuration properties
/actuator/mappings     → All URL mappings (hidden endpoints)
/actuator/beans        → All Spring beans
/actuator/shutdown     → POST to shutdown application (DoS)
```

---

## 13. INFORMATION LEAK DETECTION CHECKLIST

### Version Control & Backup Leaks

```
/.git/HEAD                    → Git repository exposed
/.svn/entries                 → SVN metadata
/.svn/wc.db                   → SVN SQLite database
/.hg/requires                 → Mercurial
/.bzr/README                  → Bazaar
/.DS_Store                    → macOS directory listing
```

### Backup File Patterns

```
/backup.zip    /backup.tar.gz    /backup.sql
/wwwroot.rar   /www.zip          /web.zip
/db.sql        /database.sql     /dump.sql
/config.php.bak    /config.php~    /config.php.swp
/.config.php.swp   /wp-config.php.bak
/.env          /.env.bak         /.env.production
```

### API Documentation & Debug

```
/swagger-ui.html              → Swagger/OpenAPI
/swagger-ui/                  → Swagger UI
/api-docs                     → API documentation
/graphql                      → GraphQL playground
/graphiql                     → GraphQL IDE
/debug/                       → Debug endpoints
/phpinfo.php                  → PHP configuration
/server-status                → Apache status
/server-info                  → Apache info
/nginx_status                 → Nginx status
```

### Cloud & Infrastructure

```
/.aws/credentials             → AWS credentials
/.docker/config.json          → Docker registry auth
/robots.txt                   → Disallowed paths (hint list)
/sitemap.xml                  → Full URL listing
/crossdomain.xml              → Flash cross-domain policy
/.well-known/                 → Various well-known URIs
```
