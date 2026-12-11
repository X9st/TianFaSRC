"use client";

import { Command, Plus } from "lucide-react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useMemo, useState, type ReactNode } from "react";
import { api, redirectToLogin } from "@/lib/api";
import type { ApiUser } from "@/components/wb/types";
import { Kbd } from "@/components/ui/Badge";
import { ToastProvider } from "@/components/ui/Toast";
import WorkbenchRail from "@/features/workbench/WorkbenchRail";
import { CommandPalette, type CommandItem } from "@/features/workbench/CommandPalette";

type AppShellProps = {
  active: string;
  title: string;
  subtitle?: string;
  icon?: ReactNode;
  headerActions?: ReactNode;
  footerLeft?: ReactNode;
  footerRight?: ReactNode;
  defaultRailExpanded?: boolean;
  children: (ctx: { user: ApiUser | null; isAdmin: boolean; canWrite: boolean }) => ReactNode;
};

export function AppShell(props: AppShellProps) {
  return (
    <ToastProvider>
      <AppShellInner {...props} />
    </ToastProvider>
  );
}

function AppShellInner({
  active,
  title,
  subtitle,
  icon,
  headerActions,
  footerLeft,
  footerRight,
  defaultRailExpanded = true,
  children,
}: AppShellProps) {
  const router = useRouter();
  const [user, setUser] = useState<ApiUser | null>(null);
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [paletteOpen, setPaletteOpen] = useState(false);

  useEffect(() => {
    const saved = localStorage.getItem("wb-theme");
    if (saved === "light" || saved === "dark") setTheme(saved);
    api<ApiUser>("/me")
      .then(setUser)
      .catch((cause: Error & { status?: number }) => {
        if (cause.status === 401) redirectToLogin();
      });
  }, []);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        setPaletteOpen((v) => !v);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  function toggleTheme() {
    setTheme((prior) => {
      const next = prior === "dark" ? "light" : "dark";
      localStorage.setItem("wb-theme", next);
      document.documentElement.dataset.wbTheme = next;
      document.documentElement.style.colorScheme = next;
      return next;
    });
  }

  const isAdmin = user?.role === "admin";
  const canWrite = user?.role === "admin" || user?.role === "operator";

  const commands = useMemo<CommandItem[]>(() => {
    const list: CommandItem[] = [
      { id: "nav-dash", group: "页面导航", label: "概览工作台", hint: "/", run: () => router.push("/") },
      { id: "nav-tasks", group: "页面导航", label: "挖掘任务列表", hint: "/tasks/", run: () => router.push("/tasks/") },
      { id: "nav-new", group: "快捷操作", label: "新建挖掘任务", hint: "/tasks/new/", run: () => router.push("/tasks/new/") },
      { id: "nav-assets", group: "页面导航", label: "资产库", hint: "/assets/", run: () => router.push("/assets/") },
      { id: "nav-traffic", group: "页面导航", label: "流量中心", hint: "/traffic/", run: () => router.push("/traffic/") },
      { id: "nav-findings", group: "页面导航", label: "漏洞与证据复核", hint: "/findings/", run: () => router.push("/findings/") },
      { id: "theme", group: "偏好设置", label: theme === "dark" ? "切换到浅色模式" : "切换到深色模式", run: toggleTheme },
    ];
    if (isAdmin) {
      list.push(
        { id: "nav-models", group: "系统管理", label: "模型与 Agent", hint: "/models/", run: () => router.push("/models/") },
        { id: "nav-tools", group: "系统管理", label: "工具与 Skill", hint: "/tools/", run: () => router.push("/tools/") },
        { id: "nav-sys", group: "系统管理", label: "策略与审计", hint: "/system/", run: () => router.push("/system/") },
        { id: "nav-users", group: "系统管理", label: "用户管理", hint: "/users/", run: () => router.push("/users/") },
      );
    }
    return list;
  }, [isAdmin, router, theme]);

  return (
    <div className="tf-shell fixed inset-0 z-20 flex overflow-hidden">
      <WorkbenchRail
        active={active}
        isAdmin={isAdmin}
        theme={theme}
        onToggleTheme={toggleTheme}
        defaultExpanded={defaultRailExpanded}
      />

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-12 shrink-0 items-center gap-3 border-b border-[var(--tf-border)] bg-[var(--tf-surface)] px-4">
          {icon && <span className="text-[var(--tf-accent)]">{icon}</span>}
          <div className="flex min-w-0 items-baseline gap-2.5">
            <h1 className="truncate text-[14px] font-semibold tracking-[-0.01em] text-[var(--tf-text)]">
              {title}
            </h1>
            {subtitle && (
              <span className="tf-mono hidden text-[11px] tracking-wider text-[var(--tf-text-muted)] sm:inline">
                {subtitle}
              </span>
            )}
          </div>

          <div className="flex-1" />

          <button
            type="button"
            onClick={() => setPaletteOpen(true)}
            title="全局命令面板 (⌘K)"
            className="hidden h-7.5 items-center gap-2 rounded-lg border border-[var(--tf-border)] bg-[var(--tf-canvas)]/60 px-2.5 text-[11.5px] text-[var(--tf-text-muted)] transition hover:border-[var(--tf-border-strong)] hover:text-[var(--tf-text)] md:inline-flex"
          >
            <Command size={12} />
            <span>快速跳转…</span>
            <Kbd>⌘K</Kbd>
          </button>

          {headerActions}

          {canWrite && active !== "new-task" && (
            <Link
              href="/tasks/new/"
              className="inline-flex h-7.5 items-center gap-1.5 rounded-lg bg-[var(--tf-accent)] px-3 text-[12px] font-medium text-[var(--tf-on-accent)] transition hover:bg-[var(--tf-accent-hover)]"
            >
              <Plus size={13} strokeWidth={2.25} />
              新建任务
            </Link>
          )}
        </header>

        <main className="min-h-0 flex-1 overflow-y-auto bg-[var(--tf-canvas)]">
          {children({ user, isAdmin, canWrite })}
        </main>

        {(footerLeft || footerRight) && (
          <footer className="flex h-8 shrink-0 items-center gap-3 border-t border-[var(--tf-border)] bg-[var(--tf-surface)] px-4 text-[11px] text-[var(--tf-text-muted)]">
            {footerLeft}
            <div className="flex-1" />
            {footerRight}
          </footer>
        )}
      </div>

      <CommandPalette open={paletteOpen} onClose={() => setPaletteOpen(false)} commands={commands} />
    </div>
  );
}
