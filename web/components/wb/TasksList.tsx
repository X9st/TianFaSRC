"use client";

import { ArrowRight, Crosshair, Loader2, Pause, Play, Plus, Search } from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";
import { api, redirectToLogin } from "../../lib/api";
import Rail from "./Rail";
import type { ApiUser, Task } from "./types";
import { fmtRelative, taskMeta } from "./format";

const POLICY: Record<string, string> = {
  autonomous: "自主执行",
  graded: "分级审批",
  approval: "全部审批",
};

const FILTERS: { key: string; label: string }[] = [
  { key: "all", label: "全部" },
  { key: "running", label: "运行中" },
  { key: "paused", label: "已暂停" },
  { key: "draft", label: "草稿" },
  { key: "completed", label: "已完成" },
  { key: "failed", label: "失败" },
];

export default function TasksList() {
  const [tasks, setTasks] = useState<Task[]>([]);
  const [me, setMe] = useState<ApiUser | null>(null);
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [query, setQuery] = useState("");
  const [status, setStatus] = useState("all");
  const [selected, setSelected] = useState<Set<string>>(new Set());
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
    const params = new URLSearchParams(window.location.search);
    const id = params.get("id");
    if (id) window.location.replace(`/task/?id=${encodeURIComponent(id)}`);
    if (params.get("new") === "1") window.location.replace("/tasks/new/");
  }, []);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setTasks(await api<Task[]>("/tasks?limit=100"));
      setError("");
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "加载任务失败";
      setError(message);
      if ((cause as Error & { status?: number }).status === 401) redirectToLogin();
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const visible = useMemo(() => {
    const value = query.trim().toLowerCase();
    return tasks
      .filter((task) => (status === "all" ? true : task.status === status))
      .filter((task) =>
        value ? `${task.title} ${task.description}`.toLowerCase().includes(value) : true,
      )
      .sort((a, b) => (a.updated_at < b.updated_at ? 1 : -1));
  }, [tasks, query, status]);

  const counts = useMemo(() => {
    const map: Record<string, number> = { all: tasks.length };
    for (const task of tasks) map[task.status] = (map[task.status] ?? 0) + 1;
    return map;
  }, [tasks]);

  const isAdmin = me?.role === "admin";
  const canWrite = me?.role === "admin" || me?.role === "operator";
  const allVisibleSelected = visible.length > 0 && visible.every((task) => selected.has(task.id));

  function toggle(id: string) {
    setSelected((prior) => {
      const next = new Set(prior);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  function toggleAll() {
    setSelected((prior) => {
      if (allVisibleSelected) {
        const next = new Set(prior);
        for (const task of visible) next.delete(task.id);
        return next;
      }
      const next = new Set(prior);
      for (const task of visible) next.add(task.id);
      return next;
    });
  }

  async function bulk(action: "pause" | "resume" | "cancel") {
    const ids = [...selected];
    if (ids.length === 0) return;
    const verb = action === "pause" ? "暂停" : action === "resume" ? "恢复" : "取消";
    if (!window.confirm(`将${verb} ${ids.length} 个任务。继续？`)) return;
    setBusy(true);
    setError("");
    setNotice("");
    let ok = 0;
    let fail = 0;
    for (const id of ids) {
      try {
        await api(`/tasks/${id}:${action}`, { method: "POST" });
        ok += 1;
      } catch {
        fail += 1;
      }
    }
    setBusy(false);
    setSelected(new Set());
    await load();
    setNotice(fail === 0 ? `已${verb} ${ok} 个任务` : `${ok} 个成功，${fail} 个失败`);
  }

  function toggleTheme() {
    setTheme((prior) => {
      const next = prior === "dark" ? "light" : "dark";
      localStorage.setItem("wb-theme", next);
      return next;
    });
  }

  return (
    <div className="wb-root" data-theme={theme}>
      <Rail active="tasks" isAdmin={isAdmin} theme={theme} onToggleTheme={toggleTheme} />

      <div className="wb-main">
        <header className="wb-taskbar">
          <span className="wb-icon-btn" aria-hidden="true">
            <Crosshair size={17} strokeWidth={1.75} />
          </span>
          <div className="wb-task-title">
            <h1>挖掘任务</h1>
            <span className="wb-task-id">{tasks.length} 个</span>
          </div>
          <span className="wb-badge run">{counts.running ?? 0} 运行中</span>
          <span className="wb-badge ghost">{counts.paused ?? 0} 已暂停</span>
          <div className="wb-taskbar-spacer" />
          {canWrite && (
            <a className="wb-btn primary" href="/tasks/new/">
              <Plus size={14} /> 新建任务
            </a>
          )}
        </header>

        {error && <div className="wb-error" role="alert">{error}</div>}
        {notice && <div className="wb-notice" role="status">{notice}</div>}

        <div className="wb-list-toolbar">
          <div className="wb-chips" style={{ marginBottom: 0 }}>
            {FILTERS.map((item) => (
              <button
                key={item.key}
                className={`wb-chip${status === item.key ? " is-active" : ""}`}
                onClick={() => setStatus(item.key)}
              >
                {item.label}
                {counts[item.key] ? <span className="wb-chip-count">{counts[item.key]}</span> : null}
              </button>
            ))}
          </div>
          <span className="wb-spacer" />
          <label className="wb-search">
            <Search size={13} />
            <input
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              placeholder="搜索标题或描述"
              aria-label="搜索任务"
            />
          </label>
        </div>

        {selected.size > 0 && (
          <div className="wb-bulkbar">
            <span>已选 {selected.size} 个</span>
            <button className="wb-btn sm" disabled={busy} onClick={() => void bulk("pause")}>
              <Pause size={12} /> 暂停
            </button>
            <button className="wb-btn sm" disabled={busy} onClick={() => void bulk("resume")}>
              <Play size={12} /> 恢复
            </button>
            <button className="wb-btn sm ghost" disabled={busy} onClick={() => setSelected(new Set())}>
              清除选择
            </button>
          </div>
        )}

        <div className="wb-table-wrap">
          {loading && (
            <div className="wb-empty">
              <Loader2 size={16} className="wb-spin" /> 正在加载任务…
            </div>
          )}

          {!loading && visible.length === 0 && (
            <div className="wb-empty" style={{ padding: "64px 16px" }}>
              <Crosshair size={24} style={{ margin: "0 auto 10px", opacity: 0.4 }} />
              <strong>{tasks.length === 0 ? "还没有任务" : "没有匹配的任务"}</strong>
              {tasks.length === 0 ? "新建一个任务，让 Planner 开始规划。" : "调整筛选条件或清空搜索。"}
              {tasks.length === 0 && canWrite && (
                <div style={{ marginTop: 16 }}>
                  <a className="wb-btn primary" href="/tasks/new/">
                    <Plus size={14} /> 新建任务
                  </a>
                </div>
              )}
            </div>
          )}

          {!loading && visible.length > 0 && (
            <div className="wb-table" role="table" aria-label="任务列表">
              <div className="wb-table-head" role="row">
                <span className="wb-check-cell">
                  <input
                    type="checkbox"
                    checked={allVisibleSelected}
                    onChange={toggleAll}
                    aria-label="全选"
                  />
                </span>
                <span role="columnheader">任务</span>
                <span role="columnheader">状态</span>
                <span role="columnheader">策略</span>
                <span role="columnheader">截止</span>
                <span role="columnheader">更新</span>
                <span role="columnheader" />
              </div>

              {visible.map((task) => {
                const meta = taskMeta(task.status);
                return (
                  <div className="wb-table-row" role="row" key={task.id}>
                    <span className="wb-check-cell">
                      <input
                        type="checkbox"
                        checked={selected.has(task.id)}
                        onChange={() => toggle(task.id)}
                        aria-label={`选择任务 ${task.title}`}
                      />
                    </span>
                    <a className="wb-cell-main" href={`/task/?id=${encodeURIComponent(task.id)}`}>
                      <span className="wb-cell-title">{task.title}</span>
                      <span className="wb-cell-sub">{task.description || "暂无说明"}</span>
                    </a>
                    <span>
                      <span className={`wb-badge ${meta.tone}`}>{meta.label}</span>
                    </span>
                    <span className="wb-cell-dim">{POLICY[task.policy_mode] ?? task.policy_mode}</span>
                    <span className="wb-cell-dim">
                      {task.deadline_at ? new Date(task.deadline_at).toLocaleDateString("zh-CN") : "—"}
                    </span>
                    <span className="wb-cell-dim">{fmtRelative(task.updated_at)}</span>
                    <span className="wb-cell-actions">
                      <a
                        className="wb-icon-btn"
                        href={`/task/?id=${encodeURIComponent(task.id)}`}
                        title="打开工作台"
                        aria-label={`打开 ${task.title} 的工作台`}
                      >
                        <ArrowRight size={14} />
                      </a>
                    </span>
                  </div>
                );
              })}
            </div>
          )}
        </div>

        <footer className="wb-statusbar">
          <span className="wb-item"><span className="wb-mono">{tasks.length}</span> 个任务</span>
          <span className="wb-sep" />
          <span className="wb-item"><span className="wb-mono">{counts.running ?? 0}</span> 运行中</span>
          <span className="wb-sep" />
          <span className="wb-item"><span className="wb-mono">{counts.paused ?? 0}</span> 已暂停</span>
          <span className="wb-spacer" />
          <span className="wb-item">点击行进入工作台 · 齿轮进高级配置</span>
        </footer>
      </div>
    </div>
  );
}
