"use client";

import {
  ArrowUp,
  AtSign,
  Check,
  ChevronDown,
  Compass,
  CornerDownRight,
  Flag,
  Loader2,
  MessageSquare,
  MessageSquareText,
  ShieldBan,
} from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { api } from "@/lib/api";
import type { Detail, Finding, Intent, Traffic } from "@/components/wb/types";
import { cn } from "@/components/ui/cn";
import { Kbd } from "@/components/ui/Badge";
import { useToast } from "@/components/ui/Toast";

type ComposerBarProps = {
  taskId: string;
  detail: Detail | null;
  intents: Intent[];
  findings?: Finding[];
  traffic?: Traffic[];
  activeIntentId: string | null;
  onSent: () => void;
  onSideQuestion?: (question: string) => void;
  requestedMode?: { mode: string; nonce: number; prefill?: string; criteria?: string };
};

const MODES = [
  { key: "ask", label: "询问", icon: MessageSquare },
  { key: "btw", label: "旁路快问 (/btw)", icon: MessageSquareText },
  { key: "intent", label: "派方向", icon: Compass },
  { key: "steer", label: "纠偏", icon: CornerDownRight },
  { key: "goal", label: "加目标", icon: Flag },
  { key: "constraint", label: "加约束", icon: ShieldBan },
];

// One line per mode, in the operator's words. The buttons used to sit in a row
// with no explanation, so "改方向" and "纠偏" looked like the same thing.
const MODE_HINTS: Record<string, string> = {
  ask: "就当前任务发问，写入对话流",
  btw: "只读旁路分析，不进入 Agent 上下文",
  intent: "派一个新的验证方向，交给 Worker 执行",
  steer: "给正在跑的方向补一句指令，下一轮生效",
  goal: "追加一个可验证的挖掘目标",
  constraint: "追加一条禁止事项（草稿或暂停时）",
};

const PLACEHOLDERS: Record<string, string> = {
  ask: "向任务提问（写入对话流），或输入 /btw 触发零污染旁路快问…",
  btw: "零污染旁路快问：基于任务只读快照分析进展与疑点，不写入 Agent 上下文…",
  intent: "描述要派发的验证方向，输入 @ 可快捷引用端点、线索或方向…",
  steer: "写清纠偏指令，将注入该方向 Worker 的下一轮上下文…",
  goal: "追加一个可验证的挖掘目标…",
  constraint: "写明禁止事项（需任务处于草稿或暂停状态）…",
};

export default function ComposerBar({
  taskId,
  detail,
  intents,
  findings = [],
  traffic = [],
  activeIntentId,
  onSent,
  onSideQuestion,
  requestedMode,
}: ComposerBarProps) {
  const toast = useToast();
  const [mode, setMode] = useState("ask");
  const [modeMenuOpen, setModeMenuOpen] = useState(false);
  const [text, setText] = useState("");
  const [goalId, setGoalId] = useState("");
  const [intentId, setIntentId] = useState("");
  const [criteria, setCriteria] = useState("");
  const [mentionOpen, setMentionOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);

  const openGoals = (detail?.goals ?? []).filter((goal) => goal.state === "open");
  const liveIntents = intents.filter((intent) =>
    ["open", "leased", "running", "blocked", "exhausted", "paused"].includes(intent.status),
  );

  const mentionCandidates = useMemo(() => {
    const items: { key: string; kind: string; token: string; label: string }[] = [];
    const seenUrls = new Set<string>();
    for (const t of traffic) {
      try {
        const u = new URL(t.url);
        const clean = `${u.origin}${u.pathname}`;
        if (!seenUrls.has(clean)) {
          seenUrls.add(clean);
          items.push({ key: `ep-${t.id}`, kind: "端点", token: clean, label: `${t.method} ${u.pathname}` });
        }
      } catch {
        /* ignore */
      }
      if (items.length >= 6) break;
    }
    for (const f of findings.slice(0, 4)) {
      items.push({ key: `fd-${f.id}`, kind: "线索", token: `[线索:${f.title}]`, label: f.title });
    }
    for (const it of intents.slice(0, 4)) {
      items.push({
        key: `it-${it.id}`,
        kind: "方向",
        token: `[方向#${it.id.slice(0, 6)}:${it.objective.slice(0, 24)}]`,
        label: `#${it.id.slice(0, 6)} ${it.objective.slice(0, 32)}`,
      });
    }
    return items;
  }, [traffic, findings, intents]);

  useEffect(() => {
    if (!goalId && openGoals.length > 0) setGoalId(openGoals[0].id);
  }, [goalId, openGoals]);

  useEffect(() => {
    if (activeIntentId && liveIntents.some((i) => i.id === activeIntentId)) {
      setIntentId(activeIntentId);
    } else if (!intentId && liveIntents.length > 0) {
      setIntentId(liveIntents[0].id);
    }
  }, [activeIntentId, intentId, liveIntents]);

  useEffect(() => {
    if (requestedMode && requestedMode.nonce > 0) {
      setMode(requestedMode.mode);
      if (requestedMode.prefill !== undefined) setText(requestedMode.prefill);
      if (requestedMode.criteria !== undefined) setCriteria(requestedMode.criteria);
      window.setTimeout(() => textareaRef.current?.focus(), 40);
    }
  }, [requestedMode]);

  useEffect(() => {
    const node = textareaRef.current;
    if (!node) return;
    node.style.height = "auto";
    node.style.height = `${Math.min(node.scrollHeight, 160)}px`;
  }, [text]);

  function insertMention(token: string) {
    setText((prev) => {
      const trimmed = prev.endsWith("@") ? prev.slice(0, -1) : prev;
      return `${trimmed}${trimmed && !trimmed.endsWith(" ") ? " " : ""}${token} `;
    });
    setMentionOpen(false);
    textareaRef.current?.focus();
  }

  const trimmedText = text.trim();
  const isSlashBtw = mode === "btw" || /^\/btw(?:\s+|$)/i.test(trimmedText);
  const effectiveBtwQuestion = mode === "btw" ? trimmedText : trimmedText.replace(/^\/btw\s*/i, "").trim();

  const canSend = isSlashBtw
    ? effectiveBtwQuestion.length > 0 || mode === "btw"
    : trimmedText.length > 0 &&
      (mode !== "intent" || (goalId !== "" && criteria.trim().length > 0)) &&
      (mode !== "steer" || intentId !== "");

  async function send() {
    if (!canSend || busy) return;
    if (isSlashBtw && onSideQuestion) {
      onSideQuestion(effectiveBtwQuestion);
      setText("");
      return;
    }
    setBusy(true);
    try {
      const body: Record<string, string> = { action: mode, text: trimmedText };
      if (mode === "intent") {
        body.goal_id = goalId;
        body.success_criteria = criteria.trim();
      }
      if (mode === "steer") {
        body.intent_id = intentId;
      }
      await api(`/tasks/${taskId}/conversation`, {
        method: "POST",
        body: JSON.stringify(body),
      });
      setText("");
      setCriteria("");
      toast.success("指令已发送");
      onSent();
    } catch (cause) {
      toast.error("发送失败", cause instanceof Error ? cause.message : "请稍后重试");
    } finally {
      setBusy(false);
    }
  }

  const activeMode = MODES.find((item) => item.key === mode) ?? MODES[0];
  const ActiveIcon = activeMode.icon;

  return (
    <div className="shrink-0 border-t border-[var(--tf-border)] bg-[var(--tf-canvas)]/95 px-4 py-3 backdrop-blur-sm">
      <div className="mx-auto max-w-[820px]">
        <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
          <div className="relative">
            <button
              type="button"
              onClick={() => setModeMenuOpen((v) => !v)}
              aria-haspopup="listbox"
              aria-expanded={modeMenuOpen}
              className="flex h-7 items-center gap-1.5 rounded-md border border-[var(--tf-border)] bg-[var(--tf-surface-2)] px-2.5 text-[11.5px] font-medium text-[var(--tf-text-secondary)] transition hover:border-[var(--tf-border-strong)] hover:text-[var(--tf-text)]"
            >
              <ActiveIcon size={12} />
              {activeMode.label}
              <ChevronDown size={11} className={cn("transition", modeMenuOpen && "rotate-180")} />
            </button>

            {modeMenuOpen && (
              <>
                <div className="fixed inset-0 z-20" onClick={() => setModeMenuOpen(false)} />
                <div
                  role="listbox"
                  className="absolute bottom-9 left-0 z-30 w-[290px] overflow-hidden rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-elevated)] p-1.5 shadow-[var(--tf-shadow-lg)]"
                >
                  {MODES.map(({ key, label, icon: Icon }) => {
                    const selected = mode === key;
                    return (
                      <button
                        key={key}
                        type="button"
                        role="option"
                        aria-selected={selected}
                        onClick={() => {
                          setMode(key);
                          setModeMenuOpen(false);
                        }}
                        className={cn(
                          "flex w-full flex-col gap-0.5 rounded-lg px-2 py-1.5 text-left transition",
                          selected ? "bg-[var(--tf-accent-soft)]" : "hover:bg-[var(--tf-hover)]",
                        )}
                      >
                        <span
                          className={cn(
                            "flex items-center gap-1.5 text-[11.5px] font-medium",
                            selected ? "text-[var(--tf-accent)]" : "text-[var(--tf-text)]",
                          )}
                        >
                          <Icon size={12} />
                          {label}
                          {selected && <Check size={11} className="ml-auto" />}
                        </span>
                        <span className="pl-[18px] text-[10.5px] leading-[1.4] text-[var(--tf-text-muted)]">
                          {MODE_HINTS[key]}
                        </span>
                      </button>
                    );
                  })}
                </div>
              </>
            )}
          </div>

          {mentionCandidates.length > 0 && (
            <div className="relative">
              <button
                type="button"
                onClick={() => setMentionOpen((v) => !v)}
                className={cn(
                  "inline-flex h-6.5 items-center gap-1 rounded-md border px-2 text-[11px] font-medium transition",
                  mentionOpen
                    ? "border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)] text-[var(--tf-accent)]"
                    : "border-[var(--tf-border)] text-[var(--tf-text-muted)] hover:border-[var(--tf-border-strong)] hover:text-[var(--tf-text)]",
                )}
              >
                <AtSign size={11} /> 引用端点/线索
              </button>

              {mentionOpen && (
                <div className="absolute right-0 bottom-8 z-30 w-[320px] overflow-hidden rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-elevated)] p-1.5 shadow-[var(--tf-shadow-lg)]">
                  <div className="px-2 py-1 text-[10.5px] font-semibold text-[var(--tf-text-muted)]">
                    点击插入到输入框
                  </div>
                  <div className="max-h-[210px] space-y-0.5 overflow-y-auto">
                    {mentionCandidates.map((item) => (
                      <button
                        key={item.key}
                        type="button"
                        onClick={() => insertMention(item.token)}
                        className="flex w-full items-center gap-2 rounded-lg px-2 py-1.5 text-left text-[11.5px] transition hover:bg-[var(--tf-hover)]"
                      >
                        <span className="shrink-0 rounded bg-[var(--tf-surface-2)] px-1.5 py-0.5 text-[10px] text-[var(--tf-accent)]">
                          {item.kind}
                        </span>
                        <span className="tf-mono min-w-0 flex-1 truncate text-[var(--tf-text)]">{item.label}</span>
                      </button>
                    ))}
                  </div>
                </div>
              )}
            </div>
          )}
        </div>

        <div className="overflow-hidden rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-surface)] shadow-[var(--tf-highlight)] transition focus-within:border-[var(--tf-accent-border)] focus-within:ring-2 focus-within:ring-[var(--tf-accent-soft)]">
          <textarea
            ref={textareaRef}
            rows={2}
            value={text}
            maxLength={4000}
            placeholder={PLACEHOLDERS[mode] ?? PLACEHOLDERS.ask}
            aria-label="指令内容"
            onChange={(event) => {
              const val = event.target.value;
              setText(val);
              if (val.endsWith("@") && mentionCandidates.length > 0) setMentionOpen(true);
            }}
            onKeyDown={(event) => {
              if (event.key === "Escape" && mentionOpen) {
                setMentionOpen(false);
                return;
              }
              if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) {
                event.preventDefault();
                void send();
              }
            }}
            className="block max-h-[160px] min-h-[44px] w-full resize-none bg-transparent px-3.5 pt-3 pb-1.5 text-[13px] leading-relaxed text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)]"
          />

          {mode === "intent" && (
            <div className="flex flex-wrap gap-2 px-3.5 pb-2">
              <select
                value={goalId}
                onChange={(event) => setGoalId(event.target.value)}
                aria-label="关联目标"
                className="h-7.5 max-w-[240px] rounded-lg border border-[var(--tf-border)] bg-[var(--tf-canvas)] px-2.5 text-[12px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent-border)]"
              >
                {openGoals.length === 0 && <option value="">没有开放目标</option>}
                {openGoals.map((goal) => (
                  <option key={goal.id} value={goal.id}>
                    {goal.text.slice(0, 42)}
                  </option>
                ))}
              </select>
              <input
                value={criteria}
                onChange={(event) => setCriteria(event.target.value)}
                placeholder="成功判据：什么真实观察可确认漏洞或完成"
                maxLength={4000}
                aria-label="成功判据"
                className="h-7.5 min-w-[200px] flex-1 rounded-lg border border-[var(--tf-border)] bg-[var(--tf-canvas)] px-2.5 text-[12px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent-border)]"
              />
            </div>
          )}

          {mode === "steer" && (
            <div className="flex flex-wrap gap-2 px-3.5 pb-2">
              <select
                value={intentId}
                onChange={(event) => setIntentId(event.target.value)}
                aria-label="目标方向"
                className="h-7.5 w-full rounded-lg border border-[var(--tf-border)] bg-[var(--tf-canvas)] px-2.5 text-[12px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent-border)]"
              >
                {liveIntents.length === 0 && <option value="">没有进行中的方向</option>}
                {liveIntents.map((intent) => (
                  <option key={intent.id} value={intent.id}>
                    {intent.objective.slice(0, 64)}
                  </option>
                ))}
              </select>
            </div>
          )}

          <div className="flex items-center justify-between gap-2 border-t border-[var(--tf-border)]/70 bg-[var(--tf-surface-2)]/40 px-3 py-1.5">
            {/* 作用范围只在真的偏离默认时才占地方：常驻一行"当前任务"没有信息量。 */}
            <span className="truncate text-[11px] text-[var(--tf-text-muted)]">
              {isSlashBtw ? (
                <>
                  作用范围：<span className="font-medium text-[var(--tf-text-secondary)]">只读快照（零污染主循环）</span>
                </>
              ) : mode === "intent" && goalId ? (
                <>
                  作用范围：<span className="font-medium text-[var(--tf-text-secondary)]">目标 {goalId.slice(0, 8)}</span>
                </>
              ) : mode === "steer" && intentId ? (
                <>
                  作用范围：<span className="font-medium text-[var(--tf-text-secondary)]">方向 {intentId.slice(0, 8)}</span>
                </>
              ) : null}
            </span>

            <div className="flex shrink-0 items-center gap-2">
              <span className="hidden items-center gap-1 text-[10.5px] text-[var(--tf-text-muted)] sm:inline-flex">
                <Kbd>Enter</Kbd> 发送 · <Kbd>@</Kbd> 引用
              </span>
              <button
                type="button"
                disabled={!canSend || busy}
                onClick={() => void send()}
                aria-label="发送指令"
                className="flex h-7 w-7 items-center justify-center rounded-lg bg-[var(--tf-accent)] text-[var(--tf-on-accent)] transition hover:bg-[var(--tf-accent-hover)] disabled:cursor-not-allowed disabled:opacity-35"
              >
                {busy ? <Loader2 size={13} className="animate-spin" /> : <ArrowUp size={14} strokeWidth={2.25} />}
              </button>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
