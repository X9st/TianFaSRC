"use client";

import {
  Activity,
  Boxes,
  CheckSquare,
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
import { useEffect, useState } from "react";
import { api } from "../../lib/api";

type RailProps = {
  active: string;
  isAdmin: boolean;
  theme: "dark" | "light";
  onToggleTheme: () => void;
};

const items = [
  { key: "dashboard", href: "/", label: "概览", icon: LayoutDashboard },
  { key: "tasks", href: "/tasks/", label: "挖掘任务", icon: Crosshair },
  { key: "approvals", href: "/approvals/", label: "审批队列", icon: CheckSquare },
  { key: "assets", href: "/assets/", label: "资产库", icon: Boxes },
  { key: "traffic", href: "/traffic/", label: "流量", icon: Activity },
  { key: "findings", href: "/findings/", label: "漏洞与证据", icon: ShieldAlert },
];

const adminItems = [
  { key: "models", href: "/models/", label: "模型与 Agent", icon: Sparkles },
  { key: "tools", href: "/tools/", label: "工具与 Skill", icon: Wrench },
  { key: "system", href: "/system/", label: "策略与审计", icon: Settings2 },
  { key: "users", href: "/users/", label: "用户管理", icon: Users },
];

export default function Rail({ active, isAdmin, theme, onToggleTheme }: RailProps) {
  const [expanded, setExpanded] = useState(true);

  useEffect(() => {
    if (localStorage.getItem("wb-rail-expanded") === "0") setExpanded(false);
  }, []);

  function toggleExpanded() {
    setExpanded((prior) => {
      localStorage.setItem("wb-rail-expanded", prior ? "0" : "1");
      return !prior;
    });
  }

  async function logout() {
    try {
      await api<void>("/auth/logout", { method: "POST" });
    } finally {
      window.location.href = "/login/";
    }
  }

  return (
    <nav className={`wb-rail${expanded ? " is-expanded" : ""}`} aria-label="全局导航">
      <Link className="wb-logo" href="/" title="天罚" aria-label="天罚首页">
        <img src="/logo.png" alt="" width={26} height={26} />
        <span className="wb-rail-brand">
          <strong>天罚</strong>
          <small>TIANFA</small>
        </span>
      </Link>

      {items.map(({ key, href, label, icon: Icon }) => (
        <Link
          key={key}
          className={`wb-rail-btn${active === key ? " is-active" : ""}`}
          href={href}
          title={label}
          aria-label={label}
          aria-current={active === key ? "page" : undefined}
        >
          <Icon size={18} strokeWidth={1.75} />
          <span className="wb-rail-label">{label}</span>
        </Link>
      ))}

      <div className="wb-rail-spacer" />

      {isAdmin &&
        adminItems.map(({ key, href, label, icon: Icon }) => (
          <Link
            key={key}
            className={`wb-rail-btn${active === key ? " is-active" : ""}`}
            href={href}
            title={label}
            aria-label={label}
            aria-current={active === key ? "page" : undefined}
          >
            <Icon size={18} strokeWidth={1.75} />
            <span className="wb-rail-label">{label}</span>
          </Link>
        ))}

      <button
        className="wb-rail-btn"
        onClick={() => {
          const next = theme === "dark" ? "light" : "dark";
          document.documentElement.dataset.wbTheme = next;
          document.documentElement.style.colorScheme = next;
          onToggleTheme();
        }}
        title="切换主题"
        aria-label="切换深浅主题"
      >
        {theme === "dark" ? <Sun size={17} strokeWidth={1.75} /> : <Moon size={17} strokeWidth={1.75} />}
        <span className="wb-rail-label">{theme === "dark" ? "浅色模式" : "深色模式"}</span>
      </button>
      <button className="wb-rail-btn" onClick={() => void logout()} title="退出登录" aria-label="退出登录">
        <LogOut size={17} strokeWidth={1.75} />
        <span className="wb-rail-label">退出登录</span>
      </button>
      <button
        className="wb-rail-btn wb-rail-toggle"
        onClick={toggleExpanded}
        title={expanded ? "收起导航栏" : "展开导航栏"}
        aria-label={expanded ? "收起导航栏" : "展开导航栏"}
        aria-expanded={expanded}
      >
        {expanded ? <PanelLeftClose size={17} strokeWidth={1.75} /> : <PanelLeftOpen size={17} strokeWidth={1.75} />}
        <span className="wb-rail-label">收起导航</span>
      </button>
    </nav>
  );
}
