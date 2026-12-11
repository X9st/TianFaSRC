"use client";

import { Plus, RefreshCw, Users as UsersIcon } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { api } from "@/lib/api";
import { AppShell } from "@/components/layout/AppShell";
import { Badge } from "@/components/ui/Badge";
import { Skeleton } from "@/components/ui/Skeleton";
import { useToast } from "@/components/ui/Toast";

type ManagedUser = {
  id: string;
  email: string;
  role: "admin" | "operator" | "reviewer" | "viewer";
  status: string;
};

const ROLES = [
  { value: "admin", label: "admin · 完整管理" },
  { value: "operator", label: "operator · 创建与执行" },
  { value: "reviewer", label: "reviewer · 复核审查" },
  { value: "viewer", label: "viewer · 只读" },
];

export default function UsersView() {
  const [users, setUsers] = useState<ManagedUser[]>([]);
  const [loading, setLoading] = useState(true);
  const [creating, setCreating] = useState(false);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setUsers(await api<ManagedUser[]>("/users"));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const activeCount = users.filter((u) => u.status === "active").length;

  return (
    <AppShell
      active="users"
      title="用户管理"
      subtitle={`${users.length} USERS`}
      icon={<UsersIcon size={16} />}
      headerActions={
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => void load()}
            title="刷新"
            className="flex h-7.5 w-7.5 items-center justify-center rounded-lg border border-[var(--tf-border)] text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
          >
            <RefreshCw size={13} />
          </button>
          <button
            type="button"
            onClick={() => setCreating((v) => !v)}
            className="inline-flex h-7.5 items-center gap-1 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface-2)] px-2.5 text-[12px] font-medium text-[var(--tf-text)] hover:border-[var(--tf-accent-border)] hover:text-[var(--tf-accent)]"
          >
            <Plus size={13} /> 新建用户
          </button>
        </div>
      }
      footerLeft={
        <>
          <span className="tf-mono tabular-nums">{users.length} 个账号</span>
          <span className="h-3 w-px bg-[var(--tf-border)]" />
          <span className="tf-mono tabular-nums">{activeCount} 使用中</span>
        </>
      }
      footerRight={<span>不允许停用或降级当前登录账号</span>}
    >
      {({ user: me, isAdmin }) => (
        <UsersInner
          meId={me?.id ?? ""}
          isAdmin={isAdmin}
          users={users}
          loading={loading}
          creating={creating}
          onCloseCreate={() => setCreating(false)}
          onReload={load}
        />
      )}
    </AppShell>
  );
}

function UsersInner({
  meId,
  isAdmin,
  users,
  loading,
  creating,
  onCloseCreate,
  onReload,
}: {
  meId: string;
  isAdmin: boolean;
  users: ManagedUser[];
  loading: boolean;
  creating: boolean;
  onCloseCreate: () => void;
  onReload: () => Promise<void>;
}) {
  const toast = useToast();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [role, setRole] = useState("operator");
  const [busy, setBusy] = useState(false);

  async function create() {
    if (busy || !email.trim() || !password) return;
    setBusy(true);
    try {
      await api("/users", {
        method: "POST",
        body: JSON.stringify({ email: email.trim(), password, role }),
      });
      setEmail("");
      setPassword("");
      onCloseCreate();
      toast.success("用户已创建");
      await onReload();
    } catch (cause) {
      toast.error("创建用户失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  async function update(id: string, patch: { role?: string; status?: string }) {
    setBusy(true);
    try {
      await api(`/users/${id}`, { method: "PATCH", body: JSON.stringify(patch) });
      toast.success("用户权限已更新");
      await onReload();
    } catch (cause) {
      toast.error("更新失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="mx-auto max-w-[1040px] space-y-5 p-6">
      {creating && isAdmin && (
        <div className="tf-animate-in flex flex-wrap items-center gap-2.5 rounded-2xl border border-[var(--tf-accent-border)] bg-[var(--tf-accent-soft)]/50 p-4">
          <input
            autoFocus
            type="email"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
            placeholder="user@example.com"
            className="h-9 min-w-[220px] flex-1 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12.5px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent)]"
          />
          <input
            type="password"
            autoComplete="new-password"
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            placeholder="初始密码（至少 8 位）"
            className="h-9 w-[200px] rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12.5px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent)]"
          />
          <select
            value={role}
            onChange={(e) => setRole(e.target.value)}
            className="h-9 rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12px] text-[var(--tf-text)]"
          >
            {ROLES.map((r) => (
              <option key={r.value} value={r.value}>
                {r.label}
              </option>
            ))}
          </select>
          <button
            type="button"
            disabled={busy || !email.trim() || !password}
            onClick={() => void create()}
            className="h-9 rounded-xl bg-[var(--tf-accent)] px-4 text-[12.5px] font-medium text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)] disabled:opacity-40"
          >
            {busy ? "创建中…" : "创建"}
          </button>
          <button
            type="button"
            onClick={onCloseCreate}
            className="h-9 rounded-xl px-3 text-[12.5px] text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)]"
          >
            取消
          </button>
        </div>
      )}

      <div className="overflow-hidden rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] shadow-[var(--tf-highlight)]">
        {loading ? (
          <div className="space-y-2 p-5">
            <Skeleton className="h-12 w-full" />
            <Skeleton className="h-12 w-full" />
          </div>
        ) : (
          <div className="min-w-[640px]">
            <div className="grid grid-cols-[minmax(0,1fr)_160px_100px_96px] items-center gap-3 border-b border-[var(--tf-border)] bg-[var(--tf-surface-2)]/50 px-5 py-2.5 text-[11px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
              <span>邮箱</span>
              <span>角色</span>
              <span>状态</span>
              <span className="text-right">操作</span>
            </div>
            <div className="divide-y divide-[var(--tf-border)]">
              {users.map((u) => {
                const isSelf = u.id === meId;
                return (
                  <div
                    key={u.id}
                    className="grid grid-cols-[minmax(0,1fr)_160px_100px_96px] items-center gap-3 px-5 py-3"
                  >
                    <div className="flex min-w-0 items-center gap-2">
                      <span className="tf-mono truncate text-[13px] text-[var(--tf-text)]">{u.email}</span>
                      {isSelf && <Badge tone="accent">当前账号</Badge>}
                    </div>

                    <div>
                      {isAdmin ? (
                        <select
                          value={u.role}
                          disabled={busy || isSelf}
                          onChange={(e) => void update(u.id, { role: e.target.value })}
                          className="h-7.5 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-2 text-[12px] text-[var(--tf-text)] disabled:opacity-50"
                        >
                          {ROLES.map((r) => (
                            <option key={r.value} value={r.value}>
                              {r.value}
                            </option>
                          ))}
                        </select>
                      ) : (
                        <Badge tone="neutral">{u.role}</Badge>
                      )}
                    </div>

                    <div>
                      <Badge tone={u.status === "active" ? "success" : "neutral"} dot>
                        {u.status === "active" ? "使用中" : "已停用"}
                      </Badge>
                    </div>

                    <div className="flex justify-end">
                      {isAdmin && !isSelf && (
                        <button
                          type="button"
                          disabled={busy}
                          onClick={() =>
                            void update(u.id, { status: u.status === "active" ? "disabled" : "active" })
                          }
                          className={
                            u.status === "active"
                              ? "h-7.5 rounded-lg border border-[var(--tf-danger-border)] px-2.5 text-[11.5px] font-medium text-[var(--tf-danger)] hover:bg-[var(--tf-danger-soft)]"
                              : "h-7.5 rounded-lg border border-[var(--tf-success-border)] px-2.5 text-[11.5px] font-medium text-[var(--tf-success)] hover:bg-[var(--tf-success-soft)]"
                          }
                        >
                          {u.status === "active" ? "停用" : "启用"}
                        </button>
                      )}
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        )}
      </div>
    </div>
  );
}
