"use client";

import {
  Crosshair,
  Filter,
  GitBranch,
  Layers,
  RefreshCw,
  Search,
  ShieldAlert,
  ZoomIn,
  ZoomOut,
} from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";
import { api, type Graph } from "@/lib/api";
import type { Detail, Finding, Intent, Traffic } from "./types";
import { Badge } from "@/components/ui/Badge";
import { cn } from "@/components/ui/cn";

type DualGraphCanvasProps = {
  taskId: string;
  detail: Detail | null;
  intents: Intent[];
  findings: Finding[];
  traffic: Traffic[];
  onDispatchEndpoint: (endpoint: string) => void;
};

type LayoutNode = {
  id: string;
  kind: string;
  state: string;
  summary: string;
  col: number;
  x: number;
  y: number;
};

const COL_TITLES = ["目标 / 锚点", "探索方向 (Intent)", "观察事实 (Fact)", "漏洞与结论 (Finding)"];

function colForKind(kind: string): number {
  switch (kind) {
    case "goal":
    case "anchor":
      return 0;
    case "intent":
    case "todo":
      return 1;
    case "fact":
      return 2;
    case "finding":
    case "digest":
    default:
      return 3;
  }
}

function colorForNode(kind: string, state: string): string {
  if (kind === "finding" || state === "verified" || state === "confirmed") return "#ef4444";
  if (state === "running" || state === "leased") return "#2dd4bf";
  if (state === "blocked" || state === "exhausted") return "#f59e0b";
  if (kind === "fact" && state === "confirmed") return "#10b981";
  return "#64748b";
}

export default function DualGraphCanvas({
  taskId,
  detail,
  intents,
  findings,
  traffic,
  onDispatchEndpoint,
}: DualGraphCanvasProps) {
  const [graph, setGraph] = useState<Graph | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [kindFilter, setKindFilter] = useState<string>("all");
  const [query, setQuery] = useState("");
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [zoom, setZoom] = useState(1);

  const loadGraph = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const data = await api<Graph>(`/tasks/${encodeURIComponent(taskId)}/graph`);
      setGraph(data);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "加载双图血缘失败");
    } finally {
      setLoading(false);
    }
  }, [taskId]);

  useEffect(() => {
    void loadGraph();
  }, [loadGraph]);

  const surfaceHosts = useMemo(() => {
    const byHost = new Map<
      string,
      Map<string, { path: string; fullUrl: string; hits: number; status: number; hasFinding: boolean; anchored: boolean }>
    >();

    const ensure = (rawUrl: string) => {
      try {
        const u = new URL(rawUrl.includes("://") ? rawUrl : `http://${rawUrl}`);
        const host = u.host;
        const p = u.pathname || "/";
        if (!byHost.has(host)) byHost.set(host, new Map());
        const hostMap = byHost.get(host)!;
        if (!hostMap.has(p)) {
          hostMap.set(p, {
            path: p,
            fullUrl: `${u.protocol}//${u.host}${p}`,
            hits: 0,
            status: 0,
            hasFinding: false,
            anchored: false,
          });
        }
        return hostMap.get(p)!;
      } catch {
        return null;
      }
    };

    for (const anchor of graph?.anchors ?? []) {
      const item = ensure(anchor.asset_value);
      if (item) item.anchored = true;
    }
    for (const t of traffic) {
      const item = ensure(t.url);
      if (item) {
        item.hits += 1;
        item.status = t.status_code;
      }
    }
    for (const f of findings) {
      const item = ensure(f.location);
      if (item) item.hasFinding = true;
    }

    return Array.from(byHost.entries()).map(([host, pathsMap]) => ({
      host,
      endpoints: Array.from(pathsMap.values()).sort(
        (a, b) => Number(b.hasFinding) - Number(a.hasFinding) || b.hits - a.hits,
      ),
    }));
  }, [graph, traffic, findings]);

  const { layoutNodes, visibleEdges, width, height } = useMemo(() => {
    const rawNodes = [...(graph?.nodes ?? [])];
    const existingIds = new Set(rawNodes.map((n) => n.id));
    for (const goal of detail?.goals ?? []) {
      if (!existingIds.has(goal.id)) {
        rawNodes.unshift({ id: goal.id, kind: "goal", state: goal.state, summary: goal.text });
        existingIds.add(goal.id);
      }
    }
    for (const intent of intents) {
      if (!existingIds.has(intent.id)) {
        rawNodes.push({ id: intent.id, kind: "intent", state: intent.status, summary: intent.objective });
        existingIds.add(intent.id);
      }
    }

    const q = query.trim().toLowerCase();
    const filtered = rawNodes
      .filter((n) => (kindFilter === "all" ? true : n.kind === kindFilter))
      .filter((n) => (!q ? true : n.summary.toLowerCase().includes(q) || n.id.toLowerCase().includes(q)))
      .slice(0, 120);

    const cols: typeof filtered[] = [[], [], [], []];
    for (const n of filtered) {
      cols[colForKind(n.kind)].push(n);
    }

    const colWidth = 250;
    const rowHeight = 66;
    const placed: LayoutNode[] = [];
    const byId = new Map<string, LayoutNode>();

    cols.forEach((colItems, colIdx) => {
      colItems.forEach((item, rowIdx) => {
        const ln: LayoutNode = {
          id: item.id,
          kind: item.kind,
          state: item.state,
          summary: item.summary,
          col: colIdx,
          x: 24 + colIdx * colWidth,
          y: 52 + rowIdx * rowHeight,
        };
        placed.push(ln);
        byId.set(ln.id, ln);
      });
    });

    const edges: { from: LayoutNode; to: LayoutNode; kind: string }[] = [];
    for (const e of graph?.edges ?? []) {
      const from = byId.get(e.from_node_id);
      const to = byId.get(e.to_node_id);
      if (from && to) edges.push({ from, to, kind: e.kind });
    }
    for (const intent of intents) {
      const g = byId.get(intent.goal_id);
      const i = byId.get(intent.id);
      if (g && i && !edges.some((e) => e.from.id === g.id && e.to.id === i.id)) {
        edges.push({ from: g, to: i, kind: "decomposes" });
      }
    }
    for (const n of graph?.nodes ?? []) {
      if (n.source_intent_id) {
        const src = byId.get(n.source_intent_id);
        const dst = byId.get(n.id);
        if (src && dst && !edges.some((e) => e.from.id === src.id && e.to.id === dst.id)) {
          edges.push({ from: src, to: dst, kind: "yields" });
        }
      }
    }

    const maxRows = Math.max(4, ...cols.map((c) => c.length));
    return {
      layoutNodes: placed,
      visibleEdges: edges,
      width: 24 + 4 * colWidth,
      height: Math.max(380, 72 + maxRows * rowHeight),
    };
  }, [graph, detail, intents, kindFilter, query]);

  const selectedNode = useMemo(
    () => layoutNodes.find((n) => n.id === selectedId) ?? null,
    [layoutNodes, selectedId],
  );

  const lineage = useMemo(() => {
    if (!selectedId) return { upstream: [] as LayoutNode[], downstream: [] as LayoutNode[], anchors: [] as string[] };
    const up = visibleEdges.filter((e) => e.to.id === selectedId).map((e) => e.from);
    const down = visibleEdges.filter((e) => e.from.id === selectedId).map((e) => e.to);
    const anchors = (graph?.anchors ?? [])
      .filter((a) => a.node_id === selectedId)
      .map((a) => `${a.asset_kind}: ${a.asset_value}`);
    return { upstream: up, downstream: down, anchors };
  }, [selectedId, visibleEdges, graph]);

  const totalEndpoints = surfaceHosts.reduce((acc, h) => acc + h.endpoints.length, 0);

  return (
    <div className="mx-auto max-w-[1280px] space-y-4 p-5">
      {/* Header Toolbar */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] px-4 py-3 shadow-[var(--tf-highlight)]">
        <div className="flex flex-wrap items-center gap-2.5">
          <Badge tone="accent" dot>
            双图血缘画布
          </Badge>
          <span className="text-[12px] text-[var(--tf-text-secondary)] tabular-nums">
            客观资产端点 <b className="text-[var(--tf-text)]">{totalEndpoints}</b> · 推理节点{" "}
            <b className="text-[var(--tf-text)]">{layoutNodes.length}</b> · 因果边{" "}
            <b className="text-[var(--tf-text)]">{visibleEdges.length}</b>
          </span>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <div className="relative flex items-center">
            <Search size={13} className="pointer-events-none absolute left-2.5 text-[var(--tf-text-muted)]" />
            <input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="搜索节点或 #ID…"
              className="h-7.5 w-[170px] rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] pr-2.5 pl-7 text-[12px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent-border)]"
            />
          </div>

          <div className="relative flex items-center">
            <Filter size={12} className="pointer-events-none absolute left-2.5 text-[var(--tf-text-muted)]" />
            <select
              value={kindFilter}
              onChange={(e) => setKindFilter(e.target.value)}
              aria-label="节点类型筛选"
              className="h-7.5 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] pr-2.5 pl-7 text-[12px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent-border)]"
            >
              <option value="all">全部节点</option>
              <option value="goal">目标 (Goal)</option>
              <option value="intent">方向 (Intent)</option>
              <option value="fact">事实 (Fact)</option>
              <option value="finding">漏洞 (Finding)</option>
            </select>
          </div>

          <div className="flex items-center rounded-lg border border-[var(--tf-border)] bg-[var(--tf-canvas)] p-0.5">
            <button
              type="button"
              onClick={() => setZoom((z) => Math.max(0.65, Number((z - 0.15).toFixed(2))))}
              title="缩小画布"
              className="flex h-6.5 w-6.5 items-center justify-center rounded text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
            >
              <ZoomOut size={13} />
            </button>
            <span className="tf-mono px-1.5 text-[11px] text-[var(--tf-text-muted)] tabular-nums">
              {Math.round(zoom * 100)}%
            </span>
            <button
              type="button"
              onClick={() => setZoom((z) => Math.min(1.45, Number((z + 0.15).toFixed(2))))}
              title="放大画布"
              className="flex h-6.5 w-6.5 items-center justify-center rounded text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
            >
              <ZoomIn size={13} />
            </button>
          </div>

          <button
            type="button"
            onClick={() => void loadGraph()}
            disabled={loading}
            className="inline-flex h-7.5 items-center gap-1.5 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface-2)] px-2.5 text-[12px] font-medium text-[var(--tf-text)] transition hover:border-[var(--tf-accent-border)] hover:text-[var(--tf-accent)] disabled:opacity-50"
          >
            <RefreshCw size={12} className={cn(loading && "animate-spin")} />
            刷新
          </button>
        </div>
      </div>

      {error && (
        <div className="rounded-xl border border-[var(--tf-danger-border)] bg-[var(--tf-danger-soft)] px-4 py-2.5 text-[12.5px] text-[var(--tf-danger)]">
          {error}
        </div>
      )}

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-[310px_minmax(0,1fr)]">
        {/* Left: Asset Surface Coverage Heatmap */}
        <section className="flex max-h-[620px] flex-col rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-4 shadow-[var(--tf-highlight)]">
          <div className="flex items-center gap-2">
            <Layers size={14} className="text-[var(--tf-accent)]" />
            <h3 className="text-[13px] font-semibold text-[var(--tf-text)]">客观资产覆盖热力树</h3>
          </div>
          <p className="mt-1 text-[11.5px] leading-relaxed text-[var(--tf-text-muted)]">
            <span className="text-[var(--tf-danger)]">● 已出漏洞</span> ·{" "}
            <span className="text-[var(--tf-success)]">● 实测已覆盖</span> ·{" "}
            <span>● 待深测</span>；点击靶心一键派发专项验证。
          </p>

          <div className="mt-3 flex-1 space-y-3 overflow-y-auto pr-1">
            {surfaceHosts.length === 0 ? (
              <div className="rounded-xl border border-dashed border-[var(--tf-border)] px-3 py-8 text-center text-[12px] text-[var(--tf-text-muted)]">
                暂无已发现资产端点。Worker 执行 <code className="tf-mono">crawl.run</code> 或{" "}
                <code className="tf-mono">http.exchange</code> 后自动点亮。
              </div>
            ) : (
              surfaceHosts.map((group) => (
                <div key={group.host} className="space-y-1.5">
                  <div className="flex items-center justify-between border-b border-[var(--tf-border)] pb-1 text-[12px] font-semibold text-[var(--tf-text)]">
                    <span className="tf-mono truncate">{group.host}</span>
                    <span className="tf-mono text-[11px] font-normal text-[var(--tf-text-muted)]">
                      {group.endpoints.length}
                    </span>
                  </div>
                  <div className="space-y-1">
                    {group.endpoints.slice(0, 45).map((ep) => {
                      const dotColor = ep.hasFinding
                        ? "bg-[var(--tf-danger)]"
                        : ep.hits > 0
                          ? "bg-[var(--tf-success)]"
                          : "bg-[var(--tf-text-muted)]";
                      return (
                        <div
                          key={ep.fullUrl}
                          className="group flex items-center gap-2 rounded-lg border border-transparent bg-[var(--tf-canvas)]/65 px-2.5 py-1.5 text-[12px] transition hover:border-[var(--tf-border-strong)] hover:bg-[var(--tf-surface-2)]"
                        >
                          <span className={cn("h-2 w-2 shrink-0 rounded-full", dotColor)} />
                          <span className="tf-mono min-w-0 flex-1 truncate text-[var(--tf-text)]" title={ep.fullUrl}>
                            {ep.path}
                          </span>
                          {ep.status > 0 && (
                            <span className="tf-mono rounded bg-[var(--tf-surface-2)] px-1.5 py-0.5 text-[10.5px] text-[var(--tf-text-secondary)]">
                              {ep.status}
                            </span>
                          )}
                          {ep.hits > 0 && (
                            <span className="tf-mono text-[10.5px] text-[var(--tf-text-muted)]">×{ep.hits}</span>
                          )}
                          <button
                            type="button"
                            title={`针对 ${ep.fullUrl} 派发专项方向`}
                            onClick={() => onDispatchEndpoint(ep.fullUrl)}
                            className="flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-[var(--tf-text-muted)] opacity-75 transition hover:bg-[var(--tf-accent-soft)] hover:text-[var(--tf-accent)] group-hover:opacity-100"
                          >
                            <Crosshair size={12} />
                          </button>
                        </div>
                      );
                    })}
                  </div>
                </div>
              ))
            )}
          </div>
        </section>

        {/* Right: Exploration Causal Lineage DAG */}
        <section className="flex flex-col rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-4 shadow-[var(--tf-highlight)]">
          <div className="mb-2.5 flex items-center gap-2">
            <GitBranch size={14} className="text-[var(--tf-planner)]" />
            <h3 className="text-[13px] font-semibold text-[var(--tf-text)]">主观推理与因果血缘图（Exploration DAG）</h3>
          </div>

          <div className="max-h-[460px] overflow-auto rounded-xl border border-[var(--tf-border)] bg-[var(--tf-canvas)] text-[var(--tf-text)]">
            <svg
              width={Math.round(width * zoom)}
              height={Math.round(height * zoom)}
              viewBox={`0 0 ${width} ${height}`}
              className="block select-none"
            >
              {COL_TITLES.map((title, idx) => (
                <text
                  key={title}
                  x={24 + idx * 250}
                  y={28}
                  fill="currentColor"
                  opacity={0.58}
                  fontSize={12}
                  fontWeight={600}
                >
                  {title}
                </text>
              ))}

              {visibleEdges.map((edge, idx) => {
                const x1 = edge.from.x + 210;
                const y1 = edge.from.y + 23;
                const x2 = edge.to.x;
                const y2 = edge.to.y + 23;
                const mx = (x1 + x2) / 2;
                const active =
                  selectedId !== null && (edge.from.id === selectedId || edge.to.id === selectedId);
                return (
                  <path
                    key={`${edge.from.id}-${edge.to.id}-${idx}`}
                    d={`M ${x1} ${y1} C ${mx} ${y1}, ${mx} ${y2}, ${x2} ${y2}`}
                    fill="none"
                    stroke={active ? "var(--tf-accent)" : "currentColor"}
                    strokeOpacity={active ? 0.95 : 0.2}
                    strokeWidth={active ? 2.2 : 1.2}
                  />
                );
              })}

              {layoutNodes.map((node) => {
                const isSelected = node.id === selectedId;
                const isNeighbor =
                  selectedId !== null &&
                  (lineage.upstream.some((n) => n.id === node.id) ||
                    lineage.downstream.some((n) => n.id === node.id));
                const stroke = colorForNode(node.kind, node.state);
                const label = node.summary.length > 24 ? node.summary.slice(0, 24) + "…" : node.summary;
                return (
                  <g
                    key={node.id}
                    transform={`translate(${node.x}, ${node.y})`}
                    onClick={() => setSelectedId((prev) => (prev === node.id ? null : node.id))}
                    className="cursor-pointer"
                  >
                    <rect
                      width={210}
                      height={46}
                      rx={9}
                      fill="var(--tf-surface)"
                      stroke={isSelected ? "var(--tf-accent)" : stroke}
                      strokeWidth={isSelected ? 2.4 : isNeighbor ? 1.8 : 1.1}
                      opacity={selectedId && !isSelected && !isNeighbor ? 0.42 : 1}
                    />
                    <circle cx={14} cy={16} r={4.5} fill={stroke} />
                    <text x={25} y={19} fill="currentColor" fontSize={10} opacity={0.68}>
                      {node.kind.toUpperCase()} · {node.state} · #{node.id.slice(0, 6)}
                    </text>
                    <text x={12} y={36} fill="currentColor" fontSize={11.5} fontWeight={500}>
                      {label || "(无摘要)"}
                    </text>
                  </g>
                );
              })}
            </svg>
          </div>

          {selectedNode ? (
            <div className="mt-3 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)]/75 p-3.5 text-[12.5px]">
              <div className="flex flex-wrap items-center gap-2">
                <ShieldAlert size={14} className="text-[var(--tf-accent)]" />
                <span className="tf-mono font-semibold text-[var(--tf-text)]">
                  [{selectedNode.kind.toUpperCase()}] #{selectedNode.id.slice(0, 8)}
                </span>
                <Badge tone="neutral">{selectedNode.state}</Badge>
              </div>
              <p className="mt-2 leading-relaxed text-[var(--tf-text)]">{selectedNode.summary}</p>

              <div className="mt-3 grid grid-cols-1 gap-3 border-t border-[var(--tf-border)] pt-3 sm:grid-cols-3">
                <div>
                  <div className="mb-1 text-[11px] font-medium text-[var(--tf-text-muted)]">
                    上游来源（{lineage.upstream.length}）
                  </div>
                  {lineage.upstream.length === 0 ? (
                    <span className="text-[11.5px] text-[var(--tf-text-muted)]">根节点</span>
                  ) : (
                    <div className="space-y-1">
                      {lineage.upstream.map((u) => (
                        <button
                          key={u.id}
                          type="button"
                          onClick={() => setSelectedId(u.id)}
                          className="block truncate text-left text-[12px] text-[var(--tf-accent)] hover:underline"
                        >
                          #{u.id.slice(0, 6)} {u.summary.slice(0, 26)}
                        </button>
                      ))}
                    </div>
                  )}
                </div>

                <div>
                  <div className="mb-1 text-[11px] font-medium text-[var(--tf-text-muted)]">
                    下游产出（{lineage.downstream.length}）
                  </div>
                  {lineage.downstream.length === 0 ? (
                    <span className="text-[11.5px] text-[var(--tf-text-muted)]">终端节点</span>
                  ) : (
                    <div className="space-y-1">
                      {lineage.downstream.map((d) => (
                        <button
                          key={d.id}
                          type="button"
                          onClick={() => setSelectedId(d.id)}
                          className="block truncate text-left text-[12px] text-[var(--tf-accent)] hover:underline"
                        >
                          #{d.id.slice(0, 6)} {d.summary.slice(0, 26)}
                        </button>
                      ))}
                    </div>
                  )}
                </div>

                <div>
                  <div className="mb-1 text-[11px] font-medium text-[var(--tf-text-muted)]">
                    锚定客观资产（{lineage.anchors.length}）
                  </div>
                  {lineage.anchors.length === 0 ? (
                    <span className="text-[11.5px] text-[var(--tf-text-muted)]">未直接锚定资产</span>
                  ) : (
                    <div className="space-y-1">
                      {lineage.anchors.map((a) => (
                        <div key={a} className="tf-mono truncate text-[11.5px] text-[var(--tf-text-secondary)]">
                          {a}
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              </div>
            </div>
          ) : (
            <p className="mt-2.5 text-[11.5px] text-[var(--tf-text-muted)]">
              点击画布中任意节点可高亮完整因果链路，并展开「上游依据 → 当前节点 → 下游结论 + 锚定客观资产」血缘名片。
            </p>
          )}
        </section>
      </div>
    </div>
  );
}
