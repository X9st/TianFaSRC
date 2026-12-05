"use client";

import { ChevronRight, Pause, Plus, SlidersHorizontal } from "lucide-react";
import { useState } from "react";
import type { Detail, Intent } from "./types";
import { intentMeta } from "./format";

type IntentTreeProps = {
  detail: Detail | null;
  intents: Intent[];
  activeIntentId: string | null;
  onSelectIntent: (id: string | null) => void;
  onStopIntent: (intent: Intent) => void;
  onNewIntent: () => void;
};

export default function IntentTree({
  detail,
  intents,
  activeIntentId,
  onSelectIntent,
  onStopIntent,
  onNewIntent,
}: IntentTreeProps) {
  const [collapsed, setCollapsed] = useState<Set<string>>(new Set());

  const goals = detail?.goals ?? [];
  const groups = goals.map((goal) => ({
    goal,
    items: intents.filter((intent) => intent.goal_id === goal.id),
  }));
  const orphan = intents.filter((intent) => !goals.some((goal) => goal.id === intent.goal_id));
  if (orphan.length > 0) {
    groups.push({
      goal: { id: "__orphan", text: "未归属方向", state: "open", priority: 0 },
      items: orphan,
    });
  }

  function toggle(id: string) {
    setCollapsed((prior) => {
      const next = new Set(prior);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  }

  return (
    <aside className="wb-intents" aria-label="目标与方向">
      <div className="wb-region-head">
        <span className="wb-label">方向</span>
        <div className="wb-spacer" />
        <button className="wb-icon-btn" aria-label="筛选方向" title="筛选（即将支持）">
          <SlidersHorizontal size={15} strokeWidth={1.75} />
        </button>
      </div>

      <div className="wb-tree">
        {!detail && <p className="wb-empty">正在加载…</p>}

        {detail && groups.length === 0 && (
          <p className="wb-empty" style={{ padding: "20px 8px" }}>
            还没有目标。让 Planner 先规划一轮，或在下方追加目标。
          </p>
        )}

        {groups.map(({ goal, items }) => {
          const isOpen = !collapsed.has(goal.id);
          return (
            <div className="wb-tree-group" key={goal.id}>
              <button className={`wb-tree-goal${isOpen ? " open" : ""}`} onClick={() => toggle(goal.id)}>
                <ChevronRight className="wb-chev" size={13} strokeWidth={2} />
                <span style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                  {goal.text}
                </span>
                <span className="wb-count">{items.length}</span>
              </button>

              {isOpen &&
                items.map((intent) => {
                  const meta = intentMeta(intent.status);
                  return (
                    <div
                      key={intent.id}
                      className={`wb-intent${activeIntentId === intent.id ? " is-active" : ""}`}
                      onClick={() => onSelectIntent(activeIntentId === intent.id ? null : intent.id)}
                      role="button"
                      tabIndex={0}
                      onKeyDown={(event) => {
                        if (event.key === "Enter" || event.key === " ") {
                          event.preventDefault();
                          onSelectIntent(activeIntentId === intent.id ? null : intent.id);
                        }
                      }}
                    >
                      <span className={`wb-dot ${meta.dot}`} />
                      <div className="wb-intent-body">
                        <div className="wb-intent-title">{intent.objective}</div>
                        <div className="wb-intent-meta">
                          <span className="wb-tag">{meta.label}</span>
                          <span className="wb-tag">P{intent.priority}</span>
                          {intent.attempt > 0 && <span className="wb-tag">尝试 {intent.attempt}</span>}
                        </div>
                      </div>
                      {["open", "leased", "running", "blocked"].includes(intent.status) && (
                        <button
                          className="wb-icon-btn"
                          style={{ width: 22, height: 22, opacity: 0.6 }}
                          title="停止该方向"
                          aria-label={`停止方向：${intent.objective}`}
                          onClick={(event) => {
                            event.stopPropagation();
                            onStopIntent(intent);
                          }}
                        >
                          <Pause size={12} strokeWidth={2} />
                        </button>
                      )}
                    </div>
                  );
                })}
            </div>
          );
        })}

        <button className="wb-tree-add" onClick={onNewIntent}>
          <Plus size={14} strokeWidth={1.75} />
          新增方向
        </button>
      </div>
    </aside>
  );
}
