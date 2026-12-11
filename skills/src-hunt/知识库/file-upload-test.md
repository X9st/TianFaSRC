> 写不写只认 `rules/vuln-report-format.md`。本篇是测法：别停在能传能下，跟可执行/路径/SSRF/跨用户业务对象。
> 短表指针用标题搜。PHP 马 / GIFAR / ImageTragick / 英文附件已砍；没对象存储不要空打跨桶。

# 文件上传漏洞测试手册

## 测试流程（开场）

找上传点（头像/附件/导入/富文本）→ 先传正常文件看路径、是否重命名、落 CDN/OSS 还是本机、能不能直接打开。别停在能传能下：跟覆盖他人对象、带签读、可执行/路径/SSRF。后缀/Content-Type/解析绕过现场按栈自己变。

## 先过证据门（四段信任边界）

| 阶段 | 问什么 | 算成 |
|---|---|---|
| **Accept** | 校验后缀 / MIME / magic / 重命名 / 客户端？ | 绕过校验只算“传上去了”，不是洞 |
| **Store** | 路径可预测/可控？能覆盖他人/跨租户？ | 覆盖他人对象、跨租户读/写 |
| **Process** | 缩略图/转码/解压/文档转换/XML/SVG/PDF/AV？ | RCE / SSRF / XXE / CMDi / zip slip |
| **Serve** | 直链/CDN/带签/内联/附件？ | 存储 XSS、跨租户读、私有文件公开 |

**上传成功 ≠ 洞。** 必须接一个：可解析执行（无害 marker）、覆盖他人对象、跨租户读、SSRF/XXE/CMDi、存储 XSS、业务逻辑（配额/审批）。  
**红线：** 只传无害 marker（`UPLOAD_OK`），1-3 个文件，传完即删；不传真实 webshell、不留后门、不做提权/横向、不覆盖官方运营文件、不批量上传。marker 示例：PHP `<?php echo "UPLOAD_OK"; ?>`、JSP `<% out.println("UPLOAD_OK"); %>`、ASPX `<% Response.Write("UPLOAD_OK"); %>`。

## 上传面 / 验证绕过

| 上传面 | 常见路径/特征 |
|---|---|
| 头像/封面 | `/upload/avatar/`、`/member/uploadfile/` |
| 附件/文档 | `/uploads/`、`/attachment/`、预览/下载口 |
| 富文本/编辑器 | FCKeditor `/fckeditor/`、CKEditor `/ckeditor/`、UEditor `/ueditor/`、KindEditor `/kindeditor/`、eWebEditor `/ewebeditor/` |
| 导入/转换 | `/import/`、`/excelUpload/`、PDF/截图/文档转换 |
| 后台/运营 | `/admin/upload/`、`/system/upload/`、素材库 |

**验证矩阵：**

| 校验方式 | 先试 |
|---|---|
| 扩展名黑名单 | 大小写、双写、冷门可解析后缀、尾点/空格、`;`、`%00`、`::$DATA` |
| 白名单 | 解析漏洞（`.php.jpg`/`.asp;.jpg`/`.jpg/.php`）、`.htaccess`/`.user.ini`/`web.config`、大小写/尾点 |
| 仅 Content-Type | multipart 里的 `Content-Type` 改 `image/jpeg`/`image/png`；与后缀解耦 |
| 仅 magic bytes | 合法文件头 + 危险尾内容；SVG/HTML/EXIF；二次渲染后仍保留的字段 |
| 客户端 JS | 禁 JS/直接发包；服务端回包 `allowedTypes` 可改时，改成含脚本后缀再传 |
| 重命名/转码 | 看重命名后是否仍可解析；转码后 payload 是否还在；缩略图/预览口 |
| 归档/导入 | zip 内路径、嵌套压缩、XML 成员、解压目录 |

**扩展名快表（只做绕过识别，不传 webshell）：**

| 技巧 | PHP | ASP/X | JSP |
|---|---|---|---|
| 大小写/双写 | `.Php` `.pphphp` | `.Asp` `.asaspp` | `.Jsp` `.jsjspp` |
| 冷门后缀 | `.php3` `.php5` `.phtml` `.phar` `.pht` | `.asa` `.cer` `.cdx` `.aspx` | `.jspx` `.jspa` `.jspi` `.jsw` |
| 尾点/空格 | `.php.` `.php ` | `.asp.` `.asp ` | `.jsp.` |
| 截断 | `.php%00.jpg` | `.asp;.jpg`（IIS6） `.asp::$DATA` | `.jsp%00.jpg` |

**解析链（按栈）：**
- IIS6：`/shell.asp/1.jpg`、`shell.asp;.jpg`；IIS7 `shell.jpg/.php`（fix_pathinfo）。
- Apache：多后缀从右向左（`shell.php.xxx`）、`.htaccess` `AddType`、CVE-2017-15715 文件名尾 `\n`。
- Nginx + PHP-FPM：`cgi.fix_pathinfo=1` → `/uploads/x.jpg/anything.php`；CVE-2013-4547 空字节。
- Tomcat：CVE-2017-12615 `PUT /shell.jsp/`；WebLogic CVE-2018-2894 测试页 keystore。
- 配置覆盖：`.htaccess`/`.user.ini`/`web.config` **只在授权测试目录、可回滚时试，传后立即删；不要改生产解析配置**。

> 证明解析：传 marker 后访问返回 `UPLOAD_OK`；只 200/能下载不算。图片马/GIFAR/ImageTragick 的完整利用链已砍，不在此展开；现场按栈选最小 marker。

## 存储 / 检索 / 授权

| 试法 | 算成 |
|---|---|
| 路径可预测：`/uploads/{userId}/...`、`/files/{org}/...`、`/tmp/{uuid}/{name}` | 换 userId/org/uuid 读到他人文件；重名覆盖他人对象 |
| 文件名/元数据回显进列表、审核台、日志、导出、PDF | 存储 XSS / CSV 公式 / 日志注入；按最终 sink 判 |
| 文件 ID / 下载 / 替换 / 删除口只带 id | 换 id 读/覆盖/删他人文件；IDOR 规则见 `idor-test.md` |
| 私有文件直链/CDN/隔离区路径 | 未登录或换租户直接打开；对照登录态 |
| 配额/套餐/审批 | 上传页限制但 API/导入口不限；直接打最终存储口跳过审批 |

> 上传业务对象上的越权/逻辑与 `idor-test.md`、`logic-test.md` 同硬；文件通道通了转业务，不要停在能传能下。

## 处理链

| 处理器 | 风险/转哪 |
|---|---|
| 图片缩略图/转码 | 解析器漏洞、ImageMagick/库、EXIF 回显 → XSS/CMDi/RCE |
| 视频/音频转码 | FFmpeg 协议/解析 → SSRF/CMDi |
| 压缩包解压 | zip slip、符号链接、覆盖、解压炸弹 → `path-traversal-lfi-test.md` |
| 文档导入/预览 | OOXML/XML → XXE；CSV → 公式；宏/外部引用 → `xxe-test.md` |
| XML/SVG | XXE/SSRF/本地文件读 → `xxe-test.md` / `ssrf-test.md` |
| HTML→PDF/截图 | SSRF、脚本执行、本地文件引用 → `ssrf-test.md` |
| AV/DLP 扫描 | 嵌套压缩、隐藏内容、删除时间窗 → 竞态 |

**压缩包：** Zip Slip（成员名 `../../test/UPLOAD_OK.txt`）、符号链接、tar/7z/cpio、WAR/JAR；只写测试路径、只放 marker、传完删；不写 webshell。  
**判定：** 处理器真的碰到文件 + 与上传校验行为不同 + 产生读/执行/覆盖/SSRF → 才算。

## 竞态 / 临时文件（低并发）

- 上传→临时目录→校验→删除：在校验/删除窗口访问临时文件；用 marker，不传 webshell。
- `.htaccess`/`.user.ini` 短窗口：先传合法图片，再抢解析；只在测试目录、可回滚。
- 分块/慢速上传延长窗口：低并发、单文件、不压测；见 `race-condition-test.md`。
- 上传后立刻下载/预览：看是否绕过审核/隔离区；只读 marker。

## 通用假点

- 只传到自己前缀/自己账号；只能下自己刚传的；只 200/能下载。
- 处理器没触发（只存不转码/不解析）；文件名回显但已转义；WAF 拦截。
- 覆盖的是自己的测试对象；公开静态本来就能读；只拿到公开说明书/Banner。
- 上传成功但没有路径/访问方式（路径发现失败，不等于 RCE）。

## 对象存储 / 云直传（具体 pattern）

> 先看签了什么：`Policy` 里的 `starts-with $key` / `eq $key` / `content-length-range` / `x-amz-acl` / `Content-Type` / `bucket` / `tenantId` / `host`。  
> 前缀空/可通配 → 任意 key；CT 没签 → 可改 HTML；host 没签 → 跨桶；tenant 没签 → 跨租户；`Action=*` → 整桶。下面各节按这个顺序打。

### STS / 对象 key 通配覆盖（短表有指针）

认：对象存储（BOS/OSS/S3/TOS 一类）上传先申请 STS/预签名；对象 key 常是文件 md5；桶名按日期或批次递增。或 assumerole 一类领钥匙口，请求里的 `filename` / `Action` 会被拿去拼 Policy。下面 xluser / AES / `1.jpg` 是常见皮，**没有这字仍打通配**。

打：

1. 申请凭证的 `identifier` / `key` / `object` / `prefix` / `filename` **长度不校验**时，试 `*`、`**`，再试**置空**和 `/`（有的实现空前缀 = 整桶）  
2. 一个 `*` 可能落到空桶；**两个以上**可能命中当前业务桶，凭证 `key` 变成通配当前桶  
3. path / `actionName` / 拼进 Policy 的路径参试 `../../../`、`../../../&/../../`，看签出来的范围是不是扩到根  
4. 别人文件的对象 key 往往是 md5：打开文档页，在 JS/接口里搜 `md5sum` / `md5`，不用下载、不用付费  
5. 用刚领到的 STS，把上传 path 设成对方那个 md5，覆盖对象  
6. assumerole 另打一枪：`filename=*-*`（或 `*`）、`Action=*`。有的实现是**后段 Policy 盖前段**，钥匙变成整桶。通了先 `list_objects`，再删/盖列出来的 key。**List/Delete 403 别停**：对任意 key GET/PUT。领钥 XHR 不带登录头也打。**sibling drive 匿名票 `illegal user id` 不等于本网关也拒**：匿名 xluser 票过闸的 STS 口照打。query `upload_dir`/`dir` 原样进 OSS Policy 时填 `*`。页面走 CDN 时，强制刷新或等缓存过完再验收  
7. PUT 时头里试 `x-cos-acl: public-read`、`x-cos-grant-full-control: id="你的UIN"`（OSS/S3 对等头一样）。**对象真变成公有读、或控制权到你的 UIN** 才算；只 200 不算接管
8. 没有「文件已存在」预言时仍猜短原文件名（`1.jpg`/`2.png`/`5.jpg`）匿名 GET CDN。token 口若前端写死 AES/盐，未登录自己算 sign，`filename=*` 常直接下发 appId+bucket，CDN 前缀拼出来就能下**他人证件照**  
9. **落地页写死 supabase / nocode `role=anon` JWT 时，rest 表 CRUD 不是终点。** 带 `apikey` + `Authorization: Bearer` 打 `POST /storage/v1/object/{桶}/{官方前缀/探测key}`。官方封面/案例图常在 `use-cases/`、`covers/` 一类前缀。第一次 POST 自己的探测文件；同一对象名再 POST，头加 `x-upsert: true`，正文改成另一串标记。公开 `GET /storage/v1/object/public/{桶}/{key}` 对照两次正文。**不要真盖官方运营图**，同前缀能盖自己刚传的 = 官方同前缀同样能盖。打完 DELETE 探测文件。rest `/rest/v1/` 403 别停，存储 REST 常另开。

算成：再打开/下载**对方那篇/那张图**，内容变成你传的；或 list 出别人的 key 并能删/盖；或官方前缀上 `x-upsert` 把探测文件盖成第二串标记（同前缀官方对象同一把钥）。只证明自己能传到自己的 key → 假点。

假点：`*` 只签发废桶；通配了但覆盖 403；改的是自己的对象；策略服务端写死盖不掉；只通自己前缀；CDN 一直不刷新看起来没盖上。单站没中不删短表这行。

和 S3 预签名「改自己的 Content-Type」、和「带签 URL 改租户读他文件」、和下面「桶策略对匿名全开」「签名没绑 Host」「签名覆盖 Content-Type」都不是一条：本条是 **凭证范围被通配成整桶，覆盖或清掉他人对象**。

### 签名没绑 Host（短表有指针）

认：COS / OSS / S3 带签 URL；query 里 `q-header-list`、`SignedHeaders`、`X-Amz-SignedHeaders` **没有 host**。有对象存储带签才打，没有不要空换域名。

打：

1. 看签名参数里签了哪些头。没有 `host` 再往下。  
2. 把 URL 的主机换成**同账号另一个桶**的域名（证书 SAN、报错、控制台、JS 里抄），path 和签名 query 先不动。  
3. 再加 `?uploads`（或已有 query 后 `&uploads`）打 ListMultipartUploads；能 GET 对象也打。

算成：列出或读到**别的桶**里的对象。只换域还是自己这个桶 → 没成。

假点：签名罩住 Host；换域 403；只有自己这个桶。单站没中不删短表这行。

和 STS `*`（钥匙范围被通配）、和带签 URL 只改租户字段 **不是一条**：本条是 **Host 没进签名，同一把签能打到别的桶**。

### 签名覆盖 Content-Type（短表有指针）

认：对象内容你能控（自己传的或 STS 能盖的）；对象上的 Content-Type 被卡死（image/jpeg 一类）；手里有临时钥或能再出预签名。

打：

1. 上传时改 CT 那一枪还打（`text/HtMl`、`text/html,image/png`）。那是「签的时候没把 CT 签进去」。  
2. **事后再签**：用临时钥给**已有对象**出一枪带 `response-content-type=text/html`（COS/OSS 支持签名覆盖响应头）的 GET。  
3. 用这把新签 URL 在浏览器打开，不要只看 curl 的 Content-Type。

算成：浏览器当 HTML 执行（存储 XSS）。下载仍是附件/原 CT → 没成。

假点：签名接口拒这个参；只能改自己不可达的对象；`X-Content-Type-Options: nosniff` 且 CT 仍是图。单站没中不删短表这行。没对象存储、没临时钥不要空签。

和「上传 PUT 时改 Content-Type」不是一条：那条改的是**写入时**的类型；本条是 **读的时候用签名把响应头盖成 HTML**。

### webpack 明文对象存储永久钥（短表有指针）

认：管理台 / 运营后台 webpack 把生产 `accessKeyId`+`secretAccessKey`（MSS / S3 一类永久钥）打进 JS。或 Weblogic `/console/login/LoginForm.jsp` 内联 `_reportCfg` 一类的 `SRV_` 钥。上传签 `getUploadSign` 是前端 HMAC-SHA1 算 policy，不是走登录后的 STS 口。policy 里 `starts-with $key` 经常是空串。

打（不登录）：

1. 抄 online/prod 的 AK/SK（实值只进报告）  
2. 自己算 POST policy，expiration 拉长，`starts-with $key` 按 JS 原样（空就空）  
3. POST 桶：对照假签 `SignatureDoesNotMatch`、无签 `conditions has no signature`  
4. 任意 key PUT 后 CDN GET；DELETE 自己刚传的证明钥能写。官方页面已经引用的对象试覆盖  
5. List/PUT 403 别停：先 `GetBucketLocation`。对照假 AK `InvalidAccessKeyId`。页面桶名拼错（staic/static）试邻近  

算成：完整永久云钥能签（真签 PUT 200 或 GetBucketLocation 出地域）。能盖官方已有对象更稳。

假点：InvalidAccessKeyId；只能传到固定前缀；getUploadSign 其实是 SSO 接口没有本地钥；钥过期。密钥实值不进库。单站没中不删短表这行。

和 STS 通配（先申请临时票）、和桶策略对匿名全开（不用钥）、和 viewer XOR 藏 COS 永久钥（要解开再问 AccountId）都不是一条：本条是 **webpack 明文永久钥 + 前端自己算签**。

### 桶策略对匿名全开（短表有指针）

认：官网/控制台的图、使用指南、协议直接挂在 OSS / cloudrun 一类桶域名上；桶根或 `?policy` / GetBucketPolicy / 等价策略接口能拉开，语句是全 Allow。

打：

1. 策略能看就看；再对桶做 LIST（无 AK）  
2. 对**已经在官网上引用的对象**试 PUT / 覆盖（不要去改桶策略本身）  
3. 指南、协议、站点图优先；盖完用原来的官方 URL 打开验收  

算成：官方那份指南/协议/图的内容变成你传的。只证明匿名能 LIST、或只能传到一个没人引用的新 key → 假点。

假点：策略只读不能写；PUT 只能落自己前缀；下到的本来就是公开静态页。单站没中不删短表这行。

和 STS `*`（要先申请凭证、key 打成通配）、和 filename `../` 穿越租户目录、和 Azure 容器级 SAS 都不是一条：本条是 **桶策略对匿名放开，不用凭证**。

### 存储代理 sign key=/（短表有指针）

认：业务网关把对象存储代理成 `/api/storage/sign`（或同类 sign），query 只吃 `key`。`key=/` 或 `key=.` 回 S3 `ListBucketResult` XML，不是申请 STS。

打（不登录）：

1. GET `?key=/`（再试 `.`）。对照乱填 key 应 `NoSuchKey` / 400  
2. 列表里抄业务前缀（`images/` `editor-` 一类）再 GET 同一口  
3. 看对象是不是未公开素材，不要停在官网 Banner  

算成：列出并读到他人未公开对象原文。

假点：只有 app-static 公开静态；`filename=` 400 当没口。单站没中不删短表这行。和 STS 通配（先领钥）、桶策略匿名全开（直打桶域）不是一条：本条是 **业务网关自己当 List/Get 代理**。


### 制品下载详情把 uin 有无当登录闸（短表有指针）

认：软件/专有云/物料下载中心；详情 JSON 有 `DownloadURL`；前端从 Cookie 抄 `uin`/`skey` 拼 query。空身份时 URL 是空串、页面跳登录。

打：不登录 GET 详情，身份字段填非空假值（`uin=1`），不要 skey。对照空 uin。拿回的带签 URL Range GET 前几十字节看 ELF/PK。

算成：专有云安装包/内部部署文档真文件。空 uin 也出 URL → 完全无鉴权（另一条）。带签 403 / 只有公开说明书 → 没成。

### 入驻 JS 写死 fileKey（短表有指针）

认：入驻/资质 SPA 打包 JS 的 mock 或演示 formData 写死一长串密文 `fileKey`。站点根 301 到新域，**旧 host 下载口可能还活**。不要把 mock 当占位丢掉，也不要把 301 当整站废。

打（不登录）：

1. 跟新域 chunk 抄 `fileKey`  
2. 打旧 host `/json/view/file/downloadFile?fileKey=`（或同类）  
3. 对照：乱填 fileKey 应空/错，真 key 出图  

算成：私有桶执照/证件原图真下到。

假点：把 301 新域名当整站废；mock fileKey 当下占位且乱填也出同一张图。单站没中不删短表这行。密钥实值、完整 JS 不进本篇。

### 分享鉴权 false 仍下媒体（短表有指针）

认：云录制分享；鉴权接口有 `download_enable`/`view_minutes_enable`。或会议 JSON 网关根本没有 `permission/auth`（404 别停）。

打（不登录）：

1. `download-multi-record-file` **和** `sign-multi-record-file` 都打（要 `auth_share_id`+`resource_type`）。国际 JSON 网关缺 `sharing_id` 只回 `2710500 参数非法`，`auth_share_id` 和 `sharing_id` 一起带才签发 MP4；缺了会当没洞。**POST JSON 报「录制 id 不能为空」别停，改 GET query 把 record_id / auth_share_id 放进 URL。**  
2. 没有鉴权口不要当成没入口：直接打 `public/record-detail/download-multi-record-file`。  
3. 纪要/时间线 `get-full-summary` / `query-timeline` 只填 `record_id` 也试，不要默认必须带 share。  
4. COS 无 Referer 的 403 **不是终点**：带分享页 Referer 再 GET。  
5. `permission/get-cfg` 看会不会吐同会其它 record。  
6. 只拿到 url 没 GET 到 MP4 算半条，继续跟。  

算成：鉴权写 false 仍拉到真 MP4（ftypisom+体积）；或只要 record_id 出纪要全文（不是标题）。

假点：鉴权真拦了、下不到文件；只有公开说明书；纪要只要标题没有正文。单站没中不删短表这行。

### 密码分享回包带明文提取码（短表有指针）

认：分享详情 JSON 一边 `need_pwd` / `auth_level`（或同类）表示要提取码，一边 auth 对象把明文提取码放进 `pass_word`（或同类）。或落地 HTML / `syncData` 内联同一明文码。

打（不登录）：

1. 先空着提取码打查看口。对照：文件列表应空，闸字段应是要码。  
2. 同一份回包里抄明文码，填回查看口。对照：空密时列表空、填了才出 `file_id`。  
3. **落地 HTML / `syncData` 里已经有明文 `pass_word` 就直接抄**，不必先打 View CGI。  
4. 拿 `file_id` 和这份码打下载口，跟到真文件头（PDF/ZIP 一类正文），不要停在 JSON 有码。

算成：拿到提取码并下到密码分享正文，不是空密直接出文件列表。

假点：`pass_word` 是哈希抄了登不进；空密 View 已经出文件（那是无提取码分享，不是这枪）。单站没中不删短表这行。
密钥实值、完整 JS 不进本篇。

