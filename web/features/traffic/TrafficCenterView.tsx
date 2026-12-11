"use client";

import {
  Activity,
  Check,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Code2,
  Compass,
  Copy,
  Download,
  FolderTree,
  List,
  Loader2,
  RefreshCw,
  Search,
  Trash2,
  X,
} from "lucide-react";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useMemo, useState } from "react";
import { api } from "@/lib/api";
import type { Task, Traffic, TrafficDetail } from "@/components/wb/types";
import { fmtBytes, fmtClock, fmtRelative } from "@/components/wb/format";
import { AppShell } from "@/components/layout/AppShell";
import { Badge } from "@/components/ui/Badge";
import { cn } from "@/components/ui/cn";
import { ConfirmDialog } from "@/components/ui/Modal";
import { Skeleton } from "@/components/ui/Skeleton";
import { useToast } from "@/components/ui/Toast";

const FILTER_KEYS = [
  { key: "host", label: "Host", placeholder: "app.example.com" },
  { key: "path", label: "路径", placeholder: "/api/" },
  { key: "status_code", label: "精确状态码", placeholder: "200" },
  { key: "body_keyword", label: "正文关键词", placeholder: "error / token" },
];

type StatusBucket = "all" | "2xx" | "3xx" | "4xx" | "5xx";
const STATUS_TABS: { key: StatusBucket; label: string; match: (code: number) => boolean }[] = [
  { key: "all", label: "全部状态", match: () => true },
  { key: "2xx", label: "2xx 成功", match: (c) => c >= 200 && c < 300 },
  { key: "3xx", label: "3xx 重定向", match: (c) => c >= 300 && c < 400 },
  { key: "4xx", label: "4xx 鉴权/拒绝", match: (c) => c >= 400 && c < 500 },
  { key: "5xx", label: "5xx 服务端异常", match: (c) => c >= 500 },
];

const METHOD_TABS = ["ALL", "GET", "POST", "PUT/PATCH", "DELETE"] as const;

function extractHostPath(item: Traffic): { host: string; path: string } {
  if (item.host && item.path) return { host: item.host, path: item.path };
  try {
    const u = new URL(item.url);
    return { host: u.host, path: `${u.pathname}${u.search}` || "/" };
  } catch {
    return { host: item.host || "未知站点", path: item.path || item.url };
  }
}

function splitHttpPacket(raw: string): { head: string; body: string } {
  const crlf = raw.indexOf("\r\n\r\n");
  if (crlf >= 0) return { head: raw.slice(0, crlf), body: raw.slice(crlf + 4) };
  const lf = raw.indexOf("\n\n");
  if (lf >= 0) return { head: raw.slice(0, lf), body: raw.slice(lf + 2) };
  return { head: "", body: raw };
}

function formatPacket(raw: string, prettyJson: boolean): string {
  if (!raw) return "";
  if (!prettyJson) return raw;
  const { head, body } = splitHttpPacket(raw);
  const trimmed = body.trim();
  if (trimmed.startsWith("{") || trimmed.startsWith("[")) {
    try {
      const formatted = JSON.stringify(JSON.parse(trimmed), null, 2);
      return head ? `${head}\n\n${formatted}` : formatted;
    } catch {
      return raw;
    }
  }
  return raw;
}

async function fetchPacketSlice(id: string, part: "request" | "response"): Promise<string> {
  const res = await fetch(`/api/v1/traffic/${encodeURIComponent(id)}/body?part=${part}`, {
    credentials: "same-origin",
  });
  if (!res.ok) return "";
  const buffer = await res.arrayBuffer();
  if (buffer.byteLength === 0) return "";
  const slice = buffer.slice(0, 24576);
  const text = new TextDecoder("utf-8", { fatal: false }).decode(slice);
  const printable = text.replace(/[^\x09\x0A\x0D\x20-\x7E\u4e00-\u9fff]/g, "");
  if (text.length > 32 && printable.length < text.length * 0.55) {
    return `[二进制报文，共 ${fmtBytes(buffer.byteLength)}，请点击右上角下载原始文件]`;
  }
  return buffer.byteLength > 24576 ? `${text}\n\n…（已截取前 24 KB，完整报文请点击下载）` : text;
}

function buildCurlCommand(item: Traffic, reqRaw: string, detail: TrafficDetail | null): string {
  const headerFlags: string[] = [];
  let reqBody = "";

  if (reqRaw && !reqRaw.startsWith("[二进制")) {
    const { head, body } = splitHttpPacket(reqRaw);
    reqBody = body.trim();
    const lines = head.split(/\r?\n/);
    for (let i = 1; i < lines.length; i++) {
      const idx = lines[i].indexOf(":");
      if (idx > 0) {
        const name = lines[i].slice(0, idx).trim();
        const val = lines[i].slice(idx + 1).trim();
        if (!["host", "content-length", "connection"].includes(name.toLowerCase())) {
          headerFlags.push(`-H '${name}: ${val.replace(/'/g, "'\\''")}'`);
        }
      }
    }
  } else if (detail?.request_headers) {
    for (const [name, rawVal] of Object.entries(detail.request_headers)) {
      if (["host", "content-length", "connection"].includes(name.toLowerCase())) continue;
      const val = Array.isArray(rawVal) ? rawVal.join("; ") : String(rawVal);
      headerFlags.push(`-H '${name}: ${val.replace(/'/g, "'\\''")}'`);
    }
  }

  const dataPart = reqBody ? ` --data-raw '${reqBody.slice(0, 4000).replace(/'/g, "'\\''")}'` : "";
  return `curl -i -s -k -X ${item.method} ${headerFlags.join(" ")}${dataPart} '${item.url}'`.replace(/\s+/g, " ").trim();
}

export default function TrafficCenterView() {
  const [items, setItems] = useState<Traffic[]>([]);
  const [hasMore, setHasMore] = useState(false);
  const [tasks, setTasks] = useState<Task[]>([]);
  const [taskId, setTaskId] = useState("");
  const [filters, setFilters] = useState<Record<string, string>>({});
  const [loading, setLoading] = useState(true);
  const [loadingMore, setLoadingMore] = useState(false);
  const [layout, setLayout] = useState<"paged" | "grouped">("paged");

  useEffect(() => {
    api<Task[]>("/tasks?limit=200").then(setTasks).catch(() => {});
    const params = new URLSearchParams(window.location.search);
    const t = params.get("task_id") || params.get("task") || "";
    if (t) setTaskId(t);
  }, []);

  const buildQueryParams = useCallback((nextTask: string, nextFilters: Record<string, string>, cursor?: string) => {
    const params = new URLSearchParams({ limit: "250" });
    if (nextTask) params.set("task_id", nextTask);
    if (cursor) params.set("cursor", cursor);
    for (const [k, v] of Object.entries(nextFilters)) {
      if (v.trim()) params.set(k, v.trim());
    }
    return params;
  }, []);

  const load = useCallback(
    async (nextTask: string, nextFilters: Record<string, string>) => {
      setLoading(true);
      try {
        const list = await api<Traffic[]>(`/traffic?${buildQueryParams(nextTask, nextFilters)}`);
        setItems(list);
        setHasMore(list.length >= 250);
      } finally {
        setLoading(false);
      }
    },
    [buildQueryParams],
  );

  const loadMore = useCallback(async () => {
    const last = items[items.length - 1];
    if (!last || loadingMore) return;
    setLoadingMore(true);
    try {
      const more = await api<Traffic[]>(`/traffic?${buildQueryParams(taskId, filters, last.id)}`);
      setItems((prev) => {
        const seen = new Set(prev.map((x) => x.id));
        return [...prev, ...more.filter((x) => !seen.has(x.id))];
      });
      setHasMore(more.length >= 250);
    } finally {
      setLoadingMore(false);
    }
  }, [items, loadingMore, buildQueryParams, taskId, filters]);

  useEffect(() => {
    void load(taskId, filters);
  }, [taskId, filters, load]);

  return (
    <AppShell
      active="traffic"
      title="流量中心"
      subtitle={`${items.length} EXCHANGES`}
      icon={<Activity size={16} />}
      headerActions={
        <div className="flex items-center gap-2">
          <div className="inline-flex items-center rounded-lg border border-[var(--tf-border)] bg-[var(--tf-canvas)]/70 p-0.5 text-[11.5px]">
            <button
              type="button"
              onClick={() => setLayout("paged")}
              className={cn(
                "inline-flex items-center gap-1 rounded-md px-2.5 py-0.5 font-medium transition",
                layout === "paged"
                  ? "bg-[var(--tf-active)] text-[var(--tf-text)]"
                  : "text-[var(--tf-text-muted)] hover:text-[var(--tf-text-secondary)]",
              )}
            >
              <List size={12} /> 分页列表
            </button>
            <button
              type="button"
              onClick={() => setLayout("grouped")}
              className={cn(
                "inline-flex items-center gap-1 rounded-md px-2.5 py-0.5 font-medium transition",
                layout === "grouped"
                  ? "bg-[var(--tf-active)] text-[var(--tf-text)]"
                  : "text-[var(--tf-text-muted)] hover:text-[var(--tf-text-secondary)]",
              )}
            >
              <FolderTree size={12} /> 按 Host 分组
            </button>
          </div>

          <select
            value={taskId}
            onChange={(e) => setTaskId(e.target.value)}
            aria-label="按任务筛选"
            className="h-7.5 max-w-[210px] rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-2.5 text-[12px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent-border)]"
          >
            <option value="">全部任务</option>
            {tasks.map((t) => (
              <option key={t.id} value={t.id}>
                {t.title}
              </option>
            ))}
          </select>

          <button
            type="button"
            onClick={() => void load(taskId, filters)}
            title="刷新流量"
            className="flex h-7.5 w-7.5 items-center justify-center rounded-lg border border-[var(--tf-border)] text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
          >
            <RefreshCw size={13} />
          </button>
        </div>
      }
      footerLeft={
        <>
          <span className="tf-mono tabular-nums">{items.length} 条记录</span>
          <span className="h-3 w-px bg-[var(--tf-border)]" />
          <span>删除普通流量不会影响已绑定到漏洞的不可变证据快照</span>
        </>
      }
      footerRight={<span>支持状态码/方法分类、Host 分组、分页与单删/批量清理</span>}
    >
      {({ canWrite }) => (
        <TrafficInner
          items={items}
          hasMore={hasMore}
          loadingMore={loadingMore}
          layout={layout}
          canWrite={canWrite}
          activeTaskFilter={taskId}
          loading={loading}
          onApplyFilters={setFilters}
          onReload={() => load(taskId, filters)}
          onLoadMore={loadMore}
        />
      )}
    </AppShell>
  );
}

function TrafficInner({
  items,
  hasMore,
  loadingMore,
  layout,
  canWrite,
  activeTaskFilter,
  loading,
  onApplyFilters,
  onReload,
  onLoadMore,
}: {
  items: Traffic[];
  hasMore: boolean;
  loadingMore: boolean;
  layout: "paged" | "grouped";
  canWrite: boolean;
  activeTaskFilter: string;
  loading: boolean;
  onApplyFilters: (next: Record<string, string>) => void;
  onReload: () => Promise<void>;
  onLoadMore: () => Promise<void>;
}) {
  const router = useRouter();
  const toast = useToast();
  const [draft, setDraft] = useState<Record<string, string>>({});
  const [statusBucket, setStatusBucket] = useState<StatusBucket>("all");
  const [methodTab, setMethodTab] = useState<(typeof METHOD_TABS)[number]>("ALL");
  const [page, setPage] = useState(1);
  const [pageSize, setPageSize] = useState(25);
  const [collapsedHosts, setCollapsedHosts] = useState<Set<string>>(new Set());
  const [checkedIds, setCheckedIds] = useState<Set<string>>(new Set());
  const [deleteDialog, setDeleteDialog] = useState<
    { mode: "ids"; ids: string[] } | { mode: "task"; taskId: string } | null
  >(null);

  const [selected, setSelected] = useState<Traffic | null>(null);
  const [detail, setDetail] = useState<TrafficDetail | null>(null);
  const [reqPacket, setReqPacket] = useState("");
  const [resPacket, setResPacket] = useState("");
  const [prettyJson, setPrettyJson] = useState(true);
  const [packetSearch, setPacketSearch] = useState("");
  const [packetLoading, setPacketLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [copiedCurl, setCopiedCurl] = useState(false);

  const statusCounts = useMemo(() => {
    const map: Record<StatusBucket, number> = { all: items.length, "2xx": 0, "3xx": 0, "4xx": 0, "5xx": 0 };
    for (const item of items) {
      if (item.status_code >= 200 && item.status_code < 300) map["2xx"] += 1;
      else if (item.status_code >= 300 && item.status_code < 400) map["3xx"] += 1;
      else if (item.status_code >= 400 && item.status_code < 500) map["4xx"] += 1;
      else if (item.status_code >= 500) map["5xx"] += 1;
    }
    return map;
  }, [items]);

  const filtered = useMemo(() => {
    const bucketFn = STATUS_TABS.find((t) => t.key === statusBucket)?.match ?? (() => true);
    return items.filter((item) => {
      if (!bucketFn(item.status_code)) return false;
      if (methodTab === "ALL") return true;
      const m = item.method.toUpperCase();
      if (methodTab === "PUT/PATCH") return m === "PUT" || m === "PATCH";
      return m === methodTab;
    });
  }, [items, statusBucket, methodTab]);

  useEffect(() => {
    setPage(1);
  }, [statusBucket, methodTab, pageSize, items.length]);

  const totalPages = Math.max(1, Math.ceil(filtered.length / pageSize));
  const safePage = Math.min(page, totalPages);
  const pagedItems = useMemo(
    () => filtered.slice((safePage - 1) * pageSize, safePage * pageSize),
    [filtered, safePage, pageSize],
  );

  const groupedHosts = useMemo(() => {
    const map = new Map<string, Traffic[]>();
    for (const item of filtered) {
      const { host } = extractHostPath(item);
      const list = map.get(host) ?? [];
      list.push(item);
      map.set(host, list);
    }
    return Array.from(map.entries()).sort((a, b) => b[1].length - a[1].length);
  }, [filtered]);

  const activeSlice = layout === "paged" ? pagedItems : filtered;
  const allChecked = activeSlice.length > 0 && activeSlice.every((x) => checkedIds.has(x.id));

  function toggleOne(id: string) {
    setCheckedIds((prev) => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  function toggleAllSlice() {
    setCheckedIds((prev) => {
      const next = new Set(prev);
      if (allChecked) {
        for (const x of activeSlice) next.delete(x.id);
      } else {
        for (const x of activeSlice) next.add(x.id);
      }
      return next;
    });
  }

  async function open(item: Traffic) {
    setSelected(item);
    setDetail(null);
    setReqPacket("");
    setResPacket("");
    setPacketLoading(true);
    try {
      const [full, reqRaw, resRaw] = await Promise.all([
        api<TrafficDetail>(`/traffic/${item.id}?reveal=1`).catch(() => api<TrafficDetail>(`/traffic/${item.id}`)),
        fetchPacketSlice(item.id, "request"),
        fetchPacketSlice(item.id, "response"),
      ]);
      setDetail(full);
      setReqPacket(reqRaw);
      setResPacket(resRaw);
    } catch (cause) {
      toast.error("加载流量报文失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setPacketLoading(false);
    }
  }

  async function executeDelete() {
    if (!deleteDialog || busy) return;
    setBusy(true);
    try {
      if (deleteDialog.mode === "ids") {
        if (deleteDialog.ids.length === 1) {
          await api(`/traffic/${encodeURIComponent(deleteDialog.ids[0])}`, { method: "DELETE" });
        } else {
          await api<{ deleted: number }>("/traffic/batch-delete", {
            method: "POST",
            body: JSON.stringify({ ids: deleteDialog.ids }),
          });
        }
        if (selected && deleteDialog.ids.includes(selected.id)) {
          setSelected(null);
        }
        setCheckedIds((prev) => {
          const next = new Set(prev);
          for (const id of deleteDialog.ids) next.delete(id);
          return next;
        });
        toast.success(`已删除 ${deleteDialog.ids.length} 条流量记录`);
      } else {
        const res = await api<{ deleted: number }>("/traffic/batch-delete", {
          method: "POST",
          body: JSON.stringify({ task_id: deleteDialog.taskId }),
        });
        setSelected(null);
        setCheckedIds(new Set());
        toast.success(`已清空任务流量（共移除 ${res.deleted} 条记录）`);
      }
      setDeleteDialog(null);
      await onReload();
    } catch (cause) {
      toast.error("删除流量失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  const formattedReq = useMemo(() => formatPacket(reqPacket, prettyJson), [reqPacket, prettyJson]);
  const formattedRes = useMemo(() => formatPacket(resPacket, prettyJson), [resPacket, prettyJson]);

  const filterLines = useCallback(
    (content: string) => {
      const q = packetSearch.trim().toLowerCase();
      if (!q || !content) return content;
      const matched = content
        .split(/\r?\n/)
        .map((line, i) => ({ line, no: i + 1 }))
        .filter((x) => x.line.toLowerCase().includes(q));
      if (matched.length === 0) return `（未命中关键词 "${packetSearch}"）`;
      return matched.map((x) => `L${x.no}: ${x.line}`).join("\n");
    },
    [packetSearch],
  );

  function handleCopyCurl() {
    if (!selected) return;
    const cmd = buildCurlCommand(selected, reqPacket, detail);
    void navigator.clipboard.writeText(cmd);
    setCopiedCurl(true);
    toast.success("已复制完整 cURL 命令");
    window.setTimeout(() => setCopiedCurl(false), 1600);
  }

  function handleDispatchTest() {
    if (!selected) return;
    const targetTaskId = selected.task_id || activeTaskFilter;
    const prefill = `基于录制流量 (${selected.method} ${selected.url} -> HTTP ${selected.status_code}) 开展越权、参数篡改与三态差分边界验证`;
    if (targetTaskId) {
      router.push(`/task/?id=${encodeURIComponent(targetTaskId)}&prefill=${encodeURIComponent(prefill)}`);
    } else {
      void navigator.clipboard.writeText(prefill);
      toast.info("已复制派发指令，请进入对应任务工作台粘贴发送");
    }
  }

  function renderTrafficRow(item: Traffic) {
    const active = selected?.id === item.id;
    const isChecked = checkedIds.has(item.id);
    const { path } = extractHostPath(item);
    return (
      <div
        key={item.id}
        className={cn(
          "group grid w-full grid-cols-[34px_56px_minmax(0,1fr)_50px_66px_74px_34px] items-center gap-2 px-3.5 py-2.5 text-left transition",
          active ? "bg-[var(--tf-accent-soft)]" : isChecked ? "bg-[var(--tf-accent-soft)]/40" : "hover:bg-[var(--tf-hover)]",
        )}
      >
        <div className="flex justify-center">
          <input
            type="checkbox"
            checked={isChecked}
            onChange={() => toggleOne(item.id)}
            aria-label={`选择 ${item.method} ${path}`}
            className="h-3.5 w-3.5 accent-[var(--tf-accent)]"
          />
        </div>
        <button
          type="button"
          onClick={() => void open(item)}
          className="tf-mono text-left text-[11px] font-bold text-[var(--tf-accent)]"
        >
          {item.method}
        </button>
        <button
          type="button"
          onClick={() => void open(item)}
          className="tf-mono truncate text-left text-[12px] text-[var(--tf-text)]"
          title={item.url}
        >
          {path}
        </button>
        <span
          className={cn(
            "tf-mono text-right text-[11.5px] font-semibold tabular-nums",
            item.status_code >= 500
              ? "text-[var(--tf-danger)]"
              : item.status_code >= 400
                ? "text-[var(--tf-warn)]"
                : "text-[var(--tf-success)]",
          )}
        >
          {item.status_code}
        </span>
        <span className="tf-mono text-right text-[11px] text-[var(--tf-text-muted)] tabular-nums">
          {fmtBytes(item.response_bytes) || "—"}
        </span>
        <span className="tf-mono text-right text-[11px] text-[var(--tf-text-muted)] tabular-nums">
          {fmtRelative(item.requested_at)}
        </span>
        <div className="flex justify-end">
          {canWrite && (
            <button
              type="button"
              title="删除此条流量"
              onClick={() => setDeleteDialog({ mode: "ids", ids: [item.id] })}
              className="flex h-6.5 w-6.5 items-center justify-center rounded-md text-[var(--tf-text-muted)] opacity-0 transition group-hover:opacity-100 hover:bg-[var(--tf-danger-soft)] hover:text-[var(--tf-danger)]"
            >
              <Trash2 size={12.5} />
            </button>
          )}
        </div>
      </div>
    );
  }

  return (
    <div className="flex h-full min-h-0 flex-col">
      {/* Classification Row 1: Status Code Buckets & HTTP Method Pills */}
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--tf-border)] bg-[var(--tf-surface)]/70 px-4 py-2">
        <div className="flex flex-wrap items-center gap-1">
          {STATUS_TABS.map((tab) => {
            const active = statusBucket === tab.key;
            return (
              <button
                key={tab.key}
                type="button"
                onClick={() => setStatusBucket(tab.key)}
                className={cn(
                  "flex h-7 items-center gap-1.5 rounded-lg px-2.5 text-[11.5px] font-medium transition tabular-nums",
                  active
                    ? "bg-[var(--tf-active)] text-[var(--tf-text)]"
                    : "text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text-secondary)]",
                )}
              >
                <span>{tab.label}</span>
                <span className="tf-mono text-[10px] opacity-70">{statusCounts[tab.key]}</span>
              </button>
            );
          })}
        </div>

        <div className="flex flex-wrap items-center gap-1">
          {METHOD_TABS.map((m) => (
            <button
              key={m}
              type="button"
              onClick={() => setMethodTab(m)}
              className={cn(
                "tf-mono h-6.5 rounded-md px-2 text-[11px] font-semibold transition",
                methodTab === m
                  ? "bg-[var(--tf-accent-soft)] text-[var(--tf-accent)] shadow-[inset_0_0_0_1px_var(--tf-accent-border)]"
                  : "text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text-secondary)]",
              )}
            >
              {m === "ALL" ? "全部方法" : m}
            </button>
          ))}
        </div>
      </div>

      {/* Filter Bar Row 2: Server Search & Task Clear */}
      <div className="flex flex-wrap items-center gap-2 border-b border-[var(--tf-border)] bg-[var(--tf-surface)]/40 px-4 py-2">
        {FILTER_KEYS.map((f) => (
          <label key={f.key} className="flex items-center gap-1.5 text-[11.5px] text-[var(--tf-text-muted)]">
            <span>{f.label}</span>
            <input
              value={draft[f.key] ?? ""}
              placeholder={f.placeholder}
              onChange={(e) => setDraft({ ...draft, [f.key]: e.target.value })}
              onKeyDown={(e) => {
                if (e.key === "Enter") onApplyFilters(draft);
              }}
              className="h-7 w-[132px] rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-2 text-[12px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent-border)]"
            />
          </label>
        ))}
        <button
          type="button"
          onClick={() => onApplyFilters(draft)}
          className="inline-flex h-7 items-center gap-1 rounded-lg bg-[var(--tf-accent)] px-2.5 text-[11.5px] font-medium text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)]"
        >
          <Search size={11.5} /> 查询
        </button>
        <button
          type="button"
          onClick={() => {
            setDraft({});
            setStatusBucket("all");
            setMethodTab("ALL");
            onApplyFilters({});
          }}
          className="h-7 rounded-lg px-2 text-[11.5px] text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
        >
          重置
        </button>

        {canWrite && activeTaskFilter && items.length > 0 && (
          <button
            type="button"
            onClick={() => setDeleteDialog({ mode: "task", taskId: activeTaskFilter })}
            className="ml-auto inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--tf-danger-border)] bg-[var(--tf-danger-soft)] px-2.5 text-[11.5px] font-medium text-[var(--tf-danger)] transition hover:bg-[var(--tf-danger)] hover:text-white"
          >
            <Trash2 size={11.5} /> 清空当前任务流量
          </button>
        )}
      </div>

      {/* Bulk Selection Bar */}
      {checkedIds.size > 0 && canWrite && (
        <div className="tf-animate-in flex flex-wrap items-center gap-2.5 border-b border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)]/75 px-4 py-1.5 text-[12px]">
          <span className="font-medium text-[var(--tf-accent)] tabular-nums">已选择 {checkedIds.size} 条流量</span>
          <button
            type="button"
            disabled={busy}
            onClick={() => setDeleteDialog({ mode: "ids", ids: [...checkedIds] })}
            className="inline-flex h-6.5 items-center gap-1 rounded-lg border border-[var(--tf-danger-border)] bg-[var(--tf-danger-soft)] px-2.5 text-[11.5px] font-medium text-[var(--tf-danger)] transition hover:bg-[var(--tf-danger)] hover:text-white"
          >
            <Trash2 size={11.5} /> 批量删除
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

      {/* Split Workspace */}
      <div className="flex min-h-0 flex-1 overflow-hidden">
        {/* Left Exchange List + Pagination Footer */}
        <div className={cn("flex min-h-0 min-w-0 flex-col", selected ? "w-full lg:w-[44%]" : "flex-1")}>
          <div className="min-h-0 flex-1 overflow-y-auto">
            {loading ? (
              <div className="space-y-2 p-5">
                <Skeleton className="h-10 w-full" />
                <Skeleton className="h-10 w-full" />
                <Skeleton className="h-10 w-full" />
              </div>
            ) : filtered.length === 0 ? (
              <div className="flex flex-col items-center justify-center py-20 text-center">
                <Activity size={24} className="mb-2.5 text-[var(--tf-text-muted)] opacity-50" />
                <p className="text-[13.5px] font-medium text-[var(--tf-text)]">
                  {items.length === 0 ? "暂无录制流量" : "当前分类筛选下无匹配流量"}
                </p>
                <p className="mt-1 text-[12px] text-[var(--tf-text-muted)]">
                  {items.length === 0 ? "Worker 发起受控 HTTP 请求或记录代理捕获流量后会出现在这里。" : "请尝试切换状态码/方法标签或重置筛选条件。"}
                </p>
              </div>
            ) : layout === "grouped" ? (
              <div className="space-y-3 p-3.5">
                {groupedHosts.map(([host, hostItems]) => {
                  const collapsed = collapsedHosts.has(host);
                  const hostChecked = hostItems.every((x) => checkedIds.has(x.id));
                  const errCount = hostItems.filter((x) => x.status_code >= 400).length;
                  return (
                    <div
                      key={host}
                      className="overflow-hidden rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] shadow-[var(--tf-highlight)]"
                    >
                      <div className="flex items-center justify-between gap-2 bg-[var(--tf-surface-2)]/60 px-3.5 py-2">
                        <div className="flex min-w-0 items-center gap-2">
                          <input
                            type="checkbox"
                            checked={hostChecked}
                            onChange={() => {
                              setCheckedIds((prev) => {
                                const next = new Set(prev);
                                if (hostChecked) {
                                  for (const x of hostItems) next.delete(x.id);
                                } else {
                                  for (const x of hostItems) next.add(x.id);
                                }
                                return next;
                              });
                            }}
                            aria-label={`全选 ${host}`}
                            className="h-3.5 w-3.5 accent-[var(--tf-accent)]"
                          />
                          <button
                            type="button"
                            onClick={() =>
                              setCollapsedHosts((prev) => {
                                const next = new Set(prev);
                                if (next.has(host)) next.delete(host);
                                else next.add(host);
                                return next;
                              })
                            }
                            className="flex min-w-0 items-center gap-2 text-left"
                          >
                            <ChevronDown
                              size={13.5}
                              className={cn("shrink-0 text-[var(--tf-text-muted)] transition-transform", collapsed && "-rotate-90")}
                            />
                            <span className="tf-mono truncate text-[12.5px] font-semibold text-[var(--tf-text)]">
                              {host}
                            </span>
                            <Badge tone="accent">{hostItems.length} 条</Badge>
                            {errCount > 0 && <Badge tone="warn">4xx/5xx {errCount}</Badge>}
                          </button>
                        </div>

                        {canWrite && (
                          <button
                            type="button"
                            onClick={() => setDeleteDialog({ mode: "ids", ids: hostItems.map((x) => x.id) })}
                            className="inline-flex h-6 items-center gap-1 rounded px-2 text-[11px] text-[var(--tf-text-muted)] hover:bg-[var(--tf-danger-soft)] hover:text-[var(--tf-danger)]"
                          >
                            <Trash2 size={11} /> 删除此组
                          </button>
                        )}
                      </div>

                      {!collapsed && (
                        <div className="divide-y divide-[var(--tf-border)] border-t border-[var(--tf-border)]">
                          {hostItems.map(renderTrafficRow)}
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            ) : (
              <div>
                <div className="sticky top-0 z-10 grid grid-cols-[34px_56px_minmax(0,1fr)_50px_66px_74px_34px] items-center gap-2 border-b border-[var(--tf-border)] bg-[var(--tf-surface)] px-3.5 py-2 text-[11px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
                  <div className="flex justify-center">
                    <input
                      type="checkbox"
                      checked={allChecked}
                      onChange={toggleAllSlice}
                      aria-label="全选当前页"
                      className="h-3.5 w-3.5 accent-[var(--tf-accent)]"
                    />
                  </div>
                  <span>方法</span>
                  <span>路径</span>
                  <span className="text-right">状态</span>
                  <span className="text-right">响应</span>
                  <span className="text-right">时间</span>
                  <span />
                </div>
                <div className="divide-y divide-[var(--tf-border)]">{pagedItems.map(renderTrafficRow)}</div>
              </div>
            )}
          </div>

          {/* Pagination Footer */}
          {filtered.length > 0 && (
            <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-t border-[var(--tf-border)] bg-[var(--tf-surface)] px-4 py-2 text-[11.5px] text-[var(--tf-text-secondary)]">
              <div className="flex items-center gap-2">
                <span>
                  共 <b className="tf-mono text-[var(--tf-text)]">{filtered.length}</b> 条
                  {layout === "grouped" ? `（${groupedHosts.length} 个 Host）` : ""}
                </span>
                {layout === "paged" && (
                  <select
                    value={pageSize}
                    onChange={(e) => setPageSize(Number(e.target.value))}
                    aria-label="每页流量数"
                    className="h-6.5 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-1.5 text-[11px] text-[var(--tf-text)] outline-none"
                  >
                    <option value={25}>25 条 / 页</option>
                    <option value={50}>50 条 / 页</option>
                    <option value={100}>100 条 / 页</option>
                  </select>
                )}
                {hasMore && (
                  <button
                    type="button"
                    disabled={loadingMore}
                    onClick={() => void onLoadMore()}
                    className="rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface-2)] px-2 py-0.5 text-[11px] text-[var(--tf-accent)] hover:border-[var(--tf-accent-border)] disabled:opacity-45"
                  >
                    {loadingMore ? "加载中…" : "加载更多"}
                  </button>
                )}
              </div>

              {layout === "paged" && (
                <div className="flex items-center gap-1">
                  <button
                    type="button"
                    disabled={safePage <= 1}
                    onClick={() => setPage((p) => Math.max(1, p - 1))}
                    className="inline-flex h-6.5 items-center gap-0.5 rounded-lg border border-[var(--tf-border)] bg-[var(--tf-canvas)] px-2 text-[11px] transition hover:bg-[var(--tf-hover)] disabled:opacity-40"
                  >
                    <ChevronLeft size={12} /> 上一页
                  </button>
                  <span className="tf-mono px-1.5 text-[11px] tabular-nums">
                    {safePage} / {totalPages}
                  </span>
                  <button
                    type="button"
                    disabled={safePage >= totalPages}
                    onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
                    className="inline-flex h-6.5 items-center gap-0.5 rounded-lg border border-[var(--tf-border)] bg-[var(--tf-canvas)] px-2 text-[11px] transition hover:bg-[var(--tf-hover)] disabled:opacity-40"
                  >
                    下一页 <ChevronRight size={12} />
                  </button>
                </div>
              )}
            </div>
          )}
        </div>

        {/* Right Dual-Pane Request / Response Inspector */}
        {selected && (
          <aside className="flex min-h-0 flex-1 flex-col border-l border-[var(--tf-border)] bg-[var(--tf-surface)]">
            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-[var(--tf-border)] px-4 py-2.5">
              <div className="flex min-w-0 items-center gap-2">
                <Badge tone="accent">{selected.method}</Badge>
                <Badge tone={selected.status_code >= 400 ? "danger" : "success"}>{selected.status_code}</Badge>
                <span className="tf-mono truncate text-[12px] font-medium text-[var(--tf-text)]" title={selected.url}>
                  {selected.url}
                </span>
              </div>

              <div className="flex shrink-0 flex-wrap items-center gap-1.5">
                <div className="relative flex items-center">
                  <Search size={11.5} className="pointer-events-none absolute left-2 text-[var(--tf-text-muted)]" />
                  <input
                    value={packetSearch}
                    onChange={(e) => setPacketSearch(e.target.value)}
                    placeholder="搜报文行…"
                    className="h-7 w-[120px] rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] pr-2 pl-6 text-[11.5px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent-border)]"
                  />
                </div>

                <button
                  type="button"
                  onClick={() => setPrettyJson((v) => !v)}
                  aria-pressed={prettyJson}
                  className={cn(
                    "inline-flex h-7 items-center gap-1 rounded-lg border px-2 text-[11.5px] font-medium transition",
                    prettyJson
                      ? "border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)] text-[var(--tf-accent)]"
                      : "border-[var(--tf-border)] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)]",
                  )}
                >
                  <Code2 size={12} /> JSON 美化
                </button>

                <button
                  type="button"
                  onClick={handleCopyCurl}
                  className="inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface-2)] px-2.5 text-[11.5px] font-medium text-[var(--tf-text)] transition hover:border-[var(--tf-accent-border)] hover:text-[var(--tf-accent)]"
                >
                  {copiedCurl ? <Check size={12} /> : <Copy size={12} />}
                  {copiedCurl ? "已复制" : "复制 cURL"}
                </button>

                <button
                  type="button"
                  onClick={handleDispatchTest}
                  className="inline-flex h-7 items-center gap-1 rounded-lg bg-[var(--tf-accent)] px-2.5 text-[11.5px] font-medium text-[var(--tf-on-accent)] transition hover:bg-[var(--tf-accent-hover)]"
                >
                  <Compass size={12} /> 派发测试
                </button>

                {canWrite && (
                  <button
                    type="button"
                    title="删除此条流量"
                    onClick={() => setDeleteDialog({ mode: "ids", ids: [selected.id] })}
                    className="flex h-7 w-7 items-center justify-center rounded-lg text-[var(--tf-text-muted)] hover:bg-[var(--tf-danger-soft)] hover:text-[var(--tf-danger)]"
                  >
                    <Trash2 size={13.5} />
                  </button>
                )}

                <button
                  type="button"
                  onClick={() => setSelected(null)}
                  title="关闭检视面板"
                  className="flex h-7 w-7 items-center justify-center rounded-lg text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
                >
                  <X size={14} />
                </button>
              </div>
            </div>

            <div className="flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-[var(--tf-border)] bg-[var(--tf-surface-2)]/40 px-4 py-1.5 text-[11px] text-[var(--tf-text-muted)]">
              <span>
                远端 IP: <code className="tf-mono text-[var(--tf-text-secondary)]">{selected.remote_ip || "—"}</code>
              </span>
              <span>
                时间: <code className="tf-mono text-[var(--tf-text-secondary)]">{fmtClock(selected.requested_at)}</code>
              </span>
              {detail?.response_sha256 && (
                <span>
                  SHA-256:{" "}
                  <code className="tf-mono text-[var(--tf-text-secondary)]">{detail.response_sha256.slice(0, 16)}…</code>
                </span>
              )}
              <div className="ml-auto flex items-center gap-2">
                <a
                  href={`/api/v1/traffic/${selected.id}/body?part=request`}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="inline-flex items-center gap-1 text-[var(--tf-text-secondary)] hover:text-[var(--tf-accent)]"
                >
                  <Download size={11} /> 下载请求
                </a>
                <a
                  href={`/api/v1/traffic/${selected.id}/body?part=response`}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="inline-flex items-center gap-1 text-[var(--tf-text-secondary)] hover:text-[var(--tf-accent)]"
                >
                  <Download size={11} /> 下载响应
                </a>
              </div>
            </div>

            {packetLoading ? (
              <div className="flex flex-1 items-center justify-center gap-2 text-[12.5px] text-[var(--tf-text-muted)]">
                <Loader2 size={15} className="animate-spin text-[var(--tf-accent)]" />
                <span>正在加载请求与响应原始报文…</span>
              </div>
            ) : (
              <div className="grid min-h-0 flex-1 grid-cols-1 divide-y divide-[var(--tf-border)] xl:grid-cols-2 xl:divide-x xl:divide-y-0">
                <div className="flex min-h-0 flex-col bg-[var(--tf-canvas)]/70">
                  <div className="flex items-center justify-between border-b border-[var(--tf-border)] bg-[var(--tf-surface)]/80 px-3.5 py-1.5 text-[11px] font-semibold text-[var(--tf-text-secondary)]">
                    <span>REQUEST · 请求报文</span>
                    <span className="tf-mono text-[var(--tf-text-muted)]">{fmtBytes(selected.request_bytes) || "0 B"}</span>
                  </div>
                  <pre className="tf-mono min-h-0 flex-1 overflow-auto whitespace-pre-wrap break-all p-3.5 text-[11.5px] leading-relaxed text-[var(--tf-text)]">
                    {filterLines(formattedReq) || "（无原始请求报文记录）"}
                  </pre>
                </div>

                <div className="flex min-h-0 flex-col bg-[var(--tf-canvas)]/70">
                  <div className="flex items-center justify-between border-b border-[var(--tf-border)] bg-[var(--tf-surface)]/80 px-3.5 py-1.5 text-[11px] font-semibold text-[var(--tf-text-secondary)]">
                    <span>RESPONSE · 响应报文</span>
                    <span className="tf-mono text-[var(--tf-text-muted)]">{fmtBytes(selected.response_bytes) || "0 B"}</span>
                  </div>
                  <pre className="tf-mono min-h-0 flex-1 overflow-auto whitespace-pre-wrap break-all p-3.5 text-[11.5px] leading-relaxed text-[var(--tf-text)]">
                    {filterLines(formattedRes) || "（空响应体）"}
                  </pre>
                </div>
              </div>
            )}
          </aside>
        )}
      </div>

      <ConfirmDialog
        open={Boolean(deleteDialog)}
        title={deleteDialog?.mode === "task" ? "清空当前任务的全部录制流量？" : "确认删除所选流量记录？"}
        description={
          deleteDialog?.mode === "task"
            ? "将清理该任务下的普通录制流量记录；已绑定到漏洞线索的不可变证据快照与 Blob 引用不受影响。"
            : `将删除选中的 ${deleteDialog?.mode === "ids" ? deleteDialog.ids.length : 0} 条普通流量记录；已绑定到漏洞的证据不受影响。`
        }
        confirmLabel="确认删除"
        tone="danger"
        busy={busy}
        onConfirm={() => void executeDelete()}
        onClose={() => setDeleteDialog(null)}
      />
    </div>
  );
}
