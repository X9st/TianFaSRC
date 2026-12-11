# 知识库索引

实战方法论 / 测试清单 / 场景矩阵。与 `SKILL.md` 流程配合使用。

## 使用约定

- 进站先读 `打穿短表.md`；对得上再打开对应模块看细节。文件不长就整篇开；超长篇可先开点名节，不够就继续开。禁止每站通读本目录
- 磁盘有 `*src经验.md` 才开专篇，没有不算缺。开 `SKILL.md` 不会再带集团日记
- 短表和「注入/SSRF/XSS/RCE」都不是上限。本站过全类型矩阵；四件套打在有差分面上（防空窗），不是只测这四类，也不是每个 path 喷 `'`。有会话时越权/逻辑与四件套同硬（`dig-scope` §4.2.3）
- 方便和能力优先；省 token 是顺带，不挡开模块
- 短表点名的手法用标题搜。有指针的肥篇只留实战中文 + 指针段；禁开/几乎不交的篇已收成一行。手法行不删、算成不改矮。
- 篇内跳转已改成本目录真实文件（`idor-test.md` 一类）；不要再跟旧的跨技能相对路径（形如 ../xxx/SKILL.md 那种）
- 与 `rules/`冲突时 **以 rules 为准**（挖什么 `src-value`；CORS 不挖 `cors-vuln-report-priority`；写不写 `vuln-report-format`）
- **`cors-test.md` / `llm-security-test.md`：不挖/禁开越狱。** `401-403-bypass.md` 只打业务 API，不磨登录 HTML。
- 正式 SRC 报告：`rules/vuln-report-format.md`

## 文件清单

| 文件 | 说明 |
|------|------|
| `打穿短表.md` | 挖洞手法索引（一行/指针；正文仍在各模块） |
| `401-403-bypass.md` | 业务 API 401/403 决策矩阵（先判谁拦/八层绕过）；登录 HTML 禁磨 |
| `api-gateway-test.md` | API 网关（路径/方法/管理面/错误码 oracle） |
| `agent-tool-exec-test.md` | 对话口工具真执行（MCP/工具链/管理 API；不是越狱/云 IDE） |
| `authbypass-test.md` | 认证绕过（登录形状/2FA/重置/注册/会话 + 短表指针；字典/爆破已砍） |
| `cache-poisoning-test.md` | 缓存投毒/欺骗（键/投毒/欺骗/现代 CDN + 附件） |
| `clickjacking-test.md` | 缺头不写（已收成一行） |
| `cloud-ide-codex-rce-chain.md` | 云 IDE/Codex 系（Codex/Jupyter/code-server/Ray + 安全边界） |
| `cors-test.md` | **不挖勿开**（已收成一行） |
| `crlf-injection-test.md` | 几乎不交（已收成一行） |
| `csp-bypass-test.md` | 几乎不交（已收成一行）；XSS 走 `xss-test.md` |
| `csrf-test.md` | CSRF（写口/Token/SameSite/JSON/登录/WS） |
| `csv-formula-injection-test.md` | 几乎不交（已收成一行） |
| `dangling-markup-test.md` | 几乎不交（已收成一行） |
| `dependency-confusion-test.md` | 几乎不交（已收成一行） |
| `deserialization-test.md` | 反序列化（Java/PHP/Python/.NET/Node/Ruby + 安全边界） |
| `dns-rebinding-test.md` | 几乎不交（已收成一行）；SSRF 走 `ssrf-test.md` |
| `el-injection-test.md` | EL 注入（SpEL/OGNL/Java EL/MVEL/JEXL + 安全边界） |
| `email-header-injection-test.md` | 几乎不交（已收成一行） |
| `file-upload-test.md` | 文件上传（校验绕过/存储授权/处理链 + STS/列桶/分享鉴权） |
| `ghost-bits-cast-test.md` | Ghost Bits/Cast（Java char→byte 降窄/组件/CVE + 安全边界） |
| `graphql-test.md` | GraphQL（自省/IDOR/批量/现代面 + 安全边界） |
| `hpp-test.md` | 几乎不交（已收成一行） |
| `http-host-header-test.md` | Host 头（重置毒化/缓存/vhost/SSRF + 绕过） |
| `http-smuggling-test.md` | 请求走私（CL/TE/H2/CL.0/CSD + 安全判真） |
| `http2-attacks-test.md` | HTTP/2 专项（h2c/伪头/降级；Rapid Reset 仅原理；走私走 `http-smuggling-test.md`） |
| `idor-test.md` | 越权 / BOLA / BFLA（三态矩阵/ID 批量/枚举 + 短表指针） |
| `info-leak-test.md` | 信息泄露（字段/源码/302/debug/actuator + 中间件） |
| `injection-test.md` | 注入（SQL/NoSQL/命令/SSTI/LDAP/XPath + OR+total；英文百科已砍） |
| `insecure-scm-test.md` | 源码/SCM（.git/CI/制品库 + 安全边界） |
| `jndi-injection-test.md` | JNDI（Log4j/Fastjson/LDAP/RMI + 安全边界） |
| `js-reverse-guide.md` | JS 逆向 |
| `llm-security-test.md` | **禁开越狱教材**（已收成一行）；对话工具走 `agent-tool-exec-test.md` |
| `logic-test.md` | 业务逻辑（建模/支付回调/订单状态机/营销/业务链 + 商家促销绑定） |
| `oauth-jwt-test.md` | OAuth/JWT/SAML/OIDC（alg/kid/jku/PKCE/XSW + 安全边界） |
| `open-redirect-test.md` | 开放重定向（OAuth/SSRF/白名单/解析差） |
| `path-traversal-lfi-test.md` | 路径穿越/LFI（编码梯度/框架 sink + 安全边界） |
| `prototype-pollution-test.md` | 原型链污染（服务端/客户端/模板/NoSQL + 安全边界） |
| `race-condition-test.md` | 竞态（券/余额/库存/认证/幂等 + 安全边界） |
| `recon-methodology.md` | 侦察方法论（FOFA 语法 + §0 资产展开引擎） |
| `ssrf-test.md` | SSRF（伪 SSRF/云元数据/内网/协议/绕过 + IMDS 路径差/GOPROXY/回源） |
| `客户端审计.md` | 桌面客户端（CEF/Electron/WebView2）：架构识别→sink/过滤/桥/协议→WS 调试桥→双环境 0click→清理 |
| `移动端审计.md` | APP/小程序：jadx 六步→SSL Pinning 绕过→cronet 透明转发→签名墙 CDP oracle→wxapkg |
| `白盒-鉴权地图先行.md` | 白盒五步：鉴权地图→入口 12 类→四类洞词表→反向审计→闭环五问 |
| `响应包观察.md` | 六维观察（字段/业务逻辑/一致性/错误信息/响应头/时序）+ 八条反模式 |
| `组合与升链.md` | 升链矩阵 7 类 + T1 四问 + 横向四类配额 + 组合矩阵 + C1-C12 |
| `攻击链/README.md` | 攻击链索引（三表：按原语/按主题/按关键词）+ 抽卡规则（≥3 条取头尾） |
| `攻击链/01-通用Web与接管.md` | 链 1-14、27、28、30-34、107 |
| `攻击链/02-中间件与Nday.md` | 链 41-59、81-85、91-106，**按漏洞类型组织**（反序列化/表达式注入/未授权管理面），不含商业产品私有路径 |
| `攻击链/03-云原生与凭证.md` | 链 29、35、60-65、74-80、83、92、104 |
| `攻击链/04-业务逻辑与资金.md` | 链 66-73 |
| `攻击链/05-统一认证与卡务.md` | 6 个通用模式：签名钥泄露→自签令牌 / 客户端加密钥→伪造Cookie / 断言参数枚举 / 单点失效横向 / 注入→文件读升链 / 同构扩面 |
| `INDEX.md` | **能力索引（入口）**：按问题查 + 按文件查 + 桩文件清单。不知道读哪篇先看它 |
| `检查表/` | **15 张审计勾选清单**（攻击面/侦察/认证/注入/逻辑/企业逻辑/SSO/白盒/客户端/GraphQL/走私/云原生/微服务/TSRC/报告）；索引见 `检查表/README.md` |
| `参数特征词典.md` | 12 类参数名 → 漏洞类型 → 首测动作（通识，不绑任何产品） |
| `payload形态库.md` | 十类漏洞 payload 矩阵（SQLi/XSS/SSTI/命令/反序列化/穿越/SSRF/上传/XXE/JWT） |
| `payload原文/` | **171 块可直接跑的 payload**（14 篇：客户端/组合/命令/反序列化/文件导入 SQLi/高价值/中间件/JNDI/LFI/竞态/SSRF/SSTI/上传/认证 22 模式）；按类型 grep，不通读 |
| `语料库/README.md` | 结构化经验库说明 + 查询/回流纪律（8 个 jsonl、228 条） |
| `subdomain-takeover-test.md` | 子域接管（CNAME/NS/MX/现代 provider + 安全边界） |
| `type-juggling-test.md` | 类型杂耍（PHP/JS/Java/SQL + 安全边界） |
| `waf-bypass.md` | WAF 绕过（先分 WAF/403；换位置/解析差/源站 + 厂商矩阵） |
| `websocket-test.md` | WebSocket（Origin/CSWSH/消息越权 + Socket.IO/DDP/gRPC） |
| `xslt-injection-test.md` | 几乎不交（已收成一行） |
| `xss-test.md` | XSS（Content-Type/存储/DOM/Blind + 冷门事件/XSS→RCE） |
| `xxe-test.md` | XXE（经典/盲/OOB/SVG/Office/SAML + 安全边界） |

**合计：95 个知识文件**（15 张检查表 + 14 篇 payload 原文 + 63 篇手册/链/语料说明 + 本 README + `INDEX.md`），约 2.66 万行。SRC 报告版式不在本库：见 `rules/vuln-report-format.md`。定级只认 format，本库不定级。
**本库不收厂商产品私有路径**（办公 OA / 报表 / 边界设备的品牌指纹）：漏洞修一次就废，留下只会让 AI 反复扫已修的站。只收协议级缺陷与可迁移技法。

> **不确定读哪篇**：① 扫 `INDEX.md` 第一张表（按问题查）；② `python scripts/kb_search.py "<场景词>"` 让 BM25 返回「文件+节标题+行号」，再 `Read --offset` 定点读。
> 新增子目录（`攻击链/`、`语料库/`）按需开，不通读：先 `攻击链/README.md` 查信号再定点读某条链；语料用 `python scripts/query_learned.py` 检索。
> 判定闸看 `rules/evidence-gates.md`；平台收录看 `rules/platform-rules.md`。
