# 覆盖检查：GraphQL 攻击（阶段二按需加载）

> 仅在用户要求"做覆盖检查"时读取。阶段一不加载。

## 内省查询（Introspection Query）

- [ ] 发送 `__schema` 查询获取完整 schema（query { __schema { types { name fields { name } } } }）
- [ ] 发送 `__type` 查询获取指定类型的字段与关联
- [ ] 通过 schema 推导隐藏字段、Mutation、内部接口
- [ ] 生产环境是否禁用内省（开发环境启用即为漏洞）
- [ ] GraphiQL/Playground 是否可访问（辅助内省）

## 字段权限绕过

- [ ] 前端隐藏字段（如 `password`、`salary`、`role`）后端是否返回
- [ ] 普通用户查询管理员字段（如 `user.email`、`user.phone`）
- [ ] 嵌套对象字段越权（user → orders → otherUser）
- [ ] 通过内省发现的字段是否都做了后端权限校验
- [ ] Mutation 是否区分管理员/普通用户权限

## 未授权访问

- [ ] 删除 Authorization 头是否仍可查询
- [ ] `/graphql`、`/api/graphql`、`/v1/graphql` 端点是否需认证
- [ ] Apollo Server `/graphql` 调试模式是否开启
- [ ] GraphQL Playground（`/playground`、`/graphiql`）是否未授权可访问
- [ ] Voyager（`/voyager`）是否未授权可访问
- [ ] Altair 客户端是否可连接

## 批量查询攻击（Batch Query）

- [ ] 单请求发送多个 query（数组形式 `[{query1},{query2}]`）
- [ ] 批量爆破（如批量查询用户 ID → 一次性获取大量数据）
- [ ] 批量登录尝试（绕过限速）
- [ ] 批量枚举（邮箱/手机号/用户名）

## 嵌套查询 DoS

- [ ] 深度嵌套（如 author → books → author → books → ...）
- [ ] 递归查询（自关联类型如 Comment → replies → Comment）
- [ ] 一次性查询全量字段（`... on User { ...所有字段 }`）
- [ ] 查询深度限制是否启用（maxDepth）
- [ ] 查询复杂度限制是否启用（costAnalysis）
- [ ] 是否限制单次查询字段数量
- [ ] 别名绕过深度限制（alias 同一字段多次）

## Mutation 未授权操作

- [ ] 未登录用户是否可调用 Mutation
- [ ] 普通用户是否可调用管理员 Mutation（如 `deleteUser`、`updateRole`）
- [ ] Mutation 参数是否校验（如 `updateUser(id, role)` 是否可越权改他人）
- [ ] 是否存在批量删除/修改 Mutation（无权限校验）

## GraphQL 注入

- [ ] 变量注入（`$id` 拼接到 SQL → SQL 注入）
- [ ] 字段名注入（用户可控字段名 → 注入到解析器）
- [ ] 指令注入（`@include(if: $malicious)`）
- [ ] 类型混淆（传入错误类型 → 解析异常 → 信息泄露）
- [ ] JSON 注入（GraphQL over JSON 的边界场景）

## 别名（Alias）滥用

- [ ] 别名绕过限速（同一字段多个别名 → 一次请求多次查询）
- [ ] 别名绕过字段数量限制
- [ ] 别名触发 N+1 查询（数据库压力）
- [ ] 别名绕过权限（不同别名查询不同权限字段）

## 分片（Fragment）滥用

- [ ] 分片注入（`...adminFields` 包含管理员字段）
- [ ] 内联分片（`... on AdminType { secret }`）越权
- [ ] 分片循环引用

## 订阅（Subscription）攻击

- [ ] WebSocket 订阅是否需认证
- [ ] 订阅事件是否越权（订阅他人订单/消息）
- [ ] 长连接 DoS（建立大量订阅不释放）
- [ ] 订阅事件触发条件是否可绕过

## 信息泄露

- [ ] 错误信息是否泄露 schema/字段/类型（debug 模式）
- [ ] 堆栈跟踪泄露（后端代码路径）
- [ ] 内省结果泄露数据库结构（字段名 → 表名映射）
- [ ] 持久化查询（APQ）缓存键枚举
- [ ] 服务端扩展（`extensions` 字段）泄露性能/缓存信息

## 持久化查询 / APQ

- [ ] APQ（Automatic Persisted Queries）哈希是否可预测
- [ ] 持久化查询是否需认证
- [ ] 是否可通过哈希枚举调用他人保存的查询
- [ ] 持久化查询内容是否可覆盖/篡改

## 框架特定

- [ ] Apollo Server：`introspection` 是否在生产关闭
- [ ] Apollo Server：`playground` 是否在生产关闭
- [ ] Apollo Server：CSRF 防护（`csrfPrevention`）是否启用
- [ ] Apollo Server：批处理（`allowBatchedHttpRequests`）限制
- [ ] graphql-java：深度/复杂度限制是否配置
- [ ] Hasura：权限规则是否覆盖所有表/字段
- [ ] Hasura：`admin` secret 是否泄露/弱口令
- [ ] Prisma：是否暴露原始查询能力

## 防护绕过

- [ ] 深度限制绕过：使用 fragment/alias 突破
- [ ] 限速绕过：批量查询/HTTP/2 多路复用
- [ ] 字段限制绕过：alias/fragment
- [ ] 内省禁用绕过：通过报错信息推断字段名（clipping）
- [ ] 通过 Mutation 的返回值推导隐藏字段
- [ ] 通过 Persisted Query 哈希碰撞
