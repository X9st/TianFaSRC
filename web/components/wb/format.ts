import type { Intent, Message, ToolCall } from "./types";

export function fmtClock(value?: string | null): string {
  if (!value) return "";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "";
  return `${String(date.getHours()).padStart(2, "0")}:${String(date.getMinutes()).padStart(2, "0")}`;
}

// Timeline uses second precision: a whole run can share one minute, and "00:37"
// on twelve rows tells the reader nothing about order.
export function fmtClockPrecise(value?: string | null): string {
  if (!value) return "";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return "";
  return `${String(date.getHours()).padStart(2, "0")}:${String(date.getMinutes()).padStart(2, "0")}:${String(date.getSeconds()).padStart(2, "0")}`;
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

export function fmtTokens(value: number): string {
  if (value >= 1_000_000) {
    const millions = (value / 1_000_000).toFixed(1).replace(/\.0$/, "");
    return `${millions}M`;
  }
  if (value >= 1_000) return `${Math.round(value / 1_000)}k`;
  return String(value);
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
  settling: { label: "收尾中", tone: "warn" },
  paused: { label: "已暂停", tone: "warn" },
  completed: { label: "已完成", tone: "info" },
  timeout: { label: "已到时", tone: "warn" },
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

export type ToolSemanticTone = "accent" | "planner" | "info" | "warn" | "danger" | "success" | "neutral";

export function toolBrief(call: ToolCall): {
  method: string;
  target: string;
  command: string;
  tag?: string;
  tone?: ToolSemanticTone;
} {
  const input = call.input ?? {};
  const str = (k: string) => (typeof input[k] === "string" ? (input[k] as string) : "");

  if (call.name === "skill.kb_search") {
    return { method: "", tag: "知识检索", tone: "planner", target: str("query") || "BM25 检索", command: call.summary ?? "" };
  }
  if (call.name === "skill.kb_read") {
    const p = str("path") || "src-hunt";
    const s = typeof input.start_line === "number" ? input.start_line : "";
    const e = typeof input.end_line === "number" ? input.end_line : "";
    const range = s ? ` (L${s}${e ? `–${e}` : ""})` : "";
    return { method: "", tag: "精读技法", tone: "planner", target: `${p}${range}`, command: call.summary ?? "" };
  }
  if (call.name === "skill.corpus_query") {
    const kind = str("kind");
    const q = str("query");
    return {
      method: "",
      tag: "语料排噪",
      tone: "planner",
      target: `${kind ? `[${kind}] ` : ""}${q || "正负经验查询"}`,
      command: call.summary ?? "",
    };
  }
  if (call.name === "skill.load") {
    return { method: "", tag: "加载技能", tone: "planner", target: str("name") || "src-hunt", command: call.summary ?? "" };
  }
  if (call.name === "crawl.run") {
    return { method: "", tag: "同源测绘", tone: "accent", target: str("seed_url") || "crawl.run", command: call.summary ?? "" };
  }
  if (call.name === "discovery.compare" || call.name === "discovery.plan") {
    return {
      method: "",
      tag: call.name === "discovery.compare" ? "三方差分" : "差分规划",
      tone: "warn",
      target: str("family") || call.summary || call.name,
      command: call.summary ?? "",
    };
  }
  if (call.name === "worker.checkpoint") {
    return { method: "", tag: "阶段存档", tone: "info", target: str("summary") || call.summary || "保存探索进度", command: str("next_step") };
  }
  if (call.name === "intent.finish") {
    const outcome = str("outcome");
    return {
      method: "",
      tag: "方向收口",
      tone: outcome === "complete" ? "success" : "warn",
      target: `${outcome ? `[${outcome}] ` : ""}${str("summary") || call.summary || "结束当前方向"}`,
      command: str("acceptance") || str("next_step"),
    };
  }
  if (call.name === "finding.report" || call.name === "finding.verify") {
    return {
      method: "",
      tag: call.name === "finding.report" ? "漏洞提报" : "复核结论",
      tone: "danger",
      target: str("title") || str("vulnerability_type") || call.summary || call.name,
      command: str("location"),
    };
  }

  const method = String(input.method ?? "").toUpperCase();
  const url = str("url");
  const host = str("host");
  const path = str("path");
  const command = str("command");
  if (method || url || (host && HTTP_TOOLS.has(call.name))) {
    return { method, target: url || path || host || call.name, command: "" };
  }
  if (command) return { method: "", tag: "沙箱命令", tone: "neutral", target: command.slice(0, 88), command };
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

/**
 * intentHeadline turns a 200-400 character objective into one readable line.
 * The list used to clamp the raw text to two lines, which cut exactly the part
 * that told two directions apart (the reviewed finding, the endpoint) and left
 * three different reviews looking identical.
 */
export function intentHeadline(objective: string): { kind: "复核" | "校准" | "主线"; text: string } {
  const review = objective.match(/^独立复核\s*Finding\s*「(.+?)」/);
  if (review?.[1]) {
    // Finding titles read "<漏洞名>—<接口>：<要求>"; the endpoint half is what the
    // operator compares, so drop the name and the trailing instructions.
    const body = review[1].replace(/^[^：—]{0,14}：/, "");
    const tail = body.includes("—") ? body.slice(body.indexOf("—") + 1) : body;
    return { kind: "复核", text: clipText(tail, 40) };
  }
  if (/^复查已排除的判断/.test(objective)) {
    return { kind: "校准", text: "核对排除依据是否成立" };
  }
  const target = firstTarget(objective);
  if (target) return { kind: "主线", text: target };
  return { kind: "主线", text: clipText(objective.split(/[，。；\n]/)[0] ?? objective, 40) };
}

// firstTarget prefers an endpoint over prose: "GET /rest/basket/30" beats
// "在账号A（srca@…）认证下 GET http://…".
function firstTarget(objective: string): string | null {
  const verb = objective.match(/\b(GET|POST|PUT|PATCH|DELETE|HEAD)\b/i)?.[1]?.toUpperCase() ?? "";
  // Slice the path off the raw string instead of going through URL(): URL()
  // percent-encodes CJK punctuation, which turned "/rest/basket/30（baseline）"
  // into "%EF%BC%88baseli…" in the list.
  const absolute = objective.match(/https?:\/\/[^\s，。（）)]+/)?.[0];
  const relative = objective.match(/(?:\/[/\w{}.$-]+){2,}/)?.[0];
  let path = "";
  if (absolute) {
    const start = absolute.indexOf("/", absolute.indexOf("://") + 3);
    path = start >= 0 ? absolute.slice(start) : "/";
  } else if (relative) {
    path = relative;
  }
  if (!path) return null;
  const short = clipText(path, 40);
  return verb ? `${verb} ${short}` : short;
}

function clipText(value: string, limit: number): string {
  const text = value.replace(/\s+/g, " ").trim();
  return text.length > limit ? `${text.slice(0, limit)}…` : text;
}

/**
 * failureReason answers "why did this fail" in one line. Tool calls store the
 * raw error in summary; without classification the UI only ever said "失败" and
 * the reader had to open the raw output to find out whether it was a timeout, a
 * policy refusal or a missing binary.
 */
export function failureReason(call: ToolCall): { label: string; detail: string } | null {
  if (call.status === "blocked") {
    return { label: "被策略拒绝", detail: clip(call.policy_reason ?? "范围或审批门禁未通过") };
  }
  if (call.status !== "failed") return null;
  const summary = (call.summary ?? "").trim();
  if (summary === "") return { label: "失败", detail: "工具没有返回原因，可在原始输出中查看" };
  const lower = summary.toLowerCase();
  if (lower.includes("start sandbox") || lower.includes("exit status 125")) {
    return { label: "沙箱启动失败", detail: clip(summary) };
  }
  if (lower.includes("deadline exceeded") || lower.includes("timeout") || summary.includes("超时")) {
    return { label: "超时", detail: clip(summary) };
  }
  if (lower.includes("egress") || lower.includes("denied") || lower.includes("refused by") || summary.includes("拒绝")) {
    return { label: "被代理拒绝", detail: clip(summary) };
  }
  if (lower.includes("no such host") || lower.includes("connection refused") || lower.includes("dial tcp")) {
    return { label: "连不上目标", detail: clip(summary) };
  }
  return { label: "失败", detail: clip(summary) };
}

function clip(value: string, limit = 140): string {
  const text = value.replace(/\s+/g, " ").trim();
  return text.length > limit ? `${text.slice(0, limit)}…` : text;
}
