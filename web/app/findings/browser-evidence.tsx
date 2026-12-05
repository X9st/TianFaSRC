"use client";

import { useEffect, useState } from "react";
import { api } from "../../lib/api";

type Observation = { id: string; url: string; title: string; screenshot_sha256?: string; captured_at: string; tool_call_id: string };
type Evidence = { binding_id: string; snapshot_id: string; screenshot_sha256?: string; role: string; note: string; captured_at: string; metadata: { url?: string; title?: string; type?: string } };

export default function BrowserEvidence({ taskID, findingID, canBind, canReview, onChanged }: { taskID: string; findingID: string; canBind: boolean; canReview: boolean; onChanged: () => Promise<void> }) {
  const [observations, setObservations] = useState<Observation[]>([]);
  const [evidence, setEvidence] = useState<Evidence[]>([]);
  const [selected, setSelected] = useState("");
  const [role, setRole] = useState("supporting");
  const [note, setNote] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function refresh() {
    const [observed, bound] = await Promise.all([
      api<Observation[]>(`/browser-observations?task_id=${encodeURIComponent(taskID)}`),
      api<Evidence[]>(`/findings/${findingID}/evidence`),
    ]);
    setObservations(observed.filter((item) => Boolean(item.screenshot_sha256)));
    setEvidence(bound.filter((item) => Boolean(item.screenshot_sha256)));
  }
  useEffect(() => { void refresh().catch((cause) => setError(cause instanceof Error ? cause.message : "加载浏览器证据失败")); }, [taskID, findingID]);
  async function bind(event?: React.FormEvent) {
    event?.preventDefault();
    if (!selected) return;
    setBusy(true); setError("");
    try {
      await api(`/findings/${findingID}/evidence`, { method: "POST", body: JSON.stringify({ browser_observation_id: selected, role, note }) });
      setSelected(""); setNote("");
      await refresh();
      await onChanged();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "绑定截图失败");
    } finally { setBusy(false); }
  }
  return <section className="wb-block">
    <div className="wb-block-head"><h3>浏览器截图证据</h3></div>
    <p className="wb-form-hint">Worker 截图按任务隔离保存。绑定后截图成为可校验的 Finding 证据，并进入报告导出。</p>
    {error && <div role="alert" className="wb-error">{error}</div>}
    {canBind && <div className="wb-find-bind">
      <div className="wb-find-form">
      <label className="wb-field span2"><span>选择截图</span><select required value={selected} onChange={(event) => setSelected(event.target.value)}>
        <option value="">选择浏览器观察</option>
        {observations.map((item) => <option key={item.id} value={item.id}>{new Date(item.captured_at).toLocaleString("zh-CN")} · {item.title || item.url}</option>)}
      </select></label>
      <label className="wb-field"><span>用途</span><select value={role} onChange={(event) => setRole(event.target.value)}><option value="supporting">辅助</option><option value="proof">漏洞证明</option><option value="baseline">基线</option><option value="verification">复测</option></select></label>
      <label className="wb-field"><span>说明</span><input value={note} onChange={(event) => setNote(event.target.value)} placeholder="说明截图能证明什么" /></label>
      <button type="button" className="wb-btn sm primary span2" disabled={busy || !selected} onClick={() => void bind()}>绑定截图</button>
      </div>
    </div>}
    {evidence.map((item) => <div className="wb-evidence-row" key={item.binding_id}>
      <div className="wb-evidence-main">
        <strong>{item.role} · {item.note || item.metadata.title || "浏览器截图"}</strong>
        <span className="wb-cell-dim">{item.metadata.url} · SHA-256 {item.screenshot_sha256?.slice(0, 16)}…</span>
        {canReview && <><img src={`/api/v1/evidence-bindings/${item.binding_id}/body?part=screenshot`} alt={item.note || "浏览器证据截图"} style={{ maxWidth: "100%", borderRadius: 8, marginTop: 8 }} /><a className="wb-btn sm ghost" href={`/api/v1/evidence-bindings/${item.binding_id}/body?part=screenshot`} download={`tianfa-${item.snapshot_id}.png`}>下载原始 PNG</a></>}
      </div>
    </div>)}{!evidence.length && <p className="wb-empty">此漏洞尚未绑定浏览器截图。</p>}
  </section>;
}
