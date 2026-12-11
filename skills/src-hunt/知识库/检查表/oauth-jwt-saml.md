# 覆盖检查：OAuth/JWT/SAML 企业级认证攻击（阶段二按需加载）

> 仅在用户要求"做覆盖检查"时读取。阶段一不加载。

## OAuth2.0 - redirect_uri 绕过

- [ ] 路径遍历：`redirect_uri=https://evil.com/../legit.com`
- [ ] 开放重定向：`redirect_uri=https://legit.com/oauth/callback?next=https://evil.com`
- [ ] @ 混淆：`redirect_uri=https://legit.com@evil.com`
- [ ] 子域名混淆：`redirect_uri=https://evil.legit.com`
- [ ] 协议混淆：`redirect_uri=javascript:alert(1)` / `redirect_uri=data:...`
- [ ] 端口混淆：`redirect_uri=https://legit.com:80@evil.com`
- [ ] 大小写绕过：`redirect_uri=https://LEGIT.COM@evil.com`
- [ ] URL 编码绕过：`redirect_uri=https%3A%2F%2Fevil.com`
- [ ] 多层 redirect_uri 参数（`redirect_uri` + `redirect_url` + `callback`）
- [ ] 通配符匹配过宽：`*.legit.com` → `evil-legit.com`
- [ ] 后端白名单匹配差异（前端正则 vs 后端 startsWith）

## OAuth2.0 - state / CSRF

- [ ] state 参数缺失 → CSRF（账号绑定劫持）
- [ ] state 参数不校验（任意值都接受）
- [ ] state 可预测（时间戳/递增 ID）
- [ ] state 跨请求复用（未一次性）
- [ ] state 不绑定 session → 可跨用户重放

## OAuth2.0 - PKCE

- [ ] PKCE 未启用（public 客户端）
- [ ] code_verifier 不校验（任意值都接受）
- [ ] code_challenge_method=plain（未用 S256）
- [ ] code_verifier 可预测/为空
- [ ] PKCE 仅前端实现，后端不强制

## OAuth2.0 - Token 安全

- [ ] implicit 模式 token 泄露（URL fragment → referer/日志）
- [ ] access_token 通过 URL 参数传递（→ 日志泄露）
- [ ] refresh_token 重放（撤销后仍可用）
- [ ] token 有效期过长（access_token > 24h）
- [ ] token 无 audience 校验（跨服务复用）
- [ ] token 无 issuer 校验
- [ ] authorization code 重放（一次性未强制）
- [ ] code 有效期过长
- [ ] code 通过 URL 传递 → referer 泄露

## OAuth2.0 - scope 提升

- [ ] scope 参数篡改（请求时提升为 admin scope）
- [ ] scope 未校验（授权 server 不验证请求 scope 是否在已授权范围）
- [ ] scope 通配符（`*` 或 `read:*`）
- [ ] scope 默认授权（未用户确认即授予敏感 scope）
- [ ] 不同 scope 的 token 权限隔离失效

## JWT - 算法混淆

- [ ] alg=none（删除签名段，header `{"alg":"none"}`）
- [ ] RS256→HS256 混淆（用公钥作为 HMAC 密钥签名）
- [ ] alg 字段篡改（任意算法接受）
- [ ] alg 大小写绕过（`None`/`NONE`/`nOnE`）
- [ ] kid 算法注入（kid 指定 alg）

## JWT - 密钥攻击

- [ ] 弱密钥爆破（hashcat -m 16500 jwt.txt rockyou.txt）
- [ ] 默认密钥（如 `secret`、`key`、`jwt-secret`）
- [ ] 空密钥（`alg:HS256` + 空签名密钥）
- [ ] 密钥泄露（源码/配置/日志/GitHub）

## JWT - JWK / JKU / JWR 头注入

- [ ] JWK 注入：header 内嵌公钥 → 用对应私钥签名
- [ ] JKU 注入：`jku` 指向攻击者控制的 JWKS URL
- [ ] X5U / X5C 注入：指向攻击者证书
- [ ] kid 指向攻击者 JWKS（`kid` + `jku` 组合）
- [ ] kid 路径穿越：`kid=../../../../dev/null` → 空密钥
- [ ] kid SQL 注入：`kid=' UNION SELECT ...`
- [ ] kid 命令注入：`kid=| whoami`
- [ ] kid 目录遍历读取任意文件作为密钥

## JWT - 时间 / 声明绕过

- [ ] exp 过期但 server 时钟偏差大 → 仍可用
- [ ] nbf（not before）设为未来 → 提前使用
- [ ] iat 篡改（伪造签发时间）
- [ ] exp 设置过长（>1 年）
- [ ] server 不校验 exp / nbf
- [ ] leeway 设置过大（如 300s → 5 分钟窗口重放）

## JWT - 声明篡改

- [ ] role/userId/isAdmin 篡改（弱密钥/算法混淆后）
- [ ] iss（issuer）篡改 → 跨服务复用
- [ ] aud（audience）篡改 → 跨服务复用
- [ ] sub（subject）篡改 → 越权
- [ ] email 篡改 → 账号接管

## JWT - 其他

- [ ] 签名不校验（删除签名段仍接受）
- [ ] 签名算法不白名单（任意 alg 接受）
- [ ] base64url 解码差异（padding/字符集）
- [ ] 嵌套 JWT（外层 HS256 包内层 RS256）
- [ ] JWT 存储 XSS 可窃取（localStorage）

## SAML - 签名包装（XSW）

- [ ] XSW1：签名作为 Assertion 的子元素，外层 Assertion 被篡改
- [ ] XSW2：签名作为 Response 的子元素
- [ ] XSW3：签名作为 Response 的兄弟元素
- [ ] XSW4：签名作为 Assertion 的祖先
- [ ] XSW5：签名作为 Assertion 的祖先（变体）
- [ ] XSW6：签名作为 Assertion 的祖先（变体）
- [ ] XSW7：签名作为 Response 的祖先
- [ ] XSW8：签名作为 Response 的兄弟

## SAML - 签名绕过

- [ ] Response 无签名但 Assertion 有签名 → 篡改 Response
- [ ] Assertion 无签名但 Response 有签名 → 篡改 Assertion
- [ ] 两者都无签名 → 任意伪造
- [ ] 签名算法弱（SHA-1）
- [ ] 签名不校验证书（任意证书都接受）
- [ ] 证书信任链不校验

## SAML - Assertion 篡改

- [ ] NameID 篡改 → 越权/账号接管
- [ ] Subject 篡改
- [ ] Audience 篡改（跨 SP 复用）
- [ ] Issuer 篡改
- [ ] Conditions（NotBefore/NotOnOrAfter）篡改
- [ ] AuthnContext 篡改（认证强度降级）

## SAML - 其他攻击

- [ ] Receiver Relay：截获 SAML Response → 重放到其他 SP
- [ ] Comment 注入：`<NameID>admin<!--comment--></NameID>` → 解析差异
- [ ] XInclude：`<xi:include href="file:///etc/passwd"/>`
- [ ] XXE：DOCTYPE 注入读取本地文件
- [ ] SAML Response 重放（无 nonce/InResponseTo 校验）
- [ ] SLO（Single Logout）绕过：登出后 token 仍可用

## SSO - 跨子系统

- [ ] 跨子系统权限继承（A 系统 admin → B 系统 admin）
- [ ] SSO token 跨域复用（domain 校验缺失）
- [ ] SSO 信息泄露（token 通过 URL 传递）
- [ ] 子系统未校验 SSO token 签名
- [ ] 子系统信任 SSO 传来的 role/userId 不二次校验
- [ ] SSO 登出未级联到所有子系统（SLO 绕过）

## SSO - Session

- [ ] Session Fixation：SSO 登录前后 session id 不变
- [ ] SSO 登出后 session 不失效
- [ ] SSO token 与 session 绑定缺失（token 借用）
- [ ] 多设备登录未隔离（一处登出全失效/或反之）
- [ ] Session 共享越权（跨用户 session 复用）

## 企业 SSO 框架特定

- [ ] CAS：TGC（Ticket Granting Cookie）窃取 → ST 重放
- [ ] CAS：ST（Service Ticket）重放（一次性未强制）
- [ ] OIDC：nonce 不校验
- [ ] OIDC：hybrid flow 的 id_token 通过前端通道 → 篡改
- [ ] Keycloak：realm 越权
- [ ] Keycloak：admin REST API 未授权
- [ ] Auth0：规则/Actions 注入
- [ ] Okta：API token 泄露/弱口令
