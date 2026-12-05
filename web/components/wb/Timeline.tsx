"use client";

import { ChevronRight, GitBranch, ShieldCheck, Terminal, Wrench } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import type { Approval, Message, TimelineItem, ToolCall } from "./types";
import {
  fmtBytes,
  fmtClock,
  fmtDay,
  isHuman,
  roleMeta,
  toolBrief,
  toolStatus,
} from "./format";

type TimelineProps = {
  messages: Message[];
  toolCalls: ToolCall[];
  approvals: Approval[];
  selectedCallId: string | null;
  selectedMessageId: string | null;
  onSelectCall: (id: string) => void;
  onSelectMessage: (id: string) => void;
  onDecideApproval: (id: string, approve: boolean, reason: string) => void;
  onAdvance: () => void;
  isAdmin: boolean;
  busy: boolean;
};

type RenderItem =
  | TimelineItem
  | { kind: "toolGroup"; id: string; at: string; calls: ToolCall[] };

const PAGE = 50;

export default function Timeline({
  messages,
  toolCalls,
  approvals,
  selectedCallId,
  selectedMessageId,
  onSelectCall,
  onSelectMessage,
  onDecideApproval,
  onAdvance,
  isAdmin,
  busy,
}: TimelineProps) {
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [groupsOpen, setGroupsOpen] = useState<Set<string>>(new Set());
  const [rejecting, setRejecting] = useState<string | null>(null);
  const [rejectReason, setRejectReason] = useState("");
  const [limit, setLimit] = useState(PAGE);
  const sentinel = useRef<HTMLDivElement | null>(null);

  const items = useMemo<TimelineItem[]>(() => {
    const list: TimelineItem[] = [
      ...messages.map((message) => ({
        kind: "message" as const,
        id: `m-${message.id}`,
        at: message.created_at,
        message,
      })),
      ...toolCalls.map((call) => ({
        kind: "tool" as const,
        id: `t-${call.id}`,
        at: call.created_at,
        call,
      })),
      ...approvals.map((approval) => ({
        kind: "approval" as const,
        id: `a-${approval.id}`,
        at: approval.requested_at,
        approval,
      })),
    ];
    return list.sort((a, b) => (a.at < b.at ? -1 : a.at > b.at ? 1 : 0));
  }, [messages, toolCalls, approvals]);

  // 连续同工具 ≥3 条折叠为一组
  const grouped = useMemo<RenderItem[]>(() => {
    const out: RenderItem[] = [];
    let index = 0;
    while (index < items.length) {
      const item = items[index];
      if (item.kind !== "tool") {
        out.push(item);
        index += 1;
        continue;
      }
      const name = item.call.name;
      let end = index + 1;
      while (
        end < items.length &&
        items[end].kind === "tool" &&
        (items[end] as Extract<TimelineItem, { kind: "tool" }>).call.name === name
      ) {
        end += 1;
      }
      const run = items.slice(index, end) as Extract<TimelineItem, { kind: "tool" }>[];
      if (run.length >= 3) {
        out.push({
          kind: "toolGroup",
          id: `g-${name}-${run[0].id}`,
          at: run[0].at,
          calls: run.map((entry) => entry.call),
        });
      } else {
        out.push(...run);
      }
      index = end;
    }
    return out;
  }, [items]);

  const visible = limit >= grouped.length ? grouped : grouped.slice(-limit);

  useEffect(() => {
    const node = sentinel.current;
    if (!node || limit >= grouped.length) return;
    const observer = new IntersectionObserver(
      (entries) => {
        if (entries[0].isIntersecting) setLimit((value) => value + PAGE);
      },
      { rootMargin: "160px" },
    );
    observer.observe(node);
    return () => observer.disconnect();
  }, [grouped.length, limit]);

  function toggle(id: string) {
    setExpanded((prior) => {
      const next = new Set(prior);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  function toggleGroup(id: string) {
    setGroupsOpen((prior) => {
      const next = new Set(prior);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  if (items.length === 0) {
    return (
      <div className="wb-empty">
        <strong>任务已就绪</strong>
        还没有活动。可以先让 Planner 规划一轮，或在下方直接提问。
        <div style={{ marginTop: 14 }}>
          <button className="wb-btn primary" onClick={onAdvance} disabled={busy}>
            立即规划
          </button>
        </div>
      </div>
    );
  }

  let lastDay = "";

  return (
    <>
      {limit < grouped.length && (
        <div ref={sentinel} className="wb-load-earlier">
          向上滚动加载更早的 {grouped.length - limit} 条…
        </div>
      )}

      {visible.map((item) => {
        const day = fmtDay(item.at);
        const showDay = day !== lastDay;
        if (showDay) lastDay = day;

        return (
          <div key={item.id}>
            {showDay && <div className="wb-day-sep">{day}</div>}

            {item.kind === "message" && (() => {
              const message = item.message;
              if (!message.content.trim()) return null;
              const agentJson =
                !isHuman(message.role) &&
                message.role !== "system" &&
                message.content.trim().startsWith("{");
              if (agentJson) {
                const summary = summarizeDecision(message.content);
                if (!summary) return null;
                return (
                  <div className={`wb-decision${expanded.has(message.id) ? " open" : ""}`}>
                    <button
                      className="wb-decision-head"
                      onClick={() => {
                        toggle(message.id);
                        onSelectMessage(message.id);
                      }}
                    >
                      <GitBranch size={13} strokeWidth={1.75} />
                      <span>{summary}</span>
                      <span className="wb-msg-time">{fmtClock(message.created_at)}</span>
                      <ChevronRight className="wb-chev" size={12} strokeWidth={2} />
                    </button>
                    {expanded.has(message.id) && (
                      <pre className="wb-code wb-decision-body">{message.content}</pre>
                    )}
                  </div>
                );
              }
              return (
                <MessageRow
                  message={message}
                  selected={selectedMessageId === message.id}
                  onSelect={() => onSelectMessage(message.id)}
                />
              );
            })()}

            {item.kind === "tool" && (
              <ToolRow
                call={item.call}
                open={expanded.has(item.call.id)}
                selected={selectedCallId === item.call.id}
                onToggle={() => {
                  toggle(item.call.id);
                  onSelectCall(item.call.id);
                }}
                onSelect={() => onSelectCall(item.call.id)}
              />
            )}

            {item.kind === "toolGroup" && (
              <div className="wb-tool-group">
                <button className="wb-tool-group-head" onClick={() => toggleGroup(item.id)}>
                  <Terminal size={13} strokeWidth={1.75} />
                  <span className="wb-mono">{item.calls[0].name}</span>
                  <span className="wb-tag">× {item.calls.length}</span>
                  <span className="wb-tool-group-stat">{summarizeGroup(item.calls)}</span>
                  <ChevronRight className={`wb-chev${groupsOpen.has(item.id) ? " rot90" : ""}`} size={12} />
                </button>
                {groupsOpen.has(item.id) && (
                  <div className="wb-tool-group-body">
                    {item.calls.map((call) => (
                      <ToolRow
                        key={call.id}
                        call={call}
                        open={expanded.has(call.id)}
                        selected={selectedCallId === call.id}
                        onToggle={() => {
                          toggle(call.id);
                          onSelectCall(call.id);
                        }}
                        onSelect={() => onSelectCall(call.id)}
                      />
                    ))}
                  </div>
                )}
              </div>
            )}

            {item.kind === "approval" && (
              <div className="wb-approval">
                <div className="wb-approval-top">
                  <span className={`wb-badge ${item.approval.status === "pending" ? "warn" : "ghost"}`}>
                    {item.approval.status === "pending" ? "待审批" : item.approval.status === "approved" ? "已通过" : "已拒绝"}
                  </span>
                  <span className="wb-approval-title">
                    {item.approval.tool_name}
                    {item.approval.status === "pending"
                      ? " 等待人工确认"
                      : item.approval.status === "approved"
                        ? " 已通过"
                        : " 已拒绝"}
                  </span>
                  <span className="wb-task-id">{fmtClock(item.approval.requested_at)}</span>
                </div>
                <p className="wb-approval-desc">
                  工具调用 <span className="wb-mono">{item.approval.tool_call_id.slice(0, 12)}</span>
                  {item.approval.reason ? ` · ${item.approval.reason}` : " · 命中策略：主动操作需人工确认"}
                </p>
                {item.approval.status === "pending" && isAdmin && (
                  <div className="wb-approval-actions">
                    <button
                      className="wb-btn ok sm"
                      disabled={busy}
                      onClick={() => onDecideApproval(item.approval.id, true, "")}
                    >
                      <ShieldCheck size={13} /> 通过
                    </button>
                    {rejecting === item.approval.id ? (
                      <>
                        <input
                          style={{
                            height: 26,
                            padding: "0 8px",
                            borderRadius: 5,
                            border: "1px solid var(--wb-border)",
                            background: "var(--wb-bg)",
                            color: "var(--wb-text)",
                            fontSize: 12,
                            minWidth: 160,
                          }}
                          autoFocus
                          placeholder="拒绝理由（必填）"
                          value={rejectReason}
                          onChange={(event) => setRejectReason(event.target.value)}
                        />
                        <button
                          className="wb-btn danger sm"
                          disabled={busy || !rejectReason.trim()}
                          onClick={() => {
                            onDecideApproval(item.approval.id, false, rejectReason.trim());
                            setRejecting(null);
                            setRejectReason("");
                          }}
                        >
                          确认拒绝
                        </button>
                        <button className="wb-btn sm ghost" onClick={() => setRejecting(null)}>
                          取消
                        </button>
                      </>
                    ) : (
                      <button className="wb-btn danger sm" disabled={busy} onClick={() => setRejecting(item.approval.id)}>
                        拒绝
                      </button>
                    )}
                  </div>
                )}
                {item.approval.status === "pending" && !isAdmin && (
                  <p className="wb-approval-desc" style={{ marginTop: 8 }}>
                    仅管理员可以审批。
                  </p>
                )}
              </div>
            )}
          </div>
        );
      })}
    </>
  );
}

function summarizeGroup(calls: ToolCall[]): string {
  const counts = { ok: 0, bad: 0, warn: 0 };
  for (const call of calls) {
    if (call.status === "succeeded") counts.ok += 1;
    else if (call.status === "failed") counts.bad += 1;
    else if (call.status === "blocked") counts.warn += 1;
  }
  const parts: string[] = [];
  if (counts.ok) parts.push(`${counts.ok} 成功`);
  if (counts.bad) parts.push(`${counts.bad} 失败`);
  if (counts.warn) parts.push(`${counts.warn} 阻断`);
  return parts.join(" · ") || `${calls.length} 次调用`;
}

function summarizeDecision(raw: string): string | null {
  try {
    const data = JSON.parse(raw) as Record<string, unknown>;
    const parts: string[] = [];
    const count = (key: string) => (Array.isArray(data[key]) ? (data[key] as unknown[]).length : 0);
    if (count("intents")) parts.push(`${count("intents")} 个方向`);
    if (count("todos")) parts.push(`${count("todos")} 个步骤`);
    if (count("steers")) parts.push(`${count("steers")} 条纠偏`);
    if (count("stops")) parts.push(`${count("stops")} 条停止`);
    if (count("proofs")) parts.push(`${count("proofs")} 条目标证明`);
    if (count("directions")) parts.push(`${count("directions")} 个候选方向`);
    if (typeof data.planning_blocked === "string" && data.planning_blocked.trim()) {
      parts.push(`暂无可派发方向：${data.planning_blocked.trim().slice(0, 48)}`);
    }
    if (!parts.length) return null;
    return `规划决策 · ${parts.join(" · ")}`;
  } catch {
    return null;
  }
}

function MessageRow({
  message,
  selected,
  onSelect,
}: {
  message: Message;
  selected: boolean;
  onSelect: () => void;
}) {
  if (message.role === "system") {
    return (
      <div className="wb-sys-line" onClick={onSelect} style={{ cursor: "pointer" }}>
        <Terminal className="wb-ico" size={13} strokeWidth={1.75} />
        <span style={{ flex: 1, minWidth: 0, overflowWrap: "anywhere" }}>{message.content}</span>
        <span className="wb-msg-time" style={{ marginLeft: "auto" }}>{fmtClock(message.created_at)}</span>
      </div>
    );
  }

  const human = isHuman(message.role);
  const meta = roleMeta(message.role);

  return (
    <div
      className={`wb-msg${human ? " user" : ""}`}
      onClick={onSelect}
      style={selected ? { outline: "1px solid var(--wb-accent-border)", outlineOffset: 4, borderRadius: 8 } : undefined}
    >
      {!human && <div className={`wb-avatar ${meta.cls}`}>{meta.initial}</div>}
      <div className="wb-msg-body">
        <div className="wb-msg-head">
          <span className={`wb-msg-name ${human ? "" : meta.cls}`}>{meta.name}</span>
          <span className="wb-msg-time">{fmtClock(message.created_at)}</span>
        </div>
        <p className="wb-msg-text">{message.content}</p>
      </div>
    </div>
  );
}

function ToolRow({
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

  return (
    <div className={`wb-tool${open ? " open" : ""}${selected ? " is-selected" : ""}`}>
      <button className="wb-tool-head" onClick={onToggle} aria-expanded={open}>
        <Terminal className="wb-tool-ico" size={14} strokeWidth={1.75} />
        {brief.method && <span className="wb-method">{brief.method}</span>}
        <span className="wb-tool-path">{brief.target}</span>
        <span className="wb-tool-spacer" />
        {call.evidence_count > 0 && <span className="wb-tool-size">证据 {call.evidence_count}</span>}
        <span className={`wb-tool-stat ${state.cls}`}>{state.label}</span>
        {call.output?.bytes ? <span className="wb-tool-size">{fmtBytes(call.output.bytes)}</span> : null}
        <ChevronRight className="wb-chev" size={13} strokeWidth={2} />
      </button>

      <div className="wb-tool-detail">
        <dl className="wb-kv">
          <dt>工具</dt>
          <dd>{call.name}</dd>
          <dt>时间</dt>
          <dd>{new Date(call.created_at).toLocaleString("zh-CN")}</dd>
          <dt>Scope</dt>
          <dd>v{call.scope_version}</dd>
          {call.output?.remote_ip && (
            <>
              <dt>实际连接</dt>
              <dd>{call.output.remote_ip}</dd>
            </>
          )}
          {call.summary && (
            <>
              <dt>结果</dt>
              <dd>{call.summary}</dd>
            </>
          )}
          {call.policy_reason && (
            <>
              <dt>策略</dt>
              <dd>{call.policy_reason}</dd>
            </>
          )}
          {brief.command && (
            <>
              <dt>命令</dt>
              <dd>{brief.command}</dd>
            </>
          )}
        </dl>
        <div className="wb-tool-actions">
          {call.status === "succeeded" && (
            <a
              className="wb-btn sm ghost"
              href={`/api/v1/tool-calls/${call.id}/output`}
              target="_blank"
              rel="noopener noreferrer"
            >
              下载完整输出
            </a>
          )}
          <button className="wb-btn sm ghost" onClick={onSelect}>
            <Wrench size={12} /> 在检查器查看
          </button>
        </div>
      </div>
    </div>
  );
}
