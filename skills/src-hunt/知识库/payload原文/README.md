# payload 原文（14 篇 / 171 块 / 890 行代码）

> 分工：`payload形态库.md` 讲**有哪些形态**（按漏洞类别分类）；本目录给**每一类的具体写法**，代码块原样搬入，可直接复制去改。
> 来源：DJ-Skill `references/vuln-playbooks/`，已确认**无厂商名、无本机路径**。
> **不要通读**：按漏洞类型挑对应一篇，`grep` 你要的关键词，再抄那一块。

| 文件 | 块 | 行 | 讲什么 |
|---|---:|---:|---|
| `01-client-xss-to-rce.md` | 18 | 259 | 桌面客户端：架构识别 → sink 定位 → 桥枚举 → 0click payload → 双环境验证 |
| `02-combo-chains.md` | 14 | 177 | 组合链：单点串成整链的具体串法 |
| `03-command-injection.md` | 19 | 181 | 命令注入：分隔符 / 编码 / 无回显外带 / Windows 变体 |
| `04-deserialization.md` | 9 | 90 | 反序列化 gadget：Java / PHP / Python / .NET |
| `05-file-import-sqli.md` | 9 | 140 | 文件导入型 SQL 注入（Excel/CSV 导入场景） |
| `06-high-value-vuln-hunting.md` | 5 | 97 | 高价值漏洞的识别与狩猎路径 |
| `07-java-middleware-matrix.md` | 11 | 125 | Java 中间件矩阵：组件 → 端口 → 利用点 |
| `08-jndi-injection.md` | 5 | 53 | JNDI 注入：协议 / 版本限制 / 绕过 |
| `09-path-traversal-lfi.md` | 19 | 181 | 路径穿越 / LFI：编码变体 → 配置读取 → 升链 |
| `10-race-condition-modern.md` | 5 | 79 | 竞态：并发脚本与判定 |
| `11-ssrf-cloud-metadata.md` | 13 | 113 | SSRF：云元数据路径 / 协议 / 绕过 |
| `12-ssti-playbook.md` | 22 | 247 | SSTI：各引擎探测与利用（Jinja2/Twig/Freemarker/Velocity/Thymeleaf/Smarty/ERB） |
| `13-upload-attacks.md` | 22 | 199 | 上传绕过：22 种变体（双扩展/截断/解析规则/图片马） |
| `14-auth-bypass-matrix.md` | 0 | 189 | 认证绕过：**密码重置 22 模式矩阵**（表格型） |

---

## 用法纪律

1. **先定形态再抄块**：不知道属于哪类，先看 `payload形态库.md` 的十类目录。
2. **抄块要改三处**：目标域名、占位符（`<HOST>`/`<OOB>`）、以及按目标实际参数名替换。
3. **代码块原样保留是为了"能跑"**，不代表可以直接打——每条仍要过 `rules/evidence-gates.md` 七问门。
4. **判据不在这里**：本目录只给"怎么写"，算不算成看 `打穿短表` 的"算成/假点"列。
5. 文件里的 `<App>`、`<name>`、`<dylib>` 等是原作者的占位符，**不要照抄成真实值**。
