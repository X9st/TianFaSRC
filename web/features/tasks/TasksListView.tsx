"use client";

import {
  Archive,
  ArrowRight,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Crosshair,
  FolderKanban,
  List,
  Pause,
  Play,
  Plus,
  Search,
  Trash2,
  X,
} from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useMemo, useState } from "react";
import { api } from "@/lib/api";
import type { Task } from "@/components/wb/types";
import { fmtRelative, taskMeta } from "@/components/wb/format";
import { AppShell } from "@/components/layout/AppShell";
import { Badge, type BadgeTone } from "@/components/ui/Badge";
import { cn } from "@/components/ui/cn";
import { ConfirmDialog, Modal } from "@/components/ui/Modal";
import { Skeleton } from "@/components/ui/Skeleton";
import { useToast } from "@/components/ui/Toast";

const POLICY: Record<string, string> = {
  autonomous: "自主执行",
  graded: "分级审批",
  approval: "全部审批",
};

type StageKey = "all" | "active" | "paused" | "draft" | "finished" | "abnormal";

const STAGES: { key: StageKey; label: string; match: (status: string) => boolean }[] = [
  { key: "all", label: "全部任务", match: () => true },
  { key: "active", label: "进行中", match: (s) => ["running", "queued", "settling"].includes(s) },
  { key: "paused", label: "已暂停", match: (s) => s === "paused" },
  { key: "draft", label: "草稿", match: (s) => s === "draft" },
  { key: "finished", label: "已完结", match: (s) => ["completed", "timeout"].includes(s) },
  { key: "abnormal", label: "失败 / 取消", match: (s) => ["failed", "cancelled"].includes(s) },
];

function toneFromTask(tone: string): BadgeTone {
  switch (tone) {
    case "run":
      return "success";
    case "warn":
      return "warn";
    case "high":
      return "danger";
    case "info":
      return "info";
    default:
      return "neutral";
  }
}

export default function TasksListView() {
  const router = useRouter();
  const [tasks, setTasks] = useState<Task[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const list = await api<Task[]>("/tasks?limit=200");
      setTasks(list);
      setHasMore(list.length >= 200);
    } finally {
      setLoading(false);
    }
  }, []);

  const loadMore = useCallback(async () => {
    const last = tasks[tasks.length - 1];
    if (!last || loadingMore) return;
    setLoadingMore(true);
    try {
      const more = await api<Task[]>(`/tasks?limit=200&cursor=${encodeURIComponent(last.id)}`);
      setTasks((prev) => {
        const seen = new Set(prev.map((t) => t.id));
        return [...prev, ...more.filter((t) => !seen.has(t.id))];
      });
      setHasMore(more.length >= 200);
    } finally {
      setLoadingMore(false);
    }
  }, [tasks, loadingMore]);

  useEffect(() => {
    const params = new URLSearchParams(window.location.search);
    const id = params.get("id");
    if (id) {
      router.replace(`/task/?id=${encodeURIComponent(id)}`);
      return;
    }
    if (params.get("new") === "1") {
      router.replace("/tasks/new/");
      return;
    }
    void load();
  }, [load, router]);

  const runningCount = tasks.filter((t) => ["running", "queued", "settling"].includes(t.status)).length;
  const pausedCount = tasks.filter((t) => t.status === "paused").length;

  return (
    <AppShell
      active="tasks"
      title="挖掘任务"
      subtitle={`${tasks.length} TASKS`}
      icon={<Crosshair size={16} />}
      footerLeft={
        <>
          <span className="tf-mono tabular-nums">{tasks.length} 个任务</span>
          <span className="h-3 w-px bg-[var(--tf-border)]" />
          <span className="tf-mono tabular-nums">{runningCount} 进行中</span>
          <span className="h-3 w-px bg-[var(--tf-border)]" />
          <span className="tf-mono tabular-nums">{pausedCount} 已暂停</span>
        </>
      }
      footerRight={<span>支持按阶段分类分组、分页浏览与批量管控</span>}
    >
      {({ canWrite }) => (
        <TasksTableInner
          tasks={tasks}
          hasMore={hasMore}
          loadingMore={loadingMore}
          loading={loading}
          canWrite={canWrite}
          onReload={load}
          onLoadMore={loadMore}
        />
      )}
    </AppShell>
  );
}

function TasksTableInner({
  tasks,
  hasMore,
  loadingMore,
  loading,
  canWrite,
  onReload,
  onLoadMore,
}: {
  tasks: Task[];
  hasMore: boolean;
  loadingMore: boolean;
  loading: boolean;
  canWrite: boolean;
  onReload: () => Promise<void>;
  onLoadMore: () => Promise<void>;
}) {
  const toast = useToast();
  const [query, setQuery] = useState("");
  const [stage, setStage] = useState<StageKey>("all");
  const [layout, setLayout] = useState<"paged" | "grouped">("paged");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(15);
  const [collapsedGroups, setCollapsedGroups] = useState<Set<string>>(new Set());
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [busy, setBusy] = useState(false);
  const [confirmAction, setConfirmAction] = useState<
    | { kind: "pause" | "resume" | "archive" | "delete"; ids: string[]; label: string }
    | null
  >(null);
  const [purge, setPurge] = useState<PurgeChoice>({ assets: false, traffic: false, findings: false, evidence: false });

  const stageMatcher = STAGES.find((s) => s.key === stage)?.match ?? (() => true);

  const visible = useMemo(() => {
    const q = query.trim().toLowerCase();
    return tasks
      .filter((t) => stageMatcher(t.status))
      .filter((t) => (q ? `${t.title} ${t.description} ${t.id}`.toLowerCase().includes(q) : true))
      .sort((a, b) => (a.updated_at < b.updated_at ? 1 : -1));
  }, [tasks, query, stageMatcher]);

  useEffect(() => {
    setPage(1);
  }, [query, stage, pageSize]);

  const stageCounts = useMemo(() => {
    const map: Record<string, number> = {};
    for (const s of STAGES) {
      map[s.key] = tasks.filter((t) => s.match(t.status)).length;
    }
    return map;
  }, [tasks]);

  const totalPages = Math.max(1, Math.ceil(visible.length / pageSize));
  const safePage = Math.min(page, totalPages);
  const pagedItems = useMemo(
    () => visible.slice((safePage - 1) * pageSize, safePage * pageSize),
    [visible, safePage, pageSize],
  );

  const groupedSections = useMemo(() => {
    return STAGES.filter((s) => s.key !== "all")
      .map((s) => ({
        key: s.key,
        label: s.label,
        items: visible.filter((t) => s.match(t.status)),
      }))
      .filter((g) => g.items.length > 0);
  }, [visible]);

  const currentSlice = layout === "paged" ? pagedItems : visible;
  const allSelected = currentSlice.length > 0 && currentSlice.every((t) => selected.has(t.id));

  function toggleOne(id: string) {
    setSelected((prior) => {
      const next = new Set(prior);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  function toggleAll() {
    setSelected((prior) => {
      const next = new Set(prior);
      if (allSelected) {
        for (const t of currentSlice) next.delete(t.id);
      } else {
        for (const t of currentSlice) next.add(t.id);
      }
      return next;
    });
  }

  function toggleGroup(key: string) {
    setCollapsedGroups((prev) => {
      const next = new Set(prev);
      if (next.has(key)) next.delete(key);
      else next.add(key);
      return next;
    });
  }

  async function executeAction() {
    if (!confirmAction || confirmAction.ids.length === 0) return;
    setBusy(true);
    let ok = 0;
    let fail = 0;
    const purged: TaskPurgeCounts = { traffic: 0, findings: 0, artifacts: 0, snapshots: 0, assets: 0 };
    const purgeQuery =
      confirmAction.kind === "delete"
        ? (["traffic", "findings", "evidence", "assets"] as const).filter((key) => purge[key])
        : [];
    for (const id of confirmAction.ids) {
      try {
        if (confirmAction.kind === "delete") {
          const suffix = purgeQuery.length > 0 ? `?purge=${purgeQuery.join(",")}` : "";
          const counts = await api<TaskPurgeCounts>(`/tasks/${encodeURIComponent(id)}${suffix}`, { method: "DELETE" });
          if (counts) {
            purged.traffic += counts.traffic;
            purged.findings += counts.findings;
            purged.artifacts += counts.artifacts;
            purged.snapshots += counts.snapshots;
            purged.assets += counts.assets;
          }
        } else if (confirmAction.kind === "archive") {
          await api(`/tasks/${encodeURIComponent(id)}:archive`, { method: "POST" });
        } else {
          await api(`/tasks/${encodeURIComponent(id)}:${confirmAction.kind}`, { method: "POST" });
        }
        ok += 1;
      } catch {
        fail += 1;
      }
    }
    setBusy(false);
    const verb = confirmAction.label;
    setConfirmAction(null);
    setSelected(new Set());
    await onReload();
    const detailParts: string[] = [];
    if (purged.traffic > 0) detailParts.push(`流量 ${purged.traffic}`);
    if (purged.findings > 0) detailParts.push(`漏洞 ${purged.findings}`);
    if (purged.artifacts + purged.snapshots > 0) detailParts.push(`证据 ${purged.artifacts + purged.snapshots}`);
    if (purged.assets > 0) detailParts.push(`资产 ${purged.assets}`);
    if (fail === 0 && detailParts.length > 0) toast.success(`已${verb} ${ok} 个任务`, `一并清理：${detailParts.join(" / ")}`);
    else if (fail === 0) toast.success(`已${verb} ${ok} 个任务`);
    else toast.error(`${verb}部分失败`, `${ok} 个成功，${fail} 个失败`);
  }

  function renderTaskRow(task: Task) {
    const meta = taskMeta(task.status);
    const isChecked = selected.has(task.id);
    return (
      <div
        key={task.id}
        className={cn(
          "group grid grid-cols-[40px_minmax(0,1fr)_96px_96px_96px_92px_80px] items-center gap-3 px-4 py-3 transition",
          isChecked ? "bg-[var(--tf-accent-soft)]/50" : "hover:bg-[var(--tf-hover)]",
        )}
      >
        <div className="flex justify-center">
          <input
            type="checkbox"
            checked={isChecked}
            onChange={() => toggleOne(task.id)}
            aria-label={`选择 ${task.title}`}
            className="h-3.5 w-3.5 accent-[var(--tf-accent)]"
          />
        </div>

        <Link href={`/task/?id=${encodeURIComponent(task.id)}`} className="min-w-0">
          <div className="truncate text-[13.5px] font-medium text-[var(--tf-text)]">{task.title}</div>
          <div className="mt-0.5 truncate text-[11.5px] text-[var(--tf-text-muted)]">
            {task.description || "暂无说明"}
          </div>
        </Link>

        <div>
          <Badge tone={toneFromTask(meta.tone)} dot pulse={task.status === "running"}>
            {meta.label}
          </Badge>
        </div>

        <div className="text-[12px] text-[var(--tf-text-secondary)]">
          {POLICY[task.policy_mode] ?? task.policy_mode}
        </div>

        <div className="tf-mono text-[11.5px] text-[var(--tf-text-muted)] tabular-nums">
          {task.deadline_at ? new Date(task.deadline_at).toLocaleDateString("zh-CN") : "—"}
        </div>

        <div className="tf-mono text-[11.5px] text-[var(--tf-text-muted)] tabular-nums">
          {fmtRelative(task.updated_at)}
        </div>

        <div className="flex items-center justify-end gap-1">
          {canWrite && (
            <button
              type="button"
              title="删除任务"
              onClick={() => {
                setPurge({ assets: false, traffic: false, findings: false, evidence: false });
                setConfirmAction({ kind: "delete", ids: [task.id], label: "删除" });
              }}
              className="flex h-7 w-7 items-center justify-center rounded-lg text-[var(--tf-text-muted)] opacity-0 transition group-hover:opacity-100 hover:bg-[var(--tf-danger-soft)] hover:text-[var(--tf-danger)]"
            >
              <Trash2 size={13.5} />
            </button>
          )}
          <Link
            href={`/task/?id=${encodeURIComponent(task.id)}`}
            title="打开工作台"
            className="flex h-7 w-7 items-center justify-center rounded-lg text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
          >
            <ArrowRight size={14} />
          </Link>
        </div>
      </div>
    );
  }

  return (
    <div className="mx-auto max-w-[1240px] space-y-4 p-6">
      {/* Category Tabs + View Mode + Search */}
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-1 rounded-xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-1">
          {STAGES.map((s) => {
            const active = stage === s.key;
            return (
              <button
                key={s.key}
                type="button"
                onClick={() => setStage(s.key)}
                className={cn(
                  "flex h-7 items-center gap-1.5 rounded-lg px-2.5 text-[12px] font-medium transition tabular-nums",
                  active
                    ? "bg-[var(--tf-active)] text-[var(--tf-text)]"
                    : "text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text-secondary)]",
                )}
              >
                <span>{s.label}</span>
                <span className="tf-mono text-[10.5px] opacity-70">{stageCounts[s.key] ?? 0}</span>
              </button>
            );
          })}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="inline-flex items-center rounded-xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-0.5 text-[11.5px]">
            <button
              type="button"
              onClick={() => setLayout("paged")}
              className={cn(
                "inline-flex h-7 items-center gap-1 rounded-lg px-2.5 font-medium transition",
                layout === "paged"
                  ? "bg-[var(--tf-active)] text-[var(--tf-text)]"
                  : "text-[var(--tf-text-muted)] hover:text-[var(--tf-text-secondary)]",
              )}
            >
              <List size={12.5} /> 分页列表
            </button>
            <button
              type="button"
              onClick={() => setLayout("grouped")}
              className={cn(
                "inline-flex h-7 items-center gap-1 rounded-lg px-2.5 font-medium transition",
                layout === "grouped"
                  ? "bg-[var(--tf-active)] text-[var(--tf-text)]"
                  : "text-[var(--tf-text-muted)] hover:text-[var(--tf-text-secondary)]",
              )}
            >
              <FolderKanban size={12.5} /> 按阶段分组
            </button>
          </div>

          <div className="relative flex items-center">
            <Search size={13} className="pointer-events-none absolute left-3 text-[var(--tf-text-muted)]" />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="搜索任务标题、描述或 ID…"
              className="h-8.5 w-[250px] rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-surface)] pr-8 pl-8 text-[12.5px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent-border)]"
            />
            {query && (
              <button
                type="button"
                onClick={() => setQuery("")}
                className="absolute right-2.5 text-[var(--tf-text-muted)] hover:text-[var(--tf-text)]"
                aria-label="清空搜索"
              >
                <X size={13} />
              </button>
            )}
          </div>
        </div>
      </div>

      {/* Bulk action bar */}
      {selected.size > 0 && canWrite && (
        <div className="tf-animate-in flex flex-wrap items-center gap-2 rounded-xl border border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)] px-4 py-2 text-[12.5px]">
          <span className="font-medium text-[var(--tf-accent)] tabular-nums">已选择 {selected.size} 个任务</span>
          <span className="h-3.5 w-px bg-[var(--tf-accent-border)]" />
          <button
            type="button"
            disabled={busy}
            onClick={() => setConfirmAction({ kind: "pause", ids: [...selected], label: "暂停" })}
            className="inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface)] px-2.5 text-[12px] text-[var(--tf-text)] hover:bg-[var(--tf-hover)]"
          >
            <Pause size={12} /> 批量暂停
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => setConfirmAction({ kind: "resume", ids: [...selected], label: "恢复" })}
            className="inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface)] px-2.5 text-[12px] text-[var(--tf-text)] hover:bg-[var(--tf-hover)]"
          >
            <Play size={12} /> 批量恢复
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => setConfirmAction({ kind: "archive", ids: [...selected], label: "归档" })}
            className="inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface)] px-2.5 text-[12px] text-[var(--tf-text)] hover:bg-[var(--tf-hover)]"
          >
            <Archive size={12} /> 批量归档
          </button>
          <button
            type="button"
            disabled={busy}
            onClick={() => {
              setPurge({ assets: false, traffic: false, findings: false, evidence: false });
              setConfirmAction({ kind: "delete", ids: [...selected], label: "删除" });
            }}
            className="inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--tf-danger-border)] bg-[var(--tf-danger-soft)] px-2.5 text-[12px] font-medium text-[var(--tf-danger)] hover:bg-[var(--tf-danger)] hover:text-white"
          >
            <Trash2 size={12} /> 批量删除
          </button>
          <button
            type="button"
            onClick={() => setSelected(new Set())}
            className="ml-auto text-[12px] text-[var(--tf-text-secondary)] hover:text-[var(--tf-text)]"
          >
            取消选择
          </button>
        </div>
      )}

      {/* Main Content */}
      {loading ? (
        <div className="space-y-2 rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5">
          <Skeleton className="h-12 w-full" />
          <Skeleton className="h-12 w-full" />
          <Skeleton className="h-12 w-full" />
        </div>
      ) : visible.length === 0 ? (
        <div className="flex flex-col items-center justify-center rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] py-16 text-center">
          <Crosshair size={24} className="mb-3 text-[var(--tf-text-muted)] opacity-50" />
          <p className="text-[14px] font-medium text-[var(--tf-text)]">
            {tasks.length === 0 ? "还没有挖掘任务" : "没有匹配的任务"}
          </p>
          <p className="mt-1 text-[12.5px] text-[var(--tf-text-muted)]">
            {tasks.length === 0 ? "创建一个授权目标任务，让 Planner 开始探索。" : "尝试更换阶段分类或搜索词。"}
          </p>
          {tasks.length === 0 && canWrite && (
            <Link
              href="/tasks/new/"
              className="mt-4 inline-flex h-8.5 items-center gap-1.5 rounded-lg bg-[var(--tf-accent)] px-4 text-[12.5px] font-medium text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)]"
            >
              <Plus size={14} /> 新建任务
            </Link>
          )}
        </div>
      ) : layout === "grouped" ? (
        <div className="space-y-3">
          {groupedSections.map((group) => {
            const collapsed = collapsedGroups.has(group.key);
            return (
              <div
                key={group.key}
                className="overflow-hidden rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] shadow-[var(--tf-highlight)]"
              >
                <button
                  type="button"
                  onClick={() => toggleGroup(group.key)}
                  className="flex w-full items-center justify-between bg-[var(--tf-surface-2)]/60 px-4 py-2.5 text-left transition hover:bg-[var(--tf-hover)]"
                >
                  <div className="flex items-center gap-2">
                    <ChevronDown
                      size={14}
                      className={cn("text-[var(--tf-text-muted)] transition-transform", collapsed && "-rotate-90")}
                    />
                    <span className="text-[12.5px] font-semibold text-[var(--tf-text)]">{group.label}</span>
                    <Badge tone="neutral">{group.items.length}</Badge>
                  </div>
                </button>
                {!collapsed && (
                  <div className="overflow-x-auto border-t border-[var(--tf-border)]">
                    <div className="min-w-[820px] divide-y divide-[var(--tf-border)]">
                      {group.items.map(renderTaskRow)}
                    </div>
                  </div>
                )}
              </div>
            );
          })}
        </div>
      ) : (
        <div className="overflow-hidden rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] shadow-[var(--tf-highlight)]">
          <div className="overflow-x-auto">
            <div className="min-w-[820px]">
              <div className="grid grid-cols-[40px_minmax(0,1fr)_96px_96px_96px_92px_80px] items-center gap-3 border-b border-[var(--tf-border)] bg-[var(--tf-surface-2)]/50 px-4 py-2.5 text-[11px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
                <div className="flex justify-center">
                  <input
                    type="checkbox"
                    checked={allSelected}
                    onChange={toggleAll}
                    aria-label="全选当前页"
                    className="h-3.5 w-3.5 accent-[var(--tf-accent)]"
                  />
                </div>
                <div>任务</div>
                <div>状态</div>
                <div>策略模式</div>
                <div>截止时间</div>
                <div>最近更新</div>
                <div className="text-right">操作</div>
              </div>

              <div className="divide-y divide-[var(--tf-border)]">{pagedItems.map(renderTaskRow)}</div>
            </div>
          </div>

          {/* Pagination Footer */}
          <div className="flex flex-wrap items-center justify-between gap-3 border-t border-[var(--tf-border)] bg-[var(--tf-surface-2)]/35 px-4 py-2.5 text-[12px] text-[var(--tf-text-secondary)]">
            <div className="flex items-center gap-2">
              <span>
                共 <b className="tf-mono text-[var(--tf-text)]">{visible.length}</b> 个任务
              </span>
              <select
                value={pageSize}
                onChange={(e) => setPageSize(Number(e.target.value))}
                aria-label="每页条数"
                className="h-7 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-2 text-[11.5px] text-[var(--tf-text)] outline-none"
              >
                <option value={15}>15 条 / 页</option>
                <option value={30}>30 条 / 页</option>
                <option value={50}>50 条 / 页</option>
              </select>
              {hasMore && (
                <button
                  type="button"
                  disabled={loadingMore}
                  onClick={() => void onLoadMore()}
                  className="rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface)] px-2.5 py-1 text-[11.5px] text-[var(--tf-accent)] hover:border-[var(--tf-accent-border)] disabled:opacity-45"
                >
                  {loadingMore ? "加载中…" : "加载更多历史任务"}
                </button>
              )}
            </div>

            <div className="flex items-center gap-1.5">
              <button
                type="button"
                disabled={safePage <= 1}
                onClick={() => setPage((p) => Math.max(1, p - 1))}
                className="inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--tf-border)] bg-[var(--tf-surface)] px-2.5 text-[11.5px] transition hover:bg-[var(--tf-hover)] disabled:opacity-40"
              >
                <ChevronLeft size={13} /> 上一页
              </button>
              <span className="tf-mono px-2 text-[11.5px] tabular-nums">
                {safePage} / {totalPages}
              </span>
              <button
                type="button"
                disabled={safePage >= totalPages}
                onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                className="inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--tf-border)] bg-[var(--tf-surface)] px-2.5 text-[11.5px] transition hover:bg-[var(--tf-hover)] disabled:opacity-40"
              >
                下一页 <ChevronRight size={13} />
              </button>
            </div>
          </div>
        </div>
      )}

      {confirmAction?.kind === "delete" ? (
        <DeleteTasksDialog
          open
          count={confirmAction.ids.length}
          choice={purge}
          onChange={setPurge}
          busy={busy}
          onConfirm={() => void executeAction()}
          onClose={() => setConfirmAction(null)}
        />
      ) : (
        <ConfirmDialog
          open={confirmAction !== null}
          title={`确认${confirmAction?.label ?? ""}任务？`}
          description={`将对已选中的 ${confirmAction?.ids.length ?? 0} 个任务执行${confirmAction?.label ?? ""}操作。`}
          confirmLabel={`确认${confirmAction?.label ?? ""}`}
          tone={confirmAction?.kind === "pause" ? "danger" : "primary"}
          busy={busy}
          onConfirm={() => void executeAction()}
          onClose={() => setConfirmAction(null)}
        />
      )}
    </div>
  );
}

type PurgeChoice = { assets: boolean; traffic: boolean; findings: boolean; evidence: boolean };
type TaskPurgeCounts = { traffic: number; findings: number; artifacts: number; snapshots: number; assets: number };

const PURGE_OPTIONS = [
  { key: "traffic", label: "流量记录", hint: "原始请求/响应报文与录制的流量" },
  { key: "findings", label: "漏洞发现", hint: "草稿与已确认漏洞、复核记录、复测" },
  { key: "evidence", label: "证据附件", hint: "证据快照、附件及其绑定" },
  { key: "assets", label: "关联资产", hint: "本任务发现的主机与端点；其他任务仍在使用的会保留" },
] as const;

function DeleteTasksDialog({
  open,
  count,
  choice,
  onChange,
  busy,
  onConfirm,
  onClose,
}: {
  open: boolean;
  count: number;
  choice: PurgeChoice;
  onChange: (next: PurgeChoice) => void;
  busy: boolean;
  onConfirm: () => void;
  onClose: () => void;
}) {
  const picked = PURGE_OPTIONS.filter((item) => choice[item.key]).length;
  return (
    <Modal
      open={open}
      onClose={onClose}
      title="删除任务"
      description={`将软删除 ${count} 个任务（运行中的任务会释放租约并停止）。`}
    >
      <div className="space-y-4">
        <p className="rounded-xl border border-[var(--tf-danger-border)] bg-[var(--tf-danger-soft)] px-3.5 py-2.5 text-[12px] leading-relaxed text-[var(--tf-danger)]">
          任务本身只是软删除，可以留档；勾选的数据会被<strong>永久删除</strong>，且无法恢复。
        </p>

        <div className="space-y-2">
          {PURGE_OPTIONS.map((item) => (
            <label
              key={item.key}
              className="flex cursor-pointer items-start gap-3 rounded-xl border border-[var(--tf-border)] bg-[var(--tf-surface-2)]/40 px-3.5 py-2.5 transition hover:bg-[var(--tf-hover)]"
            >
              <input
                type="checkbox"
                checked={choice[item.key]}
                onChange={(event) => onChange({ ...choice, [item.key]: event.target.checked })}
                className="mt-0.5 h-3.5 w-3.5 accent-[var(--tf-accent)]"
              />
              <span className="min-w-0">
                <span className="block text-[12.5px] font-medium text-[var(--tf-text)]">{item.label}</span>
                <span className="block text-[11.5px] text-[var(--tf-text-muted)]">{item.hint}</span>
              </span>
            </label>
          ))}
        </div>

        <div className="flex items-center justify-between gap-2">
          <button
            type="button"
            disabled={busy}
            onClick={() =>
              onChange(
                picked === PURGE_OPTIONS.length
                  ? { assets: false, traffic: false, findings: false, evidence: false }
                  : { assets: true, traffic: true, findings: true, evidence: true },
              )
            }
            className="h-8 rounded-lg border border-[var(--tf-border)] px-3 text-[12px] text-[var(--tf-text-secondary)] transition hover:bg-[var(--tf-hover)] disabled:opacity-40"
          >
            {picked === PURGE_OPTIONS.length ? "取消全选" : "全选"}
          </button>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={onClose}
              disabled={busy}
              className="h-8 rounded-lg border border-[var(--tf-border)] px-3 text-[12.5px] font-medium text-[var(--tf-text-secondary)] transition hover:bg-[var(--tf-hover)] disabled:opacity-40"
            >
              取消
            </button>
            <button
              type="button"
              onClick={onConfirm}
              disabled={busy}
              className="h-8 rounded-lg border border-[var(--tf-danger-border)] bg-[var(--tf-danger-soft)] px-3.5 text-[12.5px] font-medium text-[var(--tf-danger)] transition hover:bg-[var(--tf-danger)] hover:text-white disabled:opacity-40"
            >
              {busy ? "处理中…" : picked > 0 ? `删除任务并清理 ${picked} 类数据` : "仅删除任务"}
            </button>
          </div>
        </div>
      </div>
    </Modal>
  );
}
