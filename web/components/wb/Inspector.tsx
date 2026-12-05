"use client";

import { ChevronDown, Copy, ExternalLink, X } from "lucide-react";
import { useEffect, useState } from "react";
import type {
  Detail,
  Evidence,
  Finding,
  FindingDetail,
  InspectorTab,
  Intent,
  Message,
  ToolCall,
  Traffic,
  Usage,
} from "./types";
import { api } from "../../lib/api";
import { fmtBytes, fmtNumber, isHuman, roleMeta, taskMeta, toolBrief, toolStatus } from "./format";

type InspectorProps = {
  detail: Detail | null;
  usage: Usage | null;
  intents: Intent[];
  selectedCall: ToolCall | null;
  selectedMessage: Message | null;
  findings: Finding[];
  traffic: Traffic[];
  selectedFindingId: string | null;
  selectedTrafficId: string | null;
  tab: InspectorTab;
  onTab: (tab: InspectorTab) => void;
  onSelectFinding: (id: string) => void;
  onSelectTraffic: (id: string) => void;
  onRefreshFindings: () => void;
  canReview: boolean;
  onClose: () => void;
  open: boolean;
};

const TABS: { key: InspectorTab; label: string }[] = [
  { key: "overview", label: "概览" },
  { key: "tool", label: "工具" },
  { key: "message", label: "消息" },
  { key: "evidence", label: "证据" },
  { key: "traffic", label: "流量" },
];

export default function Inspector({
  detail,
  usage,
  intents,
  selectedCall,
  selectedMessage,
  findings,
  traffic,
  selectedFindingId,
  selectedTrafficId,
  tab,
  onTab,
  onSelectFinding,
  onSelectTraffic,
  onRefreshFindings,
  canReview,
  onClose,
  open,
}: InspectorProps) {
  return (
    <aside className={`wb-inspector${open ? "" : " is-closed"}`} aria-label="上下文检查器">
      <div className="wb-insp-head">
        <span className="wb-label">检查器</span>
        <div className="wb-spacer" />
        <button className="wb-icon-btn" onClick={onClose} aria-label="关闭检查器">
          <X size={15} strokeWidth={1.75} />
        </button>
      </div>

      <div className="wb-insp-tabs" role="tablist">
        {TABS.map((item) => (
          <button
            key={item.key}
            className={`wb-insp-tab${tab === item.key ? " is-active" : ""}`}
            onClick={() => onTab(item.key)}
            role="tab"
            aria-selected={tab === item.key}
          >
            {item.label}
          </button>
        ))}
      </div>

      <div className="wb-insp-body">
        {tab === "overview" && <Overview detail={detail} usage={usage} intents={intents} />}
        {tab === "tool" && <ToolView call={selectedCall} />}
        {tab === "message" && <MessageView message={selectedMessage} />}
        {tab === "evidence" && (
          <EvidenceView
            findings={findings}
            selectedId={selectedFindingId}
            onSelect={onSelectFinding}
            onRefresh={onRefreshFindings}
            canReview={canReview}
          />
        )}
        {tab === "traffic" && (
          <TrafficView traffic={traffic} selectedId={selectedTrafficId} onSelect={onSelectTraffic} />
        )}
      </div>
    </aside>
  );
}

function Overview({
  detail,
  usage,
  intents,
}: {
  detail: Detail | null;
  usage: Usage | null;
  intents: Intent[];
}) {
  if (!detail) return <p className="wb-empty">正在加载任务…</p>;
  const meta = taskMeta(detail.task.status);
  const open = intents.filter((intent) => ["open", "leased", "running"].includes(intent.status)).length;
  const done = intents.filter((intent) => intent.status === "done").length;

  return (
    <>
      <div className="wb-req-line">
        <span className={`wb-badge ${meta.tone}`}>{meta.label}</span>
        <span className="wb-req-path" style={{ fontSize: 14 }}>{detail.task.title}</span>
      </div>
      <div className="wb-req-meta">
        <span>{detail.task.id.slice(0, 12)}</span>
        <span>{detail.goals.length} 个目标</span>
        <span>{intents.length} 个方向</span>
      </div>

      <Section title="任务">
        <dl className="wb-meta-grid">
          <dt>策略模式</dt>
          <dd>{detail.task.policy_mode}</dd>
          <dt>Worker 上限</dt>
          <dd>{detail.task.worker_limit}</dd>
          <dt>Scope</dt>
          <dd>{detail.scope.length} 条 · v{detail.task.scope_version}</dd>
          <dt>截止时间</dt>
          <dd>{detail.task.deadline_at ? new Date(detail.task.deadline_at).toLocaleString("zh-CN") : "未设置"}</dd>
          <dt>创建时间</dt>
          <dd>{new Date(detail.task.created_at).toLocaleString("zh-CN")}</dd>
        </dl>
      </Section>

      <Section title="方向">
        <dl className="wb-meta-grid">
          <dt>进行中</dt>
          <dd>{open}</dd>
          <dt>已完成</dt>
          <dd>{done}</dd>
          <dt>阻塞</dt>
          <dd>{intents.filter((intent) => ["blocked", "exhausted"].includes(intent.status)).length}</dd>
          <dt>目标</dt>
          <dd>{detail.goals.filter((goal) => goal.state === "open").length} 个开放</dd>
        </dl>
      </Section>

      <Section title="用量">
        {usage && Object.keys(usage.totals).length > 0 ? (
          <dl className="wb-meta-grid">
            {Object.entries(usage.totals)
              .filter(([key]) => ["input_tokens", "output_tokens", "tool_calls", "model_rounds", "runs"].includes(key))
              .map(([key, value]) => (
                <div key={key} style={{ display: "contents" }}>
                  <dt>{labelOfTotal(key)}</dt>
                  <dd>{fmtNumber(value)}</dd>
                </div>
              ))}
          </dl>
        ) : (
          <p className="wb-empty" style={{ padding: "8px 0", textAlign: "left" }}>暂无用量记录</p>
        )}
      </Section>

      <Section title="约束">
        {detail.constraints.length === 0 ? (
          <p className="wb-empty" style={{ padding: "8px 0", textAlign: "left" }}>没有额外约束</p>
        ) : (
          <ul style={{ listStyle: "none", display: "grid", gap: 6 }}>
            {detail.constraints.map((item) => (
              <li key={item.id} style={{ fontSize: 12, color: "var(--wb-muted)", lineHeight: 1.5 }}>
                <span className="wb-tag" style={{ marginRight: 6 }}>{item.effect}</span>
                {item.text}
              </li>
            ))}
          </ul>
        )}
      </Section>
    </>
  );
}

function ToolView({ call }: { call: ToolCall | null }) {
  const [copied, setCopied] = useState(false);

  if (!call) {
    return <p className="wb-empty">在会话流里点一条工具调用，这里会显示入参、结果与证据。</p>;
  }

  const brief = toolBrief(call);
  const state = toolStatus(call);
  const input = JSON.stringify(call.input ?? {}, null, 2);

  async function copy() {
    try {
      await navigator.clipboard.writeText(input);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      /* clipboard unavailable */
    }
  }

  return (
    <>
      <div className="wb-req-line">
        {brief.method && <span className="wb-method">{brief.method}</span>}
        <span className="wb-req-path">{brief.target}</span>
      </div>
      <div className="wb-req-meta">
        <span className={state.cls}>{state.label}</span>
        <span>{fmtClockSafe(call.created_at)}</span>
        {call.output?.bytes ? <span>{fmtBytes(call.output.bytes)}</span> : null}
        {call.evidence_count > 0 && <span>证据 {call.evidence_count}</span>}
      </div>

      <Section title="入参">
        <div className="wb-code">{input}</div>
        <div style={{ marginTop: 8 }}>
          <button className="wb-btn sm ghost" onClick={() => void copy()}>
            <Copy size={12} /> {copied ? "已复制" : "复制 JSON"}
          </button>
        </div>
      </Section>

      {call.output?.preview && (
        <Section title="输出片段">
          <div className="wb-code">{call.output.preview}</div>
        </Section>
      )}

      {call.policy_reason && (
        <Section title="策略判定">
          <p style={{ fontSize: 12, color: "var(--wb-warn)", lineHeight: 1.6 }}>{call.policy_reason}</p>
        </Section>
      )}

      <div className="wb-insp-foot" style={{ padding: "4px 0 0", borderTop: "none" }}>
        {call.status === "succeeded" && (
          <a className="wb-btn sm" href={`/api/v1/tool-calls/${call.id}/output`} target="_blank" rel="noopener noreferrer">
            <ExternalLink size={12} /> 完整输出
          </a>
        )}
      </div>
    </>
  );
}

function MessageView({ message }: { message: Message | null }) {
  if (!message) return <p className="wb-empty">在会话流里点一条消息，这里会显示全文。</p>;
  const meta = roleMeta(message.role);
  return (
    <>
      <div className="wb-req-line">
        <span className={`wb-avatar ${meta.cls}`} style={{ width: 22, height: 22, fontSize: 9, marginTop: 0 }}>
          {meta.initial}
        </span>
        <span className="wb-req-path" style={{ fontSize: 13 }}>{meta.name}</span>
      </div>
      <div className="wb-req-meta">
        <span>{new Date(message.created_at).toLocaleString("zh-CN")}</span>
        <span>{isHuman(message.role) ? message.action : "agent"}</span>
      </div>
      <div className="wb-code" style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>
        {message.content}
      </div>
    </>
  );
}

function EvidenceView({
  findings,
  selectedId,
  onSelect,
  onRefresh,
  canReview,
}: {
  findings: Finding[];
  selectedId: string | null;
  onSelect: (id: string) => void;
  onRefresh: () => void;
  canReview: boolean;
}) {
  const [detail, setDetail] = useState<FindingDetail | null>(null);
  const [evidence, setEvidence] = useState<Evidence[]>([]);
  const [loading, setLoading] = useState(false);
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState("");

  useEffect(() => {
    if (!selectedId) {
      setDetail(null);
      setEvidence([]);
      return;
    }
    let alive = true;
    setLoading(true);
    setErr("");
    Promise.all([
      api<FindingDetail>(`/findings/${selectedId}`),
      api<Evidence[]>(`/findings/${selectedId}/evidence`).catch(() => [] as Evidence[]),
    ])
      .then(([nextDetail, nextEvidence]) => {
        if (!alive) return;
        setDetail(nextDetail);
        setEvidence(nextEvidence);
      })
      .catch((cause: Error) => {
        if (alive) setErr(cause.message || "加载证据失败");
      })
      .finally(() => {
        if (alive) setLoading(false);
      });
    return () => {
      alive = false;
    };
  }, [selectedId]);

  async function confirm() {
    if (!detail || busy) return;
    setBusy(true);
    setErr("");
    try {
      await api(`/findings/${detail.id}:confirm`, {
        method: "POST",
        body: JSON.stringify({ version: detail.version }),
      });
      const fresh = await api<FindingDetail>(`/findings/${detail.id}`);
      setDetail(fresh);
      onRefresh();
    } catch (cause) {
      setErr(cause instanceof Error ? cause.message : "确认失败");
    } finally {
      setBusy(false);
    }
  }

  const hasProof = evidence.some((item) => item.role === "proof");

  return (
    <>
      <div className="wb-req-meta" style={{ marginTop: 0 }}>
        <span>{findings.length} 条</span>
        <span>已确认 {findings.filter((item) => item.status === "confirmed").length}</span>
      </div>

      {findings.length === 0 && <p className="wb-empty">还没有 Finding。</p>}

      <div className="wb-mini-list">
        {findings.map((item) => (
          <button
            key={item.id}
            className={`wb-mini-row${selectedId === item.id ? " is-active" : ""}`}
            onClick={() => onSelect(item.id)}
          >
            <span className={`wb-sev ${item.severity}`}>{item.severity || "info"}</span>
            <span className="wb-mini-title">{item.title}</span>
            <span className="wb-tag">{item.status}</span>
          </button>
        ))}
      </div>

      {loading && <p className="wb-empty">正在加载详情…</p>}
      {err && <div className="wb-error" style={{ margin: "8px 0" }}>{err}</div>}

      {detail && !loading && (
        <>
          <Section title="基本信息">
            <dl className="wb-meta-grid">
              <dt>类型</dt>
              <dd>{detail.vulnerability_type || "—"}</dd>
              <dt>位置</dt>
              <dd>{detail.location || "—"}</dd>
              <dt>严重度</dt>
              <dd>{detail.severity}</dd>
              <dt>状态</dt>
              <dd>{detail.status}</dd>
              {detail.cvss && (
                <>
                  <dt>CVSS</dt>
                  <dd>{detail.cvss.score.toFixed(1)} · {detail.cvss.vector}</dd>
                </>
              )}
              <dt>证据版本</dt>
              <dd>v{detail.evidence_version ?? 0}</dd>
            </dl>
          </Section>

          {detail.impact && (
            <Section title="影响">
              <p className="wb-insp-text">{detail.impact}</p>
            </Section>
          )}

          {detail.reproduction_steps && detail.reproduction_steps.length > 0 && (
            <Section title="复现步骤">
              <ol className="wb-steps">
                {detail.reproduction_steps.map((step, index) => (
                  <li key={index}>{step}</li>
                ))}
              </ol>
            </Section>
          )}

          {detail.observed_result && (
            <Section title="观察结果">
              <p className="wb-insp-text">{detail.observed_result}</p>
            </Section>
          )}

          <Section title={`证据（${evidence.length}）`}>
            {evidence.length === 0 && <p className="wb-insp-text">还没有绑定证据。</p>}
            <div className="wb-evidence-list">
              {evidence.map((item) => (
                <div className="wb-evidence-row" key={item.binding_id}>
                  <span className={`wb-tag${item.role === "proof" ? " wb-tag-proof" : ""}`}>{item.role}</span>
                  <span className="wb-evidence-note">{item.note || "未填写说明"}</span>
                  <span className="wb-evidence-hash">
                    {item.screenshot_sha256
                      ? `截图 ${item.screenshot_sha256.slice(0, 10)}`
                      : `响应 ${(item.response_sha256 ?? "").slice(0, 10)}`}
                  </span>
                </div>
              ))}
            </div>
          </Section>

          {canReview && detail.status === "draft" && (
            <div className="wb-tool-actions">
              <button className="wb-btn primary sm" disabled={busy || !hasProof} onClick={() => void confirm()}>
                {busy ? "确认中…" : "确认漏洞"}
              </button>
              {!hasProof && <span className="wb-impact">需要至少一条 proof 证据</span>}
            </div>
          )}
          {detail.status !== "draft" && (
            <p className="wb-impact" style={{ marginTop: 8 }}>
              已确认。复测与证据编排在复核页完成。
            </p>
          )}

          <div className="wb-tool-actions" style={{ marginTop: 10 }}>
            <a className="wb-btn sm ghost" href={`/findings/?task=${detail.task_id}`}>
              在复核页打开
            </a>
          </div>
        </>
      )}
    </>
  );
}

function TrafficView({
  traffic,
  selectedId,
  onSelect,
}: {
  traffic: Traffic[];
  selectedId: string | null;
  onSelect: (id: string) => void;
}) {
  const current = traffic.find((item) => item.id === selectedId) ?? null;

  return (
    <>
      <div className="wb-req-meta" style={{ marginTop: 0 }}>
        <span>{traffic.length} 条流量</span>
      </div>

      {traffic.length === 0 && <p className="wb-empty">还没有录制流量。</p>}

      <div className="wb-mini-list">
        {traffic.slice(0, 40).map((item) => (
          <button
            key={item.id}
            className={`wb-mini-row${selectedId === item.id ? " is-active" : ""}`}
            onClick={() => onSelect(item.id)}
          >
            <span className={`wb-traffic-method${item.method === "GET" ? " get" : ""}`}>{item.method}</span>
            <span className="wb-mini-title">{item.path}</span>
            <span className={`wb-traffic-status${item.status_code >= 400 ? " bad" : ""}`}>{item.status_code}</span>
          </button>
        ))}
      </div>

      {current && (
        <Section title="详情">
          <dl className="wb-meta-grid">
            <dt>Host</dt>
            <dd>{current.host}</dd>
            <dt>状态</dt>
            <dd>{current.status_code}</dd>
            <dt>响应</dt>
            <dd>{fmtBytes(current.response_bytes) || "—"}</dd>
            <dt>远端 IP</dt>
            <dd>{current.remote_ip || "—"}</dd>
            <dt>时间</dt>
            <dd>{new Date(current.requested_at).toLocaleString("zh-CN")}</dd>
          </dl>
          <div className="wb-tool-actions">
            <a
              className="wb-btn sm"
              href={`/api/v1/traffic/${current.id}`}
              target="_blank"
              rel="noopener noreferrer"
            >
              <ExternalLink size={12} /> 原始元数据
            </a>
          </div>
        </Section>
      )}
    </>
  );
}

function Section({ title, children }: { title: string; children: React.ReactNode }) {
  const [collapsed, setCollapsed] = useState(false);
  return (
    <div className={`wb-sec${collapsed ? " collapsed" : ""}`}>
      <button className="wb-sec-head" onClick={() => setCollapsed((value) => !value)}>
        <span className="wb-t">{title}</span>
        <ChevronDown className="wb-chev" size={12} strokeWidth={2} />
      </button>
      <div className="wb-sec-body">{children}</div>
    </div>
  );
}

function fmtClockSafe(value: string): string {
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "";
  return `${String(date.getHours()).padStart(2, "0")}:${String(date.getMinutes()).padStart(2, "0")}`;
}

function labelOfTotal(key: string): string {
  const labels: Record<string, string> = {
    input_tokens: "输入 Token",
    output_tokens: "输出 Token",
    tokens: "Token",
    tool_calls: "工具调用",
    model_rounds: "模型轮次",
    runs: "Run 数",
  };
  return labels[key] ?? key.replace(/_/g, " ");
}
