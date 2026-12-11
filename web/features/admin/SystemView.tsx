"use client";

import { ClipboardList, RefreshCw, ShieldAlert } from "lucide-react";
import Link from "next/link";
import { useCallback, useEffect, useState } from "react";
import { api } from "@/lib/api";
import type { Task } from "@/components/wb/types";
import { fmtRelative } from "@/components/wb/format";
import { AppShell } from "@/components/layout/AppShell";
import { Badge } from "@/components/ui/Badge";
import { cn } from "@/components/ui/cn";
import { Skeleton } from "@/components/ui/Skeleton";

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

export default function SystemView() {
  const [tab, setTab] = useState<Tab>("policy");
  const [policy, setPolicy] = useState<Policy | null>(null);
  const [audit, setAudit] = useState<Audit[]>([]);
  const [cursor, setCursor] = useState("");
  const [tasks, setTasks] = useState<Task[]>([]);
  const [taskId, setTaskId] = useState("");
  const [blocks, setBlocks] = useState<Block[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);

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
    api<Block[]>(`/tasks/${taskId}/policy-blocks`).then(setBlocks).catch(() => {});
  }, [taskId]);

  async function loadMore() {
    if (!cursor || busy) return;
    setBusy(true);
    try {
      const next = await api<{ items: Audit[]; next_cursor: string }>(
        `/audit-log?limit=50&cursor=${encodeURIComponent(cursor)}`,
      );
      setAudit((prior) => [...prior, ...next.items]);
      setCursor(next.next_cursor);
    } finally {
      setBusy(false);
    }
  }

  return (
    <AppShell
      active="system"
      title="策略与审计"
      subtitle="POLICY & AUDIT"
      icon={<ShieldAlert size={16} />}
      headerActions={
        <div className="flex items-center gap-2">
          <Badge tone="neutral">运行边界只读</Badge>
          <button
            type="button"
            onClick={() => void load()}
            title="刷新"
            className="flex h-7.5 w-7.5 items-center justify-center rounded-lg border border-[var(--tf-border)] text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
          >
            <RefreshCw size={13} />
          </button>
        </div>
      }
      footerLeft={
        <>
          <span className="tf-mono tabular-nums">{audit.length} 条审计记录</span>
          <span className="h-3 w-px bg-[var(--tf-border)]" />
          <span className="tf-mono tabular-nums">{policy?.blocked_tool_calls ?? 0} 次策略阻断</span>
        </>
      }
      footerRight={<span>审计日志追加式写入，不可篡改</span>}
    >
      {() => (
        <div className="mx-auto max-w-[1040px] space-y-5 p-6">
          {/* Tabs */}
          <div className="inline-flex items-center gap-1 rounded-xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-1">
            {[
              { key: "policy" as Tab, label: "运行边界" },
              { key: "blocks" as Tab, label: "策略阻断" },
              { key: "audit" as Tab, label: "审计日志" },
            ].map((item) => (
              <button
                key={item.key}
                type="button"
                onClick={() => setTab(item.key)}
                className={cn(
                  "h-7.5 rounded-lg px-3.5 text-[12.5px] font-medium transition",
                  tab === item.key
                    ? "bg-[var(--tf-active)] text-[var(--tf-text)]"
                    : "text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text-secondary)]",
                )}
              >
                {item.label}
              </button>
            ))}
          </div>

          {loading ? (
            <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
              <Skeleton className="h-24 w-full" />
              <Skeleton className="h-24 w-full" />
              <Skeleton className="h-24 w-full" />
            </div>
          ) : tab === "policy" && policy ? (
            <>
              <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
                {[
                  { label: "全局并发上限", value: String(policy.global_worker_limit), sub: "个 Worker 并行执行" },
                  { label: "单 Run 模型轮次", value: String(policy.worker_hard_limits.model_rounds), sub: "硬性上限" },
                  { label: "单 Run 工具调用", value: String(policy.worker_hard_limits.tool_calls), sub: "硬性上限" },
                  { label: "单 Run Token", value: String(policy.worker_hard_limits.tokens), sub: "超出即收尾" },
                  { label: "单 Run 时长", value: `${policy.worker_hard_limits.seconds}s`, sub: "超时自动中断" },
                  { label: "累计策略阻断", value: String(policy.blocked_tool_calls), sub: "本组织全部任务" },
                ].map((card) => (
                  <div
                    key={card.label}
                    className="rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5 shadow-[var(--tf-highlight)]"
                  >
                    <div className="text-[12px] text-[var(--tf-text-muted)]">{card.label}</div>
                    <div className="tf-mono mt-2 text-[26px] font-semibold tracking-tight text-[var(--tf-text)] tabular-nums">
                      {card.value}
                    </div>
                    <div className="mt-1 text-[11px] text-[var(--tf-text-muted)]">{card.sub}</div>
                  </div>
                ))}
              </div>
              <p className="text-[12px] leading-relaxed text-[var(--tf-text-muted)]">
                以上为部署级硬性安全边界，控制台只读展示；需调整请修改服务端环境变量后重启。单任务 Scope 与策略在任务工作台的「设置」中维护。
              </p>
            </>
          ) : tab === "blocks" ? (
            <div className="space-y-4">
              <div className="flex items-center justify-between gap-3">
                <span className="text-[12.5px] text-[var(--tf-text-secondary)]">
                  按任务查看被策略引擎拦截的工具调用记录
                </span>
                <select
                  value={taskId}
                  onChange={(e) => setTaskId(e.target.value)}
                  className="h-8.5 min-w-[220px] rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-surface)] px-3 text-[12px] text-[var(--tf-text)]"
                >
                  <option value="">选择任务</option>
                  {tasks.map((t) => (
                    <option key={t.id} value={t.id}>
                      {t.title}
                    </option>
                  ))}
                </select>
              </div>

              {!taskId ? (
                <div className="rounded-2xl border border-dashed border-[var(--tf-border)] py-14 text-center text-[13px] text-[var(--tf-text-muted)]">
                  请选择一个任务查看策略阻断记录
                </div>
              ) : blocks.length === 0 ? (
                <div className="rounded-2xl border border-dashed border-[var(--tf-border)] py-14 text-center text-[13px] text-[var(--tf-text-muted)]">
                  该任务没有策略阻断记录
                </div>
              ) : (
                <div className="overflow-hidden rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] divide-y divide-[var(--tf-border)]">
                  {blocks.map((b) => (
                    <div key={b.id} className="grid grid-cols-[150px_minmax(0,1fr)_90px_84px] items-center gap-3 px-5 py-3 text-[12.5px]">
                      <span className="tf-mono font-medium text-[var(--tf-warn)]">{b.tool}</span>
                      <span className="break-words text-[var(--tf-text-secondary)]">{b.reason || b.summary || "策略拒绝"}</span>
                      <span className="tf-mono text-right text-[11px] text-[var(--tf-text-muted)] tabular-nums">
                        {fmtRelative(b.created_at)}
                      </span>
                      <Link
                        href={`/task/?id=${encodeURIComponent(taskId)}`}
                        className="text-right text-[12px] font-medium text-[var(--tf-accent)] hover:underline"
                      >
                        打开任务
                      </Link>
                    </div>
                  ))}
                </div>
              )}
            </div>
          ) : (
            <div className="space-y-4">
              <div className="flex items-center justify-between text-[12.5px] text-[var(--tf-text-secondary)]">
                <span className="inline-flex items-center gap-1.5">
                  <ClipboardList size={14} className="text-[var(--tf-accent)]" />
                  追加式审计日志（已脱敏）
                </span>
                <span className="tf-mono text-[11.5px] text-[var(--tf-text-muted)]">{audit.length} 条</span>
              </div>

              <div className="overflow-hidden rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)]">
                <div className="grid grid-cols-[minmax(0,1.4fr)_140px_minmax(0,1fr)_100px] items-center gap-3 border-b border-[var(--tf-border)] bg-[var(--tf-surface-2)]/50 px-5 py-2.5 text-[11px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
                  <span>动作</span>
                  <span>操作者</span>
                  <span>资源</span>
                  <span className="text-right">时间</span>
                </div>
                <div className="divide-y divide-[var(--tf-border)]">
                  {audit.map((item) => (
                    <div
                      key={item.id}
                      className="grid grid-cols-[minmax(0,1.4fr)_140px_minmax(0,1fr)_100px] items-center gap-3 px-5 py-2.5 text-[12px]"
                    >
                      <span className="tf-mono truncate text-[var(--tf-text)]">{item.action}</span>
                      <span className="truncate text-[var(--tf-text-secondary)]">{item.actor || "系统"}</span>
                      <span className="tf-mono truncate text-[11.5px] text-[var(--tf-text-muted)]">
                        {item.resource_type}
                        {item.resource_id ? ` · ${item.resource_id.slice(0, 8)}` : ""}
                      </span>
                      <span className="tf-mono text-right text-[11px] text-[var(--tf-text-muted)] tabular-nums">
                        {fmtRelative(item.occurred_at)}
                      </span>
                    </div>
                  ))}
                  {audit.length === 0 && (
                    <p className="py-10 text-center text-[12.5px] text-[var(--tf-text-muted)]">暂无审计记录</p>
                  )}
                </div>
              </div>

              {cursor && (
                <button
                  type="button"
                  disabled={busy}
                  onClick={() => void loadMore()}
                  className="h-8.5 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-surface)] px-4 text-[12.5px] font-medium text-[var(--tf-text)] hover:bg-[var(--tf-hover)] disabled:opacity-45"
                >
                  {busy ? "加载中…" : "加载更早记录"}
                </button>
              )}
            </div>
          )}
        </div>
      )}
    </AppShell>
  );
}
