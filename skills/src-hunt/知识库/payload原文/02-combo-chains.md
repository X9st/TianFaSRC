# payload 原文 · combo-chains

> 来源：DJ 原包 combo-chains.md，代码块原样搬入（14 块 / 89 行）。
> 用法：`payload形态库.md` 讲形态分类；本文件给**可直接跑的具体变体**。不要通读，按需 grep。


## 1.3 组合拳发现流程（强制执行）

```text
发现单点漏洞 A
├── A 本身危害评估（单独可能只是 P3/hardening）
├── 强制检查组合矩阵 → A 能与什么组合？
│   ├── A 提供了什么能力？（信息/凭据/访问权/执行权）
│   └── 这个能力能解锁什么新的攻击面？
├── 构造组合链 A → B → C → critical
├── 逐步验证每一步的 PoC
└── 组合链闭合 → 报告 critical（不是报告 A 单点）
```


## 链 C1：信息泄露 → 密钥提取 → JWT 伪造 → 管理员接管 → RCE

```text
[Step 1] 路径遍历/源码泄露/Actuator → 获取 application.yml / config.json
[Step 2] 从配置文件提取 JWT 密钥 / 数据库凭据 / API Key
[Step 3] 用密钥伪造管理员 JWT
[Step 4] 用伪造 JWT 访问管理接口（如 /api/admin/system/exec）
[Step 5] 执行命令 → RCE confirmed
```


## 链 C2：SSRF → 云元数据 → IAM 凭证 → 云资源接管

```text
[Step 1] 发现 SSRF（Webhook/URL 预览/头像导入等入口）
[Step 2] SSRF 访问 169.254.169.254/latest/meta-data/iam/security-credentials/
[Step 3] 获取 IAM 角色名 → 访问具体角色 credentials
[Step 4] 获取 AKSK 临时凭证
[Step 5] 用 AKSK 配置 aws-cli → 列出 S3 桶 / 启动 EC2 / 访问 Lambda
```


## 链 C3：SQL 注入 → 文件写入 → webshell → RCE

```text
[Step 1] 确认 SQL 注入（时间盲注/报错注入/UNION 注入）
[Step 2] 检查权限：FILE 权限 / DBA 权限 / secure_file_priv 配置
[Step 3] INTO OUTFILE 写 webshell 到 web 目录
[Step 4] 访问 webshell → 执行命令 → RCE confirmed
```


## 链 C4：SSRF → Gopher → Redis → crontab RCE

```text
[Step 1] 确认 SSRF 支持 gopher 协议
[Step 2] Gopher 打内网 Redis（默认 6379）
[Step 3] 写入 crontab 反弹 shell
[Step 4] 等待 cron 执行 → 反弹 shell → RCE confirmed
```


## 链 C5：XSS → CSRF Token 窃取 → 密码修改 → 账户接管

```text
[Step 1] 发现存储型 XSS（评论/用户名/地址等字段）
[Step 2] XSS payload 窃取 CSRF Token
[Step 3] XSS payload 发起 CSRF 请求修改密码/邮箱
[Step 4] 密码修改成功 → 用新密码登录 → 账户接管 confirmed
```


## 链 C6：开放重定向 → OAuth Code 窃取 → 账户接管

```text
[Step 1] 发现开放重定向（/redirect?url=https://evil.com）
[Step 2] 构造 OAuth 授权 URL，redirect_uri 指向开放重定向
[Step 3] 受害者点击 → OAuth 授权 → code 被重定向到 evil.com
[Step 4] 攻击者用 code 换取 access_token → 访问受害者账户
```


## 链 C7：反序列化（无回显）→ DNS 外带 → 确认执行 → 升级 RCE

```text
[Step 1] 发现反序列化入口（Shiro rememberMe / Fastjson @type / 自定义 binary header）
[Step 2] 发送 URLDNS gadget → DNS 查询 attacker.dnslog.cn
[Step 3: 确认] DNS log 收到查询 → 反序列化执行 confirmed
[Step 4: 升级] 切换到 CommonsCollections1/BeanShell1 gadget → 执行 whoami
[Step 5: 回显] 命令输出通过 DNS/HTTP 外带 → RCE confirmed
```


## 链 C8：文件上传（非可执行）+ 解析漏洞 → RCE

```text
[Step 1] 文件上传限制后缀（只能上传 jpg/png/gif）
[Step 2a] IIS 解析漏洞：test.jpg/.php → PHP 执行
[Step 2b] Nginx 解析漏洞：test.jpg/x.php → PHP 执行
[Step 2c] Apache 解析漏洞：test.php.jpg → PHP 执行
[Step 2d] .htaccess 上传：上传 .htaccess → AddType application/x-httpd-php .jpg
[Step 3] 上传含 PHP 代码的 jpg → 通过解析漏洞执行 → RCE confirmed
```


## 链 C9：XXE → 文件读取 → 配置文件泄露 → 横向渗透

```text
[Step 1] 发现 XXE（XML 接口接受外部实体）
[Step 2] XXE 读取 /etc/passwd → 确认文件读取能力
[Step 3] XXE 读取应用配置文件
[Step 4] 提取数据库凭据/密钥
[Step 5] 用凭据连接数据库 / 用密钥伪造身份 → 横向到其他系统
```


## 链 C10：路径遍历 + 配置文件 → 密钥提取 → 横向接管

```text
[Step 1] 发现路径遍历（文件下载/文件包含/模板加载）
[Step 2] 读取 /WEB-INF/web.xml → 获取 Servlet 映射
[Step 3] 读取 /WEB-INF/classes/application.yml → 获取 DB 密码/JWT 密钥
[Step 4a] 用 DB 密码连接数据库 → 读取用户表 → 提权
[Step 4b] 用 JWT 密钥伪造管理员 → 访问管理接口 → RCE
```


## 链 C11：SSRF → 内网 Actuator → heapdump → 凭据 → RCE

```text
[Step 1] 发现 SSRF
[Step 2] SSRF 访问内网 IP 的 /actuator/env
[Step 3] SSRF 访问 /actuator/heapdump → 下载内存快照
[Step 4] 分析 heapdump → 提取数据库密码/Redis密码/JWT密钥
[Step 5] 用凭据横向渗透 → RCE
```


## 链 C12：越权 + 批量赋值 → 提权 → 管理功能 → RCE

```text
[Step 1] 发现越权访问（普通用户能访问管理接口）
[Step 2] 管理接口有"系统配置"功能
[Step 3] 批量赋值修改配置项（如开启文件上传/修改允许的后缀）
[Step 4] 利用修改后的配置上传 webshell → RCE
```


## 4.1 组合检查清单

```text
[组合检查 — 发现漏洞 A 后必执行]
1. A 提供了什么能力？
   □ 信息/凭据泄露 → 能否用于伪造身份/连接服务？
   □ 访问权限 → 能否访问更高级别的功能？
   □ 执行能力 → 能否升级为 RCE？
   □ 网络能力（SSRF）→ 能否打内网/云元数据？
   □ 存储能力（XSS/上传）→ 能否影响其他用户？

2. A 能与哪些已发现的漏洞组合？
   □ 检查本次测试中已发现的其他漏洞/hardening 项
   □ 检查 A 的能力能否解锁之前被阻断的攻击路径

3. A 能与哪些常见漏洞组合？
   □ A + 认证缺陷 → 能否提权？
   □ A + 文件操作 → 能否 RCE？
   □ A + SSRF → 能否打内网？
   □ A + 配置缺陷 → 能否升级危害？

4. 组合链能否闭合到 critical？
   □ 终点是 RCE/账户接管/全库泄露/云接管？
   □ 每一步都有 PoC？
   □ 最终危害已验证？

5. 如果组合不成立，A 单独值得报告吗？
   □ 参照七问验证门和垃圾洞清单
```
