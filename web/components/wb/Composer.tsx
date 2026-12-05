"use client";

import { ArrowUp, Loader2 } from "lucide-react";
import { useEffect, useRef, useState } from "react";
import { api } from "../../lib/api";
import type { Detail, Intent } from "./types";

type ComposerProps = {
  taskId: string;
  detail: Detail | null;
  intents: Intent[];
  onSent: () => void;
  requestedMode?: { mode: string; nonce: number };
};

const modes = [
  { key: "ask", label: "询问" },
  { key: "intent", label: "派方向" },
  { key: "steer", label: "纠偏" },
  { key: "goal", label: "加目标" },
  { key: "constraint", label: "加约束" },
];

const placeholders: Record<string, string> = {
  ask: "问点什么，或 @ 引用方向 / 证据…",
  intent: "描述要派发的验证方向，例如：验证 /rest/basket/{id} 的归属校验",
  steer: "写清纠偏指令，会进入 Worker 下一轮上下文",
  goal: "追加一个可验证的目标",
  constraint: "写明确禁止事项，需要任务处于草稿或暂停状态",
};

export default function Composer({ taskId, detail, intents, onSent, requestedMode }: ComposerProps) {
  const [mode, setMode] = useState("ask");
  const [text, setText] = useState("");
  const [goalId, setGoalId] = useState("");
  const [intentId, setIntentId] = useState("");
  const [criteria, setCriteria] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const textarea = useRef<HTMLTextAreaElement | null>(null);

  const openGoals = (detail?.goals ?? []).filter((goal) => goal.state === "open");
  const liveIntents = intents.filter((intent) =>
    ["open", "leased", "running", "blocked", "exhausted", "paused"].includes(intent.status),
  );

  useEffect(() => {
    if (!goalId && openGoals.length > 0) setGoalId(openGoals[0].id);
  }, [goalId, openGoals]);

  useEffect(() => {
    if (!intentId && liveIntents.length > 0) setIntentId(liveIntents[0].id);
  }, [intentId, liveIntents]);

  useEffect(() => {
    if (requestedMode && requestedMode.nonce > 0) setMode(requestedMode.mode);
  }, [requestedMode]);

  useEffect(() => {
    const node = textarea.current;
    if (!node) return;
    node.style.height = "auto";
    node.style.height = `${Math.min(node.scrollHeight, 168)}px`;
  }, [text]);

  const ready =
    text.trim().length > 0 &&
    (mode !== "intent" || (goalId !== "" && criteria.trim().length > 0)) &&
    (mode !== "steer" || intentId !== "");

  async function send() {
    if (!ready || busy) return;
    setBusy(true);
    setError("");
    try {
      const body: Record<string, string> = { action: mode, text: text.trim() };
      if (mode === "intent") {
        body.goal_id = goalId;
        body.success_criteria = criteria.trim();
      }
      if (mode === "steer") body.intent_id = intentId;
      await api(`/tasks/${taskId}/conversation`, {
        method: "POST",
        body: JSON.stringify(body),
      });
      setText("");
      setCriteria("");
      onSent();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "发送失败");
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="wb-composer">
      <div className="wb-composer-inner">
        {error && <div className="wb-error" style={{ margin: "0 0 8px" }}>{error}</div>}
        <div className="wb-chips" role="tablist" aria-label="指令类型">
          {modes.map((item) => (
            <button
              key={item.key}
              className={`wb-chip${mode === item.key ? " is-active" : ""}`}
              onClick={() => setMode(item.key)}
              role="tab"
              aria-selected={mode === item.key}
            >
              {item.label}
            </button>
          ))}
        </div>

        <div className="wb-box">
          <textarea
            ref={textarea}
            rows={2}
            value={text}
            placeholder={placeholders[mode]}
            onChange={(event) => setText(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) {
                event.preventDefault();
                void send();
              }
            }}
            maxLength={4000}
            aria-label="指令内容"
          />

          {mode === "intent" && (
            <div className="wb-inline-fields">
              <select value={goalId} onChange={(event) => setGoalId(event.target.value)} aria-label="关联目标">
                {openGoals.length === 0 && <option value="">没有开放目标</option>}
                {openGoals.map((goal) => (
                  <option key={goal.id} value={goal.id}>
                    {goal.text.slice(0, 40)}
                  </option>
                ))}
              </select>
              <input
                value={criteria}
                onChange={(event) => setCriteria(event.target.value)}
                placeholder="成功判据：什么真实观察可确认"
                maxLength={4000}
                aria-label="成功判据"
              />
            </div>
          )}

          {mode === "steer" && (
            <div className="wb-inline-fields">
              <select value={intentId} onChange={(event) => setIntentId(event.target.value)} aria-label="验证方向">
                {liveIntents.length === 0 && <option value="">没有进行中的方向</option>}
                {liveIntents.map((intent) => (
                  <option key={intent.id} value={intent.id}>
                    {intent.objective.slice(0, 48)}
                  </option>
                ))}
              </select>
            </div>
          )}

          <div className="wb-box-foot">
            <span className="wb-impact">
              将影响：
              <b>
                {mode === "intent" && goalId
                  ? `目标 ${goalId.slice(0, 8)}`
                  : mode === "steer" && intentId
                    ? `方向 ${intentId.slice(0, 8)}`
                    : "当前任务"}
              </b>
            </span>
            <span className="wb-spacer" />
            <span className="wb-kbd">Enter 发送</span>
            <button className="wb-send" disabled={!ready || busy} onClick={() => void send()} aria-label="发送">
              {busy ? <Loader2 size={14} className="wb-spin" /> : <ArrowUp size={14} strokeWidth={2.2} />}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
