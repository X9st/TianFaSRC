# 覆盖检查：白盒代码审计（阶段二按需加载 / 白盒模式主清单）

> **⚠ 审计顺序铁律（2026-10-12）：鉴权地图先行。** 先跑 `references/whitebox-auth-first.md` 五步流程（鉴权地图 → 入口全集 → 四类洞定向 → 反向连通 → 闭环五问）再回本清单逐语言过 sink 词表——「未授权」四类洞（SQL/RCE/接管/泄露）审不出的第一根因就是鉴权属性最后才看。自动化：`python scripts/auth_map.py <源码目录>` 产未授权候选路由。

> 本清单四类洞定向打法（含 MyBatis ${} 全场景/表达式引擎 7 家族/接管四链 grep 模式/响应字段审计）见 whitebox-auth-first.md §三，不在此重复。

> 仅在用户要求"做代码审计"或"白盒审计"时读取。
> 核心原则：代码即证据，但**必须转化为可重现 PoC 才报**（黑盒验证铁律不变）。

---

## 〇、源码获取途径（先有码再审计）

| 途径 | 方法 | 适用场景 |
|------|------|---------|
| SourceMap 还原 | 下载 .js.map → 解析 sourcesContent → 还原前端源码 | Vue/React 前端 |
| Git 泄露 | /.git/config → git-dumper → 还原全量历史 | 任意站点 |
| APK 反编译 | jadx-cli 反编译 → Java 源码 | 移动端 App |
| 小程序解包 | wxapkg-reverse → 解密解包 → JS 源码 | 微信小程序 |
| jar/war 反编译 | JD-GUI/CFR/procyon → Java 源码 | Java 后端 |
| .NET 反编译 | dnSpy/ILSpy → C# 源码 | ASP.NET 站点 |
| 配置文件泄露 | /application.yml /application.properties /web.config /pom.xml | 框架配置 |
| 备份文件 | .bak/.zip/.tar.gz/.sql/.dump | 全站源码 |
| Docker 镜像 | docker save → 解包文件系统 → 提取源码 | 容器化部署 |
| IDE 工程文件泄露 | /.idea/ /.vscode/ → 项目结构 + 配置 | 开发环境泄露 |

---

## 一、静态分析工具（自动化初筛）

> 先用工具扫一遍，再人工审计工具结果 + 盲区。

| 语言 | 工具 | 用途 |
|------|------|------|
| 多语言 | Semgrep | 规则化扫描，自定义危险模式 |
| 多语言 | CodeQL | 数据流分析，source→sink 追踪 |
| Java | SpotBugs + FindSecBugs | 已知漏洞模式 |
| Java | tabby（蚂蚁） | Java 反序列化链挖掘 |
| PHP | Phan / PHPStan | 静态分析 |
| Python | Bandit / Semgrep | Python 危险模式 |
| Node.js | npm audit / Semgrep | 依赖 + 代码 |
| .NET | SonarQube / Semgrep | C# 危险模式 |
| 依赖 | Snyk / OWASP Dependency-Check / Trivy | SCA 已知组件漏洞 |
| 密钥 | TruffleHog / Gitleaks / detect-secrets | 硬编码凭据扫描 |

**执行流程**：
1. 工具扫描 → 输出候选清单
2. 人工逐条验证：是否可达？参数是否可控？是否有过滤？
3. 可达 + 可控 + 无过滤 → 构造 PoC 黑盒验证
4. 黑盒验证成功 → confirmed

---

## 二、污点追踪方法论（source → sink）

> 白盒审计的核心：找到用户可控数据（source）流到危险操作（sink）的路径。

### Source（污点源 — 用户可控输入）

| 类型 | 代码特征 |
|------|---------|
| HTTP 参数 | `request.getParameter()` / `$_GET` / `$_POST` / `req.query` / `request.args` |
| 请求体 | `@RequestBody` / `request.body` / `file_get_contents("php://input")` |
| Header | `request.getHeader()` / `$_SERVER['HTTP_*']` / `req.headers` |
| Cookie | `request.getCookies()` / `$_COOKIE` / `req.cookies` |
| 路径变量 | `@PathVariable` / `req.params` / 路由参数 |
| 文件上传 | `MultipartFile` / `$_FILES` / `req.files` |
| 反序列化输入 | `ObjectInputStream.readObject()` / `unserialize()` / `pickle.loads()` |
| 外部数据 | 数据库读取（二次注入）、文件读取、API 响应（SSRF 二次） |

### Sink（危险终点 — 执行危险操作）

| 漏洞类型 | Java sink | PHP sink | Python sink | Node.js sink |
|---------|-----------|----------|-------------|-------------|
| SQL 注入 | Statement.execute / MyBatis ${} | mysql_query / mysqli_query | cursor.execute | db.query |
| 命令注入 | Runtime.exec / ProcessBuilder | system / exec / shell_exec / passthru | os.system / subprocess | child_process.exec |
| 代码执行 | ScriptEngine.eval / OGNL | eval / assert / create_function | eval / exec / compile | eval / new Function / vm |
| 反序列化 | readObject / XMLDecoder | unserialize | pickle.loads / yaml.load | JSON.parse + 函数 |
| 文件读取 | new FileInputStream / Files.readAllBytes | file_get_contents / fopen / readfile | open() / os.popen | fs.readFile |
| 文件写入 | new FileOutputStream / Files.write | file_put_contents / fwrite | open(w) / shutil | fs.writeFile |
| 路径穿越 | new File(path) | include / require / fopen | open(path) | fs.* (path) |
| SSRF | URL.openConnection / RestTemplate | curl_exec / file_get_contents | requests.get / urllib | http.get / axios |
| XXE | DocumentBuilder.parse | simplexml_load_string | etree.parse | xml2js / libxmljs |
| LDAP | DirContext.search | ldap_search | ldap.search | ldapClient |
| 模板注入 | Freemarker / Velocity / Thymeleaf | Smarty / Twig | Jinja2 / Mako | ejs / pug / nunjucks |
| 重定向 | response.sendRedirect | header("Location:") | redirect() | res.redirect |

### 过滤器（净化点 — 需确认是否可绕过）

追踪 source→sink 路径时，检查中间是否有过滤：
- **转义**：`addslashes` / `mysql_real_escape_string` / `StringEscapeUtils` / 参数化查询
- **校验**：`Integer.parseInt` / 正则匹配 / 白名单校验
- **类型转换**：`(int)` 强转 / `Number()` / `intval()`
- **框架防护**：MyBatis #{} / JPA NamedQuery / ORM 参数化

**判断标准**：过滤不完整 OR 可绕过 OR 过滤不在所有路径上 → 漏洞

---

## 三、Java 代码审计专项

### SQL 注入

```java
// 危险：字符串拼接
String sql = "SELECT * FROM user WHERE id = " + id;
stmt.execute(sql);

// 危险：MyBatis ${}（#{} 是安全的）
<select>SELECT * FROM user WHERE name = '${name}'</select>

// 危险：LIKE 拼接
String sql = "SELECT * FROM user WHERE name LIKE '%" + keyword + "%'";

// 危险：ORDER BY 拼接（参数化无法用于列名）
String sql = "SELECT * FROM user ORDER BY " + orderBy;
```

**审计关键词**：`Statement` / `createStatement` / `executeQuery` / `executeUpdate` / `${` / `@Select` / `JdbcTemplate.queryForList` —— **另加 builder 链式 API（whitebox-auth-first.md §3.1）：`QueryWrapper.last(` / `.apply(` / `orderBySql(` / `PageHelper.orderBy(` / `ORDER BY ${` / `CALL ${`**；MyBatis 的 `${}` 在 xml 里，必须 `--glob '*.xml'` 全仓库扫，只扫 .java 必漏

### 反序列化

```java
// 危险：原生反序列化
ObjectInputStream ois = new ObjectInputStream(in);
Object obj = ois.readObject();

// 危险：XMLDecoder
XMLDecoder decoder = new XMLDecoder(new FileInputStream(file));
Object obj = decoder.readObject();

// 危险：Shiro rememberMe（默认 Key）
Cookie rememberMe = ...;  // AES 解密 → 反序列化

// 危险：Fastjson autoType
JSON.parseObject(str, Feature.SupportAutoType);
```

**审计关键词**：`readObject` / `XMLDecoder` / `JSON.parse` / `ObjectInputStream` / `XStream` / `SnakeYaml` / `Yaml.load`

### 命令注入

```java
// 危险
Runtime.getRuntime().exec("ping " + host);
new ProcessBuilder("cmd", "/c", "dir " + path).start();
```

**审计关键词**：`Runtime.exec` / `ProcessBuilder` / `CommandLine` / `Process`

### SSRF

```java
// 危险
URL url = new URL(userInput);
URLConnection conn = url.openConnection();
// 或
RestTemplate restTemplate = new RestTemplate();
restTemplate.getForObject(userInput, String.class);
```

**审计关键词**：`URL` / `openConnection` / `RestTemplate` / `HttpClient` / `OkHttpClient` / `WebClient`

### SpEL 注入

```java
// 危险：用户可控表达式
ExpressionParser parser = new SpelExpressionParser();
Expression exp = parser.parseExpression(userInput);
```

**审计关键词**：`SpelExpressionParser` / `parseExpression` / `ExpressionUtils`

### 文件操作

```java
// 危险：路径穿越
new FileInputStream(userInput);
Files.readAllBytes(Paths.get(userInput));
new File(uploadDir + "/" + fileName);  // fileName 含 ../
```

**审计关键词**：`FileInputStream` / `FileOutputStream` / `Files.readAllBytes` / `Files.write` / `new File` / `Paths.get`

### 框架专项

| 框架 | 审计重点 | 关键词 |
|------|---------|--------|
| Spring Boot | actuator 暴露、SpEL、DevTools RCE | `@RequestMapping` / `management.endpoints` |
| MyBatis | ${} 注入、动态 SQL | `${` / `@SelectProvider` |
| Shiro | rememberMe 反序列化、权限绕过 | `rememberMe` / `SecurityManager` |
| Fastjson | autoType、JNDI 注入 | `@type` / `parseObject` |
| Log4j | JNDI 注入 | `${jndi:` |
| Spring Cloud | Gateway SpEL、Nacos 未授权 | `GatewayFilter` / `nacos` |
| 若依 | 定时任务 RCE、SQL 注入 | `@Quartz` / `${` |

---

## 四、PHP 代码审计专项

### SQL 注入

```php
// 危险
$sql = "SELECT * FROM user WHERE id = " . $_GET['id'];
mysql_query("SELECT * FROM user WHERE name = '$name'");
// ThinkPHP 危险
$where = "id = " . $_GET['id'];
Db::query("SELECT * FROM user WHERE $where");
```

**审计关键词**：`mysql_query` / `mysqli_query` / `query` / `execute` / `where(` / `$where` / `$_GET` / `$_POST` / `$_REQUEST`

### 命令注入

```php
// 危险
system("ping " . $_GET['host']);
exec("ls " . $_GET['dir']);
shell_exec($_GET['cmd']);
`{$_GET['cmd']}`;  // 反引号
passthru($input);
```

**审计关键词**：`system` / `exec` / `shell_exec` / `passthru` / `popen` / `proc_open` / `` ` ``

### 文件包含 / 读写

```php
// 危险
include($_GET['file']);
require($_GET['file']);
file_get_contents($_GET['path']);
file_put_contents($_GET['path'], $content);
```

**审计关键词**：`include` / `require` / `include_once` / `require_once` / `file_get_contents` / `file_put_contents` / `fopen` / `readfile` / `highlight_file`

### 代码执行

```php
// 危险
eval($_GET['code']);
assert($_GET['code']);
create_function('', $_GET['code']);
preg_replace('/./e', $_GET['code'], 'x');  // /e 修饰符
call_user_func($_GET['func'], $_GET['arg']);
```

**审计关键词**：`eval` / `assert` / `create_function` / `preg_replace` / `call_user_func` / `call_user_func_array` / `array_map` / `usort` / `array_filter`

### 反序列化

```php
// 危险
$obj = unserialize($_GET['data']);
// 魔术方法链：__destruct / __wakeup / __toString / __call
```

**审计关键词**：`unserialize` / `__wakeup` / `__destruct` / `__toString` / `__call` / `__get`

### 框架专项

| 框架 | 审计重点 | 关键词 |
|------|---------|--------|
| ThinkPHP | _method RCE、invokefunction、缓存文件写入 | `_method` / `invokefunction` / `Container` |
| Laravel | .env 泄露、反序列化 POP 链 | `unserialize` / `Env` |
| CodeIgniter | SQL 拼接、eval | `$this->db->query` |

---

## 五、Python 代码审计专项

### SQL 注入

```python
# 危险
cursor.execute("SELECT * FROM user WHERE id = " + user_id)
cursor.execute(f"SELECT * FROM user WHERE id = {user_id}")
# Django 危险
User.objects.raw("SELECT * FROM user WHERE id = %s" % user_id)
```

**审计关键词**：`execute` / `executemany` / `raw(` / `f"` / `% (` / `format(`

### 命令注入

```python
# 危险
os.system("ping " + host)
subprocess.call("ls " + dir, shell=True)
os.popen(user_input).read()
```

**审计关键词**：`os.system` / `os.popen` / `subprocess` / `shell=True` / `Popen` / `commands`

### 代码执行 / 反序列化

```python
# 危险
eval(user_input)
exec(user_input)
pickle.loads(user_data)
yaml.load(user_input, Loader=yaml.Loader)  # 非 SafeLoader
```

**审计关键词**：`eval` / `exec` / `compile` / `pickle.loads` / `yaml.load` / `marshal.loads` / `shelve`

### SSTI

```python
# 危险
render_template_string(user_input)
Template(user_input).render()
```

**审计关键词**：`render_template_string` / `Template` / `render` / `from_string`

### 框架专项

| 框架 | 审计重点 | 关键词 |
|------|---------|--------|
| Django | raw SQL、模板注入、debug 模式 | `raw(` / `DEBUG = True` |
| Flask | debug RCE、SSTI、SECRET_KEY 泄露 | `render_template_string` / `debug=True` |
| FastAPI | 依赖注入、Pydantic 绕过 | `Depends` |

---

## 六、Node.js 代码审计专项

### SQL 注入

```javascript
// 危险
db.query("SELECT * FROM user WHERE id = " + req.query.id);
mysql.query(`SELECT * FROM user WHERE name = '${name}'`);
```

**审计关键词**：`query` / `execute` / `` ` `` / `+ req` / `string concatenation`

### 命令注入

```javascript
// 危险
child_process.exec("ls " + req.query.dir);
eval(req.body.code);
new Function(req.body.code)();
```

**审计关键词**：`exec` / `spawn` / `eval` / `new Function` / `vm.runInNewContext`

### 原型链污染

```javascript
// 危险
Object.merge(userInput, target);  // 递归合并未过滤 __proto__
lodash.merge({}, userInput);
```

**审计关键词**：`merge` / `extend` / `assign` / `defaultsDeep` / `set` / `__proto__`

### 框架专项

| 框架 | 审计重点 | 关键词 |
|------|---------|--------|
| Express | 中间件顺序、req.body 注入 | `req.body` / `req.query` |
| NestJS | 依赖注入、DTO 校验绕过 | `@Body` / `ValidationPipe` |

---

## 七、配置文件审计

### application.yml / application.properties（Spring Boot）

```yaml
# 危险配置
management:
  endpoints:
    web:
      exposure:
        include: "*"    # actuator 全暴露
spring:
  datasource:
    password: root123   # 硬编码密码
  redis:
    password: redis123  # 硬编码
# JWT 密钥
jwt:
  secret: abc123         # 弱密钥
```

### .env 文件

```bash
# 危险
DB_PASSWORD=root123
JWT_SECRET=secret
API_KEY=sk-xxx
AWS_SECRET_ACCESS_KEY=xxx
```

### pom.xml / package.json（SCA）

```bash
# 检查已知漏洞依赖
mvn dependency:tree | grep -i "log4j\|fastjson\|shiro\|struts"
npm audit
pip-audit
```

**高危组件版本对照**：
| 组件 | 漏洞 | 受影响版本 |
|------|------|-----------|
| log4j-core | JNDI 注入 (CVE-2021-44228) | 2.0-2.14.1 |
| fastjson | autoType RCE | <1.2.83 |
| shiro | rememberMe 反序列化 | <1.7.1 |
| struts2 | OGNL 注入 | 2.0-2.5.29 |
| ThinkPHP | _method RCE | 5.0.x / 5.1.x |
| Spring | Spring4Shell | <5.3.18 / <5.2.20 |

---

## 八、代码 → PoC 转化流程（白盒闭环）

> 白盒发现必须转化为黑盒可重现 PoC，否则不报。

```
源码发现危险代码
    │
    ▼
污点追踪：source 是否可控？→ sink 是否可达？→ 过滤是否可绕过？
    │
    ├─ 不可控/不可达/过滤完整 → 放弃
    │
    ▼ 可控 + 可达 + 过滤可绕过
    │
构造 PoC：
    1. 确定 source 入口（哪个 HTTP 接口 / 参数）
    2. 构造 payload 绕过过滤
    3. 黑盒发送请求验证
    │
    ├─ 验证失败 → 分析原因（过滤更严？路径不对？）→ 调整或放弃
    │
    ▼ 验证成功
    │
写报告（含 curl PoC + 代码位置 + 污点路径）
```

**报告额外要求（白盒专属）**：
- 附代码位置：文件:行号
- 附污点路径：source → [过滤] → sink
- 附黑盒 PoC：可重现 curl 请求
- 附绕过分析：如何绕过过滤

---

## 九、审计优先级（ROI 排序）

| 优先级 | 审计目标 | 原因 |
|--------|---------|------|
| P0 | 反序列化入口（readObject / unserialize / pickle） | 直接 RCE，危害最大 |
| P0 | 命令执行 sink（exec / system / Runtime） | 直接 RCE |
| P0 | 文件上传 + 路径拼接 | RCE 或任意文件写入 |
| P1 | SQL 拼接（${} / 字符串拼接） | 数据泄露 |
| P1 | SSRF（URL 可控） | 内网探测 / 云元数据 |
| P1 | 模板引擎输入可控 | SSTI → RCE |
| P1 | 认证/鉴权代码逻辑 | 越权 / 绕过 |
| P2 | 文件读取/包含 | 任意文件读取 |
| P2 | 重定向参数可控 | 开放重定向（需链式） |
| P3 | 硬编码密钥/密码 | 需配合利用链 |

---

## 十、审计防遗忘

1. **先扫后审**：工具扫描 → 人工验证，不纯靠人工
2. **追踪到底**：发现 source → 必须追到 sink，确认是否可达
3. **过滤必验**：发现过滤 → 必须验证是否可绕过，不假设安全
4. **PoC 必现**：代码漏洞必须转化为黑盒可重现 PoC
5. **二次注入**：数据入库时转义 → 出库时拼接，容易被忽略
6. **反射型 sink**：sink 在反序列化/回调/异步流程中，容易漏审
