# authbypass-authentication-flaws

打开是登录页 / SSO → 表单壳听 `dig-scope` §4.1.1：找业务面；别按本文件从头跑字典 / 验证码 / 无限试密。  
发会话、重置、改绑、换票、2FA 按本文件 + `dig-scope` §4.2.2 探针打，不要因为 §4.1.1 整摊跳过。表是每站下限，不是只准打这几枪。  
中间件裸默认口可一眼。滑块 / 发码 / 没进号的试密 → 转认证链，别停半截。写不写只认 `vuln-report-format.md`。
英文字典 / 验证码 20 法 / 无脑爆破仍砍；本篇只留流程逻辑（登录形状/2FA/重置/注册/会话），不是字典。短表指针用标题搜。Host 毒重置见 `http-host-header-test.md`。扫码登录 CSRF 见 `csrf-test.md` §18。  
新增 §0-§9 来自 class01 `auth-flaws` / class02 `authbypass` / class03 `broken-auth` / class04 `arbitrary-x-authz` 等外部库整理；逻辑为主，未逐条实测。

# Authentication Bypass

> 先看 §0 认证流地图和 §8 出什么算成；下面的具体 SRC 皮是“对得上再打”，不是每站从头跑一遍。  
> 本文件只做逻辑/流程/会话；JWT/OAuth/SAML 细节见 `oauth-jwt-test.md`；Host 毒重置见 `http-host-header-test.md`；扫码 CSRF 见 `csrf-test.md` §18；401/403 网关绕过见 `401-403-bypass.md`。

## 0. 认证流三分钟地图（先找口，再选枪）

**先列认证口**（从 JS/抓包/路由/登录页拿）：
`login` / `register` / `forgot` / `reset` / `changePassword` / `changePhone` / `changeEmail` / `bind` / `unbind` / `sendCode` / `verifyCode` / `2FA` / `refresh` / `sso callback` / `invite` / `activate`。

**四条流程线，各问一句：**

| 流程 | 关键问句 | 先打 |
|---|---|---|
| 登录 | 能不能不要密码/跳过密码步/改响应拿会话？ | 空密、删 password、跳步、响应改 success、JWT none/硬编码、客户端造票 |
| 2FA | 密码过了、2FA 没过，会话能不能用？码能不能复用/换号/回显？ | 直接访问后台、码复用、码不绑号、备份码、旧 API 版本 |
| 重置 | token/码在不在回包？绑不绑号？最后一步身份能不能换？ | 回包抄 token/码、自己码改别人、最后一步换 uid/phone、跳步、重放 |
| 注册/绑定 | 能不能指定 role/tenant？重复标识能不能再注册/覆盖？先建后验？ | 加 role/userType/isAdmin、大小写/Unicode/plus/空白、错误码仍建号、OAuth 绑定 |

**先打 `dig-scope` §4.2.2 四件套**：发会话 / 重置 / 改绑 / 换票 / 2FA。具体 SRC 皮在下面各节；表是下限，不是只准打这几枪。

## 1. 登录字段形状矩阵（先改形状，再谈字典）

| 形状 | 试法 | 看什么 |
|---|---|---|
| 空/缺 | `password=`、删 `password`、`password=null` | 直接发会话/进下一步 |
| 数组/对象 | `password[]=x`、`password[0]=x`、`{"password":{"$ne":null}}` | 500/类型错/绕过比较 |
| 布尔/数字 | `password=true`、`password=1`、`password=0` | PHP 弱比较、类型杂耍 |
| 重复参数 | `?password=a&password=b`、query+body 同名、JSON 重复 key | 网关/后端取值不一致 |
| 编码/截断 | `admin%00`、`admin%20`、Unicode 同形、超长密码 | 截断/规范化差异；超长只做 1 次，不打 DoS |
| 方法与类型 | GET↔POST、form↔JSON、`X-HTTP-Method-Override`、`_method` | 只挂在一处的校验被绕过 |
| 前端校验 | 删 JS 跳转/改响应 `success`/`role` | 只有服务端也放行才算 |

> 登录框不是业务参，别把 SQLi 四件套灌用户名/密码框；这里只测“认证逻辑形状”。SQLi/类型杂耍细节见 `injection-test.md` / `type-juggling-test.md`。

## 2. 2FA / OTP 绕过（只做小样本，不爆破）

| 试法 | 判据 |
|---|---|
| 密码步后直接访问后台/业务 API | 会话已发但 2FA 未校验 → 跳过 |
| 删/空/`null` OTP、改响应 `mfa_required:false` | 服务端也放行才算；只改前端不算 |
| 同码复用、旧码重放、A 的码填 B | 码未消费/未绑号 |
| 备份码复用/无频控 | 只试 2-3 次证明；不做全空间 |
| 旧 API 版本 `/v2/check-otp` | 旧版本可能没限频/没校验 |
| 2FA 只挂登录、不挂敏感操作 | 登录后直接改密/转账/删号，看是否还要 2FA |
| 2FA 关闭/重置走邮箱 | 邮箱链是否比 2FA 弱 |
| 验证码出现在回包/错误信息 | 直接拿去登录/重置；同 A/B 码不绑号 |

> 禁止对真实用户轰炸/爆破；只在自己的测试号上验证码复用/跳过。短信轰炸不写报告。

## 3. 密码重置四要素（不是 22 pattern 字典）

重置 = 身份（用户名/手机/邮箱）+ 凭证（验证码/token）+ 新密码 + 提交。

| 要素 | 试法 | 算成 |
|---|---|---|
| 凭证泄露 | 发送/校验回包里有没有 code/token；响应头/302 Location/错误信息 | 直接拿去重置/登录 |
| 凭证不绑身份 | 自己号收码，改别人 uid/phone 提交；A 的码填 B | 改掉别人的密/绑 |
| 身份可改 | 最后一步把 `uid`/`username`/`phone`/`email` 换成别人 | 别人的密被改 |
| 跳步 | 直接 POST 最后一步“设置新密码”，跳过验码 | 服务端不校验前一步 |
| 重放/复用 | 同一 token/码用两次；重置后再用 | 第二次仍成功 |
| 可预测 | `base64(uid+time)`、递增、短随机 | 构造邻号 token |
| Host 毒 | 重置邮件用 Host 拼链接 | 见 `http-host-header-test.md` |

> 过了立刻改回；改不回停在回包；不要真改真实用户密。登录成功/重置页 200 不算，改掉别人的密才算。

## 4. 注册 / 绑定 / 账号接管（高价值，不是批量注册）

| 试法 | 算成 |
|---|---|
| 注册包加 `role`/`userType`/`isAdmin`/`tenantId`/`balance` | 自己号变高权/余额变（能改回） |
| 重复标识：大小写、Unicode 同形、`+`/`.` 别名、前后空格、`%00` | 注册出同主体第二号，或覆盖原号 |
| 先建后验：错误验证码仍创建“审核中”账号 | 登录探测状态码变化，账号已存在 |
| 预抢占：用你自己的第二邮箱/测试号模拟，不用真实用户 | 目标身份被绑到你的号（需实证，不打扰真人） |
| OAuth/SSO 绑定：callback 换 openid/uid，把别人身份绑到自己号 | 登录成别人/别人登录成你 |
| 邀请码/激活码：可枚举/可复用/不绑号 | 进别人组织/租户 |
| 改绑：只验加密体不验旧凭证 | 把别人手机/邮箱绑到测试号；立刻改回 |

> 注册无验证码本身不是洞；要接到越权/接管/批量才写。Mass Assignment 细节见 `idor-test.md`；OAuth 细节见 `oauth-jwt-test.md`。

## 5. 会话 / Token 生命周期（材料怎么变钥匙）

| 点 | 试法 | 算成/假点 |
|---|---|---|
| Cookie 归因 | 多 Cookie 逐个删除重放 me 口 | 去掉就未登录的那个 = 真凭据；其余是埋点/WAF |
| 会话固定 | 登录前后 `PHPSESSID`/`JSESSIONID` 是否变；URL 传 SID 是否生效 | 登录后不变 = 固定；仅在自建测试号验证，禁止登出用户会话 |
| 双鉴权 | Bearer + Cookie 任一能否单独进；一个失效另一个是否兜底 | 只 Bearer/只 Cookie 也能进 = 另一条通道 |
| 非 HttpOnly | `document.cookie` 能读会话 | 单读不算洞；要配 XSS/其他链 |
| API token 直通 Web | `/api/getToken` 的票当 Cookie/Authorization 打 Web | 能进 Web 会话 = 验证码/登录墙被绕 |
| 可预测 | base64(uid+time)、递增、UUID v1/ObjectId、短随机 | 2-3 个样本能推邻号才算；不爆破 |
| 刷新/过期 | refresh 空包/旧票/换用户；过期后是否仍能用 | 空包发管理员票等见下面 pattern；只测自己的票 |

> 不测用户会话登出/注销（硬红线）；会话固定只在自建测试号做。Token 实值只进报告，不进库。

## 6. 枚举只作 oracle，不单独报

- 密码策略/验证码发送/注册检查/重置接口常比 login 更干净：已知有效 vs 已知无效两组对照，差异稳定才算 oracle。
- 双错误码/三态响应：`Code:1 Invalid authorization` vs `Code:999 Invalid code`；`/user/token?uid=` 对虚构 uid 是否发票。
- 枚举本身不写报告；用它拿到的账号去测重置/注册/接管，按最终洞写。见 `vuln-report-format`「不写」。

## 7. 前端产物里的调试 / 演示登录口

- 搜 chunk/JS：`pass/demo`、`/demo/login`、`demo/admin`、`testLogin`、`mockLogin`、`internal/token`；搜环境切换 `{Testing, Staging, Production}` 和“常用测试账号/AVAILABLE_ACCOUNTS”。
- 直接请求**生产 Passport 域**的 demo/admin 登录口（无 Cookie/Referer）；回包出 `ssecurity`/`passToken`/`accessToken`/`userId` = 未授权令牌签发。
- 验证边界：换 `userId`/`sid` 是否仍发票；令牌打各业务域是否被接受；只做 1 个业务域读写验证，写自建数据再删。
- 假点：令牌与 userId 强绑定（换号报 token invalid）；只作用于演示账号体系；数据是测试数据；只出登录页/接口 404。
- 类似命名：`/pass/{mock,test,dev}/admin/login`、`/api/{debug,internal}/token`、`/oauth2/{mock}/token`。

## 8. 出什么算成 / 假点 / 红线

| 算成 | 不算 |
|---|---|
| 通过漏洞进别人号，或改掉别人的密/绑（严重） | 登录成功/拿到自己的会话/进个人中心 |
| 任意登录、账号接管、重置他人密、改绑他人手机/邮箱 | 只到“验证码错误/密码错误/登录页 200” |
| 拿到的票/钥能进业务并出限制数据/写操作（按 format 认钥闸/匿名闸） | 只拿到字符串、未验证；只出公开数据 |
| 2FA 跳过/码复用/不绑号后真进号或改密 | 只改前端响应/只跳过 UI |
| 注册加字段真变高权/余额（能改回） | 字段被吞、只改展示名 |

- **登录成功不是洞**：自己号、用户给的号、已公开泄露凭证，登进去只是入场券；登录后打越权/写/敏感读才算。通过漏洞进别人号是接管，照报。
- 数据/IDOR 按 `src-value` §2.5/§2.6；普通 PII 不单收；IDOR 要 ID 批量/可枚举。
- 禁止：登出/注销用户会话；对真实用户爆破/短信轰炸/改密改绑留痕；批量注册/批量重置；把测试号改成真实用户。
- 只在自己的测试号上做会话固定/2FA 复用；改密/改绑过了立刻改回；改不回停在回包。

## 9. 全失败：拿会话 / 换入口

> 未认证面穷尽 ≠ 目标结束。按 1→6 拿会话，再回来把之前 401/403 的认证口用认证态重打：

1. Web 自助注册（无企业/邀请门槛）→ 注册时试 `roleType`/`tenantId`/`isAdmin`。
2. 注册 API 可逆向（captcha/SMS/sign）→ 脚本走通注册。
3. 签名层已破、还缺 token → 注册最低权限号，伪造签名+真 token。
4. APK/小程序脱壳提取运行时密钥/固定 token。
5. 向 SRC 申请测试账号。
6. 企业微信/内部工号、无注册、无 API、无 App → 才判死路。

拿到会话后：`dig-scope` §4.2.3 对象图/换 id；之前 401/403 的业务 API 全部带会话重打；IDOR 仍过 `src-value` §2.6。

## 10. 具体 SRC 皮（对得上再打，不是每站通读）

### 未登录改密口

认：改密/首次设密/重置最后一步，未登录也能打到。body 常见旧密或验码字段（`old_pwd` / `sms_code` 一类）+ 新密 + 身份 id。官方页写着要短信/旧密，接口仍可能吃空串。

打：不登录。旧密/验码置空或省略，新密过复杂度。对照：填错验码应拦；不存在的身份 id 应查空。同一密再打若报「与历史密码重复」=已经写进库，不是空成功。过了立刻改回；改不回就停，不要再换别人、不要登进去。

出：未登录 Success，改掉别人的密。

假点：只回 0 没写库；必须真旧密/真短信；Success 但登录走另一套 IdP、密没跟过去。

### IDaaS 未占用密保题

认：IDaaS 忘记密码。匿名提交用户名就签发 JWT，且 `scope` 是 `_`（不是 reset）。密保题库 id 可枚举，已绑在该号上的 id 写会 409。常见 IDaaS 皮 的 path 是 `forget_password/v2/sq`，同形态换皮照打。

打：

1. 不登录 POST sq，body `{"username":"admin"}`（或存在性口先确认的号）。
2. 带 token GET question，记下已绑 id。
3. POST `update_question` 写**未占用** id 的答案（已绑 id 不要硬写）。
4. `verifyquestions?type=RESET_PASSWORD` 带自写的三道题，换 `self.password.expired.reset`。
5. `set_password`：过了立刻改回；改不回停在回包，不要把管理员密改掉留下。策略拒且密保没写上 → 半条，不按打穿进表。

出：密保答案写到别人号上（改绑），或用该令牌真改掉别人的密。

假点：sq token 直接 set_password 报 `scope is not expected`；只能写已占用题 409；verify 错答；策略拒且密保没写上。单站没中不删短表这行。


### 未登录培训绑定口（短表有指针）

认：培训 / 学院 H5 网关把账号绑定、查询 RPC 放进未登录的 client 前缀（`/spapi/v2/client/` 一类）。body 吃 C 端 uid（`mtUserId`）+ 商家号（`bAccountId`），不要 Cookie。

打（不登录）：

1. POST bind：uid 换成别人、商家号换成自编  
2. POST querybind：只带 uid 或只带商家号  

算成：出对方手机，或绑定成功改绑。

假点：只回未登录/参数异常；uid 一律未绑手机且写不进。单站没中不删短表这行。密钥实值、某次手机号不进库。

### 联合登录只吃 uin（短表有指针）

认：云活动 / 黑客松 / 伙伴门户的签发口 body 只有 `provider` + 云账号 `uin`（或同类 uid），不验 OAuth `code` / `ticket` / `id_token`。公开列表或 by-code 能问出别人的 UIN。

打（不登录）：

1. 从公开伙伴/用户列表抄 `uin` 或先打 by-code  
2. `POST` 签发口，只带 `provider` + 对方 `uin`  
3. 拿 JWT 打 `me` / 用户信息  

算成：me 是**对方** UIN，能当这个号用。只出游客空号 → 没成。

假点：必须真 OAuth code；uin 未注册直接拒；票发了但 me 仍是自己。单站没中不删短表这行。密钥实值、某次 JWT 不进库。

### 活动实验室 login 不校验互联票（短表有指针）

认：活动页 login 吃互联 `openid`+`acctype`+`access_token`，服务端**不去互联校验**这张票。对照闸：同一套参数 `acctype=wx` 或 `access_token` 留空会登陆失败；`acctype=qq`/`qc`/`pt` 加假 token 仍发票。不是空密/omit 通用枪，也不是云活动只吃 uin 那条。前端 `fx_act_helper.js` / Milo 登录助手是常见皮，没有这名仍打。

打（不登录）：

1. POST `/api/login`（活动前缀跟页面，不要只认某一条 path），`access_token` 填假值、`acctype` 填 qq（qc/pt 再各一枪），`openid` 填可枚举号  
2. 拿 JWT 打 getRoles（按区服）/ bindRole 一类角色口。对照：不带头应要登录；wx/空票应失败  
3. 角色列表空别当没洞，换区服、换邻号；绑口跟到能绑上再停。过了能改回的改回  

算成：票里是对方 openid，角色列表出现他名下角色名/`charac_no`，或能绑上。

假点：只签发空号且角色列表全空、绑不上游戏角色；必须真互联票。密钥实值、某次 JWT 不进库。单站没中不删短表这行。

### 运营配置深链里的会话票（短表有指针）

认：未登录就能打的首页/运营配置 JSON，banner 跳转 URL（skipPath / jumpUrl / schema）query 里带着 `token` / `apptoken` / `access_token` 这类能当会话的串。对照闸：不带这串打 me 应登录过期。

打（不登录）：

1. 抄配置里整段跳转 URL，把 query 里的票放到 Token / Authorization 头  
2. 打 me / user info / 钱包  
3. 对照：同一口不带这串应过期  

算成：me 是别人的手机/角色，会话能当这个号用。

假点：票过期或占位串登不进去；配置只出运营文案没有票。密钥实值不进库。单站没中不删短表这行。

### 验签失败 302 回显算出的签（短表有指针）

认：支付/开放网关信封有 `sign_data`/`sign` + 商户号。假签时 **GET / DELETE / OPTIONS / HEAD 都可能 302**，Location 或 `msg` 里带服务端刚算的合法签（`calculateSign is:` 一类）。有的网关 GET 只 HTML/ILLEGAL_SIGN，换 METHOD 才漏；有的网关 **GET 自己就会 302 漏签**，不要只认 DELETE/OPTIONS。

打（不登录）：

1. 假签打签约/下单口，**GET 先看 Location** 有没有 `calculateSign`  
2. GET 没带签再换 DELETE/OPTIONS/HEAD，从 Location URL 解码抄签  
3. 填回 `sign_data` 打查询/订单。对照：假签仍失败，真签出他商户单  

算成：过签查出**他商户**未公开订单/账户正文（金额、关单原因、卡种）。

假点：所有 METHOD 都只报验签失败、没有算出的签；抄回去仍拒签。密钥实值不进库。单站没中不删短表这行。

### 身份供应商代调报错回显 token（短表有指针）

认：业务口帮前端调身份供应商。常见三皮：① 小程序码/跳转码口，`path`/`page`/`pagepath` 你能填，非法页时 message **原样带回** `access_token=`；② QQ/OAuth 换票口把 `client_secret` 拼进上游 URL，`redirect_uri` 改外域让下游 HTTP 5xx，报错 URL 把 `client_secret=` 吐给前端；③ 未登录业务口 `GET /api/business/access-token`（或同类领票 path）直接 200 出票，不必等报错回显。假码打本域回调往往只回业务错码、不带钥，**别停**。清单里有领票口，别只打签发码口。

打（不登录）：

1. 清单有领票口先 GET，200 且 `data` 是 `access_token` 就当已经抄到，不必再走非法 pagepath  
2. 没有领票口：path 填外站或明显非法页；换票口先假码+本域 `redirect_uri` 对照  
3. 换票口再把 `redirect_uri` 改外域，从报错 URL/message 抄 `access_token=` 或 `client_secret=`  
4. 身份票打 `身份供应商 API/cgi-bin/account/getaccountbasicinfo`，再 `/wxa/generatescheme`；QQ AppSecret 拿授权码换该应用 access_token / 打本站换票  

算成：能问出官方号主体/appid，或签发官方正式跳转码；或完整 AppSecret 能换成该应用 access_token。

假点：报错只有 ErrCode 没有 token/secret；假码本域回调不带钥；token 调身份接口无效；secret 换不了票。密钥实值不进库。单站没中不删短表这行。

### 开通页 RPC 下发 signKey（短表有指针）

认：支付 UISDK/开通页。未登录打配置或 thrift 口，body 只有可枚举 `appId`。死应用 `APP_NOT_FOUND` 且无钥，活应用回完整 `signKey`/`signMethod`。不是文档/webpack 写死（那枪见下一节）。

打（不登录）：

1. 换 `appId`。对照死号应无钥  
2. 抄活号 `signKey`，按回的 `signMethod`（常见 MD5，参按字典序拼 `&key=`）现签  
3. 打支付查询。对照假钥 `SIGN_ERROR`，真钥过签  
4. 过签别停在查询。打改结算卡 `change/card`：支行号差分出 `changeId`，原值报未变更才算写上。SUCCESS 但 `changeId=null` / 费率没变不算。过了立刻改回  

算成：完整 AppSecret 且真钥过生产验签；或查出他商户身份证/卡/挂单；或建出虚拟门店 poiId；或改掉他商户结算卡/开户行（`changeId` 有值）。

假点：回的是占位钥过不了验签；死活都 `APP_NOT_FOUND` 且无钥。密钥实值不进库。单站没中不删短表这行。

### 调试文档写死 AppSecret（短表有指针）

认：文档 / Demo / 官方包 / 接入 HTML / npm 历史包写死**完整** AppSecret（appId+appSecret、signKey、商户 pfx、SDK 钥），不是 `your-secret` / `YOUR_ACCESS_KEY` 占位。**wiki 把钥打成星号，同一套官方 zip / Demo / HTML 示例仍明文，别停。npm 旧版别当下架。** 常见皮：调试指南 `config.js`、FAQ 链到的 GitHub `properties`、文档操作截图 PNG、SDK zip 里 `prod/config.properties` / Demo Java `baseInfo`、接入 HTML 的 `MSDKConfig.json`、公网 npm `index.js`。旁边有换票口或按文档现签的生产口。算法在下面打哪，不钉某一家产品。

打（不登录）：

1. 从文档、FAQ 链过去的 GitHub、**或文档页操作截图**抄 appId/accessKey、appSecret/secretKey（实值只进报告，不进本库）。截图 OCR/看图即可，别停在 config.js
1b. 企业 IM/开放通讯录：换票后 `user/get` 或 `user/list` 的 mobile 是空串**别停**，打 `linkedcorp/user/get`（body `userid`）。对照通讯录口无手机、互联企业口出 11 位手机才算升链
2. 换票口：code 填假串。对照：secret 改成等长假值应「业务参数非法」；真密钥变成「授权码过期/无效 code」。本站没有 `/proxy`、换票口在另一棵业务域不打时，同产品独立 oauth `/oauth/v2/token` 直接 POST `grant_type=client_credentials`（对照假钥 `invalid_client`）
3. 分销/开放查询口：按文档 HMAC（key 小写字典序拼接，有 `test=test` 一类联调参就带上）。对照：假 secret 签名失败，真钥出该应用下的供给名单
4. 官方 CLI 改调试包/正式包口（`package/changeDebugVersion`、`changeVersion` 一类）。对照：假钥「密钥错误」，真钥过鉴权变成「游戏包资源不存在」也算钥活了，不要停在没上传真包。**改包口不要只打 upload/换版本**，WASM 分包 `packageBind` / `build` / `queryBuildResult` 也打；假钥密钥错误、真钥能绑到该应用名下算出写上
5. 网关写了服务器 IP 白名单：试 `X-Forwarded-For: 127.0.0.1`。无头应无权，加上后真钥出供给
6. 供给查询过签后别停在名单：打下单前校验（check），回真卖价/结算价再 booking。对照假钥签名失败。下出订单号立刻取消；改不回停在回包，禁止批量真下
7. GitHub/SDK 公开演示 RSA+3DES：生产 XML pay-gate 仍认时，现签 `POST /service/query` 解开返回密文。对照假钥验签失败。邻号共用同一把演示 RSA 时回业务错（订单号有误）不是验签失败，钥仍活。禁止真下单/退款
8. 开放文档对象存储超长预签名 SDK zip：解开 `prod/config.properties`（及国密配置）+ pfx，用配置密码开证书，抄商户号/signKey 打**生产查单**。对照假钥 SIGN_ERROR。只查单，禁止真转账
9. 游戏 MSDK：wiki encode=2 时 `sig=md5(msdkKey+timestamp)`（不绑 path/body、无时间窗）现签生产/测试 `/auth/*`。对照假签 `sig error`；真签过闸转到身份供应商 `access_token expired` / 手Q `0x711` 一类业务错也算钥活，别当没洞。V3 `/auth/guest_register`：`reqid` 明文 uuid 会 `decrypt faild`，用 msdkKey **前 16 个 ASCII** 做 QQ TEA（16 轮大端 `oi_symmetry_encrypt2`）再 hex；开出 guestid 再打 `/auth/guest_check_token`。没有玩家有效社交 token 就停，禁止为进号磨登录
10. 官方接入 HTML 示例 `MSDKConfig.json` 明文 `MSDK_SDK_KEY`：`source=0` 时 `sig=md5(path+"?"+除 sig 外字典序 query+body+钥)`；decrypt 用 `md5(ts+密文+钥)`（文档示例 ts/密文/签能对上再拿到生产打）。对照假签 `invalid sig`；真签过闸后打游客登录，`channel_info` 只放自编 uuid 仍签发 openid/token/jwt 就算用户票。禁止为进别人号磨渠道 code
11. npm 历史包写死 `developerId`+`signKey`：合作中心网关假签活号回「签名错误」、死号回「开发者数据异常」，可枚举活号。真签 `sign=SHA1(signKey+按 key 排序的 key+value)`。隐私号批量拉取口不带门店 `appAuthToken` 也能 `OP_SUCCESS`；换票口真签过闸转到「入驻状态不正确」也算钥活。空数组不是假点（当前没降级单）。**别停**：同套更高版本 npm 把 `appAuthToken` 写死别当联调丢掉，带令牌现签 `queryPoiInfo`，换 `ePoiId` 出他商户店名+11 位手机。禁止真下单/磨授权码
12. 充值/企业支付 Demo HTML（`enterprise_client` 一类）输入框写死 AppId+AppKey：别当联调占位。不登录抄出来，HMAC-SHA1 源串 `GET&urlencode(path)&urlencode(按 key 排序的 kv)`，密钥 `AppKey+'&'`，Base64 得 sig。对照假签 `sig error`。真签打生产 `/v1/r/{appid}/open_order` 出 `token_id`。只下未支付单，禁止走收银台付款/退款。实值只进报告
13. 登录页 JS 把钉钉 ISV `suiteKey`+`suiteSecret` 写成 `clientId`/`clientSecret`（值 `suited` 开头）：别当 OAuth 占位。不登录 POST `https://oapi.dingtalk.com/service/get_suite_token`，`suite_ticket` 填假值。对照假 secret 回「不合法的套件key或secret」。真钥出 `suite_access_token`。实值只进报告
14. 控制台 webpack/Vuex 默认地图 key 别当占位。假钥对照后不要只打逆地理：打地点云/图层 `table/list`，有表再 `data/list`。只逆地理通、表是空的 → 假点。实值只进报告
15. 官方文档/接入 HTML 示例 curl 写死 Gamekey：别当占位。不登录抄 AppID+Gamekey，`sign=md5(mod,func,appid,time,postdata,key)` 现签生产排队网关 `getZoneListCount`。对照假钥 `req sign error`。真签 `ret=0` 出区服在线。只查排队/在线，禁止往队列插人、禁止把人退出排队。实值只进报告

算成：钥是活的，能换成该应用的用户票，或业务查询出该应用下的供给名单，或给该应用绑上 WASM 分包版本，或 booking 下出该应用订单号，或解开**他商户**未公开支付订单持卡人；或假签验签失败、真签过生产闸转到下游身份供应商业务错（证明生产仍认这把完整钥）；或生产 `open_order` 出未支付 `token_id`；或钉钉 `get_suite_token` 出 `suite_access_token`；或生产排队 `getZoneListCount` `ret=0` 出区服在线。

假点：文档是占位符；真假密钥同一句错；钥过期调不通；联调钥只能打测试环境、生产拒；wiki 打码就当 zip/Demo 也打码。密钥实值不进库。单站没中不删短表这行。

### 门户 CMS 写死站点钥（短表有指针）

认：门户/开放平台前端（不是调试文档 zip）写死 门户 CMS 的 `accessKey`+`secretKey`。有 `GET /api/v1/cms/login`，回 JWT，头名常见 `cms-token`。首页可能只是 CMS 欢迎页，钥在另一个门户 JS 里。

打（不登录）：

1. 抄 AK/SK 打 login（实值只进报告）
2. 带票打 `channel/list`、`content/list|detail|search`、`attachment/list`
3. 不要停在官网轮播频道。跟开发者/测试/后台频道，GET `attachments.url`

算成：内部测试报告/未对公开展示频道的稿件正文（xlsx 表字段也算）。

假点：只有公开运营 Banner/客户端下载地址。密钥实值不进库。单站没中不删短表这行。

### 发签 nonce 是私钥（短表有指针）

认：企业 IM/业务 **unlogin** 发签口（`queryAppSignature` / `queryCorpSignature` 一类）。其它业务口请登录，这条不要 Cookie。回包 `nonceStr`/`nonce` 以 `MIIE` 或 `-----BEGIN` 开头，能当 PKCS8 私钥 load。常见前面还有未登录渠道/活码口漏 `corpId`。

打（不登录）：

1. 未登录渠道/活码漏 `corpId` 就抄  
2. POST 发签口带 url + corpId  
3. 把 `nonceStr` 当私钥 load（Python `load_der_private_key` / openssl）。对照：假 corpId 应业务错、没有 PEM  

算成：能 load 成 RSA 私钥。

假点：nonce 只是短随机串；假 corpId 一直业务错。密钥实值不进库。单站没中不删短表这行。

### 未登录发 IM/体验票（短表有指针）

认：未登录 `im/getConfig` 下发 TIM `userSig` 且 `identifier=null`；或云产品体验中心/apaas 发签口按请求里的**已有 userId** 发票（对照游客 `none_auth` 会新开号）；或同一后台其它业务口请登录，发签口只要自定义 trace 头 + 客户端传入的 userId 就发 IM/RTC userSig；或自建 IM 网关发签口只吃 appkey，票里没 userId，接入口 body 的 uId 才是身份；或 JS 写的 v2 inner 发签被 IP 白名单；或官方音视频/IM Web Demo 前端写死发签口和固定 pwd，identifier 跟请求走，空密也给已有用户发票。

打（不登录）：用该 sig 登 `IM 接入域`：`openim/login`、`getmsg`、`friend_get`、`get_joined_group_list`、群资料/消息。体验页再打 login_token 看 `data.phone`。对照闸：其它业务口应请登录；发签口只加 trace 头、userId 换成 interviewer_/candidate_ 一类；拿 authorization/signature 打群历史/进房。匿名 appkey 发票后，access/get 把 uId 换成 interviewer_/admin，看回包 userID。v2 `by_app_name` 回 IP not allowed **别停**，改打 v3 同 path，只要 `appName`。官方 Demo：抄 JS 里的 UserSigService URL 和 pwd，identifier 填已有用户编号；pwd 空串再打一枪。拿 userSig 打 friend_get，对照游客空号。

算成：拉到**他人**会话/群成员/好友，或明文手机。

假点：只能登游客 `null`、空会话、只有自己建的空群；换别人 UserID=70013；`none_auth` 只新开空号；演示号没绑手机不算。单站没中不删短表这行。

### 写死产品号发共享 JWT（短表有指针）

认：AIGC/小工具 H5 或落地页把产品号 / `qbid` 写死在脚本里。发签口（`account/qb` 一类）不登录就给**共享产品号** JWT，票里 name 是产品名不是游客。JS 往往只有 create / GET by id，没有 list。

打（不登录）：

1. 抄页面写死的产品号打发签口  
2. 带着票 POST 同源 `.../task/list`（或 workflow/history 一类 JS 没写的 list）。对照：不带票应未登录；空包 list 仍出 total  
3. 跟 `userImages` / 原图 CDN，确认真下到人脸/证件照  

算成：list total 海量且带**他人**原图/证件照。

假点：票只能建空任务；list total=0 或只有自己刚传的。密钥实值、某次 JWT 不进库。单站没中不删短表这行。

### 官方客服链签发外站（短表有指针）

认：企业客服 H5 签发链；内联有 `getXcxLink`/`get_wx_open_link`。不是通用跳转页。

打（不登录）：POST `queryStr=caUrl=外站&urlType=2`。打开返回的 `客服落地链`。

算成：落地页正式名是官方客服号，`base64Decode` 出的 query 是你填的网址。

假点：只签发本站 `/ca/`；落地页不带 query；必须登录。单站没中不删短表这行。

### 演示号领云钥（短表有指针）

认：云厂商产品 Demo / 体验页 / 控制台代理 / 供应商后台；领 STS、联合身份、建任务只要业务 id 或空 body，不要 Cookie。领 STS 口缺参只报字段校验不是登录闸，不一定有演示号。不是对象存储 STS 通配覆盖（那枪见 `file-upload-test.md`）。

打（不登录）：有演示号抄客户编号再打领钥 / 建任务 / 联合身份。没有演示号也打领钥口：缺参报字段校验别当登录闸。空 body 报缺 `AppId`/`Uin` 也别当没口，带能解析的数字 Uin 就可能发联邦 STS；bucket+file_name 仍打。领钥口可能在独立 demo CDN 的 `/openapi/`（页面 JS 跟过去）。分享域前端 HMAC 过网关后，对照其它口「token 不合法 / Token校验失败」，`/share/token/info` 一类领 STS 口不带分享页 token 仍打。换 bucket 用 PUT/NoSuchBucket 探活桶。钥拿去 GetCallerIdentity 对主账号；有启动、检索一类 Action 再签（余量不够别停，看能不能问出账号或出账单）。Epaas 过 HMAC `SC-SIGN` 后对照名单仍 UserNotLogin，专找 GetUploadURL/FileName 不校验 token（过签≠出数）。

算成：临时钥匙能问出 AccountId/角色名；同一身份下列表出现刚建的任务；或检索出口径出账单/实例/他主体业务字段；或活桶 PUT 200。

假点：钥匙调业务 API 全 Unauthorized；领钥口请登录/401；create 200 但列表没有。没有演示号/客户编号不是假点。单站没中不删短表这行。密钥实值不进库。

### 未登录签发合作方登录链（短表有指针）

认：电子合同 / 供应商门户人打开是登录页，框里只填可枚举合作方数字 id（partnerId / supplierId 一类），没有密码。未登录 `getUrl`（或同类签发登录链）直接回 `partnerId`+`generate`+`code`。旁边有 `setCookies` / 换票口吃这三项下会话。

打（不登录）：

1. 登录页 JS 抄签发口，合作方 id 用页上提示的数字或邻号  
2. 把回包三项 POST 给 setCookies / 换票口，抄 Set-Cookie  
3. 带会话打合同列表 / 支付进件 / 身份口。对照：不带 Cookie 应未登录；不存在的合作方 id 应查空  

算成：身份口登录成功，或能当这个号读未公开合同。

假点：签发口要已登录；code 必须从邮件点开；setCookies 不下会话；只出公开招商页。单站没中不删短表这行。密钥实值、某次 Cookie 不进库。

### 未登录合作方直连配置查询（短表有指针）

认：运营台 / 供应链前端把供应商直连配置查询挂成未登录。body 只有可枚举合作方数字 id（partnerId 一类），不要 Cookie。回包 `partnerInfos`（或同类）里带 clientId+clientSecret。

打（不登录）：

1. 运营台 JS 抄查询口（getV2 / tech/partner 一类）
2. partnerId 用邻号。对照：未配置的 id 应回查空/未配置，不是登录闸
3. 算出是完整 clientSecret，不是空成功码

算成：回包里是完整 clientId+clientSecret，能当这把直连钥用。

假点：接口已下线；clientSecret 空或占位；必须登录；只出公司名没有钥。单站没中不删短表这行。密钥实值不进库。

### 未登录签发回跳外域（短表有指针）

认：未登录签发 SSO / 回跳；callback 只判断字符串里有没有官方 host，或不校验、任意外域也能签。

打（不登录）：callback/redirect 填外域：夹官方 host（query/子域/userinfo）和**不夹**都试。回包有票/签再交给自家 SSO。通行证页看会不会 `location.replace(回跳+"?"+token名+"="+session)`。对照：不含官方字应被改空或拦。必须真机登录才出票且前端不会把 token 拼进回跳 → 半条，停在签单，不算打穿。

算成：SSO 成功且回跳仍是外域；或登完通行证出现在外域 query。

假点：callback 被改空；SSO 缺回调参数。单站没中不删短表这行。

### 缺参字段改头换票（短表有指针）

认：未登录业务口 JSON 报「缺少 xxx」；query/body 带了仍报缺少。或 Spring 400 HTML/`message` 写 `Required String parameter 'os' is not present` 一类，点名的是 **Cookie 名** 不是 query。

打：把这个字段放到 **HTTP 头**再打 SSO/换票/login。头没吃别停，改打 Cookie（设备 `uuid`/`os`/`platform` 一类自己编）。未登录写口（绑店/改状态）同样试，不要只打换票。对照：只放 query 应仍报缺少。

算成：出别人的登录票/姓名；或写上他人门店/对象。

假点：query 有该字段仍报缺少（头和 Cookie 都没吃）不算过；只出自己的票。单站没中不删短表这行。

### SSO 壳后面的账密登录口（短表有指针）

认：管理后台人打开只跳 SSO / 统一认证，页面没有账密框；后端仍暴露账密登录 API。别把 SSO 壳当成整摊没登录口。常见后台骨架 `/admin-api/system/auth/login` 是常见皮，没有这名仍打。

打（不登录）：

1. POST `/admin-api/system/auth/login`，body `{"username":"admin","password":"123456"}`（不要去磨 SSO 验证码）
2. 把 `data.accessToken` 放到 `Authorization: Bearer` 打 `/admin-api/system/tenant/page` 或 `/system/user/page`
3. 对照：错密应失败；默认口出 `userId=1` 一类平台票

算成：进了平台管理员号，且租户/用户列表出他人手机/姓名。

假点：登录口 404 或默认口已改；票只能进空租户没有联系人。密钥实值、某次 Token 不进库。单站没中不删短表这行。

### 刷新票空包发管理员票（短表有指针）

认：JSON 网关有刷新票口（`/api/auth/refresh` 一类）。不登录、空包 `{}` 就发票，票里身份是 `admin`（不是游客）。管理后台和前台走同一套云开发/网关。

打（不登录）：POST 刷新口；把 `data.token` 放到 `Authorization: Bearer` 打 `/api/admin/me/permissions` 和申请/用户名单。对照：不带这张票应未登录。

算成：me 是超级管理员（权限 `*`），或名单出现**他人**手机/姓名。

假点：只出游客/过期票；refresh 必须带旧 refresh token；me 仍是自己。密钥实值不进库。单站没中不删短表这行。

### 空 openId 进已有号（短表有指针）

认：小程序 / H5 的 GET 登录口吃 `openId`（`loginByOpenId` 一类）。缺参报缺字段，假 openId 登录失败，空串仍 200 出**已有商家号**和手机，不是游客空号。

打（不登录）：

1. 缺参一枪，确认这是登录口  
2. 假值一枪，应失败  
3. `openId=` 空串再打；GET query 没吃再试 POST JSON `{"openId":""}`  
4. 对照：空串出的店名/登录手机，和假值失败、缺参报缺，不是同一套游客号  

算成：进已有商家号且出手机（能当这个号用）。

假点：空串只出游客空号。密钥实值、某次 Cookie 不进库。单站没中不删短表这行。

