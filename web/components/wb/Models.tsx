"use client";

import {
  ArrowDown,
  ArrowUp,
  Check,
  KeyRound,
  Loader2,
  Plus,
  RefreshCw,
  Save,
  Sparkles,
  Trash2,
} from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { api, redirectToLogin } from "../../lib/api";
import Rail from "./Rail";
import type { ApiUser } from "./types";

type ProbeResult = { ok: boolean; status_code?: number; latency_ms: number; error_class?: string; message: string };

type Profile = {
  id: string;
  name: string;
  format: string;
  base_url: string;
  model: string;
  credential_ref: string | null;
  credential_hint: string | null;
  priority: number;
  enabled: boolean;
  stream: boolean;
  context_window: number;
  max_output_tokens: number;
  rate_per_second: number;
  rate_per_minute: number;
  health_state: string;
  circuit_state: string;
  cooldown_until: string | null;
};

type Prompt = { role: string; version: number; body: string; content_hash: string };

type Form = {
  name: string;
  format: string;
  base_url: string;
  model: string;
  key: string;
  priority: number;
  context_window: number;
  max_output_tokens: number;
  rate_per_second: number;
  rate_per_minute: number;
  stream: boolean;
  enabled: boolean;
};

const EMPTY: Form = {
  name: "",
  format: "openai-chat",
  base_url: "https://api.deepseek.com",
  model: "",
  key: "",
  priority: 10,
  context_window: 128000,
  max_output_tokens: 8192,
  rate_per_second: 2,
  rate_per_minute: 60,
  stream: true,
  enabled: true,
};

const FORMATS: Record<string, string> = {
  "openai-chat": "OpenAI Chat",
  "openai-responses": "OpenAI Responses",
  anthropic: "Anthropic Messages",
};

const HEALTH: Record<string, { label: string; tone: string }> = {
  healthy: { label: "可用", tone: "run" },
  degraded: { label: "降级", tone: "warn" },
  open_circuit: { label: "熔断冷却", tone: "high" },
  half_open: { label: "恢复探测", tone: "warn" },
  disabled: { label: "已禁用", tone: "ghost" },
};

const ROLES: Record<string, string> = {
  decomposer: "目标拆解",
  planner: "规划器",
  worker: "执行者",
  counter_planner: "反向规划",
  business_logic: "业务逻辑",
};

type Tab = "profiles" | "chain" | "prompts";

export default function Models() {
  const [me, setMe] = useState<ApiUser | null>(null);
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [tab, setTab] = useState<Tab>("profiles");
  const [profiles, setProfiles] = useState<Profile[]>([]);
  const [chain, setChain] = useState<string[]>([]);
  const [editing, setEditing] = useState<string | null>(null);
  const [form, setForm] = useState<Form>({ ...EMPTY });
  const [showForm, setShowForm] = useState(false);
  const [role, setRole] = useState("planner");
  const [prompt, setPrompt] = useState<Prompt | null>(null);
  const [promptBody, setPromptBody] = useState("");
  const [probe, setProbe] = useState<Record<string, string>>({});
  const [probing, setProbing] = useState("");
  const [busy, setBusy] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const isAdmin = me?.role === "admin";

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
    setLoading(true);
    try {
      const [items, route] = await Promise.all([
        api<Profile[]>("/llm-profiles"),
        api<{ profiles: string[] }>("/llm-default-chain"),
      ]);
      setProfiles(items);
      setChain(route.profiles);
      setError("");
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "读取模型配置失败";
      setError(message);
      if ((cause as Error & { status?: number }).status === 401) redirectToLogin();
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    if (!isAdmin || tab !== "prompts") return;
    api<Prompt>(`/agent-prompts/${role}`)
      .then((item) => {
        setPrompt(item);
        setPromptBody(item.body);
      })
      .catch((cause: Error) => setError(cause.message || "读取提示模板失败"));
  }, [role, tab, isAdmin]);

  function edit(item: Profile) {
    setEditing(item.id);
    setShowForm(true);
    setForm({
      name: item.name,
      format: item.format,
      base_url: item.base_url,
      model: item.model,
      key: "",
      priority: item.priority,
      context_window: item.context_window,
      max_output_tokens: item.max_output_tokens,
      rate_per_second: item.rate_per_second,
      rate_per_minute: item.rate_per_minute,
      stream: item.stream,
      enabled: item.enabled,
    });
  }

  async function save() {
    if (!isAdmin || busy) return;
    if (!form.name.trim() || !form.model.trim() || !form.base_url.trim()) {
      setError("请填写名称、模型和 Base URL");
      return;
    }
    if (!editing && !form.key.trim()) {
      setError("新建配置必须填写 API Key");
      return;
    }
    setBusy(true);
    setError("");
    try {
      const { key, ...fields } = form;
      const payload = { ...fields, ...(key.trim() ? { credential: { secret_value: key.trim() } } : {}) };
      await api(editing ? `/llm-profiles/${editing}` : "/llm-profiles", {
        method: editing ? "PATCH" : "POST",
        body: JSON.stringify(payload),
      });
      setNotice(editing ? "配置已更新" : "配置已创建；密钥不会回显");
      setShowForm(false);
      setEditing(null);
      setForm({ ...EMPTY });
      await load();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "保存失败");
    } finally {
      setBusy(false);
    }
  }

  async function remove(item: Profile) {
    if (!window.confirm(`删除模型配置「${item.name}」？被主备链或历史运行引用的配置无法删除，可先停用。`)) return;
    setBusy(true);
    try {
      await api<void>(`/llm-profiles/${item.id}`, { method: "DELETE" });
      await load();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "删除失败");
    } finally {
      setBusy(false);
    }
  }

  async function probeProfile(item: Profile) {
    setProbing(item.id);
    setError("");
    try {
      const result = await api<ProbeResult>(`/llm-profiles/${item.id}/test`, { method: "POST" });
      setProbe((prior) => ({
        ...prior,
        [item.id]: result.ok ? `连接正常 · ${result.latency_ms}ms` : `失败 · ${result.error_class || "unknown"}`,
      }));
      await load();
      setNotice(result.ok ? `${item.name} 连接正常（${result.latency_ms}ms）` : `${item.name} 测试失败：${result.message}`);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "连接测试失败");
    } finally {
      setProbing("");
    }
  }

  async function saveChain() {
    setBusy(true);
    try {
      await api("/llm-default-chain", { method: "PUT", body: JSON.stringify({ profiles: chain }) });
      setNotice("默认主备链已保存");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "保存主备链失败");
    } finally {
      setBusy(false);
    }
  }

  function move(index: number, by: number) {
    const next = [...chain];
    const target = index + by;
    if (target < 0 || target >= next.length) return;
    [next[index], next[target]] = [next[target], next[index]];
    setChain(next);
  }

  async function savePrompt() {
    if (!promptBody.trim() || busy) return;
    setBusy(true);
    try {
      const item = await api<Prompt>(`/agent-prompts/${role}`, {
        method: "PUT",
        body: JSON.stringify({ body: promptBody }),
      });
      setPrompt(item);
      setNotice(`${ROLES[role]}模板已更新到 v${item.version}`);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "保存模板失败");
    } finally {
      setBusy(false);
    }
  }

  function toggleTheme() {
    setTheme((prior) => {
      const next = prior === "dark" ? "light" : "dark";
      localStorage.setItem("wb-theme", next);
      return next;
    });
  }

  return (
    <div className="wb-root" data-theme={theme}>
      <Rail active="models" isAdmin={isAdmin} theme={theme} onToggleTheme={toggleTheme} />

      <div className="wb-main">
        <header className="wb-taskbar">
          <span className="wb-icon-btn" aria-hidden="true">
            <Sparkles size={17} strokeWidth={1.75} />
          </span>
          <div className="wb-task-title">
            <h1>模型与 Agent</h1>
            <span className="wb-task-id">{profiles.length} 个 Profile</span>
          </div>
          <span className={`wb-badge ${chain.length > 0 ? "run" : "warn"}`}>
            {chain.length > 0 ? `默认链 ${chain.length} 档` : "未配置默认链"}
          </span>
          <div className="wb-taskbar-spacer" />
          <button className="wb-icon-btn" onClick={() => void load()} aria-label="刷新" title="刷新">
            <RefreshCw size={15} strokeWidth={1.75} />
          </button>
        </header>

        {error && <div className="wb-error" role="alert">{error}</div>}
        {notice && <div className="wb-notice" role="status">{notice}</div>}

        <div className="wb-tabs" role="tablist">
          {[
            { key: "profiles" as Tab, label: "模型 Profile" },
            { key: "chain" as Tab, label: "默认主备链" },
            ...(isAdmin ? [{ key: "prompts" as Tab, label: "提示模板" }] : []),
          ].map((item) => (
            <button
              key={item.key}
              className={`wb-tab${tab === item.key ? " is-active" : ""}`}
              onClick={() => setTab(item.key)}
              role="tab"
              aria-selected={tab === item.key}
            >
              {item.label}
            </button>
          ))}
          <span className="wb-spacer" />
          {tab === "profiles" && isAdmin && (
            <button
              className="wb-btn primary sm"
              onClick={() => {
                setEditing(null);
                setForm({ ...EMPTY });
                setShowForm(true);
              }}
            >
              <Plus size={12} /> 添加模型
            </button>
          )}
        </div>

        <div className="wb-tab-scroll">
          <div className="wb-tab-inner">
            {loading && <p className="wb-empty"><Loader2 size={15} className="wb-spin" /> 正在加载…</p>}

            {!loading && tab === "profiles" && !showForm && (
              <>
                {profiles.length === 0 && (
                  <div className="wb-empty" style={{ padding: "56px 16px" }}>
                    <KeyRound size={24} style={{ margin: "0 auto 10px", opacity: 0.4 }} />
                    <strong>还没有模型配置</strong>
                    添加一个 Profile 后，任务才能调用模型。
                  </div>
                )}
                <div className="wb-model-list">
                  {profiles.map((item) => {
                    const health = HEALTH[item.health_state] ?? { label: item.health_state, tone: "ghost" };
                    return (
                      <div className="wb-model-card" key={item.id}>
                        <div className="wb-model-head">
                          <span className="wb-model-name">{item.name}</span>
                          <span className={`wb-badge ${health.tone}`}>{health.label}</span>
                          <span className="wb-tag">P{item.priority}</span>
                          {!item.enabled && <span className="wb-tag">已停用</span>}
                          <span className="wb-spacer" />
                          <span className="wb-cell-dim">Key 尾号 {item.credential_hint || "未设置"}</span>
                        </div>
                        <div className="wb-model-meta">
                          <span>{FORMATS[item.format] ?? item.format}</span>
                          <span className="wb-mono">{item.model}</span>
                          <span className="wb-mono">{item.base_url}</span>
                        </div>
                        <div className="wb-model-meta">
                          <span>上下文 {item.context_window}</span>
                          <span>输出上限 {item.max_output_tokens}</span>
                          <span>{item.rate_per_second}/s · {item.rate_per_minute}/min</span>
                          {item.cooldown_until && <span className="wb-warn-text">冷却至 {new Date(item.cooldown_until).toLocaleString("zh-CN")}</span>}
                          {probe[item.id] && <span>{probe[item.id]}</span>}
                        </div>
                        {isAdmin && (
                          <div className="wb-tool-actions">
                            <button className="wb-btn sm" disabled={probing === item.id} onClick={() => void probeProfile(item)}>
                              {probing === item.id ? <Loader2 size={12} className="wb-spin" /> : <Check size={12} />}
                              {probing === item.id ? "测试中…" : "测试连接"}
                            </button>
                            <button className="wb-btn sm ghost" onClick={() => edit(item)}>编辑 / 换 Key</button>
                            <button className="wb-btn sm ghost" disabled={busy} onClick={() => void remove(item)}>
                              <Trash2 size={12} /> 删除
                            </button>
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
              </>
            )}

            {!loading && tab === "profiles" && showForm && (
              <div className="wb-model-form">
                <div className="wb-form-head">
                  <h2>{editing ? "编辑模型配置" : "添加模型配置"}</h2>
                  <button className="wb-btn sm ghost" onClick={() => { setShowForm(false); setEditing(null); }}>
                    取消
                  </button>
                </div>
                <p className="wb-form-hint">
                  {editing ? "留空 Key 会保留原凭据；更换服务主机需要重新填写 Key。" : "Key 加密保存在服务端，页面只显示尾号。"}
                </p>

                <div className="wb-form-grid">
                  <label className="wb-field">
                    <span>名称</span>
                    <input value={form.name} onChange={(event) => setForm({ ...form, name: event.target.value })} placeholder="deepseek-flash" maxLength={120} />
                  </label>
                  <label className="wb-field">
                    <span>接口格式</span>
                    <select value={form.format} onChange={(event) => setForm({ ...form, format: event.target.value })}>
                      {Object.entries(FORMATS).map(([value, label]) => (
                        <option key={value} value={value}>{label}</option>
                      ))}
                    </select>
                  </label>
                </div>

                <label className="wb-field">
                  <span>Base URL</span>
                  <input value={form.base_url} onChange={(event) => setForm({ ...form, base_url: event.target.value })} placeholder="https://api.deepseek.com" />
                </label>

                <div className="wb-form-grid">
                  <label className="wb-field">
                    <span>模型 ID</span>
                    <input value={form.model} onChange={(event) => setForm({ ...form, model: event.target.value })} placeholder="deepseek-flash" />
                  </label>
                  <label className="wb-field">
                    <span>API Key</span>
                    <input
                      type="password"
                      autoComplete="new-password"
                      value={form.key}
                      onChange={(event) => setForm({ ...form, key: event.target.value })}
                      placeholder={editing ? "留空则保留" : "sk-…"}
                    />
                  </label>
                </div>

                <div className="wb-form-grid wb-form-grid-4">
                  <label className="wb-field">
                    <span>优先级</span>
                    <input type="number" value={form.priority} onChange={(event) => setForm({ ...form, priority: Number(event.target.value) })} />
                  </label>
                  <label className="wb-field">
                    <span>上下文窗口</span>
                    <input type="number" min={1024} value={form.context_window} onChange={(event) => setForm({ ...form, context_window: Number(event.target.value) })} />
                  </label>
                  <label className="wb-field">
                    <span>最大输出</span>
                    <input type="number" min={1} value={form.max_output_tokens} onChange={(event) => setForm({ ...form, max_output_tokens: Number(event.target.value) })} />
                  </label>
                  <label className="wb-field">
                    <span>每秒 / 每分钟</span>
                    <div className="wb-rate-row">
                      <input type="number" min={1} value={form.rate_per_second} onChange={(event) => setForm({ ...form, rate_per_second: Number(event.target.value) })} />
                      <input type="number" min={1} value={form.rate_per_minute} onChange={(event) => setForm({ ...form, rate_per_minute: Number(event.target.value) })} />
                    </div>
                  </label>
                </div>

                <div className="wb-model-checks">
                  <label><input type="checkbox" checked={form.enabled} onChange={(event) => setForm({ ...form, enabled: event.target.checked })} /> 启用</label>
                  <label><input type="checkbox" checked={form.stream} onChange={(event) => setForm({ ...form, stream: event.target.checked })} /> 流式响应</label>
                </div>

                <div className="wb-tool-actions">
                  <button className="wb-btn primary" disabled={busy} onClick={() => void save()}>
                    <Save size={13} /> {busy ? "保存中…" : "保存配置"}
                  </button>
                </div>
              </div>
            )}

            {!loading && tab === "chain" && (
              <>
                <p className="wb-form-hint" style={{ marginBottom: 14 }}>
                  从上到下依次尝试；配额、认证或服务故障会自动切到下一档。新任务按这个顺序选模型。
                </p>
                {isAdmin && (
                  <div className="wb-chain-add">
                    <select id="chain-add" defaultValue="" aria-label="选择要加入主备链的配置">
                      <option value="">选择模型配置</option>
                      {profiles.filter((item) => !chain.includes(item.id) && item.enabled).map((item) => (
                        <option key={item.id} value={item.id}>{item.name} · {item.model}</option>
                      ))}
                    </select>
                    <button
                      className="wb-btn sm"
                      onClick={() => {
                        const node = document.getElementById("chain-add") as HTMLSelectElement | null;
                        if (node?.value) {
                          setChain([...chain, node.value]);
                          node.value = "";
                        }
                      }}
                    >
                      <Plus size={12} /> 加入
                    </button>
                  </div>
                )}
                {chain.length === 0 ? (
                  <p className="wb-empty">默认链为空。添加至少一个启用的配置后保存。</p>
                ) : (
                  <ol className="wb-chain-list">
                    {chain.map((id, index) => {
                      const item = profiles.find((profile) => profile.id === id);
                      return (
                        <li key={id} className="wb-chain-item">
                          <span className="wb-chain-order">{index + 1}</span>
                          <span className="wb-chain-name">{item?.name ?? "已删除的配置"}</span>
                          <span className="wb-cell-dim">{item?.model ?? id.slice(0, 8)}</span>
                          <span className="wb-spacer" />
                          {item && <span className={`wb-badge ${(HEALTH[item.health_state] ?? { tone: "ghost" }).tone}`}>{(HEALTH[item.health_state] ?? { label: item.health_state }).label}</span>}
                          {isAdmin && (
                            <span className="wb-chain-actions">
                              <button className="wb-icon-btn" disabled={index === 0} onClick={() => move(index, -1)} aria-label="上移"><ArrowUp size={13} /></button>
                              <button className="wb-icon-btn" disabled={index === chain.length - 1} onClick={() => move(index, 1)} aria-label="下移"><ArrowDown size={13} /></button>
                              <button className="wb-icon-btn" onClick={() => setChain(chain.filter((value) => value !== id))} aria-label="移除"><Trash2 size={13} /></button>
                            </span>
                          )}
                        </li>
                      );
                    })}
                  </ol>
                )}
                {isAdmin && (
                  <div className="wb-tool-actions" style={{ marginTop: 16 }}>
                    <button className="wb-btn primary" disabled={busy} onClick={() => void saveChain()}>
                      <Save size={13} /> 保存主备链
                    </button>
                  </div>
                )}
              </>
            )}

            {!loading && tab === "prompts" && isAdmin && (
              <>
                <p className="wb-form-hint" style={{ marginBottom: 14 }}>
                  编辑角色正文。范围、工具写回与证据要求由系统附加，不可删除；每次运行记录版本和内容哈希。
                </p>
                <label className="wb-field" style={{ marginBottom: 12, maxWidth: 240 }}>
                  <span>角色</span>
                  <select value={role} onChange={(event) => setRole(event.target.value)}>
                    {Object.entries(ROLES).map(([value, label]) => (
                      <option key={value} value={value}>{label}</option>
                    ))}
                  </select>
                </label>
                <textarea
                  className="wb-prompt-area"
                  rows={18}
                  value={promptBody}
                  onChange={(event) => setPromptBody(event.target.value)}
                  aria-label="提示模板正文"
                />
                <div className="wb-tool-actions" style={{ marginTop: 12 }}>
                  <button className="wb-btn primary" disabled={busy || !promptBody.trim()} onClick={() => void savePrompt()}>
                    <Save size={13} /> 保存新版本
                  </button>
                  <span className="wb-impact">当前 v{prompt?.version ?? "…"}</span>
                </div>
              </>
            )}
          </div>
        </div>

        <footer className="wb-statusbar">
          <span className="wb-item"><span className="wb-mono">{profiles.length}</span> 个 Profile</span>
          <span className="wb-sep" />
          <span className="wb-item"><span className="wb-mono">{chain.length}</span> 档默认链</span>
          <span className="wb-spacer" />
          <span className="wb-item">密钥只显示尾号</span>
        </footer>
      </div>
    </div>
  );
}
