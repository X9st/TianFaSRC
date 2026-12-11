"use client";

import {
  Activity,
  ArrowRight,
  CheckCircle2,
  Cpu,
  LayoutDashboard,
  RefreshCw,
  Server,
  ShieldAlert,
} from "lucide-react";
import Link from "next/link";
import { useCallback, useEffect, useMemo, useState } from "react";
import { api } from "@/lib/api";
import type { Task } from "@/components/wb/types";
import { fmtNumber, fmtRelative, taskMeta } from "@/components/wb/format";
import { AppShell } from "@/components/layout/AppShell";
import { Badge, type BadgeTone } from "@/components/ui/Badge";
import { cn } from "@/components/ui/cn";
import { Skeleton } from "@/components/ui/Skeleton";

type Health = {
  status: string;
  version: string;
  checks: Record<string, { status: string; detail?: string }>;
};

type ReviewFinding = {
  id: string;
  task_id: string;
  task_title: string;
  title: string;
  severity: string;
};

type Metrics = {
  active_workers: number;
  input_tokens: number;
  output_tokens: number;
  cost_minor: number;
  findings: Record<string, number>;
  finding_statuses: Record<string, number>;
  review_queue: ReviewFinding[];
  models: Record<string, number>;
  recent_activity: { task_id: string; kind: string; summary: string; occurred_at: string }[];
};

const SEVERITIES: { key: string; label: string; barColor: string; badgeTone: BadgeTone }[] = [
  { key: "critical", label: "严重", barColor: "#ef4444", badgeTone: "danger" },
  { key: "high", label: "高危", barColor: "#f97316", badgeTone: "danger" },
  { key: "medium", label: "中危", barColor: "#fbbf24", badgeTone: "warn" },
  { key: "low", label: "低危", barColor: "#60a5fa", badgeTone: "info" },
  { key: "info", label: "提示", barColor: "#64748b", badgeTone: "neutral" },
];

function toneFromTask(tone: string): BadgeTone {
  switch (tone) {
    case "run":
      return "success";
    case "warn":
      return "warn";
    case "high":
      return "danger";
    case "info":
      return "info";
    default:
      return "neutral";
  }
}

export default function DashboardView() {
  const [tasks, setTasks] = useState<Task[]>([]);
  const [metrics, setMetrics] = useState<Metrics | null>(null);
  const [health, setHealth] = useState<Health | null>(null);
  const [loading, setLoading] = useState(true);
  const [updated, setUpdated] = useState<Date | null>(null);

  const load = useCallback(async () => {
    try {
      const [list, summary, ready] = await Promise.all([
        api<Task[]>("/tasks?limit=100"),
        api<Metrics>("/dashboard"),
        fetch("/health/ready", { cache: "no-store" }).then((r) => r.json() as Promise<Health>),
      ]);
      setTasks(list);
      setMetrics(summary);
      setHealth(ready);
      setUpdated(new Date());
    } catch {
      /* handled silently on auto-poll */
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
    const timer = window.setInterval(() => void load(), 20_000);
    return () => window.clearInterval(timer);
  }, [load]);

  const counts = useMemo(
    () => ({
      running: tasks.filter((t) => t.status === "running").length,
      attention: tasks.filter((t) => ["paused", "failed"].includes(t.status)).length,
    }),
    [tasks],
  );

  const tokens = (metrics?.input_tokens ?? 0) + (metrics?.output_tokens ?? 0);
  const highRisk = (metrics?.findings.critical ?? 0) + (metrics?.findings.high ?? 0);
  const maxSeverity = Math.max(1, ...SEVERITIES.map((s) => metrics?.findings[s.key] ?? 0));

  return (
    <AppShell
      active="dashboard"
      title="漏洞挖掘工作台"
      subtitle="OVERVIEW"
      icon={<LayoutDashboard size={16} />}
      headerActions={
        <div className="flex items-center gap-2">
          {updated && (
            <span className="tf-mono hidden text-[11px] text-[var(--tf-text-muted)] lg:inline tabular-nums">
              更新于 {updated.toLocaleTimeString("zh-CN")}
            </span>
          )}
          <button
            type="button"
            onClick={() => void load()}
            title="刷新指标"
            aria-label="刷新指标"
            className="flex h-7.5 w-7.5 items-center justify-center rounded-lg border border-[var(--tf-border)] text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
          >
            <RefreshCw size={13} />
          </button>
        </div>
      }
      footerLeft={
        <>
          <span className="tf-mono tabular-nums">{tasks.length} 个任务</span>
          <span className="h-3 w-px bg-[var(--tf-border)]" />
          <span className="tf-mono tabular-nums">{counts.running} 运行中</span>
          <span className="h-3 w-px bg-[var(--tf-border)]" />
          <span className="tf-mono tabular-nums">{fmtNumber(tokens)} Token</span>
        </>
      }
      footerRight={<span>每 20 秒自动刷新</span>}
    >
      {({ canWrite }) => (
        <div className="mx-auto max-w-[1220px] space-y-6 p-6">
          {/* Action-First KPI Row */}
          <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-6">
            <Link
              href="/findings/"
              className="group rounded-xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-4 shadow-[var(--tf-highlight)] transition hover:border-[var(--tf-danger-border)]"
            >
              <div className="text-[11.5px] font-medium text-[var(--tf-text-muted)]">待复核线索</div>
              <div className="tf-mono mt-2 text-[24px] font-semibold text-[var(--tf-text)] tabular-nums">
                {metrics ? (metrics.finding_statuses.draft ?? 0) : "—"}
              </div>
              <div className="mt-1 text-[10.5px] text-[var(--tf-danger)]">
                高危/严重 {highRisk}
              </div>
            </Link>

            <Link
              href="/findings/"
              className="group rounded-xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-4 shadow-[var(--tf-highlight)] transition hover:border-[var(--tf-success-border)]"
            >
              <div className="text-[11.5px] font-medium text-[var(--tf-text-muted)]">已确认漏洞</div>
              <div className="tf-mono mt-2 text-[24px] font-semibold text-[var(--tf-success)] tabular-nums">
                {metrics ? (metrics.finding_statuses.confirmed ?? 0) : "—"}
              </div>
              <div className="mt-1 text-[10.5px] text-[var(--tf-text-muted)]">可进入正式报告</div>
            </Link>

            <Link
              href="/tasks/"
              className="group rounded-xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-4 shadow-[var(--tf-highlight)] transition hover:border-[var(--tf-accent-border)]"
            >
              <div className="text-[11.5px] font-medium text-[var(--tf-text-muted)]">挖掘中任务</div>
              <div className="tf-mono mt-2 text-[24px] font-semibold text-[var(--tf-accent)] tabular-nums">
                {counts.running}
              </div>
              <div className="mt-1 text-[10.5px] text-[var(--tf-text-muted)]">共 {tasks.length} 个任务</div>
            </Link>

            <Link
              href="/tasks/"
              className="group rounded-xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-4 shadow-[var(--tf-highlight)] transition hover:border-[var(--tf-warn-border)]"
            >
              <div className="text-[11.5px] font-medium text-[var(--tf-text-muted)]">需处理任务</div>
              <div className="tf-mono mt-2 text-[24px] font-semibold text-[var(--tf-warn)] tabular-nums">
                {counts.attention}
              </div>
              <div className="mt-1 text-[10.5px] text-[var(--tf-text-muted)]">已暂停或失败</div>
            </Link>

            <div className="rounded-xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-4 shadow-[var(--tf-highlight)]">
              <div className="text-[11.5px] font-medium text-[var(--tf-text-muted)]">活跃 Worker</div>
              <div className="tf-mono mt-2 text-[24px] font-semibold text-[var(--tf-text)] tabular-nums">
                {metrics?.active_workers ?? 0}
              </div>
              <div className="mt-1 text-[10.5px] text-[var(--tf-text-muted)]">并行执行沙箱</div>
            </div>

            <div className="rounded-xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-4 shadow-[var(--tf-highlight)]">
              <div className="text-[11.5px] font-medium text-[var(--tf-text-muted)]">累计 Token</div>
              <div className="tf-mono mt-2 text-[24px] font-semibold text-[var(--tf-text)] tabular-nums">
                {fmtNumber(tokens)}
              </div>
              <div className="mt-1 text-[10.5px] text-[var(--tf-text-muted)] tabular-nums">
                入 {fmtNumber(metrics?.input_tokens ?? 0)} / 出 {fmtNumber(metrics?.output_tokens ?? 0)}
              </div>
            </div>
          </div>

          {/* Main 2-Column Command Grid */}
          <div className="grid gap-6 lg:grid-cols-[minmax(0,1.5fr)_minmax(300px,0.95fr)]">
            {/* Left Primary Column */}
            <div className="space-y-6">
              {/* Pending Review Queue */}
              <section className="overflow-hidden rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] shadow-[var(--tf-highlight)]">
                <div className="flex items-center justify-between border-b border-[var(--tf-border)] px-5 py-3.5">
                  <div className="flex items-center gap-2">
                    <ShieldAlert size={15} className="text-[var(--tf-danger)]" />
                    <h2 className="text-[13.5px] font-semibold text-[var(--tf-text)]">待复核线索</h2>
                    <Badge tone="neutral">{metrics ? (metrics.finding_statuses.draft ?? 0) : 0}</Badge>
                  </div>
                  <Link
                    href="/findings/"
                    className="inline-flex items-center gap-1 text-[12px] font-medium text-[var(--tf-accent)] hover:underline"
                  >
                    全部 <ArrowRight size={12} />
                  </Link>
                </div>

                {loading ? (
                  <div className="space-y-2 p-4">
                    <Skeleton className="h-12 w-full" />
                    <Skeleton className="h-12 w-full" />
                  </div>
                ) : (metrics?.review_queue.length ?? 0) === 0 ? (
                  <div className="flex flex-col items-center justify-center py-10 text-center">
                    <CheckCircle2 size={20} className="mb-2 text-[var(--tf-success)] opacity-70" />
                    <p className="text-[12.5px] text-[var(--tf-text-secondary)]">暂无待复核线索</p>
                  </div>
                ) : (
                  <div className="divide-y divide-[var(--tf-border)]">
                    {(metrics?.review_queue ?? []).map((item) => (
                      <Link
                        key={item.id}
                        href={`/task/?id=${encodeURIComponent(item.task_id)}&tab=evidence`}
                        className="flex items-center gap-3 px-5 py-3 transition hover:bg-[var(--tf-hover)]"
                      >
                        <Badge
                          tone={
                            item.severity === "critical" || item.severity === "high"
                              ? "danger"
                              : item.severity === "medium"
                                ? "warn"
                                : "info"
                          }
                          className="w-14 justify-center uppercase"
                        >
                          {item.severity}
                        </Badge>
                        <div className="min-w-0 flex-1">
                          <div className="truncate text-[13px] font-medium text-[var(--tf-text)]">
                            {item.title}
                          </div>
                          <div className="mt-0.5 truncate text-[11.5px] text-[var(--tf-text-muted)]">
                            {item.task_title}
                          </div>
                        </div>
                        <ArrowRight size={14} className="shrink-0 text-[var(--tf-text-muted)]" />
                      </Link>
                    ))}
                  </div>
                )}
              </section>

              {/* Recent Tasks */}
              <section className="overflow-hidden rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] shadow-[var(--tf-highlight)]">
                <div className="flex items-center justify-between border-b border-[var(--tf-border)] px-5 py-3.5">
                  <h2 className="text-[13.5px] font-semibold text-[var(--tf-text)]">最近挖掘任务</h2>
                  <Link
                    href="/tasks/"
                    className="inline-flex items-center gap-1 text-[12px] font-medium text-[var(--tf-accent)] hover:underline"
                  >
                    全部任务 <ArrowRight size={12} />
                  </Link>
                </div>

                {loading ? (
                  <div className="space-y-2 p-4">
                    <Skeleton className="h-12 w-full" />
                    <Skeleton className="h-12 w-full" />
                  </div>
                ) : tasks.length === 0 ? (
                  <div className="py-10 text-center text-[12.5px] text-[var(--tf-text-muted)]">
                    还没有挖掘任务。
                    {canWrite && (
                      <Link href="/tasks/new/" className="ml-1 text-[var(--tf-accent)] underline">
                        立即创建
                      </Link>
                    )}
                  </div>
                ) : (
                  <div className="divide-y divide-[var(--tf-border)]">
                    {tasks.slice(0, 8).map((task) => {
                      const meta = taskMeta(task.status);
                      return (
                        <Link
                          key={task.id}
                          href={`/task/?id=${encodeURIComponent(task.id)}`}
                          className="flex items-center gap-3 px-5 py-3 transition hover:bg-[var(--tf-hover)]"
                        >
                          <Badge tone={toneFromTask(meta.tone)} dot pulse={task.status === "running"}>
                            {meta.label}
                          </Badge>
                          <div className="min-w-0 flex-1">
                            <div className="truncate text-[13px] font-medium text-[var(--tf-text)]">
                              {task.title}
                            </div>
                            <div className="mt-0.5 truncate text-[11.5px] text-[var(--tf-text-muted)]">
                              {task.description || "暂无说明"}
                            </div>
                          </div>
                          <span className="tf-mono shrink-0 text-[11px] text-[var(--tf-text-muted)] tabular-nums">
                            {fmtRelative(task.updated_at)}
                          </span>
                          <ArrowRight size={14} className="shrink-0 text-[var(--tf-text-muted)]" />
                        </Link>
                      );
                    })}
                  </div>
                )}
              </section>
            </div>

            {/* Right Telemetry Column */}
            <div className="space-y-6">
              {/* Semantic Risk Distribution */}
              <section className="rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5 shadow-[var(--tf-highlight)]">
                <h2 className="text-[12px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
                  风险分布
                </h2>
                <div className="mt-3 flex items-baseline gap-2">
                  <span className="tf-mono text-[30px] font-semibold tracking-tight text-[var(--tf-text)] tabular-nums">
                    {highRisk}
                  </span>
                  <span className="text-[12px] text-[var(--tf-text-muted)]">条高危及严重记录</span>
                </div>
                <div className="mt-4 space-y-2.5">
                  {SEVERITIES.map((item) => {
                    const value = metrics?.findings[item.key] ?? 0;
                    const pct = Math.round((value / maxSeverity) * 100);
                    return (
                      <div key={item.key} className="grid grid-cols-[36px_minmax(0,1fr)_30px] items-center gap-2.5">
                        <span className="text-[12px] text-[var(--tf-text-secondary)]">{item.label}</span>
                        <div className="h-2 overflow-hidden rounded-full bg-[var(--tf-surface-2)]">
                          <div
                            className="h-full rounded-full transition-all duration-300"
                            style={{ width: `${pct}%`, background: item.barColor }}
                          />
                        </div>
                        <span className="tf-mono text-right text-[11.5px] text-[var(--tf-text-muted)] tabular-nums">
                          {value}
                        </span>
                      </div>
                    );
                  })}
                </div>
              </section>

              {/* Runtime & Model Health */}
              <section className="rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5 shadow-[var(--tf-highlight)]">
                <div className="mb-3 flex items-center gap-2">
                  <Cpu size={14} className="text-[var(--tf-accent)]" />
                  <h2 className="text-[12px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
                    模型与算力
                  </h2>
                </div>
                <dl className="divide-y divide-[var(--tf-border)]/70 text-[12px]">
                  <div className="flex items-center justify-between py-2">
                    <dt className="text-[var(--tf-text-muted)]">活跃 Worker</dt>
                    <dd className="tf-mono font-medium text-[var(--tf-text)] tabular-nums">
                      {metrics?.active_workers ?? 0}
                    </dd>
                  </div>
                  <div className="flex items-center justify-between py-2">
                    <dt className="text-[var(--tf-text-muted)]">模型状态</dt>
                    <dd className="tf-mono text-[var(--tf-text-secondary)]">
                      {metrics
                        ? Object.entries(metrics.models)
                            .map(([k, c]) => `${k} ${c}`)
                            .join(" · ") || "尚未配置"
                        : "—"}
                    </dd>
                  </div>
                </dl>
              </section>

              {/* Service Health */}
              <section className="rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5 shadow-[var(--tf-highlight)]">
                <div className="mb-3 flex items-center justify-between">
                  <div className="flex items-center gap-2">
                    <Server size={14} className="text-[var(--tf-info)]" />
                    <h2 className="text-[12px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
                      服务健康
                    </h2>
                  </div>
                  <Badge tone={health?.status === "ok" ? "success" : "warn"} dot>
                    {health?.status === "ok" ? "运行正常" : "需检查"}
                  </Badge>
                </div>
                <div className="space-y-2">
                  {Object.entries(health?.checks ?? {}).map(([key, value]) => (
                    <div
                      key={key}
                      className="flex items-center justify-between rounded-lg border border-[var(--tf-border)] bg-[var(--tf-canvas)]/50 px-3 py-1.5 text-[12px]"
                    >
                      <span className="tf-mono text-[var(--tf-text-secondary)]">{key}</span>
                      <Badge tone={value.status === "up" ? "success" : "danger"}>
                        {value.status === "up" ? "正常" : "异常"}
                      </Badge>
                    </div>
                  ))}
                </div>
              </section>
            </div>
          </div>

          {/* Recent Activity Feed */}
          <section className="overflow-hidden rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] shadow-[var(--tf-highlight)]">
            <div className="flex items-center justify-between border-b border-[var(--tf-border)] px-5 py-3.5">
              <div className="flex items-center gap-2">
                <Activity size={14} className="text-[var(--tf-accent)]" />
                <h2 className="text-[13.5px] font-semibold text-[var(--tf-text)]">最近动态</h2>
              </div>
              <button
                type="button"
                onClick={() => void load()}
                className="inline-flex items-center gap-1 rounded-md px-2 py-1 text-[11.5px] text-[var(--tf-text-secondary)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
              >
                <RefreshCw size={12} /> 刷新
              </button>
            </div>

            {(metrics?.recent_activity.length ?? 0) === 0 ? (
              <p className="py-8 text-center text-[12.5px] text-[var(--tf-text-muted)]">暂无挖掘动态</p>
            ) : (
              <div className="divide-y divide-[var(--tf-border)]">
                {(metrics?.recent_activity ?? []).map((item, idx) => (
                  <Link
                    key={`${item.task_id}-${idx}`}
                    href={`/task/?id=${encodeURIComponent(item.task_id)}`}
                    className="grid grid-cols-[12px_160px_minmax(0,1fr)_80px] items-center gap-3 px-5 py-2.5 text-[12px] transition hover:bg-[var(--tf-hover)]"
                  >
                    <span className="h-1.5 w-1.5 rounded-full bg-[var(--tf-info)]" />
                    <span className="tf-mono truncate text-[11px] text-[var(--tf-text-muted)]">{item.kind}</span>
                    <span className="truncate text-[var(--tf-text)]">{item.summary}</span>
                    <span className="tf-mono text-right text-[11px] text-[var(--tf-text-muted)] tabular-nums">
                      {fmtRelative(item.occurred_at)}
                    </span>
                  </Link>
                ))}
              </div>
            )}
          </section>
        </div>
      )}
    </AppShell>
  );
}
