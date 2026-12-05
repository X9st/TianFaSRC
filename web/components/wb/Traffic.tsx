"use client";

import { Activity, ChevronDown, Download, Loader2, RefreshCw, Search } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { api, redirectToLogin } from "../../lib/api";
import Rail from "./Rail";
import type { ApiUser, Task, Traffic } from "./types";
import { fmtBytes, fmtClock, fmtRelative } from "./format";

type TrafficDetail = Traffic & {
  request_headers?: Record<string, string> | null;
  response_headers?: Record<string, string> | null;
  request_body_bytes?: number;
  response_body_bytes?: number;
  request_sha256?: string;
  response_sha256?: string;
  tls?: Record<string, unknown> | null;
};

const FILTER_KEYS = [
  { key: "host", label: "Host", placeholder: "app.example.com" },
  { key: "path", label: "路径", placeholder: "/api/" },
  { key: "status_code", label: "状态码", placeholder: "200" },
  { key: "body_keyword", label: "正文关键词", placeholder: "登录失败" },
];

export default function TrafficPage() {
  const [items, setItems] = useState<Traffic[]>([]);
  const [tasks, setTasks] = useState<Task[]>([]);
  const [me, setMe] = useState<ApiUser | null>(null);
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [taskId, setTaskId] = useState("");
  const [filters, setFilters] = useState<Record<string, string>>({});
  const [draft, setDraft] = useState<Record<string, string>>({});
  const [selected, setSelected] = useState<Traffic | null>(null);
  const [detail, setDetail] = useState<TrafficDetail | null>(null);
  const [bodyPreview, setBodyPreview] = useState("");
  const [bodyLoading, setBodyLoading] = useState(false);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    const saved = localStorage.getItem("wb-theme");
    if (saved === "light" || saved === "dark") setTheme(saved);
    api<ApiUser>("/me")
      .then(setMe)
      .catch((cause: Error & { status?: number }) => {
        if (cause.status === 401) redirectToLogin();
      });
    api<Task[]>("/tasks?limit=100")
      .then(setTasks)
      .catch(() => {});
    const params = new URLSearchParams(window.location.search);
    if (params.get("task_id")) setTaskId(params.get("task_id") ?? "");
  }, []);

  const load = useCallback(async (nextTask: string, nextFilters: Record<string, string>) => {
    setLoading(true);
    try {
      const params = new URLSearchParams({ limit: "100" });
      if (nextTask) params.set("task_id", nextTask);
      for (const [key, value] of Object.entries(nextFilters)) {
        if (value.trim()) params.set(key, value.trim());
      }
      setItems(await api<Traffic[]>(`/traffic?${params}`));
      setError("");
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "加载流量失败";
      setError(message);
      if ((cause as Error & { status?: number }).status === 401) redirectToLogin();
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load(taskId, filters);
  }, [taskId, filters, load]);

  async function open(item: Traffic) {
    setSelected(item);
    setDetail(null);
    setBodyPreview("");
    setBusy(true);
    setError("");
    try {
      const full = await api<TrafficDetail>(`/traffic/${item.id}?reveal=1`).catch(() =>
        api<TrafficDetail>(`/traffic/${item.id}`),
      );
      setDetail(full);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "加载流量详情失败");
    } finally {
      setBusy(false);
    }
  }

  async function loadBody() {
    if (!selected || bodyLoading) return;
    setBodyLoading(true);
    try {
      const response = await fetch(`/api/v1/traffic/${selected.id}/body?part=response`, {
        credentials: "same-origin",
      });
      if (!response.ok) throw new Error(`读取正文失败 (${response.status})`);
      const buffer = await response.arrayBuffer();
      const slice = buffer.slice(0, 8192);
      const text = new TextDecoder("utf-8", { fatal: false }).decode(slice);
      const printable = text.replace(/[^\x09\x0A\x0D\x20-\x7E\u4e00-\u9fff]/g, "");
      setBodyPreview(
        printable.length < text.length * 0.6
          ? `[二进制内容，已截取前 ${fmtBytes(slice.byteLength)}]`
          : text + (buffer.byteLength > 8192 ? "\n\n…（已截断，下载查看完整正文）" : ""),
      );
    } catch (cause) {
      setBodyPreview(cause instanceof Error ? cause.message : "读取正文失败");
    } finally {
      setBodyLoading(false);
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

  return (
    <div className="wb-root" data-theme={theme}>
      <Rail active="traffic" isAdmin={isAdmin} theme={theme} onToggleTheme={toggleTheme} />

      <div className="wb-main">
        <header className="wb-taskbar">
          <span className="wb-icon-btn" aria-hidden="true">
            <Activity size={17} strokeWidth={1.75} />
          </span>
          <div className="wb-task-title">
            <h1>流量</h1>
            <span className="wb-task-id">{items.length} 条</span>
          </div>
          <div className="wb-taskbar-spacer" />
          <select
            className="wb-select"
            value={taskId}
            onChange={(event) => setTaskId(event.target.value)}
            aria-label="按任务筛选"
          >
            <option value="">全部任务</option>
            {tasks.map((task) => (
              <option key={task.id} value={task.id}>{task.title}</option>
            ))}
          </select>
          <button className="wb-icon-btn" onClick={() => void load(taskId, filters)} aria-label="刷新" title="刷新">
            <RefreshCw size={15} strokeWidth={1.75} />
          </button>
        </header>

        {error && <div className="wb-error" role="alert">{error}</div>}

        <div className="wb-list-toolbar">
          {FILTER_KEYS.map((item) => (
            <label className="wb-filter-field" key={item.key}>
              <span>{item.label}</span>
              <input
                value={draft[item.key] ?? ""}
                placeholder={item.placeholder}
                onChange={(event) => setDraft({ ...draft, [item.key]: event.target.value })}
                onKeyDown={(event) => {
                  if (event.key === "Enter") setFilters(draft);
                }}
                aria-label={item.label}
              />
            </label>
          ))}
          <button className="wb-btn sm" onClick={() => setFilters(draft)}>
            <Search size={12} /> 查询
          </button>
          <button
            className="wb-btn sm ghost"
            onClick={() => {
              setDraft({});
              setFilters({});
            }}
          >
            清空
          </button>
        </div>

        <div className="wb-tr-split">
          <div className="wb-tr-list">
            {loading && (
              <div className="wb-empty">
                <Loader2 size={16} className="wb-spin" /> 正在加载流量…
              </div>
            )}

            {!loading && items.length === 0 && (
              <div className="wb-empty" style={{ padding: "64px 16px" }}>
                <Activity size={24} style={{ margin: "0 auto 10px", opacity: 0.4 }} />
                <strong>还没有流量</strong>
                运行 HTTP 工具或接入记录代理后会出现在这里。
              </div>
            )}

            {!loading && items.length > 0 && (
              <div className="wb-table" style={{ minWidth: 0 }}>
                <div className="wb-tr-head">
                  <span>方法</span>
                  <span>路径</span>
                  <span>状态</span>
                  <span>响应</span>
                  <span>时间</span>
                </div>
                {items.map((item) => (
                  <button
                    className={`wb-tr-row${selected?.id === item.id ? " is-active" : ""}`}
                    key={item.id}
                    onClick={() => void open(item)}
                  >
                    <span>
                      <span className={`wb-traffic-method${item.method === "GET" ? " get" : ""}`}>{item.method}</span>
                    </span>
                    <span className="wb-traffic-path">{item.path || item.url}</span>
                    <span className={`wb-traffic-status${item.status_code >= 400 ? " bad" : ""}`}>{item.status_code}</span>
                    <span className="wb-cell-dim">{fmtBytes(item.response_bytes) || "—"}</span>
                    <span className="wb-cell-dim">{fmtRelative(item.requested_at)}</span>
                  </button>
                ))}
              </div>
            )}
          </div>

          <aside className="wb-tr-detail" aria-label="流量详情">
            {!selected && (
              <div className="wb-empty" style={{ paddingTop: 72 }}>选择左侧一条流量查看详情。</div>
            )}

            {selected && (
              <>
                <div className="wb-req-line">
                  <span className="wb-method">{selected.method}</span>
                  <span className="wb-req-path">{selected.path}</span>
                </div>
                <div className="wb-req-meta">
                  <span className={selected.status_code >= 400 ? "bad" : "ok"}>{selected.status_code}</span>
                  <span>{fmtBytes(selected.response_bytes) || "—"}</span>
                  <span>{fmtClock(selected.requested_at)}</span>
                </div>

                <dl className="wb-meta-grid">
                  <dt>URL</dt>
                  <dd>{selected.url}</dd>
                  <dt>Host</dt>
                  <dd>{selected.host}</dd>
                  <dt>远端 IP</dt>
                  <dd>{selected.remote_ip || "—"}</dd>
                  <dt>请求大小</dt>
                  <dd>{fmtBytes(selected.request_bytes) || "—"}</dd>
                  <dt>响应大小</dt>
                  <dd>{fmtBytes(selected.response_bytes) || "—"}</dd>
                  <dt>时间</dt>
                  <dd>{new Date(selected.requested_at).toLocaleString("zh-CN")}</dd>
                  {detail?.response_sha256 && (
                    <>
                      <dt>响应哈希</dt>
                      <dd>{detail.response_sha256.slice(0, 16)}…</dd>
                    </>
                  )}
                </dl>

                {busy && <p className="wb-empty">正在加载请求头…</p>}

                {detail?.request_headers && (
                  <HeaderBlock title="请求头" headers={detail.request_headers} />
                )}
                {detail?.response_headers && (
                  <HeaderBlock title="响应头" headers={detail.response_headers} />
                )}

                <div className="wb-traffic-actions">
                  <button className="wb-btn sm" disabled={bodyLoading} onClick={() => void loadBody()}>
                    {bodyLoading ? <Loader2 size={12} className="wb-spin" /> : null}
                    {bodyLoading ? "加载中…" : "预览响应正文"}
                  </button>
                  <a
                    className="wb-btn sm ghost"
                    href={`/api/v1/traffic/${selected.id}/body?part=request`}
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    <Download size={12} /> 请求体
                  </a>
                  <a
                    className="wb-btn sm ghost"
                    href={`/api/v1/traffic/${selected.id}/body?part=response`}
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    <Download size={12} /> 响应体
                  </a>
                </div>

                {bodyPreview && <pre className="wb-code wb-body-preview">{bodyPreview}</pre>}
              </>
            )}
          </aside>
        </div>

        <footer className="wb-statusbar">
          <span className="wb-item"><span className="wb-mono">{items.length}</span> 条流量</span>
          <span className="wb-sep" />
          <span className="wb-item">正文默认不加载</span>
          <span className="wb-spacer" />
          <span className="wb-item">点击查看 Header 与正文</span>
        </footer>
      </div>
    </div>
  );
}

function HeaderBlock({ title, headers }: { title: string; headers: Record<string, string> }) {
  const [open, setOpen] = useState(false);
  const entries = Object.entries(headers);
  return (
    <div className="wb-header-block">
      <button className="wb-sec-head" onClick={() => setOpen((value) => !value)}>
        <span className="wb-t">{title}（{entries.length}）</span>
        <ChevronDown className={`wb-chev${open ? "" : " collapsed-chev"}`} size={12} />
      </button>
      {open && (
        <pre className="wb-code wb-headers-pre">
          {entries.map(([key, value]) => `${key}: ${value}`).join("\n")}
        </pre>
      )}
    </div>
  );
}
