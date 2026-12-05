"use client";

import { useEffect, useState } from "react";
import { api, type User } from "../../lib/api";
import Rail from "./Rail";

export default function FindingsShell({ children }: { children: React.ReactNode }) {
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [isAdmin, setIsAdmin] = useState(false);

  useEffect(() => {
    const saved = localStorage.getItem("wb-theme");
    if (saved === "light" || saved === "dark") setTheme(saved);
    api<User>("/me")
      .then((user) => setIsAdmin(user.role === "admin"))
      .catch(() => {
        /* Rail still renders; page shows its own error state. */
      });
  }, []);

  function toggleTheme() {
    setTheme((prior) => {
      const next = prior === "dark" ? "light" : "dark";
      localStorage.setItem("wb-theme", next);
      return next;
    });
  }

  return (
    <div className="wb-root" data-theme={theme}>
      <Rail active="findings" isAdmin={isAdmin} theme={theme} onToggleTheme={toggleTheme} />
      <div className="wb-main" style={{ overflow: "auto", padding: "24px 28px" }}>{children}</div>
    </div>
  );
}
