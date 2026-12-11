# payload 原文 · auth-bypass-matrix

> 来源：DJ 原包 auth-bypass-matrix.md，**表格型清单**（原 184 行，无代码块），表格原样保留。
> 用法：认证流程测试前扫一遍，对照自己的测试点查漏。

> **触发条件**：识别到登录 / 注册 / 找回密码 / 2FA / 验证码 / OTP / 邮箱激活 / 手机绑定 等认证流程。
> **铁律约束**：禁止爆破（≤3 次试探）；禁止实际发送短信轰炸；PoC 仅用"逻辑绕过"方式，不用爆破。
> **报告标准**：必须实际绕过认证（登录他人账号 / 重置他人密码 / 跳过 2FA），仅"接口存在" ≠ 漏洞。

---

## 一、密码重置 22 模式矩阵

### 1.1 Token / 链接类

| # | 模式 | 测试方法 |
|---|---|---|
| 1 | Token 可预测（时间戳/递增 ID/UUIDv1） | 申请 2 个 token 对比规律 |
| 2 | Token 不校验（任意值都接受） | 用任意 token 调用 reset 接口 |
| 3 | Token 跨账号复用 | A 的 token 用于 B 的 reset |
| 4 | Token 永不过期 | 申请后等 24h 再用 |
| 5 | Token 通过 URL 参数泄露（Referer） | 检查 Referer 头 |
| 6 | Token 在响应体泄露 | 检查 reset 请求响应 |
| 7 | Host 头注入 → Token 链接指向攻击者 | `Host: attacker.com` 后申请重置 |
| 8 | 邮件置换攻击（用 A 的邮箱接收 B 的链接） | 修改 email 字段为攻击者邮箱 |
| 9 | Token 在日志泄露 | 检查 server-status / actuator/loggers |
| 10 | Token 弱编码（base64/MD5(时间戳)） | 解码后伪造 |

### 1.2 验证码 / OTP 类

| # | 模式 | 测试方法 |
|---|---|---|
| 11 | 验证码不校验（任意 4-6 位都接受） | 用 `000000` / `123456` 试探 |
| 12 | 验证码复用（一次性未强制） | 用同一验证码重置两次 |
| 13 | 验证码爆破无速率限制 | 测试 3 次错误后是否锁定 |
| 14 | 验证码在响应体泄露 | 检查发送验证码接口的响应 |
| 15 | 验证码客户端校验 | 删除请求中验证码字段 |
| 16 | 验证码固定（万能码 `000000` / `123456`） | 试探默认码 |
| 17 | 验证码跨账号复用 | A 的验证码用于 B |
| 18 | 验证码不绑定 session | 任意 session + 任意验证码 |

### 1.3 流程绕过类

| # | 模式 | 测试方法 |
|---|---|---|
| 19 | 跳过验证步骤 | 直接调用 step=3 接口（绕过 step=1/2） |
| 20 | 状态机篡改 | 传 `status=verified` 跳过验证 |
| 21 | 修改 email/phone 字段为攻击者 | 重置流程中修改目标字段 |
| 22 | 重置接口接收 JSON 任意字段 | `{"email":"victim","newEmail":"attacker"}` |

---

## 二、验证码绕过 20 方法

### 2.1 图形验证码

| # | 方法 | 测试 |
|---|---|---|
| 1 | 验证码复用 | 同一 captcha 值用 2 次 |
| 2 | 验证码不校验 | 删除 captcha 参数 |
| 3 | 验证码空值 | `captcha=` 空 |
| 4 | 验证码客户端校验 | 抓包改 captcha 为任意值 |
| 5 | 验证码在响应体 | 检查响应是否含答案 |
| 6 | 验证码在 Cookie | 检查 Set-Cookie |
| 7 | 验证码可预测 | 对比多个 captcha 找规律 |
| 8 | 万能验证码 | `0000` / `1234` 试探 |
| 9 | OCR 识别 | 用 ddddocr 自动识别 |
| 10 | 验证码不过期 | 长时间复用 |

### 2.2 短信 / 邮件验证码

| # | 方法 | 测试 |
|---|---|---|
| 11 | 任意值接受 | `code=000000` 试探 |
| 12 | 复用 | 同一 code 用 2 次 |
| 13 | 爆破无锁 | 测试 3 次错误是否锁 |
| 14 | 响应体泄露 | 检查发送接口响应 |
| 15 | 跨账号复用 | A 的 code 用于 B |
| 16 | 不绑定 session | 任意 session + 任意 code |
| 17 | 任意手机号发送 | 用任意号码触发短信 |
| 18 | 模板注入 | phone=`attacker<number>` 触发批量 |
| 19 | IP 轮换绕过 | X-Forwarded-For 伪造 |
| 20 | 验证码固定 | 长期有效（24h+） |

---

## 三、不安全随机性识别

### 3.1 UUID v1（时间戳可预测）

**特征**：UUID 第 3 段以 `1` 开头（如 `550e8400-e29b-1xxx-a716-446655440000`）。
**风险**：含 MAC 地址 + 时间戳，可推断服务端 MAC 与生成时间。
**测试**：
1. 申请 2 个 token（UUID）
2. 对比时间戳字段（前 2 段）
3. 对比 MAC 字段（最后段）
4. 若一致 → 可预测后续 UUID

### 3.2 PHP mt_rand 可预测

**特征**：token 看似随机但使用 `mt_rand()` 生成。
**攻击**：php_mt_seed 工具，给定一个 mt_rand 输出，暴力破解 seed，然后预测后续值。
**测试**：
1. 申请 7-10 个 token
2. 用 php_mt_seed 推断 seed
3. 预测第 11 个 token → 验证

### 3.3 MongoDB ObjectId 时序泄露

**特征**：ID 是 MongoDB ObjectId（24 位十六进制）。
**结构**：前 4 字节 = 时间戳 + 5 字节 = 机器/进程 + 3 字节 = 计数器。
**攻击**：
1. 创建账号 A，记录 `_id`
2. 立即创建账号 B，记录 `_id`
3. 对比前 4 字节 → 时间戳接近
4. 推断计数器递增 → 预测他人 `_id` → IDOR

### 3.4 其他可预测模式

| 模式 | 识别 |
|---|---|
| 时间戳 + 用户 ID | token = `md5(time() + userid)` |
| 简单 hash | token = `md5(email)` / `sha1(phone)` |
| 递增 ID | token = base36(userId) |
| 弱 PRNG | Java `Random` / Python `random` / JS `Math.random` |

---

## 四、2FA 绕过

| # | 方法 | 测试 |
|---|---|---|
| 1 | 直接跳过 2FA 步骤 | 登录后直接访问 `/dashboard` 不调 2FA 接口 |
| 2 | 2FA 状态可篡改 | `{"2fa_verified":true}` |
| 3 | 2FA code 不校验 | 任意 code 接受 |
| 4 | 2FA code 复用 | 同一 code 多次用 |
| 5 | 2FA code 爆破无锁 | 3 次错误不锁 |
| 6 | 2FA code 在响应泄露 | 检查响应 |
| 7 | 2FA 跨账号复用 | A 的 code 用于 B |
| 8 | 通过 OAuth 绕过 | OAuth 登录不走 2FA |
| 9 | 通过 SSO 绕过 | SSO 登录不走 2FA |
| 10 | 通过 API v1 绕过 | v2 强制 2FA 但 v1 不强制 |
| 11 | 通过 mobile 端绕过 | mobile API 不强制 2FA |
| 12 | 通过备份码绕过 | 备份码弱 / 可爆破 |

---

## 五、登录绕过

| # | 方法 | 测试 |
|---|---|---|
| 1 | SQL 注入 | `admin'--` / `admin' OR '1'='1` |
| 2 | 默认凭据 | `admin/admin` / `admin/123456` |
| 3 | 用户名枚举 + 弱口令 | 枚举到 admin 存在 → 试弱口令 |
| 4 | JSON 注入 | `{"user":"admin","pass":"x"} OR 1=1 --` |
| 5 | 参数污染 | `user=admin&user=guest` 后端取第二个 |
| 6 | 类型混淆 | PHP `user[]=admin` |
| 7 | 大小写绕过 | `Admin` vs `admin` |
| 8 | Unicode 同形字符 | `аdmin`（西里尔字母 а） |
| 9 | 空字节 | `admin%00` |
| 10 | response 篡改 | `{"success":true}` 改响应 |
| 11 | Host 头注入 | `Host: admin.target.com` 触发管理员模式 |
| 12 | X-Forwarded-For 内网 | `X-Forwarded-For: 127.0.0.1` |

---

## 六、利用链闭合验证

| 漏洞类型 | 最低证据 |
|---|---|
| 密码重置 | 实际用攻击者密码登录他人账号成功 |
| 验证码绕过 | 实际执行了被保护操作（注册 / 登录 / 改密） |
| 2FA 绕过 | 实际跳过 2FA 登录到目标账号 |
| 登录绕过 | 实际登录到目标账号（含 token / session） |

**禁止声明**：仅"接口存在 / 参数可控"但未实际登录 ≠ 漏洞，归 hardening。

---

## 七、防御视角

- Token 用 CSPRNG（Java SecureRandom / Python secrets / Node.js crypto.randomBytes）
- Token 一次性 + 短有效期（≤15min）+ 绑定 session
- 2FA 强制所有入口（含 OAuth/SSO/API v1/mobile）
- 验证码服务端校验 + 一次性 + 绑定 session
- 密码重置完整流程：申请 → 验证 → 重置 → 通知，每步独立 token
- 速率限制 + 锁定机制（5 次错误锁 15min）
