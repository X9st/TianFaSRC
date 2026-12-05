"use client";

import {
  ArrowLeft,
  CornerDownLeft,
  Loader2,
  MoreHorizontal,
  Pause,
  Play,
  RefreshCw,
} from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, redirectToLogin } from "../../lib/api";
import Composer from "./Composer";
import Inspector from "./Inspector";
import IntentTree from "./IntentTree";
import Rail from "./Rail";
import Timeline from "./Timeline";
import { DirectionsTab, EvidenceTab, OverviewTab, ReportTab, TrafficTab } from "./tabs";
import SettingsTab from "./SettingsTab";
import type {
  Approval,
  ApiUser,
  Detail,
  Finding,
  InspectorTab,
  Intent,
  Message,
  Task,
  Todo,
  ToolCall,
  Traffic,
  Usage,
  WorkbenchTab,
} from "./types";
import { fmtNumber, fmtRelative, taskMeta } from "./format";

type TaskWorkbenchProps = { initialTaskId?: string };

const TABS: { key: WorkbenchTab; label: string }[] = [
  { key: "overview", label: "概览" },
  { key: "chat", label: "会话" },
  { key: "directions", label: "方向" },
  { key: "evidence", label: "证据" },
  { key: "traffic", label: "流量" },
  { key: "report", label: "报告" },
  { key: "settings", label: "设置" },
];

const INSPECTORS: InspectorTab[] = ["overview", "tool", "message", "evidence", "traffic"];

export default function TaskWorkbench({ initialTaskId }: TaskWorkbenchProps) {
  const [ready, setReady] = useState(false);
  const [taskId, setTaskId] = useState<string | null>(initialTaskId ?? null);
  const [detail, setDetail] = useState<Detail | null>(null);
  const [messages, setMessages] = useState<Message[]>([]);
  const [intents, setIntents] = useState<Intent[]>([]);
  const [calls, setCalls] = useState<ToolCall[]>([]);
  const [approvals, setApprovals] = useState<Approval[]>([]);
  const [usage, setUsage] = useState<Usage | null>(null);
  const [todos, setTodos] = useState<Todo[]>([]);
  const [findings, setFindings] = useState<Finding[]>([]);
  const [traffic, setTraffic] = useState<Traffic[]>([]);
  const [me, setMe] = useState<ApiUser | null>(null);
  const [tasks, setTasks] = useState<Task[]>([]);
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [connected, setConnected] = useState(false);
  const [follow, setFollow] = useState(true);
  const [tab, setTab] = useState<WorkbenchTab>("chat");
  const [inspTab, setInspTab] = useState<InspectorTab>("overview");
  const [selectedCallId, setSelectedCallId] = useState<string | null>(null);
  const [selectedMessageId, setSelectedMessageId] = useState<string | null>(null);
  const [selectedFindingId, setSelectedFindingId] = useState<string | null>(null);
  const [selectedTrafficId, setSelectedTrafficId] = useState<string | null>(null);
  const [inspOpen, setInspOpen] = useState(true);
  const [modeReq, setModeReq] = useState({ mode: "ask", nonce: 0 });
  const [loaded, setLoaded] = useState<Set<string>>(new Set());
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [paletteQuery, setPaletteQuery] = useState("");
  const [paletteIndex, setPaletteIndex] = useState(0);
  const [helpOpen, setHelpOpen] = useState(false);
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const pendingPanel = useRef<{ panel: InspectorTab; id: string } | null>(null);

  useEffect(() => {
    const saved = localStorage.getItem("wb-theme");
    if (saved === "light" || saved === "dark") setTheme(saved);
    if (!initialTaskId) {
      const params = new URLSearchParams(window.location.search);
      const id = params.get("id");
      if (id) setTaskId(id);
      const nextTab = params.get("tab") as WorkbenchTab | null;
      if (nextTab && TABS.some((item) => item.key === nextTab)) setTab(nextTab);
      const nextPanel = params.get("panel") as InspectorTab | null;
      if (nextPanel && INSPECTORS.includes(nextPanel)) setInspTab(nextPanel);
      const panelId = params.get("panel_id");
      if (nextPanel && panelId && INSPECTORS.includes(nextPanel)) {
        pendingPanel.current = { panel: nextPanel, id: panelId };
      }
    }
    setReady(true);
    api<ApiUser>("/me")
      .then(setMe)
      .catch((cause: Error & { status?: number }) => {
        if (cause.status === 401) redirectToLogin();
      });
    api<Task[]>("/tasks?limit=100")
      .then(setTasks)
      .catch(() => {});
  }, [initialTaskId]);

  useEffect(() => {
    document.title = detail ? `${detail.task.title} · 天罚` : "任务工作台 · 天罚";
  }, [detail]);

  const load = useCallback(async (id: string) => {
    try {
      const [nextDetail, nextMessages, nextIntents, nextCalls, nextApprovals, nextUsage, nextTodos] =
        await Promise.all([
          api<Detail>(`/tasks/${id}`),
          api<Message[]>(`/tasks/${id}/conversation`),
          api<Intent[]>(`/tasks/${id}/intents`),
          api<ToolCall[]>(`/tasks/${id}/tool-calls`),
          api<Approval[]>("/approvals").catch(() => [] as Approval[]),
          api<Usage>(`/tasks/${id}/usage`).catch(() => null),
          api<Todo[]>(`/tasks/${id}/todos`).catch(() => [] as Todo[]),
        ]);
      setDetail(nextDetail);
      setMessages(nextMessages);
      setIntents(nextIntents);
      setCalls(nextCalls);
      setApprovals(nextApprovals.filter((item) => item.task_id === id));
      setUsage(nextUsage);
      setTodos(nextTodos);
      setError("");

      const pending = pendingPanel.current;
      if (pending) {
        pendingPanel.current = null;
        if (pending.panel === "tool") setSelectedCallId(pending.id);
        if (pending.panel === "message") setSelectedMessageId(pending.id);
        if (pending.panel === "evidence") setSelectedFindingId(pending.id);
        if (pending.panel === "traffic") setSelectedTrafficId(pending.id);
      }
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "加载任务失败";
      setError(message);
      const status = (cause as Error & { status?: number }).status;
      if (status === 401) redirectToLogin();
    }
  }, []);

  const loadFindings = useCallback(async (id: string) => {
    try {
      setFindings(await api<Finding[]>(`/findings?task_id=${encodeURIComponent(id)}`));
      setLoaded((prior) => new Set(prior).add("evidence"));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "加载证据失败");
    }
  }, []);

  const loadTraffic = useCallback(async (id: string) => {
    try {
      setTraffic(await api<Traffic[]>(`/traffic?task_id=${encodeURIComponent(id)}&limit=100`));
      setLoaded((prior) => new Set(prior).add("traffic"));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "加载流量失败");
    }
  }, []);

  useEffect(() => {
    if (!taskId) return;
    setDetail(null);
    setMessages([]);
    setIntents([]);
    setCalls([]);
    setApprovals([]);
    setUsage(null);
    setTodos([]);
    setFindings([]);
    setTraffic([]);
    setLoaded(new Set(["chat"]));
    void load(taskId);
  }, [taskId, load]);

  useEffect(() => {
    if (!taskId) return;
    if ((tab === "evidence" || inspTab === "evidence") && !loaded.has("evidence")) void loadFindings(taskId);
    if ((tab === "traffic" || inspTab === "traffic") && !loaded.has("traffic")) void loadTraffic(taskId);
  }, [tab, inspTab, taskId, loaded, loadFindings, loadTraffic]);

  // SSE：变更后 200ms 防抖重载；断线重连后补一次
  useEffect(() => {
    if (!taskId) return;
    const stream = new EventSource(`/api/v1/tasks/${taskId}/events`);
    let timer: number | undefined;
    let dropped = false;
    const refresh = () => {
      window.clearTimeout(timer);
      timer = window.setTimeout(() => void load(taskId), 200);
    };
    stream.onopen = () => {
      setConnected(true);
      if (dropped) void load(taskId);
      dropped = false;
    };
    stream.onerror = () => {
      setConnected(false);
      dropped = true;
    };
    stream.addEventListener("change", refresh);
    return () => {
      window.clearTimeout(timer);
      stream.close();
      setConnected(false);
    };
  }, [taskId, load]);

  // 跟随最新
  useEffect(() => {
    if (!follow || tab !== "chat") return;
    const node = scrollRef.current;
    if (!node) return;
    node.scrollTop = node.scrollHeight;
  }, [messages, calls, approvals, follow, tab]);

  // URL 状态
  useEffect(() => {
    if (!taskId) return;
    const params = new URLSearchParams();
    params.set("id", taskId);
    if (tab !== "chat") params.set("tab", tab);
    if (inspTab !== "overview") params.set("panel", inspTab);
    const panelId =
      inspTab === "tool"
        ? selectedCallId
        : inspTab === "message"
          ? selectedMessageId
          : inspTab === "evidence"
            ? selectedFindingId
            : inspTab === "traffic"
              ? selectedTrafficId
              : null;
    if (inspTab !== "overview" && panelId) params.set("panel_id", panelId);
    window.history.replaceState(null, "", `/task/?${params.toString()}`);
  }, [taskId, tab, inspTab, selectedCallId, selectedMessageId, selectedFindingId, selectedTrafficId]);

  const pendingApproval = approvals.find((item) => item.status === "pending") ?? null;
  const isAdmin = me?.role === "admin";
  const canWrite = me?.role === "admin" || me?.role === "operator";

  const decideApproval = useCallback(
    async (id: string, approve: boolean, reason: string) => {
      setBusy(true);
      setError("");
      try {
        await api(`/approvals/${id}:${approve ? "approve" : "reject"}`, {
          method: "POST",
          body: JSON.stringify({ reason }),
        });
        if (taskId) await load(taskId);
      } catch (cause) {
        setError(cause instanceof Error ? cause.message : "审批失败");
      } finally {
        setBusy(false);
      }
    },
    [taskId, load],
  );

  // 键盘
  useEffect(() => {
    function handler(event: KeyboardEvent) {
      const target = event.target as HTMLElement | null;
      const typing =
        !!target &&
        (["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName) || target.isContentEditable);

      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        setPaletteQuery("");
        setPaletteIndex(0);
        setPaletteOpen(true);
        return;
      }
      if (event.key === "Escape") {
        setPaletteOpen(false);
        setHelpOpen(false);
        return;
      }
      if (typing) return;

      if (event.key === "[") {
        event.preventDefault();
        const index = TABS.findIndex((item) => item.key === tab);
        setTab(TABS[(index - 1 + TABS.length) % TABS.length].key);
      }
      if (event.key === "]") {
        event.preventDefault();
        const index = TABS.findIndex((item) => item.key === tab);
        setTab(TABS[(index + 1) % TABS.length].key);
      }
      if (event.key === "?") {
        event.preventDefault();
        setHelpOpen((value) => !value);
      }
      if (isAdmin && pendingApproval && (event.key === "a" || event.key === "A")) {
        event.preventDefault();
        if (window.confirm(`通过 ${pendingApproval.tool_name} 的审批？`)) {
          void decideApproval(pendingApproval.id, true, "");
        }
      }
      if (isAdmin && pendingApproval && (event.key === "r" || event.key === "R")) {
        event.preventDefault();
        const reason = window.prompt(`拒绝 ${pendingApproval.tool_name} 的原因：`, "");
        if (reason?.trim()) void decideApproval(pendingApproval.id, false, reason.trim());
      }
    }
    window.addEventListener("keydown", handler);
    return () => window.removeEventListener("keydown", handler);
  }, [tab, isAdmin, pendingApproval, decideApproval]);

  function toggleTheme() {
    setTheme((prior) => {
      const next = prior === "dark" ? "light" : "dark";
      localStorage.setItem("wb-theme", next);
      return next;
    });
  }

  async function toggleRun() {
    if (!detail || !taskId) return;
    const pause = detail.task.status === "running";
    if (pause && !window.confirm("暂停任务？正在运行的 Worker 会停止，恢复后重新调度。")) return;
    setBusy(true);
    setError("");
    try {
      await api(`/tasks/${taskId}:${pause ? "pause" : "resume"}`, { method: "POST" });
      await load(taskId);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "操作失败");
    } finally {
      setBusy(false);
    }
  }

  async function advance() {
    if (!taskId) return;
    setBusy(true);
    setError("");
    try {
      await api(`/tasks/${taskId}:advance`, { method: "POST" });
      await load(taskId);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "唤醒规划器失败");
    } finally {
      setBusy(false);
    }
  }

  async function stopIntent(intent: Intent) {
    if (!taskId) return;
    const reason = window.prompt(`停止方向「${intent.objective}」的原因：`, "与当前优先级冲突");
    if (!reason?.trim()) return;
    setBusy(true);
    try {
      await api(`/tasks/${taskId}/intents/${intent.id}:stop`, {
        method: "POST",
        body: JSON.stringify({ reason: reason.trim() }),
      });
      await load(taskId);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "停止方向失败");
    } finally {
      setBusy(false);
    }
  }

  async function retryIntent(intent: Intent) {
    if (!taskId) return;
    setBusy(true);
    try {
      await api(`/tasks/${taskId}/intents/${intent.id}:retry`, { method: "POST" });
      await load(taskId);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "重试方向失败");
    } finally {
      setBusy(false);
    }
  }

  function newIntent() {
    setModeReq({ mode: "intent", nonce: Date.now() });
    setTab("chat");
    window.setTimeout(() => {
      document.querySelector<HTMLTextAreaElement>(".wb-box textarea")?.focus();
    }, 60);
  }

  const selectedCall = calls.find((call) => call.id === selectedCallId) ?? null;
  const selectedMessage = messages.find((message) => message.id === selectedMessageId) ?? null;

  const totalTokens = (usage?.totals?.input_tokens ?? 0) + (usage?.totals?.output_tokens ?? 0);
  const meta = detail ? taskMeta(detail.task.status) : null;
  const lastActivity =
    [...messages.map((item) => item.created_at), ...calls.map((item) => item.created_at)]
      .sort()
      .at(-1) ?? detail?.task.updated_at;

  const commands = useMemo(() => {
    if (!taskId) return [];
    const list: { id: string; label: string; hint: string; run: () => void }[] = TABS.map((item) => ({
      id: `tab-${item.key}`,
      label: `转到 ${item.label}`,
      hint: "Tab",
      run: () => setTab(item.key),
    }));
    list.push({
      id: "refresh",
      label: "刷新任务数据",
      hint: "动作",
      run: () => void load(taskId),
    });
    if (detail && ["running", "paused", "queued"].includes(detail.task.status)) {
      list.push({
        id: "toggle-run",
        label: detail.task.status === "running" ? "暂停任务" : "恢复任务",
        hint: "动作",
        run: () => void toggleRun(),
      });
    }
    if (taskId) {
      for (const item of tasks.slice(0, 8)) {
        list.push({
          id: `task-${item.id}`,
          label: item.title,
          hint: `任务 · ${taskMeta(item.status).label}`,
          run: () => {
            window.location.href = `/task/?id=${encodeURIComponent(item.id)}`;
          },
        });
      }
    }
    const value = paletteQuery.trim().toLowerCase();
    return value ? list.filter((item) => item.label.toLowerCase().includes(value)) : list;
  }, [taskId, detail, tasks, paletteQuery]);

  return (
    <div className="wb-root" data-theme={theme}>
      <a className="wb-skip" href="#wb-main">跳到主内容</a>
      <Rail active="tasks" isAdmin={isAdmin} theme={theme} onToggleTheme={toggleTheme} />

      <div className="wb-main">
        <header className="wb-taskbar">
          <a className="wb-icon-btn" href="/tasks/" aria-label="返回任务列表">
            <ArrowLeft size={17} strokeWidth={1.75} />
          </a>

          <div className="wb-task-title">
            <h1>{detail?.task.title ?? (ready && !taskId ? "选择任务" : "任务工作台")}</h1>
            {detail && <span className="wb-task-id">{detail.task.id.slice(0, 8)}</span>}
          </div>

          {meta && <span className={`wb-badge ${meta.tone}`}>{meta.label}</span>}

          <div className="wb-taskbar-spacer" />

          {detail && (
            <>
              <div className="wb-budget" title="任务累计 Token">
                <span className="wb-budget-label">Token</span>
                <span className="wb-budget-num">{fmtNumber(totalTokens)}</span>
              </div>
              {["running", "paused", "queued"].includes(detail.task.status) && (
                <button className="wb-btn" onClick={() => void toggleRun()} disabled={busy}>
                  {detail.task.status === "running" ? <Pause size={13} /> : <Play size={13} />}
                  {detail.task.status === "running" ? "暂停" : "恢复"}
                </button>
              )}
              <button
                className="wb-icon-btn"
                onClick={() => void load(detail.task.id)}
                aria-label="刷新"
                title="刷新"
              >
                <RefreshCw size={15} strokeWidth={1.75} />
              </button>
              <button
                className="wb-icon-btn"
                aria-label="命令面板"
                title="命令面板 (Ctrl/Cmd+K)"
                onClick={() => {
                  setPaletteQuery("");
                  setPaletteIndex(0);
                  setPaletteOpen(true);
                }}
              >
                <MoreHorizontal size={16} strokeWidth={1.75} />
              </button>
            </>
          )}
        </header>

        {error && <div className="wb-error" role="alert">{error}</div>}

        {!ready && (
          <div className="wb-picker">
            <div className="wb-picker-inner">
              <p><Loader2 size={16} className="wb-spin" /> 正在读取任务…</p>
            </div>
          </div>
        )}

        {ready && !taskId && (
          <div className="wb-picker">
            <div className="wb-picker-inner">
              <h2>选择一个任务</h2>
              <p>进入工作台后，方向、会话、工具调用与审批都在同一页完成。</p>
              <div className="wb-picker-list">
                {tasks.map((task) => {
                  const item = taskMeta(task.status);
                  return (
                    <a className="wb-picker-row" key={task.id} href={`/task/?id=${encodeURIComponent(task.id)}`}>
                      <span className={`wb-badge ${item.tone}`}>{item.label}</span>
                      <span className="wb-title">{task.title}</span>
                      <span className="wb-sub">{task.id.slice(0, 8)}</span>
                    </a>
                  );
                })}
                {tasks.length === 0 && <p className="wb-empty">还没有任务。先到任务列表创建一个。</p>}
              </div>
            </div>
          </div>
        )}

        {ready && taskId && (
          <div className="wb-workbench">
            <IntentTree
              detail={detail}
              intents={intents}
              activeIntentId={null}
              onSelectIntent={() => {
                setInspTab("overview");
                setInspOpen(true);
              }}
              onStopIntent={(intent) => void stopIntent(intent)}
              onNewIntent={newIntent}
            />

            <section className="wb-feed" id="wb-main" aria-label="任务内容">
              <div className="wb-tabs" role="tablist">
                {TABS.map((item) => (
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
                <span className="wb-spacer" />
                {tab === "chat" && (
                  <button
                    className={`wb-follow${follow ? " on" : ""}`}
                    onClick={() => setFollow((value) => !value)}
                    aria-pressed={follow}
                    title="切换跟随最新"
                  >
                    <span className="wb-sw" />
                    {follow ? "跟随最新" : "已暂停跟随"}
                  </button>
                )}
              </div>

              {tab === "chat" && (
                <>
                  <div className="wb-feed-scroll" ref={scrollRef}>
                    <div className="wb-feed-inner">
                      <Timeline
                        messages={messages}
                        toolCalls={calls}
                        approvals={approvals}
                        selectedCallId={selectedCallId}
                        selectedMessageId={selectedMessageId}
                        onSelectCall={(id) => {
                          setSelectedCallId(id);
                          setSelectedMessageId(null);
                          setInspTab("tool");
                          setInspOpen(true);
                        }}
                        onSelectMessage={(id) => {
                          setSelectedMessageId(id);
                          setSelectedCallId(null);
                          setInspTab("message");
                          setInspOpen(true);
                        }}
                        onDecideApproval={(id, approve, reason) => void decideApproval(id, approve, reason)}
                        onAdvance={() => void advance()}
                        isAdmin={isAdmin}
                        busy={busy}
                      />
                    </div>
                  </div>

                  {canWrite ? (
                    <Composer
                      taskId={taskId}
                      detail={detail}
                      intents={intents}
                      onSent={() => void load(taskId)}
                      requestedMode={modeReq}
                    />
                  ) : (
                    <div className="wb-composer">
                      <div className="wb-composer-inner">
                        <p className="wb-impact">当前账号为只读角色，不能发送指令。需要 operator 或 admin 权限。</p>
                      </div>
                    </div>
                  )}
                </>
              )}

              {tab === "overview" && (
                <OverviewTab
                  detail={detail}
                  intents={intents}
                  todos={todos}
                  usage={usage}
                  budgets={usage?.runs ?? []}
                  onAdvance={() => void advance()}
                  busy={busy}
                />
              )}

              {tab === "directions" && (
                <DirectionsTab
                  detail={detail}
                  intents={intents}
                  todos={todos}
                  activeId={null}
                  onSelect={() => setInspOpen(true)}
                  onStop={(intent) => void stopIntent(intent)}
                  onRetry={(intent) => void retryIntent(intent)}
                  onRefreshTodos={() => void load(taskId)}
                />
              )}

              {tab === "evidence" && (
                <EvidenceTab
                  findings={findings}
                  loading={!loaded.has("evidence")}
                  activeId={selectedFindingId}
                  onOpen={(id) => {
                    setSelectedFindingId(id);
                    setInspTab("evidence");
                    setInspOpen(true);
                  }}
                />
              )}

              {tab === "traffic" && (
                <TrafficTab
                  traffic={traffic}
                  loading={!loaded.has("traffic")}
                  activeId={selectedTrafficId}
                  onOpen={(id) => {
                    setSelectedTrafficId(id);
                    setInspTab("traffic");
                    setInspOpen(true);
                  }}
                />
              )}

              {tab === "report" && <ReportTab taskId={taskId} />}

              {tab === "settings" && (
                <SettingsTab taskId={taskId} detail={detail} onRefresh={() => void load(taskId)} />
              )}
            </section>

            <Inspector
              detail={detail}
              usage={usage}
              intents={intents}
              selectedCall={selectedCall}
              selectedMessage={selectedMessage}
              findings={findings}
              traffic={traffic}
              selectedFindingId={selectedFindingId}
              selectedTrafficId={selectedTrafficId}
              tab={inspTab}
              onTab={setInspTab}
              onSelectFinding={(id) => setSelectedFindingId(id)}
              onSelectTraffic={(id) => setSelectedTrafficId(id)}
              onRefreshFindings={() => {
                if (taskId) void loadFindings(taskId);
              }}
              canReview={isAdmin || me?.role === "reviewer"}
              onClose={() => setInspOpen(false)}
              open={inspOpen}
            />
          </div>
        )}

        <footer className="wb-statusbar">
          {connected ? (
            <span className="wb-item live"><span className="wb-d" />连接正常</span>
          ) : (
            <span className="wb-item offline"><span className="wb-d" />{taskId ? "轮询/重连中" : "未连接"}</span>
          )}
          <span className="wb-sep" />
          <span className="wb-item">
            <span className="wb-mono">{calls.length}</span> 次工具调用
          </span>
          <span className="wb-sep" />
          <span className="wb-item">
            <span className="wb-mono">{fmtNumber(totalTokens)}</span> Token
          </span>
          <span className="wb-spacer" />
          {detail && (
            <span className="wb-item">
              最后活动 <span className="wb-mono">{fmtRelative(lastActivity)}</span>
            </span>
          )}
          <span className="wb-sep" />
          <button className="wb-item" onClick={() => setHelpOpen(true)} title="快捷键">
            <span className="wb-kbd">?</span> 快捷键
          </button>
        </footer>
      </div>

      {paletteOpen && (
        <div className="wb-palette-backdrop" onClick={() => setPaletteOpen(false)}>
          <div className="wb-palette" onClick={(event) => event.stopPropagation()}>
            <input
              autoFocus
              value={paletteQuery}
              onChange={(event) => {
                setPaletteQuery(event.target.value);
                setPaletteIndex(0);
              }}
              onKeyDown={(event) => {
                if (event.key === "ArrowDown") {
                  event.preventDefault();
                  setPaletteIndex((index) => Math.min(index + 1, commands.length - 1));
                }
                if (event.key === "ArrowUp") {
                  event.preventDefault();
                  setPaletteIndex((index) => Math.max(index - 1, 0));
                }
                if (event.key === "Enter") {
                  event.preventDefault();
                  const item = commands[paletteIndex];
                  if (item) {
                    setPaletteOpen(false);
                    item.run();
                  }
                }
              }}
              placeholder="跳转、搜索任务、执行动作…"
              aria-label="命令面板"
            />
            <div className="wb-palette-list">
              {commands.map((item, index) => (
                <button
                  key={item.id}
                  className={`wb-palette-row${index === paletteIndex ? " is-active" : ""}`}
                  onMouseEnter={() => setPaletteIndex(index)}
                  onClick={() => {
                    setPaletteOpen(false);
                    item.run();
                  }}
                >
                  <span>{item.label}</span>
                  <span className="wb-tag">{item.hint}</span>
                </button>
              ))}
              {commands.length === 0 && <p className="wb-empty">没有匹配项。</p>}
            </div>
            <div className="wb-palette-foot">
              <CornerDownLeft size={11} /> 执行 · Esc 关闭
            </div>
          </div>
        </div>
      )}

      {helpOpen && (
        <div className="wb-palette-backdrop" onClick={() => setHelpOpen(false)}>
          <div className="wb-palette wb-help" onClick={(event) => event.stopPropagation()}>
            <h3>键盘快捷键</h3>
            <dl>
              <dt><span className="wb-kbd">Ctrl/⌘ K</span></dt><dd>命令面板</dd>
              <dt><span className="wb-kbd">[</span> <span className="wb-kbd">]</span></dt><dd>切换 Tab</dd>
              <dt><span className="wb-kbd">A</span></dt><dd>通过待审批项</dd>
              <dt><span className="wb-kbd">R</span></dt><dd>拒绝待审批项</dd>
              <dt><span className="wb-kbd">?</span></dt><dd>打开/关闭本帮助</dd>
              <dt><span className="wb-kbd">Esc</span></dt><dd>关闭浮层</dd>
            </dl>
          </div>
        </div>
      )}
    </div>
  );
}
