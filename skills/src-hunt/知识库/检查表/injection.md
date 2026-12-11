# 覆盖检查：注入类（阶段二按需加载）

> 仅在用户要求"做覆盖检查"时读取。阶段一不加载。

## SQL 注入

- [ ] 数字型：id=1+1 / id=2-1 / id=1 AND 1=1
- [ ] 字符型：' / " / \` / ') / ") / \`）
- [ ] ORDER BY / LIMIT / OFFSET 注入
- [ ] LIKE 注入
- [ ] IN 子句注入
- [ ] JSON 键注入（MySQL JSON_SEARCH / PostgreSQL ->）
- [ ] 堆叠查询：仅用 `;SELECT 1` 证明可执行（⛔ 禁止 `;DELETE`/`;INSERT`/`;UPDATE`/`;DROP`/`;TRUNCATE`，见 SKILL.md 铁律 #9）
- [ ] 时间盲注（生产环境首选）：sleep()/benchmark()/pg_sleep()
- [ ] 报错注入：EXTRACTVALUE / UPDATEXML
- [ ] 布尔盲注：AND 1=1 / AND 1=2
- [ ] 二次注入：存储时转义 → 使用时注入
- [ ] **文件导入型注入（xlsx/csv 单元格值拼接进 INSERT SQL）**：⚠️ 高频遗漏项！所有 `/import`、`/batch/import`、`/upload`（接受 xlsx/csv 文件）端点必须测试。**必须用 openpyxl 库生成规范 xlsx**（手工构造 XML 会导致 PhpSpreadsheet 解析失败返回 500）。详见 见 DJ 原包 file-import-sqli.md
- [ ] WAF 绕过（参见 SKILL.md WAF 绕过策略 L1-L8）

## XSS

- [ ] 反射型：所有反射参数
- [ ] 存储型：用户名/备注/地址/头像 URL
- [ ] DOM 型：location.hash / document.write / innerHTML
- [ ] 模板注入：{{7*7}} / ${7*7} / <% 7*7 %> / #{7*7}
- [ ] 绕过：编码/大小写/事件/伪协议/svg/math

## 命令注入

- [ ] ; / | / || / && / \n / ` / $()
- [ ] 参数注入：--help / -v / /etc/passwd
- [ ] 换行注入：%0a / %0d
- [ ] 模板引擎注入：Freemarker / Velocity / Thymeleaf / Jinja2 / Twig

## LDAP 注入

- [ ] *)(& / *)(|(cn=* / *)(objectClass=*

## XML 注入

- [ ] XXE：<!DOCTYPE foo [<!ENTITY xxe SYSTEM "file:///etc/passwd">]>
- [ ] SOAP 注入
- [ ] XInclude
