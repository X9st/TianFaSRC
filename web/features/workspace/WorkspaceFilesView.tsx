"use client";

import { Download, FileText, FolderOpen, RefreshCw } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { api } from "@/lib/api";
import type { Task } from "@/components/wb/types";
import { fmtBytes, fmtRelative } from "@/components/wb/format";
import { AppShell } from "@/components/layout/AppShell";
import { cn } from "@/components/ui/cn";
import { Skeleton } from "@/components/ui/Skeleton";

type FileItem = { intent_id: string; name: string; size: number; modified_at: string };
type Preview = { intent_id: string; name: string; size: number; text_preview: string; preview_available: boolean };

export default function WorkspaceFilesView() {
  const [tasks, setTasks] = useState<Task[]>([]);
  const [taskId, setTaskId] = useState("");
  const [files, setFiles] = useState<FileItem[]>([]);
  const [preview, setPreview] = useState<Preview | null>(null);
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    api<Task[]>("/tasks?limit=100").then(setTasks).catch(() => {});
    const initial = new URLSearchParams(window.location.search).get("task") ?? "";
    if (initial) setTaskId(initial);
  }, []);

  const loadFiles = useCallback(async (id: string) => {
    if (!id) {
      setFiles([]);
      setPreview(null);
      return;
    }
    setLoading(true);
    setPreview(null);
    try {
      const list = await api<FileItem[]>(`/tasks/${id}/workspace`);
      setFiles(list);
      if (list.length > 0) {
        const first = list[0];
        api<Preview>(`/tasks/${id}/workspace/${first.intent_id}/${encodeURIComponent(first.name)}`)
          .then(setPreview)
          .catch(() => {});
      }
    } catch {
      setFiles([]);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadFiles(taskId);
  }, [taskId, loadFiles]);

  async function open(file: FileItem) {
    try {
      setPreview(await api<Preview>(`/tasks/${taskId}/workspace/${file.intent_id}/${encodeURIComponent(file.name)}`));
    } catch {
      /* handled silently */
    }
  }

  return (
    <AppShell
      active="workspace"
      title="任务文件"
      subtitle={`${files.length} FILES`}
      icon={<FolderOpen size={16} />}
      headerActions={
        <div className="flex items-center gap-2">
          <select
            value={taskId}
            onChange={(e) => setTaskId(e.target.value)}
            aria-label="选择任务"
            className="h-7.5 max-w-[220px] rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-2.5 text-[12px] text-[var(--tf-text)]"
          >
            <option value="">选择任务</option>
            {tasks.map((t) => (
              <option key={t.id} value={t.id}>
                {t.title}
              </option>
            ))}
          </select>
          <button
            type="button"
            onClick={() => void loadFiles(taskId)}
            title="刷新"
            className="flex h-7.5 w-7.5 items-center justify-center rounded-lg border border-[var(--tf-border)] text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
          >
            <RefreshCw size={13} />
          </button>
        </div>
      }
      footerLeft={
        <>
          <span className="tf-mono tabular-nums">{files.length} 个文件</span>
          <span className="h-3 w-px bg-[var(--tf-border)]" />
          <span>按方向隔离归集</span>
        </>
      }
      footerRight={<span>只读预览</span>}
    >
      {({ user }) => {
        const canRead = ["admin", "operator", "reviewer"].includes(user?.role ?? "");
        if (user && !canRead) {
          return (
            <div className="flex h-full items-center justify-center text-[13px] text-[var(--tf-text-muted)]">
              当前角色没有任务工作区文件访问权限
            </div>
          );
        }
        return (
          <div className="flex h-full min-h-0">
            <aside className="w-[340px] shrink-0 overflow-y-auto border-r border-[var(--tf-border)] bg-[var(--tf-surface)]/50 p-2.5">
              {loading ? (
                <div className="space-y-2 p-1">
                  <Skeleton className="h-12 w-full" />
                  <Skeleton className="h-12 w-full" />
                </div>
              ) : !taskId ? (
                <p className="py-12 text-center text-[12.5px] text-[var(--tf-text-muted)]">
                  在右上角选择一个任务查看工作区文件
                </p>
              ) : files.length === 0 ? (
                <p className="py-12 text-center text-[12.5px] text-[var(--tf-text-muted)]">
                  该任务暂无工作区文件
                </p>
              ) : (
                <div className="space-y-1">
                  {files.map((file) => {
                    const active = preview?.name === file.name && preview?.intent_id === file.intent_id;
                    return (
                      <button
                        key={`${file.intent_id}/${file.name}`}
                        type="button"
                        onClick={() => void open(file)}
                        className={cn(
                          "flex w-full items-start gap-2.5 rounded-xl border px-3 py-2 text-left transition",
                          active
                            ? "border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)]"
                            : "border-transparent hover:bg-[var(--tf-hover)]",
                        )}
                      >
                        <FileText size={14} className="mt-0.5 shrink-0 text-[var(--tf-text-muted)]" />
                        <div className="min-w-0 flex-1">
                          <div className="tf-mono truncate text-[12.5px] font-medium text-[var(--tf-text)]">
                            {file.name}
                          </div>
                          <div className="tf-mono mt-0.5 text-[10.5px] text-[var(--tf-text-muted)] tabular-nums">
                            方向 {file.intent_id.slice(0, 8)} · {fmtBytes(file.size)} · {fmtRelative(file.modified_at)}
                          </div>
                        </div>
                      </button>
                    );
                  })}
                </div>
              )}
            </aside>

            <section className="min-w-0 flex-1 overflow-y-auto p-6">
              {!preview ? (
                <div className="flex h-full items-center justify-center text-[13px] text-[var(--tf-text-muted)]">
                  选择左侧文件查看预览
                </div>
              ) : (
                <div className="mx-auto max-w-[900px] space-y-4">
                  <div className="flex items-center justify-between rounded-xl border border-[var(--tf-border)] bg-[var(--tf-surface)] px-4 py-2.5">
                    <div className="flex items-center gap-2.5">
                      <span className="tf-mono text-[13px] font-semibold text-[var(--tf-text)]">{preview.name}</span>
                      <span className="tf-mono text-[11.5px] text-[var(--tf-text-muted)] tabular-nums">
                        {fmtBytes(preview.size)}
                      </span>
                    </div>
                    <a
                      href={`/api/v1/tasks/${taskId}/workspace/${preview.intent_id}/${encodeURIComponent(preview.name)}?download=1`}
                      className="inline-flex h-7.5 items-center gap-1.5 rounded-lg border border-[var(--tf-border-strong)] px-3 text-[12px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
                    >
                      <Download size={12} /> 下载
                    </a>
                  </div>

                  {preview.preview_available ? (
                    <pre className="tf-mono overflow-auto whitespace-pre-wrap break-words rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5 text-[12px] leading-relaxed text-[var(--tf-text-secondary)]">
                      {preview.text_preview}
                    </pre>
                  ) : (
                    <div className="rounded-2xl border border-dashed border-[var(--tf-border)] py-14 text-center text-[13px] text-[var(--tf-text-muted)]">
                      二进制或空文件不提供文本预览，请点击右上角下载查看。
                    </div>
                  )}
                </div>
              )}
            </section>
          </div>
        );
      }}
    </AppShell>
  );
}
