"use client";

import { Download, FileText, FolderOpen, Loader2, RefreshCw } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { api, redirectToLogin } from "../../lib/api";
import Rail from "./Rail";
import type { ApiUser, Task } from "./types";
import { fmtBytes, fmtRelative } from "./format";

type FileItem = { intent_id: string; name: string; size: number; modified_at: string };
type Preview = { intent_id: string; name: string; size: number; text_preview: string; preview_available: boolean };

export default function Workspace() {
  const [me, setMe] = useState<ApiUser | null>(null);
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [tasks, setTasks] = useState<Task[]>([]);
  const [taskId, setTaskId] = useState("");
  const [files, setFiles] = useState<FileItem[]>([]);
  const [preview, setPreview] = useState<Preview | null>(null);
  const [loading, setLoading] = useState(false);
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
    const params = new URLSearchParams(window.location.search);
    const initial = params.get("task") ?? "";
    if (initial) setTaskId(initial);
  }, []);

  const loadTasks = useCallback(async () => {
    try {
      setTasks(await api<Task[]>("/tasks?limit=100"));
      setError("");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "加载任务失败");
    }
  }, []);

  useEffect(() => {
    void loadTasks();
  }, [loadTasks]);

  const loadFiles = useCallback(async (id: string) => {
    if (!id) {
      setFiles([]);
      return;
    }
    setLoading(true);
    setPreview(null);
    try {
      const list = await api<FileItem[]>(`/tasks/${id}/workspace`);
      setFiles(list);
      setError("");
      if (list.length > 0) {
        const first = list[0];
        api<Preview>(`/tasks/${id}/workspace/${first.intent_id}/${encodeURIComponent(first.name)}`)
          .then(setPreview)
          .catch(() => undefined);
      }
    } catch (cause) {
      setFiles([]);
      setError(cause instanceof Error ? cause.message : "加载文件失败");
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadFiles(taskId);
  }, [taskId, loadFiles]);

  async function open(file: FileItem) {
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      setPreview(await api<Preview>(`/tasks/${taskId}/workspace/${file.intent_id}/${encodeURIComponent(file.name)}`));
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "预览失败");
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

  const isAdmin = me?.role === "admin";
  const canRead = ["admin", "operator", "reviewer"].includes(me?.role ?? "");

  return (
    <div className="wb-root" data-theme={theme}>
      <Rail active="workspace" isAdmin={isAdmin} theme={theme} onToggleTheme={toggleTheme} />

      <div className="wb-main">
        <header className="wb-taskbar">
          <span className="wb-icon-btn" aria-hidden="true">
            <FolderOpen size={17} strokeWidth={1.75} />
          </span>
          <div className="wb-task-title">
            <h1>任务文件</h1>
            <span className="wb-task-id">{files.length} 个文件</span>
          </div>
          <div className="wb-taskbar-spacer" />
          <select className="wb-select" value={taskId} onChange={(event) => setTaskId(event.target.value)} aria-label="选择任务">
            <option value="">选择任务</option>
            {tasks.map((task) => (
              <option key={task.id} value={task.id}>{task.title}</option>
            ))}
          </select>
          <button className="wb-icon-btn" onClick={() => void loadFiles(taskId)} aria-label="刷新" title="刷新">
            <RefreshCw size={15} strokeWidth={1.75} />
          </button>
        </header>

        {error && <div className="wb-error" role="alert">{error}</div>}

        {!canRead ? (
          <div className="wb-empty" style={{ paddingTop: 80 }}>
            当前角色没有任务文件权限。
          </div>
        ) : (
          <div className="wb-ws-split">
            <aside className="wb-ws-list" aria-label="文件列表">
              {loading && <p className="wb-empty"><Loader2 size={15} className="wb-spin" /> 正在加载…</p>}
              {!loading && !taskId && <p className="wb-empty">选择一个任务查看工作区文件。</p>}
              {!loading && taskId && files.length === 0 && <p className="wb-empty">该任务还没有工作区文件。</p>}

              {files.map((file) => (
                <button
                  className={`wb-ws-row${preview?.name === file.name && preview?.intent_id === file.intent_id ? " is-active" : ""}`}
                  key={`${file.intent_id}/${file.name}`}
                  onClick={() => void open(file)}
                >
                  <FileText size={15} className="wb-ws-ico" />
                  <span className="wb-ws-main">
                    <span className="wb-ws-name">{file.name}</span>
                    <span className="wb-ws-sub">
                      方向 {file.intent_id.slice(0, 8)} · {fmtBytes(file.size)} · {fmtRelative(file.modified_at)}
                    </span>
                  </span>
                </button>
              ))}
            </aside>

            <section className="wb-ws-preview" aria-label="文件预览">
              {!preview && <p className="wb-empty" style={{ paddingTop: 72 }}>选择左侧文件查看内容。</p>}
              {preview && (
                <>
                  <div className="wb-ws-preview-head">
                    <span className="wb-ws-preview-name">{preview.name}</span>
                    <span className="wb-cell-dim">{fmtBytes(preview.size)}</span>
                    <span className="wb-spacer" />
                    <a
                      className="wb-btn sm ghost"
                      href={`/api/v1/tasks/${taskId}/workspace/${preview.intent_id}/${encodeURIComponent(preview.name)}?download=1`}
                    >
                      <Download size={12} /> 下载
                    </a>
                  </div>
                  {preview.preview_available ? (
                    <pre className="wb-ws-content">{preview.text_preview}</pre>
                  ) : (
                    <p className="wb-empty" style={{ padding: "40px 16px" }}>
                      二进制或空文件不提供文本预览，可下载后查看。
                    </p>
                  )}
                </>
              )}
            </section>
          </div>
        )}

        <footer className="wb-statusbar">
          <span className="wb-item"><span className="wb-mono">{files.length}</span> 个文件</span>
          <span className="wb-sep" />
          <span className="wb-item">按方向归集</span>
          <span className="wb-spacer" />
          <span className="wb-item">预览只读</span>
        </footer>
      </div>
    </div>
  );
}
