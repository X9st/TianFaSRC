"use client";

import { Boxes, Loader2, Plus, Search, Table2, Waypoints, X } from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";
import { api, redirectToLogin } from "../../lib/api";
import Rail from "./Rail";
import type { ApiUser, Asset, AssetEdge, AssetGraph, Task } from "./types";
import { fmtRelative } from "./format";

const KINDS = [
  { value: "root_domain", label: "根域名" },
  { value: "subdomain", label: "子域名" },
  { value: "ip", label: "IP" },
  { value: "service", label: "服务" },
  { value: "application", label: "应用" },
  { value: "endpoint", label: "端点" },
  { value: "company", label: "公司" },
];

const KIND_COLOR: Record<string, string> = {
  company: "var(--wb-muted)",
  root_domain: "var(--wb-accent)",
  subdomain: "var(--wb-accent)",
  service: "var(--wb-info)",
  application: "var(--wb-planner)",
  endpoint: "var(--wb-planner)",
  ip: "var(--wb-warn)",
};

type Positioned = { asset: Asset; x: number; y: number };

export default function Assets() {
  const [assets, setAssets] = useState<Asset[]>([]);
  const [graph, setGraph] = useState<AssetGraph | null>(null);
  const [tasks, setTasks] = useState<Task[]>([]);
  const [me, setMe] = useState<ApiUser | null>(null);
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [view, setView] = useState<"table" | "graph">("table");
  const [kind, setKind] = useState("all");
  const [query, setQuery] = useState("");
  const [selected, setSelected] = useState<Asset | null>(null);
  const [creating, setCreating] = useState(false);
  const [form, setForm] = useState({ kind: "root_domain", value: "", parent: "", task: "" });
  const [linkTask, setLinkTask] = useState("");
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  useEffect(() => {
    const saved = localStorage.getItem("wb-theme");
    if (saved === "light" || saved === "dark") setTheme(saved);
    api<ApiUser>("/me")
      .then(setMe)
      .catch((cause: Error & { status?: number }) => {
        if (cause.status === 401) redirectToLogin();
      });
  }, []);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [list, graphData, taskList] = await Promise.all([
        api<Asset[]>("/assets?limit=200"),
        api<AssetGraph>("/assets/graph").catch(() => null),
        api<Task[]>("/tasks?limit=100").catch(() => [] as Task[]),
      ]);
      setAssets(list);
      setGraph(graphData);
      setTasks(taskList);
      setError("");
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "加载资产失败";
      setError(message);
      if ((cause as Error & { status?: number }).status === 401) redirectToLogin();
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const kinds = useMemo(() => {
    const set = new Set(assets.map((item) => item.kind));
    return ["all", ...Array.from(set)];
  }, [assets]);

  const visible = useMemo(() => {
    const value = query.trim().toLowerCase();
    return assets
      .filter((item) => (kind === "all" ? true : item.kind === kind))
      .filter((item) =>
        value
          ? `${item.display_value} ${item.canonical_key}`.toLowerCase().includes(value)
          : true,
      );
  }, [assets, kind, query]);

  async function create() {
    if (!form.value.trim() || busy) return;
    setBusy(true);
    setError("");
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
      setNotice("资产已保存");
      setForm({ kind: "root_domain", value: "", parent: "", task: "" });
      setCreating(false);
      await load();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "保存资产失败");
    } finally {
      setBusy(false);
    }
  }

  async function link() {
    if (!selected || !linkTask || busy) return;
    setBusy(true);
    setError("");
    try {
      await api(`/tasks/${linkTask}/assets`, {
        method: "POST",
        body: JSON.stringify({ asset_id: selected.id }),
      });
      setNotice("已关联到任务");
      await load();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "关联失败");
    } finally {
      setBusy(false);
    }
  }

  function toggleTheme() {
    setTheme((prior) => {
      const next = prior === "dark" ? "light" : "dark";
      localStorage.setItem("wb-theme", next);
      return next;
    });
  }

  const isAdmin = me?.role === "admin";
  const canWrite = me?.role === "admin" || me?.role === "operator";

  return (
    <div className="wb-root" data-theme={theme}>
      <Rail active="assets" isAdmin={isAdmin} theme={theme} onToggleTheme={toggleTheme} />

      <div className="wb-main">
        <header className="wb-taskbar">
          <span className="wb-icon-btn" aria-hidden="true">
            <Boxes size={17} strokeWidth={1.75} />
          </span>
          <div className="wb-task-title">
            <h1>资产库</h1>
            <span className="wb-task-id">{assets.length} 个</span>
          </div>
          <div className="wb-taskbar-spacer" />
          <div className="wb-chips" style={{ marginBottom: 0 }}>
            <button className={`wb-chip${view === "table" ? " is-active" : ""}`} onClick={() => setView("table")}>
              <Table2 size={12} style={{ display: "inline", marginRight: 4 }} />表格
            </button>
            <button className={`wb-chip${view === "graph" ? " is-active" : ""}`} onClick={() => setView("graph")}>
              <Waypoints size={12} style={{ display: "inline", marginRight: 4 }} />图
            </button>
          </div>
          {canWrite && (
            <button className="wb-btn primary" onClick={() => setCreating((value) => !value)}>
              <Plus size={13} /> 新增资产
            </button>
          )}
        </header>

        {error && <div className="wb-error" role="alert">{error}</div>}
        {notice && <div className="wb-notice" role="status">{notice}</div>}

        {creating && (
          <div className="wb-asset-form">
            <select value={form.kind} onChange={(event) => setForm({ ...form, kind: event.target.value })} aria-label="资产类型">
              {KINDS.map((item) => (
                <option key={item.value} value={item.value}>{item.label}</option>
              ))}
            </select>
            <input
              value={form.value}
              onChange={(event) => setForm({ ...form, value: event.target.value })}
              placeholder="例如 app.example.com 或 https://app.example.com/api"
              aria-label="资产值"
              autoFocus
            />
            <select value={form.parent} onChange={(event) => setForm({ ...form, parent: event.target.value })} aria-label="父资产">
              <option value="">无父资产</option>
              {assets.map((item) => (
                <option key={item.id} value={item.id}>{item.display_value}</option>
              ))}
            </select>
            <select value={form.task} onChange={(event) => setForm({ ...form, task: event.target.value })} aria-label="来源任务">
              <option value="">无来源任务</option>
              {tasks.map((item) => (
                <option key={item.id} value={item.id}>{item.title}</option>
              ))}
            </select>
            <button className="wb-btn primary sm" disabled={busy || !form.value.trim()} onClick={() => void create()}>
              {busy ? "保存中…" : "保存"}
            </button>
            <button className="wb-btn sm ghost" onClick={() => setCreating(false)}>取消</button>
          </div>
        )}

        <div className="wb-list-toolbar">
          <div className="wb-chips" style={{ marginBottom: 0 }}>
            {kinds.map((item) => (
              <button
                key={item}
                className={`wb-chip${kind === item ? " is-active" : ""}`}
                onClick={() => setKind(item)}
              >
                {item === "all" ? "全部" : item}
                <span className="wb-chip-count">
                  {item === "all" ? assets.length : assets.filter((asset) => asset.kind === item).length}
                </span>
              </button>
            ))}
          </div>
          <span className="wb-spacer" />
          <label className="wb-search">
            <Search size={13} />
            <input
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              placeholder="搜索资产值或规范化键"
              aria-label="搜索资产"
            />
          </label>
        </div>

        <div className="wb-asset-body">
          <div className="wb-asset-main">
            {loading && (
              <div className="wb-empty">
                <Loader2 size={16} className="wb-spin" /> 正在加载资产…
              </div>
            )}

            {!loading && assets.length === 0 && (
              <div className="wb-empty" style={{ padding: "64px 16px" }}>
                <Boxes size={24} style={{ margin: "0 auto 10px", opacity: 0.4 }} />
                <strong>还没有资产</strong>
                任务运行时会自动登记资产，也可以手动新增。
              </div>
            )}

            {!loading && assets.length > 0 && view === "table" && (
              <div className="wb-table wb-asset-table">
                <div className="wb-asset-head">
                  <span>类型</span>
                  <span>值</span>
                  <span>来源任务</span>
                  <span>置信度</span>
                  <span>最近出现</span>
                </div>
                {visible.map((item) => (
                  <button
                    className={`wb-asset-row${selected?.id === item.id ? " is-active" : ""}`}
                    key={item.id}
                    onClick={() => setSelected(item)}
                  >
                    <span>
                      <span className="wb-kind" style={{ color: KIND_COLOR[item.kind] ?? "var(--wb-muted)" }}>
                        {item.kind}
                      </span>
                    </span>
                    <span className="wb-asset-value">{item.display_value}</span>
                    <span className="wb-cell-dim">
                      {tasks.find((task) => task.id === item.source_task_id)?.title ?? "—"}
                    </span>
                    <span className="wb-cell-dim">{Math.round(item.confidence * 100)}%</span>
                    <span className="wb-cell-dim">{fmtRelative(item.last_seen_at)}</span>
                  </button>
                ))}
                {visible.length === 0 && <p className="wb-empty">没有匹配的资产。</p>}
              </div>
            )}

            {!loading && assets.length > 0 && view === "graph" && (
              <GraphView graph={graph} selectedId={selected?.id ?? null} onSelect={setSelected} />
            )}
          </div>

          {selected && (
            <aside className="wb-asset-detail" aria-label="资产详情">
              <div className="wb-asset-detail-head">
                <span className="wb-kind" style={{ color: KIND_COLOR[selected.kind] ?? "var(--wb-muted)" }}>
                  {selected.kind}
                </span>
                <span className="wb-spacer" />
                <button className="wb-icon-btn" onClick={() => setSelected(null)} aria-label="关闭详情">
                  <X size={14} />
                </button>
              </div>
              <h3 className="wb-asset-detail-title">{selected.display_value}</h3>
              <dl className="wb-meta-grid">
                <dt>规范化键</dt>
                <dd>{selected.canonical_key}</dd>
                <dt>置信度</dt>
                <dd>{Math.round(selected.confidence * 100)}%</dd>
                <dt>最近出现</dt>
                <dd>{new Date(selected.last_seen_at).toLocaleString("zh-CN")}</dd>
                <dt>来源任务</dt>
                <dd>{tasks.find((task) => task.id === selected.source_task_id)?.title ?? "—"}</dd>
                <dt>父资产</dt>
                <dd>{assets.find((item) => item.id === selected.parent_id)?.display_value ?? "—"}</dd>
              </dl>

              {canWrite && (
                <>
                  <h4 className="wb-asset-detail-sec">关联到任务</h4>
                  <div className="wb-asset-link">
                    <select value={linkTask} onChange={(event) => setLinkTask(event.target.value)} aria-label="选择任务">
                      <option value="">选择任务</option>
                      {tasks.map((task) => (
                        <option key={task.id} value={task.id}>{task.title}</option>
                      ))}
                    </select>
                    <button className="wb-btn sm" disabled={!linkTask || busy} onClick={() => void link()}>
                      关联
                    </button>
                  </div>
                </>
              )}
            </aside>
          )}
        </div>

        <footer className="wb-statusbar">
          <span className="wb-item"><span className="wb-mono">{assets.length}</span> 个资产</span>
          <span className="wb-sep" />
          <span className="wb-item"><span className="wb-mono">{kinds.length - 1}</span> 种类型</span>
          <span className="wb-spacer" />
          <span className="wb-item">点击行或节点查看详情</span>
        </footer>
      </div>
    </div>
  );
}

function GraphView({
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
    return <div className="wb-empty">还没有可绘制的资产关系。</div>;
  }

  return (
    <div className="wb-graph-wrap">
      <svg
        className="wb-graph"
        viewBox={`0 0 ${layout.width} ${layout.height}`}
        width={layout.width}
        height={layout.height}
        role="img"
        aria-label="资产关系图"
      >
        {layout.edges.map((edge, index) => (
          <path
            key={index}
            d={`M ${edge.from.x} ${edge.from.y + 28} C ${edge.from.x} ${edge.from.y + 56}, ${edge.to.x} ${edge.to.y - 28}, ${edge.to.x} ${edge.to.y}`}
            fill="none"
            stroke="var(--wb-border-strong)"
            strokeWidth={1}
          />
        ))}
        {layout.nodes.map((node) => {
          const active = selectedId === node.asset.id;
          const color = KIND_COLOR[node.asset.kind] ?? "var(--wb-muted)";
          const label =
            node.asset.display_value.length > 26
              ? `${node.asset.display_value.slice(0, 25)}…`
              : node.asset.display_value;
          return (
            <g
              key={node.asset.id}
              transform={`translate(${node.x - 100}, ${node.y})`}
              className="wb-graph-node"
              onClick={() => onSelect(node.asset)}
              role="button"
              tabIndex={0}
              onKeyDown={(event) => {
                if (event.key === "Enter" || event.key === " ") onSelect(node.asset);
              }}
            >
              <rect
                width={200}
                height={28}
                rx={6}
                fill={active ? "var(--wb-accent-weak)" : "var(--wb-elevated)"}
                stroke={active ? "var(--wb-accent)" : "var(--wb-border)"}
              />
              <circle cx={12} cy={14} r={3.5} fill={color} />
              <text x={24} y={18} fontSize={11} fill="var(--wb-text)">
                {label}
              </text>
            </g>
          );
        })}
      </svg>
    </div>
  );
}

function buildLayout(graph: AssetGraph | null): {
  nodes: (Positioned & { depth: number })[];
  edges: { from: Positioned; to: Positioned }[];
  width: number;
  height: number;
} {
  if (!graph || graph.nodes.length === 0) {
    return { nodes: [], edges: [], width: 320, height: 200 };
  }
  const byId = new Map(graph.nodes.map((node) => [node.id, node]));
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
  for (const node of graph.nodes) {
    if (node.parent_id) attach(node.parent_id, node.id);
  }

  const roots = graph.nodes.filter((node) => !parent.has(node.id));
  const positions = new Map<string, Positioned & { depth: number }>();
  let cursor = 0;
  let maxDepth = 0;

  function walk(id: string, depth: number, seen: Set<string>) {
    if (seen.has(id)) return;
    seen.add(id);
    maxDepth = Math.max(maxDepth, depth);
    const kids = (children.get(id) ?? []).filter((kid) => byId.has(kid));
    if (kids.length === 0) {
      positions.set(id, { asset: byId.get(id)!, x: cursor * 220 + 110, y: depth * 96 + 20, depth });
      cursor += 1;
      return;
    }
    const start = cursor;
    for (const kid of kids) walk(kid, depth + 1, seen);
    const end = cursor;
    positions.set(id, {
      asset: byId.get(id)!,
      x: ((start + Math.max(start, end - 1)) / 2) * 220 + 110,
      y: depth * 96 + 20,
      depth,
    });
  }

  const seen = new Set<string>();
  for (const root of roots) walk(root.id, 0, seen);

  const nodes = Array.from(positions.values());
  const edges: { from: Positioned; to: Positioned }[] = [];
  for (const [childId, parentId] of parent) {
    const from = positions.get(parentId);
    const to = positions.get(childId);
    if (from && to) edges.push({ from, to });
  }

  const width = Math.max(320, cursor * 220 + 120);
  const height = Math.max(200, (maxDepth + 1) * 96 + 40);
  return { nodes, edges, width, height };
}
