"use client";

import { ArrowRight, LockKeyhole } from "lucide-react";
import { useEffect, useState } from "react";
import { api } from "../../lib/api";
import type { ApiUser } from "./types";

export default function Login() {
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    const saved = localStorage.getItem("wb-theme");
    if (saved === "light" || saved === "dark") setTheme(saved);
  }, []);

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
      const next = new URLSearchParams(window.location.search).get("next") || "/tasks/";
      window.location.href = next.startsWith("/") && !next.startsWith("//") ? next : "/tasks/";
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "登录失败，请检查邮箱与密码");
      setBusy(false);
    }
  }

  return (
    <div className="wb-root wb-login" data-theme={theme}>
      <div className="wb-login-card">
        <aside className="wb-login-brand">
          <div className="wb-login-logo">
            <img src="/logo.png" alt="天罚" width={40} height={40} />
          </div>
          <h1>天罚</h1>
          <p className="wb-login-overline">AUTHORIZED VULNERABILITY DISCOVERY</p>
          <ul className="wb-login-points">
            <li>方向由目标驱动，每一步都落在授权范围内</li>
            <li>工具调用全程留痕，证据可回放到原始字节</li>
            <li>漏洞结论要过人工复核，才能进报告</li>
          </ul>
          <span className="wb-login-foot">TianFa · 仅用于明确授权的安全测试</span>
        </aside>

        <form className="wb-login-form" onSubmit={(event) => void submit(event)}>
          <h2>登录控制台</h2>
          <p className="wb-form-hint">使用组织分配的账号进入工作台。</p>

          {error && <div className="wb-error" role="alert">{error}</div>}

          <label className="wb-field">
            <span>邮箱</span>
            <input
              type="email"
              autoComplete="username"
              required
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              placeholder="you@example.com"
              autoFocus
            />
          </label>

          <label className="wb-field">
            <span>密码</span>
            <input
              type="password"
              autoComplete="current-password"
              required
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              placeholder="••••••••"
            />
          </label>

          <button className="wb-btn primary wb-login-submit" type="submit" disabled={busy}>
            <LockKeyhole size={14} />
            {busy ? "登录中…" : "登录"}
            {!busy && <ArrowRight size={14} />}
          </button>

          <p className="wb-login-hint">会话保存在 HttpOnly Cookie；8 小时后需要重新登录。</p>
        </form>
      </div>
    </div>
  );
}
