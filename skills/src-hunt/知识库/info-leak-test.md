> 写不写只认 `rules/vuln-report-format.md`。本篇测：版本/框架/health/无账密壳/指纹 → 继续挖完整账密、密钥、跨主体业务数据。抄到账密/云密钥/token：须假值对照，认钥枪带出身份或列表，再打不影响线上的只读例才交；手机号加解密钥不写。
> 结构：本篇较短，可整篇开。中间件端口见了再打（§五），不是每站先扫端口。新增 source map/302 body/APM/跨环境/actuator/框架 debug 来自 class01/03/04 整理，来源方实测标转述。

# 信息泄露测试手册

## 0. 先判：什么算信息泄露（收录闸）

信息泄露是**链的起点**，不是终点。版本/框架/health/API 文档/GraphQL introspection 单独不交，先看它能不能落到：

| 类型 | 算成 | 证明 |
|---|---|---|
| 凭据 | 云 AK/SK、PAT、DB/SMTP 密码、JWT 签名钥、API key、OAuth client secret | 假值对照 + 一次只读身份/列表；能当这个主体用 |
| 身份证信息 | 身份证号/照片、姓名+身份证号 | 匿名未授权读；过校验位、对得上人 |
| 跨主体业务数据 | 他人/他租户非公开订单、客户、工单、文件 | 对象归属明确；ID 可批量/可枚举或从其他接口批量拿 |
| 源码/配置含活钥 | `.git`/备份/`.env`/source map 里有可用凭据 | 还原源码/配置 + 钥验证 |
| 内网坐标 | 内网 IP、服务名、K8s namespace/pod | 只作链/资产坐标，不单独当高危 |

**不算：** 版本号、框架指纹、`/health`、Swagger/OpenAPI、GraphQL schema、公开配置、公开桶、自己的数据、占位/过期钥、泛化错误页、内网 IP 单出。  
**凭据验证闸：** 云钥一次 `GetCallerIdentity`/只读列表；GitHub PAT `/user` 对照；DB 只读 `SELECT 1`/version；JWT 只签测试 token。**不 dump、不写、不横向、不批量导出；密钥实值只进正式报告，不进本篇。**

## 一、常见泄露点

### 1.1 接口响应字段过多

```bash
# 测试登录/用户信息接口是否返回敏感字段
curl "https://target.com/api/user/info" \
  -H "Authorization: Bearer $TOKEN" | python3 -m json.tool

# 关注字段:
# password, passwordHash, salt
# idCard, bankCard, realName
# phone (未脱敏), email
# secretKey, apiKey, token
# internal fields: is_admin, role, balance_internal
```

### 1.2 错误信息泄露

```bash
# 发送畸形请求触发错误
curl "https://target.com/api/user?id='"
curl "https://target.com/api/user?id[]=1"

# 关注响应中:
# 数据库报错（SQL语句暴露）
# Stack trace（代码路径暴露）
# 内网 IP 地址
# 框架/版本信息
```

### 1.3 参数被后端忽略，但接口仍返回全量数据【来源方实战】

**形态**：接口声明了范围参数（`productId`/`tenantId`/`shopId`/`orgId`），但后端**根本没用它**——任意值（甚至非法值、注入载荷）都返回同一份数据，且数据里的归属字段与所传值不一致。

**三步：**
1. 传两个**差异极大**的值（如 `productId=21765` 与 `99999`），比对响应体 → 逐字节相同 = 参数被忽略。  
2. 传**非法值/符号**（`21765'`、`21765+0`）→ 仍返回同一份数据（而非 400/报错），进一步确认参数未参与查询。  
3. **交叉核对归属字段**：返回数据里的 `productCode`/`tenantId` 与所传值对比（来源方实测：传 `productId=21765`，返回 `productCode` 恒为 `00000003`）→ 证明返回的是全局/租户级全集，不是该 ID 的数据。

**算成**：接口语义承诺“只给这个 ID 的数据”，实际给全集；含其他租户/主体非公开数据。  
**假点**：接口本就返回全局配置（前端按 `productCode` 自己过滤）→ 功能实现问题，不单独报，除非含其他主体非公开数据。

---

## 二、文件/目录泄露

### 2.1 常见敏感路径

```bash
# 开发遗留文件
/.git/config
/.git/HEAD
/.svn/entries
/.DS_Store
/.env
/.env.local
/.env.production
/config.php
/config.yml
/application.properties
/application.yml
/web.config

# 备份文件
/index.php.bak
/index.php~
/backup.zip
/backup.tar.gz
/www.zip
/site.tar.gz
/db.sql
/database.sql

# API 文档（可能泄露接口列表）
/swagger-ui.html
/api-docs
/v2/api-docs
/swagger.json
/openapi.json
/doc.html
/redoc

# 监控/运维端点
/actuator
/actuator/env
/actuator/mappings
/actuator/beans
/metrics
/health
/info
```

### 2.2 自动扫描

```bash
# ffuf 批量检测
ffuf -u "https://target.com/FUZZ" \
  -w sensitive_paths.txt \
  -mc 200,301,302,403 \
  -t 30 -o leaks.json -of json

# 从 ffuf 结果过滤 403（可能有内容但被拦截，值得深入）
cat leaks.json | python3 -c "
import json, sys
data = json.load(sys.stdin)
for r in data['results']:
    print(f\"{r['status']} {r['url']} ({r['length']} bytes)\")
"
```

### 2.3 源码 / 备份 / 目录 listing：怎么证明

| 入口 | 打 | 算成 | 假点 |
|---|---|---|---|
| `.git` | `/.git/HEAD`、`config`、`index`、`logs/HEAD`；git-dumper/GitHack 还原 | 源码树 + 配置里有活凭据（DB/云/CI） | 只 HEAD 200；还原空；只有公开源码 |
| `.svn` | `/.svn/entries`（≤1.6）、`/.svn/wc.db`（1.7+）、`/.svn/pristine/`；svn-extractor | 源码/配置/凭据 | 只 entries 200；空库 |
| 备份 | `www.zip`/`wwwroot.zip`/`{domain}.zip`/`backup.sql`/`db.sql`/`config.php.bak`/`.env.bak` | 配置/DB dump 里有活凭据 | 200 soft-404；旧备份无钥；样例数据 |
| 目录 listing | `Index of /`、autoindex；列目录 | 备份/日志/配置/源码可下 | 公开静态；WAF 页 |
| 日志 | `debug.log`/`error.log`/`laravel.log`/`ctp.log`/`catalina.out` | token/密码/内网路径 | 脱敏/空/公开访问日志 |
| 探针 | `phpinfo.php`/`info.php`/`test.jsp`/`server-status`/`jolokia/list` | 版本/配置/凭据 | 只版本；无敏感值 |

> 证明：下 1 个文件、grep 活钥/连接串，做假值对照 + 一次只读身份/列表；**不批量下载、不 dump 全库、不把真实用户数据带出**。源码/配置本身没有活钥 → 只作资产线索，不单独当高危。

---

## 三、JS 文件信息泄露

```bash
# 从 JS 文件中提取敏感信息
# 下载所有 JS 后搜索:
grep -rE "(apiKey|api_key|secret|password|token|ak|sk)\s*[=:]\s*['\"][^'\"]{8,}" *.js

# AK/SK 泄露（云服务凭证）
grep -E "AKID[A-Za-z0-9]{16,}" *.js       # 云厂商 AK 前缀
grep -E "LTAI[A-Za-z0-9]{16,}" *.js       # 云厂商 AK 前缀
grep -E "AKIA[A-Za-z0-9]{16,}" *.js       # AWS
grep -E "[a-zA-Z0-9+/]{40}=" *.js         # 疑似 Base64 密钥

# GitHub PAT（文档/社区站常把贡献者插件的钥打进 bundle）
grep -oE "ghp_[A-Za-z0-9]{20,}" *.js
grep -oE "github_pat_[A-Za-z0-9_]{20,}" *.js

```

### 3.1 文档站 GitHub PAT

开源文档/社区前端为拉 GitHub org、贡献者、star 把头，常把 `ghp_` / `github_pat_` 打进打包 JS。

不登录从 JS 抄出来：

```bash
curl -s "https://api.github.com/user" -H "Authorization: token $PAT"
# 对照：不带头应 401
curl -s "https://api.github.com/user/repos?affiliation=owner&per_page=5" -H "Authorization: token $PAT"
```

算成：me 是真人 login/姓名，且对该号仓 `permissions.admin=true`（能当这个 GitHub 号用）。官方 org 仓只有 pull 也要把个人仓 admin 写进危害。

假点：钥已吊销；`/user` 401；只是 GitHub App 安装令牌读公开 org。密钥实值只进正式报告，不进本篇。

### viewer JS XOR 藏对象存储永久钥（短表有指针）

认：落地页/viewer JS 有 `usePrivateCode`（或同类函数名），`COS_TOKEN` 的 SECRET_ID/SECRET_KEY 不是明文 AKID。编码：前 16 个字符当循环 XOR 钥匙，后面一段 hex 解开才是永久 AK/SK。只 grep `AKID` 会当没钥。

打（不登录）：解开后签 `云 STS 接口` **GetCallerIdentity**，再 `云 CAM 接口` **GetUserAppId**。ListBuckets 403 别停。

算成：问出 AccountId/Uin/AppId。长期钥，不是几分钟过期的临时票。

假点：解开调云 API AuthFailure；`exampleValue` 解成 `hello_world` 占位。密钥实值只进正式报告，不进本篇。单站没中不删短表这行。

### 管理台 JS 写死 CI 仓钥（短表有指针）

认：管理台前端 JS 写死 CI 的 `pipelineId` + base64 `auth`，且有未登录 trigger 口。

打（不登录）：抄 auth 调 `Git 托管开放接口` open-api `DescribeMyDepots`；本站 trigger 只作对照。

算成：列出他团队私有仓库名/HttpsUrl/ProjectId，或钥 scope 含 `depot_read` 且开放接口认钥。

假点：钥过期；仓是公开的；只有 trigger 回产品下线、没有证明钥还能列出私仓。密钥实值只进正式报告，不进本篇。单站没中不删短表这行。

### 文档 chunk 里的真实证件样例（短表有指针）

认：开放平台文档中心；页面文档/分类口 401；入口 script 有 DocPage 动态 `import()` 的 `technical-document`（或同类文档 chunk）。不是「调试文档写死 AppSecret」那一行。

打（不登录）：文档 API 401 别停。跟首页 script → DocPage `import()` → 文档 chunk。抠样例请求/响应报文里的身份证、手机、姓名。过校验位才往下。

算成：过校验位的身份证 + 姓名/手机，对得上人。

假点：张三/110101 占位；校验位不对的编造号；空 `appliIdNo` 模板；只有公开产品说明书没有样例报文。单站没中不删短表这行。证件实值只进正式报告。

### 匿名领签包里的连接配置（短表有指针）

认：企业软件中心人打开是登录页；另有领对象存储带签口不要 Cookie；或同站 `/download/`+软件文件名不要 Cookie；压缩包里是 Navicat `ncx`（连接名、Host、账号、`SavePassword` 密文）。首页 302 去登录墙时，**302 响应体里内联的领签函数也算入口**，别只看落地登录页。

打（不登录）：领签口把带签 URL 拿出来，Range GET 真 zip。**领签没有/要登录别停**：302 体或首页软件列表里的文件名，同站 `GET /download/{文件名}` 直下（乱填文件名常 302 回首页，对上名字才 200）。解出 `*.ncx`。Password 用 Navicat 12 固定钥匙 `libcckeylibcckey`、IV `libcciv libcciv` 做 AES-128-CBC，去掉 PKCS7。

算成：内网库 Host+账号+明文密。密钥实值只进正式报告。

假点：包里只有公开客户端没有连接配置；密文解不开。单站没中不删短表这行。

### 分布式文件 master 未授权用户钥（短表有指针）

认：公网 HTTP `/version` 出 `"Model":"master"`（分布式文件集群）。管理口不要登录。

打（不登录）：

1. `GET /user/list` 拿 `access_key`+`secret_key`
2. 对照：假 16 位 ak 打 `GET /user/akInfo?ak=` 应 `access key not exists`；真 ak 问出 `user_id`/user_type
3. `GET /admin/getVol?name=` 看他用户业务卷（Owner / InodeCount）

算成：完整 AK/SK 且真钥问出身份/他用户业务卷。

假点：只出版本/集群名没有钥；list 空；真假钥同一句；只有自己的空测试卷。密钥实值只进正式报告，不进本篇。单站没中不删短表这行。

```bash
# 内网地址泄露
grep -oE "192\.168\.[0-9]{1,3}\.[0-9]{1,3}" *.js
grep -oE "10\.[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}" *.js
grep -oE "172\.(1[6-9]|2[0-9]|3[01])\.[0-9]{1,3}\.[0-9]{1,3}" *.js
```

### 3.2 Source Map / 前端源码 / 隐藏路由

**找 map：** JS 末尾 `//# sourceMappingURL=app.xxxx.js.map`、`.map` 文件、`sourcesContent`；构建产物 `/_next/static/`、`/static/js/`、`/assets/`。  
**还原：** 下载 map，从 `sourcesContent` 取源码；grep `baseURL`、`/api/`、`/admin/`、`/internal/`、`/export/`、`router.push`、`path:`、`component:`、`meta.role`、`permission`。  
**Vue/React/Next/Nuxt：** Vue router 的 `path`/`component`/`meta`；Next `__NEXT_DATA__`、`_buildManifest.js`；Nuxt `__NUXT__`。  
**证明：** 还原出隐藏路由/接口后，**回真实 API 验证**（无会话/低权账号能不能调）；只打开页面/只看到菜单不算越权。

假点：map 404/空；只有 node_modules/公开库；隐藏路由只前端守卫、后端全拦；源码里没有活钥/敏感配置 → 只作资产线索。

### 3.3 前端配置 / 现代 SaaS Key

| 位置 | 可能内容 | 怎么判 |
|---|---|---|
| `/config.js` `/env.js` `/settings.json` `/api/config` | API baseURL、环境名、开关、内部 host | 配置含内网/调试开关 → 坐标；无凭据不单独报 |
| `window.__INITIAL_STATE__` / `__NEXT_DATA__` / `__NUXT__` | 用户、租户、菜单、权限、token | 含他人/跨租户数据 → 数据面；含 token → 认钥闸 |
| Firebase config | apiKey（公开）、projectId、authDomain | apiKey 本身不算；测 Firestore/Storage 规则是否匿名可读 |
| Supabase | URL + anon key（公开） | anon key 不算；测 RLS/Storage 是否匿名可读 |
| Mapbox / Stripe publishable | 公开 token/key | 公开设计，不算泄露 |
| Algolia | search-only key（公开）/ admin key（敏感） | admin key 能写/列全量才算 |
| Sentry DSN | 公开上报端点 | 一般不算；能读 issue/项目敏感数据再算 |
| OAuth / 支付 | client_secret、`sk_live_`、私钥 | 假值对照 + 一次只读身份/列表 |

**扩展 grep：** `-----BEGIN (RSA |EC |OPENSSH )?PRIVATE KEY-----`、`mongodb://`、`mysql://`、`postgres://`、`redis://`、`jdbc:`、`smtp://`、`sk_live_`、`glpat-`、`xox[baprs]-`、`AIza`、`eyJ`（JWT）。  
**判钥：** 前缀/上下文只是线索；必须假值对照 + 真钥一次只读；占位/过期/公开设计 key 不算。密钥实值只进正式报告，不进本篇。

---

## 四、特殊接口泄露

### 4.1 分页接口越界

```bash
# 大页码获取全量数据
?page=99999&pageSize=1000
?offset=0&limit=99999

# 导出接口未限制数量
/api/export/users?format=csv
/api/export/orders?startTime=2020-01-01&endTime=2026-01-01
```

### 4.2 搜索接口通配符

```bash
# 模糊搜索获取全量数据
?keyword=%         # URL 编码的 %，SQL LIKE 通配符
?keyword=*
?keyword=.         # 部分系统
?q=               # 空搜索返回所有
```

### 4.3 GraphQL 自省

```bash
# GraphQL 接口泄露 schema
curl -X POST "https://target.com/graphql" \
  -H "Content-Type: application/json" \
  -d '{"query": "{ __schema { types { name fields { name } } } }"}'

# 如果返回完整 schema → 可能泄露未公开的接口和字段
```

---

## 五、中间件端口见了怎么打

> **见了才打。** 不是每站先 nmap 全端口。FOFA/进站/响应头已经露出这些端口或控制台，再按表走。打穿了按 `vuln-report-format` 落盘；health/版本壳继续跟账密，不要停在 PONG。

| 见什么 | 打哪 | 出什么算成 | 假点 / 转哪 |
|--------|------|------------|-------------|
| `:6379` Redis，无密码 `PING`→`PONG` | 只读 `INFO`/`PING`/`CONFIG GET`；**不写** webshell/crontab/authorized_keys。SSRF 走到这口用 `gopher://` 只读 `PING/INFO`，见 `ssrf-test.md` | 读到业务库/INFO 证明；不写 | 有 `requirepass`；`CONFIG` 被 rename；只能 `PING` |
| `:873` rsync 匿名 `rsync host::` 列出模块 | 列模块/下 1 个样本；**不写** cron | 拉到密钥/业务数据样本 | 空模块；只读且全是公开静态 |
| `:9000` PHP-FPM/FastCGI 直接暴露 | FastCGI 包打已有 `.php`（`PHP_VALUE=auto_prepend_file=php://input`），只执行无害 marker（如 `echo FPM_OK`）；**不写 webshell** | 指定 PHP 执行 marker | 只 Unix socket、外网 9000 不是 FPM |
| `:8009` AJP | Ghostcat 读 `/WEB-INF/web.xml`。见 `path-traversal-lfi-test.md` §21 | 读到 web.xml / class | `secretRequired`；端口不是 AJP |
| `:8088` Hadoop YARN UI | `POST /ws/v1/cluster/apps/new-application` 再提交只含无害 `echo/id` 的 app；证明即停 | 集群跑无害命令 | 只要 UI 登录墙；提交 401 |
| `:2375` Docker API | `GET /v1.24/containers/json`；只读 `version`/`containers`；**不 create、不挂 `/:/host`** | 列出容器/只读信息 | TLS 2376 无客户端证；只 version |
| `/h2-console` | 只读连接/`SELECT 1`；**不 CREATE ALIAS/JNDI** | 只读连接证明 | 只本机能开 |

公网直接打和 SSRF 打内网是同一套 sink，差别只是入口。没这些端口不要为了本表去扫。

## 六、302 body / APM / 跨环境 / 响应头 / actuator

### 6.1 302 + body 必须抓 body

未登录请求返回 302/301（跳登录页），不要直接当“被拦”放掉。`curl` 不加 `-L` 也要保存响应体，再和正常态/数据面比对。

**算成：** 302 body 里是完整业务数据（列表/榜单/JSON）→ 未授权数据面成立；只看状态码会漏整个面。  
**假点：** body 空（`Content-Length: 0`）或只有跳转提示。

### 6.2 APM/埋点外发完整 URL（含敏感参数）

认：页面加载即有埋点/APM 上报（`spider-tracker`、`/api/data`、`/fe/faas/proxy` 类），URL 带 `ticket`/`code`/`share_id`/`chatId`。

打：构造 `?ticket=SENTINEL&code=SENTINEL` 打开页面 → 抓**全部外发请求体** grep 哨兵；记录接收域备案主体。

**算成：** 哨兵原样出现在上报 body（票据/OAuth 码机制性外发）；接收域备案主体与主站不一致 = 升级点。  
**假点：** 只上报脱敏/截断 URL；上报域即主站且不含敏感参数。

### 6.3 跨环境配置取差判“生产无防护”

认：认证/安全策略由配置接口统一下发（`UapConfig` 类），字段含 `loginErrorImageVerifyCode`/`doubleFactorLogin`/`pwdErrorCount`/锁定时长。

打：同一配置接口在 **test / 生产 / 关联域** 各取一次，字段逐项对比（同接口同字段取差，不是猜）。

**算成：** 某环境 `loginErrorImageVerifyCode=false` + `doubleFactorLogin=false` → “无验证码/无 2FA”的无限速爆破面。  
**假点：** 各环境配置一致（都开防护）；字段不在目标环境配置内。

### 6.4 响应头 + actuator 泄内网坐标

认：响应头出现 `pfinder`、`backendIP`、`soa20-service-hostip`/`x-service-hostip`、`x-cat-root-url`、`X-Application-Context: app:port`、`havana_s_*`；或 `/actuator/health` 可读。

打：`pfinder` 直接 base64 解 → `<内网IP>|<服务名>|JDOS|<集群>|<env>`；`/actuator/health` 需 `show-details: always` → 读 `namespace/podName/nodeName/hostIp/serviceAccount`；每次响应头存一份。

**算成：** 出内网 IP/服务名/集群环境，或 K8s 命名空间/工作负载名（为后续横向定位提供坐标）。  
**假点：** 头是脱敏/占位值；actuator 401/404 或只回 `{"status":"UP"}` 无 components。

### 6.5 版本/调试头

看 `Server`、`X-Powered-By`、`X-AspNet-Version`、`X-Backend-Server`、`Via`、`X-Cache`、`X-Runtime`、`Server-Timing`；`X-Debug-Token` + `X-Debug-Token-Link` 指向 Symfony profiler（`/_profiler/{token}` 或 `app_dev.php/_profiler/{token}`），可能出 SQL/env/配置。

**算成：** profiler 出敏感配置/SQL/环境；版本头只作指纹，不单独报。  
**假点：** 只版本；profiler 404/登录墙。

### 6.6 Actuator / 管理面路径

`/actuator`、`/actuator/env`、`/actuator/configprops`、`/actuator/mappings`、`/actuator/beans`、`/actuator/threaddump`、`/actuator/httptrace`、`/actuator/heapdump`；`/druid/index.html`、`/druid/websession.html`、`/nacos/`、`/eureka/`、`/consul/`、`/jolokia/list`、`/h2-console`、`/swagger-ui.html`、`/v2/api-docs`、`/v3/api-docs`。

**算成：** `env`/`configprops`/`mappings` 出未公开端点/配置；管理面只读证明。  
**红线：** `heapdump` **不要下载**（体积大、含 PII/凭据）；只看 HEAD/大小。管理面不改配置、不提交任务。

## 七、框架 debug 页（触发 500 看回包）

| 栈 | 入口/触发 | 可能泄露 | 假点 |
|---|---|---|---|
| Django | `DEBUG=True`；畸形参数触发 500 | settings/SQL/secret key/路径 | 自定义 500 |
| Laravel | `APP_DEBUG=true`；Ignition；`_ignition/health-check`；`storage/logs` | env/SQL/路径 | debug 关 |
| Spring Boot | Whitelabel；`server.error.include-stacktrace=always`；actuator | stack/beans/env | 通用错误 |
| ASP.NET | `trace.axd`/`elmah.axd`/customErrors off | 请求头/会话/异常/SQL | 404/关 |
| PHP | `display_errors=On`；`phpinfo.php`；Whoops | 路径/配置/密钥 | off |
| Node/Express | `NODE_ENV=development`；stack | 路径/依赖/环境 | 生产模式 |
| Symfony | `_profiler`/`app_dev.php`/`X-Debug-Token` | SQL/env/配置 | 404/登录 |

> 证明：回包有堆栈/路径/SQL/环境/密钥，不是只版本；只取一屏样本，不 dump。

## 八、证据 / 假点 / 红线

| 算成 | 不算 |
|---|---|
| 活凭据 + 一次只读身份/列表 | 版本/指纹/health/API 文档/introspection |
| 身份证信息/跨主体数据 | 普通 PII、自己的数据、公开数据 |
| 源码/配置含活钥 | source map 只有公开库/路径 |
| 内网坐标能接下一步 | 内网 IP 单出 |
| 302 body 完整数据 | 空 body/跳转提示 |
| profiler/actuator 出敏感配置 | 只 health UP/401/404 |

**红线：** 只取 1 条样本；不 dump、不批量下载、不写、不横向；密钥实值只进正式报告，不进本篇；报告后提醒轮换；不批量带出真实用户 PII，报告按 format 最小化。  
**报告：** 只认 `vuln-report-format`；信息泄露必须落到凭据/身份证/跨主体数据/源码含钥/可接下一步的坐标；不交空报告。
