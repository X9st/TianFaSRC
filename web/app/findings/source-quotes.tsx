"use client";

import { useEffect, useState } from "react";
import { api } from "../../lib/api";

type Snapshot = { id: string; label: string; file_count: number };
type SourceFile = { path: string; language: string; line_count: number };
type Quote = { id: string; path: string; start_line: number; end_line: number; snapshot_id: string; file_sha256: string; excerpt_sha256: string; excerpt: string; note: string };

export default function SourceQuotes({taskID, findingID, canBind, onChanged}: {taskID:string; findingID:string; canBind:boolean; onChanged:()=>Promise<void>}) {
  const [snapshots,setSnapshots]=useState<Snapshot[]>([]);
  const [snapshotID,setSnapshotID]=useState("");
  const [files,setFiles]=useState<SourceFile[]>([]);
  const [path,setPath]=useState("");
  const [startLine,setStartLine]=useState(1);
  const [endLine,setEndLine]=useState(1);
  const [note,setNote]=useState("");
  const [quotes,setQuotes]=useState<Quote[]>([]);
  const [busy,setBusy]=useState(false);
  const [error,setError]=useState("");

  useEffect(()=>{let active=true;void Promise.all([api<Snapshot[]>(`/tasks/${taskID}/source-snapshots`),api<Quote[]>(`/findings/${findingID}/source-quotes`)]).then(([nextSnapshots,nextQuotes])=>{if(active){setSnapshots(nextSnapshots);setQuotes(nextQuotes);setSnapshotID("");setFiles([]);setPath("");}}).catch((cause)=>{if(active)setError(cause instanceof Error?cause.message:"源码引用加载失败")});return()=>{active=false}},[taskID,findingID]);
  useEffect(()=>{let active=true;if(!snapshotID){setFiles([]);return()=>{active=false}};void api<SourceFile[]>(`/tasks/${taskID}/source-snapshots/${snapshotID}/files`).then((next)=>{if(active){setFiles(next);setPath("")}}).catch((cause)=>{if(active)setError(cause instanceof Error?cause.message:"源码文件加载失败")});return()=>{active=false}},[taskID,snapshotID]);

  async function bind(event?:React.FormEvent){event?.preventDefault();if(!snapshotID||!path||busy)return;setBusy(true);setError("");try{
    await api(`/findings/${findingID}/source-quotes`,{method:"POST",body:JSON.stringify({snapshot_id:snapshotID,path,start_line:startLine,end_line:endLine,note})});
    setQuotes(await api<Quote[]>(`/findings/${findingID}/source-quotes`));setNote("");await onChanged();
  }catch(cause){setError(cause instanceof Error?cause.message:"绑定源码引用失败")}finally{setBusy(false)}}

  return <section className="wb-block">
    <div className="wb-block-head"><h3>源码引用</h3><span className="wb-tag">{quotes.length}</span></div>
    <p className="wb-form-hint">引用快照中的精确行号和 SHA-256。代码引用是辅助证据，确认漏洞仍需要真实流量证明。</p>
    {error&&<div className="wb-error" role="alert">{error}</div>}
    {quotes.map((quote)=><div className="wb-evidence-row" key={quote.id}><div className="wb-evidence-main"><strong>{quote.path}:{quote.start_line}-{quote.end_line}</strong><span className="wb-cell-dim">快照 {quote.snapshot_id} · 文件 SHA-256 {quote.file_sha256.slice(0,12)}</span><span className="wb-cell-dim">摘录 SHA-256 {quote.excerpt_sha256.slice(0,12)}</span>{quote.note&&<span className="wb-cell-dim">{quote.note}</span>}<pre className="wb-code" style={{whiteSpace:"pre-wrap",overflowWrap:"anywhere",overflowX:"auto",marginTop:6}}>{quote.excerpt}</pre></div></div>)}
    {!quotes.length&&<p className="wb-empty">尚无源码引用。</p>}
    {canBind&&<div className="wb-find-bind">
      <h4 className="wb-find-subhead">绑定源码行号</h4>
      <div className="wb-find-form">
      <label className="wb-field span2"><span>源码快照</span><select required value={snapshotID} onChange={(event)=>setSnapshotID(event.target.value)}><option value="">选择快照</option>{snapshots.map((item)=><option key={item.id} value={item.id}>{item.label} · {item.file_count} 个文件</option>)}</select></label>
      <label className="wb-field span2"><span>文件</span><select required value={path} onChange={(event)=>{setPath(event.target.value);setStartLine(1);setEndLine(1)}}><option value="">选择文件</option>{files.map((item)=><option key={item.path} value={item.path}>{item.path} · {item.line_count} 行</option>)}</select></label>
      <label className="wb-field"><span>起始行</span><input type="number" min={1} max={files.find((item)=>item.path===path)?.line_count||1} value={startLine} onChange={(event)=>setStartLine(Number(event.target.value))} required /></label>
      <label className="wb-field"><span>结束行</span><input type="number" min={startLine} max={Math.min(startLine+199,files.find((item)=>item.path===path)?.line_count||startLine)} value={endLine} onChange={(event)=>setEndLine(Number(event.target.value))} required /></label>
      <label className="wb-field span2"><span>说明</span><input value={note} onChange={(event)=>setNote(event.target.value)} maxLength={4000} placeholder="说明代码与已观察行为的关系" /></label>
      <button className="wb-btn sm primary span2" disabled={busy||!path||endLine<startLine} onClick={()=>void bind()}>绑定源码引用</button>
      </div>
    </div>}
  </section>;
}
