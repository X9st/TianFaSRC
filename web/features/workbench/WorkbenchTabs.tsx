"use client";

import {
  AlertTriangle,
  Check,
  ChevronRight,
  Copy,
  Download,
  ExternalLink,
  FileText,
  Pause,
  Pencil,
  RefreshCw,
  RotateCcw,
  Save,
  Search,
  ShieldAlert,
} from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { api } from "@/lib/api";
import type {
  Detail,
  Finding,
  Intent,
  Report,
  Todo,
  Traffic,
  Usage,
  WorkerBudget,
} from "@/components/wb/types";
import { fmtBytes, fmtClock, fmtNumber, fmtRelative, intentMeta, taskMeta } from "@/components/wb/format";
import { parkedChallenge } from "./IntentSidebar";
import { Badge, type BadgeTone } from "@/components/ui/Badge";
import { cn } from "@/components/ui/cn";
import { Skeleton } from "@/components/ui/Skeleton";
import { useToast } from "@/components/ui/Toast";
import TriDiffPanel from "@/components/wb/TriDiffPanel";

function severityTone(sev: string): BadgeTone {
  switch (sev) {
    case "critical":
    case "high":
      return "danger";
    case "medium":
      return "warn";
    case "low":
      return "info";
    default:
      return "neutral";
  }
}

/* ---------- 概览 Tab ---------- */
export function OverviewView({
  detail,
  intents,
  todos,
  usage,
  budgets,
  onAdvance,
  busy,
}: {
  detail: Detail | null;
  intents: Intent[];
  todos: Todo[];
  usage: Usage | null;
  budgets: WorkerBudget[];
  onAdvance: () => void;
  busy: boolean;
}) {
  if (!detail) {
    return (
      <div className="mx-auto max-w-[900px] space-y-4 p-6">
        <Skeleton className="h-24 w-full" />
        <Skeleton className="h-40 w-full" />
      </div>
    );
  }

  const meta = taskMeta(detail.task.status);
  const doneGoals = detail.goals.filter((g) => g.state === "proven").length;
  const doneIntents = intents.filter((i) => i.status === "done").length;
  const doneTodos = todos.filter((t) => t.status === "done").length;
  const tokens = (usage?.totals?.input_tokens ?? 0) + (usage?.totals?.output_tokens ?? 0);

  return (
    <div className="mx-auto max-w-[900px] space-y-6 p-6">
      {/* Top summary card */}
      <div className="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5 shadow-[var(--tf-highlight)]">
        <div>
          <div className="flex items-center gap-2">
            <Badge tone={meta.tone === "run" ? "success" : meta.tone === "warn" ? "warn" : "info"} dot pulse={detail.task.status === "running"}>
              {meta.label}
            </Badge>
            <span className="text-[12px] text-[var(--tf-text-secondary)] tabular-nums">
              目标 {doneGoals}/{detail.goals.length} · 方向 {doneIntents}/{intents.length} · 步骤 {doneTodos}/{todos.length}
            </span>
          </div>
          {detail.task.description && (
            <p className="mt-2 max-w-[68ch] text-[13px] leading-relaxed text-[var(--tf-text-secondary)]">
              {detail.task.description}
            </p>
          )}
        </div>
        {detail.task.status === "running" && (
          <button
            type="button"
            disabled={busy}
            onClick={onAdvance}
            className="inline-flex h-8.5 items-center gap-1.5 rounded-lg border border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)] px-3.5 text-[12.5px] font-medium text-[var(--tf-accent)] transition hover:bg-[var(--tf-accent)] hover:text-[var(--tf-on-accent)] disabled:opacity-45"
          >
            <RefreshCw size={13} /> 唤醒规划器
          </button>
        )}
      </div>

      {/* KPI Cards */}
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        {[
          { label: "累计 Token", value: fmtNumber(tokens) },
          { label: "工具调用", value: String(usage?.totals?.tool_calls ?? 0) },
          {
            label: "模型轮次",
            value: String(usage?.totals?.model_rounds ?? budgets.reduce((s, b) => s + b.model_rounds_used, 0)),
          },
          { label: "Worker Run", value: String(usage?.runs?.length ?? budgets.length) },
        ].map((stat) => (
          <div
            key={stat.label}
            className="rounded-xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-4 shadow-[var(--tf-highlight)]"
          >
            <div className="text-[11.5px] text-[var(--tf-text-muted)]">{stat.label}</div>
            <div className="tf-mono mt-1.5 text-[22px] font-semibold tracking-tight text-[var(--tf-text)] tabular-nums">
              {stat.value}
            </div>
          </div>
        ))}
      </div>

      {/* Goals */}
      <section className="rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5">
        <h3 className="mb-3 text-[12px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
          目标进度
        </h3>
        {detail.goals.length === 0 ? (
          <p className="py-4 text-[12.5px] text-[var(--tf-text-muted)]">还没有目标，Planner 规划后会出现在这里。</p>
        ) : (
          <div className="divide-y divide-[var(--tf-border)]">
            {detail.goals.map((goal) => {
              const related = intents.filter((i) => i.goal_id === goal.id);
              const finished = related.filter((i) => i.status === "done").length;
              const ratio = related.length === 0 ? 0 : Math.round((finished / related.length) * 100);
              return (
                <div key={goal.id} className="grid grid-cols-[minmax(0,1fr)_120px_52px] items-center gap-4 py-3">
                  <div className="flex min-w-0 items-center gap-2.5">
                    <span
                      className={cn(
                        "h-2 w-2 shrink-0 rounded-full",
                        goal.state === "proven" ? "bg-[var(--tf-success)]" : "bg-[var(--tf-text-muted)]",
                      )}
                    />
                    <span className="truncate text-[13px] text-[var(--tf-text)]">{goal.text}</span>
                    <Badge tone="neutral">P{goal.priority}</Badge>
                  </div>
                  <div className="h-1.5 overflow-hidden rounded-full bg-[var(--tf-border)]">
                    <div className="h-full rounded-full bg-[var(--tf-accent)]" style={{ width: `${ratio}%` }} />
                  </div>
                  <span className="tf-mono text-right text-[11.5px] text-[var(--tf-text-muted)] tabular-nums">
                    {finished}/{related.length}
                  </span>
                </div>
              );
            })}
          </div>
        )}
      </section>

      {/* Shared Todos */}
      <section className="rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5">
        <h3 className="mb-3 text-[12px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
          共享步骤（{todos.length}）
        </h3>
        {todos.length === 0 ? (
          <p className="py-4 text-[12.5px] text-[var(--tf-text-muted)]">暂无共享步骤。</p>
        ) : (
          <div className="divide-y divide-[var(--tf-border)]">
            {todos.slice(0, 15).map((todo) => (
              <div key={todo.id} className="flex items-center gap-3 py-2.5 text-[13px]">
                <span
                  className={cn(
                    "flex h-4 w-4 shrink-0 items-center justify-center rounded border",
                    todo.status === "done"
                      ? "border-[var(--tf-success)] bg-[var(--tf-success)] text-white"
                      : "border-[var(--tf-border-strong)]",
                  )}
                >
                  {todo.status === "done" && <Check size={11} strokeWidth={3} />}
                </span>
                <span className={cn("min-w-0 flex-1", todo.status === "done" && "text-[var(--tf-text-muted)] line-through")}>
                  {todo.title}
                </span>
                {todo.depends_on.length > 0 && <Badge tone="neutral">依赖 {todo.depends_on.length}</Badge>}
              </div>
            ))}
          </div>
        )}
      </section>
    </div>
  );
}

/* ---------- 证据 Tab ---------- */
export function EvidenceView({
  findings,
  traffic = [],
  activeId,
  onOpen,
  loading,
}: {
  findings: Finding[];
  traffic?: Traffic[];
  activeId: string | null;
  onOpen: (id: string) => void;
  loading: boolean;
}) {
  const [severity, setSeverity] = useState("all");
  const filtered = severity === "all" ? findings : findings.filter((f) => f.severity === severity);

  return (
    <div className="mx-auto max-w-[960px] space-y-5 p-6">
      <TriDiffPanel traffic={traffic} findings={findings} />

      <div>
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2 text-[12.5px] text-[var(--tf-text-secondary)]">
          <span>共 {findings.length} 条漏洞线索</span>
          <span>·</span>
          <span>已确认 {findings.filter((f) => f.status === "confirmed").length}</span>
        </div>
        <select
          value={severity}
          onChange={(e) => setSeverity(e.target.value)}
          aria-label="按严重度筛选"
          className="h-8 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface)] px-2.5 text-[12px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent-border)]"
        >
          <option value="all">全部严重度</option>
          <option value="critical">严重 (Critical)</option>
          <option value="high">高危 (High)</option>
          <option value="medium">中危 (Medium)</option>
          <option value="low">低危 (Low)</option>
          <option value="info">提示 (Info)</option>
        </select>
      </div>

      {loading ? (
        <div className="space-y-2">
          <Skeleton className="h-14 w-full" />
          <Skeleton className="h-14 w-full" />
        </div>
      ) : filtered.length === 0 ? (
        <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed border-[var(--tf-border)] py-14 text-center">
          <ShieldAlert size={20} className="mb-2 text-[var(--tf-text-muted)] opacity-60" />
          <p className="text-[13px] text-[var(--tf-text-secondary)]">还没有符合条件的漏洞线索</p>
        </div>
      ) : (
        <div className="overflow-hidden rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] divide-y divide-[var(--tf-border)]">
          {filtered.map((item) => (
            <button
              key={item.id}
              type="button"
              onClick={() => onOpen(item.id)}
              className={cn(
                "flex w-full items-center gap-3 px-4 py-3 text-left transition",
                activeId === item.id ? "bg-[var(--tf-accent-soft)]" : "hover:bg-[var(--tf-hover)]",
              )}
            >
              <Badge tone={severityTone(item.severity)} className="w-16 justify-center uppercase">
                {item.severity || "info"}
              </Badge>
              <div className="min-w-0 flex-1">
                <div className="truncate text-[13px] font-medium text-[var(--tf-text)]">{item.title}</div>
                <div className="tf-mono mt-0.5 truncate text-[11.5px] text-[var(--tf-text-muted)]">
                  {item.location || item.vulnerability_type}
                </div>
              </div>
              <Badge tone={item.status === "confirmed" ? "success" : "neutral"}>{item.status}</Badge>
              <span className="tf-mono shrink-0 text-[11px] text-[var(--tf-text-muted)] tabular-nums">
                {fmtRelative(item.created_at)}
              </span>
              <ChevronRight size={14} className="shrink-0 text-[var(--tf-text-muted)]" />
            </button>
          ))}
        </div>
      )}
      </div>
    </div>
  );
}

/* ---------- 流量 Tab ---------- */
export function TrafficView({
  traffic,
  activeId,
  onOpen,
  loading,
}: {
  traffic: Traffic[];
  activeId: string | null;
  onOpen: (id: string) => void;
  loading: boolean;
}) {
  const [query, setQuery] = useState("");
  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return traffic;
    return traffic.filter(
      (t) =>
        (t.path ?? t.url).toLowerCase().includes(q) ||
        (t.host ?? "").toLowerCase().includes(q) ||
        t.method.toLowerCase().includes(q) ||
        String(t.status_code).includes(q),
    );
  }, [traffic, query]);

  return (
    <div className="mx-auto max-w-[1000px] p-6">
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <span className="text-[12.5px] text-[var(--tf-text-secondary)]">
          已录制 {traffic.length} 条 HTTP 流量
        </span>
        <div className="relative flex items-center">
          <Search size={13} className="pointer-events-none absolute left-2.5 text-[var(--tf-text-muted)]" />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="过滤方法 / host / path / 状态码…"
            className="h-8 w-[260px] rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface)] pl-8 pr-3 text-[12px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent-border)]"
          />
        </div>
      </div>

      {loading ? (
        <div className="space-y-2">
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
        </div>
      ) : filtered.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-[var(--tf-border)] py-14 text-center text-[13px] text-[var(--tf-text-muted)]">
          暂无匹配的流量记录
        </div>
      ) : (
        <div className="overflow-hidden rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] divide-y divide-[var(--tf-border)]">
          {filtered.map((item) => (
            <button
              key={item.id}
              type="button"
              onClick={() => onOpen(item.id)}
              className={cn(
                "grid w-full grid-cols-[60px_minmax(0,1fr)_56px_74px_72px] items-center gap-3 px-4 py-2.5 text-left transition",
                activeId === item.id ? "bg-[var(--tf-accent-soft)]" : "hover:bg-[var(--tf-hover)]",
              )}
            >
              <span className="tf-mono text-[11px] font-bold text-[var(--tf-accent)]">{item.method}</span>
              <span className="tf-mono truncate text-[12px] text-[var(--tf-text)]">{item.path ?? item.url}</span>
              <span
                className={cn(
                  "tf-mono text-right text-[11.5px] font-semibold tabular-nums",
                  item.status_code >= 400 ? "text-[var(--tf-danger)]" : "text-[var(--tf-success)]",
                )}
              >
                {item.status_code}
              </span>
              <span className="tf-mono text-right text-[11px] text-[var(--tf-text-muted)] tabular-nums">
                {fmtBytes(item.response_bytes) || "—"}
              </span>
              <span className="tf-mono text-right text-[11px] text-[var(--tf-text-muted)] tabular-nums">
                {fmtClock(item.requested_at)}
              </span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

/* ---------- 报告 Tab ---------- */
export function ReportView({ taskId }: { taskId: string }) {
  const toast = useToast();
  const [report, setReport] = useState<Report | null>(null);
  const [draft, setDraft] = useState("");
  const [editing, setEditing] = useState(false);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    let alive = true;
    api<Report>(`/tasks/${taskId}/report`)
      .then((value) => {
        if (alive) {
          setReport(value);
          setDraft(value.body);
        }
      })
      .catch((cause: Error) => {
        if (alive) toast.error("加载报告失败", cause.message);
      });
    return () => {
      alive = false;
    };
  }, [taskId]);

  async function save() {
    if (!report) return;
    setSaving(true);
    try {
      const saved = await api<Report>(`/tasks/${taskId}/report`, {
        method: "PUT",
        body: JSON.stringify({
          body: draft,
          version: report.version,
          evidence_version: report.current_evidence_version,
        }),
      });
      setReport(saved);
      setDraft(saved.body);
      setEditing(false);
      toast.success(`报告已保存 (v${saved.version})`);
    } catch (cause) {
      toast.error("保存报告失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setSaving(false);
    }
  }

  const exportBase = `/api/v1/tasks/${taskId}/export`;

  return (
    <div className="mx-auto max-w-[900px] space-y-4 p-6">
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[var(--tf-border)] bg-[var(--tf-surface)] px-4 py-3">
        <div className="flex items-center gap-2">
          <FileText size={15} className="text-[var(--tf-accent)]" />
          <span className="text-[13px] font-semibold text-[var(--tf-text)]">安全测试报告</span>
          {report && <Badge tone="neutral">v{report.version}</Badge>}
          {report?.stale && (
            <Badge tone="warn">
              <AlertTriangle size={11} /> 证据已更新
            </Badge>
          )}
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          {report?.body && !editing && (
            <button
              type="button"
              onClick={() => {
                void navigator.clipboard.writeText(report.body);
                toast.success("已复制报告正文");
              }}
              className="inline-flex h-7.5 items-center gap-1 rounded-lg border border-[var(--tf-border)] px-2.5 text-[12px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
            >
              <Copy size={12} /> 复制
            </button>
          )}
          {report && !editing && (
            <button
              type="button"
              onClick={() => setEditing(true)}
              className="inline-flex h-7.5 items-center gap-1 rounded-lg border border-[var(--tf-border)] px-2.5 text-[12px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
            >
              <Pencil size={12} /> 编辑
            </button>
          )}
          {editing && (
            <>
              <button
                type="button"
                disabled={saving}
                onClick={() => void save()}
                className="inline-flex h-7.5 items-center gap-1 rounded-lg bg-[var(--tf-accent)] px-3 text-[12px] font-medium text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)] disabled:opacity-45"
              >
                <Save size={12} /> {saving ? "保存中…" : "保存"}
              </button>
              <button
                type="button"
                disabled={saving}
                onClick={() => {
                  setDraft(report?.body ?? "");
                  setEditing(false);
                }}
                className="h-7.5 rounded-lg px-2.5 text-[12px] text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)]"
              >
                取消
              </button>
            </>
          )}
          <span className="mx-1 h-4 w-px bg-[var(--tf-border)]" />
          <a
            href={`${exportBase}?format=markdown`}
            download
            className="inline-flex h-7.5 items-center gap-1 rounded-lg px-2 text-[11.5px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
          >
            <Download size={12} /> MD
          </a>
          <a
            href={`${exportBase}?format=json`}
            download
            className="inline-flex h-7.5 items-center gap-1 rounded-lg px-2 text-[11.5px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
          >
            <Download size={12} /> JSON
          </a>
          <a
            href={`${exportBase}?format=md-zip`}
            download
            className="inline-flex h-7.5 items-center gap-1 rounded-lg px-2 text-[11.5px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
          >
            <Download size={12} /> 证据 ZIP
          </a>
        </div>
      </div>

      {!report ? (
        <Skeleton className="h-64 w-full" />
      ) : editing ? (
        <textarea
          value={draft}
          onChange={(e) => setDraft(e.target.value)}
          className="tf-mono min-h-[420px] w-full resize-y rounded-2xl border border-[var(--tf-border-strong)] bg-[var(--tf-surface)] p-5 text-[12.5px] leading-relaxed text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent-border)]"
        />
      ) : report.body ? (
        <pre className="tf-mono whitespace-pre-wrap break-words rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5 text-[12.5px] leading-[1.8] text-[var(--tf-text)]">
          {report.body}
        </pre>
      ) : (
        <div className="rounded-2xl border border-dashed border-[var(--tf-border)] py-14 text-center text-[13px] text-[var(--tf-text-muted)]">
          还没有报告正文。确认漏洞后可在此汇总并导出。
        </div>
      )}
    </div>
  );
}

/* ---------- 方向列表 Tab (精简高效版) ---------- */
export function DirectionsView({
  detail,
  intents,
  onSelectIntent,
  onStopIntent,
  onTakeoverIntent,
  onRetryIntent,
}: {
  detail: Detail | null;
  intents: Intent[];
  onSelectIntent: (id: string) => void;
  onStopIntent: (intent: Intent) => void;
  onTakeoverIntent?: (intent: Intent) => void;
  onRetryIntent: (intent: Intent) => void;
}) {
  if (!detail) return <div className="p-6"><Skeleton className="h-40 w-full" /></div>;

  return (
    <div className="mx-auto max-w-[900px] space-y-4 p-6">
      <div className="flex items-center justify-between">
        <span className="text-[12.5px] text-[var(--tf-text-secondary)]">
          共 {intents.length} 个探索方向
        </span>
      </div>

      {intents.length === 0 ? (
        <div className="rounded-2xl border border-dashed border-[var(--tf-border)] py-14 text-center text-[13px] text-[var(--tf-text-muted)]">
          还没有探索方向
        </div>
      ) : (
        <div className="overflow-hidden rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] divide-y divide-[var(--tf-border)]">
          {intents.map((intent) => {
            const meta = intentMeta(intent.status);
            const canStop = ["open", "leased", "running", "blocked"].includes(intent.status);
            const canRetry = ["blocked", "exhausted", "stopped", "failed"].includes(intent.status);
            return (
              <div
                key={intent.id}
                onClick={() => onSelectIntent(intent.id)}
                className="flex cursor-pointer items-center gap-3 px-4 py-3 transition hover:bg-[var(--tf-hover)]"
              >
                <Badge tone={meta.dot === "running" ? "success" : meta.dot === "blocked" ? "warn" : meta.dot === "done" ? "info" : "neutral"}>
                  {meta.label}
                </Badge>
                <div className="min-w-0 flex-1">
                  <div className="truncate text-[13px] font-medium text-[var(--tf-text)]">{intent.objective}</div>
                  <div className="mt-0.5 truncate text-[11.5px] text-[var(--tf-text-muted)]">
                    {intent.success_criteria || "未填写成功判据"}
                  </div>
                </div>
                {parkedChallenge(intent.blocking_reason) !== "" && (
                  <span className="inline-flex items-center gap-1 rounded border border-[var(--tf-warn-border)] bg-[var(--tf-warn-soft)] px-1.5 py-0.5 text-[10.5px] font-medium text-[var(--tf-warn)]">
                    等待接管 · {parkedChallenge(intent.blocking_reason)}
                  </span>
                )}
                <span className="tf-mono text-[11px] text-[var(--tf-text-muted)]">P{intent.priority}</span>
                <div className="flex items-center gap-1" onClick={(e) => e.stopPropagation()}>
                  {parkedChallenge(intent.blocking_reason) !== "" && onTakeoverIntent && (
                    <button
                      type="button"
                      onClick={() => onTakeoverIntent(intent)}
                      className="inline-flex h-7 items-center gap-1 rounded-md border border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)] px-2 text-[11px] text-[var(--tf-accent)]"
                    >
                      去接管
                    </button>
                  )}
                  {canStop && (
                    <button
                      type="button"
                      onClick={() => onStopIntent(intent)}
                      className="inline-flex h-7 items-center gap-1 rounded-md border border-[var(--tf-danger-border)] px-2 text-[11px] text-[var(--tf-danger)] hover:bg-[var(--tf-danger-soft)]"
                    >
                      <Pause size={11} /> 停止
                    </button>
                  )}
                  {canRetry && (
                    <button
                      type="button"
                      onClick={() => onRetryIntent(intent)}
                      className="inline-flex h-7 items-center gap-1 rounded-md border border-[var(--tf-border-strong)] px-2 text-[11px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)]"
                    >
                      <RotateCcw size={11} /> 重试
                    </button>
                  )}
                  <ExternalLink size={12} className="ml-1 text-[var(--tf-text-muted)]" />
                </div>
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
