# 知识库能力索引（INDEX）

> **这是检索的第一入口**。不知道读哪篇时，先扫本表，不要凭记忆答"我知道怎么打"。
> 命令检索：`python scripts/kb_search.py "<场景词>"` → 返回「文件 + 节标题 + 行号」→ `Read --offset 行号` 定点读。
> 全库 95 篇 / 26.6 千行。**不要通读**，按本表定位单篇、单节。

---

## 一、按问题查（最常用）

| 我要干的事 | 读哪篇 | 关键节 |
|---|---|---|
| 测 SQL / NoSQL / 命令 / SSTI / LDAP 注入 | `injection-test.md` | §快速检测 / §ORDER BY/sortColumn 拼接 |
| 知道参数名，想猜能出什么洞 | `参数特征词典.md` | A-L 十二类（参数名→漏洞→首测动作） |
| 要具体 payload 形态 | `payload形态库.md` | 十类（SQLi/XSS/SSTI/命令/反序列化/穿越/SSRF/上传/XXE/JWT） |
| 测越权（IDOR/BOLA/BFLA） | `idor-test.md` | §概念区分 / §BOLA vs BFLA |
| 401/403 挡住，想绕 | `401-403-bypass.md` | 全篇（业务 API 场景） |
| 测 OAuth / JWT / SAML | `oauth-jwt-test.md` | 40 节，按 `alg`/`kid`/`redirect_uri` 定位 |
| 测认证缺陷（登录/会话/找回密码） | `authbypass-test.md` | 11 节 |
| 测 CSRF | `csrf-test.md` | 21 节 |
| 测请求走私 | `http-smuggling-test.md` | §3.5 CL.TE/TE.CL / §5 H2 降级 |
| 测缓存投毒/欺骗 | `cache-poisoning-test.md` | 32 节 |
| Host 头 / 缓存 CDN 相关 | `http-host-header-test.md` | §6.1-6.8 |
| HTTP/2 专项 | `http2-attacks-test.md` | 10 节 |
| 测 XSS（反射/存储/DOM） | `xss-test.md` | 16 节，含 §7 客户端 |
| 测原型链污染 | `prototype-pollution-test.md` | 28 节 |
| 测 WebSocket | `websocket-test.md` | 27 节（含 CSWSH） |
| 测文件上传 | `file-upload-test.md` | 8 节 |
| 测路径穿越 / LFI | `path-traversal-lfi-test.md` | 26 节 |
| 测 SSRF / 云元数据 | `ssrf-test.md` | 6 节（含 IMDS 路径差/GOPROXY/回源） |
| 测开放重定向 | `open-redirect-test.md` | 14 节 |
| 测 XXE | `xxe-test.md` | 29 节 |
| 测表达式注入（EL/SpEL/OGNL） | `el-injection-test.md` | 10 节 |
| 测反序列化 | `deserialization-test.md` | 26 节（Java/PHP/Python/.NET） |
| 测 JNDI 注入 | `jndi-injection-test.md` | 10 节 |
| 测 GraphQL | `graphql-test.md` | 20 节 |
| 测竞态 / 并发 | `race-condition-test.md` | 28 节 |
| 测业务逻辑 / 资金 | `logic-test.md` | 12 节 |
| 测信息泄露 | `info-leak-test.md` | 9 节 |
| 测 API 网关 / 微服务 | `api-gateway-test.md` | 21 节 |
| 测子域接管 | `subdomain-takeover-test.md` | 12 节 |
| 测类型混淆 | `type-juggling-test.md` | 11 节 |
| 测不安全 SCM / 供应链 | `insecure-scm-test.md` | 11 节 |
| 测 AI/Agent 工具执行 | `agent-tool-exec-test.md` | 10 节 |
| 测云 IDE / Codex 类平台 | `cloud-ide-codex-rce-chain.md` | 12 节 |
| 绕 WAF | `waf-bypass.md` | 21 节 |
| 资产侦察 / FOFA / 资产展开 | `recon-methodology.md` | §0 资产展开引擎 |
| JS 逆向找接口 | `js-reverse-guide.md` | 5 节 |
| 桌面客户端（CEF/Electron） | `客户端审计.md` | 架构→桥→WS 调试桥→双环境 0click |
| APP / 小程序 / 签名墙 | `移动端审计.md` | jadx 六步 / SSL 绕过 / CDN oracle / wxapkg |
| 给源码 / 白盒审计 | `白盒-鉴权地图先行.md` | 五步 + 入口 12 类 + 四类洞词表 |
| 打完一枪不知道看什么 | `响应包观察.md` | 六维 48 条 + 8 条反模式 |
| 手上有单点，想往上串 | `组合与升链.md` | 7 类矩阵 + T1 四问 + C1-C12 |
| 想按信号抽攻击链 | `攻击链/README.md` | 三表（原语/信号/主题） |
| 判这站到底有没有洞 | `rules/evidence-gates.md` | 七问门 / 覆盖率闸 / 反证门 / L0-L5 |
| 判值不值得交平台 | `rules/platform-rules.md` | 18 平台收录边界 + 决策树 |
| 同类系统打过没 | `python scripts/query_learned.py <词>` | 398 条语料 |
| 不知道怎么读库 | `python scripts/kb_search.py "<词>"` | 1254 节 BM25 检索 |

---

## 二、按文件查（全 60 篇）

| 文件 | 行 | 节 | 内容 |
|---|---:|---:|---|
| `打穿短表.md` | 192 | 表 | **进站第一读**：认→打→算成→假点，全部高频面 |
| `README.md` | 74 | — | 本库使用约定与文件清单 |
| `injection-test.md` | 290 | 8 | SQL/NoSQL/命令/SSTI/LDAP/XPath |
| `参数特征词典.md` | 185 | 13 | 参数名 → 漏洞类型 → 首测动作 |
| `payload形态库.md` | 290 | 11 | 十类漏洞的 payload 矩阵 |
| `idor-test.md` | 673 | 10 | IDOR / BOLA / BFLA |
| `401-403-bypass.md` | 165 | 7 | 鉴权绕过 |
| `authbypass-test.md` | 458 | 11 | 认证缺陷 |
| `oauth-jwt-test.md` | 907 | 40 | OAuth / JWT / SAML |
| `csrf-test.md` | 697 | 21 | CSRF |
| `xss-test.md` | 441 | 16 | XSS（含客户端一节） |
| `prototype-pollution-test.md` | 807 | 28 | 原型链污染 |
| `websocket-test.md` | 1073 | 27 | WebSocket / CSWSH |
| `file-upload-test.md` | 265 | 8 | 上传与解析 |
| `path-traversal-lfi-test.md` | 865 | 26 | 穿越 / LFI |
| `ssrf-test.md` | 218 | 6 | SSRF / 元数据 |
| `xxe-test.md` | 689 | 29 | XXE |
| `el-injection-test.md` | 277 | 10 | EL / SpEL / OGNL |
| `deserialization-test.md` | 1255 | 26 | 反序列化 |
| `jndi-injection-test.md` | 326 | 10 | JNDI |
| `graphql-test.md` | 578 | 20 | GraphQL |
| `http-smuggling-test.md` | 1402 | 32 | 请求走私 |
| `cache-poisoning-test.md` | 1358 | 32 | 缓存投毒 |
| `http-host-header-test.md` | 425 | 12 | Host / vhost / SSRF |
| `http2-attacks-test.md` | 143 | 10 | HTTP/2 |
| `race-condition-test.md` | 1124 | 28 | 竞态 |
| `logic-test.md` | 346 | 12 | 业务逻辑 |
| `info-leak-test.md` | 399 | 9 | 信息泄露 |
| `api-gateway-test.md` | 677 | 21 | 网关 / 微服务 |
| `subdomain-takeover-test.md` | 285 | 12 | 子域接管 |
| `open-redirect-test.md` | 492 | 14 | 开放重定向 |
| `type-juggling-test.md` | 343 | 11 | 类型混淆 |
| `insecure-scm-test.md` | 223 | 11 | SCM / 供应链 |
| `waf-bypass.md` | 595 | 21 | WAF 绕过 |
| `recon-methodology.md` | 446 | 14 | 侦察与资产展开 |
| `js-reverse-guide.md` | 200 | 5 | JS 逆向 |
| `agent-tool-exec-test.md` | 156 | 10 | AI 工具真执行 |
| `cloud-ide-codex-rce-chain.md` | 248 | 12 | 云 IDE RCE 链 |
| `ghost-bits-cast-test.md` | 768 | 14 | GhostBits/Cast |
| `客户端审计.md` | 218 | 9 | CEF / Electron / WebView2 |
| `移动端审计.md` | 159 | 8 | APK / 小程序 |
| `白盒-鉴权地图先行.md` | 173 | 8 | 白盒可执行流程 |
| `响应包观察.md` | 125 | 9 | 六维观察 |
| `组合与升链.md` | 180 | 7 | 组合矩阵 / 升链 |
| `攻击链/README.md` | 156 | 表 | 107+6 条链的三表索引 |
| `攻击链/01-通用Web与接管.md` | 263 | 21 | 链 1-14、27、28、30-34、107 |
| `攻击链/02-中间件与Nday.md` | 309 | 33 | 按漏洞类型组织（41-59、81-85、91-106） |
| `攻击链/03-云原生与凭证.md` | 187 | 19 | 元数据/桶/STS/容器/配置中心 |
| `攻击链/04-业务逻辑与资金.md` | 98 | 9 | 超卖/券/回调/多租户/SSO |
| `攻击链/05-统一认证与卡务.md` | 134 | 7 | 108-113：签名钥/加密钥/断言/单点/升链/扩面 |
| `语料库/README.md` | 69 | — | 398 条结构化经验的使用与回流 |

---

## 三、审计检查表（15 张，防漏项）

手册讲"怎么打"，检查表讲"会不会漏"。按场景挑 1-2 张，**不要全跑**。总索引见 `检查表/README.md`。

| 场景 | 表 | 行 |
|---|---|---:|
| 刚拿到目标，列面 | `检查表/attack-surface.md` | 43 |
| 侦察（子域/端口/指纹） | `检查表/recon.md` | 40 |
| 有登录/注册/找回密码/2FA | `检查表/auth.md` | 38 |
| 有拼接参数/搜索/排序/导入 | `检查表/injection.md` | 44 |
| 有业务流程（下单/审批/领券） | `检查表/logic.md` | 91 |
| 企业级（多租户/权限/审批流） | `检查表/enterprise-logic.md` | 176 |
| 有 SSO/OAuth/JWT/SAML | `检查表/oauth-jwt-saml.md` | 170 |
| **给源码（白盒）** | `检查表/code-audit.md` | 481 |
| **客户端 / 移动端 / 小程序** | `检查表/client-audit.md` | 234 |
| GraphQL 端点 | `检查表/graphql.md` | 115 |
| 反代/CDN/H2，疑走私 | `检查表/smuggling.md` | 80 |
| 云原生（K8s/桶/元数据） | `检查表/cloud-native.md` | 49 |
| 微服务（网关/注册中心） | `检查表/microservice.md` | 56 |
| 交 TSRC（定级/收录） | `检查表/tsrc-quickref.md` | 130 |
| 写报告前自检 | `检查表/report.md` | 66 |

---

## 四、payload 原文（14 篇 / 171 块）

`payload形态库.md` 讲形态分类，这里给**具体可跑的写法**。按类型挑一篇 grep，不要通读。

| 类型 | 文件 | 块 |
|---|---|---:|
| 客户端 XSS→RCE | `payload原文/01-client-xss-to-rce.md` | 18 |
| 组合链 | `payload原文/02-combo-chains.md` | 14 |
| 命令注入 | `payload原文/03-command-injection.md` | 19 |
| 反序列化 | `payload原文/04-deserialization.md` | 9 |
| 文件导入 SQLi | `payload原文/05-file-import-sqli.md` | 9 |
| 高价值洞狩猎 | `payload原文/06-high-value-vuln-hunting.md` | 5 |
| Java 中间件 | `payload原文/07-java-middleware-matrix.md` | 11 |
| JNDI | `payload原文/08-jndi-injection.md` | 5 |
| 路径穿越 / LFI | `payload原文/09-path-traversal-lfi.md` | 19 |
| 竞态 | `payload原文/10-race-condition-modern.md` | 5 |
| SSRF / 元数据 | `payload原文/11-ssrf-cloud-metadata.md` | 13 |
| SSTI | `payload原文/12-ssti-playbook.md` | 22 |
| 上传绕过 | `payload原文/13-upload-attacks.md` | 22 |
| 认证绕过（表格型 22 模式） | `payload原文/14-auth-bypass-matrix.md` | — |

---

## 五、桩文件（3 行，几乎不交，不必读）

以下文件是"明确判定不收"的占位，读它们没有产出：

`clickjacking-test.md` · `cors-test.md` · `crlf-injection-test.md` · `csp-bypass-test.md` · `csv-formula-injection-test.md` · `dangling-markup-test.md` · `dependency-confusion-test.md` · `dns-rebinding-test.md` · `email-header-injection-test.md` · `hpp-test.md` · `llm-security-test.md` · `xslt-injection-test.md`

理由分别写在各自首行（如 cors 是"S​RC 禁用"、llm 是"禁开越狱教材"）。**别浪费时间打开。**

---

## 六、怎么用这张表

1. **先扫第一张表**（按问题查），找到 1-2 篇候选。
2. **拿不准** → `python scripts/kb_search.py "<关键词>"` 让 BM25 排序，按返回行号定点读。
3. **只读命中那一节**（`Read --offset`），不要整篇通读——全库 26626 行，读不完也没必要。
4. 读完回来**对照 `打穿短表`** 看这一枪算不算成，再过 `rules/evidence-gates.md` 七问门。
