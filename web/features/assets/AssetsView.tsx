"use client";

import {
  Boxes,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  FolderTree,
  Plus,
  Search,
  Table2,
  Trash2,
  Waypoints,
  X,
} from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";
import { api } from "@/lib/api";
import type { Asset, AssetEdge, AssetGraph, Task } from "@/components/wb/types";
import { fmtRelative } from "@/components/wb/format";
import { AppShell } from "@/components/layout/AppShell";
import { Badge, type BadgeTone } from "@/components/ui/Badge";
import { cn } from "@/components/ui/cn";
import { ConfirmDialog } from "@/components/ui/Modal";
import { Skeleton } from "@/components/ui/Skeleton";
import { useToast } from "@/components/ui/Toast";

const KINDS = [
  { value: "root_domain", label: "根域名" },
  { value: "subdomain", label: "子域名" },
  { value: "service", label: "服务" },
  { value: "ip", label: "IP" },
  { value: "application", label: "应用" },
  { value: "endpoint", label: "接口端点" },
  { value: "company", label: "公司/主体" },
];

const KIND_LABEL: Record<string, string> = Object.fromEntries(KINDS.map((k) => [k.value, k.label]));

const KIND_TONE: Record<string, BadgeTone> = {
  root_domain: "accent",
  subdomain: "accent",
  service: "info",
  application: "planner",
  endpoint: "planner",
  ip: "warn",
  company: "neutral",
};

const KIND_COLOR: Record<string, string> = {
  company: "var(--tf-text-muted)",
  root_domain: "var(--tf-accent)",
  subdomain: "var(--tf-accent)",
  service: "var(--tf-info)",
  application: "var(--tf-planner)",
  endpoint: "var(--tf-planner)",
  ip: "var(--tf-warn)",
};

type Positioned = { asset: Asset; x: number; y: number };

function extractAssetGroupKey(asset: Asset): string {
  const val = asset.display_value.trim();
  if (asset.kind === "ip") return `IP · ${val.split(":")[0]}`;
  if (asset.kind === "company") return `主体 · ${val}`;
  try {
    if (val.includes("://")) {
      const u = new URL(val);
      return u.host;
    }
  } catch {
    /* fall through */
  }
  const hostPart = val.split("/")[0];
  return hostPart || "其他资产";
}

export default function AssetsView() {
  const [assets, setAssets] = useState<Asset[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [graph, setGraph] = useState<AssetGraph | null>(null);
  const [tasks, setTasks] = useState<Task[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [view, setView] = useState<"table" | "grouped" | "graph">("grouped");
  const [creating, setCreating] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [list, graphData, taskList] = await Promise.all([
        api<Asset[]>("/assets?limit=300"),
        api<AssetGraph>("/assets/graph").catch(() => null),
        api<Task[]>("/tasks?limit=200").catch(() => [] as Task[]),
      ]);
      setAssets(list);
      setHasMore(list.length >= 300);
      setGraph(graphData);
      setTasks(taskList);
    } finally {
      setLoading(false);
    }
  }, []);

  const loadMore = useCallback(async () => {
    const last = assets[assets.length - 1];
    if (!last || loadingMore) return;
    setLoadingMore(true);
    try {
      const more = await api<Asset[]>(`/assets?limit=300&cursor=${encodeURIComponent(last.id)}`);
      setAssets((prev) => {
        const seen = new Set(prev.map((a) => a.id));
        return [...prev, ...more.filter((a) => !seen.has(a.id))];
      });
      setHasMore(more.length >= 300);
    } finally {
      setLoadingMore(false);
    }
  }, [assets, loadingMore]);

  useEffect(() => {
    void load();
  }, [load]);

  const kindCount = useMemo(() => new Set(assets.map((a) => a.kind)).size, [assets]);

  return (
    <AppShell
      active="assets"
      title="资产库"
      subtitle={`${assets.length} ASSETS`}
      icon={<Boxes size={16} />}
      headerActions={
        <div className="flex items-center gap-2">
          <div className="inline-flex items-center rounded-lg border border-[var(--tf-border)] bg-[var(--tf-canvas)]/70 p-0.5 text-[11.5px]">
            <button
              type="button"
              onClick={() => setView("grouped")}
              className={cn(
                "inline-flex items-center gap-1 rounded-md px-2.5 py-0.5 font-medium transition",
                view === "grouped"
                  ? "bg-[var(--tf-active)] text-[var(--tf-text)]"
                  : "text-[var(--tf-text-muted)] hover:text-[var(--tf-text-secondary)]",
              )}
            >
              <FolderTree size={12} /> 按站点分组
            </button>
            <button
              type="button"
              onClick={() => setView("table")}
              className={cn(
                "inline-flex items-center gap-1 rounded-md px-2.5 py-0.5 font-medium transition",
                view === "table"
                  ? "bg-[var(--tf-active)] text-[var(--tf-text)]"
                  : "text-[var(--tf-text-muted)] hover:text-[var(--tf-text-secondary)]",
              )}
            >
              <Table2 size={12} /> 分页表格
            </button>
            <button
              type="button"
              onClick={() => setView("graph")}
              className={cn(
                "inline-flex items-center gap-1 rounded-md px-2.5 py-0.5 font-medium transition",
                view === "graph"
                  ? "bg-[var(--tf-active)] text-[var(--tf-text)]"
                  : "text-[var(--tf-text-muted)] hover:text-[var(--tf-text-secondary)]",
              )}
            >
              <Waypoints size={12} /> 关系图
            </button>
          </div>
          <button
            type="button"
            onClick={() => setCreating((v) => !v)}
            className="inline-flex h-7.5 items-center gap-1 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface-2)] px-2.5 text-[12px] font-medium text-[var(--tf-text)] hover:border-[var(--tf-accent-border)] hover:text-[var(--tf-accent)]"
          >
            <Plus size={13} /> 新增资产
          </button>
        </div>
      }
      footerLeft={
        <>
          <span className="tf-mono tabular-nums">{assets.length} 个资产</span>
          <span className="h-3 w-px bg-[var(--tf-border)]" />
          <span className="tf-mono tabular-nums">{kindCount} 种类型</span>
        </>
      }
      footerRight={<span>支持按类型/任务分类、站点折叠分组、分页与批量清理</span>}
    >
      {({ canWrite }) => (
        <AssetsInner
          assets={assets}
          hasMore={hasMore}
          loadingMore={loadingMore}
          graph={graph}
          tasks={tasks}
          loading={loading}
          view={view}
          creating={creating}
          canWrite={canWrite}
          onCloseCreate={() => setCreating(false)}
          onReload={load}
          onLoadMore={loadMore}
        />
      )}
    </AppShell>
  );
}

function AssetsInner({
  assets,
  hasMore,
  loadingMore,
  graph,
  tasks,
  loading,
  view,
  creating,
  canWrite,
  onCloseCreate,
  onReload,
  onLoadMore,
}: {
  assets: Asset[];
  hasMore: boolean;
  loadingMore: boolean;
  graph: AssetGraph | null;
  tasks: Task[];
  loading: boolean;
  view: "table" | "grouped" | "graph";
  creating: boolean;
  canWrite: boolean;
  onCloseCreate: () => void;
  onReload: () => Promise<void>;
  onLoadMore: () => Promise<void>;
}) {
  const toast = useToast();
  const [kind, setKind] = useState("all");
  const [taskFilter, setTaskFilter] = useState("all");
  const [query, setQuery] = useState("");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(20);
  const [collapsedHosts, setCollapsedHosts] = useState<Set<string>>(new Set());
  const [checkedIds, setCheckedIds] = useState<Set<string>>(new Set());
  const [deleteTargets, setDeleteTargets] = useState<string[] | null>(null);
  const [selected, setSelected] = useState<Asset | null>(null);
  const [form, setForm] = useState({ kind: "root_domain", value: "", parent: "", task: "" });
  const [linkTask, setLinkTask] = useState("");
  const [busy, setBusy] = useState(false);

  const taskById = useMemo(() => new Map(tasks.map((t) => [t.id, t])), [tasks]);

  const kindTabs = useMemo(() => {
    const present = new Set(assets.map((a) => a.kind));
    const ordered = KINDS.filter((k) => present.has(k.value)).map((k) => ({ key: k.value, label: k.label }));
    return [{ key: "all", label: "全部类型" }, ...ordered];
  }, [assets]);

  const visible = useMemo(() => {
    const q = query.trim().toLowerCase();
    return assets
      .filter((a) => (kind === "all" ? true : a.kind === kind))
      .filter((a) => {
        if (taskFilter === "all") return true;
        if (taskFilter === "none") return !a.source_task_id;
        return a.source_task_id === taskFilter;
      })
      .filter((a) => (q ? `${a.display_value} ${a.canonical_key}`.toLowerCase().includes(q) : true));
  }, [assets, kind, taskFilter, query]);

  useEffect(() => {
    setPage(1);
  }, [kind, taskFilter, query, pageSize]);

  const totalPages = Math.max(1, Math.ceil(visible.length / pageSize));
  const safePage = Math.min(page, totalPages);
  const pagedItems = useMemo(
    () => visible.slice((safePage - 1) * pageSize, safePage * pageSize),
    [visible, safePage, pageSize],
  );

  const groupedHosts = useMemo(() => {
    const map = new Map<string, Asset[]>();
    for (const item of visible) {
      const host = extractAssetGroupKey(item);
      const list = map.get(host) ?? [];
      list.push(item);
      map.set(host, list);
    }
    return Array.from(map.entries()).sort((a, b) => b[1].length - a[1].length);
  }, [visible]);

  const pageSlice = view === "table" ? pagedItems : visible;
  const allChecked = pageSlice.length > 0 && pageSlice.every((a) => checkedIds.has(a.id));

  function toggleCheck(id: string) {
    setCheckedIds((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  function toggleAllPage() {
    setCheckedIds((prev) => {
      const next = new Set(prev);
      if (allChecked) {
        for (const item of pageSlice) next.delete(item.id);
      } else {
        for (const item of pageSlice) next.add(item.id);
      }
      return next;
    });
  }

  function toggleHostCollapse(host: string) {
    setCollapsedHosts((prev) => {
      const next = new Set(prev);
      if (next.has(host)) next.delete(host);
      else next.add(host);
      return next;
    });
  }

  async function createAsset() {
    if (!form.value.trim() || busy) return;
    setBusy(true);
    try {
      await api<Asset>("/assets", {
        method: "POST",
        body: JSON.stringify({
          kind: form.kind,
          value: form.value.trim(),
          parent_id: form.parent || null,
          source_task_id: form.task || null,
          confidence: 1,
        }),
      });
      toast.success("资产已入库");
      setForm({ kind: "root_domain", value: "", parent: "", task: "" });
      onCloseCreate();
      await onReload();
    } catch (cause) {
      toast.error("保存资产失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  async function linkToTask() {
    if (!selected || !linkTask || busy) return;
    setBusy(true);
    try {
      await api(`/tasks/${linkTask}/assets`, {
        method: "POST",
        body: JSON.stringify({ asset_id: selected.id }),
      });
      toast.success("已关联到目标任务");
      await onReload();
    } catch (cause) {
      toast.error("关联失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  async function confirmDeleteAssets() {
    if (!deleteTargets || deleteTargets.length === 0 || busy) return;
    setBusy(true);
    try {
      if (deleteTargets.length === 1) {
        await api(`/assets/${encodeURIComponent(deleteTargets[0])}`, { method: "DELETE" });
      } else {
        await api<{ deleted: number }>("/assets/batch-delete", {
          method: "POST",
          body: JSON.stringify({ ids: deleteTargets }),
        });
      }
      if (selected && deleteTargets.includes(selected.id)) {
        setSelected(null);
      }
      setCheckedIds((prev) => {
        const next = new Set(prev);
        for (const id of deleteTargets) next.delete(id);
        return next;
      });
      toast.success(`已删除 ${deleteTargets.length} 项资产`);
      setDeleteTargets(null);
      await onReload();
    } catch (cause) {
      toast.error("删除资产失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  function renderAssetRow(item: Asset) {
    const isChecked = checkedIds.has(item.id);
    return (
      <div
        key={item.id}
        className={cn(
          "group grid w-full grid-cols-[38px_96px_minmax(0,1fr)_170px_68px_88px_40px] items-center gap-3 px-4 py-2.5 text-left transition",
          selected?.id === item.id
            ? "bg-[var(--tf-accent-soft)]"
            : isChecked
              ? "bg-[var(--tf-accent-soft)]/40"
              : "hover:bg-[var(--tf-hover)]",
        )}
      >
        <div className="flex justify-center">
          <input
            type="checkbox"
            checked={isChecked}
            onChange={() => toggleCheck(item.id)}
            aria-label={`选择 ${item.display_value}`}
            className="h-3.5 w-3.5 accent-[var(--tf-accent)]"
          />
        </div>
        <button type="button" onClick={() => setSelected(item)} className="text-left">
          <Badge tone={KIND_TONE[item.kind] ?? "neutral"}>{KIND_LABEL[item.kind] ?? item.kind}</Badge>
        </button>
        <button
          type="button"
          onClick={() => setSelected(item)}
          className="tf-mono truncate text-left text-[12.5px] text-[var(--tf-text)]"
          title={item.display_value}
        >
          {item.display_value}
        </button>
        <span className="truncate text-[12px] text-[var(--tf-text-secondary)]">
          {(item.source_task_id && taskById.get(item.source_task_id)?.title) || "—"}
        </span>
        <span className="tf-mono text-right text-[11.5px] text-[var(--tf-text-muted)] tabular-nums">
          {Math.round(item.confidence * 100)}%
        </span>
        <span className="tf-mono text-right text-[11.5px] text-[var(--tf-text-muted)] tabular-nums">
          {fmtRelative(item.last_seen_at)}
        </span>
        <div className="flex justify-end">
          {canWrite && (
            <button
              type="button"
              title="删除此资产"
              onClick={() => setDeleteTargets([item.id])}
              className="flex h-7 w-7 items-center justify-center rounded-lg text-[var(--tf-text-muted)] opacity-0 transition group-hover:opacity-100 hover:bg-[var(--tf-danger-soft)] hover:text-[var(--tf-danger)]"
            >
              <Trash2 size={13} />
            </button>
          )}
        </div>
      </div>
    );
  }

  return (
    <div className="flex h-full min-h-0 flex-col">
      {creating && canWrite && (
        <div className="tf-animate-in flex flex-wrap items-center gap-2 border-b border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)]/50 px-5 py-3">
          <select
            value={form.kind}
            onChange={(e) => setForm({ ...form, kind: e.target.value })}
            className="h-8 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-2.5 text-[12px] text-[var(--tf-text)]"
          >
            {KINDS.map((k) => (
              <option key={k.value} value={k.value}>
                {k.label}
              </option>
            ))}
          </select>
          <input
            autoFocus
            value={form.value}
            onChange={(e) => setForm({ ...form, value: e.target.value })}
            placeholder="例如 app.example.com 或 https://app.example.com/api"
            className="h-8 min-w-[240px] flex-1 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12.5px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent)]"
          />
          <select
            value={form.parent}
            onChange={(e) => setForm({ ...form, parent: e.target.value })}
            className="h-8 max-w-[180px] rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-2 text-[12px] text-[var(--tf-text)]"
          >
            <option value="">无父资产</option>
            {assets.slice(0, 100).map((a) => (
              <option key={a.id} value={a.id}>
                {a.display_value}
              </option>
            ))}
          </select>
          <select
            value={form.task}
            onChange={(e) => setForm({ ...form, task: e.target.value })}
            className="h-8 max-w-[180px] rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-2 text-[12px] text-[var(--tf-text)]"
          >
            <option value="">无来源任务</option>
            {tasks.map((t) => (
              <option key={t.id} value={t.id}>
                {t.title}
              </option>
            ))}
          </select>
          <button
            type="button"
            disabled={busy || !form.value.trim()}
            onClick={() => void createAsset()}
            className="h-8 rounded-lg bg-[var(--tf-accent)] px-3.5 text-[12px] font-medium text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)] disabled:opacity-40"
          >
            {busy ? "保存中…" : "保存"}
          </button>
          <button
            type="button"
            onClick={onCloseCreate}
            className="h-8 rounded-lg px-2.5 text-[12px] text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)]"
          >
            取消
          </button>
        </div>
      )}

      {/* Classification Tabs + Task Filter + Search */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--tf-border)] bg-[var(--tf-surface)]/50 px-5 py-2.5">
        <div className="flex flex-wrap items-center gap-1">
          {kindTabs.map((item) => {
            const active = kind === item.key;
            const count = item.key === "all" ? assets.length : assets.filter((a) => a.kind === item.key).length;
            return (
              <button
                key={item.key}
                type="button"
                onClick={() => setKind(item.key)}
                className={cn(
                  "flex h-7 items-center gap-1.5 rounded-lg px-2.5 text-[11.5px] font-medium transition tabular-nums",
                  active
                    ? "bg-[var(--tf-active)] text-[var(--tf-text)]"
                    : "text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text-secondary)]",
                )}
              >
                <span>{item.label}</span>
                <span className="tf-mono text-[10px] opacity-70">{count}</span>
              </button>
            );
          })}
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <select
            value={taskFilter}
            onChange={(e) => setTaskFilter(e.target.value)}
            aria-label="按来源任务筛选"
            className="h-7.5 max-w-[190px] rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-2.5 text-[12px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent-border)]"
          >
            <option value="all">全部来源任务</option>
            <option value="none">未关联来源任务</option>
            {tasks.map((t) => (
              <option key={t.id} value={t.id}>
                {t.title}
              </option>
            ))}
          </select>

          <div className="relative flex items-center">
            <Search size={13} className="pointer-events-none absolute left-2.5 text-[var(--tf-text-muted)]" />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="搜索域名、IP 或接口路径…"
              className="h-7.5 w-[220px] rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] pr-7 pl-8 text-[12px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent-border)]"
            />
            {query && (
              <button
                type="button"
                onClick={() => setQuery("")}
                className="absolute right-2 text-[var(--tf-text-muted)] hover:text-[var(--tf-text)]"
              >
                <X size={12} />
              </button>
            )}
          </div>
        </div>
      </div>

      {/* Bulk Delete Action Bar */}
      {checkedIds.size > 0 && canWrite && (
        <div className="tf-animate-in flex flex-wrap items-center gap-2.5 border-b border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)]/75 px-5 py-2 text-[12px]">
          <span className="font-medium text-[var(--tf-accent)] tabular-nums">
            已选择 {checkedIds.size} 项资产
          </span>
          <button
            type="button"
            disabled={busy}
            onClick={() => setDeleteTargets([...checkedIds])}
            className="inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--tf-danger-border)] bg-[var(--tf-danger-soft)] px-2.5 text-[11.5px] font-medium text-[var(--tf-danger)] transition hover:bg-[var(--tf-danger)] hover:text-white"
          >
            <Trash2 size={12} /> 批量删除
          </button>
          <button
            type="button"
            onClick={() => setCheckedIds(new Set())}
            className="ml-auto text-[11.5px] text-[var(--tf-text-secondary)] hover:text-[var(--tf-text)]"
          >
            取消选择
          </button>
        </div>
      )}

      {/* Main Content + Detail Drawer */}
      <div className="flex min-h-0 flex-1 overflow-hidden">
        <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
          <div className="min-h-0 flex-1 overflow-auto">
            {loading ? (
              <div className="space-y-2 p-5">
                <Skeleton className="h-11 w-full" />
                <Skeleton className="h-11 w-full" />
                <Skeleton className="h-11 w-full" />
              </div>
            ) : visible.length === 0 ? (
              <div className="flex flex-col items-center justify-center py-20 text-center">
                <Boxes size={24} className="mb-2.5 text-[var(--tf-text-muted)] opacity-50" />
                <p className="text-[13.5px] font-medium text-[var(--tf-text)]">
                  {assets.length === 0 ? "资产库为空" : "没有匹配的资产"}
                </p>
                <p className="mt-1 text-[12px] text-[var(--tf-text-muted)]">
                  {assets.length === 0 ? "任务运行时会自动沉淀资产，也可以点击右上角手动新增。" : "请尝试切换类型标签或清空搜索词。"}
                </p>
              </div>
            ) : view === "grouped" ? (
              <div className="space-y-3 p-4">
                {groupedHosts.map(([host, items]) => {
                  const collapsed = collapsedHosts.has(host);
                  const hostChecked = items.every((a) => checkedIds.has(a.id));
                  return (
                    <div
                      key={host}
                      className="overflow-hidden rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] shadow-[var(--tf-highlight)]"
                    >
                      <div className="flex items-center justify-between gap-3 bg-[var(--tf-surface-2)]/60 px-4 py-2.5">
                        <div className="flex min-w-0 items-center gap-2.5">
                          <input
                            type="checkbox"
                            checked={hostChecked}
                            onChange={() => {
                              setCheckedIds((prev) => {
                                const next = new Set(prev);
                                if (hostChecked) {
                                  for (const a of items) next.delete(a.id);
                                } else {
                                  for (const a of items) next.add(a.id);
                                }
                                return next;
                              });
                            }}
                            aria-label={`全选 ${host}`}
                            className="h-3.5 w-3.5 accent-[var(--tf-accent)]"
                          />
                          <button
                            type="button"
                            onClick={() => toggleHostCollapse(host)}
                            className="flex min-w-0 items-center gap-2 text-left"
                          >
                            <ChevronDown
                              size={14}
                              className={cn("shrink-0 text-[var(--tf-text-muted)] transition-transform", collapsed && "-rotate-90")}
                            />
                            <span className="tf-mono truncate text-[13px] font-semibold text-[var(--tf-text)]">
                              {host}
                            </span>
                            <Badge tone="accent">{items.length}</Badge>
                          </button>
                        </div>

                        <div className="flex items-center gap-2">
                          {canWrite && (
                            <button
                              type="button"
                              onClick={() => setDeleteTargets(items.map((a) => a.id))}
                              className="inline-flex h-6.5 items-center gap-1 rounded-md px-2 text-[11px] text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-danger-soft)] hover:text-[var(--tf-danger)]"
                            >
                              <Trash2 size={11.5} /> 删除整组
                            </button>
                          )}
                        </div>
                      </div>

                      {!collapsed && (
                        <div className="min-w-[740px] divide-y divide-[var(--tf-border)] border-t border-[var(--tf-border)]">
                          {items.map(renderAssetRow)}
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            ) : view === "table" ? (
              <div className="min-w-[740px]">
                <div className="sticky top-0 z-10 grid grid-cols-[38px_96px_minmax(0,1fr)_170px_68px_88px_40px] items-center gap-3 border-b border-[var(--tf-border)] bg-[var(--tf-surface)] px-4 py-2 text-[11px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
                  <div className="flex justify-center">
                    <input
                      type="checkbox"
                      checked={allChecked}
                      onChange={toggleAllPage}
                      aria-label="全选当前页"
                      className="h-3.5 w-3.5 accent-[var(--tf-accent)]"
                    />
                  </div>
                  <span>类型</span>
                  <span>资产值</span>
                  <span>来源任务</span>
                  <span className="text-right">置信度</span>
                  <span className="text-right">最近出现</span>
                  <span />
                </div>
                <div className="divide-y divide-[var(--tf-border)]">{pagedItems.map(renderAssetRow)}</div>
              </div>
            ) : (
              <AssetGraphCanvas graph={graph} selectedId={selected?.id ?? null} onSelect={setSelected} />
            )}
          </div>

          {/* Pagination Footer (shown in Table & Grouped views) */}
          {view !== "graph" && visible.length > 0 && (
            <div className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-t border-[var(--tf-border)] bg-[var(--tf-surface)] px-5 py-2 text-[12px] text-[var(--tf-text-secondary)]">
              <div className="flex items-center gap-2">
                <span>
                  筛选命中 <b className="tf-mono text-[var(--tf-text)]">{visible.length}</b> 项
                  {view === "grouped" ? `（共 ${groupedHosts.length} 个站点分组）` : ""}
                </span>
                {view === "table" && (
                  <select
                    value={pageSize}
                    onChange={(e) => setPageSize(Number(e.target.value))}
                    aria-label="每页资产数"
                    className="h-7 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-2 text-[11.5px] text-[var(--tf-text)] outline-none"
                  >
                    <option value={20}>20 条 / 页</option>
                    <option value={50}>50 条 / 页</option>
                    <option value={100}>100 条 / 页</option>
                  </select>
                )}
                {hasMore && (
                  <button
                    type="button"
                    disabled={loadingMore}
                    onClick={() => void onLoadMore()}
                    className="rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface-2)] px-2.5 py-1 text-[11.5px] text-[var(--tf-accent)] hover:border-[var(--tf-accent-border)] disabled:opacity-45"
                  >
                    {loadingMore ? "加载中…" : "加载更多历史资产"}
                  </button>
                )}
              </div>

              {view === "table" && (
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    disabled={safePage <= 1}
                    onClick={() => setPage((p) => Math.max(1, p - 1))}
                    className="inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--tf-border)] bg-[var(--tf-canvas)] px-2.5 text-[11.5px] transition hover:bg-[var(--tf-hover)] disabled:opacity-40"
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
                    className="inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--tf-border)] bg-[var(--tf-canvas)] px-2.5 text-[11.5px] transition hover:bg-[var(--tf-hover)] disabled:opacity-40"
                  >
                    下一页 <ChevronRight size={13} />
                  </button>
                </div>
              )}
            </div>
          )}
        </div>

        {/* Right Asset Detail Drawer */}
        {selected && (
          <aside className="hidden w-[340px] shrink-0 overflow-y-auto border-l border-[var(--tf-border)] bg-[var(--tf-surface)] p-5 md:block">
            <div className="flex items-center justify-between">
              <Badge tone={KIND_TONE[selected.kind] ?? "neutral"}>
                {KIND_LABEL[selected.kind] ?? selected.kind}
              </Badge>
              <div className="flex items-center gap-1">
                {canWrite && (
                  <button
                    type="button"
                    title="删除此资产"
                    onClick={() => setDeleteTargets([selected.id])}
                    className="rounded p-1.5 text-[var(--tf-text-muted)] hover:bg-[var(--tf-danger-soft)] hover:text-[var(--tf-danger)]"
                  >
                    <Trash2 size={14} />
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => setSelected(null)}
                  className="rounded p-1 text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
                >
                  <X size={14} />
                </button>
              </div>
            </div>
            <h3 className="tf-mono mt-3 break-all text-[13.5px] font-semibold text-[var(--tf-text)]">
              {selected.display_value}
            </h3>

            <dl className="mt-4 divide-y divide-[var(--tf-border)]/70 rounded-xl border border-[var(--tf-border)] bg-[var(--tf-canvas)]/50 px-3.5 py-1 text-[12px]">
              {[
                ["规范化键", selected.canonical_key],
                ["置信度", `${Math.round(selected.confidence * 100)}%`],
                ["最近出现", new Date(selected.last_seen_at).toLocaleString("zh-CN")],
                ["来源任务", (selected.source_task_id && taskById.get(selected.source_task_id)?.title) || "—"],
                ["父资产", assets.find((a) => a.id === selected.parent_id)?.display_value ?? "—"],
              ].map(([label, val]) => (
                <div key={label} className="grid grid-cols-[76px_minmax(0,1fr)] gap-2 py-2">
                  <dt className="text-[var(--tf-text-muted)]">{label}</dt>
                  <dd className="tf-mono break-all text-[var(--tf-text-secondary)]">{val}</dd>
                </div>
              ))}
            </dl>

            {canWrite && (
              <div className="mt-5 space-y-2">
                <h4 className="text-[11px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
                  关联到任务
                </h4>
                <div className="flex items-center gap-2">
                  <select
                    value={linkTask}
                    onChange={(e) => setLinkTask(e.target.value)}
                    className="h-8 min-w-0 flex-1 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-2 text-[12px] text-[var(--tf-text)]"
                  >
                    <option value="">选择目标任务</option>
                    {tasks.map((t) => (
                      <option key={t.id} value={t.id}>
                        {t.title}
                      </option>
                    ))}
                  </select>
                  <button
                    type="button"
                    disabled={!linkTask || busy}
                    onClick={() => void linkToTask()}
                    className="h-8 rounded-lg bg-[var(--tf-accent)] px-3 text-[12px] font-medium text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)] disabled:opacity-40"
                  >
                    关联
                  </button>
                </div>
              </div>
            )}
          </aside>
        )}
      </div>

      <ConfirmDialog
        open={Boolean(deleteTargets && deleteTargets.length > 0)}
        title="确认删除所选资产？"
        description={`将从组织资产库中移除 ${deleteTargets?.length ?? 0} 项资产，并自动解除其与任务或节点的关联锚点。`}
        confirmLabel="确认删除"
        tone="danger"
        busy={busy}
        onConfirm={() => void confirmDeleteAssets()}
        onClose={() => setDeleteTargets(null)}
      />
    </div>
  );
}

function AssetGraphCanvas({
  graph,
  selectedId,
  onSelect,
}: {
  graph: AssetGraph | null;
  selectedId: string | null;
  onSelect: (asset: Asset) => void;
}) {
  const layout = useMemo(() => buildLayout(graph), [graph]);

  if (!graph || graph.nodes.length === 0) {
    return <div className="py-16 text-center text-[13px] text-[var(--tf-text-muted)]">暂无可绘制的资产关系</div>;
  }

  return (
    <div className="min-h-full overflow-auto p-6">
      <svg viewBox={`0 0 ${layout.width} ${layout.height}`} width={layout.width} height={layout.height}>
        {layout.edges.map((edge, idx) => (
          <path
            key={idx}
            d={`M ${edge.from.x} ${edge.from.y + 30} C ${edge.from.x} ${edge.from.y + 58}, ${edge.to.x} ${edge.to.y - 28}, ${edge.to.x} ${edge.to.y}`}
            fill="none"
            stroke="var(--tf-border-strong)"
            strokeWidth={1.2}
          />
        ))}
        {layout.nodes.map((node) => {
          const active = selectedId === node.asset.id;
          const color = KIND_COLOR[node.asset.kind] ?? "var(--tf-text-muted)";
          const label =
            node.asset.display_value.length > 26
              ? `${node.asset.display_value.slice(0, 25)}…`
              : node.asset.display_value;
          return (
            <g
              key={node.asset.id}
              transform={`translate(${node.x - 104}, ${node.y})`}
              className="cursor-pointer"
              onClick={() => onSelect(node.asset)}
            >
              <rect
                width={208}
                height={30}
                rx={8}
                fill={active ? "var(--tf-accent-soft)" : "var(--tf-surface-2)"}
                stroke={active ? "var(--tf-accent)" : "var(--tf-border-strong)"}
              />
              <circle cx={13} cy={15} r={3.5} fill={color} />
              <text x={25} y={19} fontSize={11} fill="var(--tf-text)" fontFamily="ui-monospace, monospace">
                {label}
              </text>
            </g>
          );
        })}
      </svg>
    </div>
  );
}

function buildLayout(graph: AssetGraph | null) {
  if (!graph || graph.nodes.length === 0) {
    return {
      nodes: [] as (Positioned & { depth: number })[],
      edges: [] as { from: Positioned; to: Positioned }[],
      width: 360,
      height: 220,
    };
  }
  const byId = new Map(graph.nodes.map((n) => [n.id, n]));
  const children = new Map<string, string[]>();
  const parent = new Map<string, string>();
  const attach = (from: string, to: string) => {
    if (!byId.has(from) || !byId.has(to) || parent.has(to)) return;
    parent.set(to, from);
    const list = children.get(from) ?? [];
    list.push(to);
    children.set(from, list);
  };
  for (const edge of graph.edges as AssetEdge[]) attach(edge.from_asset_id, edge.to_asset_id);
  for (const node of graph.nodes) if (node.parent_id) attach(node.parent_id, node.id);

  const roots = graph.nodes.filter((n) => !parent.has(n.id));
  const positions = new Map<string, Positioned & { depth: number }>();
  let cursor = 0;
  let maxDepth = 0;

  function walk(id: string, depth: number, seen: Set<string>) {
    if (seen.has(id)) return;
    seen.add(id);
    maxDepth = Math.max(maxDepth, depth);
    const kids = (children.get(id) ?? []).filter((k) => byId.has(k));
    if (kids.length === 0) {
      positions.set(id, { asset: byId.get(id)!, x: cursor * 228 + 114, y: depth * 96 + 24, depth });
      cursor += 1;
      return;
    }
    const start = cursor;
    for (const kid of kids) walk(kid, depth + 1, seen);
    const end = cursor;
    positions.set(id, {
      asset: byId.get(id)!,
      x: ((start + Math.max(start, end - 1)) / 2) * 228 + 114,
      y: depth * 96 + 24,
      depth,
    });
  }

  const seen = new Set<string>();
  for (const root of roots) walk(root.id, 0, seen);

  const edges: { from: Positioned; to: Positioned }[] = [];
  for (const [childId, parentId] of parent) {
    const from = positions.get(parentId);
    const to = positions.get(childId);
    if (from && to) edges.push({ from, to });
  }

  return {
    nodes: Array.from(positions.values()),
    edges,
    width: Math.max(360, cursor * 228 + 120),
    height: Math.max(220, (maxDepth + 1) * 96 + 44),
  };
}
