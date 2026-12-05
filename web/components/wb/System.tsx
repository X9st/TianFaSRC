"use client";

import { ClipboardList, Loader2, RefreshCw, ShieldAlert } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { api, redirectToLogin } from "../../lib/api";
import Rail from "./Rail";
import type { ApiUser, Task } from "./types";
import { fmtRelative } from "./format";

type Policy = {
  global_worker_limit: number;
  blocked_tool_calls: number;
  worker_hard_limits: { model_rounds: number; tool_calls: number; tokens: number; seconds: number };
};

type Audit = {
  id: string;
  action: string;
  resource_type: string;
  resource_id?: string;
  actor: string;
  occurred_at: string;
};

type Block = {
  id: string;
  intent_id: string;
  tool: string;
  reason: string;
  summary: string;
  created_at: string;
};

type Tab = "policy" | "blocks" | "audit";

export default function System() {
  const [me, setMe] = useState<ApiUser | null>(null);
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [tab, setTab] = useState<Tab>("policy");
  const [policy, setPolicy] = useState<Policy | null>(null);
  const [audit, setAudit] = useState<Audit[]>([]);
  const [cursor, setCursor] = useState("");
  const [tasks, setTasks] = useState<Task[]>([]);
  const [taskId, setTaskId] = useState("");
  const [blocks, setBlocks] = useState<Block[]>([]);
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
  }, []);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [nextPolicy, log, taskList] = await Promise.all([
        api<Policy>("/policy"),
        api<{ items: Audit[]; next_cursor: string }>("/audit-log?limit=50"),
        api<Task[]>("/tasks?limit=100").catch(() => [] as Task[]),
      ]);
      setPolicy(nextPolicy);
      setAudit(log.items);
      setCursor(log.next_cursor);
      setTasks(taskList);
      setError("");
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "加载系统状态失败";
      setError(message);
      if ((cause as Error & { status?: number }).status === 401) redirectToLogin();
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    if (!taskId) {
      setBlocks([]);
      return;
    }
    api<Block[]>(`/tasks/${taskId}/policy-blocks`)
      .then(setBlocks)
      .catch((cause: Error) => setError(cause.message || "加载阻断记录失败"));
  }, [taskId]);

  async function more() {
    if (!cursor || busy) return;
    setBusy(true);
    try {
      const next = await api<{ items: Audit[]; next_cursor: string }>(
        `/audit-log?limit=50&cursor=${encodeURIComponent(cursor)}`,
      );
      setAudit([...audit, ...next.items]);
      setCursor(next.next_cursor);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "加载审计记录失败");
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

  return (
    <div className="wb-root" data-theme={theme}>
      <Rail active="system" isAdmin={isAdmin} theme={theme} onToggleTheme={toggleTheme} />

      <div className="wb-main">
        <header className="wb-taskbar">
          <span className="wb-icon-btn" aria-hidden="true">
            <ShieldAlert size={17} strokeWidth={1.75} />
          </span>
          <div className="wb-task-title">
            <h1>策略与审计</h1>
            <span className="wb-task-id">SYSTEM</span>
            <span className="wb-tag">运行边界只读</span>
          </div>
          <div className="wb-taskbar-spacer" />
          <button className="wb-icon-btn" onClick={() => void load()} aria-label="刷新" title="刷新">
            <RefreshCw size={15} strokeWidth={1.75} />
          </button>
        </header>

        {error && <div className="wb-error" role="alert">{error}</div>}

        <div className="wb-tabs" role="tablist">
          {[
            { key: "policy" as Tab, label: "运行边界" },
            { key: "blocks" as Tab, label: "策略阻断" },
            { key: "audit" as Tab, label: "审计日志" },
          ].map((item) => (
            <button
              key={item.key}
              className={`wb-tab${tab === item.key ? " is-active" : ""}`}
              onClick={() => setTab(item.key)}
              role="tab"
              aria-selected={tab === item.key}
            >
              {item.label}
            </button>
          ))}
        </div>

        <div className="wb-tab-scroll">
          <div className="wb-tab-inner">
            {loading && <p className="wb-empty"><Loader2 size={15} className="wb-spin" /> 正在加载…</p>}

            {!loading && tab === "policy" && (
              <>
                {!policy && <p className="wb-empty">没有读取到策略信息。</p>}
                {policy && (
                  <>
                    <div className="wb-policy-grid">
                      <div className="wb-policy-card">
                        <span>全局并发</span>
                        <strong>{policy.global_worker_limit}</strong>
                        <small>个 Worker 同时执行</small>
                      </div>
                      <div className="wb-policy-card">
                        <span>模型轮次上限</span>
                        <strong>{policy.worker_hard_limits.model_rounds}</strong>
                        <small>每次 Worker 运行</small>
                      </div>
                      <div className="wb-policy-card">
                        <span>工具调用上限</span>
                        <strong>{policy.worker_hard_limits.tool_calls}</strong>
                        <small>每次 Worker 运行</small>
                      </div>
                      <div className="wb-policy-card">
                        <span>Token 上限</span>
                        <strong>{policy.worker_hard_limits.tokens}</strong>
                        <small>每次 Worker 运行</small>
                      </div>
                      <div className="wb-policy-card">
                        <span>单次时长</span>
                        <strong>{policy.worker_hard_limits.seconds}s</strong>
                        <small>超时即停止</small>
                      </div>
                      <div className="wb-policy-card">
                        <span>策略阻断累计</span>
                        <strong>{policy.blocked_tool_calls}</strong>
                        <small>本组织全部任务</small>
                      </div>
                    </div>
                    <p className="wb-form-hint" style={{ marginTop: 16 }}>
                      以上是部署级运行硬边界，控制台只读，用于审计与排障；需要调整请改服务端配置后重启。任务范围与策略模式在任务详情设置，工具开关在「工具与 Skill」管理。
                    </p>
                  </>
                )}
              </>
            )}

            {!loading && tab === "blocks" && (
              <>
                <div className="wb-summary">
                  <span>仅显示本组织被策略拦截的工具调用</span>
                  <span className="wb-spacer" />
                  <select className="wb-select" value={taskId} onChange={(event) => setTaskId(event.target.value)} aria-label="选择任务">
                    <option value="">选择任务</option>
                    {tasks.map((task) => (
                      <option key={task.id} value={task.id}>{task.title}</option>
                    ))}
                  </select>
                </div>

                {!taskId && <p className="wb-empty">选择一个任务查看阻断记录。</p>}
                {taskId && blocks.length === 0 && <p className="wb-empty">该任务没有策略阻断记录。</p>}

                <div className="wb-block-list">
                  {blocks.map((block) => (
                    <div className="wb-block-row" key={block.id}>
                      <span className="wb-block-tool">{block.tool}</span>
                      <span className="wb-block-reason">{block.reason || block.summary || "策略拒绝"}</span>
                      <span className="wb-cell-dim">{fmtRelative(block.created_at)}</span>
                      <a className="wb-btn sm ghost" href={`/task/?id=${taskId}`}>查看任务</a>
                    </div>
                  ))}
                </div>
              </>
            )}

            {!loading && tab === "audit" && (
              <>
                <div className="wb-summary">
                  <ClipboardList size={13} />
                  <span>审计日志仅追加，敏感详情不在列表中展示</span>
                  <span className="wb-spacer" />
                  <span className="wb-cell-dim">{audit.length} 条</span>
                </div>

                <div className="wb-audit-head">
                  <span>动作</span>
                  <span>操作者</span>
                  <span>资源</span>
                  <span>时间</span>
                </div>
                <div className="wb-audit-list">
                  {audit.map((item) => (
                    <div className="wb-audit-row" key={item.id}>
                      <span className="wb-audit-action">{item.action}</span>
                      <span className="wb-cell-dim">{item.actor || "系统"}</span>
                      <span className="wb-cell-dim">
                        {item.resource_type}
                        {item.resource_id ? ` · ${item.resource_id.slice(0, 8)}` : ""}
                      </span>
                      <span className="wb-cell-dim">{fmtRelative(item.occurred_at)}</span>
                    </div>
                  ))}
                  {audit.length === 0 && <p className="wb-empty">暂无审计记录。</p>}
                </div>

                {cursor && (
                  <div className="wb-tool-actions" style={{ marginTop: 14 }}>
                    <button className="wb-btn sm" disabled={busy} onClick={() => void more()}>
                      {busy ? "加载中…" : "加载更早记录"}
                    </button>
                  </div>
                )}
              </>
            )}
          </div>
        </div>

        <footer className="wb-statusbar">
          <span className="wb-item"><span className="wb-mono">{audit.length}</span> 条审计</span>
          <span className="wb-sep" />
          <span className="wb-item"><span className="wb-mono">{policy?.blocked_tool_calls ?? 0}</span> 次阻断</span>
          <span className="wb-spacer" />
          <span className="wb-item">审计不可修改</span>
        </footer>
      </div>
    </div>
  );
}
