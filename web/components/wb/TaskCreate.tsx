"use client";

import { ArrowLeft, Loader2, Plus, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { api, redirectToLogin } from "../../lib/api";
import Rail from "./Rail";
import type { ApiUser, Detail } from "./types";

type ScopeDraft = { effect: "allow" | "deny"; kind: string; value: string; ports: string };

const KINDS = [
  { value: "domain", label: "域名" },
  { value: "ip", label: "IP" },
  { value: "cidr", label: "CIDR 网段" },
  { value: "url_prefix", label: "URL 前缀" },
  { value: "service", label: "服务 host:port" },
];

const POLICIES = [
  { value: "autonomous", label: "自主执行" },
  { value: "graded", label: "分级审批" },
  { value: "approval", label: "全部审批" },
];

export default function TaskCreate() {
  const [me, setMe] = useState<ApiUser | null>(null);
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [goals, setGoals] = useState("");
  const [scope, setScope] = useState<ScopeDraft[]>([{ effect: "allow", kind: "domain", value: "", ports: "" }]);
  const [constraint, setConstraint] = useState("");
  const [policy, setPolicy] = useState("autonomous");
  const [workerLimit, setWorkerLimit] = useState(3);
  const [deadline, setDeadline] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    const saved = localStorage.getItem("wb-theme");
    if (saved === "light" || saved === "dark") setTheme(saved);
    api<ApiUser>("/me")
      .then(setMe)
      .catch((cause: Error & { status?: number }) => {
        if (cause.status === 401) redirectToLogin();
      });
  }, []);

  function toggleTheme() {
    setTheme((prior) => {
      const next = prior === "dark" ? "light" : "dark";
      localStorage.setItem("wb-theme", next);
      return next;
    });
  }

  function updateScope(index: number, patch: Partial<ScopeDraft>) {
    setScope((prior) => prior.map((item, at) => (at === index ? { ...item, ...patch } : item)));
  }

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    if (busy) return;
    const goalList = goals
      .split("\n")
      .map((line) => line.trim())
      .filter(Boolean);
    const entries = scope
      .map((item) => ({
        effect: item.effect,
        kind: item.kind,
        value: item.value.trim(),
        ports: item.ports
          .split(",")
          .map((part) => part.trim())
          .filter(Boolean)
          .map(Number),
      }))
      .filter((item) => item.value);

    if (!title.trim() || !description.trim() || goalList.length === 0 || entries.length === 0) {
      setError("请填写标题、描述、至少一个目标和一条授权范围");
      return;
    }
    if (entries.some((item) => item.ports.some((port) => !Number.isInteger(port) || port <= 0))) {
      setError("端口必须是正整数，多个端口用逗号分隔");
      return;
    }

    setBusy(true);
    setError("");
    try {
      const result = await api<Detail>("/tasks", {
        method: "POST",
        body: JSON.stringify({
          title: title.trim(),
          description: description.trim(),
          goals: goalList.map((text) => ({ text, priority: 5 })),
          scope: { entries },
          constraints: constraint.trim() ? [{ effect: "deny", text: constraint.trim() }] : [],
          execution: {
            policy_mode: policy,
            worker_limit: workerLimit,
            deadline_at: deadline ? new Date(deadline).toISOString() : null,
          },
        }),
      });
      window.location.href = `/task/?id=${encodeURIComponent(result.task.id)}`;
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "创建失败");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="wb-root" data-theme={theme}>
      <Rail active="tasks" isAdmin={me?.role === "admin"} theme={theme} onToggleTheme={toggleTheme} />

      <div className="wb-main">
        <header className="wb-taskbar">
          <a className="wb-icon-btn" href="/tasks/" aria-label="返回任务列表">
            <ArrowLeft size={17} strokeWidth={1.75} />
          </a>
          <div className="wb-task-title">
            <h1>新建任务</h1>
            <span className="wb-task-id">NEW</span>
          </div>
          <div className="wb-taskbar-spacer" />
          <a className="wb-btn" href="/tasks/">取消</a>
          <button className="wb-btn primary" form="task-create" type="submit" disabled={busy}>
            {busy ? <Loader2 size={13} className="wb-spin" /> : <Plus size={13} />}
            {busy ? "创建中…" : "创建任务"}
          </button>
        </header>

        {error && <div className="wb-error" role="alert">{error}</div>}

        <div className="wb-tab-scroll">
          <form className="wb-form" id="task-create" onSubmit={(event) => void submit(event)}>
            <section className="wb-form-section">
              <h3>基本信息</h3>
              <label className="wb-field">
                <span>任务标题</span>
                <input
                  required
                  value={title}
                  onChange={(event) => setTitle(event.target.value)}
                  placeholder="例如：Juice Shop 下单链路审计"
                  maxLength={200}
                />
              </label>
              <label className="wb-field">
                <span>任务描述</span>
                <textarea
                  required
                  rows={3}
                  value={description}
                  onChange={(event) => setDescription(event.target.value)}
                  placeholder="写清授权背景、目标系统与重点怀疑的链路"
                  maxLength={4000}
                />
              </label>
            </section>

            <section className="wb-form-section">
              <h3>目标</h3>
              <p className="wb-form-hint">一行一个，Planner 会按目标拆解验证方向。</p>
              <label className="wb-field">
                <span>可验证目标</span>
                <textarea
                  required
                  rows={3}
                  value={goals}
                  onChange={(event) => setGoals(event.target.value)}
                  placeholder={"确认购物车接口的对象归属校验\n验证订单查询接口的越权面"}
                />
              </label>
            </section>

            <section className="wb-form-section">
              <h3>授权范围</h3>
              <p className="wb-form-hint">只填写明确授权的目标。工具调用会逐次校验该范围。</p>
              <div className="wb-scope-list">
                {scope.map((item, index) => (
                  <div className="wb-scope-row" key={index}>
                    <select
                      value={item.kind}
                      onChange={(event) => updateScope(index, { kind: event.target.value })}
                      aria-label="范围类型"
                    >
                      {KINDS.map((kind) => (
                        <option key={kind.value} value={kind.value}>{kind.label}</option>
                      ))}
                    </select>
                    <input
                      value={item.value}
                      onChange={(event) => updateScope(index, { value: event.target.value })}
                      placeholder={item.kind === "ip" ? "192.0.2.10" : item.kind === "service" ? "app.example.com:8443" : "app.example.com"}
                      aria-label="范围值"
                    />
                    <input
                      className="wb-scope-ports"
                      value={item.ports}
                      onChange={(event) => updateScope(index, { ports: event.target.value })}
                      placeholder="端口，如 443"
                      aria-label="端口"
                    />
                    <button
                      type="button"
                      className="wb-icon-btn"
                      onClick={() => setScope((prior) => prior.filter((_, at) => at !== index))}
                      disabled={scope.length === 1}
                      aria-label="删除这条范围"
                    >
                      <Trash2 size={14} />
                    </button>
                  </div>
                ))}
              </div>
              <button
                type="button"
                className="wb-btn sm ghost"
                onClick={() =>
                  setScope((prior) => [...prior, { effect: "allow", kind: "domain", value: "", ports: "" }])
                }
              >
                <Plus size={12} /> 添加范围
              </button>
            </section>

            <section className="wb-form-section">
              <h3>执行策略</h3>
              <div className="wb-form-grid">
                <label className="wb-field">
                  <span>策略模式</span>
                  <select value={policy} onChange={(event) => setPolicy(event.target.value)}>
                    {POLICIES.map((item) => (
                      <option key={item.value} value={item.value}>{item.label}</option>
                    ))}
                  </select>
                </label>
                <label className="wb-field">
                  <span>并发 Worker</span>
                  <input
                    type="number"
                    min={1}
                    max={8}
                    value={workerLimit}
                    onChange={(event) => setWorkerLimit(Number(event.target.value))}
                  />
                </label>
                <label className="wb-field">
                  <span>截止时间（可选）</span>
                  <input
                    type="datetime-local"
                    value={deadline}
                    onChange={(event) => setDeadline(event.target.value)}
                  />
                </label>
              </div>
              <label className="wb-field" style={{ marginTop: 10 }}>
                <span>禁止事项（可选）</span>
                <textarea
                  rows={2}
                  value={constraint}
                  onChange={(event) => setConstraint(event.target.value)}
                  placeholder="例如：不要尝试写入操作，不要触碰 /admin 路径"
                  maxLength={4000}
                />
              </label>
            </section>
          </form>
        </div>

        <footer className="wb-statusbar">
          <span className="wb-item">创建后进入工作台，可随时暂停</span>
          <span className="wb-spacer" />
          <span className="wb-item">范围与约束会写入审计</span>
        </footer>
      </div>
    </div>
  );
}
