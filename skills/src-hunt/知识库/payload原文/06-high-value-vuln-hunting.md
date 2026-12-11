# payload 原文 · high-value-vuln-hunting

> 来源：DJ 原包 high-value-vuln-hunting.md，代码块原样搬入（5 块 / 63 行）。
> 用法：`payload形态库.md` 讲形态分类；本文件给**可直接跑的具体变体**。不要通读，按需 grep。


## 3.2 SQL 注入升级路径（从 P1 到 P0）

```text
SQL 注入确认（提取 database()/user()/version()）
├── 检查权限
│   ├── FILE 权限 → INTO OUTFILE 写 webshell → P0 RCE
│   ├── DBA 权限 → UDF 执行命令 → P0 RCE
│   ├── MSSQL → xp_cmdshell → P0 RCE
│   ├── PostgreSQL → COPY TO PROGRAM → P0 RCE
│   └── 普通权限 → 读取 mysql.user / 信息_schema → P1
├── 检查组合
│   ├── 读取配置文件表 → 获取 JWT 密钥 → 伪造身份 → P0
│   ├── 读取管理后台密码哈希 → 破解 → 登录后台 → P1+
│   └── 读取内部 API 配置 → 发现新攻击面 → P1
└── 检查可写目录
    ├── web 根目录已知 → 直接写 webshell → P0
    └── web 根目录未知 → 通过报错/phpinfo 获取 → P0
```


## 4.2 SSTI 差分测试方法（防误判）

```text
[差分测试流程]
1. 发送 {{7*7}} → 检查响应中是否出现 49
2. 发送 {{7*8}} → 检查响应中是否出现 56
3. 如果 49 和 56 都出现 → SSTI confirmed
4. 如果只有 49 出现但 56 不出现 → 误判（可能是静态内容）
5. 如果都不出现但响应有变化 → 需进一步调查（可能是编码/转义）
```


## 5.3 间接数据流追踪方法

```text
[追踪流程]
1. 识别所有"用户输入会存储"的接口（注册/评论/上传/修改资料等）
2. 对每个存储字段注入标记 payload：
   - SQL 标记: 'test1234' OR 1=1-- 
   - SSTI 标记: {{7*7}}test1234
   - XSS 标记: <img src=x onerror=console.log("test1234")>
3. 用其他身份/角色访问可能读取该数据的接口：
   - 管理员后台
   - 导出功能
   - 邮件通知
   - 日志查看
   - API 响应
4. 检查标记 payload 是否被渲染/执行
5. 如果执行了 → 二阶漏洞 confirmed
```


## 7.2 Bypass 决策树

```text
被 WAF 拦截
├── 尝试 Layer 1-6 标准绕过（djskill 第十一节）
│   ├── 失败 → 继续
│   └── 成功 → 验证漏洞
├── 尝试非标准绕过（本节 7.1）
│   ├── HPP / 方法覆盖 / Content-Type 混淆
│   ├── 分块传输 / Unicode / 双重编码
│   ├── Tab/换行 / 嵌套注释
│   └── Origin IP / 缓存投毒
├── 尝试协议级绕过
│   ├── HTTP/2 走私
│   ├── WebSocket 绕过
│   └── gopher/dict 协议
├── 尝试字段级绕过
│   ├── 注入到非标准字段（文件名/EXIF/Cookie/UA）
│   └── 注入到 JSON 内部字段
└── 全部失败 → 记录为 blocked，不声明"安全"
```


## 8.2 GitHub Dork 搜索模板

```text
"target.com" password
"target.com" api_key
"target.com" secret
"target.com" jdbc
"target.com" redis
"target.com" mongodb
"target.com" token
"target.com" config
"target.com" .env
"target.com" application.yml
org:targetcompany password
org:targetcompany config
```
