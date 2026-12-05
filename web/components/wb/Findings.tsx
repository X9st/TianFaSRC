"use client";

import {
  AlertTriangle,
  Check,
  Download,
  FileSearch,
  FileText,
  Plus,
  RefreshCw,
} from "lucide-react";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { api, type Graph, type Task, type User } from "../../lib/api";
import BrowserEvidence from "../../app/findings/browser-evidence";
import EvidenceEditor from "../../app/findings/evidence-editor";
import SourceQuotes from "../../app/findings/source-quotes";

type Traffic = {
  id: string;
  method: string;
  url: string;
  status_code: number;
  remote_ip: string;
  request_bytes: number;
  response_bytes: number;
  requested_at: string;
};

type FindingReview = {
  id: string;
  finding_id: string;
  evidence_version: number;
  review_intent_id?: string;
  state: string;
  verdict?: string;
  baseline_id?: string;
  proof_id?: string;
  control_id?: string;
  note?: string;
  created_at: string;
  finished_at?: string;
};

const reviewName: Record<string, string> = {
  not_reviewed: "未复核",
  pending: "复核中",
  verified: "已核实",
  not_reproduced: "未复现",
  needs_evidence: "待补证",
};
const reviewTone: Record<string, string> = {
  not_reviewed: "ghost",
  pending: "warn",
  verified: "run",
  not_reproduced: "high",
  needs_evidence: "warn",
};

type Finding = {
  id: string;
  title: string;
  vulnerability_type: string;
  location: string;
  severity: string;
  status: string;
  review_state?: string;
  cvss?: { version: string; vector: string; score: number };
  evidence_version: number;
  report_evidence_version: number;
  version: number;
};

type Evidence = {
  binding_id: string;
  snapshot_id: string;
  role: string;
  note: string;
  captured_at: string;
  request_sha256?: string;
  response_sha256?: string;
  screenshot_sha256?: string;
  metadata: { method?: string; url?: string; status_code?: number; type?: string; title?: string };
};

type Artifact = { id: string; kind: string; media_type: string; size_bytes: number; sha256: string; role: string; note: string; captured_at: string };

type Retest = {
  id: string;
  status: string;
  trigger?: string;
  conclusion?: string;
  note: string;
  error?: string;
  evidence_version: number;
  created_at: string;
  observations?: {
    previous?: { status_code?: number; response_body_sha256?: string };
    current?: { status_code?: number; response_body_sha256?: string };
    rule?: string;
  };
};

type Report = {
  task_id: string;
  body: string;
  version: number;
  evidence_version: number;
  current_evidence_version: number;
  stale: boolean;
};

const severityName: Record<string, string> = { info: "提示", low: "低危", medium: "中危", high: "高危", critical: "严重" };
const statusName: Record<string, string> = { draft: "待复核", confirmed: "已确认", fixed: "已修复" };
const conclusionName: Record<string, string> = { still_vulnerable: "仍存在漏洞", fixed: "已修复", inconclusive: "暂无法判断" };
const roleName: Record<string, string> = { baseline: "基线", proof: "漏洞证明", verification: "复测", supporting: "辅助" };
const severityTone: Record<string, string> = { critical: "high", high: "high", medium: "warn", low: "info", info: "ghost" };

function visibleURL(raw: string) {
  try {
    const u = new URL(raw);
    return `${u.origin}${u.pathname}${u.search ? "?…" : ""}`;
  } catch {
    return raw;
  }
}

export default function Findings({ taskId, onTaskChange }: { taskId: string; onTaskChange?: (id: string) => void }) {
  const [viewer, setViewer] = useState<User | null>(null);
  const [tasks, setTasks] = useState<Task[]>([]);
  const [graph, setGraph] = useState<Graph | null>(null);
  const [traffic, setTraffic] = useState<Traffic[]>([]);
  const [findings, setFindings] = useState<Finding[]>([]);
  const [reviews, setReviews] = useState<FindingReview[]>([]);
  const [selected, setSelected] = useState<Finding | null>(null);
  const [evidence, setEvidence] = useState<Evidence[]>([]);
  const [retests, setRetests] = useState<Retest[]>([]);
  const [artifacts, setArtifacts] = useState<Artifact[]>([]);
  const [report, setReport] = useState<Report | null>(null);
  const [reportBody, setReportBody] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const [statusFilter, setStatusFilter] = useState("");
  const [severityFilter, setSeverityFilter] = useState("");
  const [selectedTraffic, setSelectedTraffic] = useState("");
  const [bindRole, setBindRole] = useState("proof");
  const [bindNote, setBindNote] = useState("");
  const [retestConclusion, setRetestConclusion] = useState("inconclusive");
  const [retestEvidence, setRetestEvidence] = useState("");
  const [retestNote, setRetestNote] = useState("");
  const [autoRetestId, setAutoRetestId] = useState("");
  const [reportEditing, setReportEditing] = useState(false);

  const [title, setTitle] = useState("");
  const [vulnType, setVulnType] = useState("");
  const [location, setLocation] = useState("");
  const [severity, setSeverity] = useState("medium");
  const [assetId, setAssetId] = useState("");
  const [preconditions, setPreconditions] = useState("");
  const [impact, setImpact] = useState("");
  const [steps, setSteps] = useState("");
  const [observed, setObserved] = useState("");
  const [recommendation, setRecommendation] = useState("");

  const canEdit = viewer?.role === "admin" || viewer?.role === "operator";
  const canReview = viewer?.role === "admin" || viewer?.role === "reviewer";
  const detailRef = useRef<HTMLElement | null>(null);

  const assets = useMemo(
    () =>
      Array.from(
        new Map((graph?.anchors || []).map((a) => [a.asset_id, { id: a.asset_id, label: `${a.asset_kind} · ${a.asset_value}` }])).values(),
      ),
    [graph],
  );

  const visibleFindings = useMemo(
    () =>
      findings.filter(
        (item) => (!statusFilter || item.status === statusFilter) && (!severityFilter || item.severity === severityFilter),
      ),
    [findings, statusFilter, severityFilter],
  );

  const loadTask = useCallback(async (id: string) => {
    const [nextGraph, nextTraffic, nextFindings, nextReport, nextReviews] = await Promise.all([
      api<Graph>(`/tasks/${id}/graph`),
      api<Traffic[]>(`/traffic?task_id=${id}&limit=100`),
      api<Finding[]>(`/findings?task_id=${id}`),
      api<Report>(`/tasks/${id}/report`),
      api<FindingReview[]>(`/tasks/${id}/finding-reviews`).catch(() => [] as FindingReview[]),
    ]);
    setGraph(nextGraph);
    setTraffic(nextTraffic);
    setFindings(nextFindings);
    setReport(nextReport);
    setReportBody(nextReport.body);
    setReviews(nextReviews);
  }, []);

  useEffect(() => {
    let alive = true;
    (async () => {
      try {
        const [me, list] = await Promise.all([api<User>("/me"), api<Task[]>("/tasks")]);
        if (!alive) return;
        setViewer(me);
        setTasks(list);
        if (taskId) await loadTask(taskId);
      } catch (cause) {
        if (alive) setError(cause instanceof Error ? cause.message : "加载复核数据失败");
      }
    })();
    return () => {
      alive = false;
    };
  }, [taskId, loadTask]);

  useEffect(() => {
    if (!selected) {
      setEvidence([]);
      setRetests([]);
      setArtifacts([]);
      return;
    }
    let alive = true;
    (async () => {
      try {
        const [nextEvidence, nextRetests, nextArtifacts] = await Promise.all([
          api<Evidence[]>(`/findings/${selected.id}/evidence`),
          api<Retest[]>(`/findings/${selected.id}/retests`),
          api<Artifact[]>(`/findings/${selected.id}/artifacts`),
        ]);
        if (alive) {
          setEvidence(nextEvidence);
          setRetests(nextRetests);
          setArtifacts(nextArtifacts);
        }
      } catch (cause) {
        if (alive) setError(cause instanceof Error ? cause.message : "证据加载失败");
      }
    })();
    return () => {
      alive = false;
    };
  }, [selected]);

  const refreshFinding = useCallback(async (id: string) => {
    const fresh = await api<Finding>(`/findings/${id}`);
    setSelected(fresh);
    setFindings((prior) => prior.map((item) => (item.id === fresh.id ? fresh : item)));
  }, []);

  async function act(run: () => Promise<unknown>, success: string) {
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await run();
      await loadTask(taskId);
      if (selected) await refreshFinding(selected.id);
      setNotice(success);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "操作失败");
    } finally {
      setBusy(false);
    }
  }

  async function chooseTask(id: string) {
    if (!id) {
      setSelected(null);
      onTaskChange?.("");
      window.history.replaceState({}, "", "/findings/");
      return;
    }
    setSelected(null);
    setError("");
    onTaskChange?.(id);
    window.history.replaceState({}, "", id ? `/findings/?task=${encodeURIComponent(id)}` : "/findings/");
    try {
      await loadTask(id);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "加载任务失败");
    }
  }

  async function createFinding() {
    if (!taskId || !assetId) return;
    await act(async () => {
      const item = await api<Finding>("/findings", {
        method: "POST",
        body: JSON.stringify({
          task_id: taskId,
          title,
          vulnerability_type: vulnType,
          location,
          severity,
          asset_ids: [assetId],
          preconditions,
          impact,
          reproduction_steps: steps.split("\n").map((line) => line.trim()).filter(Boolean),
          observed_result: observed,
          recommendation,
        }),
      });
      setSelected(item);
      setTitle("");
      setVulnType("");
      setLocation("");
      setAssetId("");
      setPreconditions("");
      setImpact("");
      setSteps("");
      setObserved("");
      setRecommendation("");
    }, "漏洞草稿已创建，请绑定真实流量证据。");
  }

  async function bindTraffic() {
    if (!selected || !selectedTraffic) return;
    await act(async () => {
      await api(`/findings/${selected.id}/evidence`, {
        method: "POST",
        body: JSON.stringify({ traffic_id: selectedTraffic, role: bindRole, note: bindNote }),
      });
      setBindNote("");
      setSelectedTraffic("");
    }, "流量已保存为不可变证据。");
  }

  async function autoRetest() {
    if (!selected) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      const created = await api<Retest>(`/findings/${selected.id}/retests`, {
        method: "POST",
        body: JSON.stringify({ mode: "auto" }),
      });
      setAutoRetestId(created.id);
      for (let i = 0; i < 40; i += 1) {
        await new Promise((resolve) => setTimeout(resolve, 1000));
        const list = await api<Retest[]>(`/findings/${selected.id}/retests`);
        setRetests(list);
        const item = list.find((entry) => entry.id === created.id);
        if (item && ["completed", "failed"].includes(item.status)) {
          setNotice(item.status === "failed" ? "自动复测失败，原因见复测历史。" : "自动复测完成；结论只作建议，仍需人工复核。");
          break;
        }
      }
      await refreshFinding(selected.id);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "自动复测失败");
    } finally {
      setBusy(false);
      setAutoRetestId("");
    }
  }

  async function download(path: string, filename: string) {
    try {
      const response = await fetch(`/api/v1${path}`, { credentials: "same-origin" });
      if (!response.ok) {
        const problem = (await response.json().catch(() => ({ detail: "下载失败" }))) as { detail?: string };
        throw new Error(problem.detail || "下载失败");
      }
      const data = await response.blob();
      const href = URL.createObjectURL(data);
      const link = document.createElement("a");
      link.href = href;
      link.download = filename;
      link.click();
      setTimeout(() => URL.revokeObjectURL(href), 1000);
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "下载失败");
    }
  }

  const selectedProof = evidence.some((item) => item.role === "proof");
  const pendingRetest = retests.find((item) => item.status === "pending");

  return (
    <>
      <header className="wb-taskbar">
        <span className="wb-icon-btn" aria-hidden="true"><FileSearch size={16} /></span>
        <div className="wb-task-title">
          <h1>漏洞与证据</h1>
          <span className="wb-task-id">复核队列 · 人工确认后进入报告</span>
        </div>
        <span className="wb-badge run">{findings.filter((item) => item.status === "draft").length} 待复核</span>
        <span className="wb-badge info">{findings.filter((item) => item.status === "confirmed").length} 已确认</span>
        <span className="wb-taskbar-spacer" />
        <select className="wb-select" value={taskId} onChange={(event) => void chooseTask(event.target.value)} aria-label="选择任务">
          <option value="">选择任务</option>
          {tasks.map((item) => <option key={item.id} value={item.id}>{item.title}</option>)}
        </select>
        {taskId && <a className="wb-btn sm ghost" href={`/task/?id=${taskId}`}>打开工作台</a>}
        {taskId && <a className="wb-btn sm ghost" href={`/traffic/?task=${taskId}`}>流量</a>}
        <button className="wb-btn sm" onClick={() => void loadTask(taskId)} aria-label="刷新复核数据"><RefreshCw size={12} />刷新</button>
      </header>

      {error && <div className="wb-error" role="alert">{error}</div>}
      {notice && <div className="wb-notice" role="status">{notice}</div>}

      {!taskId ? (
        <div className="wb-empty">先选择一个任务。漏洞、证据与报告只显示所选任务的数据。</div>
      ) : (
        <div className="wb-find-layout">
          <aside className="wb-find-queue" aria-label="漏洞队列">
            <div className="wb-find-queue-head">
              <div className="wb-summary" style={{ margin: 0 }}>
                <strong>队列</strong>
                <span className="wb-tag">{visibleFindings.length}</span>
              </div>
              <div className="wb-find-filters">
                <select className="wb-select" value={statusFilter} onChange={(event) => setStatusFilter(event.target.value)} aria-label="按状态筛选">
                  <option value="">全部状态</option>
                  <option value="draft">待复核</option>
                  <option value="confirmed">已确认</option>
                  <option value="fixed">已修复</option>
                </select>
                <select className="wb-select" value={severityFilter} onChange={(event) => setSeverityFilter(event.target.value)} aria-label="按严重度筛选">
                  <option value="">全部级别</option>
                  {Object.entries(severityName).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
                </select>
              </div>
            </div>
            {visibleFindings.length === 0 && <p className="wb-empty">还没有符合条件的漏洞线索。</p>}
            {visibleFindings.map((item) => (
              <button
                key={item.id}
                type="button"
                className={`wb-find-item${selected?.id === item.id ? " is-active" : ""}`}
                onClick={() => {
                  setSelected(item);
                  if (window.matchMedia("(max-width: 1000px)").matches) {
                    window.setTimeout(() => detailRef.current?.scrollIntoView({ behavior: "smooth", block: "start" }), 0);
                  }
                }}
              >
                <span className="wb-find-item-top">
                  <strong>{item.title}</strong>
                  <span className={`wb-badge ${severityTone[item.severity] || "ghost"}`}>{severityName[item.severity] || item.severity}</span>
                </span>
                <span className="wb-find-item-meta">{statusName[item.status] || item.status} · {item.location || "未填写位置"}</span>
                <span className="wb-find-item-meta">证据 v{item.evidence_version}{item.cvss ? ` · CVSS ${item.cvss.score.toFixed(1)}` : ""}</span>
              </button>
            ))}
            {canEdit && (
              <details className="wb-find-create">
                <summary><Plus size={12} /> 新建漏洞草稿</summary>
                <div className="wb-find-form">
                  <label className="wb-field span2"><span>标题</span><input value={title} onChange={(event) => setTitle(event.target.value)} placeholder="例如：对象级授权缺失" /></label>
                  <label className="wb-field"><span>漏洞类型</span><input value={vulnType} onChange={(event) => setVulnType(event.target.value)} placeholder="broken_object_level_authorization" /></label>
                  <label className="wb-field"><span>受影响资产</span><select value={assetId} onChange={(event) => setAssetId(event.target.value)}><option value="">选择资产</option>{assets.map((item) => <option key={item.id} value={item.id}>{item.label}</option>)}</select></label>
                  <label className="wb-field span2"><span>位置</span><input value={location} onChange={(event) => setLocation(event.target.value)} placeholder="/api/items/{id}" /></label>
                  <label className="wb-field"><span>严重级别</span><select value={severity} onChange={(event) => setSeverity(event.target.value)}>{Object.entries(severityName).map(([value, label]) => <option key={value} value={value}>{label}</option>)}</select></label>
                  <label className="wb-field span2"><span>前置条件</span><textarea rows={2} value={preconditions} onChange={(event) => setPreconditions(event.target.value)} placeholder="例如：普通用户已登录" /></label>
                  <label className="wb-field span2"><span>影响</span><textarea rows={2} value={impact} onChange={(event) => setImpact(event.target.value)} /></label>
                  <label className="wb-field span2"><span>复现步骤（每行一步）</span><textarea rows={3} value={steps} onChange={(event) => setSteps(event.target.value)} /></label>
                  <label className="wb-field span2"><span>观察结果</span><textarea rows={2} value={observed} onChange={(event) => setObserved(event.target.value)} /></label>
                  <label className="wb-field span2"><span>修复建议</span><textarea rows={2} value={recommendation} onChange={(event) => setRecommendation(event.target.value)} /></label>
                  <button className="wb-btn sm primary span2" aria-label="创建漏洞草稿" disabled={busy || !assetId || !title || !vulnType || !location} onClick={() => void createFinding()}>
                    <Plus size={12} /> 创建草稿
                  </button>
                </div>
              </details>
            )}
          </aside>

          <section className="wb-find-detail" ref={detailRef}>
            {!selected ? (
              <div className="wb-empty">选择左侧一条线索，或新建草稿后绑定真实流量证据。</div>
            ) : (
              <>
                <div className="wb-find-detail-head">
                  <div>
                    <h2>{selected.title}</h2>
                    <p>{selected.location} · 证据版本 {selected.evidence_version} · 报告版本 {selected.report_evidence_version}</p>
                  </div>
                  <span className={`wb-badge ${severityTone[selected.severity] || "ghost"}`}>{severityName[selected.severity] || selected.severity}</span>
                  <span className={`wb-badge ${selected.status === "confirmed" ? "info" : "warn"}`}>{statusName[selected.status] || selected.status}</span>
                  <span className={`wb-badge ${reviewTone[selected.review_state || "not_reviewed"] || "ghost"}`}>
                    {reviewName[selected.review_state || "not_reviewed"] || selected.review_state}
                  </span>
                </div>

                <div className="wb-find-actions">
                  {canReview && selected.status === "draft" && (
                    <button
                      className="wb-btn sm primary"
                      disabled={busy || !selectedProof}
                      title={!selectedProof ? "确认前至少绑定一份 Proof 证据" : undefined}
                      onClick={() => void act(() => api(`/findings/${selected.id}:confirm`, { method: "POST", body: JSON.stringify({ version: selected.version }) }), "漏洞已确认。")}
                    >
                      <Check size={12} /> 确认漏洞
                    </button>
                  )}
                  {selected.status !== "draft" && (
                    <>
                      <button className="wb-btn sm" disabled={busy || Boolean(autoRetestId)} onClick={() => void autoRetest()}>
                        {autoRetestId ? "自动复测中…" : "自动复测"}
                      </button>
                      {canReview && (
                        <button className="wb-btn sm ghost" disabled={busy} onClick={() => void act(() => api(`/findings/${selected.id}/retests`, { method: "POST" }), "复测记录已创建，请采集新的 Verification 流量。")}>
                          创建人工复测
                        </button>
                      )}
                    </>
                  )}
                  {canReview && selected.status !== "draft" && (selected.review_state || "not_reviewed") === "not_reviewed" && (
                    <button
                      className="wb-btn sm"
                      disabled={busy}
                      onClick={() =>
                        void act(
                          () => api(`/findings/${selected.id}/review`, { method: "POST" }),
                          "已派发独立复核方向，等调度器执行。",
                        )
                      }
                    >
                      派发独立复核
                    </button>
                  )}
                  {selected.cvss && <span className="wb-tag">CVSS {selected.cvss.version} · {selected.cvss.score.toFixed(1)}</span>}
                </div>

                <div className="wb-block">
                  <div className="wb-block-head">
                    <h3>独立复核</h3>
                    <span className="wb-tag">{reviews.filter((item) => item.finding_id === selected.id).length}</span>
                  </div>
                  {reviews.filter((item) => item.finding_id === selected.id).length === 0 && (
                    <p className="wb-empty">还没有独立复核。确认后应派发与原始方向不同的复核意图。</p>
                  )}
                  {reviews
                    .filter((item) => item.finding_id === selected.id)
                    .map((item) => (
                      <div className="wb-evidence-row" key={item.id}>
                        <div className="wb-evidence-main">
                          <strong>
                            <span className={`wb-badge ${reviewTone[item.verdict || item.state] || "ghost"}`}>
                              {reviewName[item.verdict || item.state] || item.verdict || item.state}
                            </span>
                            　证据版本 {item.evidence_version}
                          </strong>
                          <span className="wb-cell-dim">
                            复核意图 {item.review_intent_id ? item.review_intent_id.slice(0, 12) : "—"} ·{" "}
                            {new Date(item.created_at).toLocaleString("zh-CN")}
                          </span>
                          {item.verdict === "verified" && (
                            <span className="wb-cell-dim wb-mono">
                              baseline {item.baseline_id?.slice(0, 8) || "—"} · proof {item.proof_id?.slice(0, 8) || "—"} ·
                              control {item.control_id?.slice(0, 8) || "—"}
                            </span>
                          )}
                          {item.note && <span className="wb-cell-dim">{item.note}</span>}
                        </div>
                      </div>
                    ))}
                </div>

                <div className="wb-block">
                  <div className="wb-block-head"><h3>证据</h3><span className="wb-tag">{evidence.length}</span></div>
                  {evidence.length === 0 && <p className="wb-empty">尚无证据。确认前至少需要一份 Proof 流量。</p>}
                  {evidence.map((item, index) => (
                    <div className="wb-evidence-row" key={item.binding_id}>
                      <div className="wb-evidence-main">
                        <strong>{index + 1}. {roleName[item.role] || item.role} · {item.note || "未填写说明"}</strong>
                        <span className="wb-cell-dim">
                          {item.screenshot_sha256
                            ? `浏览器截图 · ${item.metadata.title || item.metadata.url || "页面观察"}`
                            : `${item.metadata.method} ${visibleURL(item.metadata.url || "")} → ${item.metadata.status_code}`}
                        </span>
                        <span className="wb-cell-dim wb-mono">
                          {item.screenshot_sha256
                            ? `截图 ${item.screenshot_sha256.slice(0, 12)}`
                            : `请求 ${item.request_sha256?.slice(0, 12)} · 响应 ${item.response_sha256?.slice(0, 12)}`}
                        </span>
                      </div>
                      {canReview && (
                        <EvidenceEditor
                          role={item.role}
                          note={item.note}
                          position={index}
                          total={evidence.length}
                          busy={busy}
                          onSave={(role, note) => void act(() => api(`/evidence-bindings/${item.binding_id}`, { method: "PATCH", body: JSON.stringify({ role, note }) }), "证据用途与说明已更新。")}
                          onMove={(direction) => {
                            const ids = evidence.map((entry) => entry.binding_id);
                            const at = ids.indexOf(item.binding_id);
                            const next = at + direction;
                            if (at < 0 || next < 0 || next >= ids.length) return;
                            [ids[at], ids[next]] = [ids[next], ids[at]];
                            void act(() => api(`/findings/${selected.id}/evidence-order`, { method: "PUT", body: JSON.stringify({ binding_ids: ids }) }), "证据顺序已更新。");
                          }}
                        />
                      )}
                      <div className="wb-tool-actions">
                        {canReview && !item.screenshot_sha256 && (
                          <button className="wb-btn sm ghost" onClick={() => void download(`/evidence-bindings/${item.binding_id}/body?part=response`, "evidence-response.bin")}>校验并下载</button>
                        )}
                        {canReview && (
                          <button className="wb-btn sm danger" disabled={busy} onClick={() => void act(() => api(`/evidence-bindings/${item.binding_id}`, { method: "DELETE" }), "证据绑定已移除。")}>解除绑定</button>
                        )}
                      </div>
                    </div>
                  ))}

                  {artifacts.length > 0 && (
                    <>
                      <h4 className="wb-find-subhead">非 HTTP 证据</h4>
                      {artifacts.map((item) => (
                        <div className="wb-evidence-row" key={item.id}>
                          <div className="wb-evidence-main">
                            <strong>{item.kind} · {roleName[item.role] || item.role}</strong>
                            <span className="wb-cell-dim">{item.note || "未填写说明"} · {item.media_type} · {item.size_bytes} B</span>
                            <span className="wb-cell-dim wb-mono">SHA-256 {item.sha256.slice(0, 12)}</span>
                          </div>
                          <button className="wb-btn sm ghost" onClick={() => void download(`/artifacts/${item.id}/body`, `${item.kind}.bin`)}>下载并校验</button>
                        </div>
                      ))}
                    </>
                  )}

                  {(canEdit || canReview) && (
                    <div className="wb-find-bind">
                      <h4 className="wb-find-subhead">绑定流量证据</h4>
                      <div className="wb-find-form">
                        <label className="wb-field span2"><span>已记录流量</span>
                          <select value={selectedTraffic} onChange={(event) => setSelectedTraffic(event.target.value)}>
                            <option value="">选择流量</option>
                            {traffic.map((item) => <option key={item.id} value={item.id}>{item.status_code} · {visibleURL(item.url)}</option>)}
                          </select>
                        </label>
                        <label className="wb-field"><span>用途</span>
                          <select value={bindRole} onChange={(event) => setBindRole(event.target.value)}>
                            {Object.entries(roleName).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
                          </select>
                        </label>
                        <label className="wb-field"><span>说明</span><input value={bindNote} onChange={(event) => setBindNote(event.target.value)} placeholder="说明这份流量证明了什么" /></label>
                        <button className="wb-btn sm primary span2" disabled={busy || !selectedTraffic} onClick={() => void bindTraffic()}><Plus size={12} /> 绑定证据</button>
                      </div>
                    </div>
                  )}
                </div>

                <div className="wb-block">
                  <div className="wb-block-head"><h3>复测</h3><span className="wb-tag">{retests.length}</span></div>
                  {retests.length === 0 && <p className="wb-empty">暂无复测记录。</p>}
                  {retests.map((item) => (
                    <div className="wb-evidence-row" key={item.id}>
                      <div className="wb-evidence-main">
                        <strong>{conclusionName[item.conclusion || ""] || "待完成"} · {item.trigger === "auto" ? "自动" : "人工"} · {item.status}</strong>
                        <span className="wb-cell-dim">{new Date(item.created_at).toLocaleString("zh-CN")} · 证据版本 {item.evidence_version}</span>
                        {item.observations?.previous?.status_code !== undefined && <span className="wb-cell-dim">旧观察：HTTP {item.observations.previous.status_code}</span>}
                        {item.observations?.current?.status_code !== undefined && <span className="wb-cell-dim">新观察：HTTP {item.observations.current.status_code}</span>}
                        {item.observations?.rule && <span className="wb-cell-dim">判定：{item.observations.rule}</span>}
                        {item.error && <span className="wb-error-inline">{item.error}</span>}
                        {item.note && <span className="wb-cell-dim">{item.note}</span>}
                      </div>
                    </div>
                  ))}
                  {pendingRetest && canReview && (
                    <div className="wb-find-bind">
                      <h4 className="wb-find-subhead">完成待办复测</h4>
                      <div className="wb-find-form">
                        <label className="wb-field span2"><span>新采集的复测证据</span>
                          <select value={retestEvidence} onChange={(event) => setRetestEvidence(event.target.value)}>
                            <option value="">选择 Verification 证据</option>
                            {evidence.filter((item) => item.role === "verification").map((item) => <option key={item.binding_id} value={item.binding_id}>{item.note || item.snapshot_id}</option>)}
                          </select>
                        </label>
                        <label className="wb-field"><span>结论</span>
                          <select value={retestConclusion} onChange={(event) => setRetestConclusion(event.target.value)}>
                            <option value="inconclusive">暂无法判断</option>
                            <option value="still_vulnerable">仍存在漏洞</option>
                            <option value="fixed">已修复</option>
                          </select>
                        </label>
                        <label className="wb-field"><span>说明</span><input value={retestNote} onChange={(event) => setRetestNote(event.target.value)} /></label>
                        <button
                          className="wb-btn sm primary span2"
                          disabled={busy || !retestEvidence}
                          onClick={() => void act(() => api(`/retests/${pendingRetest.id}:complete`, { method: "POST", body: JSON.stringify({ conclusion: retestConclusion, note: retestNote, binding_ids: [retestEvidence] }) }), "复测结论已记录。")}
                        >
                          保存复测结论
                        </button>
                      </div>
                    </div>
                  )}
                </div>

                <SourceQuotes taskID={taskId} findingID={selected.id} canBind={Boolean(canEdit || canReview)} onChanged={async () => { await loadTask(taskId); await refreshFinding(selected.id); }} />
                <BrowserEvidence taskID={taskId} findingID={selected.id} canBind={Boolean(canEdit || canReview)} canReview={Boolean(canReview)} onChanged={async () => { await loadTask(taskId); await refreshFinding(selected.id); }} />

                <div className="wb-block">
                  <div className="wb-block-head"><h3><FileText size={13} /> 报告</h3>{report && <span className="wb-tag">v{report.version}</span>}{report?.stale && <span className="wb-stale"><AlertTriangle size={11} /> 证据已更新</span>}<span className="wb-spacer" /></div>
                  {report ? (
                    <>
                      <div className="wb-tool-actions" style={{ marginBottom: 8 }}>
                        {!reportEditing && <button className="wb-btn sm" onClick={() => setReportEditing(true)}>编辑正文</button>}
                        {reportEditing && (
                          <>
                            <button className="wb-btn sm primary" disabled={busy} onClick={() => void act(async () => { await api(`/tasks/${taskId}/report`, { method: "PUT", body: JSON.stringify({ body: reportBody, version: report.version, evidence_version: report.current_evidence_version }) }); setReportEditing(false); }, "报告已保存。")}>保存报告</button>
                            <button className="wb-btn sm ghost" onClick={() => { setReportBody(report.body); setReportEditing(false); }}>取消</button>
                          </>
                        )}
                        <span className="wb-spacer" />
                        <button className="wb-btn sm ghost" onClick={() => void download(`/tasks/${taskId}/export?format=markdown`, "tianfa-report.md")}><Download size={12} /> Markdown</button>
                        <button className="wb-btn sm ghost" onClick={() => void download(`/tasks/${taskId}/export?format=json`, "tianfa-report.json")}><Download size={12} /> JSON</button>
                        <button className="wb-btn sm ghost" onClick={() => void download(`/tasks/${taskId}/export?format=md-zip`, "tianfa-evidence.zip")}><Download size={12} /> 证据 ZIP</button>
                      </div>
                      {reportEditing ? (
                        <textarea className="wb-report" style={{ width: "100%", minHeight: 220, resize: "vertical" }} value={reportBody} onChange={(event) => setReportBody(event.target.value)} aria-label="报告正文" />
                      ) : report.body ? (
                        <pre className="wb-report">{report.body}</pre>
                      ) : (
                        <p className="wb-empty">还没有报告正文。确认漏洞后在这里汇总，再导出。</p>
                      )}
                    </>
                  ) : (
                    <p className="wb-empty">报告尚未加载。</p>
                  )}
                </div>
              </>
            )}
          </section>
        </div>
      )}
    </>
  );
}
