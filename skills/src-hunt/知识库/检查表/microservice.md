# 覆盖检查：微服务架构（阶段二按需加载）

> 仅在用户要求"做覆盖检查"且目标为微服务/Spring Cloud/Service Mesh 架构时读取。阶段一不加载。
>
> **前置约束**：绕过网关直访后端服务属访问控制绕过，须在授权范围内（SKILL.md 铁律 #5）；利用配置中心读取的凭据进行横向操作须用户授权。

## API 网关

- [ ] 网关鉴权绕过（绕过网关直接访问后端服务 IP:端口）
- [ ] 路由规则绕过（路径规范化差异：`/api/` vs `/api` / `//api/` / `/api/./`）
- [ ] 网关 actuator 未授权（`/actuator` / `/actuator/env` / `/actuator/heapdump`）
- [ ] Spring Cloud Gateway CVE-2022-22947（SpEL 注入 RCE）
- [ ] 限速绕过（`X-Forwarded-For` IP 伪造 / IP 轮换）
- [ ] 头部注入（`X-Forwarded-Host` / `Host` 头 → 路由劫持 / SSRF）
- [ ] 网关路由配置泄露（`/actuator/gateway/routes`）
- [ ] 网关默认口令（Kong / APISIX admin key 默认值）

## 服务发现与配置

- [ ] Eureka 未授权（`/eureka/apps` → 枚举所有微服务实例地址）
- [ ] Eureka 注册恶意服务（注册虚假实例 → 流量劫持）
- [ ] Nacos 未授权（`/nacos/v1/auth/users?pageNo=1&pageSize=1` → 默认 key 绕过）
- [ ] Nacos 添加管理员（默认 JWT key → 伪造 token → 创建 admin）
- [ ] Nacos 配置读取（`/nacos/v1/cs/configs` → 数据库密码 / 第三方密钥）
- [ ] Consul 未授权（`:8500/v1/agent/services` → 服务清单 + 配置）
- [ ] Consul 注册服务执行命令（`/v1/agent/service/register` + check script）
- [ ] Zookeeper 未授权（`2181` → `envi` / `dump` → 服务元数据）
- [ ] Apollo 配置中心未授权（`/apollo` → 配置明文密码）
- [ ] Spring Cloud Config 未授权（`/actuator/refresh` / `/应用/profile` → 明文配置）
- [ ] Spring Cloud Config 目录遍历（`/%2e%2e/` 父目录读取）

## 服务间通信

- [ ] mTLS 缺失（服务间明文通信 → 内网抓包窃取 token / 数据）
- [ ] 服务间认证缺失（内部服务直接互访，无 token / token 不校验）
- [ ] gRPC 反射未授权（`grpcurl` 枚举所有方法）
- [ ] gRPC 明文通信（`grpc://` 无 TLS）
- [ ] Dubbo Telnet 未授权（`22222` → `invoke` 直接调用服务方法）
- [ ] Dubbo 反序列化 CVE-2020-1948（`org.apache.dubbo` → RCE）
- [ ] Dubbo 反序列化 CVE-2021-25641 / CVE-2021-30179
- [ ] 服务间 HTTP 通信无重放保护（同一请求多次有效）

## 微服务特有

- [ ] JWT 跨服务复用（一个 token 可访问所有服务 → 单服务泄露 = 全线沦陷）
- [ ] JWT 算法降级（`alg: none` / RS256→HS256）
- [ ] JWT 硬编码密钥（`secret` / `key` 等弱密钥 → 离线爆破）
- [ ] 服务版本差异（v1 鉴权 v2 不鉴权 / 旧版本接口仍可访问）
- [ ] 断路器（Hystrix / Resilience4j）配置泄露（`/actuator/hystrix.stream`）
- [ ] 断路器 dashboard 未授权（Hystrix Dashboard / Turbine）
- [ ] 分布式追踪未授权（Zipkin `:9411` / Jaeger `:16686` → 链路含请求体）
- [ ] 日志聚合未授权（Elasticsearch `:9200` / Kibana `:5601` / Loki `:3100`）
- [ ] 链路追踪 header 注入（traceId 被回显 → XSS / 注入）
- [ ] API 文档未授权（Swagger / Knife4j `/doc.html` → 接口枚举）
- [ ] 服务健康端点泄露（`/actuator/health` / `/actuator/info` → 组件版本 / 依赖）
- [ ] 配置中心密文未加密（数据库密码 / 第三方 key 明文存于配置）
