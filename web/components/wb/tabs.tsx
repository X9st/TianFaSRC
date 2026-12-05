"use client";

import { AlertTriangle, ChevronRight, Download, FileText, Pencil, RefreshCw, Save, Search, ShieldAlert } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { api } from "../../lib/api";
import type {
  AgentRun,
  AgentRunDetail,
  Detail,
  Finding,
  Intent,
  Report,
  Todo,
  Traffic,
  Usage,
  WorkerBudget,
} from "./types";
import {
  fmtBytes,
  fmtClock,
  fmtNumber,
  fmtRelative,
  intentMeta,
  taskMeta,
} from "./format";

function useListCursor(length: number, onPick: (index: number) => void) {
  const [cursor, setCursor] = useState(-1);
  const pick = useRef(onPick);
  pick.current = onPick;

  useEffect(() => {
    function onKey(event: KeyboardEvent) {
      if (event.key !== "j" && event.key !== "k") return;
      const target = event.target as HTMLElement | null;
      if (target && ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName)) return;
      event.preventDefault();
      setCursor((value) => {
        const next = event.key === "j" ? value + 1 : value - 1;
        return Math.max(0, Math.min(length - 1, next));
      });
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [length]);

  useEffect(() => {
    if (cursor >= 0) pick.current(cursor);
  }, [cursor]);

  return cursor;
}

type CommonProps = {
  detail: Detail | null;
  intents: Intent[];
  todos: Todo[];
};

/* ---------- 概览 ---------- */

export function OverviewTab({
  detail,
  intents,
  todos,
  usage,
  budgets,
  onAdvance,
  busy,
}: CommonProps & {
  usage: Usage | null;
  budgets: WorkerBudget[];
  onAdvance: () => void;
  busy: boolean;
}) {
  if (!detail) return <TabEmpty text="正在加载任务…" />;

  const meta = taskMeta(detail.task.status);
  const doneGoals = detail.goals.filter((goal) => goal.state === "proven").length;
  const doneIntents = intents.filter((intent) => intent.status === "done").length;
  const doneTodos = todos.filter((todo) => todo.status === "done").length;
  const tokens = (usage?.totals?.input_tokens ?? 0) + (usage?.totals?.output_tokens ?? 0);

  return (
    <div className="wb-tab-scroll">
      <div className="wb-tab-inner">
        <div className="wb-summary">
          <span className={`wb-badge ${meta.tone}`}>{meta.label}</span>
          <span>
            {detail.goals.length} 个目标（{doneGoals} 已证明） · {intents.length} 个方向（{doneIntents} 已完成）
            {" · "}
            {todos.length} 个步骤（{doneTodos} 已完成）
          </span>
          <span className="wb-spacer" />
          {detail.task.status === "running" && (
            <button className="wb-btn sm" onClick={onAdvance} disabled={busy}>
              <RefreshCw size={12} /> 唤醒规划器
            </button>
          )}
        </div>

        <section className="wb-block">
          <h3>目标</h3>
          {detail.goals.length === 0 && <TabEmpty text="还没有目标。Planner 会从任务描述里拆解目标。" />}
          <div className="wb-goal-list">
            {detail.goals.map((goal) => {
              const related = intents.filter((intent) => intent.goal_id === goal.id);
              const finished = related.filter((intent) => intent.status === "done").length;
              const ratio = related.length === 0 ? 0 : Math.round((finished / related.length) * 100);
              return (
                <div className="wb-goal-row" key={goal.id}>
                  <div className="wb-goal-main">
                    <span className={`wb-dot ${goal.state === "proven" ? "done" : "waiting"}`} />
                    <span className="wb-goal-text-main">{goal.text}</span>
                    <span className="wb-tag">P{goal.priority}</span>
                  </div>
                  <div className="wb-meter">
                    <span style={{ width: `${ratio}%` }} />
                  </div>
                  <span className="wb-goal-count">{finished}/{related.length}</span>
                </div>
              );
            })}
          </div>
        </section>

        <section className="wb-block">
          <h3>用量</h3>
          <div className="wb-stat-grid">
            <Stat label="Token" value={fmtNumber(tokens)} />
            <Stat label="工具调用" value={String(usage?.totals?.tool_calls ?? 0)} />
            <Stat label="模型轮次" value={String(usage?.totals?.model_rounds ?? budgets.reduce((sum, item) => sum + item.model_rounds_used, 0))} />
            <Stat label="Run" value={String(usage?.runs?.length ?? budgets.length)} />
          </div>
          {budgets.length > 0 && (
            <div className="wb-run-list">
              {budgets.slice(0, 6).map((budget) => {
                const used = budget.input_tokens_used + budget.output_tokens_used;
                const ratio = budget.max_tokens > 0 ? Math.min(100, Math.round((used / budget.max_tokens) * 100)) : 0;
                return (
                  <div className="wb-run-row" key={budget.run_id}>
                    <span className="wb-mono">{budget.intent_id.slice(0, 8)}</span>
                    <div className="wb-meter"><span style={{ width: `${ratio}%` }} /></div>
                    <span className="wb-goal-count">
                      工具 {budget.tool_calls_used}/{budget.max_tool_calls} · {fmtNumber(used)} Token
                    </span>
                  </div>
                );
              })}
            </div>
          )}
        </section>

        <section className="wb-block">
          <h3>步骤</h3>
          {todos.length === 0 && <TabEmpty text="还没有共享步骤。" />}
          <div className="wb-check-list">
            {todos.slice(0, 12).map((todo) => (
              <div className="wb-check-row" key={todo.id}>
                <span className={`wb-check${todo.status === "done" ? " done" : ""}`} />
                <span className={todo.status === "done" ? "wb-check-done" : ""}>{todo.title}</span>
                {todo.depends_on.length > 0 && <span className="wb-tag">依赖 {todo.depends_on.length}</span>}
              </div>
            ))}
          </div>
        </section>
      </div>
    </div>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="wb-stat">
      <span>{label}</span>
      <strong>{value}</strong>
    </div>
  );
}

/* ---------- 方向 ---------- */

export function DirectionsTab({
  detail,
  intents,
  todos,
  onStop,
  onRetry,
  activeId,
  onSelect,
  onRefreshTodos,
}: CommonProps & {
  onStop: (intent: Intent) => void;
  onRetry: (intent: Intent) => void;
  activeId: string | null;
  onSelect: (id: string | null) => void;
  onRefreshTodos: () => void;
}) {
  const [expanded, setExpanded] = useState<string | null>(null);
  const [runs, setRuns] = useState<AgentRun[]>([]);
  const [runsError, setRunsError] = useState("");
  const [runsBusy, setRunsBusy] = useState(false);
  const [runDetail, setRunDetail] = useState<AgentRunDetail | null>(null);
  const [scores, setScores] = useState<Record<string, number>>({});
  const [todoTitle, setTodoTitle] = useState("");
  const [todoDetail, setTodoDetail] = useState("");
  const [todoDeps, setTodoDeps] = useState<string[]>([]);
  const [todoBusy, setTodoBusy] = useState(false);
  const [todoError, setTodoError] = useState("");
  const taskId = detail?.task.id ?? "";
  const cursor = useListCursor(intents.length, (index) => {
    const intent = intents[index];
    if (intent) {
      setExpanded(intent.id);
      onSelect(intent.id);
    }
  });

  useEffect(() => {
    if (!taskId) return;
    let alive = true;
    api<{ node_id: string; score: number }[]>(`/tasks/${taskId}/scores`)
      .then((list) => {
        if (!alive) return;
        const map: Record<string, number> = {};
        for (const item of list) map[item.node_id] = item.score;
        setScores(map);
      })
      .catch(() => undefined);
    return () => {
      alive = false;
    };
  }, [taskId]);

  useEffect(() => {
    if (!taskId) return;
    let alive = true;
    setRunsBusy(true);
    setRunsError("");
    api<AgentRun[]>(`/tasks/${taskId}/agent-runs`)
      .then((value) => {
        if (alive) setRuns(value);
      })
      .catch((cause: Error) => {
        if (alive) setRunsError(cause.message || "加载执行记录失败");
      })
      .finally(() => {
        if (alive) setRunsBusy(false);
      });
    return () => {
      alive = false;
    };
  }, [taskId]);

  async function openRun(id: string) {
    setRunsBusy(true);
    setRunsError("");
    try {
      setRunDetail(await api<AgentRunDetail>(`/agent-runs/${id}`));
    } catch (cause) {
      setRunsError(cause instanceof Error ? cause.message : "读取执行记录失败");
    } finally {
      setRunsBusy(false);
    }
  }

  async function addTodo() {
    if (!taskId || !todoTitle.trim()) return;
    setTodoBusy(true);
    setTodoError("");
    try {
      await api(`/tasks/${taskId}/todos`, {
        method: "POST",
        body: JSON.stringify({ title: todoTitle.trim(), detail: todoDetail.trim(), depends_on: todoDeps }),
      });
      setTodoTitle("");
      setTodoDetail("");
      setTodoDeps([]);
      onRefreshTodos();
    } catch (cause) {
      setTodoError(cause instanceof Error ? cause.message : "添加步骤失败");
    } finally {
      setTodoBusy(false);
    }
  }

  async function completeTodo(id: string) {
    setTodoBusy(true);
    setTodoError("");
    try {
      await api(`/tasks/${taskId}/todos/${id}:complete`, { method: "POST" });
      onRefreshTodos();
    } catch (cause) {
      setTodoError(cause instanceof Error ? cause.message : "完成步骤失败");
    } finally {
      setTodoBusy(false);
    }
  }

  if (!detail) return <TabEmpty text="正在加载任务…" />;

  const counts = {
    running: intents.filter((intent) => ["leased", "running"].includes(intent.status)).length,
    waiting: intents.filter((intent) => intent.status === "open").length,
    done: intents.filter((intent) => intent.status === "done").length,
    blocked: intents.filter((intent) => ["blocked", "exhausted", "stopped"].includes(intent.status)).length,
  };

  return (
    <div className="wb-tab-scroll">
      <div className="wb-tab-inner">
        <div className="wb-summary">
          <span>执行中 {counts.running}</span>
          <span>等待 {counts.waiting}</span>
          <span>完成 {counts.done}</span>
          <span>阻塞 {counts.blocked}</span>
        </div>

        {intents.length === 0 && <TabEmpty text="还没有方向。让 Planner 规划一轮后出现。" />}

        <div className="wb-dir-list">
          {intents.map((intent, index) => {
            const meta = intentMeta(intent.status);
            const open = expanded === intent.id;
            const linked = todos.filter((todo) => todo.intent_id === intent.id);
            return (
              <div
                className={`wb-dir-row${activeId === intent.id || cursor === index ? " is-active" : ""}`}
                key={intent.id}
              >
                <button
                  className="wb-dir-head"
                  onClick={() => {
                    setExpanded(open ? null : intent.id);
                    onSelect(activeId === intent.id ? null : intent.id);
                  }}
                  aria-expanded={open}
                >
                  <span className={`wb-dot ${meta.dot}`} />
                  <span className="wb-dir-title">{intent.objective}</span>
                  <span className={`wb-badge ${badgeTone(intent.status)}`}>{meta.label}</span>
                  <span className="wb-tag">P{intent.priority}</span>
                  {scores[intent.id] !== undefined && <span className="wb-tag">分 {scores[intent.id]}</span>}
                  <span className="wb-tag">尝试 {intent.attempt}</span>
                  <ChevronRight className={`wb-chev${open ? " rot90" : ""}`} size={13} />
                </button>
                {open && (
                  <div className="wb-dir-body">
                    <dl className="wb-kv">
                      <dt>成功判据</dt>
                      <dd>{intent.success_criteria || "—"}</dd>
                      <dt>目标</dt>
                      <dd>{detail.goals.find((goal) => goal.id === intent.goal_id)?.text ?? intent.goal_id.slice(0, 8)}</dd>
                      {intent.blocking_reason && (
                        <>
                          <dt>阻塞原因</dt>
                          <dd>{intent.blocking_reason}</dd>
                        </>
                      )}
                      {intent.stop_reason && (
                        <>
                          <dt>停止原因</dt>
                          <dd>{intent.stop_reason}</dd>
                        </>
                      )}
                      <dt>关联步骤</dt>
                      <dd>{linked.length > 0 ? linked.map((todo) => todo.title).join("；") : "—"}</dd>
                    </dl>
                    <div className="wb-tool-actions">
                      {["open", "leased", "running", "blocked"].includes(intent.status) && (
                        <button className="wb-btn sm danger" onClick={() => onStop(intent)}>停止方向</button>
                      )}
                      {["blocked", "exhausted", "stopped"].includes(intent.status) && (
                        <button className="wb-btn sm" onClick={() => onRetry(intent)}>重新运行</button>
                      )}
                    </div>
                  </div>
                )}
              </div>
            );
          })}
        </div>

        <div className="wb-block" style={{ marginTop: 14 }}>
          <div className="wb-summary">
            <strong>共享步骤</strong>
            <span className="wb-tag">{todos.length}</span>
            <span className="wb-spacer" />
            <span className="wb-form-hint">Planner 会生成步骤；也可以人工插入并标记完成。</span>
          </div>
          {todoError && <div className="wb-error">{todoError}</div>}
          {todos.length === 0 && <p className="wb-empty">还没有共享步骤。</p>}
          {todos.length > 0 && (
            <div className="wb-check-list">
              {todos.map((todo) => {
                const depsDone = todo.depends_on.every(
                  (id) => todos.find((item) => item.id === id)?.status === "done",
                );
                return (
                  <div className="wb-check-row" key={todo.id}>
                    <span className={`wb-check${todo.status === "done" ? " done" : ""}`} />
                    <span className={todo.status === "done" ? "wb-check-done" : ""}>{todo.title}</span>
                    {todo.depends_on.length > 0 && <span className="wb-tag">依赖 {todo.depends_on.length}</span>}
                    {todo.intent_id && <span className="wb-tag">已派发</span>}
                    {todo.status === "open" && !todo.intent_id && depsDone && (
                      <button className="wb-btn sm ghost" disabled={todoBusy} onClick={() => void completeTodo(todo.id)}>
                        标记完成
                      </button>
                    )}
                  </div>
                );
              })}
            </div>
          )}
          {!["cancelled", "completed"].includes(detail.task.status) && (
            <>
              <div className="wb-scope-row" style={{ gridTemplateColumns: "minmax(0, 1fr) minmax(0, 1fr) 92px", marginTop: 10 }}>
                <input value={todoTitle} onChange={(event) => setTodoTitle(event.target.value)} placeholder="新步骤标题" aria-label="新步骤标题" maxLength={300} />
                <input value={todoDetail} onChange={(event) => setTodoDetail(event.target.value)} placeholder="说明（可选）" aria-label="新步骤说明" maxLength={4000} />
                <button className="wb-btn sm" disabled={todoBusy || !todoTitle.trim()} onClick={() => void addTodo()}>
                  添加步骤
                </button>
              </div>
              {todos.some((todo) => todo.status === "open") && (
                <div className="wb-scope-row" style={{ gridTemplateColumns: "minmax(0, 1fr)" }}>
                  <select
                    value=""
                    aria-label="添加依赖步骤"
                    onChange={(event) => {
                      const value = event.target.value;
                      if (value && !todoDeps.includes(value)) setTodoDeps([...todoDeps, value]);
                    }}
                  >
                    <option value="">添加前置步骤（可选）</option>
                    {todos
                      .filter((todo) => todo.status === "open" && !todoDeps.includes(todo.id))
                      .map((todo) => (
                        <option key={todo.id} value={todo.id}>{todo.title}</option>
                      ))}
                  </select>
                </div>
              )}
              {todoDeps.length > 0 && (
                <div className="wb-tool-actions">
                  {todoDeps.map((id) => (
                    <button key={id} className="wb-tag" onClick={() => setTodoDeps(todoDeps.filter((value) => value !== id))}>
                      {todos.find((todo) => todo.id === id)?.title ?? id} ×
                    </button>
                  ))}
                </div>
              )}
            </>
          )}
        </div>

        <div className="wb-block" style={{ marginTop: 14 }}>
          <div className="wb-summary">
            <strong>执行记录</strong>
            <span className="wb-tag">{runs.length}</span>
            <span className="wb-spacer" />
            {runsBusy && <span className="wb-cell-dim">加载中…</span>}
          </div>
          {runsError && <div className="wb-error">{runsError}</div>}
          {!runsError && !runsBusy && runs.length === 0 && <p className="wb-empty">还没有执行记录。</p>}
          {runs.length > 0 && (
            <div className="wb-check-list">
              {runs.map((run) => (
                <div className="wb-check-row" key={run.id}>
                  <span className={`wb-badge ${badgeTone(run.status)}`}>{run.status}</span>
                  <span>{run.role}</span>
                  <span className="wb-cell-dim">Prompt v{run.prompt_version}</span>
                  <span className="wb-cell-dim">{new Date(run.started_at).toLocaleString("zh-CN")}</span>
                  {run.error_class && <span className="wb-tag">{run.error_class}</span>}
                  <button className="wb-btn sm ghost" onClick={() => void openRun(run.id)}>查看记录</button>
                </div>
              ))}
            </div>
          )}
          {runDetail && (
            <div className="wb-code" style={{ marginTop: 10, maxHeight: 360, overflow: "auto" }}>
              <div className="wb-summary" style={{ marginBottom: 8 }}>
                <strong>{runDetail.run.role} · {runDetail.run.status}</strong>
                <span className="wb-spacer" />
                <button className="wb-btn sm ghost" onClick={() => setRunDetail(null)}>收起</button>
              </div>
              <p className="wb-form-hint">
                模型尝试：{runDetail.attempts.map((item) => `${item.status}${item.error_class ? ` (${item.error_class})` : ""} · ${item.input_tokens}/${item.output_tokens} Token${item.estimated ? "（估算）" : ""}`).join("；") || "暂无"}
              </p>
              {runDetail.messages.map((item) => (
                <div key={item.ordinal}>
                  <strong>{item.role}{item.trust_level === "untrusted_observation" ? " · 不可信观察" : ""}</strong>
                  <pre style={{ whiteSpace: "pre-wrap", margin: "4px 0 10px" }}>{item.content}</pre>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

function badgeTone(status: string): string {
  if (status === "running" || status === "leased") return "run";
  if (status === "done") return "info";
  if (status === "blocked" || status === "exhausted") return "warn";
  if (status === "stopped" || status === "failed") return "high";
  return "ghost";
}

/* ---------- 证据 ---------- */

export function EvidenceTab({
  findings,
  onOpen,
  activeId,
  loading,
}: {
  findings: Finding[];
  onOpen: (id: string) => void;
  activeId: string | null;
  loading: boolean;
}) {
  const [severity, setSeverity] = useState("all");
  const filtered = severity === "all" ? findings : findings.filter((item) => item.severity === severity);
  const cursor = useListCursor(filtered.length, (index) => {
    const item = filtered[index];
    if (item) onOpen(item.id);
  });

  return (
    <div className="wb-tab-scroll">
      <div className="wb-tab-inner">
        <div className="wb-summary">
          <span>{findings.length} 条记录</span>
          <span>已确认 {findings.filter((item) => item.status === "confirmed").length}</span>
          <span className="wb-spacer" />
          <select
            className="wb-select"
            value={severity}
            onChange={(event) => setSeverity(event.target.value)}
            aria-label="按严重度筛选"
          >
            <option value="all">全部严重度</option>
            <option value="critical">critical</option>
            <option value="high">high</option>
            <option value="medium">medium</option>
            <option value="low">low</option>
            <option value="info">info</option>
          </select>
        </div>

        {loading && <TabEmpty text="正在加载证据…" />}
        {!loading && filtered.length === 0 && (
          <TabEmpty text="还没有 Finding。Worker 产出可复核结论后会出现在这里。" />
        )}

        <div className="wb-finding-list">
          {filtered.map((item, index) => (
            <button
              className={`wb-finding-row${activeId === item.id || cursor === index ? " is-active" : ""}`}
              key={item.id}
              onClick={() => onOpen(item.id)}
            >
              <span className={`wb-sev ${item.severity}`}>{item.severity || "info"}</span>
              <span className="wb-finding-main">
                <span className="wb-finding-title">{item.title}</span>
                <span className="wb-finding-sub">{item.location || item.vulnerability_type}</span>
              </span>
              <span className="wb-tag">{item.status}</span>
              <span className="wb-msg-time">{fmtRelative(item.created_at)}</span>
              <ChevronRight size={13} className="wb-chev" />
            </button>
          ))}
        </div>
      </div>
    </div>
  );
}

/* ---------- 流量 ---------- */

export function TrafficTab({
  traffic,
  activeId,
  onOpen,
  loading,
}: {
  traffic: Traffic[];
  activeId: string | null;
  onOpen: (id: string) => void;
  loading: boolean;
}) {
  const [query, setQuery] = useState("");
  const [selected, setSelected] = useState<string | null>(activeId);
  const filtered = useMemo(() => {
    const value = query.trim().toLowerCase();
    if (!value) return traffic;
    return traffic.filter(
      (item) =>
        item.path.toLowerCase().includes(value) ||
        item.host.toLowerCase().includes(value) ||
        String(item.status_code).includes(value),
    );
  }, [traffic, query]);

  const current = traffic.find((item) => item.id === (selected ?? activeId)) ?? filtered[0] ?? null;
  const cursor = useListCursor(filtered.length, (index) => {
    const item = filtered[index];
    if (item) {
      setSelected(item.id);
      onOpen(item.id);
    }
  });

  return (
    <div className="wb-tab-scroll">
      <div className="wb-tab-inner wb-tab-wide">
        <div className="wb-summary">
          <span>{traffic.length} 条流量</span>
          <span className="wb-spacer" />
          <label className="wb-search">
            <Search size={13} />
            <input
              value={query}
              onChange={(event) => setQuery(event.target.value)}
              placeholder="过滤 host / path / 状态码"
              aria-label="过滤流量"
            />
          </label>
        </div>

        {loading && <TabEmpty text="正在加载流量…" />}
        {!loading && traffic.length === 0 && <TabEmpty text="还没有录制到流量。工具发起请求后会出现在这里。" />}

        {!loading && traffic.length > 0 && (
          <div className="wb-split">
            <div className="wb-split-list">
              {filtered.map((item, index) => (
                <button
                  className={`wb-traffic-row${current?.id === item.id || cursor === index ? " is-active" : ""}`}
                  key={item.id}
                  onClick={() => {
                    setSelected(item.id);
                    onOpen(item.id);
                  }}
                >
                  <span className={`wb-traffic-method${item.method === "GET" ? " get" : ""}`}>{item.method}</span>
                  <span className="wb-traffic-path">{item.path}</span>
                  <span className={`wb-traffic-status${item.status_code >= 400 ? " bad" : ""}`}>{item.status_code}</span>
                </button>
              ))}
              {filtered.length === 0 && <p className="wb-empty">没有匹配的流量。</p>}
            </div>
            <div className="wb-split-detail">
              {current ? (
                <>
                  <div className="wb-req-line">
                    <span className="wb-method">{current.method}</span>
                    <span className="wb-req-path">{current.path}</span>
                  </div>
                  <div className="wb-req-meta">
                    <span className={current.status_code >= 400 ? "bad" : "ok"}>{current.status_code}</span>
                    <span>{fmtBytes(current.response_bytes)}</span>
                    <span>{fmtClock(current.requested_at)}</span>
                  </div>
                  <dl className="wb-meta-grid">
                    <dt>Host</dt>
                    <dd>{current.host}</dd>
                    <dt>URL</dt>
                    <dd>{current.url}</dd>
                    <dt>远端 IP</dt>
                    <dd>{current.remote_ip || "—"}</dd>
                    <dt>请求大小</dt>
                    <dd>{fmtBytes(current.request_bytes) || "—"}</dd>
                    <dt>响应大小</dt>
                    <dd>{fmtBytes(current.response_bytes) || "—"}</dd>
                    <dt>时间</dt>
                    <dd>{new Date(current.requested_at).toLocaleString("zh-CN")}</dd>
                  </dl>
                  <div className="wb-tool-actions">
                    <a
                      className="wb-btn sm ghost"
                      href={`/api/v1/traffic/${current.id}`}
                      target="_blank"
                      rel="noopener noreferrer"
                    >
                      原始元数据
                    </a>
                  </div>
                </>
              ) : (
                <TabEmpty text="选择左侧一条流量查看详情。" />
              )}
            </div>
          </div>
        )}
      </div>
    </div>
  );
}

/* ---------- 报告 ---------- */

export function ReportTab({ taskId }: { taskId: string }) {
  const [report, setReport] = useState<Report | null>(null);
  const [draft, setDraft] = useState("");
  const [editing, setEditing] = useState(false);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [copied, setCopied] = useState(false);

  useEffect(() => {
    let alive = true;
    api<Report>(`/tasks/${taskId}/report`)
      .then((value) => {
        if (alive) {
          setReport(value);
          setDraft(value.body);
        }
      })
      .catch((cause: Error) => {
        if (alive) setError(cause.message || "加载报告失败");
      });
    return () => {
      alive = false;
    };
  }, [taskId]);

  async function copy() {
    if (!report?.body) return;
    try {
      await navigator.clipboard.writeText(report.body);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      /* clipboard unavailable */
    }
  }

  async function save() {
    if (!report) return;
    setSaving(true);
    setError("");
    setNotice("");
    try {
      const saved = await api<Report>(`/tasks/${taskId}/report`, {
        method: "PUT",
        body: JSON.stringify({
          body: draft,
          version: report.version,
          evidence_version: report.current_evidence_version,
        }),
      });
      setReport(saved);
      setDraft(saved.body);
      setEditing(false);
      setNotice(`已保存 v${saved.version}`);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "保存报告失败");
    } finally {
      setSaving(false);
    }
  }

  const exportBase = `/api/v1/tasks/${taskId}/export`;

  return (
    <div className="wb-tab-scroll">
      <div className="wb-tab-inner">
        <div className="wb-summary">
          <FileText size={14} />
          <span>报告</span>
          {report && <span className="wb-tag">v{report.version}</span>}
          {report?.stale && (
            <span className="wb-stale">
              <AlertTriangle size={12} /> 证据已更新，报告待复核
            </span>
          )}
          {notice && <span className="wb-cell-dim">{notice}</span>}
          <span className="wb-spacer" />
          {report?.body && !editing && (
            <button className="wb-btn sm" onClick={() => void copy()}>
              {copied ? "已复制" : "复制正文"}
            </button>
          )}
          {report && !editing && (
            <button className="wb-btn sm" onClick={() => setEditing(true)}>
              <Pencil size={12} /> 编辑
            </button>
          )}
          {editing && (
            <>
              <button className="wb-btn sm primary" disabled={saving} onClick={() => void save()}>
                <Save size={12} /> {saving ? "保存中…" : "保存"}
              </button>
              <button
                className="wb-btn sm ghost"
                disabled={saving}
                onClick={() => {
                  setDraft(report?.body ?? "");
                  setEditing(false);
                  setError("");
                }}
              >
                取消
              </button>
            </>
          )}
        </div>

        {report && (
          <div className="wb-tool-actions" style={{ marginBottom: 10 }}>
            <span className="wb-form-hint">导出：</span>
            <a className="wb-btn sm ghost" href={`${exportBase}?format=markdown`} download>
              <Download size={12} /> Markdown
            </a>
            <a className="wb-btn sm ghost" href={`${exportBase}?format=json`} download>
              <Download size={12} /> JSON
            </a>
            <a className="wb-btn sm ghost" href={`${exportBase}?format=md-zip`} download>
              <Download size={12} /> 证据 ZIP
            </a>
          </div>
        )}

        {error && <div className="wb-error">{error}</div>}
        {!error && !report && <TabEmpty text="正在加载报告…" />}
        {report && !report.body && !editing && (
          <TabEmpty text="还没有报告正文。确认 Finding 后可在此汇总，或由报告模块生成。" />
        )}
        {report && editing ? (
          <textarea
            className="wb-report"
            style={{ width: "100%", minHeight: 360, resize: "vertical" }}
            value={draft}
            onChange={(event) => setDraft(event.target.value)}
            aria-label="报告正文"
          />
        ) : (
          report?.body && <pre className="wb-report">{report.body}</pre>
        )}
      </div>
    </div>
  );
}

/* ---------- 通用 ---------- */

export function TabEmpty({ text }: { text: string }) {
  return (
    <div className="wb-empty">
      <ShieldAlert size={18} style={{ margin: "0 auto 8px", opacity: 0.5 }} />
      {text}
    </div>
  );
}
