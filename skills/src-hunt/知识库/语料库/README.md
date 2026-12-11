# 语料库（结构化经验，可检索）

> 定位：把"某目标的教训"变成"下一个同类目标能直接查的条目"。**不是案例故事**，是 `type/value/notes/source/tags` 五字段的检索单元。
> 来源：DJ-Skill 的 `references/learned/`（228 条），已清洗路径与内部编号；后续由本项目 `scripts/learn_from_report.py` 回流。
> 查询：`python scripts/query_learned.py <关键词> [关键词2] [--limit N]`（按类型分组、按来源计数，不手翻文件）。
> 写入：**必须人工确认**。脚本默认只写 `<任务>/语料候选.jsonl`，加 `--confirm` 才追加到本目录。

---

## 一、八个文件（按 type 分）

| 文件 | type | 里面是什么 | 怎么用 |
|---|---|---|---|
| `api_paths.jsonl` | `api_path` | 真实目标的接口路径 + 该路径的洞型/判据（含指纹类系统） | 打同类系统时当路径字典/线索 |
| `parameters.jsonl` | `parameter` | 参数名 + 语义 + 真实取值陷阱（如"占位符 `###` 是后端约定值"） | 猜参数名、判"参数是否被消费" |
| `crypto_patterns.jsonl` | `crypto_pattern` | 硬编码密钥/签名算法/加密体系（含拼接规则） | 打签名墙、造签、解密文 |
| `framework_fingerprints.jsonl` | `framework_fingerprint` | 厂商/框架指纹（Cookie 名、静态路径、响应特征、错误码语义） | 认站、找同产品通杀 |
| `evidence_rules.jsonl` | `evidence_rule` | "什么算证据"的判据（对照组、误报边界、成功标准） | 落盘前判"这算不算打穿" |
| `negatives.jsonl` | `negative` / `false_positive_pattern` | 已证伪的方向 + 为什么 | **先查这个再动手**，防重测、防重踩 |
| `methodologies.jsonl` | `methodology` | 可复用的打法/根因/链路（含 AI agent、CDP oracle、双账号差分） | 抽打法、写报告时的"这类怎么打" |
| `remediation_patterns.jsonl` | `remediation_pattern` | 修复建议 + 观察证据（用于报告"修复建议"块） | 写修复建议，别写"加强安全" |

**每条固定五字段**：`type` / `value`（一句话，能 grep 到）/ `notes`（细节、坑、边界）/ `source`（目标或项目）/ `tags`（检索词）。

---

## 二、三条使用纪律

1. **先 negatives 再动手**：`python scripts/query_learned.py <目标特征> | grep -i negative`——同类系统别人已经证伪的面，别重复烧时间。
2. **命中要回灌**：查到有用条目，顺手把你的新发现按同格式补一条（10 秒），否则下次还是断更。
3. **语料不是结论**：`confidence: low` 的条目（尤其 `from_report` 标签）只作线索，落盘仍要按 `rules/evidence-gates.md` 过闸。

---

## 三、常用查询例子

```bash
# 某类系统的历史经验（厂商名已匿名，用技法词查）
python scripts/query_learned.py 教务 未授权

# 某类洞的判据
python scripts/query_learned.py 时间盲注 对照

# 某框架指纹 + 已知坑
python scripts/query_learned.py JeecgBoot yudao

# 看哪些方向已被证伪
python scripts/query_learned.py 得物 | grep -i negative
```

---

## 四、格式（新增条目照这个写）

```json
{"created_at":"2026-12-06","type":"methodology","value":"一句话结论（含触发条件）","notes":"细节/坑/边界/怎么验","source":"目标或项目名","sources":["同左"],"tags":["检索词1","检索词2"],"confidence":"low|high","confirmed_by_user":false}
```

- `value` 必须**自带触发条件**（"当 X 时，做 Y"），否则别人 grep 到也不知道什么时候用；
- `notes` 写**坑**（"这条在 X 情况下不成立"），比写正确用法更有价值；
- 涉及真实域名/账号/凭据：**脱敏**（`*.example.com`、`<token>`），不写完整值（`vuln-report-format` 密钥只进正式报告）。

---

## 五、与报告的关系

- 正式报告只认 `rules/vuln-report-format.md`，**语料不进报告正文**；
- 报告写完跑 `scripts/learn_from_report.py --task <任务目录>` → 看候选 → `--confirm` 入库；
- 同一目标重复测时，先 `query_learned` 查它，避免重打已证伪的面。
