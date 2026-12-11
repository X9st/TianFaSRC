"use client";

import { ArrowLeft, Loader2, Plus, Shield, Sparkles, Trash2, Wand2 } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { api } from "@/lib/api";
import type { Detail } from "@/components/wb/types";
import { AppShell } from "@/components/layout/AppShell";
import { Badge } from "@/components/ui/Badge";
import { useToast } from "@/components/ui/Toast";

type ScopeDraft = { effect: "allow" | "deny"; kind: string; value: string; ports: string };

const KINDS = [
  { value: "domain", label: "域名" },
  { value: "ip", label: "IP" },
  { value: "cidr", label: "CIDR 网段" },
  { value: "url_prefix", label: "URL 前缀" },
  { value: "service", label: "服务 host:port" },
];

// "graded" no longer pauses any tool call, so offering it next to "autonomous"
// in the form would be misleading. Legacy tasks keep their stored value.
const POLICIES = [
  { value: "autonomous", label: "自主执行（推荐）" },
  { value: "approval", label: "全部人工审批（仅高风险目标）" },
];

function isIPv4(host: string): boolean {
  return /^\d{1,3}(\.\d{1,3}){3}$/.test(host);
}

type ParsedInputResult = {
  host: string;
  port: string;
  kind: "ip" | "domain";
  method: string;
  url: string;
  authLines: string[];
};

/**
 * Parses a bare URL, a curl command, or a raw HTTP packet pasted by the operator.
 */
// A bare URL or a curl/HTTP packet does not need to be echoed back into the
// brief; a real prompt does, otherwise the operator's wording is lost.
function keepRawPrompt(raw: string): boolean {
  const text = raw.trim();
  if (text.length < 240) return false;
  if (/^(curl|wget)\s/i.test(text)) return false;
  if (/^(GET|POST|PUT|PATCH|DELETE|OPTIONS|HEAD)\s+\S+\s+HTTP\//i.test(text)) return false;
  return true;
}

type TaskDraftResult = {
  title: string;
  description: string;
  scope: { effect: string; kind: string; value: string; ports?: number[] }[];
  constraints: string[];
  policy_mode: string;
  worker_limit: number;
  notes: string[];
};

function parseQuickInput(raw: string): ParsedInputResult | null {
  const trimmed = raw.trim();
  if (!trimmed) return null;

  let method = "GET";
  let candidateUrl = "";
  const authLines: string[] = [];

  const firstLineMatch = trimmed.match(/^(GET|POST|PUT|PATCH|DELETE|OPTIONS|HEAD)\s+(\S+)\s+HTTP\/[\d.]+/im);
  if (firstLineMatch) {
    method = firstLineMatch[1].toUpperCase();
    const rawPath = firstLineMatch[2];
    const hostMatch = trimmed.match(/^Host:\s*([^\r\n]+)/im);
    if (rawPath.startsWith("http://") || rawPath.startsWith("https://")) {
      candidateUrl = rawPath;
    } else if (hostMatch) {
      const hostVal = hostMatch[1].trim();
      const proto = hostVal.endsWith(":443") ? "https" : "http";
      candidateUrl = `${proto}://${hostVal}${rawPath.startsWith("/") ? "" : "/"}${rawPath}`;
    }
    const headerRe = /^(Cookie|Authorization|X-[A-Za-z0-9_-]*Token[A-Za-z0-9_-]*):\s*([^\r\n]+)/gim;
    let hm: RegExpExecArray | null;
    while ((hm = headerRe.exec(trimmed)) !== null) {
      authLines.push(`${hm[1]}: ${hm[2].trim()}`);
    }
  } else {
    const methodMatch = trimmed.match(/(?:-X|--request)\s+['"]?([A-Z]+)['"]?/i);
    if (methodMatch) method = methodMatch[1].toUpperCase();
    else if (/--data(?:-raw|-binary|-urlencode)?|-d\s/i.test(trimmed)) method = "POST";

    const urlMatch = trimmed.match(/https?:\/\/[^\s'"]+/i);
    if (urlMatch) {
      candidateUrl = urlMatch[0];
    } else if (/^[a-zA-Z0-9.-]+(?::\d+)?(?:\/.*)?$/.test(trimmed) && (trimmed.includes(".") || trimmed.includes(":"))) {
      candidateUrl = `https://${trimmed}`;
    }

    const curlHeaderRe = /(?:-H|--header)\s+(['"])([\s\S]*?)\1/g;
    let ch: RegExpExecArray | null;
    while ((ch = curlHeaderRe.exec(trimmed)) !== null) {
      const hv = ch[2].trim();
      if (/^(cookie|authorization|x-.*token|token)\s*:/i.test(hv)) {
        authLines.push(hv);
      }
    }
    const curlCookieMatch = trimmed.match(/(?:-b|--cookie)\s+(['"])([\s\S]*?)\1/);
    if (curlCookieMatch) {
      authLines.push(`Cookie: ${curlCookieMatch[2].trim()}`);
    }
  }

  if (!candidateUrl) return null;
  try {
    const u = new URL(candidateUrl);
    const host = u.hostname;
    if (!host) return null;
    return {
      host,
      port: u.port || "",
      kind: isIPv4(host) ? "ip" : "domain",
      method,
      url: u.toString(),
      authLines,
    };
  } catch {
    return null;
  }
}

export default function TaskCreateView() {
  return (
    <AppShell
      active="new-task"
      title="新建挖掘任务"
      subtitle="QUICK START"
      icon={
        <Link
          href="/tasks/"
          title="返回任务列表"
          className="flex h-7 w-7 items-center justify-center rounded-md text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
        >
          <ArrowLeft size={15} />
        </Link>
      }
      footerLeft={<span>创建后直接进入任务工作台，支持随时通过 /btw 零污染问询或追加方向</span>}
      footerRight={<span>授权范围与约束在连接前强制校验并写入审计日志</span>}
    >
      {() => <TaskCreateForm />}
    </AppShell>
  );
}

function TaskCreateForm() {
  const router = useRouter();
  const toast = useToast();
  const [quickRaw, setQuickRaw] = useState("");
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [goals, setGoals] = useState("");
  const [scope, setScope] = useState<ScopeDraft[]>([
    { effect: "allow", kind: "domain", value: "", ports: "" },
  ]);
  const [constraint, setConstraint] = useState("");
  const [policy, setPolicy] = useState("autonomous");
  const [workerLimit, setWorkerLimit] = useState(3);
  const [deadline, setDeadline] = useState("");
  const [busy, setBusy] = useState(false);
  const [parsing, setParsing] = useState(false);

  function applyLocalParse(raw: string): boolean {
    const parsed = parseQuickInput(raw);
    if (!parsed) {
      return false;
    }
    setScope((prior) => {
      const exists = prior.some((s) => s.effect === "allow" && s.value.trim() === parsed.host);
      if (exists) return prior;
      const clean = prior.filter((s) => s.value.trim() !== "");
      return [...clean, { effect: "allow", kind: parsed.kind, value: parsed.host, ports: parsed.port }];
    });

    if (!title.trim()) {
      setTitle(`${parsed.host} 安全审计与漏洞挖掘`);
    }
    if (!goals.trim()) {
      setGoals(
        [
          "完成同源测绘与前端 JS 隐藏 API 路由提取，梳理关键业务接口攻击面",
          "围绕鉴权边界、对象归属越权（IDOR/BOLA）与业务逻辑漏洞完成三态差分实证",
        ].join("\n"),
      );
    }

    const authNote =
      parsed.authLines.length > 0
        ? `\n\n已附请求认证上下文（测试全程请保持会话有效，勿调用注销接口）：\n${parsed.authLines.join("\n")}`
        : "";
    const entryLine = `目标入口：${parsed.method} ${parsed.url}`;
    const rawText = raw.trim();
    const rest = rawText.replace(parsed.url, "").trim();
    const rawBlock = rest.length > 0 ? `\n\n—— 操作员原始输入 ——\n${rawText}` : "";
    setDescription((prev) => {
      const head = prev.trim() ? `${entryLine}\n${prev}` : entryLine;
      return `${head}${authNote}${rawBlock}`;
    });

    toast.success(
      `已提取 Scope: ${parsed.host}${parsed.port ? `:${parsed.port}` : ""}`,
      parsed.authLines.length > 0 ? "识别到的认证头已自动合入任务提示词" : undefined,
    );
    return true;
  }

  function applyDraft(draft: TaskDraftResult, raw: string) {
    const rawText = raw.trim();
    const keep = keepRawPrompt(rawText) && !draft.description.includes(rawText);
    setTitle(draft.title);
    setDescription(keep ? `${draft.description}\n\n—— 操作员原始提示词 ——\n${rawText}` : draft.description);
    if (draft.scope.length > 0) {
      setScope(
        draft.scope.map((entry) => ({
          effect: entry.effect === "deny" ? "deny" : "allow",
          kind: entry.kind,
          value: entry.value,
          ports: (entry.ports ?? []).join(","),
        })),
      );
    }
    setPolicy(draft.policy_mode);
    setWorkerLimit(draft.worker_limit);
    if (draft.constraints.length > 0) setConstraint(draft.constraints.join("；").slice(0, 500));
  }

  // Ask the model to read the pasted text; fall back to the local regex parser
  // when no profile is configured or the model output is unusable.
  async function applyQuickParse() {
    const raw = quickRaw.trim();
    if (!raw || parsing) return;
    setParsing(true);
    try {
      const draft = await api<TaskDraftResult>("/task-drafts", {
        method: "POST",
        body: JSON.stringify({ raw }),
      });
      applyDraft(draft, raw);
      toast.success(
        `已智能填充：${draft.title}`,
        draft.notes.length > 0 ? `待确认：${draft.notes.join("；")}` : undefined,
      );
    } catch (cause) {
      if (applyLocalParse(raw)) {
        toast.error(
          "智能填充失败，已用本地规则解析",
          cause instanceof Error ? `${cause.message}（原始输入已保留在简报中）` : "原始输入已保留在简报中",
        );
      } else {
        toast.error("解析失败", cause instanceof Error ? cause.message : undefined);
      }
    } finally {
      setParsing(false);
    }
  }

  function updateScope(index: number, patch: Partial<ScopeDraft>) {
    setScope((prior) => prior.map((item, at) => (at === index ? { ...item, ...patch } : item)));
  }

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    if (busy) return;
    const goalList = goals
      .split("\n")
      .map((line) => line.trim())
      .filter(Boolean);
    const entries = scope
      .map((item) => ({
        effect: item.effect,
        kind: item.kind,
        value: item.value.trim(),
        ports: item.ports
          .split(",")
          .map((part) => part.trim())
          .filter(Boolean)
          .map(Number),
      }))
      .filter((item) => item.value);

    if (!title.trim() || !description.trim() || entries.length === 0) {
      toast.error("表单未完成", "请填写标题、任务简报和至少一条授权范围");
      return;
    }
    if (entries.some((item) => item.ports.some((port) => !Number.isInteger(port) || port <= 0))) {
      toast.error("端口格式错误", "端口必须是正整数，多个端口用逗号分隔");
      return;
    }

    setBusy(true);
    try {
      const result = await api<Detail>("/tasks", {
        method: "POST",
        body: JSON.stringify({
          title: title.trim(),
          description: description.trim(),
          goals: goalList.map((text) => ({ text, priority: 5 })),
          scope: { entries },
          constraints: constraint.trim() ? [{ effect: "deny", text: constraint.trim() }] : [],
          execution: {
            policy_mode: policy,
            worker_limit: workerLimit,
            deadline_at: deadline ? new Date(deadline).toISOString() : null,
          },
        }),
      });
      toast.success("任务已创建，正在进入工作台…");
      router.push(`/task/?id=${encodeURIComponent(result.task.id)}`);
    } catch (cause) {
      toast.error("创建失败", cause instanceof Error ? cause.message : undefined);
      setBusy(false);
    }
  }

  const inputClass =
    "w-full rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 py-2 text-[13px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent)] focus:ring-2 focus:ring-[var(--tf-accent-soft)]";

  return (
    <form onSubmit={(e) => void submit(e)} className="mx-auto max-w-[800px] space-y-5 p-6 pb-14">
      {/* Compact Smart Quick-Import Bar (Optional) */}
      <section className="space-y-2.5 rounded-2xl border border-[var(--tf-accent-border)] bg-[var(--tf-surface)] p-4 shadow-[var(--tf-highlight)]">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <Wand2 size={14} className="text-[var(--tf-accent)]" />
            <h2 className="text-[13px] font-semibold text-[var(--tf-text)]">智能填充（可选）</h2>
            <Badge tone="accent">URL / cURL / HTTP 报文 / 需求描述</Badge>
          </div>
          <span className="text-[11.5px] text-[var(--tf-text-muted)]">
            模型解析目标范围、需求、执行策略与禁止事项
          </span>
        </div>

        <div className="flex flex-col gap-2 sm:flex-row sm:items-start">
          <textarea
            rows={3}
            value={quickRaw}
            onChange={(e) => setQuickRaw(e.target.value)}
            placeholder={"粘贴任意一种，模型会读懂并填表：\nhttps://app.example.com/api/orders\ncurl -H 'Cookie: sid=...' https://app.example.com/api/orders\n或一段需求：对教务系统做授权审计，重点越权与上传，禁止压测、禁止删数据，每步要我确认"}
            className="min-h-[76px] flex-1 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 py-2 text-[12.5px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent)]"
          />
          <button
            type="button"
            disabled={!quickRaw.trim() || parsing}
            onClick={() => void applyQuickParse()}
            className="inline-flex h-9.5 shrink-0 items-center justify-center gap-1.5 rounded-xl bg-[var(--tf-accent)] px-4 text-[12.5px] font-semibold text-[var(--tf-on-accent)] transition hover:bg-[var(--tf-accent-hover)] disabled:opacity-40"
          >
            {parsing ? <Loader2 size={13} className="animate-spin" /> : <Sparkles size={13} />}
            {parsing ? "解析中…" : "智能填充"}
          </button>
        </div>
      </section>

      {/* Basic Info */}
      <section className="space-y-4 rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5 shadow-[var(--tf-highlight)]">
        <div>
          <h2 className="text-[13.5px] font-semibold text-[var(--tf-text)]">基本信息与提示词</h2>
          <p className="mt-0.5 text-[12px] text-[var(--tf-text-muted)]">
            可将测试账号、Cookie / Token、重点业务背景直接写在任务描述中，Agent 会自动结合内置 src-hunt 知识库规划推进。
          </p>
        </div>

        <label className="block space-y-1.5">
          <span className="text-[12px] font-medium text-[var(--tf-text-secondary)]">任务标题 *</span>
          <input
            required
            maxLength={200}
            value={title}
            onChange={(e) => setTitle(e.target.value)}
            placeholder="例如：电商系统订单与购物车越权审计"
            className={inputClass}
          />
        </label>

        <label className="block space-y-1.5">
          <span className="text-[12px] font-medium text-[var(--tf-text-secondary)]">任务简报 / 提示词 *</span>
          <textarea
            required
            rows={9}
            maxLength={20000}
            value={description}
            onChange={(e) => setDescription(e.target.value)}
            placeholder={"直接粘贴一整段需求即可，例如：\n对 zp.example.edu.cn 做一次授权安全审计，重点看登录后的越权与文件上传；系统是教务管理，学生/教师/管理员三种角色，管理员账号 admin/****。\nPlanner 会从这段简报里自行拆出可验证目标，不需要你手动分条。"}
            className={inputClass}
          />
        </label>
      </section>

      {/* Scope */}
      <section className="space-y-3.5 rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5 shadow-[var(--tf-highlight)]">
        <div className="flex items-start justify-between gap-3">
          <div>
            <div className="flex items-center gap-1.5">
              <Shield size={14} className="text-[var(--tf-accent)]" />
              <h2 className="text-[13.5px] font-semibold text-[var(--tf-text)]">授权范围（Scope）*</h2>
            </div>
            <p className="mt-0.5 text-[12px] text-[var(--tf-text-muted)]">
              所有 HTTP、沙箱与浏览器请求均在连接前强制校验，Deny 优先于 Allow。
            </p>
          </div>
          <button
            type="button"
            onClick={() =>
              setScope((prior) => [...prior, { effect: "allow", kind: "domain", value: "", ports: "" }])
            }
            className="inline-flex h-7.5 shrink-0 items-center gap-1 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface-2)] px-2.5 text-[12px] font-medium text-[var(--tf-text)] transition hover:border-[var(--tf-accent-border)] hover:text-[var(--tf-accent)]"
          >
            <Plus size={12} /> 添加条目
          </button>
        </div>

        <div className="space-y-2">
          {scope.map((item, index) => (
            <div key={index} className="grid grid-cols-[84px_112px_minmax(0,1fr)_110px_32px] items-center gap-2">
              <select
                value={item.effect}
                onChange={(e) => updateScope(index, { effect: e.target.value as "allow" | "deny" })}
                aria-label="规则动作"
                className="h-9 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-2 text-[12px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent)]"
              >
                <option value="allow">允许</option>
                <option value="deny">禁止</option>
              </select>

              <select
                value={item.kind}
                onChange={(e) => updateScope(index, { kind: e.target.value })}
                aria-label="范围类型"
                className="h-9 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-2 text-[12px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent)]"
              >
                {KINDS.map((k) => (
                  <option key={k.value} value={k.value}>
                    {k.label}
                  </option>
                ))}
              </select>

              <input
                value={item.value}
                onChange={(e) => updateScope(index, { value: e.target.value })}
                placeholder={
                  item.kind === "domain"
                    ? "example.com 或 *.example.com"
                    : item.kind === "cidr"
                      ? "10.0.0.0/24"
                      : "目标值"
                }
                aria-label="范围值"
                className="tf-mono h-9 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12.5px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent)]"
              />

              <input
                value={item.ports}
                onChange={(e) => updateScope(index, { ports: e.target.value })}
                placeholder="端口 80,443"
                aria-label="允许端口"
                className="tf-mono h-9 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-2.5 text-[12px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent)]"
              />

              <button
                type="button"
                disabled={scope.length <= 1}
                onClick={() => setScope((prior) => prior.filter((_, at) => at !== index))}
                title="移除此条"
                aria-label="移除范围条目"
                className="flex h-8 w-8 items-center justify-center rounded-lg text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-danger-soft)] hover:text-[var(--tf-danger)] disabled:opacity-30"
              >
                <Trash2 size={14} />
              </button>
            </div>
          ))}
        </div>
      </section>

      {/* Execution & Constraints */}
      <section className="space-y-4 rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5 shadow-[var(--tf-highlight)]">
        <h2 className="text-[13.5px] font-semibold text-[var(--tf-text)]">执行策略与禁止事项</h2>

        <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
          <label className="block space-y-1.5">
            <span className="text-[12px] font-medium text-[var(--tf-text-secondary)]">审批模式</span>
            <select
              value={policy}
              onChange={(e) => setPolicy(e.target.value)}
              className="h-9.5 w-full rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12.5px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent)]"
            >
              {POLICIES.map((p) => (
                <option key={p.value} value={p.value}>
                  {p.label}
                </option>
              ))}
            </select>
          </label>

          <label className="block space-y-1.5">
            <span className="text-[12px] font-medium text-[var(--tf-text-secondary)]">最大并行 Worker</span>
            <input
              type="number"
              min={1}
              max={10}
              value={workerLimit}
              onChange={(e) => setWorkerLimit(Number(e.target.value) || 1)}
              className="tf-mono h-9.5 w-full rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[13px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent)]"
            />
          </label>

          <label className="block space-y-1.5">
            <span className="text-[12px] font-medium text-[var(--tf-text-secondary)]">截止时间（可选）</span>
            <input
              type="datetime-local"
              value={deadline}
              onChange={(e) => setDeadline(e.target.value)}
              className="tf-mono h-9.5 w-full rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent)]"
            />
          </label>
        </div>

        <label className="block space-y-1.5">
          <span className="text-[12px] font-medium text-[var(--tf-text-secondary)]">预置验证目标（可选）</span>
          <textarea
            rows={3}
            value={goals}
            onChange={(e) => setGoals(e.target.value)}
            placeholder={"留空最省事：Planner 会从任务简报中提炼 2-6 个可验证目标。\n只有需要强制指定判定口径时才填写，每行一个。"}
            className={inputClass}
          />
        </label>

        <label className="block space-y-1.5">
          <span className="text-[12px] font-medium text-[var(--tf-text-secondary)]">禁止事项（可选）</span>
          <input
            maxLength={500}
            value={constraint}
            onChange={(e) => setConstraint(e.target.value)}
            placeholder="例如：禁止调用登出接口、禁止压测或删除存量订单数据"
            className={inputClass}
          />
        </label>
      </section>

      {/* Submit Actions */}
      <div className="flex items-center justify-end gap-2.5 pt-1">
        <Link
          href="/tasks/"
          className="inline-flex h-9.5 items-center rounded-xl border border-[var(--tf-border-strong)] px-4 text-[13px] font-medium text-[var(--tf-text-secondary)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
        >
          取消
        </Link>
        <button
          type="submit"
          disabled={busy}
          className="inline-flex h-9.5 items-center gap-2 rounded-xl bg-[var(--tf-accent)] px-5 text-[13px] font-semibold text-[var(--tf-on-accent)] transition hover:bg-[var(--tf-accent-hover)] disabled:opacity-50"
        >
          {busy && <Loader2 size={14} className="animate-spin" />}
          {busy ? "创建中…" : "创建并进入工作台"}
        </button>
      </div>
    </form>
  );
}
