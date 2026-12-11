<p align="center">
  <img src="docs/assets/banner.svg" alt="天罚 TianFa" width="100%">
</p>

<h3 align="center">天道有衡，罪漏必罚</h3>

<p align="center"><b>面向授权安全团队的自动化漏洞挖掘平台</b></p>

<p align="center">
  <img src="https://img.shields.io/badge/release-v0.2.0-3DD6C4?style=flat-square" alt="release">
  <img src="https://img.shields.io/badge/license-MIT-3DD6C4?style=flat-square" alt="MIT License">
  <img src="https://img.shields.io/badge/Go-1.27-00ADD8?style=flat-square&logo=go&logoColor=white" alt="Go">
  <img src="https://img.shields.io/badge/Next.js-16-000000?style=flat-square&logo=nextdotjs&logoColor=white" alt="Next.js">
  <img src="https://img.shields.io/badge/PostgreSQL-16-4169E1?style=flat-square&logo=postgresql&logoColor=white" alt="PostgreSQL">
  <a href="https://src.sjtu.edu.cn/profile/49059/"><img src="https://img.shields.io/badge/EDUSRC-主页-3DD6C4?style=flat-square" alt="EDUSRC profile"></a>
</p>

---

> [!WARNING]
> 仅限已获得书面授权的测试目标。平台在工具边界强制执行 Scope，授权判断由使用者负责。

---

## 名称与定位

"天罚"取自「天道有衡，罪漏必罚」，核心要求是每一条结论都应有据可查。

天罚是一套自主漏洞挖掘平台。使用者提供目标、授权范围与待验证的业务假设，平台负责拆解验证方向、调度执行、调用真实工具采集证据，并输出可复核的结论与完整证据链。适用于资产规模大、人工排查成本高，或需要多人交接与复盘的授权测试场景。

<p align="center">
  <img src="docs/assets/ui-overview.png" alt="天罚工作台" width="100%">
</p>

<p align="center"><sub>工作台：任务进度、资产覆盖、探索血缘与证据位于同一时间线</sub></p>

---

## 工作原理

使用者提交目标与 Scope，并描述需要验证的问题，例如"订单接口在切换账号后是否仍可访问他人数据"。平台将问题拆分为若干可独立验证的方向，由不同执行者并行推进：HTTP 请求、真实浏览器、命令沙箱、源码检索均在其列。

任务结束后，输出包含两部分：结论本身，以及结论的完整来源——对应的运行、工具调用、原始请求与响应。第三方可据此复现，也可据此指出推导过程中的具体错误。

典型使用场景：

- 资产数量大、人工无法逐一覆盖，需要先筛选出可疑业务面；
- 已有初步怀疑，需要补齐基线、验证、对照三类请求，而非单一结论；
- 团队交接、复盘或出具报告，需要完整且不可篡改的证据链。

<p align="center">
  <img src="docs/assets/v2-workbench-showcase.svg" alt="工作台核心交互" width="100%">
</p>

---

## 架构设计

授权测试的主要难点集中在三处：结论需要可复核、模型判断会随证据变化、执行边界不能依赖模型自律。平台架构围绕这三点设计。

```mermaid
flowchart TB
    UI["工作台 Next.js<br/>任务 · 双图 · 证据 · 报告"] --> API["Go API<br/>鉴权 · 审计 · 旁路问答"]
    API --> ORCH["编排<br/>规划 / 执行 / 预算 / 续跑"]

    ORCH --> PLAN["规划者<br/>读取图谱与事实，决定本轮方向"]
    ORCH --> WK["执行者 × N<br/>每个方向独立运行"]

    PLAN --> KB["内置知识库<br/>按场景检索，按行号精读"]
    WK --> DISP["工具调度<br/>参数校验 · Scope · 额度 · 大输出落盘"]
    DISP --> HTTP["HTTP 请求"]
    DISP --> BASH["命令沙箱"]
    DISP --> BR["真实浏览器"]
    DISP --> SRC["源码快照"]
    DISP --> CRAWL["受控测绘与语义差分"]

    HTTP --> EGRESS["出口代理<br/>连接前校验 + 全量录制"]
    BASH --> EGRESS
    BR --> EGRESS
    CRAWL --> EGRESS
    EGRESS --> TARGET["授权目标"]

    DISP --> PG[("PostgreSQL<br/>任务 · 双图 · 流量元数据")]
    EGRESS --> BLOB[("内容寻址存储<br/>请求 · 响应 · 截图")]
```

### 证据模型

平台不将模型输出视为证据，只接受两类材料：原始请求与响应（Exchange），以及带哈希的附件（Artifact，包括截图、源码片段与命令输出）。

漏洞提报仅接受同一次运行中实际产生的观察，跨轮次、跨任务的观察不参与绑定。证据绑定后不可修改；普通流量可按保留策略清理，已绑定的证据不受影响。该约束用于保证结论可回溯至原始现场。

### 双图分离

资产图存储客观事实：域名、IP、服务、端点、证书。
探索图存储推理过程：假设、尝试、排除理由与放弃原因。

规划者基于探索图决策，避免将推测计为已知；每个漏洞同时引用两层节点，可回看其依据的事实。两类信息分离存储，防止推理内容污染事实层。

### 多角色规划与反向验证

目标拆解、方向规划、反向质疑、业务场景分析由独立角色分别产出，统一转换为带依赖关系与停止条件的方向，进入同一执行队列。

单一视角容易收敛于固定打法。独立反向角色用于检查"未发现问题"是否源于身份未切换、状态未覆盖或验证方法单一，从而降低漏报。

### 预算与执行边界

每个方向独立计时与计数；产生新增流量、端点或线索时可续期。任务层面另设方向数量与截止时间两道限制。

执行边界由服务端判定：Scope 在调度器与出口代理两处校验，DNS 解析结果及重定向后的连接地址再次校验；命令在一次性容器内执行（非 root、只读根、无宿主网络）；浏览器按运行隔离，登录身份按来源注入。越界请求在建立连接前被拒绝。

### 中断、续跑与收尾

部署、重启或额度耗尽不消耗方向的重试额度。新的运行会载入此前的结论、事实、已测端点与未决问题，从中断处继续。

到达截止时间后进入收尾：停止派发新方向，等待在跑方向写回证据，最后一轮仅允许证明或停止，随后落定任务状态。

### 知识检索

内置 148 个文件的实战资料：60 篇技法文档、13 份规则、6 条验证链、16 张检查表、397 条正负语料。资料不整体注入上下文，模型按技术栈与场景检索章节，再按行号精读。

---

## 优势特点

平台重点解决复杂业务测试中的四个问题。

**一、经验复用受证据约束。**
测试中有效的方法与失败原因，连同适用条件一并记录。后续遇到相似业务可参考，但必须在本目标重新取证；若旧经验不成立，可纠正或停用。方法可迁移，结论不可直接复用。

**二、业务链路可持续跟踪。**
独立角色持续跟踪身份、权限与业务流程，例如从下单、支付到退款与权益变化，检查切换身份或调整操作顺序后的行为差异。暂缺账号或前置条件的步骤会被保留，待条件具备后继续。

**三、资源投入由线索驱动。**
多个执行者共享任务与发现，系统依据新线索、重复次数与执行耗时调整投入，减少重复路径，使能够推进后续业务的关键线索优先获得资源。

**四、存在独立的反证与复核机制。**
反向角色专门检查现有判断的覆盖盲区；被质疑的结论需重新执行独立复核，并以新取得的证据作为判断依据。

具体能力：

| 特点 | 具体表现 |
| --- | --- |
| 证据可复核 | 结论绑定原始请求响应与附件哈希，报告可一键复制复现用 `curl` |
| 双图血缘 | 客观资产与推理过程分离，漏洞可追溯至资产、方向、运行与工具调用 |
| 边界由服务端执行 | Scope 双处校验，DNS 与重定向再校验，越界在连接前拒绝 |
| 隔离执行 | 命令与浏览器运行于一次性容器，非 root、只读根、无宿主网络 |
| 真实浏览器 | 每个运行独立浏览器，支持登录与验证码人工接管，截图直接作为证据 |
| 断点续跑 | 中断不计失败，预算可续，重启后从未完成处继续 |
| 成本有上限 | 单方向默认 30 分钟（可配置），任务级另设方向数与截止时间 |
| 可观测 | `/metrics` 暴露工具失败率、运行时长、沙箱启动、登录限速等指标 |

---

## 快速开始

环境要求：**Docker + Docker Compose v2**。启用浏览器与命令沙箱建议 8 vCPU / 16 GB；仅使用 HTTP 工具时 4 vCPU / 8 GB 即可。

```bash
git clone https://github.com/X9st/TianFaSRC.git
cd TianFaSRC
# 需要沙箱与浏览器联网（egress 出口代理）时带 profile
docker compose --profile sandbox up -d --build
docker compose exec app tianfa-server init-admin
```

首次构建约 3–8 分钟。完成后访问 <http://localhost:8080>，使用初始化的邮箱与密码登录。

进入 `/models/` 配置模型：Base URL、模型名、API Key，并设置默认主备链。没有可用模型时任务会拒绝启动。

进入 `/tasks/` 新建任务：粘贴目标 URL 或 `curl` 可自动解析 Scope；填写待验证目标与截止时间后启动。建议先检查第一轮方向是否合理，再确认首个请求是否命中预期端点。

<details>
<summary><b>可选能力与环境变量</b></summary>

```bash
docker build -f Dockerfile.agent -t tianfa-agent:latest .          # 命令沙箱
docker compose -f compose.yaml -f compose.lab.yaml up -d           # 本地靶场
```

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `TIANFA_HOST_PORT` | `8080` | 控制台端口 |
| `TIANFA_DATA_HOST_PATH` | `./data` | Blob、密钥、工作区等持久数据 |
| `POSTGRES_PASSWORD` | 示例值 | 生产环境必须替换 |
| `TIANFA_SANDBOX_IMAGE` | 空 | 设置后启用命令沙箱 |
| `TIANFA_WORKER_RUN_SECONDS` | `1800` | 单个方向的时长上限 |
| `TIANFA_WORKER_MAX_TURNS` | `0` | 轮次上限，0 表示不限 |
| `TIANFA_DEFAULT_TASK_HOURS` | `24` | 未指定截止时间时的任务上限 |
| `TIANFA_MESSAGE_RETENTION_DAYS` | `30` | 会话消息保留天数，0 关闭清理 |

</details>

<details>
<summary><b>界面一览</b></summary>

<p align="center"><img src="docs/assets/ui-tasks.png" alt="任务列表" width="100%"></p>
<p align="center"><sub>任务列表：按阶段分类、折叠分组、批量暂停/恢复/归档</sub></p>

<p align="center"><img src="docs/assets/ui-findings.png" alt="漏洞与证据" width="100%"></p>
<p align="center"><sub>复核工作区：基线 / 证明 / 对照三栏差分，绑定原始流量与截图，人工确认后出报告</sub></p>

<p align="center"><img src="docs/assets/ui-browser-tab.png" alt="浏览器接管" width="100%"></p>
<p align="center"><sub>浏览器接管：遇到验证码或多步登录时由人工接管同一页面，交还后继续执行</sub></p>

</details>

---

## 安全边界

- Scope 在连接前强制校验，DNS 解析与重定向结果再次校验。
- API Key 与登录身份加密存储，不进入模型上下文。
- 沙箱与浏览器均为最小权限容器：非 root、只读根、无宿主网络、无 Docker Socket。
- 策略阻断、工具调用、审批与登录事件写入追加式审计。
- 页面内容与工具输出按不可信输入处理，不执行其中指令。

已知边界：外部 MCP 服务自身的次级请求不受本进程控制；浏览器下载内容不会自动成为证据；平台不替代人工授权判断。

---

## 参考与致谢

部分设计参考了公开项目与社区实践，其中 ARTeX 的预算与收尾模型直接影响了本项目的运行时长与结算方式；其余参考来自公开代码、技术文档与测试过程中积累的失败案例。

项目以 MIT License 开源，可用于部署、研究、修改与扩展；问题与改进建议可直接提交 Issue。

## 文档

- [架构说明](docs/architecture.md)
- [部署与运维](docs/operations.md)
- [OpenAPI 契约](api/openapi.yaml)
- [变更记录（2026-12）](docs/reviews/2026-12-11-change-log.md)
- [MIT License](LICENSE)

---

<p align="center">
  <b>天道有衡，罪漏必罚。</b><br>
  <sub>Built for authorized security teams.</sub>
</p>
