# 覆盖检查：报告质量（阶段二按需加载）

> 仅在用户要求"做覆盖检查"时读取。阶段一不加载。

## 报告自检

- [ ] 七问验证门全部通过（重读 SKILL.md 第四节）
- [ ] 每个漏洞有完整 PoC（可重现 curl/HTTP 请求）
- [ ] 严重等级正确：P1(RCE/任意文件读取/SQL 注入有数据) > P2(未授权/IDOR) > P3(XSS/逻辑)
- [ ] 影响范围已量化（受影响用户数/数据量/敏感字段）
- [ ] 无真实 PII（已脱敏）
- [ ] 正文 ≥ 200 字符
- [ ] 修复建议具体可执行（不是"加强安全"）

## 平台选择

- [ ] 教育系统 → EDUSRC
- [ ] 企业系统 → 补天
- [ ] 通用组件漏洞 → CNVD
- [ ] 通杀漏洞 → 多校/多企业独立提交

## 报告结构（单文件交付 — 自 2026-07-18 起强制）

> **强制单文件交付**：整个项目只交付一份 `audit_report_final.md`，所有漏洞 + Burp RAW + hardening 合并于此。不再生成 `06_findings/*.md`、`hardening_notes.md`、`remediation_guide.md`。

```markdown
---
project: <项目名>
target: <测试目标>
asset_class: 教育/企业
date: <日期>
platform: 补天/EDUSRC/CNVD/漏洞盒子/企业SRC
total_vulns: N
total_hardening: M
---

# 渗透测试最终审计报告 — <目标>

## 一、执行摘要
## 二、漏洞清单（总览表）
| ID | 标题 | 等级 | 端点 | 类型 |

## 三、漏洞详情（含 Burp RAW 证据）
### V-01 — <漏洞标题>
- 严重等级 / 端点 / 类型
#### 漏洞描述（≥200 字符）
#### 影响范围
#### 复现步骤
#### PoC（含 Burp RAW 证据 — 完整 HTTP 请求/响应内嵌于此）
#### 修复建议
### V-02 — ...

## 四、加固建议（hardening）
### H-01 — <标题>
- 风险等级 / 现象 / 不报原因 / 加固建议

## 五、测试铁律合规性
## 六、测试数据清理说明
## 七、附录（可选）
```

## hardening（合并到 audit_report_final.md 第四节）

- 所有"现象"发现合并到 `audit_report_final.md` 的 `## 四、加固建议（hardening）` 章节，以 `### H-XX` 子章节形式列出
- 不再生成独立的 `hardening_notes.md` 文件
- 每个 hardening 项格式：发现内容 + 为什么不算漏洞（对照垃圾洞清单第几项） + 建议修复方式
