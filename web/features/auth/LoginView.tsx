"use client";

import { ArrowRight, Loader2, LockKeyhole, ShieldCheck } from "lucide-react";
import { useState } from "react";
import { api } from "@/lib/api";
import type { ApiUser } from "@/components/wb/types";

export default function LoginView() {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    if (busy) return;
    setBusy(true);
    setError("");
    try {
      await api<ApiUser>("/auth/login", {
        method: "POST",
        body: JSON.stringify({ email: email.trim(), password }),
      });
      const next = new URLSearchParams(window.location.search).get("next") || "/";
      window.location.href = next.startsWith("/") && !next.startsWith("//") ? next : "/";
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "登录失败，请检查邮箱与密码");
      setBusy(false);
    }
  }

  return (
    <div className="tf-shell relative flex min-h-screen items-center justify-center overflow-hidden p-6">
      {/* Subtle Linear-style ambient top glow */}
      <div
        aria-hidden="true"
        className="pointer-events-none absolute -top-40 left-1/2 h-[420px] w-[720px] -translate-x-1/2 rounded-full opacity-20 blur-[120px]"
        style={{ background: "radial-gradient(circle, var(--tf-accent), transparent 70%)" }}
      />

      <div className="tf-animate-in relative z-10 grid w-full max-w-[880px] overflow-hidden rounded-2xl border border-[var(--tf-border-strong)] bg-[var(--tf-surface)] shadow-[var(--tf-shadow-lg)] md:grid-cols-[1.05fr_0.95fr]">
        {/* Brand Panel */}
        <aside className="flex flex-col justify-between border-b border-[var(--tf-border)] bg-[var(--tf-surface-2)]/60 p-8 md:border-r md:border-b-0 md:p-10">
          <div>
            <div className="mb-6 flex h-12 w-12 items-center justify-center rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-elevated)] shadow-[var(--tf-highlight)]">
              <img src="/logo.png" alt="天罚" width={28} height={28} className="h-7 w-7 object-contain" />
            </div>

            <div className="tf-mono text-[10px] font-semibold tracking-[0.22em] text-[var(--tf-accent)] uppercase">
              Authorized Vulnerability Discovery
            </div>
            <h1 className="mt-2 text-[26px] font-semibold tracking-tight text-[var(--tf-text)]">
              天罚 · TianFa
            </h1>
            <p className="mt-2 text-[13px] leading-relaxed text-[var(--tf-text-secondary)]">
              面向授权安全团队的自主漏洞挖掘平台。方向由目标驱动，证据可回放到原始字节。
            </p>

            <ul className="mt-7 space-y-3 text-[12.5px] text-[var(--tf-text-secondary)]">
              {[
                "Scope 在连接前双重校验，越界与超额由服务端硬拦截",
                "双图血缘隔离客观资产与模型推理，结论绑定真实观察",
                "独立复核与人工确认闭环，确认后进入正式报告",
              ].map((line) => (
                <li key={line} className="flex items-start gap-2.5">
                  <ShieldCheck size={14} className="mt-0.5 shrink-0 text-[var(--tf-accent)]" />
                  <span className="leading-relaxed">{line}</span>
                </li>
              ))}
            </ul>
          </div>

          <p className="mt-8 text-[11px] text-[var(--tf-text-muted)]">
            仅用于已获得书面授权的目标测试 · 会话有效期 8 小时
          </p>
        </aside>

        {/* Form Panel */}
        <form onSubmit={(e) => void submit(e)} className="flex flex-col justify-center p-8 md:p-10">
          <h2 className="text-[18px] font-semibold tracking-[-0.01em] text-[var(--tf-text)]">
            登录控制台
          </h2>
          <p className="mt-1 text-[12.5px] text-[var(--tf-text-secondary)]">
            使用管理员初始化或组织分配的账号进入工作台。
          </p>

          {error && (
            <div
              role="alert"
              className="mt-4 rounded-xl border border-[var(--tf-danger-border)] bg-[var(--tf-danger-soft)] px-3.5 py-2.5 text-[12.5px] text-[var(--tf-danger)]"
            >
              {error}
            </div>
          )}

          <div className="mt-6 space-y-4">
            <label className="block space-y-1.5">
              <span className="text-[12px] font-medium text-[var(--tf-text-secondary)]">邮箱</span>
              <input
                type="email"
                autoComplete="username"
                required
                autoFocus
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                placeholder="admin@example.com"
                className="h-10 w-full rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3.5 text-[13px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent)] focus:ring-2 focus:ring-[var(--tf-accent-soft)]"
              />
            </label>

            <label className="block space-y-1.5">
              <span className="text-[12px] font-medium text-[var(--tf-text-secondary)]">密码</span>
              <input
                type="password"
                autoComplete="current-password"
                required
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                placeholder="••••••••••••"
                className="h-10 w-full rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3.5 text-[13px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent)] focus:ring-2 focus:ring-[var(--tf-accent-soft)]"
              />
            </label>
          </div>

          <button
            type="submit"
            disabled={busy}
            className="mt-6 inline-flex h-10 w-full items-center justify-center gap-2 rounded-xl bg-[var(--tf-accent)] text-[13px] font-semibold text-[var(--tf-on-accent)] transition hover:bg-[var(--tf-accent-hover)] disabled:opacity-45"
          >
            {busy ? <Loader2 size={15} className="animate-spin" /> : <LockKeyhole size={14} />}
            <span>{busy ? "正在验证…" : "登录工作台"}</span>
            {!busy && <ArrowRight size={14} />}
          </button>

          <p className="mt-4 text-center text-[11px] text-[var(--tf-text-muted)]">
            会话保存在 HttpOnly Cookie 中
          </p>
        </form>
      </div>
    </div>
  );
}
