"use client";

import { Check, KeyRound, Loader2, Plus, Save, Search, Trash2, UploadCloud } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { api } from "../../lib/api";
import type { AgentRunDetail, Detail, HTTPIdentity, ScopeEntry, WorkerTrace } from "./types";

type FactRevision = {
  id: string;
  fact_id: string;
  evidence_id: string;
  reason: string;
  affected_ids: string[];
  created_at: string;
};

type Experience = {
  id: string;
  revision: number;
  title: string;
  tags: string[];
  state: string;
  helpful: number;
  contradicted: number;
  source_task_id: string;
  updated_at: string;
};

const expTone: Record<string, string> = {
  candidate: "ghost",
  ready: "run",
  needs_review: "warn",
  disabled: "high",
};
const expName: Record<string, string> = {
  candidate: "候选",
  ready: "可用",
  needs_review: "待复核",
  disabled: "已停用",
};

type Scenario = {
  id: string;
  scenario_key: string;
  title: string;
  hypothesis: string;
  invariant: string;
  actors: string[];
  steps: string[];
  basis_fact_ids: string[];
  state: string;
  review: string;
  updated_at: string;
};

const scenarioTone: Record<string, string> = {
  hypothesis: "ghost",
  needs_evidence: "warn",
  supported: "run",
  refuted: "high",
};
const scenarioName: Record<string, string> = {
  hypothesis: "假设",
  needs_evidence: "待补证",
  supported: "已支持",
  refuted: "已否定",
};

type StrategyReview = {
  id: string;
  phase: string;
  body: {
    summary?: string;
    hypotheses?: string[];
    refutation_signals?: string[];
    revisit_conditions?: string[];
  };
  created_at: string;
};

type Capability = {
  id: string;
  kind: string;
  scope_url: string;
  principal?: string;
  description?: string;
  revision: number;
  state: string;
  followup_intent_id?: string;
  created_at: string;
};

type Profile = { id: string; name: string; model: string; enabled: boolean };
type Snapshot = { id: string; label: string; file_count: number; archive_sha256: string; created_at: string };
type ProxyToken = { token: string; expires_at: string };
type AgentRole = "decomposer" | "planner" | "worker";

type Draft = { effect: "allow" | "deny"; kind: string; value: string; ports: string };

const KINDS = [
  { value: "domain", label: "域名" },
  { value: "ip", label: "IP" },
  { value: "cidr", label: "CIDR" },
  { value: "url_prefix", label: "URL 前缀" },
  { value: "service", label: "host:port" },
];

function csrfToken(): string {
  return document.cookie.split("; ").find((part) => part.startsWith("tianfa_csrf="))?.split("=")[1] ?? "";
}

function toDraft(entry: ScopeEntry): Draft {
  return {
    effect: entry.effect,
    kind: entry.kind,
    value: entry.value,
    ports: (entry.ports ?? []).join(","),
  };
}

export default function SettingsTab({
  taskId,
  detail,
  onRefresh,
}: {
  taskId: string;
  detail: Detail | null;
  onRefresh: () => void;
}) {
  const [title, setTitle] = useState("");
  const [description, setDescription] = useState("");
  const [scope, setScope] = useState<Draft[]>([]);
  const [constraint, setConstraint] = useState("");
  const [constraintEffect, setConstraintEffect] = useState("deny");
  const [profiles, setProfiles] = useState<Profile[]>([]);
  const [chain, setChain] = useState<string[]>([]);
  const [agentRole, setAgentRole] = useState<AgentRole>("decomposer");
  const [agentRoutes, setAgentRoutes] = useState<Record<AgentRole, string[]>>({ decomposer: [], planner: [], worker: [] });
  const [snapshots, setSnapshots] = useState<Snapshot[]>([]);
  const [capabilities, setCapabilities] = useState<Capability[]>([]);
  const [reviews, setReviews] = useState<StrategyReview[]>([]);
  const [scenarios, setScenarios] = useState<Scenario[]>([]);
  const [experiences, setExperiences] = useState<Experience[]>([]);
  const [revisions, setRevisions] = useState<FactRevision[]>([]);
  const [snapLabel, setSnapLabel] = useState("");
  const [proxy, setProxy] = useState<ProxyToken | null>(null);
  const [identities, setIdentities] = useState<HTTPIdentity[]>([]);
  const [identityName, setIdentityName] = useState("");
  const [identityOrigin, setIdentityOrigin] = useState("");
  const [identityKind, setIdentityKind] = useState("cookie");
  const [identityValue, setIdentityValue] = useState("");
  const [identityCSRF, setIdentityCSRF] = useState("");
  const [traceQuery, setTraceQuery] = useState("");
  const [traces, setTraces] = useState<WorkerTrace[]>([]);
  const [traceBusy, setTraceBusy] = useState(false);
  const [searched, setSearched] = useState(false);
  const [runDetail, setRunDetail] = useState<AgentRunDetail | null>(null);
  const [busy, setBusy] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  useEffect(() => {
    if (!detail) return;
    setTitle(detail.task.title);
    setDescription(detail.task.description);
    setScope(detail.scope.map(toDraft));
  }, [detail]);

  const loadSide = useCallback(async () => {
    try {
      const [nextProfiles, nextChain, nextSnapshots, nextCapabilities, nextReviews, nextScenarios, nextExperiences, nextRevisions, nextIdentities, decomposer, planner, worker] = await Promise.all([
        api<Profile[]>("/llm-profiles").catch(() => [] as Profile[]),
        api<{ profiles: string[] }>(`/tasks/${taskId}/llm-chain`).catch(() => ({ profiles: [] })),
        api<Snapshot[]>(`/tasks/${taskId}/source-snapshots`).catch(() => [] as Snapshot[]),
        api<Capability[]>(`/tasks/${taskId}/capabilities`).catch(() => [] as Capability[]),
        api<StrategyReview[]>(`/tasks/${taskId}/strategy-reviews`).catch(() => [] as StrategyReview[]),
        api<Scenario[]>(`/tasks/${taskId}/scenarios`).catch(() => [] as Scenario[]),
        api<Experience[]>("/experiences").catch(() => [] as Experience[]),
        api<FactRevision[]>(`/tasks/${taskId}/fact-revisions`).catch(() => [] as FactRevision[]),
        api<HTTPIdentity[]>(`/tasks/${taskId}/http-identities`).catch(() => [] as HTTPIdentity[]),
        api<{ profiles: string[] }>(`/tasks/${taskId}/agent-routes/decomposer`).catch(() => ({ profiles: [] })),
        api<{ profiles: string[] }>(`/tasks/${taskId}/agent-routes/planner`).catch(() => ({ profiles: [] })),
        api<{ profiles: string[] }>(`/tasks/${taskId}/agent-routes/worker`).catch(() => ({ profiles: [] })),
      ]);
      setProfiles(nextProfiles);
      setChain(nextChain.profiles);
      setSnapshots(nextSnapshots);
      setCapabilities(nextCapabilities);
      setReviews(nextReviews);
      setScenarios(nextScenarios);
      setExperiences(nextExperiences);
      setRevisions(nextRevisions);
      setIdentities(nextIdentities);
      setAgentRoutes({
        decomposer: decomposer.profiles,
        planner: planner.profiles,
        worker: worker.profiles,
      });
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "加载配置失败");
    }
  }, [taskId]);

  useEffect(() => {
    void loadSide();
  }, [loadSide]);

  async function run(key: string, action: () => Promise<unknown>, success: string) {
    setBusy(key);
    setError("");
    setNotice("");
    try {
      await action();
      setNotice(success);
      onRefresh();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "保存失败");
    } finally {
      setBusy("");
    }
  }

  async function saveTask() {
    if (!detail) return;
    await run(
      "task",
      () =>
        api(`/tasks/${taskId}`, {
          method: "PATCH",
          body: JSON.stringify({ version: detail.task.version, title: title.trim(), description: description.trim() }),
        }),
      "任务信息已保存",
    );
  }

  async function saveScope() {
    if (!detail) return;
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
    if (entries.length === 0) {
      setError("授权范围至少需要一条");
      return;
    }
    await run(
      "scope",
      () =>
        api(`/tasks/${taskId}/scope`, {
          method: "PUT",
          body: JSON.stringify({ version: detail.task.scope_version, entries }),
        }),
      "授权范围已更新",
    );
  }

  async function addConstraint() {
    if (!detail || !constraint.trim()) return;
    await run(
      "constraint",
      () =>
        api(`/tasks/${taskId}/constraints`, {
          method: "POST",
          body: JSON.stringify({ version: detail.task.version, effect: constraintEffect, text: constraint.trim() }),
        }),
      "约束已添加",
    );
    setConstraint("");
  }

  async function saveChain() {
    await run(
      "chain",
      () => api(`/tasks/${taskId}/llm-chain`, { method: "PUT", body: JSON.stringify({ profiles: chain }) }),
      "任务模型链已保存",
    );
  }

  async function uploadSnapshot(file?: File) {
    if (!file || !snapLabel.trim()) {
      setError("上传源码快照需要先填写名称");
      return;
    }
    setBusy("snapshot");
    setError("");
    try {
      const response = await fetch(`/api/v1/tasks/${taskId}/source-snapshots`, {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/zip", "X-Source-Label": snapLabel.trim(), "X-CSRF-Token": csrfToken() },
        body: file,
      });
      if (!response.ok) {
        const problem = await response.json().catch(() => ({}));
        throw new Error(problem.detail || `上传失败 (${response.status})`);
      }
      setSnapLabel("");
      setNotice("源码快照已上传");
      await loadSide();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "上传失败");
    } finally {
      setBusy("");
    }
  }

  async function issueProxy() {
    setBusy("proxy");
    setError("");
    try {
      setProxy(await api<ProxyToken>(`/tasks/${taskId}/proxy-token`, { method: "POST" }));
      setNotice("代理令牌已生成，仅显示一次");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "生成失败");
    } finally {
      setBusy("");
    }
  }

  async function createIdentity() {
    if (!identityName.trim() || !identityOrigin.trim() || !identityValue.trim()) return;
    const headerName = identityKind === "cookie" ? "Cookie" : identityKind === "bearer" ? "Authorization" : "X-API-Key";
    const headerValue = identityKind === "bearer" ? `Bearer ${identityValue.trim()}` : identityValue.trim();
    const headers: Record<string, string> = { [headerName]: headerValue };
    if (identityCSRF.trim()) headers["X-CSRF-Token"] = identityCSRF.trim();
    await run(
      "identity",
      async () => {
        await api(`/tasks/${taskId}/http-identities`, {
          method: "POST",
          body: JSON.stringify({ name: identityName.trim(), origin: identityOrigin.trim(), headers }),
        });
        setIdentityName("");
        setIdentityOrigin("");
        setIdentityValue("");
        setIdentityCSRF("");
        setIdentities(await api<HTTPIdentity[]>(`/tasks/${taskId}/http-identities`));
      },
      "认证身份已保存",
    );
  }

  async function deleteIdentity(id: string) {
    if (!window.confirm("删除此认证身份？后续 Worker 将无法使用它。")) return;
    await run(
      "identity",
      async () => {
        await api(`/tasks/${taskId}/http-identities/${id}`, { method: "DELETE" });
        setIdentities(await api<HTTPIdentity[]>(`/tasks/${taskId}/http-identities`));
      },
      "认证身份已删除",
    );
  }

  async function searchTraces() {
    setTraceBusy(true);
    setError("");
    setSearched(true);
    try {
      setTraces(
        await api<WorkerTrace[]>(
          `/tasks/${taskId}/worker-traces?q=${encodeURIComponent(traceQuery.trim())}&limit=30`,
        ),
      );
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "检索执行记录失败");
    } finally {
      setTraceBusy(false);
    }
  }

  async function openRun(id: string) {
    setTraceBusy(true);
    setError("");
    try {
      setRunDetail(await api<AgentRunDetail>(`/agent-runs/${id}`));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "读取执行记录失败");
    } finally {
      setTraceBusy(false);
    }
  }

  function moveChain(id: string) {
    setChain((prior) => (prior.includes(id) ? prior.filter((value) => value !== id) : [...prior, id]));
  }

  function moveAgent(id: string) {
    setAgentRoutes((prior) => {
      const current = prior[agentRole];
      return {
        ...prior,
        [agentRole]: current.includes(id) ? current.filter((value) => value !== id) : [...current, id],
      };
    });
  }

  async function saveAgentRoute() {
    await run(
      "agent-route",
      () =>
        api(`/tasks/${taskId}/agent-routes/${agentRole}`, {
          method: "PUT",
          body: JSON.stringify({ profiles: agentRoutes[agentRole] }),
        }),
      `已保存 ${agentRole} 角色子链`,
    );
  }

  const editable = detail?.task.status === "draft";

  return (
    <div className="wb-tab-scroll">
      <div className="wb-tab-inner">
        {error && <div className="wb-error" role="alert">{error}</div>}
        {notice && <div className="wb-notice" role="status">{notice}</div>}

        <section className="wb-block">
          <h3>任务信息</h3>
          {!editable && <p className="wb-form-hint" style={{ marginBottom: 10 }}>只有草稿状态的任务可以修改标题与描述。</p>}
          <div className="wb-field" style={{ marginBottom: 10 }}>
            <span>标题</span>
            <input value={title} onChange={(event) => setTitle(event.target.value)} disabled={!editable} maxLength={200} />
          </div>
          <div className="wb-field" style={{ marginBottom: 10 }}>
            <span>描述</span>
            <textarea rows={3} value={description} onChange={(event) => setDescription(event.target.value)} disabled={!editable} maxLength={4000} />
          </div>
          {editable && (
            <button className="wb-btn primary sm" disabled={busy === "task"} onClick={() => void saveTask()}>
              <Save size={12} /> {busy === "task" ? "保存中…" : "保存任务信息"}
            </button>
          )}
        </section>

        <section className="wb-block">
          <h3>授权范围</h3>
          <p className="wb-form-hint" style={{ marginBottom: 10 }}>
            修改后立即对后续工具调用生效；运行中的 Worker 可能被新范围阻断。
          </p>
          <div className="wb-scope-list">
            {scope.map((item, index) => (
              <div className="wb-scope-row" key={index}>
                <select value={item.kind} onChange={(event) => setScope((prior) => prior.map((entry, at) => (at === index ? { ...entry, kind: event.target.value } : entry)))} aria-label="范围类型">
                  {KINDS.map((kind) => (
                    <option key={kind.value} value={kind.value}>{kind.label}</option>
                  ))}
                </select>
                <input
                  value={item.value}
                  onChange={(event) => setScope((prior) => prior.map((entry, at) => (at === index ? { ...entry, value: event.target.value } : entry)))}
                  placeholder="app.example.com"
                  aria-label="范围值"
                />
                <input
                  className="wb-scope-ports"
                  value={item.ports}
                  onChange={(event) => setScope((prior) => prior.map((entry, at) => (at === index ? { ...entry, ports: event.target.value } : entry)))}
                  placeholder="端口"
                  aria-label="端口"
                />
                <button className="wb-icon-btn" onClick={() => setScope((prior) => prior.filter((_, at) => at !== index))} disabled={scope.length === 1} aria-label="删除这条范围">
                  <Trash2 size={13} />
                </button>
              </div>
            ))}
          </div>
          <div className="wb-tool-actions" style={{ marginTop: 10 }}>
            <button className="wb-btn sm ghost" onClick={() => setScope((prior) => [...prior, { effect: "allow", kind: "domain", value: "", ports: "" }])}>
              <Plus size={12} /> 添加范围
            </button>
            <button className="wb-btn primary sm" disabled={busy === "scope"} onClick={() => void saveScope()}>
              <Save size={12} /> {busy === "scope" ? "保存中…" : "保存范围"}
            </button>
          </div>
        </section>

        <section className="wb-block">
          <h3>约束</h3>
          {detail && detail.constraints.length > 0 ? (
            <div className="wb-check-list">
              {detail.constraints.map((item) => (
                <div className="wb-check-row" key={item.id}>
                  <span className="wb-tag">{item.effect}</span>
                  <span>{item.text}</span>
                </div>
              ))}
            </div>
          ) : (
            <p className="wb-empty" style={{ padding: "6px 0" }}>还没有额外约束。</p>
          )}
          <div className="wb-scope-row" style={{ gridTemplateColumns: "110px minmax(0, 1fr) 84px", marginTop: 10 }}>
            <select value={constraintEffect} onChange={(event) => setConstraintEffect(event.target.value)} aria-label="约束类型">
              <option value="deny">禁止</option>
              <option value="allow">允许</option>
            </select>
            <input value={constraint} onChange={(event) => setConstraint(event.target.value)} placeholder="例如：不要触碰 /admin 路径" aria-label="约束内容" />
            <button className="wb-btn sm" disabled={!constraint.trim() || busy === "constraint"} onClick={() => void addConstraint()}>
              添加
            </button>
          </div>
        </section>

        <section className="wb-block">
          <h3>任务模型链</h3>
          <p className="wb-form-hint" style={{ marginBottom: 10 }}>为空时使用系统默认主备链。按勾选顺序尝试。</p>
          <div className="wb-check-list">
            {profiles.map((item) => {
              const index = chain.indexOf(item.id);
              return (
                <div className="wb-check-row" key={item.id}>
                  <input
                    type="checkbox"
                    checked={index >= 0}
                    onChange={() => moveChain(item.id)}
                    aria-label={`选择 ${item.name}`}
                  />
                  <span>{item.name}</span>
                  <span className="wb-cell-dim wb-mono">{item.model}</span>
                  {index >= 0 && <span className="wb-tag">第 {index + 1} 档</span>}
                  {!item.enabled && <span className="wb-tag">已停用</span>}
                </div>
              );
            })}
            {profiles.length === 0 && <p className="wb-empty">还没有模型配置。</p>}
          </div>
          <div className="wb-tool-actions" style={{ marginTop: 10 }}>
            <button className="wb-btn sm" disabled={busy === "chain"} onClick={() => void saveChain()}>
              <Save size={12} /> 保存任务链
            </button>
            <a className="wb-btn sm ghost" href="/models/">管理模型</a>
          </div>
        </section>

        <section className="wb-block">
          <h3>Agent 角色子链</h3>
          <p className="wb-form-hint" style={{ marginBottom: 10 }}>
            为 decomposer / planner / worker 单独指定模型，留空继承任务模型链。只有草稿任务可修改。
          </p>
          <div className="wb-scope-row" style={{ gridTemplateColumns: "180px minmax(0, 1fr)" }}>
            <select value={agentRole} onChange={(event) => setAgentRole(event.target.value as AgentRole)} aria-label="选择 Agent 角色">
              <option value="decomposer">目标拆解</option>
              <option value="planner">规划器</option>
              <option value="worker">执行者</option>
            </select>
            <span className="wb-form-hint">
              {agentRoutes[agentRole].length > 0 ? `当前 ${agentRoutes[agentRole].length} 档` : "继承任务模型链"}
            </span>
          </div>
          <div className="wb-check-list" style={{ marginTop: 8 }}>
            {profiles.map((item) => {
              const index = agentRoutes[agentRole].indexOf(item.id);
              return (
                <div className="wb-check-row" key={item.id}>
                  <input
                    type="checkbox"
                    checked={index >= 0}
                    disabled={!editable}
                    onChange={() => moveAgent(item.id)}
                    aria-label={`为 ${agentRole} 选择 ${item.name}`}
                  />
                  <span>{item.name}</span>
                  <span className="wb-cell-dim wb-mono">{item.model}</span>
                  {index >= 0 && <span className="wb-tag">第 {index + 1} 档</span>}
                  {!item.enabled && <span className="wb-tag">已停用</span>}
                </div>
              );
            })}
            {profiles.length === 0 && <p className="wb-empty">还没有模型配置。</p>}
          </div>
          <div className="wb-tool-actions" style={{ marginTop: 10 }}>
            <button className="wb-btn sm" disabled={!editable || busy === "agent-route"} onClick={() => void saveAgentRoute()}>
              <Save size={12} /> 保存角色子链
            </button>
          </div>
        </section>

        <section className="wb-block">
          <h3>能力</h3>
          <p className="wb-form-hint" style={{ marginBottom: 10 }}>
            已验证的身份、角色、租户或解密链会作为显式前提；发布后自动派发登录后增量测绘方向，失效会阻断依赖它的方向。
          </p>
          {capabilities.length === 0 && <p className="wb-empty">还没有登记能力。Worker 取得登录态后会自动发布。</p>}
          <div className="wb-check-list">
            {capabilities.map((item) => (
              <div className="wb-check-row" key={item.id}>
                <span className="wb-tag">{item.kind}</span>
                <span className="wb-mono">{item.principal || item.scope_url}</span>
                <span className="wb-cell-dim">v{item.revision}</span>
                <span className={`wb-badge ${item.state === "active" ? "run" : "warn"}`}>
                  {item.state === "active" ? "有效" : "已失效"}
                </span>
                {item.followup_intent_id && <span className="wb-cell-dim">解锁方向 {item.followup_intent_id.slice(0, 8)}</span>}
              </div>
            ))}
          </div>

          <h3>事实纠错</h3>
          <p className="wb-form-hint" style={{ marginBottom: 10 }}>
            旧事实被新证据推翻时保留原始记录，依赖它的方向会被阻塞、相关发现改为待补证，并派发校准方向。
          </p>
          {revisions.length === 0 && <p className="wb-empty">还没有纠错记录。</p>}
          <div className="wb-review-card-list">
            {revisions.slice(0, 5).map((item) => (
              <div className="wb-review-card" key={item.id}>
                <div className="wb-model-head">
                  <span className="wb-badge high">已推翻</span>
                  <span className="wb-mono">{item.fact_id.slice(0, 12)}</span>
                  <span className="wb-spacer" />
                  <span className="wb-cell-dim">{new Date(item.created_at).toLocaleString("zh-CN")}</span>
                </div>
                <p className="wb-tool-card-desc">{item.reason || "未填写原因"}</p>
                <div className="wb-model-meta">
                  <span>影响 {item.affected_ids.length} 个下游节点</span>
                  <span className="wb-mono">新证据 {item.evidence_id.slice(0, 12)}</span>
                </div>
              </div>
            ))}
          </div>

          <h3>经验</h3>
          <p className="wb-form-hint" style={{ marginBottom: 10 }}>
            只沉淀可迁移方法，不保存目标与凭据；采纳需要本任务的适用性事实，反馈要引用采用之后的新证据。
          </p>
          {experiences.length === 0 && <p className="wb-empty">还没有跨任务经验。确认漏洞后会自动沉淀候选。</p>}
          <div className="wb-review-card-list">
            {experiences.slice(0, 5).map((item) => (
              <div className="wb-review-card" key={item.id}>
                <div className="wb-model-head">
                  <span className={`wb-badge ${expTone[item.state] || "ghost"}`}>{expName[item.state] || item.state}</span>
                  <span className="wb-tool-card-name">{item.title}</span>
                  <span className="wb-spacer" />
                  <span className="wb-cell-dim">
                    v{item.revision} · 有帮助 {item.helpful} / 存疑 {item.contradicted}
                  </span>
                </div>
                <div className="wb-model-meta">
                  {(item.tags || []).slice(0, 6).map((tag) => (
                    <span className="wb-tag" key={tag}>{tag}</span>
                  ))}
                </div>
              </div>
            ))}
          </div>

          <h3>业务场景</h3>
          <p className="wb-form-hint" style={{ marginBottom: 10 }}>
            角色 × 状态转换 × 业务不变量。标"已支持/已否定"必须引用本任务的 confirmed 事实。
          </p>
          {scenarios.length === 0 && <p className="wb-empty">还没有业务场景。业务逻辑角色会在规划轮次里补充。</p>}
          <div className="wb-review-card-list">
            {scenarios.map((item) => (
              <div className="wb-review-card" key={item.id}>
                <div className="wb-model-head">
                  <span className={`wb-badge ${scenarioTone[item.state] || "ghost"}`}>
                    {scenarioName[item.state] || item.state}
                  </span>
                  <span className="wb-tool-card-name">{item.title}</span>
                  <span className="wb-spacer" />
                  <span className="wb-cell-dim">{item.actors.join(" / ")}</span>
                </div>
                <p className="wb-tool-card-desc">不变量：{item.invariant}</p>
                <p className="wb-cell-dim">{item.hypothesis}</p>
                <div className="wb-model-meta">
                  <span>{item.steps.length} 步</span>
                  <span>{item.basis_fact_ids.length} 条依据</span>
                  <span className="wb-mono">{item.scenario_key}</span>
                </div>
              </div>
            ))}
          </div>

          <h3>反向复盘</h3>
          <p className="wb-form-hint" style={{ marginBottom: 10 }}>
            反向规划者先冻结独立假设，再对照主方向，检查"没发现漏洞"是否因为身份没换、状态没覆盖或验证方法单一。
          </p>
          {reviews.filter((item) => item.phase === "final").length === 0 && (
            <p className="wb-empty">还没有复盘记录。下一轮规划后会生成。</p>
          )}
          {reviews
            .filter((item) => item.phase === "final")
            .slice(0, 3)
            .map((item) => (
              <div className="wb-review-card" key={item.id}>
                <div className="wb-model-head">
                  <span className="wb-tag">final</span>
                  <span className="wb-cell-dim">{new Date(item.created_at).toLocaleString("zh-CN")}</span>
                </div>
                <p className="wb-tool-card-desc">{item.body.summary || "（无摘要）"}</p>
                {(item.body.hypotheses || []).length > 0 && (
                  <ul className="wb-steps">
                    {(item.body.hypotheses || []).slice(0, 4).map((text, index) => (
                      <li key={index}>{text}</li>
                    ))}
                  </ul>
                )}
                {(item.body.revisit_conditions || []).length > 0 && (
                  <p className="wb-cell-dim">回访条件：{(item.body.revisit_conditions || []).slice(0, 2).join("；")}</p>
                )}
              </div>
            ))}

          <h3>源码快照</h3>
          <div className="wb-scope-row" style={{ gridTemplateColumns: "minmax(0, 1fr) 150px", marginBottom: 10 }}>
            <input value={snapLabel} onChange={(event) => setSnapLabel(event.target.value)} placeholder="快照名称" aria-label="快照名称" />
            <label className="wb-btn sm">
              {busy === "snapshot" ? <Loader2 size={12} className="wb-spin" /> : <UploadCloud size={12} />}
              上传 ZIP
              <input
                type="file"
                accept=".zip,application/zip"
                style={{ display: "none" }}
                onChange={(event) => {
                  void uploadSnapshot(event.target.files?.[0]);
                  event.target.value = "";
                }}
              />
            </label>
          </div>
          {snapshots.length === 0 && <p className="wb-empty">还没有源码快照。</p>}
          <div className="wb-check-list">
            {snapshots.map((item) => (
              <div className="wb-check-row" key={item.id}>
                <Check size={12} className="wb-ico" />
                <span>{item.label}</span>
                <span className="wb-cell-dim">{item.file_count} 个文件</span>
                <span className="wb-mono wb-cell-dim">{item.archive_sha256.slice(0, 12)}</span>
              </div>
            ))}
          </div>
        </section>

        <section className="wb-block">
          <h3>记录代理</h3>
          <p className="wb-form-hint" style={{ marginBottom: 10 }}>
            令牌只关联当前任务、有效期一小时；把客户端代理指向 8081 端口，用户名 tianfa。
          </p>
          <div className="wb-tool-actions">
            <button className="wb-btn sm" disabled={busy === "proxy"} onClick={() => void issueProxy()}>
              <KeyRound size={12} /> {busy === "proxy" ? "生成中…" : "生成代理令牌"}
            </button>
          </div>
          {proxy && (
            <div className="wb-code" style={{ marginTop: 10 }}>
              {`token: ${proxy.token}\nexpires: ${new Date(proxy.expires_at).toLocaleString("zh-CN")}`}
            </div>
          )}
        </section>

        <section className="wb-block">
          <h3>HTTP 身份</h3>
          <p className="wb-form-hint" style={{ marginBottom: 10 }}>
            凭据加密保存，Worker 只能选择身份，不能读取明文；凭据只会发送到填写的源站。
          </p>
          {identities.length === 0 ? (
            <p className="wb-empty">还没有认证身份。</p>
          ) : (
            <div className="wb-check-list">
              {identities.map((item) => (
                <div className="wb-check-row" key={item.id}>
                  <span className="wb-tag">{item.name}</span>
                  <span className="wb-mono wb-cell-dim">{item.origin}</span>
                  <span className="wb-cell-dim">{new Date(item.created_at).toLocaleString("zh-CN")}</span>
                  <button
                    className="wb-icon-btn"
                    aria-label={`删除身份 ${item.name}`}
                    disabled={busy === "identity"}
                    onClick={() => void deleteIdentity(item.id)}
                  >
                    <Trash2 size={13} />
                  </button>
                </div>
              ))}
            </div>
          )}
          <div className="wb-scope-row" style={{ gridTemplateColumns: "minmax(0, 1fr) minmax(0, 1fr) 132px", marginTop: 10 }}>
            <input value={identityName} onChange={(event) => setIdentityName(event.target.value)} placeholder="身份名称" aria-label="身份名称" maxLength={120} />
            <input value={identityOrigin} onChange={(event) => setIdentityOrigin(event.target.value)} placeholder="https://example.com" aria-label="目标源站" />
            <select value={identityKind} onChange={(event) => setIdentityKind(event.target.value)} aria-label="凭据类型">
              <option value="cookie">Cookie</option>
              <option value="bearer">Bearer Token</option>
              <option value="api_key">X-API-Key</option>
            </select>
          </div>
          <div className="wb-scope-row" style={{ gridTemplateColumns: "minmax(0, 1fr) minmax(0, 1fr) 92px", marginTop: 8 }}>
            <input type="password" autoComplete="off" value={identityValue} onChange={(event) => setIdentityValue(event.target.value)} placeholder="凭据值" aria-label="凭据值" />
            <input type="password" autoComplete="off" value={identityCSRF} onChange={(event) => setIdentityCSRF(event.target.value)} placeholder="CSRF Token（可选）" aria-label="CSRF Token" />
            <button
              className="wb-btn sm"
              disabled={busy === "identity" || !identityName.trim() || !identityOrigin.trim() || !identityValue.trim()}
              onClick={() => void createIdentity()}
            >
              保存身份
            </button>
          </div>
        </section>

        <section className="wb-block">
          <h3>执行记录</h3>
          <p className="wb-form-hint" style={{ marginBottom: 10 }}>
            检索本任务已持久化的执行者消息；打开后可看完整 transcript 与模型尝试。
          </p>
          <div className="wb-scope-row" style={{ gridTemplateColumns: "minmax(0, 1fr) 92px" }}>
            <input
              value={traceQuery}
              onChange={(event) => setTraceQuery(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === "Enter") void searchTraces();
              }}
              placeholder="输入关键词检索执行记录"
              aria-label="检索执行记录"
              maxLength={200}
            />
            <button className="wb-btn sm" disabled={traceBusy} onClick={() => void searchTraces()}>
              <Search size={12} /> {traceBusy ? "检索中…" : "检索"}
            </button>
          </div>
          {searched && !traceBusy && traces.length === 0 && <p className="wb-empty">没有匹配的执行记录。</p>}
          {traces.length > 0 && (
            <div className="wb-check-list" style={{ marginTop: 10 }}>
              {traces.map((hit) => (
                <div className="wb-check-row" key={`${hit.run_id}-${hit.ordinal}`}>
                  <span className="wb-tag">{hit.role}</span>
                  <span className="wb-cell-dim">{new Date(hit.created_at).toLocaleString("zh-CN")}</span>
                  <span style={{ flex: 1, minWidth: 0, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{hit.excerpt}</span>
                  <button className="wb-btn sm ghost" onClick={() => void openRun(hit.run_id)}>查看记录</button>
                </div>
              ))}
            </div>
          )}
          {runDetail && (
            <div className="wb-code" style={{ marginTop: 10, maxHeight: 360, overflow: "auto" }}>
              <div className="wb-summary" style={{ marginBottom: 8 }}>
                <strong>{runDetail.run.role} · {runDetail.run.status}</strong>
                <span className="wb-spacer" />
                <button className="wb-btn sm ghost" onClick={() => setRunDetail(null)}>收起</button>
              </div>
              <p className="wb-form-hint">
                模型尝试：{runDetail.attempts.map((item) => `${item.status}${item.error_class ? ` (${item.error_class})` : ""} · ${item.input_tokens}/${item.output_tokens} Token${item.estimated ? "（估算）" : ""}`).join("；") || "暂无"}
              </p>
              {runDetail.messages.map((item) => (
                <div key={item.ordinal}>
                  <strong>{item.role}{item.trust_level === "untrusted_observation" ? " · 不可信观察" : ""}</strong>
                  <pre style={{ whiteSpace: "pre-wrap", margin: "4px 0 10px" }}>{item.content}</pre>
                </div>
              ))}
            </div>
          )}
        </section>
      </div>
    </div>
  );
}
