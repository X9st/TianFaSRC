# HTTP/2 专项攻击

> 多数 H2 攻击是 **DoS / 走私**；本篇只留 H2 独有、能落到数据/绕过的面：**h2c、伪头、H2→H1 降级**。  
> 请求走私（H2.CL/H2.TE/CL.0/CSD）走 `http-smuggling-test.md`；竞态单包走 `race-condition-test.md`。  
> 来源 class02 `http2-specific-attacks`；Rapid Reset/HPACK/server push 只作原理，**不执行 DoS**。  
> 写不写只认 `vuln-report-format.md`；只读 marker，不碰真实业务数据。

## 0. 先判：H2 能连 ≠ 洞 / 安全边界

| 现象 | 算成 | 不算 |
|---|---|---|
| `ALPN=h2` / 101 h2c | 协议线索 | 未绕过 |
| h2c 101 + 代理后 marker | h2c 绕过 | 只 101 |
| 伪头 path/authority 差 → admin marker | 路由/鉴权绕过 | 两边同解析 |
| H2→H1 头注入 → marker | 降级注入 | 只 400 |
| Rapid Reset/RST flood | DoS 原理 | 不做/不报 |
| HPACK/server push | 研究面 | 不实战 |

**安全边界：** 只在自己的测试连接/测试路径；h2c/伪头只读 marker；**不做 Rapid Reset、RST_STREAM 洪泛、PRIORITY 饥饿、HPACK 压缩 oracle 大批量请求**；不压测、不影响共享代理/其他用户；不读真实 admin/用户数据。  
**证据：** 101/ALPN + 代理前后 marker 差异 + 响应体；只 H2 支持不算。  
**假点：** 代理剥 `Upgrade`；后端不支 h2c；伪头两边同解析；H2 400/连接重置；只公网页面。

## 1. HTTP/2 攻击面

| 特性 | 面 |
|---|---|
| 二进制帧 | 帧级解析差、伪头 |
| HPACK | 压缩 oracle/表污染（研究） |
| 多路复用 | 单包竞态、RST flood（DoS） |
| Server Push | 缓存投毒（现代多禁用） |
| 伪头 `:method/:path/:authority/:scheme` | 注入、路由差、鉴权差 |
| H2→H1 降级 | CRLF/CL/TE/头大小写 |

## 2. h2c（HTTP/2 Cleartext）走私

### 2.1 原理

h2c 通过 HTTP/1.1 `Upgrade` 协商明文 H2。反代若盲目转发 `Upgrade: h2c`，后端 101 后，客户端与后端直接说 H2，反代退化成 TCP 隧道 → 代理的路径/WAF/限速/认证规则看不到 H2 帧。

### 2.2 探针

```bash
curl -v --http1.1 "https://target.com/" \
  -H "Upgrade: h2c" \
  -H "HTTP2-Settings: AAMAAABkAAQCAAAAAAIAAAAA" \
  -H "Connection: Upgrade, HTTP2-Settings"
```

- `101 Switching Protocols` → h2c 可能可用；`200/400/其他` → 不支持或被代理剥。  
- 只用代理本来拦的路径 + 只读 marker 验证，不直接打 admin 数据。

### 2.3 工具

```bash
# h2csmuggler：把代理拦住、后端可达的路径走 h2c
python3 h2csmuggler.py -x https://target.com/ --test
python3 h2csmuggler.py -x https://target.com/ -X GET -p /your-canary
```

**算成：** 代理直接访问 403/404，h2c 隧道后拿到后端 marker/真实业务 JSON。  
**假点：** 只 101 没后续；代理剥 Upgrade；后端不支 h2c；只公网首页；marker 是代理缓存。

## 3. 伪头注入 / 路由差

### 3.1 伪头

| 伪头 | H1 等价 |
|---|---|
| `:method` | 方法 |
| `:path` | URI |
| `:authority` | Host |
| `:scheme` | 协议 |

### 3.2 常见差

- **path 规范化：** `:path: /public/../admin` — 代理按 `/public/*` 放行，后端 normalize 成 `/admin`。  
- **重复 `:path`：** 代理取首 `/public`，后端取末 `/admin`（H2 规范禁止，但实现有差）。  
- **authority vs Host：** `:authority: public.target.com`，`host: admin.internal` — 代理按 authority 路由，后端按 Host。  
- **scheme：** `:scheme: http` 被后端当内网/非安全分支。

**打：** 只用自己的 H2 客户端（h2/nghttp2/Burp）构造**一条**请求，目标路径用代理拦住的 `/your-canary`；看响应 marker/状态差。  
**算成：** 代理前 403/404，H2 伪头后拿到后端 marker/业务 JSON。  
**假点：** 两边同解析；H2 400/重置；只公网页；只 `:path` 反射。

## 4. H2 → H1 降级问题

- **头值 CRLF：** H2 header value 里的 `\r\n` 在降级 H1 时可能变成新行 → 头注入。  
- **TE/CL：** H2 禁止 `transfer-encoding`，代理降级时可能透传 → H2.TE；CL 由帧长和头冲突 → H2.CL。  
- **头名大小写：** H2 要求小写，代理透传大写 `Transfer-Encoding` → 后端 H1 识别。  
- 这些属于 `http-smuggling-test.md` 的 H2.CL/H2.TE/CL.0；本篇只留识别，**不复述利用**。  
- 只用自己的连接 + marker；不污染共享连接/缓存。

## 5. Rapid Reset / 流滥用（只作原理，不执行）

- **CVE-2023-44487 Rapid Reset：** HEADERS 开流 → RST_STREAM 取消 → 高频重复；服务端为每流做工作但客户端不等响应 → CPU 放大。  
- **PRIORITY 饥饿：** exclusive+weight 抢占其他用户流。  
- **RST_STREAM 洪泛：** 连接/流资源耗尽。  
- **红线：** 不做、不压测、不报 DoS；只记录目标是否声明已修补。

## 6. HPACK / Server Push / 优先级（研究面）

- **HPACK CRIME/BREACH：** 压缩上下文 + 猜测 → 帧长 oracle；需要同连接大量请求，现代实现有缓解；不实战。  
- **Header table poisoning：** 动态表污染影响后续请求；研究为主。  
- **Server Push：** 现代浏览器/CDN 多禁用；只在明确启用时看缓存投毒，不空打。  
- **优先级：** DoS 面，不做。

## 7. 工具

| 工具 | 用途 |
|---|---|
| `h2csmuggler` | h2c 升级走私 |
| `http2smugl` | H2 特定 desync 探测 |
| `h2` (Python) | 帧构造 |
| `nghttp2` / `curl --http2` | H2 支持/h2c 探针 |
| Burp HTTP Request Smuggler | H2 变体辅助 |

## 8. 决策树

```
目标支持 H2?
├── ALPN=h2 / 101 h2c?
│   ├── 代理拦路径 + h2c 101 → 只读 marker 验证 h2c 绕过
│   └── 无 h2c → 伪头 path/authority 差
├── 伪头差?
│   ├── 代理前 403/404 + H2 后 marker → 路由/鉴权绕过
│   └── 两边同解析 → 停
├── H2→H1 降级?
│   └── 归 http-smuggling-test.md（H2.CL/H2.TE/CL.0）
└── Rapid Reset/HPACK/Push
    └── 只作原理，不做 DoS/大批量
```

## 9. 证据 / 假点 / 红线

| 算成 | 不算 |
|---|---|
| h2c 101 + 代理后 marker | 只 101 |
| 伪头后 admin/业务 marker | 只 H2 连接 |
| H2→H1 注入 marker | 只 400 |
| Rapid Reset | 不做/不报 |

**红线：** 只测试连接/路径；只读 marker；不做 Rapid Reset/RST flood/PRIORITY/HPACK 大批量；不影响共享代理/用户；不读真实 admin/用户数据；不压测。  
**报告：** 只认 `vuln-report-format`；写清 101/ALPN、代理前后差异、marker；只 H2 支持不写。
