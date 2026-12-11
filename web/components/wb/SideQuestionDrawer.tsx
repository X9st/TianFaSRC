"use client";

import { ArrowUp, Loader2, MessageSquareText, Sparkles, X } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { api } from "@/lib/api";
import type { Intent } from "./types";
import { fmtClock } from "./format";
import { Badge } from "@/components/ui/Badge";
import { MarkdownLite } from "@/components/ui/MarkdownLite";

export type SideQuestionItem = {
  id: string;
  intent_id?: string;
  question: string;
  answer: string;
  model?: string;
  created_at: string;
};

type SideQuestionDrawerProps = {
  taskId: string;
  open: boolean;
  initialQuestion?: string;
  intents: Intent[];
  onClose: () => void;
};

export default function SideQuestionDrawer({
  taskId,
  open,
  initialQuestion,
  intents,
  onClose,
}: SideQuestionDrawerProps) {
  const [items, setItems] = useState<SideQuestionItem[]>([]);
  const [question, setQuestion] = useState("");
  const [intentId, setIntentId] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const loadHistory = useCallback(async () => {
    try {
      const list = await api<SideQuestionItem[]>(`/tasks/${encodeURIComponent(taskId)}/side-questions`);
      setItems(list);
    } catch {
      /* ignore initial history error */
    }
  }, [taskId]);

  useEffect(() => {
    if (open) {
      void loadHistory();
    }
  }, [open, loadHistory]);

  useEffect(() => {
    if (initialQuestion && initialQuestion.trim()) {
      setQuestion(initialQuestion.trim());
    }
  }, [initialQuestion]);

  async function submit(customQuestion?: string) {
    const q = (customQuestion ?? question).trim();
    if (!q || busy) return;
    setBusy(true);
    setError("");
    try {
      const body: Record<string, string> = { question: q };
      if (intentId) body.intent_id = intentId;
      const created = await api<SideQuestionItem>(`/tasks/${encodeURIComponent(taskId)}/side-questions`, {
        method: "POST",
        body: JSON.stringify(body),
      });
      setItems((prev) => [...prev, created]);
      if (!customQuestion) setQuestion("");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "旁路快问请求失败");
    } finally {
      setBusy(false);
    }
  }

  if (!open) return null;

  return (
    <aside
      aria-label="旁路快问抽屉"
      className="flex h-full w-[380px] shrink-0 flex-col border-l border-[var(--tf-border)] bg-[var(--tf-surface)] shadow-[var(--tf-shadow-sm)]"
    >
      {/* Header */}
      <div className="flex h-11 shrink-0 items-center justify-between border-b border-[var(--tf-border)] px-3.5">
        <div className="flex items-center gap-2">
          <MessageSquareText size={14} className="text-[var(--tf-accent)]" />
          <span className="text-[12.5px] font-semibold text-[var(--tf-text)]">旁路快问 (/btw)</span>
          <Badge tone="accent">零污染上下文</Badge>
        </div>
        <button
          type="button"
          onClick={onClose}
          title="关闭旁路快问"
          aria-label="关闭旁路快问"
          className="flex h-6.5 w-6.5 items-center justify-center rounded-md text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
        >
          <X size={14} />
        </button>
      </div>

      {/* Scope selector */}
      <div className="border-b border-[var(--tf-border)] bg-[var(--tf-surface-2)]/40 px-3.5 py-2">
        <label className="flex items-center gap-2 text-[11.5px]">
          <span className="shrink-0 text-[var(--tf-text-muted)]">聚焦范围</span>
          <select
            value={intentId}
            onChange={(e) => setIntentId(e.target.value)}
            className="h-7 min-w-0 flex-1 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-2 text-[11.5px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent-border)]"
          >
            <option value="">全局任务图谱 + 最新发现快照</option>
            {intents.map((it) => (
              <option key={it.id} value={it.id}>
                [{it.status}] #{it.id.slice(0, 6)} {it.objective.slice(0, 28)}
              </option>
            ))}
          </select>
        </label>
      </div>

      {/* Messages */}
      <div className="flex-1 space-y-3 overflow-y-auto p-3.5">
        {items.length === 0 && !busy && (
          <div className="space-y-3 rounded-xl border border-[var(--tf-border)] bg-[var(--tf-canvas)]/65 p-3.5 text-[12px] leading-relaxed">
            <div className="font-semibold text-[var(--tf-text)]">什么是旁路快问 (/btw)？</div>
            <p className="text-[var(--tf-text-secondary)]">
              基于当前任务或指定 Worker 的只读快照独立提问，**不写入 Agent 会话历史、不消耗 Worker 回合预算、不打断后台执行**。
            </p>
            <div className="space-y-1.5 pt-1">
              {[
                "总结目前最值得优先人工复核的线索是什么？",
                "当前还有哪些高风险攻击面或鉴权边界未覆盖？",
                "分析已发现接口中可能存在 IDOR 或状态机越权的位置",
              ].map((preset) => (
                <button
                  key={preset}
                  type="button"
                  onClick={() => void submit(preset)}
                  className="flex w-full items-center gap-2 rounded-lg border border-[var(--tf-border)] bg-[var(--tf-surface)] px-2.5 py-2 text-left text-[11.5px] text-[var(--tf-text)] transition hover:border-[var(--tf-accent-border)] hover:text-[var(--tf-accent)]"
                >
                  <Sparkles size={12} className="shrink-0 text-[var(--tf-accent)]" />
                  <span>{preset}</span>
                </button>
              ))}
            </div>
          </div>
        )}

        {items.map((item) => (
          <div key={item.id} className="space-y-2 text-[12.5px]">
            <div className="ml-auto max-w-[90%] rounded-xl border border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)] px-3 py-2 text-[var(--tf-text)]">
              <div className="font-medium">{item.question}</div>
              <div className="mt-1 text-[10.5px] text-[var(--tf-text-muted)]">
                {item.intent_id ? `聚焦 #${item.intent_id.slice(0, 6)} · ` : ""}
                {fmtClock(item.created_at)}
              </div>
            </div>
            <div className="rounded-xl border border-[var(--tf-border)] bg-[var(--tf-canvas)] px-3 py-2.5 leading-relaxed text-[var(--tf-text)]">
              <MarkdownLite content={item.answer} />
              {item.model && (
                <div className="tf-mono mt-2 border-t border-[var(--tf-border)] pt-1.5 text-[10.5px] text-[var(--tf-text-muted)]">
                  模型：{item.model}
                </div>
              )}
            </div>
          </div>
        ))}

        {busy && (
          <div className="flex items-center gap-2 text-[12px] text-[var(--tf-text-muted)]">
            <Loader2 size={13} className="animate-spin text-[var(--tf-accent)]" />
            <span>正在基于只读快照独立分析…</span>
          </div>
        )}
      </div>

      {/* Input */}
      <div className="border-t border-[var(--tf-border)] bg-[var(--tf-surface-2)]/40 p-3">
        {error && (
          <div className="mb-2 rounded-lg border border-[var(--tf-danger-border)] bg-[var(--tf-danger-soft)] px-2.5 py-1.5 text-[11.5px] text-[var(--tf-danger)]">
            {error}
          </div>
        )}
        <div className="flex items-center gap-2">
          <input
            value={question}
            onChange={(e) => setQuestion(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Enter" && !e.nativeEvent.isComposing) {
                e.preventDefault();
                void submit();
              }
            }}
            placeholder="输入旁路分析问题（Enter 发送）…"
            className="h-8.5 min-w-0 flex-1 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12.5px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent)]"
          />
          <button
            type="button"
            disabled={!question.trim() || busy}
            onClick={() => void submit()}
            aria-label="发送旁路问题"
            className="flex h-8.5 w-8.5 shrink-0 items-center justify-center rounded-xl bg-[var(--tf-accent)] text-[var(--tf-on-accent)] transition hover:bg-[var(--tf-accent-hover)] disabled:opacity-45"
          >
            {busy ? <Loader2 size={14} className="animate-spin" /> : <ArrowUp size={15} />}
          </button>
        </div>
      </div>
    </aside>
  );
}
