"use client";

import {
  ChevronRight,
  Pause,
  PauseCircle,
  Plus,
  RotateCcw,
  Search,
  Sparkles,
  Target,
  X,
} from "lucide-react";
import { useMemo, useState } from "react";
import type { Detail, Intent } from "@/components/wb/types";
import { intentHeadline, intentMeta } from "@/components/wb/format";
import { cn } from "@/components/ui/cn";
import { Skeleton } from "@/components/ui/Skeleton";

type IntentFilter = "all" | "active" | "blocked" | "done";

type IntentSidebarProps = {
  detail: Detail | null;
  intents: Intent[];
  activeIntentId: string | null;
  onSelectIntent: (id: string | null) => void;
  onStopIntent: (intent: Intent) => void;
  onTakeoverIntent: (intent: Intent) => void;
  onRetryIntent: (intent: Intent) => void;
  onNewIntent: () => void;
  width: number;
};

const FILTERS: { key: IntentFilter; label: string }[] = [
  { key: "all", label: "全部" },
  { key: "active", label: "进行中" },
  { key: "blocked", label: "阻塞" },
  { key: "done", label: "已结束" },
];

const ENDED_STATUSES = ["done", "stopped"];

function dotClass(status: string): string {
  switch (status) {
    case "running":
      return "bg-[var(--tf-success)] tf-pulse-dot";
    case "leased":
    case "open":
      return "bg-[var(--tf-text-muted)]";
    case "done":
      return "bg-[var(--tf-info)]";
    case "blocked":
    case "exhausted":
      return "bg-[var(--tf-warn)]";
    case "failed":
      return "bg-[var(--tf-danger)]";
    default:
      return "bg-[var(--tf-text-muted)]";
  }
}

export default function IntentSidebar({
  detail,
  intents,
  activeIntentId,
  onSelectIntent,
  onStopIntent,
  onTakeoverIntent,
  onRetryIntent,
  onNewIntent,
  width,
}: IntentSidebarProps) {
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());
  const [endedOpen, setEndedOpen] = useState<Set<string>>(new Set());
  const toggleEnded = (goalId: string) =>
    setEndedOpen((prev) => {
      const next = new Set(prev);
      if (next.has(goalId)) next.delete(goalId);
      else next.add(goalId);
      return next;
    });
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<IntentFilter>("all");

  const counts = useMemo(
    () => ({
      all: intents.length,
      // paused is still work in progress (it can be resumed) and stopped is
      // finished; leaving both out meant three of the four filters hid them.
      active: intents.filter((i) => ["open", "leased", "running", "paused"].includes(i.status)).length,
      blocked: intents.filter((i) => ["blocked", "exhausted", "failed"].includes(i.status)).length,
      done: intents.filter((i) => ["done", "stopped"].includes(i.status)).length,
    }),
    [intents],
  );

  const filteredIntents = useMemo(() => {
    const q = query.trim().toLowerCase();
    return intents.filter((intent) => {
      if (filter === "active" && !["open", "leased", "running", "paused"].includes(intent.status)) return false;
      if (filter === "blocked" && !["blocked", "exhausted", "failed"].includes(intent.status)) return false;
      if (filter === "done" && !["done", "stopped"].includes(intent.status)) return false;
      if (q && !intent.objective.toLowerCase().includes(q) && !intent.id.toLowerCase().includes(q)) return false;
      return true;
    });
  }, [intents, query, filter]);

  const groups = useMemo(() => {
    const goals = detail?.goals ?? [];
    const list = goals
      .map((goal) => ({
        goal,
        items: filteredIntents.filter((intent) => intent.goal_id === goal.id),
      }))
      .filter((group) => group.items.length > 0 || (filter === "all" && !query.trim()));

    const orphan = filteredIntents.filter((intent) => !goals.some((goal) => goal.id === intent.goal_id));
    if (orphan.length > 0) {
      list.push({
        goal: { id: "__orphan", text: "未归属方向", state: "open", priority: 0 },
        items: orphan,
      });
    }
    return list;
  }, [detail, filteredIntents, filter, query]);

  function toggleGroup(id: string) {
    setCollapsed((prior) => {
      const next = new Set(prior);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  return (
    <aside
      aria-label="目标与探索方向"
      style={{ width }}
      className="flex h-full shrink-0 flex-col border-r border-[var(--tf-border)] bg-[var(--tf-surface)]"
    >
      {/* Header */}
      <div className="flex h-11 shrink-0 items-center justify-between border-b border-[var(--tf-border)] px-3">
        <div className="flex items-center gap-2">
          <Target size={14} className="text-[var(--tf-accent)]" />
          <span className="text-[12px] font-semibold tracking-wide text-[var(--tf-text)]">
            探索方向
          </span>
          <span className="tf-mono rounded bg-[var(--tf-hover)] px-1.5 py-0.5 text-[10.5px] text-[var(--tf-text-muted)] tabular-nums">
            {intents.length}
          </span>
        </div>
        <button
          type="button"
          onClick={onNewIntent}
          title="派发新方向"
          className="flex h-6 items-center gap-1 rounded-md border border-[var(--tf-border)] bg-[var(--tf-surface-2)] px-2 text-[11px] font-medium text-[var(--tf-text-secondary)] transition hover:border-[var(--tf-accent-border)] hover:text-[var(--tf-accent)]"
        >
          <Plus size={12} />
          新增
        </button>
      </div>

      {/* Search & Filter */}
      <div className="space-y-2 border-b border-[var(--tf-border)] p-2.5">
        <div className="relative flex items-center">
          <Search size={13} className="pointer-events-none absolute left-2.5 text-[var(--tf-text-muted)]" />
          <input
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            placeholder="搜索方向或关键词…"
            aria-label="搜索方向"
            className="h-7 w-full rounded-lg border border-[var(--tf-border)] bg-[var(--tf-canvas)] pl-7 pr-7 text-[12px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent-border)]"
          />
          {query && (
            <button
              type="button"
              onClick={() => setQuery("")}
              className="absolute right-2 rounded p-0.5 text-[var(--tf-text-muted)] hover:text-[var(--tf-text)]"
              aria-label="清空搜索"
            >
              <X size={12} />
            </button>
          )}
        </div>

        <div className="grid grid-cols-4 gap-1">
          {FILTERS.map((item) => {
            const active = filter === item.key;
            return (
              <button
                key={item.key}
                type="button"
                onClick={() => setFilter(item.key)}
                className={cn(
                  "flex h-6 items-center justify-center gap-1 rounded-md text-[11px] font-medium transition tabular-nums",
                  active
                    ? "bg-[var(--tf-active)] text-[var(--tf-text)] shadow-[inset_0_0_0_1px_var(--tf-border-strong)]"
                    : "text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text-secondary)]",
                )}
              >
                <span>{item.label}</span>
                {counts[item.key] > 0 && (
                  <span className="tf-mono text-[9.5px] opacity-70">{counts[item.key]}</span>
                )}
              </button>
            );
          })}
        </div>
      </div>

      {/* Active filter quick reset */}
      {activeIntentId && (
        <div className="flex items-center justify-between border-b border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)] px-3 py-1.5 text-[11px] text-[var(--tf-accent)]">
          <span className="truncate font-medium">已聚焦单个方向</span>
          <button
            type="button"
            onClick={() => onSelectIntent(null)}
            className="shrink-0 font-medium underline-offset-2 hover:underline"
          >
            查看全部
          </button>
        </div>
      )}

      {/* Tree list */}
      <div className="flex-1 overflow-y-auto p-2">
        {!detail && (
          <div className="space-y-2.5 p-1">
            <Skeleton className="h-6 w-3/4" />
            <Skeleton className="h-14 w-full" />
            <Skeleton className="h-14 w-full" />
            <Skeleton className="h-14 w-full" />
          </div>
        )}

        {detail && groups.length === 0 && (
          <div className="flex flex-col items-center justify-center px-4 py-10 text-center">
            <Sparkles size={18} className="mb-2 text-[var(--tf-text-muted)] opacity-60" />
            <p className="text-[12px] font-medium text-[var(--tf-text-secondary)]">
              {query || filter !== "all" ? "没有匹配的方向" : "还没有探索方向"}
            </p>
            <p className="mt-1 text-[11px] leading-relaxed text-[var(--tf-text-muted)]">
              {query || filter !== "all"
                ? "尝试清除筛选条件"
                : "让 Planner 规划一轮，或点击上方新增手动派发"}
            </p>
          </div>
        )}

        {groups.map(({ goal, items }) => {
          const isOpen = !collapsed.has(goal.id);
          const ended = items.filter((i) => ENDED_STATUSES.includes(i.status));
          const live = items.filter((i) => !ENDED_STATUSES.includes(i.status));
          // Ended directions are history, not work in progress. They stay
          // collapsed unless the operator explicitly filters for them or opens
          // the group's footer.
          const showEnded = filter === "done" || endedOpen.has(goal.id);
          const visible = filter === "done" ? items : showEnded ? items : live;
          const doneCount = ended.length;

          return (
            <div key={goal.id} className="mb-2.5">
              <button
                type="button"
                onClick={() => toggleGroup(goal.id)}
                className="group flex w-full items-center gap-1.5 rounded-md px-2 py-1.5 text-left transition hover:bg-[var(--tf-hover)]"
              >
                <ChevronRight
                  size={13}
                  className={cn(
                    "shrink-0 text-[var(--tf-text-muted)] transition-transform duration-150",
                    isOpen && "rotate-90",
                  )}
                />
                <span className="min-w-0 flex-1 truncate text-[11.5px] font-semibold text-[var(--tf-text-secondary)] group-hover:text-[var(--tf-text)]">
                  {goal.text}
                </span>
                <span className="tf-mono shrink-0 text-[10px] text-[var(--tf-text-muted)] tabular-nums">
                  {doneCount}/{items.length}
                </span>
              </button>

              {isOpen && (
                <div className="mt-0.5 space-y-1 pl-2">
                  {visible.map((intent) => {
                    const meta = intentMeta(intent.status);
                    const headline = intentHeadline(intent.objective);
                    const parkedKind = parkedChallenge(intent.blocking_reason);
                    const parked = parkedKind !== "";
                    const isSelected = activeIntentId === intent.id;
                    const canStop = ["open", "leased", "running", "blocked"].includes(intent.status);
                    const canRetry = ["blocked", "exhausted", "stopped", "failed"].includes(intent.status);

                    return (
                      <div
                        key={intent.id}
                        role="button"
                        tabIndex={0}
                        onClick={() => onSelectIntent(isSelected ? null : intent.id)}
                        onKeyDown={(event) => {
                          if (event.key === "Enter" || event.key === " ") {
                            event.preventDefault();
                            onSelectIntent(isSelected ? null : intent.id);
                          }
                        }}
                        className={cn(
                          "group relative flex cursor-pointer items-start gap-2 rounded-lg border px-2.5 py-2 transition",
                          isSelected
                            ? "border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)] shadow-[var(--tf-highlight)]"
                            : "border-transparent hover:border-[var(--tf-border)] hover:bg-[var(--tf-hover)]",
                        )}
                      >
                        <span className={cn("mt-1.5 h-2 w-2 shrink-0 rounded-full", dotClass(intent.status))} />

                        <div className="min-w-0 flex-1">
                          <p
                            title={intent.objective}
                            className={cn(
                              "line-clamp-1 text-[12px] leading-[1.45]",
                              isSelected ? "font-medium text-[var(--tf-text)]" : "text-[var(--tf-text)]/90",
                            )}
                          >
                            {headline.text}
                          </p>
                          {parked && (
                            <div className="mt-1 flex items-center gap-1.5">
                              <span className="inline-flex items-center gap-1 rounded border border-[var(--tf-warn-border)] bg-[var(--tf-warn-soft)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--tf-warn)]">
                                <PauseCircle size={10} />
                                等待接管 · {parkedKind}
                              </span>
                              <button
                                type="button"
                                onClick={(event) => {
                                  event.stopPropagation();
                                  onTakeoverIntent(intent);
                                }}
                                className="rounded border border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--tf-accent)] transition hover:border-[var(--tf-accent)]"
                              >
                                去接管
                              </button>
                            </div>
                          )}
                          <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
                            <span className="rounded bg-[var(--tf-surface-2)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--tf-text-secondary)]">
                              {meta.label}
                            </span>
                            <span className="rounded bg-[var(--tf-surface-2)] px-1.5 py-0.5 text-[10px] text-[var(--tf-text-muted)]">
                              {headline.kind}
                            </span>
                            <span className="tf-mono rounded bg-[var(--tf-surface-2)] px-1.5 py-0.5 text-[10px] text-[var(--tf-text-muted)]">
                              P{intent.priority}
                            </span>
                            {intent.attempt > 0 && (
                              <span className="tf-mono text-[10px] text-[var(--tf-text-muted)] tabular-nums">
                                #{intent.attempt}
                              </span>
                            )}
                          </div>
                        </div>

                        {(canStop || canRetry) && (
                          <div className="flex shrink-0 items-center gap-0.5 opacity-0 transition group-hover:opacity-100">
                            {canStop && (
                              <button
                                type="button"
                                title="停止方向"
                                aria-label={`停止方向：${intent.objective}`}
                                onClick={(event) => {
                                  event.stopPropagation();
                                  onStopIntent(intent);
                                }}
                                className="rounded p-1 text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-danger-soft)] hover:text-[var(--tf-danger)]"
                              >
                                <Pause size={12} />
                              </button>
                            )}
                            {canRetry && (
                              <button
                                type="button"
                                title="重新运行"
                                aria-label={`重试方向：${intent.objective}`}
                                onClick={(event) => {
                                  event.stopPropagation();
                                  onRetryIntent(intent);
                                }}
                                className="rounded p-1 text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-accent-soft)] hover:text-[var(--tf-accent)]"
                              >
                                <RotateCcw size={12} />
                              </button>
                            )}
                          </div>
                        )}
                      </div>
                    );
                  })}
                  {filter !== "done" && ended.length > 0 && (
                    <button
                      type="button"
                      onClick={() => toggleEnded(goal.id)}
                      className="flex w-full items-center gap-1.5 rounded-md px-2 py-1.5 text-left text-[11px] text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text-secondary)]"
                    >
                      <ChevronRight
                        size={11}
                        className={cn("shrink-0 transition-transform duration-150", showEnded && "rotate-90")}
                      />
                      <span>{showEnded ? "收起已结束" : `已结束 ${ended.length} 条`}</span>
                    </button>
                  )}
                </div>
              )}
            </div>
          );
        })}
      </div>
    </aside>
  );
}

// parkedChallenge reads the blocking reason the tool layer writes when a page
// needs a human (captcha, slider, SMS code). The direction is not failed — it is
// waiting, and the list has to say so or the operator will read it as dead.
const PARKED_KINDS: Record<string, string> = {
  recaptcha: "reCAPTCHA",
  hcaptcha: "hCaptcha",
  turnstile: "Turnstile",
  slider: "滑块",
  captcha: "验证码",
  "captcha-text": "验证码",
};

export function parkedChallenge(reason?: string | null): string {
  if (!reason || !reason.startsWith("needs_operator")) return "";
  const kind = reason.split(":")[1] ?? "";
  return PARKED_KINDS[kind] ?? "需人工验证";
}
