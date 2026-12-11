"use client";

import { X } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { cn } from "./cn";

export function Modal({
  open,
  onClose,
  title,
  description,
  children,
  widthClass = "max-w-[440px]",
}: {
  open: boolean;
  onClose: () => void;
  title: string;
  description?: string;
  children: ReactNode;
  widthClass?: string;
}) {
  useEffect(() => {
    if (!open) return;
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, onClose]);

  if (!open) return null;

  return (
    <div
      className="fixed inset-0 z-[80] flex items-center justify-center bg-[var(--tf-backdrop)] p-4 backdrop-blur-[3px]"
      onClick={onClose}
      role="dialog"
      aria-modal="true"
      aria-label={title}
    >
      <div
        className={cn(
          "tf-animate-in w-full overflow-hidden rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-elevated)] shadow-[var(--tf-shadow-lg)]",
          widthClass,
        )}
        onClick={(event) => event.stopPropagation()}
      >
        <div className="flex items-start justify-between gap-3 border-b border-[var(--tf-border)] px-5 py-4">
          <div className="min-w-0">
            <h3 className="text-[14.5px] font-semibold tracking-[-0.01em] text-[var(--tf-text)]">
              {title}
            </h3>
            {description && (
              <p className="mt-1 text-[12.5px] leading-relaxed text-[var(--tf-text-secondary)]">
                {description}
              </p>
            )}
          </div>
          <button
            type="button"
            onClick={onClose}
            className="rounded-md p-1 text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
            aria-label="关闭"
          >
            <X size={15} />
          </button>
        </div>
        <div className="p-5">{children}</div>
      </div>
    </div>
  );
}

export function ConfirmDialog({
  open,
  title,
  description,
  confirmLabel = "确认",
  cancelLabel = "取消",
  tone = "primary",
  busy = false,
  onConfirm,
  onClose,
}: {
  open: boolean;
  title: string;
  description: string;
  confirmLabel?: string;
  cancelLabel?: string;
  tone?: "primary" | "danger";
  busy?: boolean;
  onConfirm: () => void;
  onClose: () => void;
}) {
  return (
    <Modal open={open} onClose={onClose} title={title} description={description}>
      <div className="flex items-center justify-end gap-2">
        <button
          type="button"
          onClick={onClose}
          disabled={busy}
          className="h-8 rounded-lg border border-[var(--tf-border)] bg-transparent px-3 text-[12.5px] font-medium text-[var(--tf-text-secondary)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)] disabled:opacity-40"
        >
          {cancelLabel}
        </button>
        <button
          type="button"
          onClick={onConfirm}
          disabled={busy}
          className={cn(
            "h-8 rounded-lg px-3.5 text-[12.5px] font-medium transition disabled:opacity-40",
            tone === "danger"
              ? "border border-[var(--tf-danger-border)] bg-[var(--tf-danger-soft)] text-[var(--tf-danger)] hover:bg-[var(--tf-danger)] hover:text-white"
              : "bg-[var(--tf-accent)] text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)]",
          )}
        >
          {busy ? "处理中…" : confirmLabel}
        </button>
      </div>
    </Modal>
  );
}

export function PromptDialog({
  open,
  title,
  description,
  placeholder,
  defaultValue = "",
  confirmLabel = "确认",
  tone = "primary",
  busy = false,
  onSubmit,
  onClose,
}: {
  open: boolean;
  title: string;
  description?: string;
  placeholder?: string;
  defaultValue?: string;
  confirmLabel?: string;
  tone?: "primary" | "danger";
  busy?: boolean;
  onSubmit: (value: string) => void;
  onClose: () => void;
}) {
  const [value, setValue] = useState(defaultValue);

  useEffect(() => {
    if (open) setValue(defaultValue);
  }, [open, defaultValue]);

  function submit() {
    const trimmed = value.trim();
    if (!trimmed || busy) return;
    onSubmit(trimmed);
  }

  return (
    <Modal open={open} onClose={onClose} title={title} description={description}>
      <div className="space-y-4">
        <input
          autoFocus
          value={value}
          onChange={(event) => setValue(event.target.value)}
          onKeyDown={(event) => {
            if (event.key === "Enter" && !event.nativeEvent.isComposing) {
              event.preventDefault();
              submit();
            }
          }}
          placeholder={placeholder}
          className="h-9 w-full rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[13px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent)] focus:ring-2 focus:ring-[var(--tf-accent-soft)]"
        />
        <div className="flex items-center justify-end gap-2">
          <button
            type="button"
            onClick={onClose}
            disabled={busy}
            className="h-8 rounded-lg border border-[var(--tf-border)] px-3 text-[12.5px] font-medium text-[var(--tf-text-secondary)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
          >
            取消
          </button>
          <button
            type="button"
            onClick={submit}
            disabled={busy || !value.trim()}
            className={cn(
              "h-8 rounded-lg px-3.5 text-[12.5px] font-medium transition disabled:opacity-40",
              tone === "danger"
                ? "border border-[var(--tf-danger-border)] bg-[var(--tf-danger-soft)] text-[var(--tf-danger)] hover:bg-[var(--tf-danger)] hover:text-white"
                : "bg-[var(--tf-accent)] text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)]",
            )}
          >
            {busy ? "处理中…" : confirmLabel}
          </button>
        </div>
      </div>
    </Modal>
  );
}
