"use client";

import { Component, type ErrorInfo, type ReactNode, useEffect } from "react";

// Post browser-side failures to the server so a broken page is visible in the
// operator log instead of only in the user's console.
function report(message: string, stack?: string) {
  if (!message) return;
  try {
    void fetch("/api/v1/client-errors", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ message, stack: stack ?? "", route: window.location.pathname }),
      keepalive: true,
    });
  } catch {
    // Reporting must never break the page.
  }
}

export function ClientErrorReporter() {
  useEffect(() => {
    const onError = (event: ErrorEvent) => report(event.message || "window.onerror", event.error?.stack);
    const onRejection = (event: PromiseRejectionEvent) => {
      const reason = event.reason;
      report(typeof reason === "string" ? reason : reason?.message || "unhandledrejection", reason?.stack);
    };
    window.addEventListener("error", onError);
    window.addEventListener("unhandledrejection", onRejection);
    return () => {
      window.removeEventListener("error", onError);
      window.removeEventListener("unhandledrejection", onRejection);
    };
  }, []);
  return null;
}

type BoundaryState = { failed: boolean };

export class ErrorBoundary extends Component<{ children: ReactNode }, BoundaryState> {
  state: BoundaryState = { failed: false };

  static getDerivedStateFromError(): BoundaryState {
    return { failed: true };
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    report(error.message, `${error.stack ?? ""}\n${info.componentStack ?? ""}`);
  }

  render() {
    if (this.state.failed) {
      return (
        <div className="flex min-h-[60vh] items-center justify-center p-6">
          <div className="max-w-md rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-6 text-center">
            <p className="text-[14px] font-medium text-[var(--tf-text)]">页面出错了</p>
            <p className="mt-2 text-[12.5px] text-[var(--tf-text-muted)]">
              错误已自动上报。可以刷新重试；如果反复出现，请把当前操作告诉管理员。
            </p>
            <button
              type="button"
              onClick={() => window.location.reload()}
              className="mt-4 rounded-xl bg-[var(--tf-accent)] px-4 py-2 text-[12.5px] font-medium text-[var(--tf-on-accent)]"
            >
              刷新页面
            </button>
          </div>
        </div>
      );
    }
    return this.props.children;
  }
}
