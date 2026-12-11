"use client";

import {
  Activity,
  ArrowDown,
  ArrowLeft,
  Check,
  Command,
  Copy,
  MessageSquareText,
  PanelLeft,
  Pause,
  Play,
  RefreshCw,
} from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, redirectToLogin } from "@/lib/api";
import DualGraphCanvas from "@/components/wb/DualGraphCanvas";
import SettingsTab from "@/components/wb/SettingsTab";
import SideQuestionDrawer from "@/components/wb/SideQuestionDrawer";
import type {
  Approval,
  ApiUser,
  Detail,
  Finding,
  Intent,
  Message,
  Task,
  Todo,
  ToolCall,
  Traffic,
  Usage,
  WorkbenchTab,
} from "@/components/wb/types";
import { fmtNumber, fmtRelative, fmtTokens, taskMeta, toolBrief } from "@/components/wb/format";
import { Badge, Kbd } from "@/components/ui/Badge";
import { cn } from "@/components/ui/cn";
import { ConfirmDialog, PromptDialog } from "@/components/ui/Modal";
import { Skeleton } from "@/components/ui/Skeleton";
import { ToastProvider, useToast } from "@/components/ui/Toast";
import WorkbenchRail from "./WorkbenchRail";
import IntentSidebar from "./IntentSidebar";
import TimelineView, { type TimelineViewMode } from "./TimelineView";
import ComposerBar from "./ComposerBar";
import { CommandPalette, ShortcutsModal, type CommandItem } from "./CommandPalette";
import { DirectionsView, EvidenceView, OverviewView, ReportView, TrafficView } from "./WorkbenchTabs";
import BrowserTakeoverView from "./BrowserTakeoverView";

type TaskWorkbenchV2Props = { initialTaskId?: string };

const TABS: { key: WorkbenchTab; label: string }[] = [
  { key: "chat", label: "执行流" },
  { key: "graph", label: "双图画布" },
  { key: "overview", label: "概览" },
  { key: "directions", label: "方向" },
  { key: "evidence", label: "漏洞证据" },
  { key: "traffic", label: "流量" },
  { key: "browser", label: "浏览器" },
  { key: "report", label: "报告" },
  { key: "settings", label: "设置" },
];

export default function TaskWorkbenchV2(props: TaskWorkbenchV2Props) {
  return (
    <ToastProvider>
      <WorkbenchInner {...props} />
    </ToastProvider>
  );
}

function WorkbenchInner({ initialTaskId }: TaskWorkbenchV2Props) {
  const router = useRouter();
  const toast = useToast();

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

  const [busy, setBusy] = useState(false);
  const [connected, setConnected] = useState(false);
  const [follow, setFollow] = useState(true);
  const [viewMode, setViewMode] = useState<TimelineViewMode>("compact");
  const [hasEarlier, setHasEarlier] = useState(false);
  const [loadingEarlier, setLoadingEarlier] = useState(false);
  const [tab, setTab] = useState<WorkbenchTab>("chat");

  // A direction parked on a captcha is one click away from being unblocked, but
  // only if that click also lands the operator on the browser tab: otherwise they
  // take the page over and have nowhere to look at it.
  const startTakeoverFor = async (intent: Intent) => {
    try {
      await api(`/tasks/${encodeURIComponent(taskId ?? "")}/browser:takeover`, {
        method: "POST",
        body: JSON.stringify({ minutes: 15 }),
      });
      setActiveIntentId(intent.id);
      setTab("browser");
      toast.success("已接管浏览器", "把这一步做完后点交还，方向会自动恢复");
    } catch (cause) {
      toast.error("接管失败", cause instanceof Error ? cause.message : "请稍后重试");
    }
  };
  const [activeIntentId, setActiveIntentId] = useState<string | null>(null);
  const [focusMessages, setFocusMessages] = useState<Message[]>([]);
  const activeIntentRef = useRef<string | null>(null);
  const [selectedCallId, setSelectedCallId] = useState<string | null>(null);
  const [selectedMessageId, setSelectedMessageId] = useState<string | null>(null);
  const [selectedFindingId, setSelectedFindingId] = useState<string | null>(null);
  const [selectedTrafficId, setSelectedTrafficId] = useState<string | null>(null);

  const [leftOpen, setLeftOpen] = useState(true);
  const [leftWidth, setLeftWidth] = useState(276);

  const [modeReq, setModeReq] = useState<{ mode: string; nonce: number; prefill?: string; criteria?: string }>({
    mode: "ask",
    nonce: 0,
  });
  const [loaded, setLoaded] = useState<Set<string>>(new Set());
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [helpOpen, setHelpOpen] = useState(false);
  const [sideOpen, setSideOpen] = useState(false);
  const [sideInitialQ, setSideInitialQ] = useState("");
  const [unreadCount, setUnreadCount] = useState(0);
  const [copiedId, setCopiedId] = useState(false);

  // Dialog states (replacing native window.confirm & window.prompt)
  const [confirmPauseOpen, setConfirmPauseOpen] = useState(false);
  const [stopIntentTarget, setStopIntentTarget] = useState<Intent | null>(null);
  const [confirmApproveTarget, setConfirmApproveTarget] = useState<Approval | null>(null);
  const [rejectApproveTarget, setRejectApproveTarget] = useState<Approval | null>(null);

  const scrollRef = useRef<HTMLDivElement | null>(null);
  const prevStreamLenRef = useRef(0);
  const abortRef = useRef<AbortController | null>(null);

  // Initial URL + auth + theme bootstrap
  useEffect(() => {
    const saved = localStorage.getItem("wb-theme");
    if (saved === "light" || saved === "dark") setTheme(saved);
    if (!initialTaskId) {
      const params = new URLSearchParams(window.location.search);
      const id = params.get("id");
      if (id) setTaskId(id);
      const nextTab = params.get("tab") as WorkbenchTab | null;
      if (nextTab && TABS.some((item) => item.key === nextTab)) setTab(nextTab);
      const prefill = params.get("prefill");
      if (prefill) {
        setModeReq({
          mode: "intent",
          nonce: Date.now(),
          prefill,
          criteria: params.get("criteria") ?? "取得跨身份/参数差分或真实边界验证观察证据",
        });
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

  const load = useCallback(
    async (id: string) => {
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
        // A full page means older rows almost certainly exist; the API caps a
        // page at 400 messages / 200 calls.
        setHasEarlier(nextMessages.length >= 400 || nextCalls.length >= 200);
        setApprovals(nextApprovals.filter((item) => item.task_id === id));
        setUsage(nextUsage);
        setTodos(nextTodos);
      } catch (cause) {
        const status = (cause as Error & { status?: number }).status;
        if (status === 401) {
          redirectToLogin();
          return;
        }
        toast.error("加载任务失败", cause instanceof Error ? cause.message : undefined);
      }
    },
    [toast],
  );

  const loadFindings = useCallback(
    async (id: string) => {
      try {
        setFindings(await api<Finding[]>(`/findings?task_id=${encodeURIComponent(id)}`));
        setLoaded((prior) => new Set(prior).add("evidence"));
      } catch (cause) {
        toast.error("加载漏洞证据失败", cause instanceof Error ? cause.message : undefined);
      }
    },
    [toast],
  );

  const loadTraffic = useCallback(
    async (id: string) => {
      try {
        setTraffic(await api<Traffic[]>(`/traffic?task_id=${encodeURIComponent(id)}&limit=100`));
        setLoaded((prior) => new Set(prior).add("traffic"));
      } catch (cause) {
        toast.error("加载流量失败", cause instanceof Error ? cause.message : undefined);
      }
    },
    [toast],
  );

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
    setActiveIntentId(null);
    setLoaded(new Set(["chat"]));
    void load(taskId);
  }, [taskId, load]);

  useEffect(() => {
    if (!taskId) return;
    const needsFindings = tab === "evidence" || tab === "graph";
    const needsTraffic = tab === "traffic" || tab === "graph" || tab === "evidence";
    if (needsFindings && !loaded.has("evidence")) void loadFindings(taskId);
    if (needsTraffic && !loaded.has("traffic")) void loadTraffic(taskId);
  }, [tab, taskId, loaded, loadFindings, loadTraffic]);

  // Incremental resource refresh driven by fine-grained SSE event kinds
  const loadPartial = useCallback(
    async (id: string, kinds: Set<string>) => {
      abortRef.current?.abort();
      const ctrl = new AbortController();
      abortRef.current = ctrl;
      const sig = ctrl.signal;
      if (kinds.has("all") || kinds.size === 0) {
        await load(id);
        return;
      }
      try {
        const jobs: Promise<unknown>[] = [];
        if (kinds.has("task") || kinds.has("intent")) {
          jobs.push(api<Detail>(`/tasks/${id}`, { signal: sig }).then(setDetail));
          jobs.push(api<Intent[]>(`/tasks/${id}/intents`, { signal: sig }).then(setIntents));
        }
        if (kinds.has("message") || kinds.has("conversation")) {
          jobs.push(api<Message[]>(`/tasks/${id}/conversation`, { signal: sig }).then(setMessages));
          if (activeIntentRef.current) {
            jobs.push(
              api<Message[]>(`/tasks/${id}/conversation?intent_id=${encodeURIComponent(activeIntentRef.current)}`, { signal: sig })
                .then(setFocusMessages)
                .catch(() => {}),
            );
          }
          // Run ids (used to filter a direction's stream) live in usage; without
          // this a worker that just started streams messages the filter drops.
          jobs.push(api<Usage>(`/tasks/${id}/usage`, { signal: sig }).then(setUsage).catch(() => {}));
        }
        if (kinds.has("tool_call") || kinds.has("usage")) {
          jobs.push(api<ToolCall[]>(`/tasks/${id}/tool-calls`, { signal: sig }).then(setCalls));
          jobs.push(api<Usage>(`/tasks/${id}/usage`, { signal: sig }).then(setUsage).catch(() => {}));
        }
        if (kinds.has("todo")) {
          jobs.push(api<Todo[]>(`/tasks/${id}/todos`, { signal: sig }).then(setTodos).catch(() => {}));
        }
        if (kinds.has("approval")) {
          jobs.push(
            api<Approval[]>("/approvals", { signal: sig })
              .then((list) => setApprovals(list.filter((item) => item.task_id === id)))
              .catch(() => {}),
          );
        }
        if (kinds.has("finding") || kinds.has("review")) {
          jobs.push(api<Finding[]>(`/findings?task_id=${encodeURIComponent(id)}`, { signal: sig }).then(setFindings).catch(() => {}));
        }
        if (kinds.has("traffic") || kinds.has("tool_call")) {
          jobs.push(api<Traffic[]>(`/traffic?task_id=${encodeURIComponent(id)}&limit=100`, { signal: sig }).then(setTraffic).catch(() => {}));
        }
        if (jobs.length === 0) {
          await load(id);
          return;
        }
        await Promise.all(jobs);
      } catch {
        /* aborted or transient network error */
      }
    },
    [load],
  );

  // SSE live updates (fine-grained incremental batching)
  useEffect(() => {
    if (!taskId) return;
    const stream = new EventSource(`/api/v1/tasks/${taskId}/events`);
    let timer: number | undefined;
    let dropped = false;
    const dirtyKinds = new Set<string>();

    const flush = () => {
      const snapshot = new Set(dirtyKinds);
      dirtyKinds.clear();
      void loadPartial(taskId, snapshot);
    };

    const onEvent = (ev: MessageEvent) => {
      try {
        const payload = ev.data ? (JSON.parse(String(ev.data)) as { kind?: string }) : null;
        const kind = payload?.kind?.toLowerCase() ?? "";
        if (kind.startsWith("tool")) dirtyKinds.add("tool_call");
        else if (kind.startsWith("message") || kind.startsWith("conv")) dirtyKinds.add("message");
        else if (kind.startsWith("finding") || kind.startsWith("review")) dirtyKinds.add("finding");
        else if (kind.startsWith("intent") || kind.startsWith("task") || kind.startsWith("run")) {
          dirtyKinds.add("task");
          dirtyKinds.add("tool_call");
          dirtyKinds.add("message");
        } else if (kind.startsWith("approval")) dirtyKinds.add("approval");
        else if (kind.startsWith("todo")) dirtyKinds.add("todo");
        else dirtyKinds.add("all");
      } catch {
        dirtyKinds.add("all");
      }
      window.clearTimeout(timer);
      timer = window.setTimeout(flush, 200);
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
    stream.addEventListener("change", onEvent as EventListener);
    return () => {
      window.clearTimeout(timer);
      abortRef.current?.abort();
      stream.close();
      setConnected(false);
    };
  }, [taskId, load, loadPartial]);

  // Auto-follow bottom of execution stream & track unread events when scroll-locked
  useEffect(() => {
    const totalLen = messages.length + calls.length + approvals.length;
    const delta = Math.max(0, totalLen - prevStreamLenRef.current);
    prevStreamLenRef.current = totalLen;

    if (tab !== "chat") return;
    if (follow) {
      setUnreadCount(0);
      const node = scrollRef.current;
      if (node) node.scrollTop = node.scrollHeight;
    } else if (delta > 0) {
      setUnreadCount((c) => c + delta);
    }
  }, [messages, calls, approvals, follow, tab]);

  // Sync URL query params
  useEffect(() => {
    if (!taskId) return;
    const params = new URLSearchParams();
    params.set("id", taskId);
    if (tab !== "chat") params.set("tab", tab);
    window.history.replaceState(null, "", `/task/?${params.toString()}`);
  }, [taskId, tab]);

  const pendingApproval = approvals.find((item) => item.status === "pending") ?? null;
  const isAdmin = me?.role === "admin";
  const canWrite = me?.role === "admin" || me?.role === "operator";

  const decideApproval = useCallback(
    async (id: string, approve: boolean, reason: string) => {
      setBusy(true);
      try {
        await api(`/approvals/${id}:${approve ? "approve" : "reject"}`, {
          method: "POST",
          body: JSON.stringify({ reason }),
        });
        toast.success(approve ? "已通过审批" : "已拒绝审批");
        if (taskId) await load(taskId);
      } catch (cause) {
        toast.error("审批操作失败", cause instanceof Error ? cause.message : undefined);
      } finally {
        setBusy(false);
      }
    },
    [taskId, load, toast],
  );

  // Global keyboard shortcuts
  useEffect(() => {
    function handler(event: KeyboardEvent) {
      const target = event.target as HTMLElement | null;
      const typing =
        !!target &&
        (["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName) || target.isContentEditable);

      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        setPaletteOpen((v) => !v);
        return;
      }
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "b") {
        event.preventDefault();
        setLeftOpen((v) => !v);
        return;
      }
      if ((event.metaKey || event.ctrlKey) && event.key === "/") {
        event.preventDefault();
        setSideOpen((v) => !v);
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
      } else if (event.key === "]") {
        event.preventDefault();
        const index = TABS.findIndex((item) => item.key === tab);
        setTab(TABS[(index + 1) % TABS.length].key);
      } else if (event.key === "?") {
        event.preventDefault();
        setHelpOpen((v) => !v);
      } else if (isAdmin && pendingApproval && (event.key === "a" || event.key === "A")) {
        event.preventDefault();
        setConfirmApproveTarget(pendingApproval);
      } else if (isAdmin && pendingApproval && (event.key === "r" || event.key === "R")) {
        event.preventDefault();
        setRejectApproveTarget(pendingApproval);
      }
    }
    window.addEventListener("keydown", handler);
    return () => window.removeEventListener("keydown", handler);
  }, [tab, isAdmin, pendingApproval]);

  function toggleTheme() {
    setTheme((prior) => {
      const next = prior === "dark" ? "light" : "dark";
      localStorage.setItem("wb-theme", next);
      document.documentElement.dataset.wbTheme = next;
      document.documentElement.style.colorScheme = next;
      return next;
    });
  }

  async function executeToggleRun(pause: boolean) {
    if (!taskId) return;
    setBusy(true);
    try {
      await api(`/tasks/${taskId}:${pause ? "pause" : "resume"}`, { method: "POST" });
      toast.success(pause ? "任务已暂停" : "任务已恢复运行");
      await load(taskId);
    } catch (cause) {
      toast.error("操作失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
      setConfirmPauseOpen(false);
    }
  }

  async function advance() {
    if (!taskId) return;
    setBusy(true);
    try {
      await api(`/tasks/${taskId}:advance`, { method: "POST" });
      toast.info("已唤醒规划器");
      await load(taskId);
    } catch (cause) {
      toast.error("唤醒规划器失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  async function startTask() {
    if (!taskId || !detail) return;
    setBusy(true);
    try {
      await api(`/tasks/${taskId}:start`, {
        method: "POST",
        body: JSON.stringify({ version: detail.task.version }),
      });
      toast.success("任务已启动，Planner 正在拆解目标");
      await load(taskId);
    } catch (cause) {
      toast.error("启动任务失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  async function executeStopIntent(intent: Intent, reason: string) {
    if (!taskId) return;
    setBusy(true);
    try {
      await api(`/tasks/${taskId}/intents/${intent.id}:stop`, {
        method: "POST",
        body: JSON.stringify({ reason }),
      });
      toast.success("方向已停止");
      await load(taskId);
    } catch (cause) {
      toast.error("停止方向失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
      setStopIntentTarget(null);
    }
  }

  async function retryIntent(intent: Intent) {
    if (!taskId) return;
    setBusy(true);
    try {
      await api(`/tasks/${taskId}/intents/${intent.id}:retry`, { method: "POST" });
      toast.success("已重新派发该方向");
      await load(taskId);
    } catch (cause) {
      toast.error("重试方向失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  function startResize(side: "left", startX: number) {
    const initial = leftWidth;
    const onMove = (event: PointerEvent) => {
      const delta = event.clientX - startX;
      setLeftWidth(Math.max(220, Math.min(420, initial + delta)));
    };
    const onUp = () => {
      window.removeEventListener("pointermove", onMove);
      window.removeEventListener("pointerup", onUp);
      document.body.style.cursor = "";
      document.body.style.userSelect = "";
    };
    document.body.style.cursor = "col-resize";
    document.body.style.userSelect = "none";
    window.addEventListener("pointermove", onMove);
    window.addEventListener("pointerup", onUp);
  }

  const activeIntent = intents.find((i) => i.id === activeIntentId) ?? null;
  useEffect(() => {
    activeIntentRef.current = activeIntentId;
    if (!taskId || !activeIntentId) {
      setFocusMessages([]);
      return;
    }
    let live = true;
    api<Message[]>(`/tasks/${taskId}/conversation?intent_id=${encodeURIComponent(activeIntentId)}`)
      .then((items) => {
        if (live) setFocusMessages(items);
      })
      .catch(() => {
        if (live) setFocusMessages([]);
      });
    return () => {
      live = false;
    };
  }, [taskId, activeIntentId]);

  async function loadEarlier() {
    if (!taskId || loadingEarlier) return;
    setLoadingEarlier(true);
    try {
      const oldest = [...messages.map((m) => m.created_at), ...calls.map((c) => c.created_at)].sort()[0];
      if (!oldest) return;
      const cursor = encodeURIComponent(oldest);
      const [olderMessages, olderCalls] = await Promise.all([
        api<Message[]>(`/tasks/${taskId}/conversation?before=${cursor}`).catch(() => [] as Message[]),
        api<ToolCall[]>(`/tasks/${taskId}/tool-calls?before=${cursor}`).catch(() => [] as ToolCall[]),
      ]);
      setMessages((prior) => {
        const seen = new Set(prior.map((m) => m.id));
        return [...olderMessages.filter((m) => !seen.has(m.id)), ...prior];
      });
      setCalls((prior) => {
        const seen = new Set(prior.map((c) => c.id));
        return [...olderCalls.filter((c) => !seen.has(c.id)), ...prior];
      });
      if (olderMessages.length < 400 && olderCalls.length < 200) setHasEarlier(false);
    } catch (cause) {
      toast.error("加载更早的过程失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setLoadingEarlier(false);
    }
  }

  const intentById = useMemo(() => new Map(intents.map((i) => [i.id, i])), [intents]);
  const activeIntentRunIds = useMemo(() => {
    if (!activeIntentId || !usage) return new Set<string>();
    return new Set(usage.runs.filter((r) => r.intent_id === activeIntentId).map((r) => r.run_id));
  }, [activeIntentId, usage]);
  const runToIntent = useMemo(() => {
    const map = new Map<string, Intent>();
    if (!usage) return map;
    const intentById = new Map(intents.map((i) => [i.id, i]));
    for (const run of usage.runs) {
      const matched = intentById.get(run.intent_id);
      if (matched) map.set(run.run_id, matched);
    }
    return map;
  }, [usage, intents]);

  const usageInput = usage?.totals?.input_tokens ?? 0;
  const usageOutput = usage?.totals?.output_tokens ?? 0;
  const usageCached = usage?.totals?.cached_tokens ?? 0;
  const totalTokens = usageInput + usageOutput;
  const meta = detail ? taskMeta(detail.task.status) : null;
  const lastActivity =
    [...messages.map((item) => item.created_at), ...calls.map((item) => item.created_at)]
      .sort()
      .at(-1) ?? detail?.task.updated_at;

  const runningIntents = useMemo(
    () => intents.filter((i) => i.status === "running" || i.status === "leased"),
    [intents],
  );
  const latestActiveCall = calls[calls.length - 1] ?? null;
  const latestBrief = latestActiveCall ? toolBrief(latestActiveCall) : null;

  const commands = useMemo<CommandItem[]>(() => {
    if (!taskId) return [];
    const list: CommandItem[] = [
      ...TABS.map((item) => ({
        id: `tab-${item.key}`,
        group: "工作区视图",
        label: `切换到 ${item.label}`,
        hint: "Tab",
        run: () => setTab(item.key),
      })),
      {
        id: "toggle-left",
        group: "面板控制",
        label: leftOpen ? "收起左侧方向栏" : "展开左侧方向栏",
        hint: "⌘B",
        run: () => setLeftOpen((v) => !v),
      },
      {
        id: "toggle-side-btw",
        group: "面板控制",
        label: sideOpen ? "关闭旁路快问 (/btw)" : "打开旁路快问 (/btw)",
        hint: "⌘/",
        run: () => setSideOpen((v) => !v),
      },
      {
        id: "refresh",
        group: "任务操作",
        label: "刷新任务数据",
        run: () => void load(taskId),
      },
      {
        id: "advance",
        group: "任务操作",
        label: detail?.task.status === "draft" ? "启动任务" : "唤醒规划器",
        run: () => void (detail?.task.status === "draft" ? startTask() : advance()),
      },
    ];

    if (detail && ["running", "paused", "queued"].includes(detail.task.status)) {
      const isRunning = detail.task.status === "running";
      list.push({
        id: "toggle-run",
        group: "任务操作",
        label: isRunning ? "暂停任务" : "恢复运行任务",
        run: () => {
          if (isRunning) setConfirmPauseOpen(true);
          else void executeToggleRun(false);
        },
      });
    }

    for (const item of tasks.slice(0, 8)) {
      list.push({
        id: `task-${item.id}`,
        group: "切换任务",
        label: item.title,
        hint: taskMeta(item.status).label,
        run: () => {
          setTaskId(item.id);
          router.push(`/task/?id=${encodeURIComponent(item.id)}`);
        },
      });
    }
    return list;
  }, [taskId, detail, tasks, leftOpen, sideOpen, router, load]);

  return (
    <div className="tf-shell fixed inset-0 z-20 flex overflow-hidden">
      <WorkbenchRail
        active="tasks"
        isAdmin={isAdmin}
        theme={theme}
        onToggleTheme={toggleTheme}
        defaultExpanded={false}
      />

      <div className="flex min-w-0 flex-1 flex-col">
        {/* Top Header Bar */}
        <header className="flex h-12 shrink-0 items-center gap-2.5 border-b border-[var(--tf-border)] bg-[var(--tf-surface)] px-3.5">
          <Link
            href="/tasks/"
            title="返回挖掘任务列表"
            className="flex h-7 w-7 items-center justify-center rounded-md text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
          >
            <ArrowLeft size={15} />
          </Link>

          <div className="flex min-w-0 items-center gap-2">
            <Link
              href="/tasks/"
              className="hidden text-[12px] text-[var(--tf-text-muted)] transition hover:text-[var(--tf-text)] sm:inline"
            >
              挖掘任务
            </Link>
            <span className="hidden text-[12px] text-[var(--tf-text-muted)]/50 sm:inline">/</span>
            <h1 className="truncate text-[13.5px] font-semibold tracking-[-0.01em] text-[var(--tf-text)]">
              {detail?.task.title ?? (ready && !taskId ? "选择任务" : "任务工作台")}
            </h1>

            {detail && (
              <button
                type="button"
                title="点击复制任务 ID"
                onClick={() => {
                  void navigator.clipboard.writeText(detail.task.id);
                  setCopiedId(true);
                  toast.success("已复制任务 ID");
                  window.setTimeout(() => setCopiedId(false), 1500);
                }}
                className="tf-mono hidden items-center gap-1 rounded border border-[var(--tf-border)] bg-[var(--tf-surface-2)] px-1.5 py-0.5 text-[10.5px] text-[var(--tf-text-muted)] transition hover:border-[var(--tf-border-strong)] hover:text-[var(--tf-text)] md:inline-flex"
              >
                {detail.task.id.slice(0, 8)}
                {copiedId ? <Check size={10} className="text-[var(--tf-success)]" /> : <Copy size={10} />}
              </button>
            )}

            {meta && (
              <Badge
                tone={
                  meta.tone === "run"
                    ? "success"
                    : meta.tone === "warn"
                      ? "warn"
                      : meta.tone === "high"
                        ? "danger"
                        : "info"
                }
                dot
                pulse={detail?.task.status === "running"}
              >
                {meta.label}
              </Badge>
            )}
          </div>

          <div className="flex-1" />

          {detail && (
            <div className="flex items-center gap-1.5">
              {/* Token pill */}
              <div
                title={`任务累计 Token：输入 ${fmtNumber(usageInput)} · 缓存命中 ${fmtNumber(usageCached)} · 输出 ${fmtNumber(usageOutput)}`}
                className="hidden h-7.5 items-center gap-1.5 rounded-lg border border-[var(--tf-border)] bg-[var(--tf-canvas)]/60 px-2.5 text-[11.5px] sm:flex"
              >
                <span className="text-[var(--tf-text-muted)]">Token</span>
                <span className="tf-mono text-[var(--tf-text-muted)]">入</span>
                <span className="tf-mono font-semibold text-[var(--tf-text)] tabular-nums">{fmtTokens(usageInput)}</span>
                <span className="text-[var(--tf-text-muted)]">·</span>
                <span className="tf-mono text-[var(--tf-text-muted)]">缓</span>
                <span className="tf-mono font-semibold text-[var(--tf-text)] tabular-nums">{fmtTokens(usageCached)}</span>
                <span className="text-[var(--tf-text-muted)]">·</span>
                <span className="tf-mono text-[var(--tf-text-muted)]">出</span>
                <span className="tf-mono font-semibold text-[var(--tf-text)] tabular-nums">{fmtTokens(usageOutput)}</span>
              </div>

              {["running", "paused", "queued"].includes(detail.task.status) && (
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => {
                    if (detail.task.status === "running") setConfirmPauseOpen(true);
                    else void executeToggleRun(false);
                  }}
                  className={cn(
                    "inline-flex h-7.5 items-center gap-1.5 rounded-lg border px-2.5 text-[12px] font-medium transition disabled:opacity-40",
                    detail.task.status === "running"
                      ? "border-[var(--tf-border-strong)] bg-[var(--tf-surface-2)] text-[var(--tf-text)] hover:border-[var(--tf-warn-border)] hover:text-[var(--tf-warn)]"
                      : "border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)] text-[var(--tf-accent)] hover:bg-[var(--tf-accent)] hover:text-[var(--tf-on-accent)]",
                  )}
                >
                  {detail.task.status === "running" ? <Pause size={12} /> : <Play size={12} />}
                  {detail.task.status === "running" ? "暂停" : "恢复"}
                </button>
              )}

              <button
                type="button"
                onClick={() => void load(detail.task.id)}
                title="刷新数据"
                aria-label="刷新任务数据"
                className="flex h-7.5 w-7.5 items-center justify-center rounded-lg border border-[var(--tf-border)] text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
              >
                <RefreshCw size={13} />
              </button>

              <button
                type="button"
                onClick={() => setSideOpen((v) => !v)}
                title="旁路快问 (/btw · ⌘/)"
                aria-pressed={sideOpen}
                className={cn(
                  "inline-flex h-7.5 items-center gap-1.5 rounded-lg border px-2.5 text-[11.5px] font-medium transition",
                  sideOpen
                    ? "border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)] text-[var(--tf-accent)]"
                    : "border-[var(--tf-border)] bg-[var(--tf-canvas)]/50 text-[var(--tf-text-secondary)] hover:border-[var(--tf-border-strong)] hover:text-[var(--tf-text)]",
                )}
              >
                <MessageSquareText size={13} />
                <span className="hidden md:inline">旁路快问</span>
                <Kbd>/btw</Kbd>
              </button>

              <button
                type="button"
                onClick={() => setPaletteOpen(true)}
                title="命令面板 (⌘K)"
                className="hidden h-7.5 items-center gap-1.5 rounded-lg border border-[var(--tf-border)] bg-[var(--tf-canvas)]/50 px-2 text-[11.5px] text-[var(--tf-text-muted)] transition hover:border-[var(--tf-border-strong)] hover:text-[var(--tf-text)] lg:inline-flex"
              >
                <Command size={12} />
                <Kbd>K</Kbd>
              </button>

              <span className="mx-0.5 h-4 w-px bg-[var(--tf-border)]" />

              <button
                type="button"
                onClick={() => setLeftOpen((v) => !v)}
                title={leftOpen ? "收起左侧方向栏 (⌘B)" : "展开左侧方向栏 (⌘B)"}
                aria-pressed={leftOpen}
                className={cn(
                  "flex h-7.5 w-7.5 items-center justify-center rounded-lg border transition",
                  leftOpen
                    ? "border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)] text-[var(--tf-accent)]"
                    : "border-[var(--tf-border)] text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]",
                )}
              >
                <PanelLeft size={14} />
              </button>

            </div>
          )}
        </header>

        {/* Loading / Task Picker */}
        {!ready && (
          <div className="mx-auto w-full max-w-[720px] space-y-3 p-10">
            <Skeleton className="h-8 w-48" />
            <Skeleton className="h-14 w-full" />
            <Skeleton className="h-14 w-full" />
          </div>
        )}

        {ready && !taskId && (
          <div className="flex-1 overflow-y-auto px-6 py-10">
            <div className="mx-auto max-w-[740px]">
              <h2 className="text-[20px] font-semibold tracking-tight text-[var(--tf-text)]">选择一个任务</h2>
              <p className="mt-1 text-[13px] text-[var(--tf-text-secondary)]">
                进入工作台后，左侧方向、中间执行流与顶部证据/流量视图在同一任务下联动。
              </p>
              <div className="mt-6 space-y-2">
                {tasks.map((task) => {
                  const item = taskMeta(task.status);
                  return (
                    <Link
                      key={task.id}
                      href={`/task/?id=${encodeURIComponent(task.id)}`}
                      className="flex items-center gap-3 rounded-xl border border-[var(--tf-border)] bg-[var(--tf-surface)] px-4 py-3 transition hover:border-[var(--tf-accent-border)] hover:bg-[var(--tf-hover)]"
                    >
                      <Badge tone={item.tone === "run" ? "success" : item.tone === "warn" ? "warn" : "info"}>
                        {item.label}
                      </Badge>
                      <span className="min-w-0 flex-1 truncate text-[13.5px] font-medium text-[var(--tf-text)]">
                        {task.title}
                      </span>
                      <span className="tf-mono text-[11px] text-[var(--tf-text-muted)]">
                        {task.id.slice(0, 8)}
                      </span>
                    </Link>
                  );
                })}
                {tasks.length === 0 && (
                  <div className="rounded-xl border border-dashed border-[var(--tf-border)] py-12 text-center text-[13px] text-[var(--tf-text-muted)]">
                    还没有任务，先去{" "}
                    <Link href="/tasks/new/" className="text-[var(--tf-accent)] underline">
                      创建新任务
                    </Link>
                    。
                  </div>
                )}
              </div>
            </div>
          </div>
        )}

        {/* Resizable workbench: direction rail + execution stream */}
        {ready && taskId && (
          <div className="flex min-h-0 flex-1 overflow-hidden">
            {leftOpen && (
              <>
                <IntentSidebar
                  detail={detail}
                  intents={intents}
                  activeIntentId={activeIntentId}
                  width={leftWidth}
                  onSelectIntent={(id) => setActiveIntentId(id)}
                  onStopIntent={(intent) => setStopIntentTarget(intent)}
                  onTakeoverIntent={(intent) => void startTakeoverFor(intent)}
                  onRetryIntent={(intent) => void retryIntent(intent)}
                  onNewIntent={() => {
                    setModeReq({ mode: "intent", nonce: Date.now() });
                    setTab("chat");
                  }}
                />
                <div
                  role="separator"
                  aria-orientation="vertical"
                  aria-label="调整左侧方向栏宽度"
                  onPointerDown={(e) => startResize("left", e.clientX)}
                  className="group relative z-10 -mx-[3px] w-[6px] shrink-0 cursor-col-resize"
                >
                  <div className="mx-auto h-full w-[2px] bg-transparent transition group-hover:bg-[var(--tf-accent)]" />
                </div>
              </>
            )}

            {/* Center Stage */}
            <main className="flex min-h-0 min-w-0 flex-1 flex-col bg-[var(--tf-canvas)]">
              {/* Sub-navigation Tabs */}
              <div className="flex h-11 shrink-0 items-center gap-1 border-b border-[var(--tf-border)] bg-[var(--tf-surface)]/50 px-3.5">
                <div className="flex items-center gap-0.5 overflow-x-auto" role="tablist">
                  {TABS.map((item) => {
                    const active = tab === item.key;
                    const count =
                      item.key === "evidence" && findings.length > 0
                        ? findings.length
                        : item.key === "traffic" && traffic.length > 0
                          ? traffic.length
                          : null;
                    return (
                      <button
                        key={item.key}
                        type="button"
                        role="tab"
                        aria-selected={active}
                        onClick={() => setTab(item.key)}
                        className={cn(
                          "relative flex h-11 shrink-0 items-center gap-1.5 px-2.5 text-[12.5px] font-medium transition",
                          active
                            ? "text-[var(--tf-text)]"
                            : "text-[var(--tf-text-muted)] hover:text-[var(--tf-text-secondary)]",
                        )}
                      >
                        <span>{item.label}</span>
                        {count !== null && (
                          <span className="tf-mono rounded bg-[var(--tf-hover)] px-1.5 py-0.5 text-[10px] text-[var(--tf-text-muted)] tabular-nums">
                            {count}
                          </span>
                        )}
                        {active && (
                          <span className="absolute right-2 bottom-0 left-2 h-[2px] rounded-t bg-[var(--tf-accent)]" />
                        )}
                      </button>
                    );
                  })}
                </div>

                <div className="flex-1" />

                {tab === "chat" && (
                  <div className="flex shrink-0 items-center gap-2">
                    <div className="inline-flex items-center rounded-lg border border-[var(--tf-border)] bg-[var(--tf-canvas)]/70 p-0.5 text-[11px]">
                      <button
                        type="button"
                        onClick={() => setViewMode("compact")}
                        className={cn(
                          "rounded-md px-2 py-0.5 font-medium transition",
                          viewMode === "compact"
                            ? "bg-[var(--tf-active)] text-[var(--tf-text)]"
                            : "text-[var(--tf-text-muted)] hover:text-[var(--tf-text-secondary)]",
                        )}
                      >
                        精简
                      </button>
                      <button
                        type="button"
                        onClick={() => setViewMode("detailed")}
                        className={cn(
                          "rounded-md px-2 py-0.5 font-medium transition",
                          viewMode === "detailed"
                            ? "bg-[var(--tf-active)] text-[var(--tf-text)]"
                            : "text-[var(--tf-text-muted)] hover:text-[var(--tf-text-secondary)]",
                        )}
                      >
                        完整过程
                      </button>
                    </div>

                    <button
                      type="button"
                      aria-pressed={follow}
                      onClick={() => setFollow((v) => !v)}
                      className="flex shrink-0 items-center gap-2 rounded-md px-2 py-1 text-[11.5px] text-[var(--tf-text-secondary)] transition hover:bg-[var(--tf-hover)]"
                    >
                      <span
                        className={cn(
                          "relative inline-flex h-3.5 w-6.5 items-center rounded-full transition-colors",
                          follow ? "bg-[var(--tf-accent)]" : "bg-[var(--tf-border-strong)]",
                        )}
                      >
                        <span
                          className={cn(
                            "h-2.5 w-2.5 rounded-full bg-[var(--tf-surface)] transition-transform",
                            follow ? "translate-x-3.5" : "translate-x-0.5",
                          )}
                        />
                      </span>
                      <span className="hidden sm:inline">{follow ? "跟随最新" : "暂停跟随"}</span>
                    </button>
                  </div>
                )}
              </div>

              {/* Live Worker Pulse Bar */}
              {detail && (detail.task.status === "running" || detail.task.status === "settling") && (
                <div className="flex shrink-0 flex-wrap items-center gap-2.5 border-b border-[var(--tf-border)] bg-[var(--tf-accent-soft)]/45 px-3.5 py-1.5 text-[11.5px]">
                  <span className="inline-flex items-center gap-1.5 font-medium text-[var(--tf-accent)]">
                    <Activity size={12} className="animate-pulse" />
                    {runningIntents.length > 0 ? `${runningIntents.length} 个方向并发探测中` : "调度器巡检中"}
                  </span>
                  {runningIntents.slice(0, 2).map((it) => (
                    <button
                      key={it.id}
                      type="button"
                      onClick={() => {
                        setActiveIntentId(it.id);
                      }}
                      className="inline-flex max-w-[240px] items-center gap-1 rounded-md border border-[var(--tf-accent-border)] bg-[var(--tf-surface)] px-2 py-0.5 text-[11px] text-[var(--tf-text)] transition hover:border-[var(--tf-accent)]"
                    >
                      <span className="h-1.5 w-1.5 shrink-0 rounded-full bg-[var(--tf-success)] tf-pulse-dot" />
                      <span className="truncate">{it.objective}</span>
                    </button>
                  ))}
                  {latestBrief && (
                    <span className="tf-mono ml-auto hidden max-w-[320px] truncate text-[11px] text-[var(--tf-text-secondary)] xl:inline">
                      最新动作：{latestBrief.tag ?? (latestBrief.method || latestActiveCall?.name)} · {latestBrief.target}
                    </span>
                  )}
                </div>
              )}

              {/* Active Tab Panel */}
              {tab === "chat" && (
                <>
                  <div className="relative flex min-h-0 flex-1 flex-col">
                    <div
                      ref={scrollRef}
                      onScroll={(e) => {
                        const el = e.currentTarget;
                        const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight < 72;
                        if (atBottom && !follow) {
                          setFollow(true);
                          setUnreadCount(0);
                        } else if (!atBottom && follow) {
                          setFollow(false);
                        }
                      }}
                      className="min-h-0 flex-1 overflow-y-auto"
                    >
                      <TimelineView
                        messages={messages}
                        onLoadEarlier={() => void loadEarlier()}
                        loadingEarlier={loadingEarlier}
                        hasEarlier={hasEarlier}
                        toolCalls={calls}
                        approvals={approvals}
                        activeIntent={activeIntent}
                        activeIntentRunIds={activeIntentRunIds}
                        runToIntent={runToIntent}
                        intentById={intentById}
                        focusMessages={focusMessages}
                        viewMode={viewMode}
                        onSelectIntent={(id) => setActiveIntentId(id)}
                        onClearIntentFilter={() => setActiveIntentId(null)}
                        selectedCallId={selectedCallId}
                        selectedMessageId={selectedMessageId}
                        onSelectCall={(id) => {
                          setSelectedCallId(id);
                          setSelectedMessageId(null);
                        }}
                        onSelectMessage={(id) => {
                          setSelectedMessageId(id);
                          setSelectedCallId(null);
                        }}
                        onDecideApproval={(id, approve, reason) => void decideApproval(id, approve, reason)}
                        onAdvance={() => void advance()}
                        onStart={() => void startTask()}
                        status={detail?.task.status}
                        isAdmin={isAdmin}
                        busy={busy}
                      />
                    </div>

                    {!follow && unreadCount > 0 && (
                      <button
                        type="button"
                        onClick={() => {
                          setFollow(true);
                          setUnreadCount(0);
                          if (scrollRef.current) scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
                        }}
                        className="absolute bottom-3 left-1/2 z-20 inline-flex -translate-x-1/2 items-center gap-1.5 rounded-full border border-[var(--tf-accent-border)] bg-[var(--tf-elevated)] px-3.5 py-1.5 text-[12px] font-medium text-[var(--tf-accent)] shadow-[var(--tf-shadow-lg)] transition hover:bg-[var(--tf-accent)] hover:text-[var(--tf-on-accent)]"
                      >
                        <ArrowDown size={13} />
                        <span>{unreadCount} 条新进展 · 回到底部</span>
                      </button>
                    )}
                  </div>

                  {canWrite ? (
                    <ComposerBar
                      taskId={taskId}
                      detail={detail}
                      intents={intents}
                      findings={findings}
                      traffic={traffic}
                      activeIntentId={activeIntentId}
                      onSent={() => void load(taskId)}
                      onSideQuestion={(q) => {
                        setSideInitialQ(q);
                        setSideOpen(true);
                      }}
                      requestedMode={modeReq}
                    />
                  ) : (
                    <div className="border-t border-[var(--tf-border)] px-5 py-3 text-center text-[12px] text-[var(--tf-text-muted)]">
                      当前账号为只读权限，需 operator 或 admin 权限方可下发指令。
                    </div>
                  )}
                </>
              )}

              {tab === "graph" && (
                <div className="min-h-0 flex-1 overflow-y-auto">
                  <DualGraphCanvas
                    taskId={taskId}
                    detail={detail}
                    intents={intents}
                    findings={findings}
                    traffic={traffic}
                    onDispatchEndpoint={(endpoint) => {
                      setTab("chat");
                      setModeReq({
                        mode: "intent",
                        nonce: Date.now(),
                        prefill: `针对端点 ${endpoint} 开展深度越权、参数篡改与业务逻辑边界验证`,
                        criteria: `完成 ${endpoint} 的基线/探针/负对照三态实测并取得真实流量证据`,
                      });
                    }}
                  />
                </div>
              )}

              {tab === "overview" && (
                <div className="min-h-0 flex-1 overflow-y-auto">
                  <OverviewView
                    detail={detail}
                    intents={intents}
                    todos={todos}
                    usage={usage}
                    budgets={usage?.runs ?? []}
                    onAdvance={() => void advance()}
                    busy={busy}
                  />
                </div>
              )}

              {tab === "directions" && (
                <div className="min-h-0 flex-1 overflow-y-auto">
                  <DirectionsView
                    detail={detail}
                    intents={intents}
                    onSelectIntent={(id) => {
                      setActiveIntentId(id);
                    }}
                    onStopIntent={(intent) => setStopIntentTarget(intent)}
                    onTakeoverIntent={(intent) => void startTakeoverFor(intent)}
                    onRetryIntent={(intent) => void retryIntent(intent)}
                  />
                </div>
              )}

              {tab === "evidence" && (
                <div className="min-h-0 flex-1 overflow-y-auto">
                  <EvidenceView
                    findings={findings}
                    traffic={traffic}
                    loading={!loaded.has("evidence")}
                    activeId={selectedFindingId}
                    onOpen={(id) => {
                      setSelectedFindingId(id);
                    }}
                  />
                </div>
              )}

              {tab === "traffic" && (
                <div className="min-h-0 flex-1 overflow-y-auto">
                  <TrafficView
                    traffic={traffic}
                    loading={!loaded.has("traffic")}
                    activeId={selectedTrafficId}
                    onOpen={(id) => {
                      setSelectedTrafficId(id);
                    }}
                  />
                </div>
              )}

              {tab === "browser" && (
                <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
                  <BrowserTakeoverView taskId={taskId} />
                </div>
              )}

              {tab === "report" && (
                <div className="min-h-0 flex-1 overflow-y-auto">
                  <ReportView taskId={taskId} />
                </div>
              )}

              {tab === "settings" && (
                <div className="tf-legacy-bridge flex min-h-0 flex-1 flex-col overflow-hidden">
                  <SettingsTab taskId={taskId} detail={detail} onRefresh={() => void load(taskId)} />
                </div>
              )}
            </main>

            <SideQuestionDrawer
              taskId={taskId}
              open={sideOpen}
              initialQuestion={sideInitialQ}
              intents={intents}
              onClose={() => setSideOpen(false)}
            />
          </div>
        )}

        {/* Bottom Status Bar */}
        <footer className="flex h-8 shrink-0 items-center gap-3 border-t border-[var(--tf-border)] bg-[var(--tf-surface)] px-3.5 text-[11px] text-[var(--tf-text-muted)]">
          <span className="inline-flex items-center gap-1.5">
            <span
              className={cn(
                "h-1.5 w-1.5 rounded-full",
                connected ? "bg-[var(--tf-success)]" : "bg-[var(--tf-warn)]",
              )}
            />
            <span className={connected ? "text-[var(--tf-success)]" : "text-[var(--tf-warn)]"}>
              {connected ? "实时同步" : taskId ? "重连中" : "未连接"}
            </span>
          </span>

          <span className="h-3 w-px bg-[var(--tf-border)]" />
          <span className="tf-mono tabular-nums">{calls.length} 次工具调用</span>
          <span className="h-3 w-px bg-[var(--tf-border)]" />
          <span className="tf-mono tabular-nums">{fmtNumber(totalTokens)} Token</span>

          <div className="flex-1" />

          {detail && (
            <span className="hidden sm:inline tabular-nums">
              最后活动 <span className="tf-mono text-[var(--tf-text-secondary)]">{fmtRelative(lastActivity)}</span>
            </span>
          )}
          <span className="hidden h-3 w-px bg-[var(--tf-border)] sm:inline" />
          <button
            type="button"
            onClick={() => setHelpOpen(true)}
            className="inline-flex items-center gap-1 rounded px-1.5 py-0.5 transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
          >
            <Kbd>?</Kbd>
            <span>快捷键</span>
          </button>
        </footer>
      </div>

      {/* Overlays & Dialogs */}
      <CommandPalette open={paletteOpen} onClose={() => setPaletteOpen(false)} commands={commands} />
      <ShortcutsModal open={helpOpen} onClose={() => setHelpOpen(false)} />

      <ConfirmDialog
        open={confirmPauseOpen}
        title="暂停当前任务？"
        description="正在运行的 Worker 将安全停止，后续可随时恢复并重新调度未完成的方向。"
        confirmLabel="暂停任务"
        tone="danger"
        busy={busy}
        onConfirm={() => void executeToggleRun(true)}
        onClose={() => setConfirmPauseOpen(false)}
      />

      <PromptDialog
        open={Boolean(stopIntentTarget)}
        title="停止探索方向"
        description={stopIntentTarget ? `目标：${stopIntentTarget.objective}` : undefined}
        placeholder="填写停止原因，将记录进 Planner 上下文…"
        defaultValue="与当前优先级冲突"
        confirmLabel="确认停止"
        tone="danger"
        busy={busy}
        onSubmit={(reason) => {
          if (stopIntentTarget) void executeStopIntent(stopIntentTarget, reason);
        }}
        onClose={() => setStopIntentTarget(null)}
      />

      <ConfirmDialog
        open={Boolean(confirmApproveTarget)}
        title="通过工具调用审批？"
        description={
          confirmApproveTarget
            ? `确认放行工具 ${confirmApproveTarget.tool_name}（调用 ${confirmApproveTarget.tool_call_id.slice(0, 12)}）？`
            : ""
        }
        confirmLabel="通过审批"
        busy={busy}
        onConfirm={() => {
          if (confirmApproveTarget) {
            const target = confirmApproveTarget;
            setConfirmApproveTarget(null);
            void decideApproval(target.id, true, "");
          }
        }}
        onClose={() => setConfirmApproveTarget(null)}
      />

      <PromptDialog
        open={Boolean(rejectApproveTarget)}
        title="拒绝工具调用审批"
        description={
          rejectApproveTarget ? `工具：${rejectApproveTarget.tool_name}` : undefined
        }
        placeholder="填写拒绝原因（必填）…"
        confirmLabel="确认拒绝"
        tone="danger"
        busy={busy}
        onSubmit={(reason) => {
          if (rejectApproveTarget) {
            const target = rejectApproveTarget;
            setRejectApproveTarget(null);
            void decideApproval(target.id, false, reason);
          }
        }}
        onClose={() => setRejectApproveTarget(null)}
      />
    </div>
  );
}
