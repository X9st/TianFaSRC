"use client";

import { AlertCircle, CheckCircle2, Info, X } from "lucide-react";
import { createContext, useCallback, useContext, useMemo, useState, type ReactNode } from "react";
import { cn } from "./cn";

type ToastTone = "success" | "error" | "info";

type ToastItem = {
  id: number;
  tone: ToastTone;
  title: string;
  description?: string;
};

type ToastApi = {
  toast: (title: string, options?: { tone?: ToastTone; description?: string }) => void;
  success: (title: string, description?: string) => void;
  error: (title: string, description?: string) => void;
  info: (title: string, description?: string) => void;
};

const ToastContext = createContext<ToastApi | null>(null);

let nextToastId = 1;

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([]);

  const dismiss = useCallback((id: number) => {
    setItems((prior) => prior.filter((item) => item.id !== id));
  }, []);

  const push = useCallback(
    (title: string, options?: { tone?: ToastTone; description?: string }) => {
      const id = nextToastId++;
      const tone = options?.tone ?? "info";
      setItems((prior) => [...prior.slice(-3), { id, tone, title, description: options?.description }]);
      window.setTimeout(() => dismiss(id), tone === "error" ? 5000 : 3200);
    },
    [dismiss],
  );

  const api = useMemo<ToastApi>(
    () => ({
      toast: push,
      success: (title, description) => push(title, { tone: "success", description }),
      error: (title, description) => push(title, { tone: "error", description }),
      info: (title, description) => push(title, { tone: "info", description }),
    }),
    [push],
  );

  return (
    <ToastContext.Provider value={api}>
      {children}
      <div
        className="pointer-events-none fixed bottom-10 right-4 z-[90] flex w-[340px] max-w-[calc(100vw-2rem)] flex-col gap-2"
        role="region"
        aria-label="通知消息"
      >
        {items.map((item) => (
          <div
            key={item.id}
            role={item.tone === "error" ? "alert" : "status"}
            className={cn(
              "tf-animate-in pointer-events-auto flex items-start gap-2.5 rounded-xl border px-3.5 py-2.5 backdrop-blur-md",
              "bg-[var(--tf-elevated)] shadow-[var(--tf-shadow-lg)]",
              item.tone === "error" && "border-[var(--tf-danger-border)]",
              item.tone === "success" && "border-[var(--tf-success-border)]",
              item.tone === "info" && "border-[var(--tf-border-strong)]",
            )}
          >
            <span className="mt-0.5 shrink-0">
              {item.tone === "success" && <CheckCircle2 size={15} className="text-[var(--tf-success)]" />}
              {item.tone === "error" && <AlertCircle size={15} className="text-[var(--tf-danger)]" />}
              {item.tone === "info" && <Info size={15} className="text-[var(--tf-info)]" />}
            </span>
            <div className="min-w-0 flex-1">
              <p className="text-[12.5px] font-medium text-[var(--tf-text)]">{item.title}</p>
              {item.description && (
                <p className="mt-0.5 text-[11.5px] leading-relaxed text-[var(--tf-text-secondary)]">
                  {item.description}
                </p>
              )}
            </div>
            <button
              type="button"
              onClick={() => dismiss(item.id)}
              className="rounded p-0.5 text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
              aria-label="关闭通知"
            >
              <X size={13} />
            </button>
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  );
}

export function useToast(): ToastApi {
  const ctx = useContext(ToastContext);
  if (!ctx) {
    return {
      toast: () => {},
      success: () => {},
      error: () => {},
      info: () => {},
    };
  }
  return ctx;
}
