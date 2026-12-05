"use client";

import {
  Activity,
  ArrowRight,
  CircleAlert,
  LayoutDashboard,
  Plus,
  RefreshCw,
  ShieldCheck,
  Sparkles,
} from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";
import { api, redirectToLogin } from "../../lib/api";
import Rail from "./Rail";
import type { ApiUser, Task } from "./types";
import { fmtNumber, fmtRelative, taskMeta } from "./format";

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

const SEVERITY: { key: string; label: string; tone: string }[] = [
  { key: "critical", label: "严重", tone: "critical" },
  { key: "high", label: "高", tone: "high" },
  { key: "medium", label: "中", tone: "medium" },
  { key: "low", label: "低", tone: "low" },
  { key: "info", label: "提示", tone: "info" },
];

const FLOW = [
  { href: "/assets/", step: "01", title: "资产与范围", desc: "确定目标与授权边界" },
  { href: "/tasks/", step: "02", title: "探索与执行", desc: "方向、Worker 与工具" },
  { href: "/task/", step: "03", title: "证据与复核", desc: "复现、绑定证据、确认" },
  { href: "/traffic/", step: "04", title: "流量与报告", desc: "请求记录与导出" },
];

export default function Dashboard() {
  const [me, setMe] = useState<ApiUser | null>(null);
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [tasks, setTasks] = useState<Task[]>([]);
  const [metrics, setMetrics] = useState<Metrics | null>(null);
  const [health, setHealth] = useState<Health | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [updated, setUpdated] = useState<Date | null>(null);

  useEffect(() => {
    const saved = localStorage.getItem("wb-theme");
    if (saved === "light" || saved === "dark") setTheme(saved);
    api<ApiUser>("/me")
      .then(setMe)
      .catch((cause: Error & { status?: number }) => {
        if (cause.status === 401) redirectToLogin();
      });
  }, []);

  const load = useCallback(async () => {
    try {
      const [list, summary, ready] = await Promise.all([
        api<Task[]>("/tasks?limit=100"),
        api<Metrics>("/dashboard"),
        fetch("/health/ready", { cache: "no-store" }).then((response) => response.json() as Promise<Health>),
      ]);
      setTasks(list);
      setMetrics(summary);
      setHealth(ready);
      setUpdated(new Date());
      setError("");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "无法加载工作台指标");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
    const timer = window.setInterval(() => void load(), 20000);
    return () => window.clearInterval(timer);
  }, [load]);

  const counts = useMemo(
    () => ({
      running: tasks.filter((task) => task.status === "running").length,
      attention: tasks.filter((task) => ["paused", "failed"].includes(task.status)).length,
    }),
    [tasks],
  );

  const tokens = (metrics?.input_tokens ?? 0) + (metrics?.output_tokens ?? 0);
  const highRisk = (metrics?.findings.critical ?? 0) + (metrics?.findings.high ?? 0);
  const maxSeverity = Math.max(1, ...SEVERITY.map((item) => metrics?.findings[item.key] ?? 0));
  const isAdmin = me?.role === "admin";
  const canWrite = me?.role === "admin" || me?.role === "operator";

  function toggleTheme() {
    setTheme((prior) => {
      const next = prior === "dark" ? "light" : "dark";
      localStorage.setItem("wb-theme", next);
      return next;
    });
  }

  return (
    <div className="wb-root" data-theme={theme}>
      <Rail active="dashboard" isAdmin={isAdmin} theme={theme} onToggleTheme={toggleTheme} />

      <div className="wb-main">
        <header className="wb-taskbar">
          <span className="wb-icon-btn" aria-hidden="true">
            <LayoutDashboard size={17} strokeWidth={1.75} />
          </span>
          <div className="wb-task-title">
            <h1>漏洞挖掘工作台</h1>
            <span className="wb-task-id">OVERVIEW</span>
          </div>
          <div className="wb-taskbar-spacer" />
          {updated && <span className="wb-cell-dim">更新于 {updated.toLocaleTimeString("zh-CN")}</span>}
          <button className="wb-icon-btn" onClick={() => void load()} aria-label="刷新" title="刷新">
            <RefreshCw size={15} strokeWidth={1.75} />
          </button>
          {canWrite && (
            <a className="wb-btn primary" href="/tasks/new/">
              <Plus size={13} /> 新建任务
            </a>
          )}
        </header>

        {error && <div className="wb-error" role="alert">{error}</div>}

        <div className="wb-tab-scroll">
          <div className="wb-dash-inner">
            <p className="wb-dash-lead">
              从授权资产到可复核漏洞。跟踪挖掘任务、风险线索、证据与复测，每一步都限制在授权范围内。
            </p>

            <div className="wb-stat-grid wb-stat-grid-6">
              <a className="wb-stat" href="/findings/?tab=findings">
                <span>待复核线索</span>
                <strong>{metrics ? metrics.finding_statuses.draft ?? 0 : "—"}</strong>
              </a>
              <a className="wb-stat" href="/findings/?tab=findings">
                <span>已确认漏洞</span>
                <strong>{metrics ? metrics.finding_statuses.confirmed ?? 0 : "—"}</strong>
              </a>
              <a className="wb-stat" href="/tasks/">
                <span>挖掘中任务</span>
                <strong>{counts.running}</strong>
              </a>
              <a className="wb-stat" href="/tasks/">
                <span>需处理任务</span>
                <strong>{counts.attention}</strong>
              </a>
              <div className="wb-stat">
                <span>活跃 Worker</span>
                <strong>{metrics?.active_workers ?? 0}</strong>
              </div>
              <div className="wb-stat">
                <span>累计 Token</span>
                <strong>{fmtNumber(tokens)}</strong>
              </div>
            </div>

            <nav className="wb-flow" aria-label="漏洞挖掘流程">
              {FLOW.map((item) => (
                <a className="wb-flow-card" href={item.href} key={item.step}>
                  <span className="wb-flow-step">{item.step}</span>
                  <strong>{item.title}</strong>
                  <small>{item.desc}</small>
                </a>
              ))}
            </nav>

            <div className="wb-dash-cols">
              <div className="wb-dash-main">
                <section className="wb-block">
                  <div className="wb-block-head">
                    <h3>待复核线索</h3>
                    <span className="wb-tag">{metrics ? metrics.finding_statuses.draft ?? 0 : 0} 条</span>
                    <span className="wb-spacer" />
                    <a className="wb-link" href="/findings/?tab=findings">全部 <ArrowRight size={12} /></a>
                  </div>
                  {loading && <p className="wb-empty">正在加载…</p>}
                  {!loading && (metrics?.review_queue.length ?? 0) === 0 && (
                    <p className="wb-empty">目前没有待复核线索。新的漏洞草稿会出现在这里。</p>
                  )}
                  <div className="wb-review-list">
                    {(metrics?.review_queue ?? []).map((item) => (
                      <a
                        className="wb-review-row"
                        key={item.id}
                        href={`/task/?id=${item.task_id}&tab=evidence`}
                      >
                        <span className={`wb-sev ${item.severity}`}>{item.severity}</span>
                        <span className="wb-review-main">
                          <span className="wb-review-title">{item.title}</span>
                          <span className="wb-review-sub">{item.task_title}</span>
                        </span>
                        <ArrowRight size={13} className="wb-chev" />
                      </a>
                    ))}
                  </div>
                </section>

                <section className="wb-block">
                  <div className="wb-block-head">
                    <h3>最近任务</h3>
                    <span className="wb-spacer" />
                    <a className="wb-link" href="/tasks/">全部任务 <ArrowRight size={12} /></a>
                  </div>
                  {loading && <p className="wb-empty">正在加载…</p>}
                  {!loading && tasks.length === 0 && (
                    <p className="wb-empty">还没有任务。{canWrite && <a className="wb-link" href="/tasks/new/">创建第一个</a>}</p>
                  )}
                  <div className="wb-review-list">
                    {tasks.slice(0, 8).map((task) => {
                      const meta = taskMeta(task.status);
                      return (
                        <a className="wb-review-row" key={task.id} href={`/task/?id=${encodeURIComponent(task.id)}`}>
                          <span className={`wb-badge ${meta.tone}`}>{meta.label}</span>
                          <span className="wb-review-main">
                            <span className="wb-review-title">{task.title}</span>
                            <span className="wb-review-sub">{task.description || "暂无说明"}</span>
                          </span>
                          <span className="wb-cell-dim">{fmtRelative(task.updated_at)}</span>
                          <ArrowRight size={13} className="wb-chev" />
                        </a>
                      );
                    })}
                  </div>
                </section>
              </div>

              <div className="wb-dash-side">
                <section className="wb-block">
                  <h3>风险分布</h3>
                  <p className="wb-risk-total">
                    <strong>{highRisk}</strong>
                    <span>高危及严重记录</span>
                  </p>
                  <div className="wb-risk-bars">
                    {SEVERITY.map((item) => {
                      const value = metrics?.findings[item.key] ?? 0;
                      return (
                        <div className="wb-risk-row" key={item.key}>
                          <span className="wb-risk-label">{item.label}</span>
                          <div className="wb-meter">
                            <span style={{ width: `${Math.round((value / maxSeverity) * 100)}%` }} />
                          </div>
                          <span className="wb-risk-count">{value}</span>
                        </div>
                      );
                    })}
                  </div>
                </section>

                <section className="wb-block">
                  <h3>运行状态</h3>
                  <dl className="wb-meta-grid">
                    <dt>活跃 Worker</dt>
                    <dd>{metrics?.active_workers ?? 0}</dd>
                    <dt>输入 Token</dt>
                    <dd>{fmtNumber(metrics?.input_tokens ?? 0)}</dd>
                    <dt>输出 Token</dt>
                    <dd>{fmtNumber(metrics?.output_tokens ?? 0)}</dd>
                    <dt>模型健康</dt>
                    <dd>
                      {metrics
                        ? Object.entries(metrics.models).map(([key, count]) => `${key} ${count}`).join(" · ") || "尚未配置"
                        : "—"}
                    </dd>
                  </dl>
                </section>

                <section className="wb-block">
                  <h3>服务状态</h3>
                  <div className="wb-health">
                    <span className={`wb-badge ${health?.status === "ok" ? "run" : "warn"}`}>
                      {health?.status === "ok" ? "可用" : "需要检查"}
                    </span>
                    {health?.version && <span className="wb-cell-dim">{health.version}</span>}
                  </div>
                  <div className="wb-health-list">
                    {Object.entries(health?.checks ?? {}).map(([key, value]) => (
                      <div className="wb-health-row" key={key}>
                        <span className="wb-mono">{key}</span>
                        <span className={`wb-badge ${value.status === "up" ? "run" : "high"}`}>
                          {value.status === "up" ? "正常" : "异常"}
                        </span>
                        {value.detail && <span className="wb-cell-dim">{value.detail}</span>}
                      </div>
                    ))}
                  </div>
                </section>
              </div>
            </div>

            <section className="wb-block">
              <div className="wb-block-head">
                <h3>最近动态</h3>
                <span className="wb-spacer" />
                <button className="wb-btn sm ghost" onClick={() => void load()}>
                  <RefreshCw size={12} /> 刷新
                </button>
              </div>
              <div className="wb-activity">
                {(metrics?.recent_activity ?? []).map((item, index) => (
                  <a className="wb-activity-row" href={`/task/?id=${item.task_id}`} key={`${item.task_id}-${index}`}>
                    <span className="wb-dot done" />
                    <span className="wb-mono wb-activity-kind">{item.kind}</span>
                    <span className="wb-activity-summary">{item.summary}</span>
                    <span className="wb-cell-dim">{fmtRelative(item.occurred_at)}</span>
                  </a>
                ))}
                {!loading && (metrics?.recent_activity.length ?? 0) === 0 && (
                  <p className="wb-empty">暂无挖掘动态。</p>
                )}
              </div>
            </section>
          </div>
        </div>

        <footer className="wb-statusbar">
          <span className="wb-item"><span className="wb-mono">{tasks.length}</span> 个任务</span>
          <span className="wb-sep" />
          <span className="wb-item"><span className="wb-mono">{counts.running}</span> 运行中</span>
          <span className="wb-sep" />
          <span className="wb-item"><span className="wb-mono">{fmtNumber(tokens)}</span> Token</span>
          <span className="wb-spacer" />
          <span className="wb-item">每 20 秒自动刷新</span>
        </footer>
      </div>
    </div>
  );
}
