"use client";

import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  ChevronRight,
  Clock,
  Compass,
  ExternalLink,
  GitBranch,
  Play,
  ShieldAlert,
  ShieldCheck,
  Sparkles,
  Terminal,
  Wrench,
  X,
} from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import type { Approval, Intent, Message, TimelineItem, ToolCall } from "@/components/wb/types";
import {
  fmtBytes,
  fmtClock,
  fmtDay,
  intentMeta,
  isHuman,
  messageLead,
  roleMeta,
  failureReason,
  fmtClockPrecise,
  toolBrief,
  toolStatus,
} from "@/components/wb/format";
import { Badge } from "@/components/ui/Badge";
import { cn } from "@/components/ui/cn";
import { MarkdownLite } from "@/components/ui/MarkdownLite";

export type TimelineViewMode = "compact" | "detailed";

type TimelineViewProps = {
  messages: Message[];
  onLoadEarlier?: () => void;
  loadingEarlier?: boolean;
  hasEarlier?: boolean;
  toolCalls: ToolCall[];
  approvals: Approval[];
  activeIntent: Intent | null;
  activeIntentRunIds: Set<string>;
  runToIntent: Map<string, Intent>;
  intentById?: Map<string, Intent>;
  focusMessages?: Message[];
  viewMode: TimelineViewMode;
  onSelectIntent: (id: string | null) => void;
  onClearIntentFilter: () => void;
  selectedCallId: string | null;
  selectedMessageId: string | null;
  onSelectCall: (id: string) => void;
  onSelectMessage: (id: string) => void;
  onDecideApproval: (id: string, approve: boolean, reason: string) => void;
  onAdvance: () => void;
  onStart?: () => void;
  status?: string;
  isAdmin: boolean;
  busy: boolean;
};

type TraceEntry =
  | { kind: "tool"; id: string; at: string; call: ToolCall }
  | { kind: "system"; id: string; at: string; message: Message }
  | { kind: "decision"; id: string; at: string; message: Message; decision: ParsedDecision };

type RenderNode =
  | { kind: "message"; id: string; at: string; message: Message }
  | { kind: "decision"; id: string; at: string; message: Message; decision: ParsedDecision }
  | { kind: "tool"; id: string; at: string; call: ToolCall }
  | { kind: "approval"; id: string; at: string; approval: Approval }
  | { kind: "trace"; id: string; at: string; entries: TraceEntry[]; hasRunning: boolean };

type ParsedDecision = {
  summary: string;
  pills: { label: string; tone: "accent" | "info" | "warn" | "planner" | "success" }[];
  details: string[];
  rawJson: string;
  blockedReason?: string;
};

const PAGE = 60;

/**
 * Extracts Planner/Decomposer JSON even when wrapped in ```json ... ``` fences.
 */
function parseStructuredDecision(raw: string): ParsedDecision | null {
  const trimmed = raw.trim();
  let jsonStr = "";
  if (trimmed.startsWith("{") && trimmed.endsWith("}")) {
    jsonStr = trimmed;
  } else {
    const fenced = trimmed.match(/^```(?:json)?\s*([\s\S]*?)\s*```$/i);
    if (fenced && fenced[1]?.trim().startsWith("{")) {
      jsonStr = fenced[1].trim();
    }
  }
  if (!jsonStr) return null;

  try {
    const data = JSON.parse(jsonStr) as Record<string, unknown>;
    const pills: ParsedDecision["pills"] = [];
    const details: string[] = [];

    const arr = (key: string) => (Array.isArray(data[key]) ? (data[key] as Record<string, unknown>[]) : []);
    const intents = arr("intents");
    const todos = arr("todos");
    const steers = arr("steers");
    const stops = arr("stops");
    const proofs = arr("proofs");
    const directions = arr("directions");

    if (intents.length) {
      pills.push({ label: `派发 ${intents.length} 个方向`, tone: "accent" });
      for (const item of intents.slice(0, 3)) {
        if (typeof item.objective === "string") details.push(`方向：${item.objective}`);
      }
    }
    if (directions.length) {
      pills.push({ label: `${directions.length} 个候选方向`, tone: "accent" });
      for (const item of directions.slice(0, 3)) {
        if (typeof item.objective === "string") details.push(`候选：${item.objective}`);
      }
    }
    if (todos.length) {
      pills.push({ label: `${todos.length} 个步骤`, tone: "info" });
      for (const item of todos.slice(0, 3)) {
        if (typeof item.title === "string") details.push(`步骤：${item.title}`);
      }
    }
    if (steers.length) {
      pills.push({ label: `${steers.length} 条纠偏`, tone: "warn" });
      for (const item of steers.slice(0, 2)) {
        if (typeof item.instruction === "string") details.push(`纠偏：${item.instruction}`);
      }
    }
    if (stops.length) {
      pills.push({ label: `停止 ${stops.length} 个方向`, tone: "warn" });
    }
    if (proofs.length) {
      pills.push({ label: `${proofs.length} 条目标证明`, tone: "success" });
    }

    const blockedReason =
      typeof data.planning_blocked === "string" && data.planning_blocked.trim()
        ? data.planning_blocked.trim()
        : undefined;
    if (blockedReason) {
      pills.push({ label: "暂无可派发方向", tone: "warn" });
    }

    if (pills.length === 0) return null;

    return {
      summary: pills.map((p) => p.label).join(" · "),
      pills,
      details,
      rawJson: JSON.stringify(data, null, 2),
      blockedReason,
    };
  } catch {
    return null;
  }
}

function methodBadgeStyle(method: string): string {
  switch (method.toUpperCase()) {
    case "GET":
      return "bg-[var(--tf-info-soft)] text-[var(--tf-info)] border-[var(--tf-info-border)]";
    case "POST":
      return "bg-[var(--tf-accent-soft)] text-[var(--tf-accent)] border-[var(--tf-accent-border)]";
    case "PUT":
    case "PATCH":
      return "bg-[var(--tf-warn-soft)] text-[var(--tf-warn)] border-[var(--tf-warn-border)]";
    case "DELETE":
      return "bg-[var(--tf-danger-soft)] text-[var(--tf-danger)] border-[var(--tf-danger-border)]";
    default:
      return "bg-[var(--tf-hover)] text-[var(--tf-text-secondary)] border-[var(--tf-border)]";
  }
}

const HIGH_SIGNAL_TOOLS = new Set([
  "finding.report",
  "finding.verify",
  "intent.finish",
  "worker.checkpoint",
  "discovery.compare",
]);

function isHighSignalTool(call: ToolCall): boolean {
  return call.status === "failed" || call.status === "blocked" || HIGH_SIGNAL_TOOLS.has(call.name);
}

export default function TimelineView({
  messages,
  onLoadEarlier,
  loadingEarlier,
  hasEarlier,
  toolCalls,
  approvals,
  activeIntent,
  activeIntentRunIds,
  runToIntent,
  intentById,
  focusMessages,
  viewMode,
  onSelectIntent,
  onClearIntentFilter,
  selectedCallId,
  selectedMessageId,
  onSelectCall,
  onSelectMessage,
  onDecideApproval,
  onAdvance,
  onStart,
  status,
  isAdmin,
  busy,
}: TimelineViewProps) {
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [tracesOpen, setTracesOpen] = useState<Set<string>>(new Set());
  const [rejecting, setRejecting] = useState<string | null>(null);
  const [rejectReason, setRejectReason] = useState("");
  const [limit, setLimit] = useState(PAGE);
  const sentinelRef = useRef<HTMLDivElement | null>(null);

  const filteredMessages = useMemo(() => {
    if (!activeIntent) return messages;
    if (focusMessages && focusMessages.length > 0) return focusMessages;
    // Prefer the intent stamp carried by the message itself: the run-id set
    // comes from the usage endpoint and lags behind a run that just started,
    // which used to leave a running direction looking empty.
    return messages.filter(
      (m) =>
        m.intent_id === activeIntent.id ||
        (activeIntentRunIds.size > 0 && !!m.run_id && activeIntentRunIds.has(m.run_id)),
    );
  }, [messages, activeIntent, activeIntentRunIds, focusMessages]);

  const rawItems = useMemo<TimelineItem[]>(() => {
    const list: TimelineItem[] = [
      ...filteredMessages
        .filter((m) => m.content.trim().length > 0)
        .map((message) => ({
          kind: "message" as const,
          id: `m-${message.id}`,
          at: message.created_at,
          message,
        })),
      ...(activeIntent
        ? toolCalls.filter(
            (call) =>
              call.intent_id === activeIntent.id ||
              (activeIntentRunIds.size > 0 && !!call.run_id && activeIntentRunIds.has(call.run_id)),
          )
        : toolCalls
      ).map((call) => ({
        kind: "tool" as const,
        id: `t-${call.id}`,
        at: call.created_at,
        call,
      })),
      ...(activeIntent ? [] : approvals).map((approval) => ({
        kind: "approval" as const,
        id: `a-${approval.id}`,
        at: approval.requested_at,
        approval,
      })),
    ];
    return list.sort((a, b) => (a.at < b.at ? -1 : a.at > b.at ? 1 : 0));
  }, [filteredMessages, toolCalls, approvals, activeIntent, activeIntentRunIds]);

  /**
   * In compact mode: aggregate consecutive process steps (normal tool calls,
   * system lines, structured planner decisions) into a collapsible Execution Trace.
   * High-signal items (human turns, agent prose replies, approvals, failed/blocked
   * tool calls) always stay pinned on the surface.
   */
  const nodes = useMemo<RenderNode[]>(() => {
    const out: RenderNode[] = [];
    let traceBuf: TraceEntry[] = [];

    const flushTrace = () => {
      if (traceBuf.length === 0) return;
      if (viewMode === "detailed" || traceBuf.length === 1) {
        for (const entry of traceBuf) {
          if (entry.kind === "tool") {
            out.push({ kind: "tool", id: entry.id, at: entry.at, call: entry.call });
          } else if (entry.kind === "decision") {
            out.push({
              kind: "decision",
              id: entry.id,
              at: entry.at,
              message: entry.message,
              decision: entry.decision,
            });
          } else {
            out.push({ kind: "message", id: entry.id, at: entry.at, message: entry.message });
          }
        }
      } else {
        const hasRunning = traceBuf.some((e) => e.kind === "tool" && e.call.status === "running");
        out.push({
          kind: "trace",
          id: `trace-${traceBuf[0].id}`,
          at: traceBuf[0].at,
          entries: traceBuf,
          hasRunning,
        });
      }
      traceBuf = [];
    };

    for (const item of rawItems) {
      if (item.kind === "approval") {
        flushTrace();
        out.push(item);
        continue;
      }

      if (item.kind === "tool") {
        if (viewMode === "compact" && !isHighSignalTool(item.call)) {
          traceBuf.push({ kind: "tool", id: item.id, at: item.at, call: item.call });
        } else {
          flushTrace();
          out.push(item);
        }
        continue;
      }

      // Message
      const msg = item.message;
      if (msg.role === "system") {
        if (viewMode === "compact") {
          traceBuf.push({ kind: "system", id: item.id, at: item.at, message: msg });
        } else {
          flushTrace();
          out.push(item);
        }
        continue;
      }

      if (!isHuman(msg.role)) {
        const decision = parseStructuredDecision(msg.content);
        if (decision) {
          if (viewMode === "compact" && !decision.blockedReason) {
            traceBuf.push({ kind: "decision", id: item.id, at: item.at, message: msg, decision });
          } else {
            flushTrace();
            out.push({ kind: "decision", id: item.id, at: item.at, message: msg, decision });
          }
          continue;
        }
      }

      flushTrace();
      out.push(item);
    }

    flushTrace();
    return out;
  }, [rawItems, viewMode]);

  const visible = limit >= nodes.length ? nodes : nodes.slice(-limit);

  useEffect(() => {
    const node = sentinelRef.current;
    if (!node || limit >= nodes.length) return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries[0].isIntersecting) setLimit((value) => value + PAGE);
      },
      { rootMargin: "160px" },
    );
    observer.observe(node);
    return () => observer.disconnect();
  }, [nodes.length, limit]);

  function toggle(id: string) {
    setExpanded((prior) => {
      const next = new Set(prior);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  function toggleTrace(id: string) {
    setTracesOpen((prior) => {
      const next = new Set(prior);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  let lastDay = "";

  return (
    <div className="mx-auto max-w-[820px] px-5 pt-4 pb-10">
      {hasEarlier && onLoadEarlier && (
        <div className="mb-4 flex justify-center">
          <button
            type="button"
            disabled={loadingEarlier}
            onClick={onLoadEarlier}
            className="rounded-full border border-[var(--tf-border-strong)] bg-[var(--tf-surface)] px-3.5 py-1.5 text-[11.5px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)] disabled:opacity-50"
          >
            {loadingEarlier ? "加载中…" : "加载更早的过程"}
          </button>
        </div>
      )}
      {/* Intent filter context banner */}
      {activeIntent && (
        <div className="tf-animate-in mb-5 rounded-xl border border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)] p-3.5">
          <div className="flex items-start justify-between gap-3">
            <div className="min-w-0 flex-1">
              <div className="flex flex-wrap items-center gap-2">
                <span className="inline-flex items-center gap-1 text-[11px] font-semibold text-[var(--tf-accent)]">
                  <Compass size={13} /> 已聚焦方向
                </span>
                <Badge tone="accent">{intentMeta(activeIntent.status).label}</Badge>
                <span className="tf-mono text-[10.5px] text-[var(--tf-text-muted)]">
                  P{activeIntent.priority} · 尝试 {activeIntent.attempt}
                </span>
              </div>
              <p className="mt-1.5 text-[13px] font-medium leading-snug text-[var(--tf-text)]">
                {activeIntent.objective}
              </p>
              {activeIntent.success_criteria && (
                <p className="mt-1 text-[11.5px] text-[var(--tf-text-secondary)]">
                  判据：{activeIntent.success_criteria}
                </p>
              )}
            </div>
            <button
              type="button"
              onClick={onClearIntentFilter}
              className="flex h-7 shrink-0 items-center gap-1 rounded-lg border border-[var(--tf-accent-border)] bg-[var(--tf-surface)] px-2.5 text-[11.5px] font-medium text-[var(--tf-text)] transition hover:bg-[var(--tf-hover)]"
            >
              <X size={12} /> 全部活动
            </button>
          </div>
        </div>
      )}

      {/* Empty states */}
      {nodes.length === 0 && !activeIntent && (
        <div className="my-12 flex flex-col items-center justify-center rounded-2xl border border-dashed border-[var(--tf-border-strong)] bg-[var(--tf-surface)]/50 px-6 py-12 text-center">
          <div className="mb-3 flex h-10 w-10 items-center justify-center rounded-xl border border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)] text-[var(--tf-accent)]">
            <Sparkles size={18} />
          </div>
          <h3 className="text-[14px] font-semibold text-[var(--tf-text)]">
            {status === "draft" ? "任务尚未启动" : "任务已就绪"}
          </h3>
          <p className="mt-1 max-w-[360px] text-[12.5px] leading-relaxed text-[var(--tf-text-secondary)]">
            {status === "draft"
              ? "草稿任务还没有开始执行。启动后 Planner 会拆解目标并规划第一轮方向。"
              : "当前还没有执行活动。可以让 Planner 立即拆解目标并规划第一轮方向，或在下方直接输入指令。"}
          </p>
          {status === "draft" && onStart ? (
            <button
              type="button"
              onClick={onStart}
              disabled={busy}
              className="mt-4 inline-flex h-8.5 items-center gap-1.5 rounded-lg bg-[var(--tf-accent)] px-4 text-[12.5px] font-medium text-[var(--tf-on-accent)] transition hover:bg-[var(--tf-accent-hover)] disabled:opacity-45"
            >
              <Play size={13} /> 启动任务
            </button>
          ) : (
            <button
              type="button"
              onClick={onAdvance}
              disabled={busy}
              className="mt-4 inline-flex h-8.5 items-center gap-1.5 rounded-lg bg-[var(--tf-accent)] px-4 text-[12.5px] font-medium text-[var(--tf-on-accent)] transition hover:bg-[var(--tf-accent-hover)] disabled:opacity-45"
            >
              <Sparkles size={13} /> 立即唤醒规划器
            </button>
          )}
        </div>
      )}

      {nodes.length === 0 && activeIntent && (
        <div className="my-8 flex flex-col items-center justify-center rounded-xl border border-dashed border-[var(--tf-border)] bg-[var(--tf-surface)]/40 px-6 py-10 text-center">
          <p className="text-[13px] font-medium text-[var(--tf-text-secondary)]">
            该方向暂无绑定的会话流消息
          </p>
          <p className="mt-1 text-[12px] text-[var(--tf-text-muted)]">
            可切换回全部活动流，或在左侧方向栏选择其他方向。
          </p>
          <button
            type="button"
            onClick={onClearIntentFilter}
            className="mt-3 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface)] px-3 py-1.5 text-[12px] font-medium text-[var(--tf-text)] transition hover:bg-[var(--tf-hover)]"
          >
            显示全部活动
          </button>
        </div>
      )}

      {limit < nodes.length && (
        <div
          ref={sentinelRef}
          className="mb-4 flex items-center justify-center text-[11.5px] text-[var(--tf-text-muted)]"
        >
          向上滚动加载更早的 {nodes.length - limit} 组记录…
        </div>
      )}

      <div className="space-y-3.5">
        {visible.map((node) => {
          const day = fmtDay(node.at);
          const showDay = day !== lastDay;
          if (showDay) lastDay = day;

          return (
            <div key={node.id}>
              {showDay && (
                <div className="my-4 flex items-center gap-3 text-[11px] font-medium text-[var(--tf-text-muted)]">
                  <span className="h-px flex-1 bg-[var(--tf-border)]" />
                  <span>{day}</span>
                  <span className="h-px flex-1 bg-[var(--tf-border)]" />
                </div>
              )}

              {node.kind === "message" && (
                <MessageRow
                  message={node.message}
                  linkedIntent={
                    (node.message.run_id ? runToIntent.get(node.message.run_id) : undefined) ??
                    (node.message.intent_id ? intentById?.get(node.message.intent_id) : undefined) ??
                    null
                  }
                  selected={selectedMessageId === node.message.id}
                  onSelect={() => onSelectMessage(node.message.id)}
                  onFocusIntent={onSelectIntent}
                />
              )}

              {node.kind === "decision" && (
                <DecisionCard
                  message={node.message}
                  decision={node.decision}
                  open={expanded.has(node.message.id)}
                  selected={selectedMessageId === node.message.id}
                  onToggle={() => {
                    toggle(node.message.id);
                    onSelectMessage(node.message.id);
                  }}
                />
              )}

              {node.kind === "tool" && (
                <ToolCard
                  call={node.call}
                  open={expanded.has(node.call.id)}
                  selected={selectedCallId === node.call.id}
                  onToggle={() => {
                    toggle(node.call.id);
                    onSelectCall(node.call.id);
                  }}
                  onSelect={() => onSelectCall(node.call.id)}
                />
              )}

              {node.kind === "trace" && (
                <ExecutionTraceGroup
                  id={node.id}
                  entries={node.entries}
                  hasRunning={node.hasRunning}
                  open={node.hasRunning || tracesOpen.has(node.id)}
                  onToggle={() => toggleTrace(node.id)}
                  selectedCallId={selectedCallId}
                  selectedMessageId={selectedMessageId}
                  onSelectCall={onSelectCall}
                  onSelectMessage={onSelectMessage}
                />
              )}

              {node.kind === "approval" && (
                <div
                  className={cn(
                    "ml-9 rounded-xl border p-3.5 shadow-[var(--tf-highlight)]",
                    node.approval.status === "pending"
                      ? "border-[var(--tf-warn-border)] bg-[var(--tf-warn-soft)]/50"
                      : "border-[var(--tf-border)] bg-[var(--tf-surface)]",
                  )}
                >
                  <div className="flex items-center gap-2">
                    <ShieldAlert
                      size={15}
                      className={
                        node.approval.status === "pending"
                          ? "text-[var(--tf-warn)]"
                          : "text-[var(--tf-text-muted)]"
                      }
                    />
                    <Badge
                      tone={
                        node.approval.status === "pending"
                          ? "warn"
                          : node.approval.status === "approved"
                            ? "success"
                            : "danger"
                      }
                    >
                      {node.approval.status === "pending"
                        ? "待人工审批"
                        : node.approval.status === "approved"
                          ? "已通过"
                          : "已拒绝"}
                    </Badge>
                    <span className="tf-mono min-w-0 flex-1 truncate text-[12.5px] font-semibold text-[var(--tf-text)]">
                      {node.approval.tool_name}
                    </span>
                    <span className="tf-mono text-[10.5px] text-[var(--tf-text-muted)] tabular-nums">
                      {fmtClockPrecise(node.approval.requested_at)}
                    </span>
                  </div>

                  <p className="mt-2 text-[12px] leading-relaxed text-[var(--tf-text-secondary)]">
                    调用 ID{" "}
                    <code className="rounded bg-[var(--tf-surface-2)] px-1 py-0.5 text-[11px]">
                      {node.approval.tool_call_id.slice(0, 12)}
                    </code>
                    {node.approval.reason ? ` · ${node.approval.reason}` : " · 命中安全策略，主动操作需人工确认"}
                  </p>

                  {node.approval.status === "pending" && isAdmin && (
                    <div className="mt-3 flex flex-wrap items-center gap-2">
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => onDecideApproval(node.approval.id, true, "")}
                        className="inline-flex h-7.5 items-center gap-1.5 rounded-lg border border-[var(--tf-success-border)] bg-[var(--tf-success-soft)] px-3 text-[12px] font-medium text-[var(--tf-success)] transition hover:bg-[var(--tf-success)] hover:text-white disabled:opacity-45"
                      >
                        <ShieldCheck size={13} /> 通过审批
                      </button>

                      {rejecting === node.approval.id ? (
                        <div className="flex flex-1 flex-wrap items-center gap-1.5">
                          <input
                            autoFocus
                            value={rejectReason}
                            onChange={(event) => setRejectReason(event.target.value)}
                            onKeyDown={(event) => {
                              if (event.key === "Enter" && rejectReason.trim()) {
                                onDecideApproval(node.approval.id, false, rejectReason.trim());
                                setRejecting(null);
                                setRejectReason("");
                              }
                            }}
                            placeholder="填写拒绝原因…"
                            className="h-7.5 min-w-[180px] flex-1 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-2.5 text-[12px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-danger-border)]"
                          />
                          <button
                            type="button"
                            disabled={busy || !rejectReason.trim()}
                            onClick={() => {
                              onDecideApproval(node.approval.id, false, rejectReason.trim());
                              setRejecting(null);
                              setRejectReason("");
                            }}
                            className="h-7.5 rounded-lg border border-[var(--tf-danger-border)] bg-[var(--tf-danger-soft)] px-2.5 text-[12px] font-medium text-[var(--tf-danger)] transition hover:bg-[var(--tf-danger)] hover:text-white disabled:opacity-40"
                          >
                            确认拒绝
                          </button>
                          <button
                            type="button"
                            onClick={() => setRejecting(null)}
                            className="h-7.5 rounded-lg px-2 text-[12px] text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)]"
                          >
                            取消
                          </button>
                        </div>
                      ) : (
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() => setRejecting(node.approval.id)}
                          className="h-7.5 rounded-lg border border-[var(--tf-danger-border)] bg-transparent px-3 text-[12px] font-medium text-[var(--tf-danger)] transition hover:bg-[var(--tf-danger-soft)] disabled:opacity-45"
                        >
                          拒绝
                        </button>
                      )}
                    </div>
                  )}

                  {node.approval.status === "pending" && !isAdmin && (
                    <p className="mt-2 text-[11.5px] text-[var(--tf-text-muted)]">仅管理员可审批此操作。</p>
                  )}
                </div>
              )}
            </div>
          );
        })}
      </div>
    </div>
  );
}

/* ---------- Collapsible Execution Trace Capsule ---------- */
function ExecutionTraceGroup({
  id,
  entries,
  hasRunning,
  open,
  onToggle,
  selectedCallId,
  selectedMessageId,
  onSelectCall,
  onSelectMessage,
}: {
  id: string;
  entries: TraceEntry[];
  hasRunning: boolean;
  open: boolean;
  onToggle: () => void;
  selectedCallId: string | null;
  selectedMessageId: string | null;
  onSelectCall: (id: string) => void;
  onSelectMessage: (id: string) => void;
}) {
  const summary = useMemo(() => {
    let httpCount = 0;
    let kbCount = 0;
    let otherToolCount = 0;
    let decisionCount = 0;
    let evidenceCount = 0;

    for (const entry of entries) {
      if (entry.kind === "tool") {
        evidenceCount += entry.call.evidence_count;
        const brief = toolBrief(entry.call);
        if (brief.method) httpCount += 1;
        else if (entry.call.name.startsWith("skill.")) kbCount += 1;
        else otherToolCount += 1;
      } else if (entry.kind === "decision") {
        decisionCount += 1;
      }
    }

    const parts: string[] = [];
    if (httpCount) parts.push(`${httpCount} 次 HTTP`);
    if (kbCount) parts.push(`${kbCount} 次知识库`);
    if (otherToolCount) parts.push(`${otherToolCount} 次工具`);
    if (decisionCount) parts.push(`${decisionCount} 次规划`);
    if (evidenceCount) parts.push(`${evidenceCount} 条证据`);
    if (parts.length === 0) parts.push(`${entries.length} 条过程事件`);
    return { text: parts.join(" · "), evidenceCount };
  }, [entries]);

  const startClock = fmtClockPrecise(entries[0]?.at);
  const endClock = fmtClockPrecise(entries[entries.length - 1]?.at);

  return (
    <div
      data-trace-id={id}
      className={cn(
        "ml-9 overflow-hidden rounded-xl border transition",
        hasRunning
          ? "border-[var(--tf-accent-border)] bg-[var(--tf-surface)]"
          : "border-[var(--tf-border)] bg-[var(--tf-surface)]/75 hover:border-[var(--tf-border-strong)]",
      )}
    >
      <button
        type="button"
        onClick={onToggle}
        aria-expanded={open}
        className="flex w-full items-center gap-2.5 px-3 py-2 text-left transition hover:bg-[var(--tf-hover)]"
      >
        <span
          className={cn(
            "flex h-5.5 w-5.5 shrink-0 items-center justify-center rounded-md border",
            hasRunning
              ? "border-[var(--tf-success-border)] bg-[var(--tf-success-soft)] text-[var(--tf-success)]"
              : "border-[var(--tf-border)] bg-[var(--tf-surface-2)] text-[var(--tf-text-muted)]",
          )}
        >
          {hasRunning ? <span className="h-2 w-2 rounded-full bg-[var(--tf-success)] tf-pulse-dot" /> : <Activity size={12} />}
        </span>

        <span className="text-[12px] font-medium text-[var(--tf-text)]">
          {hasRunning ? "正在执行" : "执行过程"}
        </span>
        <span className="tf-mono rounded bg-[var(--tf-surface-2)] px-1.5 py-0.5 text-[10.5px] text-[var(--tf-text-muted)] tabular-nums">
          {entries.length} 步
        </span>
        <span className="min-w-0 flex-1 truncate text-[11.5px] text-[var(--tf-text-secondary)]">
          {summary.text}
        </span>

        {summary.evidenceCount > 0 && <Badge tone="accent">证据 +{summary.evidenceCount}</Badge>}

        <span className="tf-mono hidden shrink-0 text-[10.5px] text-[var(--tf-text-muted)] sm:inline tabular-nums">
          {startClock === endClock ? startClock : `${startClock}–${endClock}`}
        </span>
        <ChevronRight
          size={13}
          className={cn("shrink-0 text-[var(--tf-text-muted)] transition-transform duration-150", open && "rotate-90")}
        />
      </button>

      {open && (
        <div className="border-t border-[var(--tf-border)] bg-[var(--tf-canvas)]/55 px-3.5 py-2.5">
          <div className="relative space-y-1.5 pl-4 before:absolute before:top-2 before:bottom-2 before:left-[5px] before:w-px before:bg-[var(--tf-border-strong)]">
            {entries.map((entry) => {
              if (entry.kind === "tool") {
                const brief = toolBrief(entry.call);
                const state = toolStatus(entry.call);
                const isSelected = selectedCallId === entry.call.id;
                return (
                  <button
                    key={entry.id}
                    type="button"
                    onClick={() => onSelectCall(entry.call.id)}
                    className={cn(
                      "relative flex w-full items-center gap-2 rounded-lg border px-2.5 py-1.5 text-left text-[12px] transition",
                      isSelected
                        ? "border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)]"
                        : "border-transparent hover:border-[var(--tf-border)] hover:bg-[var(--tf-hover)]",
                    )}
                  >
                    <span
                      className={cn(
                        "absolute -left-[14px] h-2 w-2 rounded-full ring-2 ring-[var(--tf-canvas)]",
                        entry.call.status === "running"
                          ? "bg-[var(--tf-success)] tf-pulse-dot"
                          : entry.call.status === "succeeded"
                            ? "bg-[var(--tf-accent)]"
                            : "bg-[var(--tf-text-muted)]",
                      )}
                    />
                    {brief.method ? (
                      <span
                        className={cn(
                          "tf-mono shrink-0 rounded border px-1 py-0.5 text-[9.5px] font-bold leading-none",
                          methodBadgeStyle(brief.method),
                        )}
                      >
                        {brief.method}
                      </span>
                    ) : brief.tag ? (
                      <Badge tone={brief.tone ?? "neutral"} className="shrink-0 px-1.5 py-0 text-[10px]">
                        {brief.tag}
                      </Badge>
                    ) : (
                      <Terminal size={12} className="shrink-0 text-[var(--tf-text-muted)]" />
                    )}
                    <span className="tf-mono min-w-0 flex-1 truncate text-[11.5px] text-[var(--tf-text)]">
                      {brief.target}
                    </span>
                    {entry.call.summary && entry.call.name.startsWith("skill.") && (
                      <span className="hidden max-w-[220px] truncate text-[10.5px] text-[var(--tf-text-muted)] md:inline">
                        {entry.call.summary}
                      </span>
                    )}
                    {entry.call.evidence_count > 0 && (
                      <Badge tone="accent">证据 {entry.call.evidence_count}</Badge>
                    )}
                    <span className="tf-mono shrink-0 text-[10.5px] text-[var(--tf-success)]">{state.label}</span>
                    {entry.call.output?.bytes ? (
                      <span className="tf-mono hidden shrink-0 text-[10px] text-[var(--tf-text-muted)] sm:inline tabular-nums">
                        {fmtBytes(entry.call.output.bytes)}
                      </span>
                    ) : null}
                  </button>
                );
              }

              if (entry.kind === "decision") {
                const isSelected = selectedMessageId === entry.message.id;
                return (
                  <button
                    key={entry.id}
                    type="button"
                    onClick={() => onSelectMessage(entry.message.id)}
                    className={cn(
                      "relative flex w-full items-center gap-2 rounded-lg border px-2.5 py-1.5 text-left text-[12px] transition",
                      isSelected
                        ? "border-[var(--tf-planner-border)] bg-[var(--tf-planner-soft)]"
                        : "border-transparent hover:border-[var(--tf-border)] hover:bg-[var(--tf-hover)]",
                    )}
                  >
                    <span className="absolute -left-[14px] h-2 w-2 rounded-full bg-[var(--tf-planner)] ring-2 ring-[var(--tf-canvas)]" />
                    <GitBranch size={12} className="shrink-0 text-[var(--tf-planner)]" />
                    <span className="min-w-0 flex-1 truncate text-[11.5px] text-[var(--tf-text-secondary)]">
                      规划决策 · {entry.decision.summary}
                    </span>
                    <span className="tf-mono shrink-0 text-[10px] text-[var(--tf-text-muted)] tabular-nums">
                      {fmtClockPrecise(entry.at)}
                    </span>
                  </button>
                );
              }

              return (
                <button
                  key={entry.id}
                  type="button"
                  onClick={() => onSelectMessage(entry.message.id)}
                  className="relative flex w-full items-center gap-2 rounded-lg px-2.5 py-1 text-left text-[11.5px] text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)]"
                >
                  <span className="absolute -left-[14px] h-1.5 w-1.5 rounded-full bg-[var(--tf-border-strong)] ring-2 ring-[var(--tf-canvas)]" />
                  <span className="min-w-0 flex-1 truncate">{entry.message.content}</span>
                  <span className="tf-mono shrink-0 text-[10px] tabular-nums">{fmtClockPrecise(entry.at)}</span>
                </button>
              );
            })}
          </div>
        </div>
      )}
    </div>
  );
}

/* ---------- Decision Card ---------- */
/**
 * parsePayload turns a machine summary into one readable line. Worker runs end
 * with JSON such as {"status":"exhausted","reason":"…","fact_count":2}; showing
 * it raw meant the operator had to parse JSON to learn "the run ran out of
 * budget". Anything not recognised is left alone — a wrong summary is worse
 * than the original text.
 */
const PAYLOAD_STATUS: Record<string, string> = {
  exhausted: "预算用尽",
  failed: "失败",
  blocked: "被阻塞",
  stopped: "已停止",
  paused: "已暂停",
  timeout: "超时",
  done: "完成",
  completed: "完成",
  success: "完成",
  ok: "完成",
};

type PayloadSummary = { headline: string; rows: { key: string; value: string }[]; raw: string };

function parsePayload(text: string): PayloadSummary | null {
  const trimmed = text.trim();
  if (!trimmed.startsWith("{") || !trimmed.endsWith("}") || trimmed.length > 8000) return null;
  let parsed: unknown;
  try {
    parsed = JSON.parse(trimmed);
  } catch {
    // A half JSON is worse than a plain sentence: the reader cannot tell where
    // the record ends and the truncation starts.
    if (trimmed.startsWith("{")) {
      return { headline: "结构化输出过长，已截断（完整内容见该运行的记录）", rows: [], raw: trimmed };
    }
    return null;
  }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return null;
  const data = parsed as Record<string, unknown>;

  // Planner and counter-planner replies wrap their prose in {"summary": "…"}.
  // Unwrapping it is the whole difference between a JSON blob and a sentence.
  const keys = Object.keys(data);
  const prose = typeof data.summary === "string" ? data.summary : keys.length === 1 && typeof data[keys[0]] === "string" ? (data[keys[0]] as string) : "";
  if (prose.trim() !== "") {
    return { headline: clipText(prose, 160), rows: [], raw: trimmed };
  }

  const parts: string[] = [];
  if (typeof data.status === "string") {
    const label = PAYLOAD_STATUS[data.status.toLowerCase()];
    if (label) parts.push(label);
  }
  if (typeof data.fact_count === "number") parts.push(`保留 ${data.fact_count} 条事实`);
  const counts = data.counts;
  if (counts && typeof counts === "object" && !Array.isArray(counts)) {
    const c = counts as Record<string, unknown>;
    const bits: string[] = [];
    if (typeof c.facts === "number") bits.push(`事实 ${c.facts}`);
    if (typeof c.findings === "number") bits.push(`线索 ${c.findings}`);
    if (typeof c.traffic === "number") bits.push(`流量 ${c.traffic}`);
    if (typeof c.open_intents === "number") bits.push(`待办方向 ${c.open_intents}`);
    if (bits.length > 0) parts.push(bits.join(" · "));
  }
  if (typeof data.reason === "string" && data.reason.trim() !== "") {
    parts.push(clipText(data.reason, 48));
  }
  // Planner output that the decision parser declined (for example a todo list
  // without the fields it looks for) still reaches this row; summarise it
  // rather than dropping the reader back into raw JSON.
  if (Array.isArray(data.todos) && data.todos.length > 0) parts.push(`规划 ${data.todos.length} 个步骤`);
  if (Array.isArray(data.intents) && data.intents.length > 0) parts.push(`派发 ${data.intents.length} 个方向`);
  if (parts.length === 0) return null;

  const rows: { key: string; value: string }[] = [];
  for (const [key, value] of Object.entries(data)) {
    if (typeof value === "string" && value !== "" && value.length <= 160) rows.push({ key, value });
    else if (typeof value === "number" || typeof value === "boolean") rows.push({ key, value: String(value) });
  }
  return { headline: parts.slice(0, 3).join(" · "), rows, raw: trimmed };
}

function clipText(value: string, limit: number): string {
  const text = value.replace(/\s+/g, " ").trim();
  return text.length > limit ? `${text.slice(0, limit)}…` : text;
}

function DecisionCard({
  message,
  decision,
  open,
  selected,
  onToggle,
}: {
  message: Message;
  decision: ParsedDecision;
  open: boolean;
  selected: boolean;
  onToggle: () => void;
}) {
  return (
    <div
      className={cn(
        "ml-9 overflow-hidden rounded-xl border transition",
        selected
          ? "border-[var(--tf-planner-border)] bg-[var(--tf-planner-soft)]/50"
          : "border-[var(--tf-border)] bg-[var(--tf-surface)] hover:border-[var(--tf-border-strong)]",
      )}
    >
      <button type="button" onClick={onToggle} className="flex w-full items-center gap-2.5 px-3 py-2.5 text-left">
        <span className="flex h-6 w-6 shrink-0 items-center justify-center rounded-md border border-[var(--tf-planner-border)] bg-[var(--tf-planner-soft)] text-[var(--tf-planner)]">
          <GitBranch size={12} />
        </span>
        <div className="flex min-w-0 flex-1 flex-wrap items-center gap-1.5">
          <span className="text-[12px] font-semibold text-[var(--tf-text)]">规划决策</span>
          {decision.pills.map((pill) => (
            <Badge key={pill.label} tone={pill.tone}>
              {pill.label}
            </Badge>
          ))}
        </div>
        <span className="tf-mono shrink-0 text-[10.5px] text-[var(--tf-text-muted)] tabular-nums">
          {fmtClockPrecise(message.created_at)}
        </span>
        <ChevronRight
          size={13}
          className={cn("shrink-0 text-[var(--tf-text-muted)] transition-transform duration-150", open && "rotate-90")}
        />
      </button>

      {open && (
        <div className="border-t border-[var(--tf-border)] bg-[var(--tf-canvas)]/60 px-3.5 py-3">
          {decision.blockedReason && (
            <div className="mb-2.5 flex items-start gap-2 rounded-lg border border-[var(--tf-warn-border)] bg-[var(--tf-warn-soft)] px-2.5 py-2 text-[12px] text-[var(--tf-warn)]">
              <AlertTriangle size={14} className="mt-0.5 shrink-0" />
              <span>{decision.blockedReason}</span>
            </div>
          )}
          {decision.details.length > 0 && (
            <ul className="mb-2.5 space-y-1 text-[12px] text-[var(--tf-text-secondary)]">
              {decision.details.map((line, i) => (
                <li key={i} className="flex items-start gap-1.5">
                  <span className="mt-1.5 h-1 w-1 shrink-0 rounded-full bg-[var(--tf-planner)]" />
                  <span>{line}</span>
                </li>
              ))}
            </ul>
          )}
          <pre className="max-h-[240px] overflow-auto rounded-lg border border-[var(--tf-border)] bg-[var(--tf-canvas)] p-2.5 text-[11px] leading-relaxed text-[var(--tf-text-secondary)]">
            {decision.rawJson}
          </pre>
        </div>
      )}
    </div>
  );
}

/* ---------- Message Row (Right-aligned Human Bubble + Rich Markdown Agent Reply) ---------- */
function MessageRow({
  message,
  linkedIntent,
  selected,
  onSelect,
  onFocusIntent,
}: {
  message: Message;
  linkedIntent: Intent | null;
  selected: boolean;
  onSelect: () => void;
  onFocusIntent: (id: string) => void;
}) {
  // Worker replies are often long JSON summaries. Showing them in full turns the
  // trace into a wall of text, so they start collapsed to one line.
  const [expanded, setExpanded] = useState(false);
  const compact = message.content.replace(/\s+/g, " ").trim();
  const collapsible = compact.length > 140 || message.content.split("\n").length > 3;
  const payload = parsePayload(message.content);
  if (message.role === "system") {
    return (
      <div
        onClick={onSelect}
        className="flex cursor-pointer items-center gap-2 rounded-lg px-2 py-1 text-[11.5px] text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)]"
      >
        <Clock size={12} className="shrink-0 opacity-70" />
        <span className="min-w-0 flex-1 break-words">{message.content}</span>
        <span className="tf-mono shrink-0 text-[10.5px] tabular-nums">{fmtClockPrecise(message.created_at)}</span>
      </div>
    );
  }

  const human = isHuman(message.role);
  const meta = roleMeta(message.role);

  if (human) {
    const actionLabel = messageLead(message);
    return (
      <div className="flex justify-end py-1">
        <div
          onClick={onSelect}
          className={cn(
            "max-w-[82%] cursor-pointer rounded-2xl rounded-br-sm border px-4 py-2.5 shadow-[var(--tf-highlight)] transition",
            selected
              ? "border-[var(--tf-accent)] bg-[var(--tf-accent-soft)]"
              : "border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)]/85 hover:border-[var(--tf-accent)]",
          )}
        >
          <div className="mb-1 flex items-center justify-end gap-2">
            <Badge tone="accent" className="px-1.5 py-0 text-[10px]">
              {actionLabel}
            </Badge>
            <span className="tf-mono text-[10.5px] text-[var(--tf-text-muted)] tabular-nums">
              {fmtClockPrecise(message.created_at)}
            </span>
          </div>
          <p className="whitespace-pre-wrap break-words text-[13px] leading-[1.6] text-[var(--tf-text)]">
            {message.content}
          </p>
        </div>
      </div>
    );
  }

  const avatarTone =
    meta.cls === "planner"
      ? "border-[var(--tf-planner-border)] bg-[var(--tf-planner-soft)] text-[var(--tf-planner)]"
      : "border-[var(--tf-info-border)] bg-[var(--tf-info-soft)] text-[var(--tf-info)]";

  const nameTone = meta.cls === "planner" ? "text-[var(--tf-planner)]" : "text-[var(--tf-info)]";

  return (
    <div
      onClick={onSelect}
      className={cn(
        "flex cursor-pointer items-start gap-2.5 rounded-xl p-2.5 transition",
        selected ? "bg-[var(--tf-surface-2)] ring-1 ring-[var(--tf-accent-border)]" : "hover:bg-[var(--tf-hover)]/60",
      )}
    >
      <div
        className={cn(
          "mt-0.5 flex h-6.5 w-6.5 shrink-0 items-center justify-center rounded-lg border text-[10.5px] font-bold",
          avatarTone,
        )}
      >
        {meta.initial}
      </div>
      <div className="min-w-0 flex-1">
        <div className="mb-1.5 flex flex-wrap items-center gap-2">
          <span className={cn("text-[12px] font-semibold", nameTone)}>{meta.name}</span>
          {linkedIntent && (
            <button
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                onFocusIntent(linkedIntent.id);
              }}
              title={`聚焦方向：${linkedIntent.objective}`}
              className="inline-flex max-w-[260px] items-center gap-1 rounded-md border border-[var(--tf-border)] bg-[var(--tf-surface-2)] px-1.5 py-0.5 text-[10.5px] text-[var(--tf-text-secondary)] transition hover:border-[var(--tf-accent-border)] hover:text-[var(--tf-accent)]"
            >
              <Compass size={10} className="shrink-0" />
              <span className="truncate">{linkedIntent.objective}</span>
            </button>
          )}
          <span className="tf-mono text-[10.5px] text-[var(--tf-text-muted)] tabular-nums">
            {fmtClockPrecise(message.created_at)}
          </span>
        </div>
        {payload ? (
          <div>
            <div className="flex items-start gap-2">
              <p className="line-clamp-1 min-w-0 flex-1 text-[12.5px] leading-[1.6] text-[var(--tf-text-secondary)]">
                {payload.headline}
              </p>
              <button
                type="button"
                onClick={(event) => {
                  event.stopPropagation();
                  setExpanded(!expanded);
                }}
                className="shrink-0 rounded-md border border-[var(--tf-border)] px-1.5 py-0.5 text-[10.5px] text-[var(--tf-text-muted)] transition hover:border-[var(--tf-accent-border)] hover:text-[var(--tf-accent)]"
              >
                {expanded ? "收起" : "详情"}
              </button>
            </div>
            {expanded && (
              <div className="mt-1.5 space-y-1">
                {payload.rows.map((row) => (
                  <div key={row.key} className="flex gap-2 text-[11.5px] leading-[1.5]">
                    <span className="tf-mono w-32 shrink-0 truncate text-[var(--tf-text-muted)]">{row.key}</span>
                    <span className="min-w-0 flex-1 break-words text-[var(--tf-text-secondary)]">{row.value}</span>
                  </div>
                ))}
                <pre className="mt-1 max-h-[200px] overflow-auto rounded-lg border border-[var(--tf-border)] bg-[var(--tf-canvas)] p-2 text-[10.5px] leading-relaxed text-[var(--tf-text-muted)]">
                  {payload.raw}
                </pre>
              </div>
            )}
          </div>
        ) : collapsible && !expanded ? (
          <div className="flex items-start gap-2">
            <p className="line-clamp-1 min-w-0 flex-1 text-[12.5px] leading-[1.6] text-[var(--tf-text-secondary)]">
              {compact}
            </p>
            <button
              type="button"
              onClick={(event) => {
                event.stopPropagation();
                setExpanded(true);
              }}
              className="shrink-0 rounded-md border border-[var(--tf-border)] px-1.5 py-0.5 text-[10.5px] text-[var(--tf-text-muted)] transition hover:border-[var(--tf-accent-border)] hover:text-[var(--tf-accent)]"
            >
              展开
            </button>
          </div>
        ) : (
          <div>
            <MarkdownLite content={message.content} />
            {collapsible && (
              <button
                type="button"
                onClick={(event) => {
                  event.stopPropagation();
                  setExpanded(false);
                }}
                className="mt-1 rounded-md border border-[var(--tf-border)] px-1.5 py-0.5 text-[10.5px] text-[var(--tf-text-muted)] transition hover:border-[var(--tf-accent-border)] hover:text-[var(--tf-accent)]"
              >
                收起
              </button>
            )}
          </div>
        )}
      </div>
    </div>
  );
}

/* ---------- Standalone / High-signal Tool Card ---------- */
function ToolCard({
  call,
  open,
  selected,
  onToggle,
  onSelect,
}: {
  call: ToolCall;
  open: boolean;
  selected: boolean;
  onToggle: () => void;
  onSelect: () => void;
}) {
  const brief = toolBrief(call);
  const state = toolStatus(call);
  const isError = call.status === "failed";
  const isBlocked = call.status === "blocked";
  const failure = failureReason(call);

  const statusTone =
    state.cls === "ok"
      ? "text-[var(--tf-success)]"
      : state.cls === "bad"
        ? "text-[var(--tf-danger)]"
        : state.cls === "warn"
          ? "text-[var(--tf-warn)]"
          : "text-[var(--tf-text-muted)]";

  return (
    <div
      className={cn(
        "ml-9 overflow-hidden rounded-xl border bg-[var(--tf-surface)] transition",
        selected
          ? "border-[var(--tf-accent)] shadow-[0_0_0_1px_var(--tf-accent-soft)]"
          : isError
            ? "border-[var(--tf-danger-border)] bg-[var(--tf-danger-soft)]/30"
            : isBlocked
              ? "border-[var(--tf-warn-border)] bg-[var(--tf-warn-soft)]/30"
              : "border-[var(--tf-border)] hover:border-[var(--tf-border-strong)]",
      )}
    >
      <button
        type="button"
        onClick={onToggle}
        aria-expanded={open}
        className="flex w-full items-center gap-2 px-3 py-2 text-left"
      >
        <Terminal size={13} className={cn("shrink-0", isError ? "text-[var(--tf-danger)]" : isBlocked ? "text-[var(--tf-warn)]" : "text-[var(--tf-planner)]")} />
        {brief.method ? (
          <span
            className={cn(
              "tf-mono shrink-0 rounded border px-1.5 py-0.5 text-[10px] font-bold leading-none",
              methodBadgeStyle(brief.method),
            )}
          >
            {brief.method}
          </span>
        ) : brief.tag ? (
          <Badge tone={brief.tone ?? "neutral"} className="shrink-0">
            {brief.tag}
          </Badge>
        ) : null}
        <span className="tf-mono min-w-0 flex-1 truncate text-[12px] font-medium text-[var(--tf-text)]">
          {brief.target}
        </span>

        <div className="flex shrink-0 items-center gap-2">
          {call.evidence_count > 0 && <Badge tone="accent">证据 {call.evidence_count}</Badge>}
          <span className={cn("tf-mono inline-flex items-center gap-1 text-[11px] font-medium", statusTone)}>
            {state.cls === "ok" && <CheckCircle2 size={11} />}
            {state.label}
          </span>
          {call.output?.bytes ? (
            <span className="tf-mono text-[10.5px] text-[var(--tf-text-muted)] tabular-nums">
              {fmtBytes(call.output.bytes)}
            </span>
          ) : null}
          <ChevronRight
            size={13}
            className={cn("text-[var(--tf-text-muted)] transition-transform duration-150", open && "rotate-90")}
          />
        </div>
      </button>

      {(isError || isBlocked) && failure && (
        <div
          className={cn(
            "flex items-start gap-1.5 border-t px-3 py-1.5 text-[11.5px]",
            isError
              ? "border-[var(--tf-danger-border)]/60 bg-[var(--tf-danger-soft)]/40 text-[var(--tf-danger)]"
              : "border-[var(--tf-warn-border)]/60 bg-[var(--tf-warn-soft)]/40 text-[var(--tf-warn)]",
          )}
        >
          <AlertTriangle size={12} className="mt-0.5 shrink-0" />
          <span className="min-w-0 flex-1">
            <span className="font-medium">{failure.label}</span>
            {failure.detail && failure.detail !== failure.label && (
              <span className="text-[var(--tf-text-secondary)]">：{failure.detail}</span>
            )}
          </span>
        </div>
      )}

      {open && (
        <div className="border-t border-[var(--tf-border)] bg-[var(--tf-canvas)]/50 px-3.5 py-3">
          <dl className="grid grid-cols-[76px_minmax(0,1fr)] gap-x-3 gap-y-1.5 text-[11.5px]">
            <dt className="text-[var(--tf-text-muted)]">工具</dt>
            <dd className="tf-mono text-[var(--tf-text-secondary)]">{call.name}</dd>
            <dt className="text-[var(--tf-text-muted)]">时间</dt>
            <dd className="tf-mono text-[var(--tf-text-secondary)] tabular-nums">
              {new Date(call.created_at).toLocaleString("zh-CN")}
            </dd>
            <dt className="text-[var(--tf-text-muted)]">Scope</dt>
            <dd className="tf-mono text-[var(--tf-text-secondary)]">v{call.scope_version}</dd>
            {call.output?.remote_ip && (
              <>
                <dt className="text-[var(--tf-text-muted)]">远端连接</dt>
                <dd className="tf-mono text-[var(--tf-text-secondary)]">{call.output.remote_ip}</dd>
              </>
            )}
            {call.summary && (
              <>
                <dt className="text-[var(--tf-text-muted)]">摘要</dt>
                <dd className="break-words text-[var(--tf-text-secondary)]">{call.summary}</dd>
              </>
            )}
            {call.policy_reason && (
              <>
                <dt className="text-[var(--tf-text-muted)]">策略判定</dt>
                <dd className="break-words text-[var(--tf-warn)]">{call.policy_reason}</dd>
              </>
            )}
            {brief.command && (
              <>
                <dt className="text-[var(--tf-text-muted)]">参数</dt>
                <dd className="tf-mono break-all text-[var(--tf-text-secondary)]">{brief.command}</dd>
              </>
            )}
          </dl>

          <div className="mt-3 flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={onToggle}
              className="inline-flex h-7 items-center gap-1.5 rounded-md border border-[var(--tf-border-strong)] bg-[var(--tf-surface)] px-2.5 text-[11.5px] font-medium text-[var(--tf-text)] transition hover:bg-[var(--tf-hover)]"
            >
              <Wrench size={11} /> 展开入参/输出
            </button>
            {call.status === "succeeded" && (
              <a
                href={`/api/v1/tool-calls/${call.id}/output`}
                target="_blank"
                rel="noopener noreferrer"
                className="inline-flex h-7 items-center gap-1 rounded-md px-2 text-[11.5px] text-[var(--tf-text-secondary)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
              >
                <ExternalLink size={11} /> 完整输出
              </a>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
