"use client";

import { Loader2, Plus, RefreshCw, Users as UsersIcon } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { api, redirectToLogin } from "../../lib/api";
import Rail from "./Rail";
import type { ApiUser } from "./types";

type ManagedUser = {
  id: string;
  email: string;
  role: "admin" | "operator" | "reviewer" | "viewer";
  status: string;
};

const ROLES: { value: string; label: string }[] = [
  { value: "admin", label: "admin · 完整管理" },
  { value: "operator", label: "operator · 创建与执行" },
  { value: "reviewer", label: "reviewer · 审查" },
  { value: "viewer", label: "viewer · 只读" },
];

export default function Users() {
  const [me, setMe] = useState<ApiUser | null>(null);
  const [users, setUsers] = useState<ManagedUser[]>([]);
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState("operator");
  const [creating, setCreating] = useState(false);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  useEffect(() => {
    const saved = localStorage.getItem("wb-theme");
    if (saved === "light" || saved === "dark") setTheme(saved);
    api<ApiUser>("/me")
      .then(setMe)
      .catch((cause: Error & { status?: number }) => {
        if (cause.status === 401) redirectToLogin();
      });
  }, []);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setUsers(await api<ManagedUser[]>("/users"));
      setError("");
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "读取用户失败";
      setError(message);
      if ((cause as Error & { status?: number }).status === 401) redirectToLogin();
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  async function create() {
    if (busy || !email.trim() || !password) return;
    setBusy(true);
    setError("");
    try {
      await api("/users", {
        method: "POST",
        body: JSON.stringify({ email: email.trim(), password, role }),
      });
      setEmail("");
      setPassword("");
      setCreating(false);
      setNotice("用户已创建");
      await load();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "创建用户失败");
    } finally {
      setBusy(false);
    }
  }

  async function update(id: string, patch: { role?: string; status?: string }) {
    setBusy(true);
    setError("");
    try {
      await api(`/users/${id}`, { method: "PATCH", body: JSON.stringify(patch) });
      setNotice("用户已更新");
      await load();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "更新用户失败");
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

  return (
    <div className="wb-root" data-theme={theme}>
      <Rail active="users" isAdmin={isAdmin} theme={theme} onToggleTheme={toggleTheme} />

      <div className="wb-main">
        <header className="wb-taskbar">
          <span className="wb-icon-btn" aria-hidden="true">
            <UsersIcon size={17} strokeWidth={1.75} />
          </span>
          <div className="wb-task-title">
            <h1>用户管理</h1>
            <span className="wb-task-id">{users.length} 个账号</span>
          </div>
          <div className="wb-taskbar-spacer" />
          <button className="wb-icon-btn" onClick={() => void load()} aria-label="刷新" title="刷新">
            <RefreshCw size={15} strokeWidth={1.75} />
          </button>
          {isAdmin && (
            <button className="wb-btn primary" onClick={() => setCreating((value) => !value)}>
              <Plus size={13} /> 新建用户
            </button>
          )}
        </header>

        {error && <div className="wb-error" role="alert">{error}</div>}
        {notice && <div className="wb-notice" role="status">{notice}</div>}

        {creating && isAdmin && (
          <div className="wb-user-form">
            <input
              value={email}
              onChange={(event) => setEmail(event.target.value)}
              placeholder="user@example.com"
              type="email"
              aria-label="邮箱"
            />
            <input
              value={password}
              onChange={(event) => setPassword(event.target.value)}
              placeholder="初始密码（至少 8 位）"
              type="password"
              autoComplete="new-password"
              aria-label="初始密码"
            />
            <select value={role} onChange={(event) => setRole(event.target.value)} aria-label="角色">
              {ROLES.map((item) => (
                <option key={item.value} value={item.value}>{item.label}</option>
              ))}
            </select>
            <button className="wb-btn primary sm" disabled={busy || !email.trim() || !password} onClick={() => void create()}>
              {busy ? "创建中…" : "创建"}
            </button>
            <button className="wb-btn sm ghost" onClick={() => setCreating(false)}>取消</button>
          </div>
        )}

        <div className="wb-table-wrap">
          {loading && <p className="wb-empty"><Loader2 size={15} className="wb-spin" /> 正在加载…</p>}

          {!loading && (
            <div className="wb-table wb-user-table">
              <div className="wb-user-head">
                <span>邮箱</span>
                <span>角色</span>
                <span>状态</span>
                <span>操作</span>
              </div>
              {users.map((user) => (
                <div className="wb-user-row" key={user.id}>
                  <span className="wb-user-email">{user.email}</span>
                  <span>
                    {isAdmin ? (
                      <select
                        className="wb-user-role"
                        value={user.role}
                        disabled={busy || user.id === me?.id}
                        onChange={(event) => void update(user.id, { role: event.target.value })}
                        aria-label={`修改 ${user.email} 的角色`}
                      >
                        {ROLES.map((item) => (
                          <option key={item.value} value={item.value}>{item.value}</option>
                        ))}
                      </select>
                    ) : (
                      <span className="wb-tag">{user.role}</span>
                    )}
                  </span>
                  <span>
                    <span className={`wb-badge ${user.status === "active" ? "run" : "ghost"}`}>
                      {user.status === "active" ? "使用中" : "已停用"}
                    </span>
                  </span>
                  <span>
                    {isAdmin && user.id !== me?.id && (
                      <button
                        className={`wb-btn sm ${user.status === "active" ? "danger" : "ok"}`}
                        disabled={busy}
                        onClick={() => void update(user.id, { status: user.status === "active" ? "disabled" : "active" })}
                      >
                        {user.status === "active" ? "停用" : "启用"}
                      </button>
                    )}
                  </span>
                </div>
              ))}
            </div>
          )}
        </div>

        <footer className="wb-statusbar">
          <span className="wb-item"><span className="wb-mono">{users.length}</span> 个账号</span>
          <span className="wb-sep" />
          <span className="wb-item"><span className="wb-mono">{users.filter((item) => item.status === "active").length}</span> 使用中</span>
          <span className="wb-spacer" />
          <span className="wb-item">不能停用自己</span>
        </footer>
      </div>
    </div>
  );
}
