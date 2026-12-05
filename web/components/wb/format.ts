import type { Intent, Message, ToolCall } from "./types";

export function fmtClock(value?: string | null): string {
  if (!value) return "";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "";
  return `${String(date.getHours()).padStart(2, "0")}:${String(date.getMinutes()).padStart(2, "0")}`;
}

export function fmtDay(value?: string | null): string {
  if (!value) return "";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "";
  return `${date.getMonth() + 1} 月 ${date.getDate()} 日`;
}

export function fmtRelative(value?: string | null): string {
  if (!value) return "";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "";
  const diff = Date.now() - date.getTime();
  if (diff < 5_000) return "刚刚";
  if (diff < 60_000) return `${Math.floor(diff / 1000)} 秒前`;
  if (diff < 3_600_000) return `${Math.floor(diff / 60_000)} 分钟前`;
  if (diff < 86_400_000) return `${Math.floor(diff / 3_600_000)} 小时前`;
  return fmtClock(value);
}

export function fmtBytes(value?: number): string {
  if (!value || value <= 0) return "";
  if (value < 1024) return `${value} B`;
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`;
  return `${(value / 1024 / 1024).toFixed(1)} MB`;
}

export function fmtNumber(value: number): string {
  if (value >= 1_000_000) return `${(value / 1_000_000).toFixed(1)}M`;
  if (value >= 1_000) return `${(value / 1_000).toFixed(1)}k`;
  return String(value);
}

const taskStatus: Record<string, { label: string; tone: string }> = {
  draft: { label: "草稿", tone: "ghost" },
  queued: { label: "排队中", tone: "info" },
  running: { label: "运行中", tone: "run" },
  paused: { label: "已暂停", tone: "warn" },
  completed: { label: "已完成", tone: "info" },
  failed: { label: "失败", tone: "high" },
  cancelled: { label: "已取消", tone: "ghost" },
};

export function taskMeta(status: string) {
  return taskStatus[status] ?? { label: status, tone: "ghost" };
}

const intentStatus: Record<string, { label: string; dot: string }> = {
  open: { label: "等待领取", dot: "waiting" },
  leased: { label: "已领取", dot: "waiting" },
  running: { label: "执行中", dot: "running" },
  done: { label: "已完成", dot: "done" },
  blocked: { label: "阻塞", dot: "blocked" },
  exhausted: { label: "已耗尽", dot: "blocked" },
  paused: { label: "已暂停", dot: "waiting" },
  stopped: { label: "已停止", dot: "waiting" },
  failed: { label: "失败", dot: "failed" },
};

export function intentMeta(status: string) {
  return intentStatus[status] ?? { label: status, dot: "waiting" };
}

export function intentTone(intent: Intent): string {
  return intentMeta(intent.status).dot;
}

export function roleMeta(role: string): { name: string; cls: string; initial: string } {
  switch (role) {
    case "planner":
      return { name: "Planner", cls: "planner", initial: "P" };
    case "worker":
      return { name: "Worker", cls: "worker", initial: "W" };
    case "decomposer":
      return { name: "Decomposer", cls: "worker", initial: "D" };
    case "human":
      return { name: "你", cls: "human", initial: "H" };
    default:
      return { name: role, cls: "planner", initial: role.slice(0, 1).toUpperCase() };
  }
}

export function isHuman(role: string): boolean {
  return role === "human" || role === "user";
}

export function toolStatus(call: ToolCall): { label: string; cls: string } {
  switch (call.status) {
    case "succeeded":
      return { label: "成功", cls: "ok" };
    case "failed":
      return { label: "失败", cls: "bad" };
    case "blocked":
      return { label: "策略阻断", cls: "warn" };
    case "running":
      return { label: "执行中", cls: "" };
    default:
      return { label: call.status, cls: "" };
  }
}

const HTTP_TOOLS = new Set(["http.exchange", "http.request", "curl"]);

export function toolBrief(call: ToolCall): { method: string; target: string; command: string } {
  const input = call.input ?? {};
  const method = String(input.method ?? "").toUpperCase();
  const url = typeof input.url === "string" ? input.url : "";
  const host = typeof input.host === "string" ? input.host : "";
  const path = typeof input.path === "string" ? input.path : "";
  const command = typeof input.command === "string" ? input.command : "";
  if (method || url || (host && HTTP_TOOLS.has(call.name))) {
    return { method, target: path || url || host || call.name, command: "" };
  }
  if (command) return { method: "", target: call.name, command };
  const keys = Object.keys(input);
  if (keys.length === 0) return { method: "", target: call.name, command: call.summary ?? "" };
  const preview = keys
    .slice(0, 2)
    .map((key) => {
      const value = input[key];
      const text = typeof value === "string" ? value : JSON.stringify(value);
      return `${key}=${text}`;
    })
    .join(" ");
  return { method: "", target: call.name, command: preview.slice(0, 120) };
}

export function approvalTitle(toolName: string): string {
  return toolName ? `${toolName} 等待审批` : "工具调用等待审批";
}

export function messageLead(message: Message): string {
  if (isHuman(message.role)) {
    const labels: Record<string, string> = {
      ask: "询问",
      goal: "加目标",
      intent: "派方向",
      steer: "纠偏",
      constraint: "加约束",
    };
    return labels[message.action] ?? "指令";
  }
  return roleMeta(message.role).name;
}
