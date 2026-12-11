"use client";

import { useCallback, useEffect, useRef, useState } from "react";

import { api } from "@/lib/api";

type Frame = {
  image: string;
  width: number;
  height: number;
  url: string;
  title: string;
  taken_over: boolean;
  at: string;
};

type TakeoverState = {
  ok: boolean;
  taken_over?: boolean;
  release_at?: string;
  url?: string;
};

const POLL_MS = 700;

// BrowserTakeoverView lets an operator drive the worker's page when automation
// cannot get past a login. Frames are a view, never evidence: nothing here is
// stored, and the clicks replay into the same page the worker was using.
export default function BrowserTakeoverView({ taskId }: { taskId: string }) {
  const [active, setActive] = useState(false);
  const [frame, setFrame] = useState<Frame | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [text, setText] = useState("");
  const imgRef = useRef<HTMLImageElement | null>(null);

  const post = useCallback(
    async <T,>(action: string, body: unknown = {}): Promise<T> =>
      api<T>(`/tasks/${encodeURIComponent(taskId)}/browser:${action}`, {
        method: "POST",
        body: JSON.stringify(body),
      }),
    [taskId],
  );

  useEffect(() => {
    if (!active) return;
    let stopped = false;
    let timer: ReturnType<typeof setTimeout>;

    const tick = async () => {
      try {
        const next = await post<Frame>("frame");
        if (stopped) return;
        setFrame(next);
        setError("");
        if (!next.taken_over) {
          // The daemon dropped the takeover (expired or the session closed).
          setActive(false);
          return;
        }
      } catch (cause) {
        if (stopped) return;
        setError(cause instanceof Error ? cause.message : "读取画面失败");
      }
      if (!stopped) timer = setTimeout(tick, POLL_MS);
    };
    void tick();
    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }, [active, post]);

  const takeover = async () => {
    setBusy(true);
    try {
      await post<TakeoverState>("takeover", { minutes: 15 });
      setActive(true);
      setError("");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "接管失败");
    } finally {
      setBusy(false);
    }
  };

  const release = async () => {
    setBusy(true);
    try {
      await post<TakeoverState>("release");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "交还失败");
    } finally {
      setActive(false);
      setFrame(null);
      setBusy(false);
    }
  };

  const send = async (events: unknown[]) => {
    try {
      await post("input", { events });
      setError("");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "输入失败");
    }
  };

  const click = (event: React.MouseEvent<HTMLImageElement>) => {
    if (!active || !frame || !imgRef.current) return;
    const rect = imgRef.current.getBoundingClientRect();
    if (rect.width === 0 || rect.height === 0) return;
    const x = ((event.clientX - rect.left) / rect.width) * frame.width;
    const y = ((event.clientY - rect.top) / rect.height) * frame.height;
    void send([{ type: "click", x: Math.round(x), y: Math.round(y) }]);
  };

  const submitText = async (key?: string) => {
    const events: unknown[] = [];
    if (text.trim() !== "") events.push({ type: "text", text });
    if (key) events.push({ type: "key", key });
    if (events.length === 0) return;
    setText("");
    await send(events);
  };

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden">
      <div className="flex h-11 shrink-0 items-center gap-3 border-b border-[var(--tf-border)] px-4">
        <span className="text-[12.5px] font-medium text-[var(--tf-text)]">共享浏览器</span>
        <span className="text-[11.5px] text-[var(--tf-text-muted)]">
          {active ? "已接管：Worker 的浏览器动作会被拒绝" : "未接管：画面只读，点击不会下发"}
        </span>
        <div className="flex-1" />
        {active ? (
          <button
            type="button"
            onClick={() => void release()}
            disabled={busy}
            className="rounded-md border border-[var(--tf-border)] px-3 py-1.5 text-[12px] text-[var(--tf-text)] hover:bg-[var(--tf-hover)] disabled:opacity-50"
          >
            交还
          </button>
        ) : (
          <button
            type="button"
            onClick={() => void takeover()}
            disabled={busy}
            className="rounded-md bg-[var(--tf-accent)] px-3 py-1.5 text-[12px] font-medium text-[var(--tf-accent-fg)] disabled:opacity-50"
          >
            接管
          </button>
        )}
      </div>

      {error !== "" && (
        <div className="shrink-0 border-b border-[var(--tf-border)] bg-[var(--tf-danger-surface,var(--tf-hover))] px-4 py-2 text-[12px] text-[var(--tf-text)]">
          {error}
        </div>
      )}

      <div className="min-h-0 flex-1 overflow-auto p-4">
        {frame?.image ? (
          <div className="mx-auto w-full max-w-[1200px]">
            <div className="mb-2 flex items-center gap-2 text-[11.5px] text-[var(--tf-text-muted)]">
              <span className="tf-mono truncate">{frame.title || frame.url}</span>
              <span className="shrink-0">
                {frame.width}×{frame.height}
              </span>
            </div>
            {/* eslint-disable-next-line @next/next/no-img-element */}
            <img
              ref={imgRef}
              src={`data:image/jpeg;base64,${frame.image}`}
              alt="共享浏览器当前画面"
              onClick={click}
              className={`w-full rounded-md border border-[var(--tf-border)] ${
                active ? "cursor-crosshair" : "cursor-default opacity-90"
              }`}
              draggable={false}
            />
          </div>
        ) : (
          <div className="mx-auto mt-16 max-w-[560px] text-center text-[12.5px] leading-relaxed text-[var(--tf-text-muted)]">
            <p>还没有可接管的浏览器会话。</p>
            <p className="mt-2">
              先让 Worker 打开一次页面（`browser.run`），会话建立后再回到这里接管登录。
            </p>
          </div>
        )}
      </div>

      {active && (
        <div className="shrink-0 border-t border-[var(--tf-border)] px-4 py-2.5">
          <div className="flex items-center gap-2">
            <input
              value={text}
              onChange={(event) => setText(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === "Enter") {
                  event.preventDefault();
                  void submitText("Enter");
                }
              }}
              placeholder="输入文本后回车；点击画面可聚焦输入框、提交按钮"
              className="min-w-0 flex-1 rounded-md border border-[var(--tf-border)] bg-transparent px-2.5 py-1.5 text-[12.5px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent)]"
            />
            <button
              type="button"
              onClick={() => void submitText("Enter")}
              className="rounded-md border border-[var(--tf-border)] px-2.5 py-1.5 text-[12px] hover:bg-[var(--tf-hover)]"
            >
              回车
            </button>
            <button
              type="button"
              onClick={() => void submitText("Tab")}
              className="rounded-md border border-[var(--tf-border)] px-2.5 py-1.5 text-[12px] hover:bg-[var(--tf-hover)]"
            >
              Tab
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
