"use client";

import { CheckSquare, Inbox, Loader2, RefreshCw, ShieldCheck, X } from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";
import { api, redirectToLogin } from "../../lib/api";
import Rail from "./Rail";
import type { Approval, ApiUser, Task, ToolCall } from "./types";
import { fmtClock, fmtRelative, taskMeta, toolBrief } from "./format";

export default function Approvals() {
  const [approvals, setApprovals] = useState<Approval[]>([]);
  const [tasks, setTasks] = useState<Task[]>([]);
  const [calls, setCalls] = useState<Record<string, ToolCall>>({});
  const [me, setMe] = useState<ApiUser | null>(null);
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [filter, setFilter] = useState<"pending" | "all">("pending");
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [rejectMode, setRejectMode] = useState(false);
  const [reason, setReason] = useState("");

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
      const [list, taskList] = await Promise.all([
        api<Approval[]>("/approvals"),
        api<Task[]>("/tasks?limit=100").catch(() => [] as Task[]),
      ]);
      const ids = [...new Set(list.map((item) => item.task_id))];
      const nested = await Promise.all(
        ids.map((id) =>
          api<ToolCall[]>(`/tasks/${id}/tool-calls`).catch(() => [] as ToolCall[]),
        ),
      );
      const map: Record<string, ToolCall> = {};
      for (const call of nested.flat()) map[call.id] = call;
      setApprovals(list);
      setTasks(taskList);
      setCalls(map);
      setError("");
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "加载审批失败";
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
    const list = filter === "pending" ? approvals.filter((item) => item.status === "pending") : approvals;
    return [...list].sort((a, b) => (a.requested_at < b.requested_at ? 1 : -1));
  }, [approvals, filter]);

  useEffect(() => {
    if (visible.length === 0) {
      setSelectedId(null);
      return;
    }
    if (!selectedId || !visible.some((item) => item.id === selectedId)) {
      setSelectedId(visible[0].id);
    }
  }, [visible, selectedId]);

  const selected = visible.find((item) => item.id === selectedId) ?? null;
  const task = selected ? tasks.find((item) => item.id === selected.task_id) ?? null : null;
  const call = selected ? calls[selected.tool_call_id] ?? null : null;
  const pendingCount = approvals.filter((item) => item.status === "pending").length;
  const isAdmin = me?.role === "admin";

  async function decide(approve: boolean) {
    if (!selected || busy) return;
    if (approve && !window.confirm(`通过 ${selected.tool_name} 的审批？`)) return;
    if (!approve && !reason.trim()) {
      setRejectMode(true);
      return;
    }
    setBusy(true);
    setError("");
    try {
      await api(`/approvals/${selected.id}:${approve ? "approve" : "reject"}`, {
        method: "POST",
        body: JSON.stringify({ reason: approve ? "" : reason.trim() }),
      });
      setReason("");
      setRejectMode(false);
      await load();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "审批失败");
    } finally {
      setBusy(false);
    }
  }

  useEffect(() => {
    function onKey(event: KeyboardEvent) {
      const target = event.target as HTMLElement | null;
      const typing =
        !!target &&
        (["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName) || target.isContentEditable);
      if (event.key === "Escape") {
        setRejectMode(false);
        return;
      }
      if (typing) return;
      if (event.key === "j" || event.key === "ArrowDown") {
        event.preventDefault();
        const index = visible.findIndex((item) => item.id === selectedId);
        const next = visible[Math.min(visible.length - 1, index + 1)];
        if (next) setSelectedId(next.id);
      }
      if (event.key === "k" || event.key === "ArrowUp") {
        event.preventDefault();
        const index = visible.findIndex((item) => item.id === selectedId);
        const next = visible[Math.max(0, index - 1)];
        if (next) setSelectedId(next.id);
      }
      if ((event.key === "a" || event.key === "A") && selected?.status === "pending" && isAdmin) {
        event.preventDefault();
        void decide(true);
      }
      if ((event.key === "r" || event.key === "R") && selected?.status === "pending" && isAdmin) {
        event.preventDefault();
        setRejectMode(true);
      }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [visible, selectedId, selected, isAdmin, busy, reason]);

  function toggleTheme() {
    setTheme((prior) => {
      const next = prior === "dark" ? "light" : "dark";
      localStorage.setItem("wb-theme", next);
      return next;
    });
  }

  return (
    <div className="wb-root" data-theme={theme}>
      <Rail active="approvals" isAdmin={isAdmin} theme={theme} onToggleTheme={toggleTheme} />

      <div className="wb-main">
        <header className="wb-taskbar">
          <span className="wb-icon-btn" aria-hidden="true">
            <CheckSquare size={17} strokeWidth={1.75} />
          </span>
          <div className="wb-task-title">
            <h1>审批队列</h1>
            <span className="wb-task-id">APPROVALS</span>
          </div>
          <span className={`wb-badge ${pendingCount > 0 ? "warn" : "ghost"}`}>{pendingCount} 待处理</span>
          <div className="wb-taskbar-spacer" />
          <div className="wb-chips" style={{ marginBottom: 0 }}>
            <button
              className={`wb-chip${filter === "pending" ? " is-active" : ""}`}
              onClick={() => setFilter("pending")}
            >
              待处理
            </button>
            <button
              className={`wb-chip${filter === "all" ? " is-active" : ""}`}
              onClick={() => setFilter("all")}
            >
              全部
            </button>
          </div>
          <button className="wb-icon-btn" onClick={() => void load()} aria-label="刷新" title="刷新">
            <RefreshCw size={15} strokeWidth={1.75} />
          </button>
        </header>

        {error && <div className="wb-error" role="alert">{error}</div>}

        <div className="wb-appr-layout">
          <aside className="wb-appr-list" aria-label="审批列表">
            {loading && (
              <p className="wb-empty">
                <Loader2 size={15} className="wb-spin" /> 正在加载…
              </p>
            )}

            {!loading && visible.length === 0 && (
              <div className="wb-empty" style={{ padding: "48px 16px" }}>
                <Inbox size={22} style={{ margin: "0 auto 10px", opacity: 0.5 }} />
                <strong>队列是空的</strong>
                {filter === "pending" ? "没有待审批事项，Agent 可以继续自主执行。" : "还没有任何审批记录。"}
              </div>
            )}

            {visible.map((item) => {
              const meta = taskMeta(tasks.find((task) => task.id === item.task_id)?.status ?? "draft");
              const brief = calls[item.tool_call_id] ? toolBrief(calls[item.tool_call_id]) : null;
              return (
                <button
                  key={item.id}
                  className={`wb-appr-item${selectedId === item.id ? " is-active" : ""}`}
                  onClick={() => {
                    setSelectedId(item.id);
                    setRejectMode(false);
                    setReason("");
                  }}
                >
                  <span className={`wb-badge ${item.status === "pending" ? "warn" : item.status === "approved" ? "run" : "ghost"}`}>
                    {item.status === "pending" ? "待审批" : item.status === "approved" ? "已通过" : "已拒绝"}
                  </span>
                  <span className="wb-appr-item-main">
                    <span className="wb-appr-item-title">{item.tool_name}</span>
                    <span className="wb-appr-item-sub">
                      {brief?.method ? `${brief.method} ${brief.target}` : item.reason || item.tool_call_id.slice(0, 12)}
                    </span>
                  </span>
                  <span className="wb-appr-item-time">{fmtRelative(item.requested_at)}</span>
                  <span className="wb-tag">{meta.label}</span>
                </button>
              );
            })}
          </aside>

          <section className="wb-appr-detail" aria-label="审批详情">
            {!selected && (
              <div className="wb-empty" style={{ paddingTop: 80 }}>
                选择左侧一条审批查看详情。
              </div>
            )}

            {selected && (
              <div className="wb-appr-inner">
                <div className="wb-appr-head">
                  <span className={`wb-badge ${selected.status === "pending" ? "warn" : selected.status === "approved" ? "run" : "ghost"}`}>
                    {selected.status === "pending" ? "待审批" : selected.status === "approved" ? "已通过" : "已拒绝"}
                  </span>
                  <h2>{selected.tool_name}</h2>
                  <span className="wb-task-id">{fmtClock(selected.requested_at)} 请求</span>
                </div>

                <p className="wb-appr-desc">
                  任务「{task?.title ?? selected.task_id.slice(0, 8)}」请求执行该工具。
                  {call?.policy_reason ? ` 策略判定：${call.policy_reason}` : " 命中主动操作策略，需要人工确认。"}
                </p>

                <dl className="wb-meta-grid wb-appr-meta">
                  <dt>任务</dt>
                  <dd>{task?.title ?? selected.task_id}</dd>
                  <dt>工具调用</dt>
                  <dd>{selected.tool_call_id}</dd>
                  <dt>请求时间</dt>
                  <dd>{new Date(selected.requested_at).toLocaleString("zh-CN")}</dd>
                  <dt>等待时长</dt>
                  <dd>{fmtRelative(selected.requested_at).replace("前", "")}</dd>
                  {selected.reason && (
                    <>
                      <dt>备注</dt>
                      <dd>{selected.reason}</dd>
                    </>
                  )}
                </dl>

                {call && (
                  <>
                    <h3 className="wb-appr-sec">工具参数</h3>
                    <pre className="wb-code">{JSON.stringify(call.input ?? {}, null, 2)}</pre>
                    {call.summary && (
                      <>
                        <h3 className="wb-appr-sec">结果摘要</h3>
                        <p className="wb-appr-desc">{call.summary}</p>
                      </>
                    )}
                  </>
                )}

                {selected.status === "pending" && isAdmin && (
                  <div className="wb-appr-actions">
                    <button className="wb-btn ok" disabled={busy} onClick={() => void decide(true)}>
                      <ShieldCheck size={14} /> 通过 <span className="wb-kbd">A</span>
                    </button>
                    <button className="wb-btn danger" disabled={busy} onClick={() => setRejectMode(true)}>
                      <X size={14} /> 拒绝 <span className="wb-kbd">R</span>
                    </button>
                    {rejectMode && (
                      <div className="wb-appr-reject">
                        <input
                          autoFocus
                          value={reason}
                          onChange={(event) => setReason(event.target.value)}
                          placeholder="拒绝理由（必填，写入审计）"
                          onKeyDown={(event) => {
                            if (event.key === "Enter") void decide(false);
                            if (event.key === "Escape") setRejectMode(false);
                          }}
                        />
                        <button
                          className="wb-btn danger sm"
                          disabled={busy || !reason.trim()}
                          onClick={() => void decide(false)}
                        >
                          确认拒绝
                        </button>
                        <button className="wb-btn sm ghost" onClick={() => setRejectMode(false)}>
                          取消
                        </button>
                      </div>
                    )}
                  </div>
                )}

                {selected.status === "pending" && !isAdmin && (
                  <p className="wb-appr-desc" style={{ marginTop: 16 }}>
                    仅管理员可以审批。请让管理员处理，或等待自动过期。
                  </p>
                )}
              </div>
            )}
          </section>
        </div>

        <footer className="wb-statusbar">
          <span className="wb-item live"><span className="wb-d" />队列已连接</span>
          <span className="wb-sep" />
          <span className="wb-item">
            <span className="wb-mono">{pendingCount}</span> 待处理
          </span>
          <span className="wb-sep" />
          <span className="wb-item">
            <span className="wb-mono">{approvals.length}</span> 条记录
          </span>
          <span className="wb-spacer" />
          <span className="wb-item"><span className="wb-kbd">J</span><span className="wb-kbd">K</span> 选择 · <span className="wb-kbd">A</span> 通过 · <span className="wb-kbd">R</span> 拒绝</span>
        </footer>
      </div>
    </div>
  );
}
