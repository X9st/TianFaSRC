"use client";

import { CornerDownLeft, Search } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import { cn } from "@/components/ui/cn";
import { Kbd } from "@/components/ui/Badge";
import { Modal } from "@/components/ui/Modal";

export type CommandItem = {
  id: string;
  group: string;
  label: string;
  hint?: string;
  run: () => void;
};

export function CommandPalette({
  open,
  onClose,
  commands,
}: {
  open: boolean;
  onClose: () => void;
  commands: CommandItem[];
}) {
  const [query, setQuery] = useState("");
  const [activeIndex, setActiveIndex] = useState(0);

  useEffect(() => {
    if (open) {
      setQuery("");
      setActiveIndex(0);
    }
  }, [open]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return commands;
    return commands.filter(
      (item) =>
        item.label.toLowerCase().includes(q) ||
        item.group.toLowerCase().includes(q) ||
        (item.hint ?? "").toLowerCase().includes(q),
    );
  }, [commands, query]);

  useEffect(() => {
    setActiveIndex(0);
  }, [query]);

  if (!open) return null;

  return (
    <div
      className="fixed inset-0 z-[85] flex items-start justify-center bg-[var(--tf-backdrop)] px-4 pt-[13vh] backdrop-blur-[3px]"
      onClick={onClose}
      role="dialog"
      aria-modal="true"
      aria-label="命令面板"
    >
      <div
        className="tf-animate-in w-full max-w-[580px] overflow-hidden rounded-2xl border border-[var(--tf-border-strong)] bg-[var(--tf-elevated)] shadow-[var(--tf-shadow-lg)]"
        onClick={(event) => event.stopPropagation()}
      >
        <div className="flex items-center gap-2.5 border-b border-[var(--tf-border)] px-4">
          <Search size={15} className="shrink-0 text-[var(--tf-text-muted)]" />
          <input
            autoFocus
            value={query}
            onChange={(event) => setQuery(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "ArrowDown") {
                event.preventDefault();
                setActiveIndex((i) => Math.min(i + 1, Math.max(0, filtered.length - 1)));
              } else if (event.key === "ArrowUp") {
                event.preventDefault();
                setActiveIndex((i) => Math.max(i - 1, 0));
              } else if (event.key === "Enter") {
                event.preventDefault();
                const hit = filtered[activeIndex];
                if (hit) {
                  onClose();
                  hit.run();
                }
              } else if (event.key === "Escape") {
                onClose();
              }
            }}
            placeholder="搜索视图、任务操作、切换任务…"
            className="h-12 w-full bg-transparent text-[13.5px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)]"
          />
          <Kbd>Esc</Kbd>
        </div>

        <div className="max-h-[340px] overflow-y-auto p-2">
          {filtered.length === 0 ? (
            <p className="py-10 text-center text-[12.5px] text-[var(--tf-text-muted)]">
              没有找到匹配的命令
            </p>
          ) : (
            filtered.map((item, idx) => {
              const prevGroup = idx > 0 ? filtered[idx - 1].group : null;
              const showGroup = item.group !== prevGroup;
              const active = idx === activeIndex;
              return (
                <div key={item.id}>
                  {showGroup && (
                    <div className="px-2.5 pt-2 pb-1 text-[10.5px] font-semibold tracking-wider text-[var(--tf-text-muted)] uppercase">
                      {item.group}
                    </div>
                  )}
                  <button
                    type="button"
                    onMouseEnter={() => setActiveIndex(idx)}
                    onClick={() => {
                      onClose();
                      item.run();
                    }}
                    className={cn(
                      "flex w-full items-center justify-between gap-3 rounded-lg px-2.5 py-2 text-left text-[13px] transition",
                      active
                        ? "bg-[var(--tf-accent-soft)] text-[var(--tf-text)]"
                        : "text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)]",
                    )}
                  >
                    <span className="min-w-0 flex-1 truncate">{item.label}</span>
                    {item.hint && (
                      <span className="shrink-0 rounded bg-[var(--tf-surface-2)] px-1.5 py-0.5 text-[10.5px] text-[var(--tf-text-muted)]">
                        {item.hint}
                      </span>
                    )}
                  </button>
                </div>
              );
            })
          )}
        </div>

        <div className="flex items-center justify-between border-t border-[var(--tf-border)] bg-[var(--tf-surface)]/70 px-4 py-2 text-[11px] text-[var(--tf-text-muted)]">
          <span className="inline-flex items-center gap-1.5">
            <CornerDownLeft size={11} /> 回车执行
          </span>
          <span className="inline-flex items-center gap-1.5">
            <Kbd>↑</Kbd> <Kbd>↓</Kbd> 导航
          </span>
        </div>
      </div>
    </div>
  );
}

export function ShortcutsModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  const rows: [string[], string][] = [
    [["⌘ / Ctrl", "K"], "打开命令面板"],
    [["⌘ / Ctrl", "B"], "展开 / 收起左侧方向栏"],
    [["[", "]"], "切换主工作区标签页"],
    [["A"], "快速通过当前待审批项"],
    [["R"], "快速拒绝当前待审批项"],
    [["?"], "显示 / 隐藏快捷键说明"],
    [["Esc"], "关闭当前浮层"],
  ];

  return (
    <Modal open={open} onClose={onClose} title="键盘快捷键" description="减少鼠标往返，全程键盘操控任务工作台">
      <div className="divide-y divide-[var(--tf-border)]">
        {rows.map(([keys, desc]) => (
          <div key={desc} className="flex items-center justify-between py-2 text-[12.5px]">
            <span className="text-[var(--tf-text-secondary)]">{desc}</span>
            <span className="flex items-center gap-1">
              {keys.map((k) => (
                <Kbd key={k}>{k}</Kbd>
              ))}
            </span>
          </div>
        ))}
      </div>
    </Modal>
  );
}
