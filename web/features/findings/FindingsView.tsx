"use client";

import {
  AlertTriangle,
  ArrowDown,
  ArrowUp,
  Check,
  ChevronRight,
  Download,
  ExternalLink,
  FileSearch,
  FileText,
  FlaskConical,
  Link2,
  Loader2,
  Pencil,
  Plus,
  RefreshCw,
  Save,
  Search,
  ShieldAlert,
  ShieldCheck,
  Trash2,
  X,
} from "lucide-react";
import Link from "next/link";
import { useCallback, useEffect, useMemo, useState } from "react";
import { api, type Graph, type Task } from "@/lib/api";
import BrowserEvidence from "@/app/findings/browser-evidence";
import SourceQuotes from "@/app/findings/source-quotes";
import { AppShell } from "@/components/layout/AppShell";
import { Badge, type BadgeTone } from "@/components/ui/Badge";
import { cn } from "@/components/ui/cn";
import { Modal } from "@/components/ui/Modal";
import { Skeleton } from "@/components/ui/Skeleton";
import { useToast } from "@/components/ui/Toast";
import TriDiffPanel from "@/components/wb/TriDiffPanel";

type Traffic = {
  id: string;
  method: string;
  url: string;
  status_code: number;
  remote_ip: string;
  request_bytes: number;
  response_bytes: number;
  requested_at: string;
};

type FindingSummary = {
  id: string;
  task_id?: string;
  title: string;
  vulnerability_type: string;
  location: string;
  severity: string;
  status: string;
  review_state?: string;
  cvss?: { version: string; vector: string; score: number } | null;
  evidence_version: number;
  report_evidence_version: number;
  version: number;
};

type FindingFull = FindingSummary & {
  preconditions?: string;
  impact?: string;
  reproduction_steps?: string[];
  observed_result?: string;
  recommendation?: string;
};

type FindingReview = {
  id: string;
  finding_id: string;
  evidence_version: number;
  review_intent_id?: string;
  state: string;
  verdict?: string;
  baseline_id?: string;
  proof_id?: string;
  control_id?: string;
  note?: string;
  created_at: string;
  finished_at?: string;
};

type Evidence = {
  binding_id: string;
  snapshot_id: string;
  role: string;
  note: string;
  captured_at: string;
  request_sha256?: string;
  response_sha256?: string;
  screenshot_sha256?: string;
  metadata: { method?: string; url?: string; status_code?: number; type?: string; title?: string };
};

type Artifact = {
  id: string;
  kind: string;
  media_type: string;
  size_bytes: number;
  sha256: string;
  role: string;
  note: string;
  captured_at: string;
};

type Retest = {
  id: string;
  status: string;
  trigger?: string;
  conclusion?: string;
  note: string;
  error?: string;
  evidence_version: number;
  created_at: string;
  observations?: {
    previous?: { status_code?: number; response_body_sha256?: string };
    current?: { status_code?: number; response_body_sha256?: string };
    rule?: string;
  };
};

type Report = {
  task_id: string;
  body: string;
  version: number;
  evidence_version: number;
  current_evidence_version: number;
  stale: boolean;
};

const SEV_META: Record<string, { label: string; tone: BadgeTone }> = {
  critical: { label: "严重", tone: "danger" },
  high: { label: "高危", tone: "danger" },
  medium: { label: "中危", tone: "warn" },
  low: { label: "低危", tone: "info" },
  info: { label: "提示", tone: "neutral" },
};

const STATUS_META: Record<string, { label: string; tone: BadgeTone }> = {
  draft: { label: "待复核", tone: "warn" },
  confirmed: { label: "已确认", tone: "success" },
  fixed: { label: "已修复", tone: "info" },
};

const REVIEW_META: Record<string, { label: string; tone: BadgeTone }> = {
  not_reviewed: { label: "未复核", tone: "neutral" },
  pending: { label: "复核中", tone: "warn" },
  verified: { label: "已核实", tone: "success" },
  not_reproduced: { label: "未复现", tone: "danger" },
  needs_evidence: { label: "待补证", tone: "warn" },
};

const ROLE_LABELS: Record<string, string> = {
  baseline: "基线",
  proof: "漏洞证明",
  verification: "复测",
  supporting: "辅助",
};

const CONCLUSION_LABELS: Record<string, string> = {
  still_vulnerable: "仍存在漏洞",
  fixed: "已修复",
  inconclusive: "暂无法判断",
};

function visibleURL(raw: string): string {
  try {
    const u = new URL(raw);
    return `${u.origin}${u.pathname}${u.search ? "?…" : ""}`;
  } catch {
    return raw;
  }
}

export default function FindingsView() {
  const [tasks, setTasks] = useState<Task[]>([]);
  const [taskId, setTaskId] = useState("");
  const [findings, setFindings] = useState<FindingSummary[]>([]);
  const [graph, setGraph] = useState<Graph | null>(null);
  const [traffic, setTraffic] = useState<Traffic[]>([]);
  const [reviews, setReviews] = useState<FindingReview[]>([]);
  const [report, setReport] = useState<Report | null>(null);
  const [loading, setLoading] = useState(true);
  const [createOpen, setCreateOpen] = useState(false);
  const [reportOpen, setReportOpen] = useState(false);

  const loadTask = useCallback(async (id: string) => {
    if (!id) {
      setFindings([]);
      setGraph(null);
      setTraffic([]);
      setReviews([]);
      setReport(null);
      setLoading(false);
      return;
    }
    setLoading(true);
    try {
      const [nextGraph, nextTraffic, nextFindings, nextReport, nextReviews] = await Promise.all([
        api<Graph>(`/tasks/${id}/graph`).catch(() => null),
        api<Traffic[]>(`/traffic?task_id=${id}&limit=100`).catch(() => [] as Traffic[]),
        api<FindingSummary[]>(`/findings?task_id=${id}`),
        api<Report>(`/tasks/${id}/report`).catch(() => null),
        api<FindingReview[]>(`/tasks/${id}/finding-reviews`).catch(() => [] as FindingReview[]),
      ]);
      setGraph(nextGraph);
      setTraffic(nextTraffic);
      setFindings(nextFindings);
      setReport(nextReport);
      setReviews(nextReviews);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    api<Task[]>("/tasks?limit=100")
      .then((list) => {
        setTasks(list);
        const fromQuery = new URLSearchParams(window.location.search).get("task") || "";
        const initial = fromQuery || list[0]?.id || "";
        setTaskId(initial);
        if (initial && !fromQuery) {
          window.history.replaceState({}, "", `/findings/?task=${encodeURIComponent(initial)}`);
        }
        if (initial) void loadTask(initial);
        else setLoading(false);
      })
      .catch(() => setLoading(false));
  }, [loadTask]);

  function switchTask(nextId: string) {
    setTaskId(nextId);
    window.history.replaceState({}, "", nextId ? `/findings/?task=${encodeURIComponent(nextId)}` : "/findings/");
    void loadTask(nextId);
  }

  const draftCount = findings.filter((f) => f.status === "draft").length;
  const confirmedCount = findings.filter((f) => f.status === "confirmed").length;

  return (
    <AppShell
      active="findings"
      title="漏洞与证据"
      subtitle={`${findings.length} FINDINGS`}
      icon={<ShieldAlert size={16} />}
      headerActions={
        <div className="flex items-center gap-2">
          <select
            value={taskId}
            onChange={(e) => switchTask(e.target.value)}
            aria-label="选择任务"
            className="h-7.5 max-w-[220px] rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-2.5 text-[12px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent-border)]"
          >
            <option value="">选择任务</option>
            {tasks.map((t) => (
              <option key={t.id} value={t.id}>
                {t.title}
              </option>
            ))}
          </select>

          {taskId && (
            <button
              type="button"
              onClick={() => setReportOpen(true)}
              className="inline-flex h-7.5 items-center gap-1.5 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface-2)] px-2.5 text-[12px] font-medium text-[var(--tf-text)] transition hover:border-[var(--tf-accent-border)] hover:text-[var(--tf-accent)]"
            >
              <FileText size={12} />
              汇总报告
              {report?.stale && <span className="h-1.5 w-1.5 rounded-full bg-[var(--tf-warn)]" />}
            </button>
          )}

          {taskId && (
            <button
              type="button"
              onClick={() => void loadTask(taskId)}
              title="刷新"
              className="flex h-7.5 w-7.5 items-center justify-center rounded-lg border border-[var(--tf-border)] text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
            >
              <RefreshCw size={13} />
            </button>
          )}
        </div>
      }
      footerLeft={
        <>
          <span className="tf-mono tabular-nums">{draftCount} 待复核</span>
          <span className="h-3 w-px bg-[var(--tf-border)]" />
          <span className="tf-mono tabular-nums">{confirmedCount} 已确认</span>
        </>
      }
      footerRight={<span>点击任意漏洞行打开完整报告与证据</span>}
    >
      {({ user }) => {
        const canEdit = user?.role === "admin" || user?.role === "operator";
        const canReview = user?.role === "admin" || user?.role === "reviewer";
        return (
          <FindingsBoard
            taskId={taskId}
            findings={findings}
            graph={graph}
            traffic={traffic}
            reviews={reviews}
            report={report}
            loading={loading}
            canEdit={canEdit}
            canReview={canReview}
            createOpen={createOpen}
            reportOpen={reportOpen}
            onOpenCreate={() => setCreateOpen(true)}
            onCloseCreate={() => setCreateOpen(false)}
            onCloseReport={() => setReportOpen(false)}
            onReloadTask={() => loadTask(taskId)}
          />
        );
      }}
    </AppShell>
  );
}

function FindingsBoard({
  taskId,
  findings,
  graph,
  traffic,
  reviews,
  report,
  loading,
  canEdit,
  canReview,
  createOpen,
  reportOpen,
  onOpenCreate,
  onCloseCreate,
  onCloseReport,
  onReloadTask,
}: {
  taskId: string;
  findings: FindingSummary[];
  graph: Graph | null;
  traffic: Traffic[];
  reviews: FindingReview[];
  report: Report | null;
  loading: boolean;
  canEdit: boolean;
  canReview: boolean;
  createOpen: boolean;
  reportOpen: boolean;
  onOpenCreate: () => void;
  onCloseCreate: () => void;
  onCloseReport: () => void;
  onReloadTask: () => Promise<void>;
}) {
  const [statusFilter, setStatusFilter] = useState("all");
  const [severityFilter, setSeverityFilter] = useState("all");
  const [query, setQuery] = useState("");
  const [activeId, setActiveId] = useState<string | null>(null);

  const visible = useMemo(() => {
    const q = query.trim().toLowerCase();
    return findings.filter((item) => {
      if (statusFilter !== "all" && item.status !== statusFilter) return false;
      if (severityFilter !== "all" && item.severity !== severityFilter) return false;
      if (
        q &&
        !`${item.title} ${item.location} ${item.vulnerability_type}`.toLowerCase().includes(q)
      ) {
        return false;
      }
      return true;
    });
  }, [findings, statusFilter, severityFilter, query]);

  const counts = useMemo(
    () => ({
      all: findings.length,
      draft: findings.filter((f) => f.status === "draft").length,
      confirmed: findings.filter((f) => f.status === "confirmed").length,
      fixed: findings.filter((f) => f.status === "fixed").length,
    }),
    [findings],
  );

  // Esc closes report sheet
  useEffect(() => {
    if (!activeId) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") setActiveId(null);
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [activeId]);

  if (!taskId) {
    return (
      <div className="flex h-full flex-col items-center justify-center p-10 text-center">
        <FileSearch size={28} className="mb-3 text-[var(--tf-text-muted)] opacity-50" />
        <p className="text-[14px] font-medium text-[var(--tf-text)]">请先在右上角选择一个任务</p>
        <p className="mt-1 text-[12.5px] text-[var(--tf-text-muted)]">
          漏洞线索、绑定证据与复测记录按任务组织。
        </p>
      </div>
    );
  }

  return (
    <div className="mx-auto max-w-[1220px] space-y-4 p-6">
      {/* Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-1 rounded-xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-1">
          {[
            { key: "all", label: "全部", count: counts.all },
            { key: "draft", label: "待复核", count: counts.draft },
            { key: "confirmed", label: "已确认", count: counts.confirmed },
            { key: "fixed", label: "已修复", count: counts.fixed },
          ].map((item) => (
            <button
              key={item.key}
              type="button"
              onClick={() => setStatusFilter(item.key)}
              className={cn(
                "flex h-7 items-center gap-1.5 rounded-lg px-2.5 text-[12px] font-medium transition tabular-nums",
                statusFilter === item.key
                  ? "bg-[var(--tf-active)] text-[var(--tf-text)]"
                  : "text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text-secondary)]",
              )}
            >
              <span>{item.label}</span>
              <span className="tf-mono text-[10.5px] opacity-70">{item.count}</span>
            </button>
          ))}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="relative flex items-center">
            <Search size={13} className="pointer-events-none absolute left-2.5 text-[var(--tf-text-muted)]" />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="搜索漏洞标题、端点或类型…"
              className="h-8.5 w-[220px] rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-surface)] pl-8 pr-3 text-[12px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent-border)]"
            />
          </div>

          <select
            value={severityFilter}
            onChange={(e) => setSeverityFilter(e.target.value)}
            aria-label="按严重度筛选"
            className="h-8.5 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-surface)] px-2.5 text-[12px] text-[var(--tf-text)] outline-none"
          >
            <option value="all">全部级别</option>
            <option value="critical">严重</option>
            <option value="high">高危</option>
            <option value="medium">中危</option>
            <option value="low">低危</option>
            <option value="info">提示</option>
          </select>

          {canEdit && (
            <button
              type="button"
              onClick={onOpenCreate}
              className="inline-flex h-8.5 items-center gap-1.5 rounded-xl border border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)] px-3 text-[12px] font-medium text-[var(--tf-accent)] transition hover:bg-[var(--tf-accent)] hover:text-[var(--tf-on-accent)]"
            >
              <Plus size={13} /> 新建草稿
            </button>
          )}

          <Link
            href={`/task/?id=${encodeURIComponent(taskId)}`}
            className="inline-flex h-8.5 items-center gap-1 rounded-xl border border-[var(--tf-border)] px-2.5 text-[12px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
          >
            <ExternalLink size={12} /> 任务工作台
          </Link>
        </div>
      </div>

      {/* Single-Row Vulnerability List */}
      <div className="overflow-hidden rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] shadow-[var(--tf-highlight)]">
        {loading ? (
          <div className="space-y-2 p-5">
            <Skeleton className="h-12 w-full" />
            <Skeleton className="h-12 w-full" />
            <Skeleton className="h-12 w-full" />
          </div>
        ) : visible.length === 0 ? (
          <div className="flex flex-col items-center justify-center py-16 text-center">
            <ShieldAlert size={24} className="mb-2.5 text-[var(--tf-text-muted)] opacity-50" />
            <p className="text-[13.5px] font-medium text-[var(--tf-text)]">
              {findings.length === 0 ? "当前任务还没有漏洞线索" : "没有符合筛选条件的漏洞"}
            </p>
            <p className="mt-1 text-[12px] text-[var(--tf-text-muted)]">
              {findings.length === 0
                ? "Worker 发现并绑定真实观察后会自动生成漏洞草稿，也可手动新建。"
                : "尝试清空搜索词或切换状态筛选。"}
            </p>
          </div>
        ) : (
          <div className="overflow-x-auto">
            <div className="min-w-[820px]">
              {/* Table Header */}
              <div className="grid grid-cols-[72px_minmax(0,1.6fr)_minmax(0,1fr)_92px_88px_96px_32px] items-center gap-3 border-b border-[var(--tf-border)] bg-[var(--tf-surface-2)]/50 px-5 py-2.5 text-[11px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
                <span>级别</span>
                <span>漏洞标题</span>
                <span>位置 / 端点</span>
                <span>复核</span>
                <span>状态</span>
                <span className="text-right">证据 / CVSS</span>
                <span />
              </div>

              {/* Rows */}
              <div className="divide-y divide-[var(--tf-border)]">
                {visible.map((item) => {
                  const sev = SEV_META[item.severity] ?? { label: item.severity, tone: "neutral" as BadgeTone };
                  const st = STATUS_META[item.status] ?? { label: item.status, tone: "neutral" as BadgeTone };
                  const rev = REVIEW_META[item.review_state || "not_reviewed"] ?? {
                    label: item.review_state || "未复核",
                    tone: "neutral" as BadgeTone,
                  };
                  const isActive = activeId === item.id;

                  return (
                    <button
                      key={item.id}
                      type="button"
                      onClick={() => setActiveId(item.id)}
                      className={cn(
                        "group grid w-full grid-cols-[72px_minmax(0,1.6fr)_minmax(0,1fr)_92px_88px_96px_32px] items-center gap-3 px-5 py-3 text-left transition",
                        isActive
                          ? "bg-[var(--tf-accent-soft)]"
                          : "hover:bg-[var(--tf-hover)]",
                      )}
                    >
                      <div>
                        <Badge tone={sev.tone} className="w-13 justify-center">
                          {sev.label}
                        </Badge>
                      </div>

                      <div className="min-w-0">
                        <div className="truncate text-[13.5px] font-medium text-[var(--tf-text)] group-hover:text-[var(--tf-accent)] transition-colors">
                          {item.title}
                        </div>
                      </div>

                      <div className="tf-mono truncate text-[11.5px] text-[var(--tf-text-muted)]">
                        {item.location || item.vulnerability_type || "—"}
                      </div>

                      <div>
                        <Badge tone={rev.tone}>{rev.label}</Badge>
                      </div>

                      <div>
                        <Badge tone={st.tone} dot>
                          {st.label}
                        </Badge>
                      </div>

                      <div className="tf-mono text-right text-[11.5px] text-[var(--tf-text-secondary)] tabular-nums">
                        {item.cvss ? `CVSS ${item.cvss.score.toFixed(1)}` : `证据 v${item.evidence_version}`}
                      </div>

                      <div className="flex justify-end">
                        <ChevronRight
                          size={15}
                          className="text-[var(--tf-text-muted)] transition-transform group-hover:translate-x-0.5 group-hover:text-[var(--tf-text)]"
                        />
                      </div>
                    </button>
                  );
                })}
              </div>
            </div>
          </div>
        )}
      </div>

      {/* Vulnerability Report Slide-Over Sheet */}
      {activeId && (
        <FindingReportSheet
          taskId={taskId}
          findingId={activeId}
          traffic={traffic}
          reviews={reviews.filter((r) => r.finding_id === activeId)}
          canEdit={canEdit}
          canReview={canReview}
          onClose={() => setActiveId(null)}
          onChanged={onReloadTask}
        />
      )}

      {/* Create Draft Modal */}
      <CreateFindingModal
        open={createOpen}
        taskId={taskId}
        graph={graph}
        onClose={onCloseCreate}
        onCreated={async (createdId) => {
          onCloseCreate();
          await onReloadTask();
          setActiveId(createdId);
        }}
      />

      {/* Task-Level Report Modal */}
      <TaskReportModal
        open={reportOpen}
        taskId={taskId}
        report={report}
        onClose={onCloseReport}
        onSaved={onReloadTask}
      />
    </div>
  );
}

/* =========================================================================
 * Slide-Over Vulnerability Report Sheet (Report + Evidence + Retest/Review)
 * ========================================================================= */
function FindingReportSheet({
  taskId,
  findingId,
  traffic,
  reviews,
  canEdit,
  canReview,
  onClose,
  onChanged,
}: {
  taskId: string;
  findingId: string;
  traffic: Traffic[];
  reviews: FindingReview[];
  canEdit: boolean;
  canReview: boolean;
  onClose: () => void;
  onChanged: () => Promise<void>;
}) {
  const toast = useToast();
  const [tab, setTab] = useState<"report" | "evidence" | "verify">("report");
  const [detail, setDetail] = useState<FindingFull | null>(null);
  const [evidence, setEvidence] = useState<Evidence[]>([]);
  const [artifacts, setArtifacts] = useState<Artifact[]>([]);
  const [retests, setRetests] = useState<Retest[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);

  // Bind traffic form
  const [selectedTraffic, setSelectedTraffic] = useState("");
  const [bindRole, setBindRole] = useState("proof");
  const [bindNote, setBindNote] = useState("");

  // Manual evidence form: findings without captured traffic (e.g. a curl the
  // operator ran outside the platform) still need a proof binding to confirm.
  const [manualOpen, setManualOpen] = useState(false);
  const [manualMethod, setManualMethod] = useState("GET");
  const [manualURL, setManualURL] = useState("");
  const [manualStatus, setManualStatus] = useState("200");
  const [manualRequest, setManualRequest] = useState("");
  const [manualResponse, setManualResponse] = useState("");
  const [manualNote, setManualNote] = useState("");
  const [manualRole, setManualRole] = useState("proof");

  // Retest states
  const [autoRetestId, setAutoRetestId] = useState("");
  const [retestConclusion, setRetestConclusion] = useState("inconclusive");
  const [retestEvidence, setRetestEvidence] = useState("");
  const [retestNote, setRetestNote] = useState("");

  const loadDetail = useCallback(async () => {
    setLoading(true);
    try {
      const [d, ev, rt, art] = await Promise.all([
        api<FindingFull>(`/findings/${findingId}`),
        api<Evidence[]>(`/findings/${findingId}/evidence`).catch(() => [] as Evidence[]),
        api<Retest[]>(`/findings/${findingId}/retests`).catch(() => [] as Retest[]),
        api<Artifact[]>(`/findings/${findingId}/artifacts`).catch(() => [] as Artifact[]),
      ]);
      setDetail(d);
      setEvidence(ev);
      setRetests(rt);
      setArtifacts(art);
    } catch (cause) {
      toast.error("加载漏洞报告失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setLoading(false);
    }
  }, [findingId, toast]);

  useEffect(() => {
    setTab("report");
    void loadDetail();
  }, [loadDetail]);

  async function runAction(fn: () => Promise<unknown>, successMsg: string) {
    setBusy(true);
    try {
      await fn();
      await Promise.all([loadDetail(), onChanged()]);
      toast.success(successMsg);
    } catch (cause) {
      toast.error("操作失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  async function downloadFile(path: string, filename: string) {
    try {
      const res = await fetch(`/api/v1${path}`, { credentials: "same-origin" });
      if (!res.ok) throw new Error(`下载失败 (${res.status})`);
      const blob = await res.blob();
      const href = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = href;
      a.download = filename;
      a.click();
      setTimeout(() => URL.revokeObjectURL(href), 1000);
    } catch (cause) {
      toast.error("下载失败", cause instanceof Error ? cause.message : undefined);
    }
  }

  async function startAutoRetest() {
    if (!detail) return;
    setBusy(true);
    try {
      const created = await api<Retest>(`/findings/${detail.id}/retests`, {
        method: "POST",
        body: JSON.stringify({ mode: "auto" }),
      });
      setAutoRetestId(created.id);
      toast.info("自动复测已启动，正在等待结果…");
      for (let i = 0; i < 40; i += 1) {
        await new Promise((r) => setTimeout(r, 1000));
        const list = await api<Retest[]>(`/findings/${detail.id}/retests`);
        setRetests(list);
        const hit = list.find((e) => e.id === created.id);
        if (hit && ["completed", "failed"].includes(hit.status)) {
          if (hit.status === "failed") toast.error("自动复测失败", hit.error || "请查看复测记录");
          else toast.success("自动复测完成", "结论仅供参考，仍需人工复核");
          break;
        }
      }
      await Promise.all([loadDetail(), onChanged()]);
    } catch (cause) {
      toast.error("自动复测失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
      setAutoRetestId("");
    }
  }

  async function moveEvidence(bindingId: string, direction: number) {
    if (!detail) return;
    const ids = evidence.map((e) => e.binding_id);
    const at = ids.indexOf(bindingId);
    const next = at + direction;
    if (at < 0 || next < 0 || next >= ids.length) return;
    [ids[at], ids[next]] = [ids[next], ids[at]];
    await runAction(
      () =>
        api(`/findings/${detail.id}/evidence-order`, {
          method: "PUT",
          body: JSON.stringify({ binding_ids: ids }),
        }),
      "证据顺序已更新",
    );
  }

  const hasProof = evidence.some((e) => e.role === "proof");
  const pendingRetest = retests.find((r) => r.status === "pending");
  const sev = detail ? SEV_META[detail.severity] ?? { label: detail.severity, tone: "neutral" as BadgeTone } : null;
  const st = detail ? STATUS_META[detail.status] ?? { label: detail.status, tone: "neutral" as BadgeTone } : null;
  const rev = detail
    ? REVIEW_META[detail.review_state || "not_reviewed"] ?? { label: detail.review_state || "未复核", tone: "neutral" as BadgeTone }
    : null;

  return (
    <div
      className="fixed inset-0 z-[70] flex justify-end bg-[var(--tf-backdrop)] backdrop-blur-[2px]"
      onClick={onClose}
      role="dialog"
      aria-modal="true"
      aria-label="漏洞详情报告"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="tf-animate-in flex h-full w-full max-w-[860px] flex-col border-l border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] shadow-[var(--tf-shadow-lg)]"
      >
        {/* Sticky Report Header */}
        <div className="shrink-0 border-b border-[var(--tf-border)] bg-[var(--tf-surface)] px-6 py-4">
          <div className="flex items-start justify-between gap-4">
            <div className="min-w-0 flex-1">
              {loading && !detail ? (
                <Skeleton className="h-6 w-2/3" />
              ) : (
                detail && (
                  <>
                    <div className="flex flex-wrap items-center gap-2">
                      {sev && <Badge tone={sev.tone}>{sev.label}</Badge>}
                      {st && <Badge tone={st.tone} dot>{st.label}</Badge>}
                      {rev && <Badge tone={rev.tone}>{rev.label}</Badge>}
                      {detail.cvss && (
                        <Badge tone="neutral">
                          CVSS {detail.cvss.version} · {detail.cvss.score.toFixed(1)}
                        </Badge>
                      )}
                      <span className="tf-mono text-[11px] text-[var(--tf-text-muted)]">
                        证据 v{detail.evidence_version}
                      </span>
                    </div>
                    <h2 className="mt-2 text-[18px] font-semibold leading-snug text-[var(--tf-text)]">
                      {detail.title}
                    </h2>
                    <p className="tf-mono mt-1 truncate text-[12px] text-[var(--tf-text-muted)]">
                      {detail.location || "未填写位置"}
                      {detail.vulnerability_type ? ` · ${detail.vulnerability_type}` : ""}
                    </p>
                  </>
                )
              )}
            </div>

            <button
              type="button"
              onClick={onClose}
              title="关闭 (Esc)"
              className="rounded-lg p-1.5 text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
            >
              <X size={16} />
            </button>
          </div>

          {/* Primary Actions + Sub-tabs */}
          {detail && (
            <div className="mt-4 flex flex-wrap items-center justify-between gap-3">
              <div className="inline-flex items-center gap-1 rounded-xl border border-[var(--tf-border)] bg-[var(--tf-canvas)]/70 p-0.5 text-[12px]">
                {[
                  { key: "report" as const, label: "漏洞报告" },
                  { key: "evidence" as const, label: `相关证据 (${evidence.length + artifacts.length})` },
                  { key: "verify" as const, label: `复核与复测 (${reviews.length + retests.length})` },
                ].map((item) => (
                  <button
                    key={item.key}
                    type="button"
                    onClick={() => setTab(item.key)}
                    className={cn(
                      "rounded-lg px-3 py-1 font-medium transition",
                      tab === item.key
                        ? "bg-[var(--tf-active)] text-[var(--tf-text)]"
                        : "text-[var(--tf-text-muted)] hover:text-[var(--tf-text-secondary)]",
                    )}
                  >
                    {item.label}
                  </button>
                ))}
              </div>

              <div className="flex flex-wrap items-center gap-2">
                {canReview && detail.status === "draft" && (
                  <button
                    type="button"
                    disabled={busy || !hasProof}
                    title={!hasProof ? "确认前至少需绑定一份「漏洞证明 (Proof)」证据" : undefined}
                    onClick={() =>
                      void runAction(
                        () =>
                          api(`/findings/${detail.id}:confirm`, {
                            method: "POST",
                            body: JSON.stringify({ version: detail.version }),
                          }),
                        "漏洞已确认并纳入正式报告",
                      )
                    }
                    className="inline-flex h-8 items-center gap-1.5 rounded-lg bg-[var(--tf-accent)] px-3.5 text-[12px] font-semibold text-[var(--tf-on-accent)] transition hover:bg-[var(--tf-accent-hover)] disabled:opacity-40"
                  >
                    <Check size={13} /> 确认漏洞
                  </button>
                )}

                {detail.status !== "draft" && (
                  <>
                    <button
                      type="button"
                      disabled={busy || Boolean(autoRetestId)}
                      onClick={() => void startAutoRetest()}
                      className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface-2)] px-3 text-[12px] font-medium text-[var(--tf-text)] hover:bg-[var(--tf-hover)] disabled:opacity-45"
                    >
                      {autoRetestId ? <Loader2 size={12} className="animate-spin" /> : <FlaskConical size={12} />}
                      {autoRetestId ? "自动复测中…" : "自动复测"}
                    </button>

                    {canReview && (detail.review_state || "not_reviewed") === "not_reviewed" && (
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() =>
                          void runAction(
                            () => api(`/findings/${detail.id}/review`, { method: "POST" }),
                            "已派发独立复核方向",
                          )
                        }
                        className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)] px-3 text-[12px] font-medium text-[var(--tf-accent)] hover:bg-[var(--tf-accent)] hover:text-[var(--tf-on-accent)] disabled:opacity-45"
                      >
                        <ShieldCheck size={12} /> 派发独立复核
                      </button>
                    )}
                  </>
                )}
              </div>
            </div>
          )}
        </div>

        {/* Scrollable Sheet Body */}
        <div className="min-h-0 flex-1 overflow-y-auto p-6">
          {loading && !detail ? (
            <div className="space-y-4">
              <Skeleton className="h-24 w-full" />
              <Skeleton className="h-32 w-full" />
              <Skeleton className="h-28 w-full" />
            </div>
          ) : !detail ? (
            <p className="py-16 text-center text-[13px] text-[var(--tf-text-muted)]">无法加载漏洞详情</p>
          ) : tab === "report" ? (
            /* ---------- Tab 1: Structured Vulnerability Report ---------- */
            <div className="space-y-5">
              {!hasProof && detail.status === "draft" && (
                <div className="flex items-center justify-between gap-3 rounded-xl border border-[var(--tf-warn-border)] bg-[var(--tf-warn-soft)] px-4 py-3 text-[12.5px] text-[var(--tf-warn)]">
                  <span className="flex items-center gap-2">
                    <AlertTriangle size={15} className="shrink-0" />
                    当前尚未绑定 Proof 证据，确认漏洞前需先绑定真实流量或截图证据。
                  </span>
                  <button
                    type="button"
                    onClick={() => setTab("evidence")}
                    className="shrink-0 rounded-lg border border-[var(--tf-warn-border)] bg-[var(--tf-surface)] px-2.5 py-1 text-[11.5px] font-medium text-[var(--tf-text)] hover:bg-[var(--tf-hover)]"
                  >
                    去绑定证据
                  </button>
                </div>
              )}

              <ReportSection title="安全影响 (Impact)" content={detail.impact} empty="未填写影响说明" />
              <ReportSection title="前置条件 (Preconditions)" content={detail.preconditions} empty="无特殊前置条件" />

              <section className="rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5 shadow-[var(--tf-highlight)]">
                <h3 className="mb-3 text-[12px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
                  复现步骤 (Reproduction Steps)
                </h3>
                {detail.reproduction_steps && detail.reproduction_steps.length > 0 ? (
                  <ol className="list-decimal space-y-2 pl-5 text-[13px] leading-relaxed text-[var(--tf-text)]/95">
                    {detail.reproduction_steps.map((step, i) => (
                      <li key={i} className="break-words">
                        {step}
                      </li>
                    ))}
                  </ol>
                ) : (
                  <p className="text-[12.5px] text-[var(--tf-text-muted)]">暂无复现步骤</p>
                )}
              </section>

              <ReportSection title="观察结果 (Observed Result)" content={detail.observed_result} empty="未填写观察结果" />
              <ReportSection title="修复建议 (Recommendation)" content={detail.recommendation} empty="未填写修复建议" />

              {/* Quick Evidence Preview inside the Report */}
              <section className="rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5 shadow-[var(--tf-highlight)]">
                <div className="mb-3 flex items-center justify-between">
                  <h3 className="text-[12px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
                    已绑定证据速览（{evidence.length + artifacts.length}）
                  </h3>
                  <button
                    type="button"
                    onClick={() => setTab("evidence")}
                    className="text-[12px] font-medium text-[var(--tf-accent)] hover:underline"
                  >
                    管理全部证据 →
                  </button>
                </div>
                {evidence.length === 0 && artifacts.length === 0 ? (
                  <p className="text-[12.5px] text-[var(--tf-text-muted)]">尚未绑定证据。</p>
                ) : (
                  <div className="space-y-2">
                    {evidence.map((ev, idx) => (
                      <div
                        key={ev.binding_id}
                        className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-[var(--tf-border)] bg-[var(--tf-canvas)]/60 px-3.5 py-2.5 text-[12px]"
                      >
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-2">
                            <span className="tf-mono text-[11px] text-[var(--tf-text-muted)]">#{idx + 1}</span>
                            <Badge tone={ev.role === "proof" ? "success" : "neutral"}>
                              {ROLE_LABELS[ev.role] || ev.role}
                            </Badge>
                            <span className="truncate font-medium text-[var(--tf-text)]">
                              {ev.note || "未填写说明"}
                            </span>
                          </div>
                          <div className="tf-mono mt-1 truncate text-[11px] text-[var(--tf-text-muted)]">
                            {ev.screenshot_sha256
                              ? `浏览器截图 · ${ev.metadata.title || ev.metadata.url || "页面观察"} · SHA ${ev.screenshot_sha256.slice(0, 12)}`
                              : `${ev.metadata.method || "HTTP"} ${visibleURL(ev.metadata.url || "")} → ${ev.metadata.status_code ?? ""} · 响应 ${ev.response_sha256?.slice(0, 12) ?? ""}`}
                          </div>
                        </div>
                        {canReview && !ev.screenshot_sha256 && (
                          <button
                            type="button"
                            onClick={() =>
                              void downloadFile(
                                `/evidence-bindings/${ev.binding_id}/body?part=response`,
                                "evidence-response.bin",
                              )
                            }
                            className="inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--tf-border-strong)] px-2.5 text-[11.5px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
                          >
                            <Download size={11} /> 校验下载
                          </button>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </section>
            </div>
          ) : tab === "evidence" ? (
            /* ---------- Tab 2: Evidence Management ---------- */
            <div className="space-y-5">
              <TriDiffPanel
                traffic={traffic}
                findings={[{ ...detail, task_id: detail.task_id ?? taskId }]}
              />

              {/* Bound HTTP / Screenshot Evidence */}
              <section className="space-y-3 rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5">
                <h3 className="text-[12px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
                  HTTP 与截图证据（{evidence.length}）
                </h3>
                {evidence.length === 0 ? (
                  <p className="py-4 text-[12.5px] text-[var(--tf-text-muted)]">暂无绑定证据。</p>
                ) : (
                  <div className="space-y-2.5">
                    {evidence.map((ev, index) => (
                      <div
                        key={ev.binding_id}
                        className="rounded-xl border border-[var(--tf-border)] bg-[var(--tf-canvas)]/55 p-3.5"
                      >
                        <div className="flex flex-wrap items-start justify-between gap-2">
                          <div className="min-w-0 flex-1">
                            <div className="flex items-center gap-2">
                              <span className="tf-mono text-[11px] text-[var(--tf-text-muted)]">#{index + 1}</span>
                              <Badge tone={ev.role === "proof" ? "success" : "neutral"}>
                                {ROLE_LABELS[ev.role] || ev.role}
                              </Badge>
                              <span className="text-[13px] font-medium text-[var(--tf-text)]">
                                {ev.note || "未填写说明"}
                              </span>
                            </div>
                            <p className="tf-mono mt-1 text-[11.5px] text-[var(--tf-text-secondary)]">
                              {ev.screenshot_sha256
                                ? `浏览器截图 · ${ev.metadata.title || ev.metadata.url || "页面观察"}`
                                : `${ev.metadata.method} ${visibleURL(ev.metadata.url || "")} → ${ev.metadata.status_code}`}
                            </p>
                            <p className="tf-mono mt-0.5 text-[10.5px] text-[var(--tf-text-muted)]">
                              {ev.screenshot_sha256
                                ? `截图 SHA-256 ${ev.screenshot_sha256.slice(0, 16)}`
                                : `请求 ${ev.request_sha256?.slice(0, 12)} · 响应 ${ev.response_sha256?.slice(0, 12)}`}
                            </p>
                          </div>

                          {canReview && (
                            <div className="flex items-center gap-1">
                              <button
                                type="button"
                                disabled={busy || index === 0}
                                onClick={() => void moveEvidence(ev.binding_id, -1)}
                                title="上移"
                                className="rounded p-1 text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] disabled:opacity-30"
                              >
                                <ArrowUp size={13} />
                              </button>
                              <button
                                type="button"
                                disabled={busy || index === evidence.length - 1}
                                onClick={() => void moveEvidence(ev.binding_id, 1)}
                                title="下移"
                                className="rounded p-1 text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] disabled:opacity-30"
                              >
                                <ArrowDown size={13} />
                              </button>
                              {!ev.screenshot_sha256 && (
                                <button
                                  type="button"
                                  onClick={() =>
                                    void downloadFile(
                                      `/evidence-bindings/${ev.binding_id}/body?part=response`,
                                      "evidence-response.bin",
                                    )
                                  }
                                  className="inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--tf-border)] px-2 text-[11px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)]"
                                >
                                  <Download size={11} /> 下载
                                </button>
                              )}
                              <button
                                type="button"
                                disabled={busy}
                                onClick={() =>
                                  void runAction(
                                    () => api(`/evidence-bindings/${ev.binding_id}`, { method: "DELETE" }),
                                    "已解除证据绑定",
                                  )
                                }
                                title="解除绑定"
                                className="rounded p-1 text-[var(--tf-text-muted)] hover:bg-[var(--tf-danger-soft)] hover:text-[var(--tf-danger)]"
                              >
                                <Trash2 size={13} />
                              </button>
                            </div>
                          )}
                        </div>
                      </div>
                    ))}
                  </div>
                )}

                {artifacts.length > 0 && (
                  <div className="space-y-2 border-t border-[var(--tf-border)] pt-4">
                    <h4 className="text-[11.5px] font-semibold text-[var(--tf-text-muted)]">非 HTTP 证据</h4>
                    {artifacts.map((art) => (
                      <div
                        key={art.id}
                        className="flex items-center justify-between gap-3 rounded-xl border border-[var(--tf-border)] bg-[var(--tf-canvas)]/55 px-3.5 py-2.5 text-[12px]"
                      >
                        <div className="min-w-0 flex-1">
                          <div className="font-medium text-[var(--tf-text)]">
                            {art.kind} · {ROLE_LABELS[art.role] || art.role}
                          </div>
                          <div className="tf-mono text-[11px] text-[var(--tf-text-muted)]">
                            {art.note || "未填写说明"} · {art.media_type} · {art.size_bytes} B · SHA {art.sha256.slice(0, 12)}
                          </div>
                        </div>
                        <button
                          type="button"
                          onClick={() => void downloadFile(`/artifacts/${art.id}/body`, `${art.kind}.bin`)}
                          className="inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--tf-border)] px-2.5 text-[11px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)]"
                        >
                          <Download size={11} /> 下载
                        </button>
                      </div>
                    ))}
                  </div>
                )}

                {(canEdit || canReview) && (
                  <div className="space-y-3 border-t border-[var(--tf-border)] pt-4">
                    <h4 className="flex items-center gap-1.5 text-[12px] font-semibold text-[var(--tf-text)]">
                      <Link2 size={13} className="text-[var(--tf-accent)]" /> 绑定新流量证据
                    </h4>
                    <div className="grid gap-2.5 sm:grid-cols-2">
                      <select
                        value={selectedTraffic}
                        onChange={(e) => setSelectedTraffic(e.target.value)}
                        className="h-9 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12px] text-[var(--tf-text)] sm:col-span-2"
                      >
                        <option value="">选择已录制的 HTTP 流量…</option>
                        {traffic.map((t) => (
                          <option key={t.id} value={t.id}>
                            [{t.method} {t.status_code}] {visibleURL(t.url)}
                          </option>
                        ))}
                      </select>
                      <select
                        value={bindRole}
                        onChange={(e) => setBindRole(e.target.value)}
                        className="h-9 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12px] text-[var(--tf-text)]"
                      >
                        {Object.entries(ROLE_LABELS).map(([v, l]) => (
                          <option key={v} value={v}>
                            {l}
                          </option>
                        ))}
                      </select>
                      <input
                        value={bindNote}
                        onChange={(e) => setBindNote(e.target.value)}
                        placeholder="说明这份流量证明了什么…"
                        className="h-9 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent)]"
                      />
                    </div>
                    <button
                      type="button"
                      disabled={busy || !selectedTraffic}
                      onClick={() =>
                        void runAction(async () => {
                          await api(`/findings/${detail.id}/evidence`, {
                            method: "POST",
                            body: JSON.stringify({ traffic_id: selectedTraffic, role: bindRole, note: bindNote }),
                          });
                          setSelectedTraffic("");
                          setBindNote("");
                        }, "流量已保存为不可变证据")
                      }
                      className="inline-flex h-8.5 items-center gap-1.5 rounded-xl bg-[var(--tf-accent)] px-4 text-[12px] font-medium text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)] disabled:opacity-40"
                    >
                      <Plus size={13} /> 绑定证据
                    </button>
                  </div>
                )}
                {(canEdit || canReview) && (
                  <div className="space-y-3 border-t border-[var(--tf-border)] pt-4">
                    <button
                      type="button"
                      onClick={() => setManualOpen((open) => !open)}
                      className="flex items-center gap-1.5 text-[12px] font-semibold text-[var(--tf-text)]"
                    >
                      <Link2 size={13} className="text-[var(--tf-accent)]" />
                      {manualOpen ? "收起手工证据" : "没有录制流量？粘贴手工证据"}
                    </button>
                    {manualOpen && (
                      <>
                        <div className="grid gap-2.5 sm:grid-cols-2">
                          <select
                            value={manualMethod}
                            onChange={(e) => setManualMethod(e.target.value)}
                            className="h-9 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12px]"
                          >
                            {["GET", "POST", "PUT", "PATCH", "DELETE", "HEAD"].map((m) => (
                              <option key={m} value={m}>{m}</option>
                            ))}
                          </select>
                          <input
                            value={manualStatus}
                            onChange={(e) => setManualStatus(e.target.value)}
                            placeholder="状态码"
                            className="h-9 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12px]"
                          />
                          <input
                            value={manualURL}
                            onChange={(e) => setManualURL(e.target.value)}
                            placeholder="https://目标/路径?参数=payload"
                            className="h-9 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12px] sm:col-span-2"
                          />
                          <select
                            value={manualRole}
                            onChange={(e) => setManualRole(e.target.value)}
                            className="h-9 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12px]"
                          >
                            {Object.entries(ROLE_LABELS).map(([v, l]) => (
                              <option key={v} value={v}>{l}</option>
                            ))}
                          </select>
                          <input
                            value={manualNote}
                            onChange={(e) => setManualNote(e.target.value)}
                            placeholder="说明这份手工证据证明了什么…"
                            className="h-9 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12px]"
                          />
                          <textarea
                            value={manualRequest}
                            onChange={(e) => setManualRequest(e.target.value)}
                            placeholder="请求原文（可空，建议含完整 curl 与请求头）"
                            rows={3}
                            className="rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 py-2 font-mono text-[11.5px] sm:col-span-2"
                          />
                          <textarea
                            value={manualResponse}
                            onChange={(e) => setManualResponse(e.target.value)}
                            placeholder="响应原文（必填：状态行/响应头/关键片段）"
                            rows={5}
                            className="rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 py-2 font-mono text-[11.5px] sm:col-span-2"
                          />
                        </div>
                        <button
                          type="button"
                          disabled={busy || !manualURL.trim() || !manualResponse.trim()}
                          onClick={() =>
                            void runAction(async () => {
                              await api(`/findings/${detail.id}/evidence`, {
                                method: "POST",
                                body: JSON.stringify({
                                  manual: {
                                    method: manualMethod,
                                    url: manualURL.trim(),
                                    status: Number.parseInt(manualStatus, 10) || 0,
                                    title: manualNote,
                                    request: manualRequest,
                                    response: manualResponse,
                                  },
                                  role: manualRole,
                                  note: manualNote,
                                }),
                              });
                              setManualURL("");
                              setManualRequest("");
                              setManualResponse("");
                              setManualNote("");
                              setManualOpen(false);
                            }, "手工证据已保存为不可变证据")
                          }
                          className="inline-flex h-8.5 items-center gap-1.5 rounded-xl bg-[var(--tf-accent)] px-4 text-[12px] font-medium text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)] disabled:opacity-40"
                        >
                          <Plus size={13} /> 保存为证据
                        </button>
                      </>
                    )}
                  </div>
                )}
              </section>

              {/* Source Quotes & Browser Evidence (bridged cleanly) */}
              <div className="tf-legacy-bridge space-y-4">
                <SourceQuotes
                  taskID={taskId}
                  findingID={detail.id}
                  canBind={Boolean(canEdit || canReview)}
                  onChanged={async () => {
                    await Promise.all([loadDetail(), onChanged()]);
                  }}
                />
                <BrowserEvidence
                  taskID={taskId}
                  findingID={detail.id}
                  canBind={Boolean(canEdit || canReview)}
                  canReview={Boolean(canReview)}
                  onChanged={async () => {
                    await Promise.all([loadDetail(), onChanged()]);
                  }}
                />
              </div>
            </div>
          ) : (
            /* ---------- Tab 3: Independent Reviews & Retests ---------- */
            <div className="space-y-5">
              <section className="space-y-3 rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5">
                <h3 className="text-[12px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
                  独立复核记录（{reviews.length}）
                </h3>
                {reviews.length === 0 ? (
                  <p className="text-[12.5px] text-[var(--tf-text-muted)]">
                    暂无独立复核记录。确认后可在顶部点击「派发独立复核」用独立上下文重新取证。
                  </p>
                ) : (
                  <div className="space-y-2.5">
                    {reviews.map((item) => {
                      const rm = REVIEW_META[item.verdict || item.state] ?? {
                        label: item.verdict || item.state,
                        tone: "neutral" as BadgeTone,
                      };
                      return (
                        <div
                          key={item.id}
                          className="rounded-xl border border-[var(--tf-border)] bg-[var(--tf-canvas)]/55 p-3.5 text-[12px]"
                        >
                          <div className="flex items-center gap-2">
                            <Badge tone={rm.tone}>{rm.label}</Badge>
                            <span className="tf-mono text-[11px] text-[var(--tf-text-muted)]">
                              证据 v{item.evidence_version}
                            </span>
                            <span className="tf-mono ml-auto text-[11px] text-[var(--tf-text-muted)]">
                              {new Date(item.created_at).toLocaleString("zh-CN")}
                            </span>
                          </div>
                          {item.verdict === "verified" && (
                            <p className="tf-mono mt-1.5 text-[11px] text-[var(--tf-text-secondary)]">
                              baseline {item.baseline_id?.slice(0, 8) || "—"} · proof {item.proof_id?.slice(0, 8) || "—"} · control{" "}
                              {item.control_id?.slice(0, 8) || "—"}
                            </p>
                          )}
                          {item.note && <p className="mt-1.5 text-[var(--tf-text-secondary)]">{item.note}</p>}
                        </div>
                      );
                    })}
                  </div>
                )}
              </section>

              <section className="space-y-3 rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5">
                <div className="flex items-center justify-between">
                  <h3 className="text-[12px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
                    复测历史（{retests.length}）
                  </h3>
                  {canReview && detail.status !== "draft" && (
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() =>
                        void runAction(
                          () => api(`/findings/${detail.id}/retests`, { method: "POST" }),
                          "人工复测记录已创建",
                        )
                      }
                      className="text-[12px] font-medium text-[var(--tf-accent)] hover:underline"
                    >
                      + 创建人工复测
                    </button>
                  )}
                </div>

                {retests.length === 0 ? (
                  <p className="text-[12.5px] text-[var(--tf-text-muted)]">暂无复测记录。</p>
                ) : (
                  <div className="space-y-2.5">
                    {retests.map((rt) => (
                      <div
                        key={rt.id}
                        className="rounded-xl border border-[var(--tf-border)] bg-[var(--tf-canvas)]/55 p-3.5 text-[12px]"
                      >
                        <div className="flex items-center gap-2">
                          <Badge tone={rt.conclusion === "fixed" ? "success" : rt.conclusion === "still_vulnerable" ? "danger" : "neutral"}>
                            {CONCLUSION_LABELS[rt.conclusion || ""] || "待完成"}
                          </Badge>
                          <span className="text-[var(--tf-text-secondary)]">
                            {rt.trigger === "auto" ? "自动复测" : "人工复测"} · {rt.status}
                          </span>
                          <span className="tf-mono ml-auto text-[11px] text-[var(--tf-text-muted)]">
                            {new Date(rt.created_at).toLocaleString("zh-CN")}
                          </span>
                        </div>
                        {rt.observations?.previous?.status_code !== undefined && (
                          <p className="tf-mono mt-1.5 text-[11.5px] text-[var(--tf-text-secondary)]">
                            旧观察 HTTP {rt.observations.previous.status_code} → 新观察 HTTP{" "}
                            {rt.observations.current?.status_code ?? "—"}
                            {rt.observations.rule ? `（${rt.observations.rule}）` : ""}
                          </p>
                        )}
                        {rt.error && <p className="mt-1 text-[var(--tf-danger)]">{rt.error}</p>}
                        {rt.note && <p className="mt-1 text-[var(--tf-text-secondary)]">{rt.note}</p>}
                      </div>
                    ))}
                  </div>
                )}

                {pendingRetest && canReview && (
                  <div className="space-y-3 border-t border-[var(--tf-border)] pt-4">
                    <h4 className="text-[12px] font-semibold text-[var(--tf-text)]">完成待办人工复测</h4>
                    <div className="grid gap-2.5 sm:grid-cols-2">
                      <select
                        value={retestEvidence}
                        onChange={(e) => setRetestEvidence(e.target.value)}
                        className="h-9 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12px] text-[var(--tf-text)] sm:col-span-2"
                      >
                        <option value="">选择 Verification 复测证据…</option>
                        {evidence
                          .filter((e) => e.role === "verification")
                          .map((e) => (
                            <option key={e.binding_id} value={e.binding_id}>
                              {e.note || e.snapshot_id}
                            </option>
                          ))}
                      </select>
                      <select
                        value={retestConclusion}
                        onChange={(e) => setRetestConclusion(e.target.value)}
                        className="h-9 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12px] text-[var(--tf-text)]"
                      >
                        <option value="inconclusive">暂无法判断</option>
                        <option value="still_vulnerable">仍存在漏洞</option>
                        <option value="fixed">已修复</option>
                      </select>
                      <input
                        value={retestNote}
                        onChange={(e) => setRetestNote(e.target.value)}
                        placeholder="复测说明…"
                        className="h-9 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12px] text-[var(--tf-text)]"
                      />
                    </div>
                    <button
                      type="button"
                      disabled={busy || !retestEvidence}
                      onClick={() =>
                        void runAction(
                          () =>
                            api(`/retests/${pendingRetest.id}:complete`, {
                              method: "POST",
                              body: JSON.stringify({
                                conclusion: retestConclusion,
                                note: retestNote,
                                binding_ids: [retestEvidence],
                              }),
                            }),
                          "复测结论已保存",
                        )
                      }
                      className="h-8.5 rounded-xl bg-[var(--tf-accent)] px-4 text-[12px] font-medium text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)] disabled:opacity-40"
                    >
                      保存复测结论
                    </button>
                  </div>
                )}
              </section>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

function ReportSection({ title, content, empty }: { title: string; content?: string; empty: string }) {
  return (
    <section className="rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5 shadow-[var(--tf-highlight)]">
      <h3 className="mb-2 text-[12px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
        {title}
      </h3>
      {content?.trim() ? (
        <p className="whitespace-pre-wrap break-words text-[13px] leading-[1.7] text-[var(--tf-text)]/95">
          {content}
        </p>
      ) : (
        <p className="text-[12.5px] text-[var(--tf-text-muted)]">{empty}</p>
      )}
    </section>
  );
}

/* =========================================================================
 * Create Finding Draft Modal
 * ========================================================================= */
function CreateFindingModal({
  open,
  taskId,
  graph,
  onClose,
  onCreated,
}: {
  open: boolean;
  taskId: string;
  graph: Graph | null;
  onClose: () => void;
  onCreated: (id: string) => Promise<void>;
}) {
  const toast = useToast();
  const [title, setTitle] = useState("");
  const [vulnType, setVulnType] = useState("");
  const [location, setLocation] = useState("");
  const [severity, setSeverity] = useState("medium");
  const [assetId, setAssetId] = useState("");
  const [preconditions, setPreconditions] = useState("");
  const [impact, setImpact] = useState("");
  const [steps, setSteps] = useState("");
  const [observed, setObserved] = useState("");
  const [recommendation, setRecommendation] = useState("");
  const [busy, setBusy] = useState(false);

  const assets = useMemo(
    () =>
      Array.from(
        new Map(
          (graph?.anchors || []).map((a) => [a.asset_id, { id: a.asset_id, label: `${a.asset_kind} · ${a.asset_value}` }]),
        ).values(),
      ),
    [graph],
  );

  async function submit() {
    if (!taskId || !assetId || !title.trim() || !vulnType.trim() || !location.trim() || busy) return;
    setBusy(true);
    try {
      const created = await api<FindingSummary>("/findings", {
        method: "POST",
        body: JSON.stringify({
          task_id: taskId,
          title: title.trim(),
          vulnerability_type: vulnType.trim(),
          location: location.trim(),
          severity,
          asset_ids: [assetId],
          preconditions,
          impact,
          reproduction_steps: steps.split("\n").map((l) => l.trim()).filter(Boolean),
          observed_result: observed,
          recommendation,
        }),
      });
      toast.success("漏洞草稿已创建，请绑定证据");
      setTitle("");
      setVulnType("");
      setLocation("");
      setAssetId("");
      setPreconditions("");
      setImpact("");
      setSteps("");
      setObserved("");
      setRecommendation("");
      await onCreated(created.id);
    } catch (cause) {
      toast.error("创建失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  const inputClass =
    "w-full rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 py-2 text-[12.5px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent)]";

  return (
    <Modal open={open} onClose={onClose} title="新建漏洞草稿" widthClass="max-w-[620px]">
      <div className="max-h-[70vh] space-y-3 overflow-y-auto pr-1">
        <div className="grid gap-3 sm:grid-cols-2">
          <label className="space-y-1 sm:col-span-2">
            <span className="text-[11.5px] text-[var(--tf-text-secondary)]">标题 *</span>
            <input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="例如：购物车接口水平越权 (IDOR)" className={inputClass} />
          </label>
          <label className="space-y-1">
            <span className="text-[11.5px] text-[var(--tf-text-secondary)]">漏洞类型 *</span>
            <input value={vulnType} onChange={(e) => setVulnType(e.target.value)} placeholder="broken_object_level_authorization" className={inputClass} />
          </label>
          <label className="space-y-1">
            <span className="text-[11.5px] text-[var(--tf-text-secondary)]">严重级别</span>
            <select value={severity} onChange={(e) => setSeverity(e.target.value)} className={inputClass}>
              {Object.entries(SEV_META).map(([k, v]) => (
                <option key={k} value={k}>
                  {v.label}
                </option>
              ))}
            </select>
          </label>
          <label className="space-y-1">
            <span className="text-[11.5px] text-[var(--tf-text-secondary)]">受影响资产 *</span>
            <select value={assetId} onChange={(e) => setAssetId(e.target.value)} className={inputClass}>
              <option value="">选择资产</option>
              {assets.map((a) => (
                <option key={a.id} value={a.id}>
                  {a.label}
                </option>
              ))}
            </select>
          </label>
          <label className="space-y-1">
            <span className="text-[11.5px] text-[var(--tf-text-secondary)]">位置 / 端点 *</span>
            <input value={location} onChange={(e) => setLocation(e.target.value)} placeholder="/rest/basket/{id}" className={inputClass} />
          </label>
          <label className="space-y-1 sm:col-span-2">
            <span className="text-[11.5px] text-[var(--tf-text-secondary)]">前置条件</span>
            <textarea rows={2} value={preconditions} onChange={(e) => setPreconditions(e.target.value)} className={inputClass} />
          </label>
          <label className="space-y-1 sm:col-span-2">
            <span className="text-[11.5px] text-[var(--tf-text-secondary)]">安全影响</span>
            <textarea rows={2} value={impact} onChange={(e) => setImpact(e.target.value)} className={inputClass} />
          </label>
          <label className="space-y-1 sm:col-span-2">
            <span className="text-[11.5px] text-[var(--tf-text-secondary)]">复现步骤（每行一步）</span>
            <textarea rows={3} value={steps} onChange={(e) => setSteps(e.target.value)} className={inputClass} />
          </label>
          <label className="space-y-1 sm:col-span-2">
            <span className="text-[11.5px] text-[var(--tf-text-secondary)]">观察结果</span>
            <textarea rows={2} value={observed} onChange={(e) => setObserved(e.target.value)} className={inputClass} />
          </label>
          <label className="space-y-1 sm:col-span-2">
            <span className="text-[11.5px] text-[var(--tf-text-secondary)]">修复建议</span>
            <textarea rows={2} value={recommendation} onChange={(e) => setRecommendation(e.target.value)} className={inputClass} />
          </label>
        </div>

        <div className="flex justify-end gap-2 pt-2">
          <button type="button" onClick={onClose} className="h-8.5 rounded-xl px-3.5 text-[12.5px] text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)]">
            取消
          </button>
          <button
            type="button"
            disabled={busy || !assetId || !title.trim() || !vulnType.trim() || !location.trim()}
            onClick={() => void submit()}
            className="h-8.5 rounded-xl bg-[var(--tf-accent)] px-4 text-[12.5px] font-medium text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)] disabled:opacity-40"
          >
            {busy ? "创建中…" : "创建草稿"}
          </button>
        </div>
      </div>
    </Modal>
  );
}

/* =========================================================================
 * Task-Level Summary Report & Export Modal
 * ========================================================================= */
function TaskReportModal({
  open,
  taskId,
  report,
  onClose,
  onSaved,
}: {
  open: boolean;
  taskId: string;
  report: Report | null;
  onClose: () => void;
  onSaved: () => Promise<void>;
}) {
  const toast = useToast();
  const [editing, setEditing] = useState(false);
  const [body, setBody] = useState("");
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    if (open && report) {
      setBody(report.body);
      setEditing(false);
    }
  }, [open, report]);

  async function save() {
    if (!report || busy) return;
    setBusy(true);
    try {
      await api(`/tasks/${taskId}/report`, {
        method: "PUT",
        body: JSON.stringify({
          body,
          version: report.version,
          evidence_version: report.current_evidence_version,
        }),
      });
      toast.success("任务汇总报告已保存");
      setEditing(false);
      await onSaved();
    } catch (cause) {
      toast.error("保存失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  const exportBase = `/api/v1/tasks/${taskId}/export`;

  return (
    <Modal open={open} onClose={onClose} title="任务汇总报告与导出" widthClass="max-w-[780px]">
      <div className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            {report && <Badge tone="neutral">v{report.version}</Badge>}
            {report?.stale && (
              <Badge tone="warn">
                <AlertTriangle size={11} /> 证据已更新
              </Badge>
            )}
          </div>
          <div className="flex flex-wrap items-center gap-1.5">
            {!editing && report && (
              <button
                type="button"
                onClick={() => setEditing(true)}
                className="inline-flex h-7.5 items-center gap-1 rounded-lg border border-[var(--tf-border-strong)] px-2.5 text-[12px] text-[var(--tf-text)] hover:bg-[var(--tf-hover)]"
              >
                <Pencil size={12} /> 编辑正文
              </button>
            )}
            {editing && (
              <>
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => void save()}
                  className="inline-flex h-7.5 items-center gap-1 rounded-lg bg-[var(--tf-accent)] px-3 text-[12px] font-medium text-[var(--tf-on-accent)]"
                >
                  <Save size={12} /> 保存
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setBody(report?.body ?? "");
                    setEditing(false);
                  }}
                  className="h-7.5 rounded-lg px-2 text-[12px] text-[var(--tf-text-muted)]"
                >
                  取消
                </button>
              </>
            )}
            <a
              href={`${exportBase}?format=markdown`}
              download
              className="inline-flex h-7.5 items-center gap-1 rounded-lg border border-[var(--tf-border)] px-2.5 text-[11.5px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)]"
            >
              <Download size={12} /> Markdown
            </a>
            <a
              href={`${exportBase}?format=json`}
              download
              className="inline-flex h-7.5 items-center gap-1 rounded-lg border border-[var(--tf-border)] px-2.5 text-[11.5px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)]"
            >
              <Download size={12} /> JSON
            </a>
            <a
              href={`${exportBase}?format=md-zip`}
              download
              className="inline-flex h-7.5 items-center gap-1 rounded-lg border border-[var(--tf-border)] px-2.5 text-[11.5px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)]"
            >
              <Download size={12} /> 证据 ZIP
            </a>
          </div>
        </div>

        {!report ? (
          <p className="py-10 text-center text-[12.5px] text-[var(--tf-text-muted)]">尚未生成汇总报告</p>
        ) : editing ? (
          <textarea
            rows={16}
            value={body}
            onChange={(e) => setBody(e.target.value)}
            className="tf-mono w-full resize-y rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] p-4 text-[12px] leading-relaxed text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent)]"
          />
        ) : report.body ? (
          <pre className="tf-mono max-h-[58vh] overflow-auto whitespace-pre-wrap break-words rounded-xl border border-[var(--tf-border)] bg-[var(--tf-canvas)] p-4 text-[12px] leading-relaxed text-[var(--tf-text-secondary)]">
            {report.body}
          </pre>
        ) : (
          <p className="py-10 text-center text-[12.5px] text-[var(--tf-text-muted)]">
            暂无报告正文。确认漏洞后可点击上方「编辑正文」汇总并导出。
          </p>
        )}
      </div>
    </Modal>
  );
}
