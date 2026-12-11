"use client";

import {
  Activity,
  Boxes,
  Crosshair,
  LayoutDashboard,
  LogOut,
  Moon,
  PanelLeftClose,
  PanelLeftOpen,
  Settings2,
  ShieldAlert,
  Sparkles,
  Sun,
  Users,
  Wrench,
} from "lucide-react";
import Link from "next/link";
import { useState } from "react";
import { api } from "@/lib/api";
import { cn } from "@/components/ui/cn";

type WorkbenchRailProps = {
  active: string;
  isAdmin: boolean;
  theme: "dark" | "light";
  onToggleTheme: () => void;
  defaultExpanded?: boolean;
};

const primaryNav = [
  { key: "dashboard", href: "/", label: "概览", icon: LayoutDashboard },
  { key: "tasks", href: "/tasks/", label: "挖掘任务", icon: Crosshair },
  { key: "assets", href: "/assets/", label: "资产库", icon: Boxes },
  { key: "traffic", href: "/traffic/", label: "流量", icon: Activity },
  { key: "findings", href: "/findings/", label: "漏洞与证据", icon: ShieldAlert },
];

const adminNav = [
  { key: "models", href: "/models/", label: "模型与 Agent", icon: Sparkles },
  { key: "tools", href: "/tools/", label: "工具与 Skill", icon: Wrench },
  { key: "system", href: "/system/", label: "策略与审计", icon: Settings2 },
  { key: "users", href: "/users/", label: "用户管理", icon: Users },
];

export default function WorkbenchRail({
  active,
  isAdmin,
  theme,
  onToggleTheme,
  defaultExpanded = false,
}: WorkbenchRailProps) {
  const [expanded, setExpanded] = useState(defaultExpanded);

  async function logout() {
    try {
      await api<void>("/auth/logout", { method: "POST" });
    } finally {
      window.location.href = "/login/";
    }
  }

  return (
    <nav
      aria-label="全局导航"
      className={cn(
        "hidden shrink-0 flex-col border-r border-[var(--tf-border)] bg-[var(--tf-surface)] py-2.5 transition-[width] duration-200 ease-out md:flex",
        expanded ? "w-[200px] px-2.5" : "w-[56px] items-center px-2",
      )}
    >
      <Link
        href="/"
        title="天罚 · 首页"
        className={cn(
          "mb-3 flex h-9 items-center gap-2.5 rounded-lg transition hover:bg-[var(--tf-hover)]",
          expanded ? "w-full px-2" : "w-9 justify-center",
        )}
      >
        <img
          src="/logo.png"
          alt="天罚"
          width={22}
          height={22}
          className={cn(
            "h-[22px] w-[22px] shrink-0 object-contain",
            theme === "dark" ? "brightness-0 invert opacity-90" : "opacity-95",
          )}
        />
        {expanded && (
          <span className="flex min-w-0 flex-col leading-none">
            <span className="text-[13px] font-semibold tracking-wide text-[var(--tf-text)]">天罚</span>
            <span className="tf-mono mt-0.5 text-[9px] tracking-[0.16em] text-[var(--tf-text-muted)]">
              TIANFA
            </span>
          </span>
        )}
      </Link>

      <div className="flex w-full flex-col gap-0.5">
        {primaryNav.map(({ key, href, label, icon: Icon }) => {
          const isActive = active === key;
          return (
            <Link
              key={key}
              href={href}
              title={expanded ? undefined : label}
              aria-current={isActive ? "page" : undefined}
              className={cn(
                "group relative flex h-9 items-center gap-2.5 rounded-lg text-[12.5px] font-medium transition",
                expanded ? "w-full px-2.5" : "w-9 justify-center",
                isActive
                  ? "bg-[var(--tf-accent-soft)] text-[var(--tf-accent)] shadow-[inset_0_0_0_1px_var(--tf-accent-border)]"
                  : "text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]",
              )}
            >
              <Icon size={17} strokeWidth={isActive ? 2 : 1.75} className="shrink-0" />
              {expanded && <span className="truncate">{label}</span>}
            </Link>
          );
        })}
      </div>

      <div className="my-2.5 h-px w-full bg-[var(--tf-border)]" />

      {isAdmin && (
        <div className="flex w-full flex-col gap-0.5">
          {adminNav.map(({ key, href, label, icon: Icon }) => {
            const isActive = active === key;
            return (
              <Link
                key={key}
                href={href}
                title={expanded ? undefined : label}
                aria-current={isActive ? "page" : undefined}
                className={cn(
                  "flex h-9 items-center gap-2.5 rounded-lg text-[12.5px] font-medium transition",
                  expanded ? "w-full px-2.5" : "w-9 justify-center",
                  isActive
                    ? "bg-[var(--tf-accent-soft)] text-[var(--tf-accent)] shadow-[inset_0_0_0_1px_var(--tf-accent-border)]"
                    : "text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]",
                )}
              >
                <Icon size={16} strokeWidth={1.75} className="shrink-0" />
                {expanded && <span className="truncate">{label}</span>}
              </Link>
            );
          })}
        </div>
      )}

      <div className="flex-1" />

      <div className="flex w-full flex-col gap-0.5 pt-2">
        <button
          type="button"
          onClick={onToggleTheme}
          title={theme === "dark" ? "切换到浅色模式" : "切换到深色模式"}
          className={cn(
            "flex h-8 items-center gap-2.5 rounded-lg text-[12px] font-medium text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]",
            expanded ? "w-full px-2.5" : "w-9 justify-center",
          )}
        >
          {theme === "dark" ? <Sun size={15} /> : <Moon size={15} />}
          {expanded && <span>{theme === "dark" ? "浅色模式" : "深色模式"}</span>}
        </button>

        <button
          type="button"
          onClick={() => void logout()}
          title="退出登录"
          className={cn(
            "flex h-8 items-center gap-2.5 rounded-lg text-[12px] font-medium text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-danger)]",
            expanded ? "w-full px-2.5" : "w-9 justify-center",
          )}
        >
          <LogOut size={15} />
          {expanded && <span>退出登录</span>}
        </button>

        <button
          type="button"
          onClick={() => setExpanded((v) => !v)}
          title={expanded ? "收起全局导航" : "展开全局导航"}
          aria-expanded={expanded}
          className={cn(
            "mt-1 flex h-8 items-center gap-2.5 rounded-lg text-[12px] font-medium text-[var(--tf-text-muted)] transition hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]",
            expanded ? "w-full px-2.5" : "w-9 justify-center",
          )}
        >
          {expanded ? <PanelLeftClose size={15} /> : <PanelLeftOpen size={15} />}
          {expanded && <span>收起导航</span>}
        </button>
      </div>
    </nav>
  );
}
