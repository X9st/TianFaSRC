# 审计检查表（15 张）

> 用法：**手册讲"怎么打"，本目录讲"打之前逐项对一遍、会不会漏"**。
> 每张是勾选清单，按场景挑 1-2 张，不通读。
> 与 `知识库/INDEX.md`、`打穿短表` 配合：短表给起手几枪，检查表兜底防漏。

| 检查表 | 行 | 什么时候用 |
|---|---:|---|
| `attack-surface.md` | 43 | 刚拿到目标，列攻击面（域名/端口/接口/上传点/老系统） |
| `recon.md` | 40 | 侦察阶段：子域、端口、指纹、历史资产 |
| `auth.md` | 38 | 有登录/注册/找回密码/2FA/验证码 |
| `injection.md` | 44 | 有拼接参数、搜索框、排序、导入 |
| `logic.md` | 91 | 有业务流程（下单/审批/领券/积分/退款） |
| `enterprise-logic.md` | 176 | 企业级业务（多租户/权限体系/审批流/组织架构） |
| `oauth-jwt-saml.md` | 170 | 有 SSO/OAuth/JWT/SAML |
| `code-audit.md` | 481 | **给源码**：白盒审计分语言检查项（Java/PHP/Node/Python/Go） |
| `client-audit.md` | 234 | 桌面客户端 / 移动端 / 小程序 |
| `graphql.md` | 115 | 发现 GraphQL 端点 |
| `smuggling.md` | 80 | 有反代/CDN/HTTP2，怀疑走私 |
| `cloud-native.md` | 49 | 云原生：K8s/Docker/云存储/元数据 |
| `microservice.md` | 56 | 微服务：网关/注册中心/内部 API |
| `tsrc-quickref.md` | 130 | 要交 TSRC，定级与收录速查 |
| `report.md` | 66 | 写报告前的自检（证据齐不齐、能不能复现） |

---

## 使用纪律

1. **不是每站全跑**：按场景挑（给源码 → `code-audit`；有 SSO → `oauth-jwt-saml`；要交 TSRC → `tsrc-quickref`）。
2. **勾完再过证据闸**：清单全勾不等于有洞，最终判据仍走 `rules/evidence-gates.md` 七问门。
3. **清单项当"待验证假设"**：勾"测过"可以，勾"有洞"必须带回包证据。
4. 清单与手册冲突时，**以手册的具体打法为准**（清单只负责"有没有漏"，不负责"怎么打"）。
