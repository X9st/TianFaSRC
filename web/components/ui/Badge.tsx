"use client";

import type { ReactNode } from "react";
import { cn } from "./cn";

export type BadgeTone = "neutral" | "accent" | "success" | "warn" | "danger" | "info" | "planner";

const toneStyles: Record<BadgeTone, string> = {
  neutral:
    "bg-[var(--tf-hover)] text-[var(--tf-text-secondary)] border-[var(--tf-border)]",
  accent:
    "bg-[var(--tf-accent-soft)] text-[var(--tf-accent)] border-[var(--tf-accent-border)]",
  success:
    "bg-[var(--tf-success-soft)] text-[var(--tf-success)] border-[var(--tf-success-border)]",
  warn:
    "bg-[var(--tf-warn-soft)] text-[var(--tf-warn)] border-[var(--tf-warn-border)]",
  danger:
    "bg-[var(--tf-danger-soft)] text-[var(--tf-danger)] border-[var(--tf-danger-border)]",
  info:
    "bg-[var(--tf-info-soft)] text-[var(--tf-info)] border-[var(--tf-info-border)]",
  planner:
    "bg-[var(--tf-planner-soft)] text-[var(--tf-planner)] border-[var(--tf-planner-border)]",
};

export function Badge({
  tone = "neutral",
  dot,
  pulse,
  className,
  children,
}: {
  tone?: BadgeTone;
  dot?: boolean;
  pulse?: boolean;
  className?: string;
  children: ReactNode;
}) {
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 rounded-md border px-2 py-0.5 text-[11px] font-medium leading-4 whitespace-nowrap tabular-nums",
        toneStyles[tone],
        className,
      )}
    >
      {dot && (
        <span
          className={cn(
            "h-1.5 w-1.5 rounded-full bg-current",
            pulse && "tf-pulse-dot",
          )}
        />
      )}
      {children}
    </span>
  );
}

export function Kbd({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <kbd
      className={cn(
        "tf-mono inline-flex items-center justify-center rounded border border-[var(--tf-border-strong)] bg-[var(--tf-surface-2)] px-1.5 py-0.5 text-[10px] font-medium leading-none text-[var(--tf-text-muted)] shadow-[inset_0_-1px_0_rgba(0,0,0,0.2)]",
        className,
      )}
    >
      {children}
    </kbd>
  );
}
