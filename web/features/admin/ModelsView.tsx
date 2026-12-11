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
import { api } from "@/lib/api";
import { AppShell } from "@/components/layout/AppShell";
import { Badge, type BadgeTone } from "@/components/ui/Badge";
import { cn } from "@/components/ui/cn";
import { ConfirmDialog } from "@/components/ui/Modal";
import { Skeleton } from "@/components/ui/Skeleton";
import { useToast } from "@/components/ui/Toast";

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

type Prompt = {
  role: string;
  version: number;
  body: string;
  content_hash: string;
  default_version?: number;
  default_body?: string;
  default_hash?: string;
  drifted?: boolean;
};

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

const HEALTH: Record<string, { label: string; tone: BadgeTone }> = {
  healthy: { label: "可用", tone: "success" },
  degraded: { label: "降级", tone: "warn" },
  open_circuit: { label: "熔断冷却", tone: "danger" },
  half_open: { label: "恢复探测", tone: "warn" },
  disabled: { label: "已禁用", tone: "neutral" },
};

const ROLES: Record<string, string> = {
  decomposer: "目标拆解 (Decomposer)",
  planner: "规划器 (Planner)",
  worker: "执行者 (Worker)",
  counter_planner: "反向规划 (Counter Planner)",
  business_logic: "业务逻辑 (Business Logic)",
};

type Tab = "profiles" | "chain" | "prompts";

export default function ModelsView() {
  const [profiles, setProfiles] = useState<Profile[]>([]);
  const [chain, setChain] = useState<string[]>([]);
  const [loading, setLoading] = useState(true);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [items, route] = await Promise.all([
        api<Profile[]>("/llm-profiles"),
        api<{ profiles: string[] }>("/llm-default-chain"),
      ]);
      setProfiles(items);
      setChain(route.profiles);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <AppShell
      active="models"
      title="模型与 Agent"
      subtitle={`${profiles.length} PROFILES`}
      icon={<Sparkles size={16} />}
      headerActions={
        <div className="flex items-center gap-2">
          <Badge tone={chain.length > 0 ? "success" : "warn"} dot>
            {chain.length > 0 ? `默认链 ${chain.length} 档` : "未配置默认链"}
          </Badge>
          <button
            type="button"
            onClick={() => void load()}
            title="刷新"
            className="flex h-7.5 w-7.5 items-center justify-center rounded-lg border border-[var(--tf-border)] text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
          >
            <RefreshCw size={13} />
          </button>
        </div>
      }
      footerLeft={
        <>
          <span className="tf-mono tabular-nums">{profiles.length} 个模型 Profile</span>
          <span className="h-3 w-px bg-[var(--tf-border)]" />
          <span className="tf-mono tabular-nums">{chain.length} 档默认主备链</span>
        </>
      }
      footerRight={<span>API Key 加密存储，页面仅展示尾号</span>}
    >
      {({ isAdmin }) => (
        <ModelsInner
          isAdmin={isAdmin}
          profiles={profiles}
          chain={chain}
          setChain={setChain}
          loading={loading}
          onReload={load}
        />
      )}
    </AppShell>
  );
}

function ModelsInner({
  isAdmin,
  profiles,
  chain,
  setChain,
  loading,
  onReload,
}: {
  isAdmin: boolean;
  profiles: Profile[];
  chain: string[];
  setChain: (next: string[]) => void;
  loading: boolean;
  onReload: () => Promise<void>;
}) {
  const toast = useToast();
  const [tab, setTab] = useState<Tab>("profiles");
  const [editing, setEditing] = useState<string | null>(null);
  const [form, setForm] = useState<Form>({ ...EMPTY });
  const [showForm, setShowForm] = useState(false);
  const [role, setRole] = useState("planner");
  const [prompt, setPrompt] = useState<Prompt | null>(null);
  const [promptBody, setPromptBody] = useState("");
  const [probe, setProbe] = useState<Record<string, string>>({});
  const [probing, setProbing] = useState("");
  const [busy, setBusy] = useState(false);
  const [deleteTarget, setDeleteTarget] = useState<Profile | null>(null);
  const [chainPick, setChainPick] = useState("");

  useEffect(() => {
    if (!isAdmin || tab !== "prompts") return;
    api<Prompt>(`/agent-prompts/${role}`)
      .then((item) => {
        setPrompt(item);
        setPromptBody(item.body);
      })
      .catch((cause: Error) => toast.error("读取提示模板失败", cause.message));
  }, [role, tab, isAdmin, toast]);

  function openEdit(item: Profile) {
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

  async function saveProfile() {
    if (!isAdmin || busy) return;
    if (!form.name.trim() || !form.model.trim() || !form.base_url.trim()) {
      toast.error("表单未完成", "请填写名称、模型 ID 和 Base URL");
      return;
    }
    if (!editing && !form.key.trim()) {
      toast.error("缺少 API Key", "新建配置必须填写 API Key");
      return;
    }
    setBusy(true);
    try {
      const { key, ...fields } = form;
      const payload = { ...fields, ...(key.trim() ? { credential: { secret_value: key.trim() } } : {}) };
      await api(editing ? `/llm-profiles/${editing}` : "/llm-profiles", {
        method: editing ? "PATCH" : "POST",
        body: JSON.stringify(payload),
      });
      toast.success(editing ? "模型配置已更新" : "模型配置已创建");
      setShowForm(false);
      setEditing(null);
      setForm({ ...EMPTY });
      await onReload();
    } catch (cause) {
      toast.error("保存失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  async function confirmDelete(item: Profile) {
    setBusy(true);
    try {
      await api<void>(`/llm-profiles/${item.id}`, { method: "DELETE" });
      toast.success(`已删除「${item.name}」`);
      setDeleteTarget(null);
      await onReload();
    } catch (cause) {
      toast.error("删除失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  async function probeProfile(item: Profile) {
    setProbing(item.id);
    try {
      const result = await api<ProbeResult>(`/llm-profiles/${item.id}/test`, { method: "POST" });
      setProbe((prior) => ({
        ...prior,
        [item.id]: result.ok ? `连接正常 · ${result.latency_ms}ms` : `失败 · ${result.error_class || "unknown"}`,
      }));
      await onReload();
      if (result.ok) toast.success(`${item.name} 探测成功`, `延迟 ${result.latency_ms}ms`);
      else toast.error(`${item.name} 探测失败`, result.message);
    } catch (cause) {
      toast.error("连接测试失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setProbing("");
    }
  }

  async function saveChain() {
    setBusy(true);
    try {
      await api("/llm-default-chain", { method: "PUT", body: JSON.stringify({ profiles: chain }) });
      toast.success("默认主备链已保存");
    } catch (cause) {
      toast.error("保存主备链失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  function moveChain(index: number, delta: number) {
    const target = index + delta;
    if (target < 0 || target >= chain.length) return;
    const next = [...chain];
    [next[index], next[target]] = [next[target], next[index]];
    setChain(next);
  }

  async function applyDefaultPrompt() {
    if (!isAdmin || busy) return;
    setBusy(true);
    try {
      const saved = await api<Prompt>(`/agent-prompts/${role}:apply-default`, { method: "POST" });
      setPrompt(saved);
      setPromptBody(saved.body);
      toast.success(`已应用上游默认 v${saved.default_version ?? ""} 为新版本 v${saved.version}`);
    } catch (cause) {
      toast.error("应用默认提示词失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  async function savePrompt() {
    if (!promptBody.trim() || busy) return;
    setBusy(true);
    try {
      const saved = await api<Prompt>(`/agent-prompts/${role}`, {
        method: "PUT",
        body: JSON.stringify({ body: promptBody }),
      });
      setPrompt(saved);
      toast.success(`已保存至 v${saved.version}`);
    } catch (cause) {
      toast.error("保存模板失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  const inputClass =
    "h-9 w-full rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12.5px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent)]";

  return (
    <div className="mx-auto max-w-[1000px] space-y-5 p-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="inline-flex items-center gap-1 rounded-xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-1">
          {[
            { key: "profiles" as Tab, label: "模型 Profile" },
            { key: "chain" as Tab, label: "默认主备链" },
            ...(isAdmin ? [{ key: "prompts" as Tab, label: "角色提示模板" }] : []),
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

        {tab === "profiles" && isAdmin && !showForm && (
          <button
            type="button"
            onClick={() => {
              setEditing(null);
              setForm({ ...EMPTY });
              setShowForm(true);
            }}
            className="inline-flex h-8.5 items-center gap-1.5 rounded-xl bg-[var(--tf-accent)] px-3.5 text-[12.5px] font-medium text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)]"
          >
            <Plus size={14} /> 添加模型
          </button>
        )}
      </div>

      {loading ? (
        <div className="space-y-3">
          <Skeleton className="h-28 w-full" />
          <Skeleton className="h-28 w-full" />
        </div>
      ) : tab === "profiles" && !showForm ? (
        profiles.length === 0 ? (
          <div className="flex flex-col items-center justify-center rounded-2xl border border-dashed border-[var(--tf-border)] py-16 text-center">
            <KeyRound size={24} className="mb-2.5 text-[var(--tf-text-muted)] opacity-50" />
            <p className="text-[13.5px] font-medium text-[var(--tf-text)]">尚未配置模型 Profile</p>
            <p className="mt-1 text-[12px] text-[var(--tf-text-muted)]">
              至少添加一个可用模型并加入默认主备链后，任务才能启动。
            </p>
          </div>
        ) : (
          <div className="space-y-3">
            {profiles.map((item) => {
              const health = HEALTH[item.health_state] ?? { label: item.health_state, tone: "neutral" as BadgeTone };
              return (
                <div
                  key={item.id}
                  className="rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5 shadow-[var(--tf-highlight)]"
                >
                  <div className="flex flex-wrap items-center gap-2.5">
                    <span className="text-[14.5px] font-semibold text-[var(--tf-text)]">{item.name}</span>
                    <Badge tone={health.tone} dot>{health.label}</Badge>
                    <Badge tone="neutral">P{item.priority}</Badge>
                    {!item.enabled && <Badge tone="neutral">已停用</Badge>}
                    <span className="tf-mono ml-auto text-[11.5px] text-[var(--tf-text-muted)]">
                      Key 尾号 {item.credential_hint || "未设置"}
                    </span>
                  </div>

                  <div className="mt-2.5 flex flex-wrap items-center gap-x-4 gap-y-1 text-[12px] text-[var(--tf-text-secondary)]">
                    <span>{FORMATS[item.format] ?? item.format}</span>
                    <span className="tf-mono text-[var(--tf-text)]">{item.model}</span>
                    <span className="tf-mono text-[var(--tf-text-muted)]">{item.base_url}</span>
                  </div>

                  <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-1 text-[11.5px] text-[var(--tf-text-muted)] tabular-nums">
                    <span>上下文 {item.context_window}</span>
                    <span>最大输出 {item.max_output_tokens}</span>
                    <span>限流 {item.rate_per_second}/s · {item.rate_per_minute}/min</span>
                    {item.cooldown_until && (
                      <span className="text-[var(--tf-warn)]">
                        冷却至 {new Date(item.cooldown_until).toLocaleString("zh-CN")}
                      </span>
                    )}
                    {probe[item.id] && <span className="text-[var(--tf-accent)]">{probe[item.id]}</span>}
                  </div>

                  {isAdmin && (
                    <div className="mt-4 flex flex-wrap items-center gap-2 border-t border-[var(--tf-border)] pt-3.5">
                      <button
                        type="button"
                        disabled={probing === item.id}
                        onClick={() => void probeProfile(item)}
                        className="inline-flex h-7.5 items-center gap-1.5 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface-2)] px-3 text-[12px] font-medium text-[var(--tf-text)] hover:bg-[var(--tf-hover)] disabled:opacity-45"
                      >
                        {probing === item.id ? <Loader2 size={12} className="animate-spin" /> : <Check size={12} />}
                        {probing === item.id ? "探测中…" : "测试连接"}
                      </button>
                      <button
                        type="button"
                        onClick={() => openEdit(item)}
                        className="h-7.5 rounded-lg px-2.5 text-[12px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
                      >
                        编辑 / 换 Key
                      </button>
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() => setDeleteTarget(item)}
                        className="ml-auto inline-flex h-7.5 items-center gap-1 rounded-lg px-2.5 text-[12px] text-[var(--tf-text-muted)] hover:bg-[var(--tf-danger-soft)] hover:text-[var(--tf-danger)]"
                      >
                        <Trash2 size={12} /> 删除
                      </button>
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )
      ) : tab === "profiles" && showForm ? (
        <div className="max-w-[760px] space-y-4 rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-6 shadow-[var(--tf-highlight)]">
          <div className="flex items-center justify-between">
            <h2 className="text-[15px] font-semibold text-[var(--tf-text)]">
              {editing ? "编辑模型 Profile" : "添加模型 Profile"}
            </h2>
            <button
              type="button"
              onClick={() => {
                setShowForm(false);
                setEditing(null);
              }}
              className="text-[12px] text-[var(--tf-text-muted)] hover:text-[var(--tf-text)]"
            >
              取消
            </button>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <label className="space-y-1.5">
              <span className="text-[12px] text-[var(--tf-text-secondary)]">名称</span>
              <input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} placeholder="deepseek-chat" className={inputClass} />
            </label>
            <label className="space-y-1.5">
              <span className="text-[12px] text-[var(--tf-text-secondary)]">接口格式</span>
              <select value={form.format} onChange={(e) => setForm({ ...form, format: e.target.value })} className={inputClass}>
                {Object.entries(FORMATS).map(([v, label]) => (
                  <option key={v} value={v}>
                    {label}
                  </option>
                ))}
              </select>
            </label>
          </div>

          <label className="block space-y-1.5">
            <span className="text-[12px] text-[var(--tf-text-secondary)]">Base URL</span>
            <input value={form.base_url} onChange={(e) => setForm({ ...form, base_url: e.target.value })} className={inputClass} />
          </label>

          <div className="grid gap-3 sm:grid-cols-2">
            <label className="space-y-1.5">
              <span className="text-[12px] text-[var(--tf-text-secondary)]">模型 ID</span>
              <input value={form.model} onChange={(e) => setForm({ ...form, model: e.target.value })} className={inputClass} />
            </label>
            <label className="space-y-1.5">
              <span className="text-[12px] text-[var(--tf-text-secondary)]">API Key</span>
              <input
                type="password"
                autoComplete="new-password"
                value={form.key}
                onChange={(e) => setForm({ ...form, key: e.target.value })}
                placeholder={editing ? "留空则保留原 Key" : "sk-…"}
                className={inputClass}
              />
            </label>
          </div>

          <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
            <label className="space-y-1.5">
              <span className="text-[12px] text-[var(--tf-text-secondary)]">优先级</span>
              <input type="number" value={form.priority} onChange={(e) => setForm({ ...form, priority: Number(e.target.value) })} className={inputClass} />
            </label>
            <label className="space-y-1.5">
              <span className="text-[12px] text-[var(--tf-text-secondary)]">上下文窗口</span>
              <input type="number" min={1024} value={form.context_window} onChange={(e) => setForm({ ...form, context_window: Number(e.target.value) })} className={inputClass} />
            </label>
            <label className="space-y-1.5">
              <span className="text-[12px] text-[var(--tf-text-secondary)]">最大输出</span>
              <input type="number" min={1} value={form.max_output_tokens} onChange={(e) => setForm({ ...form, max_output_tokens: Number(e.target.value) })} className={inputClass} />
            </label>
            <label className="space-y-1.5">
              <span className="text-[12px] text-[var(--tf-text-secondary)]">速率 (秒/分)</span>
              <div className="flex gap-1.5">
                <input type="number" min={1} value={form.rate_per_second} onChange={(e) => setForm({ ...form, rate_per_second: Number(e.target.value) })} className={inputClass} />
                <input type="number" min={1} value={form.rate_per_minute} onChange={(e) => setForm({ ...form, rate_per_minute: Number(e.target.value) })} className={inputClass} />
              </div>
            </label>
          </div>

          <div className="flex items-center gap-5 text-[12.5px] text-[var(--tf-text-secondary)]">
            <label className="inline-flex items-center gap-2">
              <input type="checkbox" checked={form.enabled} onChange={(e) => setForm({ ...form, enabled: e.target.checked })} className="accent-[var(--tf-accent)]" />
              启用
            </label>
            <label className="inline-flex items-center gap-2">
              <input type="checkbox" checked={form.stream} onChange={(e) => setForm({ ...form, stream: e.target.checked })} className="accent-[var(--tf-accent)]" />
              流式响应
            </label>
          </div>

          <div className="pt-2">
            <button
              type="button"
              disabled={busy}
              onClick={() => void saveProfile()}
              className="inline-flex h-9 items-center gap-1.5 rounded-xl bg-[var(--tf-accent)] px-4 text-[13px] font-medium text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)] disabled:opacity-45"
            >
              <Save size={13} /> {busy ? "保存中…" : "保存配置"}
            </button>
          </div>
        </div>
      ) : tab === "chain" ? (
        <div className="space-y-4 rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-6 shadow-[var(--tf-highlight)]">
          <p className="text-[12.5px] text-[var(--tf-text-secondary)]">
            从上到下依次尝试；单档配额耗尽、认证或服务异常时自动故障转移到下一档。
          </p>

          {isAdmin && (
            <div className="flex flex-wrap items-center gap-2">
              <select
                value={chainPick}
                onChange={(e) => setChainPick(e.target.value)}
                className="h-8.5 min-w-[260px] rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12px] text-[var(--tf-text)]"
              >
                <option value="">选择模型加入主备链…</option>
                {profiles
                  .filter((p) => !chain.includes(p.id) && p.enabled)
                  .map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.name} · {p.model}
                    </option>
                  ))}
              </select>
              <button
                type="button"
                disabled={!chainPick}
                onClick={() => {
                  if (!chainPick) return;
                  setChain([...chain, chainPick]);
                  setChainPick("");
                }}
                className="inline-flex h-8.5 items-center gap-1 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-surface-2)] px-3 text-[12px] text-[var(--tf-text)] hover:bg-[var(--tf-hover)] disabled:opacity-40"
              >
                <Plus size={12} /> 加入
              </button>
            </div>
          )}

          {chain.length === 0 ? (
            <p className="py-8 text-center text-[12.5px] text-[var(--tf-text-muted)]">默认主备链为空</p>
          ) : (
            <ol className="divide-y divide-[var(--tf-border)] rounded-xl border border-[var(--tf-border)] bg-[var(--tf-canvas)]/50">
              {chain.map((id, idx) => {
                const item = profiles.find((p) => p.id === id);
                const health = item ? HEALTH[item.health_state] ?? { label: item.health_state, tone: "neutral" as BadgeTone } : null;
                return (
                  <li key={id} className="flex items-center gap-3 px-4 py-3">
                    <span className="tf-mono flex h-6 w-6 shrink-0 items-center justify-center rounded-full bg-[var(--tf-surface-2)] text-[11px] font-semibold text-[var(--tf-text-secondary)]">
                      {idx + 1}
                    </span>
                    <span className="text-[13px] font-medium text-[var(--tf-text)]">{item?.name ?? "已删除配置"}</span>
                    <span className="tf-mono text-[11.5px] text-[var(--tf-text-muted)]">{item?.model ?? id.slice(0, 8)}</span>
                    <span className="flex-1" />
                    {health && <Badge tone={health.tone}>{health.label}</Badge>}
                    {isAdmin && (
                      <div className="flex items-center gap-1">
                        <button type="button" disabled={idx === 0} onClick={() => moveChain(idx, -1)} className="rounded p-1 text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] disabled:opacity-30">
                          <ArrowUp size={13} />
                        </button>
                        <button type="button" disabled={idx === chain.length - 1} onClick={() => moveChain(idx, 1)} className="rounded p-1 text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] disabled:opacity-30">
                          <ArrowDown size={13} />
                        </button>
                        <button type="button" onClick={() => setChain(chain.filter((v) => v !== id))} className="rounded p-1 text-[var(--tf-text-muted)] hover:bg-[var(--tf-danger-soft)] hover:text-[var(--tf-danger)]">
                          <Trash2 size={13} />
                        </button>
                      </div>
                    )}
                  </li>
                );
              })}
            </ol>
          )}

          {isAdmin && (
            <button
              type="button"
              disabled={busy}
              onClick={() => void saveChain()}
              className="inline-flex h-9 items-center gap-1.5 rounded-xl bg-[var(--tf-accent)] px-4 text-[12.5px] font-medium text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)] disabled:opacity-45"
            >
              <Save size={13} /> 保存默认主备链
            </button>
          )}
        </div>
      ) : (
        <div className="space-y-4 rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-6 shadow-[var(--tf-highlight)]">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <select
              value={role}
              onChange={(e) => setRole(e.target.value)}
              className="h-8.5 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12.5px] text-[var(--tf-text)]"
            >
              {Object.entries(ROLES).map(([v, label]) => (
                <option key={v} value={v}>
                  {label}
                </option>
              ))}
            </select>
            <Badge tone="neutral">当前版本 v{prompt?.version ?? "…"}</Badge>
          </div>
          {prompt?.drifted && (
            <div className="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-[var(--tf-warn-border)] bg-[var(--tf-warn-soft)] px-3.5 py-2.5 text-[12px] text-[var(--tf-warn)]">
              <span>
                上游默认提示词已更新到 v{prompt.default_version}，当前正文已被定制（v{prompt.version}）——系统不会自动覆盖。应用默认会新建一个版本，历史版本仍可回滚。
              </span>
              <button
                type="button"
                disabled={busy}
                onClick={() => void applyDefaultPrompt()}
                className="shrink-0 rounded-lg border border-[var(--tf-warn-border)] bg-[var(--tf-surface)] px-2.5 py-1 text-[11.5px] font-medium text-[var(--tf-text)] hover:bg-[var(--tf-hover)] disabled:opacity-45"
              >
                应用上游默认
              </button>
            </div>
          )}
          <textarea
            rows={18}
            value={promptBody}
            onChange={(e) => setPromptBody(e.target.value)}
            className="tf-mono w-full resize-y rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] p-4 text-[12px] leading-relaxed text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent)]"
          />
          <button
            type="button"
            disabled={busy || !promptBody.trim()}
            onClick={() => void savePrompt()}
            className="inline-flex h-9 items-center gap-1.5 rounded-xl bg-[var(--tf-accent)] px-4 text-[12.5px] font-medium text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)] disabled:opacity-45"
          >
            <Save size={13} /> 保存为新版本
          </button>
        </div>
      )}

      <ConfirmDialog
        open={Boolean(deleteTarget)}
        title="删除模型配置？"
        description={
          deleteTarget
            ? `确认删除「${deleteTarget.name}」？若被主备链或历史运行引用将无法删除，建议改为停用。`
            : ""
        }
        confirmLabel="确认删除"
        tone="danger"
        busy={busy}
        onConfirm={() => {
          if (deleteTarget) void confirmDelete(deleteTarget);
        }}
        onClose={() => setDeleteTarget(null)}
      />
    </div>
  );
}
