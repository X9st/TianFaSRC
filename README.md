<p align="center">
  <img src="docs/assets/banner.svg" alt="天罚 TianFa" width="100%">
</p>

<h3 align="center">天道有衡，罪漏必罚</h3>

<p align="center"><b>自主漏洞挖掘 · 双图血缘 · 证据优先</b></p>

<p align="center">
  <img src="https://img.shields.io/badge/release-v0.1.3-3DD6C4?style=flat-square" alt="release">
  <img src="https://img.shields.io/badge/license-MIT-3DD6C4?style=flat-square" alt="MIT License">
  <img src="https://img.shields.io/github/stars/X9st/TianFaSRC?style=flat-square&logo=github&color=3DD6C4" alt="stars">
  <img src="https://img.shields.io/github/forks/X9st/TianFaSRC?style=flat-square&logo=github" alt="forks">
  <img src="https://img.shields.io/github/issues/X9st/TianFaSRC?style=flat-square&logo=github" alt="issues">
  <img src="https://img.shields.io/github/last-commit/X9st/TianFaSRC?style=flat-square" alt="last commit">
  <a href="https://src.sjtu.edu.cn/profile/49059/"><img src="https://img.shields.io/badge/EDUSRC-主页-3DD6C4?style=flat-square" alt="EDUSRC profile"></a>
</p>

<p align="center">
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go">
  <img src="https://img.shields.io/badge/Next.js-16-000000?style=flat-square&logo=nextdotjs&logoColor=white" alt="Next.js">
  <img src="https://img.shields.io/badge/PostgreSQL-16-4169E1?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL">
  <img src="https://img.shields.io/badge/Docker-Compose%20v2-2496ED?style=flat-square&logo=docker&logoColor=white" alt="Docker">
  <img src="https://img.shields.io/badge/status-v0.1.3-F2B84B?style=flat-square" alt="status">
</p>

<p align="center">
  <a href="https://src.sjtu.edu.cn/profile/49059/"><b>EDUSRC 主页</b></a> · 三个月到达「网络安全专家」
</p>

<p align="center">
  <a href="#这是什么">这是什么</a> ·
  <a href="#架构设计与创新">架构设计与创新</a> ·
  <a href="#界面">界面</a> ·
  <a href="#一次任务如何推进">任务推进</a> ·
  <a href="#漏洞挖掘能力">漏洞挖掘能力</a> ·
  <a href="#一条链">一条链</a> ·
  <a href="#系统架构">系统架构</a> ·
  <a href="#快速开始">快速开始</a> ·
  <a href="#配置">配置</a> ·
  <a href="#安全边界">安全边界</a>
</p>

---

> [!WARNING]
> **只测你已经获得书面授权的目标。** 平台在工具边界强制 Scope，但授权判断由使用者负责。未授权使用后果自负。

---

## 这是什么

**天罚（TianFa）** 是一套面向授权安全团队的自主漏洞挖掘平台。

你给出目标与 Scope：Decomposer 拆解目标，Planner 决定方向，多个 Worker 并行调用真实工具。资产、探索、流量、漏洞线索与证据被写进同一条可追溯、可恢复的链路。

<p align="center">
  <img src="docs/assets/ui-overview.png" alt="天罚工作台：左侧功能栏与挖掘总览" width="100%">
</p>

<p align="center"><sub>挖掘总览：任务与线索指标、资产 → 探索 → 证据 → 复测的完整链路</sub></p>

工作台以任务为中心：左侧导航默认展开显示中文释义，也可以收起为图标栏；任务、方向、证据、报告与设置在同一页切换，深浅色主题在首屏绘制前生效。

天罚的落点是三件事：

- **挖得动**：HTTP、命令沙箱、真实浏览器、源码快照、流量回看、资产富化，六类通道覆盖黑盒与白盒。
- **说得清**：每个结论都能追到目标、资产、Intent、Agent Run、ToolCall 和原始请求响应。
- **管得住**：Scope 在连接前判定，预算按方向下发，越界与超额由服务端拒绝，不依赖模型自觉。

---

## 架构设计与创新

授权测试里最难处理的不是“发不出请求”，而是三件事同时存在：结论必须能被别人复核，模型的判断会随证据改变，而执行边界又不能靠模型自觉。天罚的架构围绕这三件事组织，下面每一项都说明它解决什么问题、用什么机制解决。

### 可追溯的证据链与双图血缘

一次任务里模型会给出大量判断，其中多数无法复核。如果结论与请求之间没有强绑定，“挖到了”和“编出来了”在外观上没有区别。

天罚把证据拆成两级：`Exchange` 保存原始请求与响应，`Artifact` 保存截图、源码片段与正文的哈希引用。`finding.report` 只接受同一 Run 内的真实观察，跨轮或跨任务的观察不参与绑定；普通流量可以按保留策略清理，已绑定的证据不受影响。

资产图与探索图分离存放。资产图只记客观事实——域名、IP、服务、端点、证书；探索图记推理过程——假设、尝试、排除。Planner 读推理层做决策，不会把“猜的”写成“已知的”；Finding 同时引用两层，可以回看它建立在哪个事实之上。

实现见 [架构](docs/architecture.md) 3.2 与 [需求](docs/requirements.md) 3.4。

### 多视角规划与方向级预算

单一视角的规划容易收敛到同一种打法，而复杂目标需要几种假设竞争有限的执行资源。

Decomposer 拆解目标；Planner 每轮先用只读工具查看当前图与事实，再一次性提交计划；反向假设（`counter_planner`）与业务场景（`business_logic`）作为独立角色并行产出候选。三者的产出统一转成带来源、依赖与停止条件的 Intent，进入同一执行队列，调度按来源份额与等待时间领取。

预算按方向下发：每个 Worker Run 拥有独立的模型回合、工具次数、Token 与时长，产生新流量、新端点或新 Finding 时按证据增量续期。任务级再叠方向数（`max_intents`，默认 50）与墙钟（默认 24h）两道硬边界。

实现见 [架构](docs/architecture.md) 4.3 与 [需求](docs/requirements.md) 4.3。

### 终止语义：13 类原因驱动下一步

只区分“完成”和“失败”会让 Planner 在下一轮做错决定。预算耗尽的方向值得重派，越界被拒的方向永远不该重试，模型故障说明不了目标不可行。

每个方向结束时写入 `terminal_reason`，共 13 类：`completed`、`max_turns`、`budget_denied`、`timeout`、`model_error`、`prompt_too_long`、`approval_pending`、`out_of_scope`、`tool_blocked`、`tool_unsupported`、`interrupted`、`stopped`、`paused`。规划上下文只列本任务实际出现过的原因，并附对应处置建议——重派、换法还是放弃。

截止时间不产生“暂停”这种中间态。到点进入 `settling`：停派新方向、等在跑方向写回、最后一轮只允许证明或停止，随后落 `completed` 或 `timeout`。操作者可用 `:extend` 追加时限或方向额度，收尾中的任务延长后自动撤销收尾、重开被截止停掉的方向。

实现见 [需求](docs/requirements.md) 4.5。

### 独立复核与人工确认

模型自己复核自己，等于没有复核。

发现进入复核时另开一个意图，用不同上下文重新取证；确认结果必须引用新取得的基线、证明与负对照三条事实，原始发现不能充当自己的证据。两次复核仍未通过则置 `unverifiable`，不阻塞任务收尾。最终是否成立由人确认，机器只负责把证据整理到可判断的程度。

实现见 [需求](docs/requirements.md) 4.4。

### 经验复用：方法可以借，结论不能借

一次测试里真正值钱的不是某个漏洞，而是“这类业务怎么打”的方法。可如果把上次的结论直接搬过来，下一个目标就变成了凭空的推断。

天罚只沉淀可迁移的方法：已验证的发现连同适用条件、成功条件、失败条件与至少两步操作一起入库，目标地址、凭据与会话正文在入库前被过滤掉。新任务开始时，匹配到的条目以参考形式同时投给 Planner 与 Worker。

采用不是点一下就行。Worker 必须先写一条本方向产出的 confirmed fact，证明这条经验的前提在当前目标成立，才能 `adopt`；没有这条事实，采用会被拒绝。采用之后要用本次取得的新证据回填结果——判定 `helpful` 需要 baseline、proof、control 三条互不相同、且晚于采用时间的证据。

反证同样留痕：判定为 `contradicted` 时，原因写进条目，下一次投递会带上；三个不同任务都反证，条目转人工复核，操作员也可以直接停用。

实现见 [需求](docs/requirements.md) 3.5 与 [架构](docs/architecture.md) 4.6。

### 执行边界：Scope 与隔离

如果模型先看到目标、代理后拦截，中间那段窗口就是越界真正发生的地方。

Scope 在调度器与出口代理两处校验，DNS 解析结果与重定向后的连接地址再次校验；命令在一次性容器内执行（非 root、只读根、无宿主网络、无 Docker Socket），浏览器为每 Run 独立的 Playwright MCP sidecar，身份按精确 Origin 由代理注入。拒绝发生在建立连接之前，而不是连接之后。

实现见 [架构](docs/architecture.md) 7 与 [运维](docs/operations.md)。

### 上下文治理：图摘要与冷热分层

长任务的上下文随轮次线性膨胀。等到接近窗口上限才压缩，压缩本身就成了新的风险点——压掉的可能是正要用的证据。

事实折叠为图级摘要，最近事实保留原文，`digest.expand` 可按需展开；更早的消息由后台压成一条 digest，每 Run 每分钟一次，事务级 advisory lock 防并发，请求路径只做替换。替换边界若会拆散一次工具调用与它的结果，直接放弃并回退到截断阶梯，不冒被 Provider 拒绝的风险。

实现见 [架构](docs/architecture.md) 4.3。

工具面当前覆盖 HTTP、命令沙箱、浏览器、源码与流量回看；二进制逆向不在工具面内，相关需求走源码快照与外部工具接入。

---

## 界面

<p align="center">
  <img src="docs/assets/ui-tasks.png" alt="任务列表" width="100%">
</p>

<p align="center"><sub>任务列表：运行中、已完成、超时、暂停分列；超时是独立终态，不混进暂停</sub></p>

<p align="center">
  <img src="docs/assets/ui-task-detail.png" alt="任务详情" width="100%">
</p>

<p align="center"><sub>任务详情：左栏方向、中栏执行流、右栏检查器；可展开任一轮发给模型的完整上下文与工具结果</sub></p>

<p align="center">
  <img src="docs/assets/ui-assets.png" alt="资产库" width="100%">
</p>

<p align="center"><sub>资产库：域名 / IP / 服务 / 端点按层级挂载，标注来源任务与置信度，跨任务按 Scope 复用</sub></p>

<p align="center">
  <img src="docs/assets/ui-traffic.png" alt="流量" width="100%">
</p>

<p align="center"><sub>流量：方法、路径、状态码、响应体量与耗时；正文默认不加载，按需回读</sub></p>

<p align="center">
  <img src="docs/assets/ui-findings.png" alt="漏洞与证据" width="100%">
</p>

<p align="center"><sub>复核队列：待复核线索按任务收敛，详情区绑定请求、截图与源码行</sub></p>

---

## 漏洞挖掘能力

天罚把一次挖掘拆成可验证的闭环，每一环都有对应的工具与证据落点。

```mermaid
flowchart LR
    R["侦察<br/>HTTP · 浏览器 · 命令 · 源码 · 流量"] --> H["假设<br/>discovery.plan"]
    H --> P["最小验证<br/>基线 / 探针 / 负对照"]
    P --> E["证据<br/>traffic · artifact"]
    E --> F["Finding<br/>同 Run 观察 + 人工复核"]
    F --> T["复测<br/>新旧观察对照"]
    T --> D["报告<br/>JSON / Markdown / 证据 ZIP"]
```

| 环节 | 平台提供什么 | 约束在哪 |
| --- | --- | --- |
| **侦察** | `http.*` 受控请求、`bash.run` 隔离命令、`browser.*` 真实浏览器、`source.*` 源码快照、`traffic.*` 流量回看、`asset.*` 资产图与富化 | 每次请求过 Scope；命令与浏览器在一次性容器内 |
| **假设** | `discovery.plan` 按漏洞族生成候选与三步验证路径；`discovery.compare` 对比基线、探针、负对照 | 结论只有 `inconclusive` / `review_required`，不自动确认 |
| **最小验证** | 单次请求、同源重放、受控 SSRF 回调、参数级覆盖矩阵 | 请求额度、身份、路径前缀由服务端逐次判定 |
| **证据** | 流量自动入库并归属到 Run / ToolCall / Intent；命令输出与响应正文落内容寻址 Blob | `finding.report` 要求同 Run 的真实观察，证据绑定后不可篡改 |
| **复核与复测** | Finding 绑定截图、源码行号、流量与 Blob 哈希；支持人工复核、一键复测与新旧对照 | 只有人工确认后才进入已确认漏洞 |
| **报告** | JSON、Markdown、证据 ZIP 导出，按任务与 Finding 组织 | 报告内容来自已绑定证据，不重新生成结论 |

上表的约束全部由服务端执行，不依赖模型自觉：Scope 在连接前判定，证据绑定后不可改写，复核未通过不进已确认。设计动机与实现位置见上一节。

---

## 一条链

<p align="center">
  <img src="docs/assets/readme-hero.svg" alt="Intent → Run → ToolCall → Exchange → Artifact → Finding" width="100%">
</p>

| 环节 | 留下什么 | 为什么需要 |
| --- | --- | --- |
| **Intent** | 方向、依赖、优先级 | 可暂停、可纠偏，而不是只有一个总目标 |
| **Run** | 独立预算与工作区 | 一个方向失败，不污染其他方向 |
| **ToolCall** | 工具、参数、调用者 | 知道是谁、在什么时候、做了什么 |
| **Exchange** | 原始请求与响应 | 结论不靠模型复述，直接回读 |
| **Artifact** | 截图 / 源码 / 正文，哈希校验 | 普通流量可删，已绑定证据不受影响 |
| **Finding** | 证据引用 + 复核状态 | 人工确认后，才成为已确认漏洞 |

---

## 一次任务如何推进

以“检查两个测试账号之间的订单访问边界”为例。

创建任务时填入目标入口、两个测试身份与允许范围。Decomposer 先把目标拆成可验证的方向：确认登录态、枚举订单接口、比较同一对象在不同身份下的返回。Planner 每轮先读图与事实，再决定这一轮派哪几条。

第一个 Worker 以身份 A 读取订单 1001，第二个以身份 B 读取同一订单。两次请求都经出口代理，Scope 在连接前校验，原始请求响应进入流量与证据。若 B 拿到了 A 的数据，这条观察被写成事实并触发 Finding 草稿；若没有，该方向以 `completed` 结束，Planner 换下一组参数。

发现进入复核时另开意图，用不同路径重取三条事实。通过后进入待确认队列，由人确认。整个过程可以随时暂停、追加约束；截止时间到达时进入收尾，把已确认结论与未覆盖范围一并落进报告。

---

## 系统架构

```mermaid
flowchart TB
    UI["Next.js 工作台"] --> API["Go API<br/>鉴权 · 审计 · 报告"]
    API --> ORCH["Agent 编排"]

    ORCH --> DEC["Decomposer"]
    ORCH --> PLAN["Planner<br/>只读工具 + 侦察"]
    ORCH --> WK["Worker × N"]

    WK --> DISP["工具调度器<br/>Schema · Scope · 预算 · 幂等"]
    DISP --> HTTP["http.*"]
    DISP --> BASH["bash.run 沙箱"]
    DISP --> BR["browser.* MCP"]
    DISP --> SRC["source.* 快照"]
    DISP --> MCP["自定义 MCP"]

    HTTP --> EGRESS["egressd 记录代理"]
    BASH --> EGRESS
    BR --> EGRESS
    EGRESS --> TARGET["授权目标"]

    DISP --> PG[("PostgreSQL<br/>任务 · 图 · 流量元数据")]
    EGRESS --> BLOB[("内容寻址 Blob<br/>请求 · 响应 · 截图")]
    ORCH --> PG
    UI --> PG
```

| 层 | 位置 | 职责 |
| --- | --- | --- |
| 工作台 | `web/`、`internal/api` | 任务、图、流量、证据、报告、审计 |
| 编排 | `internal/agent` | Decomposer / Planner / Worker、预算、续跑、摘要 |
| 工具 | `internal/tool` | Schema、Scope、幂等、结果归档 |
| 出口 | `cmd/egressd`、`internal/recordproxy` | 唯一出口、逐请求授权、流量归属 |
| 隔离 | `internal/sandbox`、`internal/browsermcp` | 一次性容器与 Playwright sidecar |
| 策略 | `internal/policy` | Allow / Deny、私网保护、端口与路径前缀 |
| 数据 | `internal/store/postgres` | 迁移、事务、图查询、审计 |
| 密钥 | `internal/secret` | API Key / HTTP 身份加密，主密钥独立 |

---

## 能力

| | |
| --- | --- |
| **Planner 自主编排** | 根据目标与图事件派发 Intent，支持 Todo 依赖、Lead 回流、人工纠偏与暂停恢复 |
| **多 Worker 并行** | 每个方向独立 Run、独立预算；一个方向失败不影响其他方向 |
| **双图血缘** | 资产图存客观事实，探索图存推理过程；Finding 可回看 Run、ToolCall 与证据 |
| **工具边界即安全边界** | Scope 在调度器与记录代理双重校验；DNS、重定向后的连接地址重新校验 |
| **证据不可变** | 内容寻址 Blob + 哈希校验；删除普通流量不破坏已绑定证据 |
| **真实浏览器** | 每 Run 一个 Playwright MCP sidecar，认证身份按 Origin 注入，截图直接成为 Finding 证据 |
| **隔离命令执行** | 每 Run 一次性容器：非 root、只读根、无宿主网络，流量仍经代理录制 |
| **流量正文检索** | `traffic.search` / `blob` 分块读取原始请求响应，不靠模型记忆复述 |
| **源码快照** | ZIP 导入、字面检索、声明/调用定位、行号 + 哈希引用、快照 diff |
| **断点续跑** | 预算耗尽先收尾；新 Run 载入上次结论、事实、已测端点与未决线索 |
| **上下文有界** | 事实折叠成图级摘要，最近事实保原文，`digest.expand` 可展开 |
| **模型主备** | Profile 链故障转移，单 Key 配额耗尽不终止任务 |
| **统一工作台** | 任务、方向、证据、报告、设置收敛在同一页；左侧导航可展开/收起，深浅色主题记忆 |
| **复核工作区** | `/findings/` 队列 + 详情：证据绑定与排序、源码引用、截图、复测、报告导出 |
| **高级配置** | 设置页管理 Scope、约束、模型链、Agent 角色子链、源码快照、记录代理与 HTTP 身份 |
| **任务级硬上限** | 方向数与墙钟在服务端强制，达到后拒绝新方向；Token 越线只发一次告警事件 |
| **可延长** | `:extend` 为运行中任务追加时限或方向额度；收尾中的任务延长后自动撤销收尾并重开被截止停掉的方向 |
| **终止原因** | 13 类终态原因（`max_turns` / `budget_denied` / `timeout` / `out_of_scope` …），Planner 据此决定重派、换法还是放弃 |
| **资产复用** | `asset.query` 以只读过滤表达式选目标，并复用同组织内落在当前 Scope 的历史资产 |
| **基准评测** | `cmd/bench` 对固定用例集计算召回、精确率、误报、成本与时长，可作 CI 门禁 |

---

## 快速开始

> [!TIP]
> 只需要 **Docker + Docker Compose v2**。启用浏览器与命令沙箱建议 8 vCPU / 16 GB；只用 HTTP 工具 4 vCPU / 8 GB 足够。

```bash
git clone https://github.com/X9st/TianFaSRC.git
cd TianFaSRC
docker compose up -d --build
```

首次构建约 3–8 分钟。完成后访问 <http://localhost:8080>，初始化管理员：

```bash
docker compose exec app tianfa-server init-admin
```

设置邮箱与至少 12 字节的密码，然后登录 `/login/`。

### 配置模型

进入 `/models/`：

1. 新建 Profile，填 Base URL、模型名、API Key；
2. 设置默认主备链（至少一个可用）；
3. 没有可用模型链时，任务会拒绝启动，不会假装在跑。

### 健康检查

```bash
curl http://localhost:8080/health/live
curl http://localhost:8080/health/ready
```

`ready` 同时检查数据库、Blob 与工作区。

### 可选能力

```bash
# 命令沙箱（bash.run）
docker build -f Dockerfile.agent -t tianfa-agent:latest .

# Playwright MCP 浏览器（browser.*）
docker build -f Dockerfile.browser-mcp -t tianfa-browser-mcp:latest .

# 本地隔离靶场（Juice Shop + 出口代理）
docker compose -f compose.yaml -f compose.lab.yaml up -d
```

不构建对应镜像时，相关工具会自动从模型工具列表中隐藏。

### 端口被占用

```bash
TIANFA_HOST_PORT=18080 docker compose up -d
```

访问 <http://localhost:18080>。生产环境务必放在 HTTPS 反向代理后。

### 创建任务

登录后进入 `/tasks/` → 新建任务：

| 字段 | 填什么 | 说明 |
| --- | --- | --- |
| **目标** | 可验证的目标描述 | 例如“测试 gateway 的包裹查询接口” |
| **Scope** | 至少一条 Allow | 域名或 CIDR；Deny 优先于 Allow |
| **策略模式** | autonomous / 需审批 | 越界请求会被代理直接拒绝 |
| **Worker 并发** | 1–N | 模型配额有限时先压低 |
| **模型路由** | 默认主备链或指定 Profile | 失败会按链切换 |
| **截止时间** | 留空按 24h 封顶 | 到点进入收尾；可用 `:extend` 追加，不必重跑 |
| **方向上限** | 默认 50 | 达到后拒绝新方向，只接受证明、停止与纠偏 |

启动后先看 Planner 的方向是否合理，再看第一个 ToolCall 有没有打到预期端点。方向错了就停，比跑到预算耗尽再回看便宜。

---

## 配置

<details>
<summary><b>常用环境变量</b></summary>

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `TIANFA_HOST_PORT` | `8080` | 控制台端口 |
| `TIANFA_PROXY_HOST_PORT` | `8081` | 记录代理，仅绑定 `127.0.0.1` |
| `TIANFA_DATA_HOST_PATH` | `./data` | 数据库之外的持久数据（Blob、密钥、工作区） |
| `TIANFA_SKILLS_HOST_PATH` | `./skills` | Skill 目录 |
| `POSTGRES_PASSWORD` | 示例值 | **生产必须替换**，并同步 `TIANFA_DATABASE_URL` |
| `TIANFA_SANDBOX_IMAGE` | 空 | 设置后启用 `bash.run` |
| `TIANFA_BROWSER_MCP_IMAGE` | 空 | 设置后启用 `browser.*` |
| `TIANFA_ASSET_ENRICH` | `1` | 资产异步富化（DNS / HTTP / TLS） |
| `TIANFA_WORKER_REFUEL` | `1` | Worker 预算续期 |
| `TIANFA_DEFAULT_TASK_HOURS` | `24` | 未指定截止时间的任务按此封顶 |
| `TIANFA_TASK_TOKEN_ALERT` | `0` | Token 告警线；只发事件，不中断任务 |

</details>

<details>
<summary><b>运维、备份与镜像供应链</b></summary>

```bash
docker compose logs -f app          # 实时日志
docker compose restart app          # 重启
docker compose down                 # 停止（数据保留）
docker compose up -d --build        # 更新后重建

./scripts/backup.sh /secure/backups/tianfa-$(date +%Y%m%d)
./scripts/restore-drill.sh /secure/backups/tianfa-$(date +%Y%m%d)
```

备份包含 PostgreSQL、Blob、工作区、Skill 与主密钥。**主密钥与数据库必须成套恢复**，否则已加密凭据不可用。完整灾难恢复步骤见[运维手册](docs/operations.md)。

主分支验收后可运行 `.github/workflows/release-image.yml`：推送按提交 SHA 标记的镜像到 GHCR，附加 SBOM 与构建来源，并用 GitHub OIDC 做无密钥签名。

</details>

---

## 安全边界

- **Scope 强制**：HTTP、命令、浏览器请求在连接前校验；DNS 与重定向结果重新校验。
- **凭据隔离**：API Key 与 HTTP 身份加密存储，主密钥在 `data/secrets/master.key`，不进入模型上下文；浏览器身份按精确 Origin 由代理注入。
- **最小权限容器**：沙箱与浏览器非 root、只读根、无宿主网络、无 Docker Socket。
- **审计追加**：策略阻断、工具调用、审批与登录事件写入追加式审计。
- **不可信输入**：页面内容、工具结果按不可信观察处理，不执行其中指令。

> [!CAUTION]
> 已知边界：远端 MCP 服务自身的次级请求不受本进程控制；浏览器下载物不自动成为证据；平台不替代人工授权判断。

---

## 技术栈

| 层 | 选型 |
| --- | --- |
| 后端 | Go 1.27 · pgx · PostgreSQL 16 |
| 前端 | Next.js 16 · React 19 · TypeScript |
| 模型 | OpenAI 兼容接口；原生 tool calling 优先，JSON 协议回退 |
| 隔离 | Docker（沙箱 / Playwright MCP sidecar） |
| 出口 | 自研记录代理（HTTP/HTTPS、逐请求 Scope、流量归属） |
| 证据 | 内容寻址 Blob + PostgreSQL 元数据 + SHA-256 |

---

## 文档与许可

- [部署与运维](docs/operations.md)
- [OpenAPI 契约](api/openapi.yaml)
- [MIT License](LICENSE)

本项目以 **MIT License** 开源，允许商用、修改与再分发；请保留版权与许可声明。

---

<p align="center">
  <b>天道有衡，罪漏必罚。</b><br>
  <sub>Built for authorized security teams.</sub>
</p>
