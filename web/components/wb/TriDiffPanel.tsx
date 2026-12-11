"use client";

import { AlertTriangle, Check, Copy, FileCode2, GitCompare, Loader2, Sparkles } from "lucide-react";
import { useEffect, useMemo, useState } from "react";
import type { Finding, Traffic } from "./types";
import { cn } from "@/components/ui/cn";

type TriDiffPanelProps = {
  traffic: Traffic[];
  findings: Finding[];
  compact?: boolean;
};

type SlotBody = {
  request: string;
  response: string;
  normalizedJson: Record<string, string> | null;
  volatileKeys: string[];
};

const VOLATILE_KEYS = new Set([
  "timestamp", "ts", "time", "server_time", "created_at", "updated_at",
  "request_id", "requestid", "trace_id", "traceid", "nonce", "csrf_token", "cost_ms",
]);

const OWNERSHIP_KEYS = new Set([
  "id", "uid", "user_id", "userid", "owner", "owner_id", "account_id",
  "tenant_id", "org_id", "order_id", "order_no", "username", "email", "phone", "mobile",
]);

function parseUrlParts(item: Traffic): { host: string; path: string } {
  if (item.host && item.path) return { host: item.host, path: item.path };
  try {
    const u = new URL(item.url);
    return { host: u.host, path: `${u.pathname}${u.search}` };
  } catch {
    return { host: item.host ?? "", path: item.path ?? item.url };
  }
}

function extractHttpBody(raw: string): string {
  const splitCrLf = raw.indexOf("\r\n\r\n");
  if (splitCrLf >= 0 && raw.startsWith("HTTP/")) return raw.slice(splitCrLf + 4).trim();
  const splitLf = raw.indexOf("\n\n");
  if (splitLf >= 0 && raw.startsWith("HTTP/")) return raw.slice(splitLf + 2).trim();
  return raw.trim();
}

function flattenJson(
  value: unknown,
  prefix = "",
  out: Record<string, string> = {},
  volatiles: string[] = [],
): { flat: Record<string, string>; volatiles: string[] } {
  if (value && typeof value === "object" && !Array.isArray(value)) {
    for (const [k, v] of Object.entries(value as Record<string, unknown>)) {
      const path = prefix ? `${prefix}.${k}` : k;
      if (VOLATILE_KEYS.has(k.toLowerCase())) {
        volatiles.push(path);
        out[path] = "<动态噪声已剥离>";
      } else {
        flattenJson(v, path, out, volatiles);
      }
    }
    return { flat: out, volatiles };
  }
  if (Array.isArray(value)) {
    out[`${prefix}[]`] = `[数组 ${value.length} 项]`;
    if (value.length > 0) flattenJson(value[0], `${prefix}[0]`, out, volatiles);
    return { flat: out, volatiles };
  }
  out[prefix || "$"] = String(value);
  return { flat: out, volatiles };
}

function parseSlot(requestRaw: string, responseRaw: string): SlotBody {
  const body = extractHttpBody(responseRaw);
  try {
    if (body.startsWith("{") || body.startsWith("[")) {
      const parsed = JSON.parse(body);
      const { flat, volatiles } = flattenJson(parsed);
      return { request: requestRaw, response: responseRaw, normalizedJson: flat, volatileKeys: volatiles };
    }
  } catch {
    /* non-JSON */
  }
  return { request: requestRaw, response: responseRaw, normalizedJson: null, volatileKeys: [] };
}

async function fetchTrafficRaw(id: string, part: "request" | "response"): Promise<string> {
  const res = await fetch(`/api/v1/traffic/${encodeURIComponent(id)}/body?part=${part}`, {
    credentials: "same-origin",
  });
  if (!res.ok) return "";
  const text = await res.text();
  return text.slice(0, 24000);
}

export default function TriDiffPanel({ traffic, findings, compact = false }: TriDiffPanelProps) {
  const [baselineId, setBaselineId] = useState("");
  const [proofId, setProofId] = useState("");
  const [controlId, setControlId] = useState("");
  const [slots, setSlots] = useState<{ base?: SlotBody; proof?: SlotBody; ctrl?: SlotBody }>({});
  const [loading, setLoading] = useState(false);
  const [copied, setCopied] = useState<"" | "curl" | "md">("");

  function autoPickTriplet() {
    const normalizePath = (p: string) => p.split("?")[0].replace(/\/\d+\b/g, "/{id}");
    const groups = new Map<string, Traffic[]>();
    for (const item of traffic) {
      const { host, path } = parseUrlParts(item);
      const key = `${item.method} ${host}${normalizePath(path)}`;
      const list = groups.get(key) ?? [];
      list.push(item);
      groups.set(key, list);
    }
    for (const list of groups.values()) {
      if (list.length >= 3) {
        setBaselineId(list[0].id);
        setProofId(list[1].id);
        setControlId(list[2].id);
        return;
      }
    }
    if (traffic.length >= 3) {
      setBaselineId(traffic[0].id);
      setProofId(traffic[1].id);
      setControlId(traffic[2].id);
    }
  }

  useEffect(() => {
    if (!baselineId && !proofId && !controlId && traffic.length >= 3) {
      autoPickTriplet();
    }
  }, [traffic]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    let active = true;
    async function loadBodies() {
      if (!baselineId && !proofId && !controlId) return;
      setLoading(true);
      try {
        const [bReq, bRes, pReq, pRes, cReq, cRes] = await Promise.all([
          baselineId ? fetchTrafficRaw(baselineId, "request") : Promise.resolve(""),
          baselineId ? fetchTrafficRaw(baselineId, "response") : Promise.resolve(""),
          proofId ? fetchTrafficRaw(proofId, "request") : Promise.resolve(""),
          proofId ? fetchTrafficRaw(proofId, "response") : Promise.resolve(""),
          controlId ? fetchTrafficRaw(controlId, "request") : Promise.resolve(""),
          controlId ? fetchTrafficRaw(controlId, "response") : Promise.resolve(""),
        ]);
        if (!active) return;
        setSlots({
          base: baselineId ? parseSlot(bReq, bRes) : undefined,
          proof: proofId ? parseSlot(pReq, pRes) : undefined,
          ctrl: controlId ? parseSlot(cReq, cRes) : undefined,
        });
      } finally {
        if (active) setLoading(false);
      }
    }
    void loadBodies();
    return () => {
      active = false;
    };
  }, [baselineId, proofId, controlId]);

  const diffSummary = useMemo(() => {
    const b = slots.base?.normalizedJson;
    const p = slots.proof?.normalizedJson;
    const c = slots.ctrl?.normalizedJson;
    if (!b || !p) return null;
    const allKeys = Array.from(new Set([...Object.keys(b), ...Object.keys(p), ...(c ? Object.keys(c) : [])])).sort();
    const sharedOwners: string[] = [];
    for (const k of allKeys) {
      const leaf = k.split(".").pop()?.toLowerCase() ?? "";
      if (OWNERSHIP_KEYS.has(leaf) && b[k] && b[k] === p[k] && (!c || c[k] !== p[k])) {
        sharedOwners.push(`${k} = ${b[k]}`);
      }
    }
    return { allKeys, sharedOwners };
  }, [slots]);

  const proofMeta = traffic.find((t) => t.id === proofId);
  const baseMeta = traffic.find((t) => t.id === baselineId);
  const ctrlMeta = traffic.find((t) => t.id === controlId);

  function copyCurl() {
    if (!proofMeta) return;
    const raw = slots.proof?.request ?? "";
    const lines = raw.split(/\r?\n/);
    const headerFlags: string[] = [];
    let bodyStart = -1;
    for (let i = 1; i < lines.length; i++) {
      const line = lines[i];
      if (!line.trim()) {
        bodyStart = i + 1;
        break;
      }
      const idx = line.indexOf(":");
      if (idx > 0) {
        const hName = line.slice(0, idx).trim();
        if (!["host", "content-length", "connection"].includes(hName.toLowerCase())) {
          headerFlags.push(`-H '${hName}: ${line.slice(idx + 1).trim().replace(/'/g, "'\\''")}'`);
        }
      }
    }
    const reqBody = bodyStart > 0 ? lines.slice(bodyStart).join("\n").trim() : "";
    const dataFlag = reqBody ? ` --data-raw '${reqBody.replace(/'/g, "'\\''")}'` : "";
    const curl = `curl -i -s -k -X ${proofMeta.method} ${headerFlags.join(" ")}${dataFlag} '${proofMeta.url}'`;
    void navigator.clipboard.writeText(curl);
    setCopied("curl");
    window.setTimeout(() => setCopied(""), 1800);
  }

  function copySrcMarkdown() {
    const f = findings[0];
    const proofParts = proofMeta ? parseUrlParts(proofMeta) : { host: "", path: "目标接口" };
    const md = [
      `## 漏洞标题：${f?.title ?? `${proofParts.path} 权限/逻辑边界缺陷`}`,
      `- **漏洞类型**：${f?.vulnerability_type ?? "访问控制 / 差分异常"}`,
      `- **风险等级**：${f?.severity?.toUpperCase() ?? "HIGH"}`,
      `- **影响位置**：\`${proofMeta?.method ?? "GET"} ${proofMeta?.url ?? f?.location ?? ""}\``,
      "",
      "### 三态对照实证（天罚 Tri-Diff 语义归一化核验）",
      `1. **基线（Baseline）**：\`${baseMeta?.method ?? ""} ${baseMeta?.url ?? ""}\` → HTTP ${baseMeta?.status_code ?? "-"} (${baseMeta?.response_bytes ?? 0} B)`,
      `2. **探针（Proof）**：\`${proofMeta?.method ?? ""} ${proofMeta?.url ?? ""}\` → HTTP ${proofMeta?.status_code ?? "-"} (${proofMeta?.response_bytes ?? 0} B)`,
      `3. **负对照（Control）**：\`${ctrlMeta?.method ?? ""} ${ctrlMeta?.url ?? ""}\` → HTTP ${ctrlMeta?.status_code ?? "-"} (${ctrlMeta?.response_bytes ?? 0} B)`,
      diffSummary && diffSummary.sharedOwners.length > 0
        ? `- **跨身份命中相同对象归属字段**：\`${diffSummary.sharedOwners.join(", ")}\``
        : "",
      "",
      "### Proof 原始响应片段",
      "```http",
      (slots.proof?.response ?? "").slice(0, 1200),
      "```",
    ]
      .filter(Boolean)
      .join("\n");
    void navigator.clipboard.writeText(md);
    setCopied("md");
    window.setTimeout(() => setCopied(""), 1800);
  }

  return (
    <section className="rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-4 shadow-[var(--tf-highlight)]">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <GitCompare size={15} className="text-[var(--tf-accent)]" />
          <h3 className="text-[13px] font-semibold text-[var(--tf-text)]">
            三联语义差分实验室（Baseline / Proof / Control）
          </h3>
        </div>

        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            onClick={autoPickTriplet}
            disabled={traffic.length < 3}
            className="inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface-2)] px-2.5 text-[11.5px] font-medium text-[var(--tf-text)] transition hover:border-[var(--tf-accent-border)] hover:text-[var(--tf-accent)] disabled:opacity-45"
          >
            <Sparkles size={11.5} /> 自动配对三元组
          </button>
          <button
            type="button"
            onClick={copyCurl}
            disabled={!proofMeta}
            className="inline-flex h-7 items-center gap-1 rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface-2)] px-2.5 text-[11.5px] font-medium text-[var(--tf-text)] transition hover:border-[var(--tf-accent-border)] hover:text-[var(--tf-accent)] disabled:opacity-45"
          >
            {copied === "curl" ? <Check size={11.5} /> : <Copy size={11.5} />}
            {copied === "curl" ? "已复制 curl" : "复制 curl"}
          </button>
          <button
            type="button"
            onClick={copySrcMarkdown}
            disabled={!proofMeta}
            className="inline-flex h-7 items-center gap-1 rounded-lg bg-[var(--tf-accent)] px-2.5 text-[11.5px] font-medium text-[var(--tf-on-accent)] transition hover:bg-[var(--tf-accent-hover)] disabled:opacity-45"
          >
            {copied === "md" ? <Check size={11.5} /> : <FileCode2 size={11.5} />}
            {copied === "md" ? "已复制报告" : "复制 SRC Markdown"}
          </button>
        </div>
      </div>

      <div className={cn("mb-3 grid gap-2", compact ? "grid-cols-1" : "grid-cols-1 md:grid-cols-3")}>
        {[
          { label: "① 基线 (Baseline · 原身份/正常值)", val: baselineId, set: setBaselineId },
          { label: "② 探针 (Proof · 跨身份/最小变体)", val: proofId, set: setProofId },
          { label: "③ 负对照 (Control · 不存在ID/匿名)", val: controlId, set: setControlId },
        ].map((slot) => (
          <label key={slot.label} className="block space-y-1">
            <span className="text-[11px] font-medium text-[var(--tf-text-muted)]">{slot.label}</span>
            <select
              value={slot.val}
              onChange={(e) => slot.set(e.target.value)}
              className="h-8 w-full rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-2 text-[11.5px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent-border)]"
            >
              <option value="">选择流量记录…</option>
              {traffic.map((t) => {
                const { path } = parseUrlParts(t);
                return (
                  <option key={t.id} value={t.id}>
                    [{t.status_code}] {t.method} {path.slice(0, 38)} ({t.response_bytes}B)
                  </option>
                );
              })}
            </select>
          </label>
        ))}
      </div>

      {loading && (
        <div className="mb-2 flex items-center gap-1.5 text-[12px] text-[var(--tf-text-muted)]">
          <Loader2 size={13} className="animate-spin" /> 正在读取并归一化三组原始报文…
        </div>
      )}

      {diffSummary && diffSummary.sharedOwners.length > 0 && (
        <div className="mb-3 flex items-start gap-2 rounded-xl border border-[var(--tf-danger-border)] bg-[var(--tf-danger-soft)] px-3 py-2 text-[12px] text-[var(--tf-danger)]">
          <AlertTriangle size={14} className="mt-0.5 shrink-0" />
          <div>
            <span className="font-semibold">语义归属命中告警：</span>
            剥离动态噪声后，探针与基线返回了相同的业务归属字段（且与负对照不同）：
            <span className="tf-mono ml-1.5 font-semibold">{diffSummary.sharedOwners.join(" · ")}</span>
          </div>
        </div>
      )}

      {diffSummary ? (
        <div className="max-h-[260px] overflow-auto rounded-xl border border-[var(--tf-border)] bg-[var(--tf-canvas)]">
          <table className="w-full border-collapse text-left text-[11.5px]">
            <thead className="sticky top-0 bg-[var(--tf-surface-2)] text-[var(--tf-text-secondary)]">
              <tr className="border-b border-[var(--tf-border)]">
                <th className="px-2.5 py-2 font-medium">JSON 字段路径</th>
                <th className="px-2.5 py-2 font-medium">Baseline</th>
                <th className="px-2.5 py-2 font-medium">Proof（探针）</th>
                <th className="px-2.5 py-2 font-medium">Control（负对照）</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[var(--tf-border)]">
              {diffSummary.allKeys.slice(0, 45).map((key) => {
                const bv = slots.base?.normalizedJson?.[key] ?? "—";
                const pv = slots.proof?.normalizedJson?.[key] ?? "—";
                const cv = slots.ctrl?.normalizedJson?.[key] ?? "—";
                const leaf = key.split(".").pop()?.toLowerCase() ?? "";
                const ownerLeak = OWNERSHIP_KEYS.has(leaf) && bv === pv && bv !== "—" && pv !== cv;
                return (
                  <tr
                    key={key}
                    className={cn(ownerLeak ? "bg-[var(--tf-danger-soft)] text-[var(--tf-danger)]" : "text-[var(--tf-text)]")}
                  >
                    <td className="tf-mono px-2.5 py-1.5">{key}</td>
                    <td className="tf-mono px-2.5 py-1.5 text-[var(--tf-text-secondary)]">{bv.slice(0, 48)}</td>
                    <td className={cn("tf-mono px-2.5 py-1.5", ownerLeak && "font-semibold")}>{pv.slice(0, 48)}</td>
                    <td className="tf-mono px-2.5 py-1.5 text-[var(--tf-text-muted)]">{cv.slice(0, 48)}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      ) : (slots.base || slots.proof || slots.ctrl) ? (
        <div className={cn("grid gap-2", compact ? "grid-cols-1" : "grid-cols-1 md:grid-cols-3")}>
          {[
            { title: "Baseline 响应预览", raw: slots.base?.response },
            { title: "Proof 响应预览", raw: slots.proof?.response },
            { title: "Control 响应预览", raw: slots.ctrl?.response },
          ].map((col) => (
            <div
              key={col.title}
              className="max-h-[180px] overflow-auto rounded-xl border border-[var(--tf-border)] bg-[var(--tf-canvas)] p-2.5"
            >
              <div className="mb-1 text-[11px] font-medium text-[var(--tf-text-muted)]">{col.title}</div>
              <pre className="tf-mono whitespace-pre-wrap break-all text-[11px] text-[var(--tf-text-secondary)]">
                {extractHttpBody(col.raw ?? "").slice(0, 600) || "(空)"}
              </pre>
            </div>
          ))}
        </div>
      ) : (
        <p className="text-[12px] text-[var(--tf-text-muted)]">
          选择至少两条同接口流量（或等待任务产生 ≥3 条流量自动配对），即可剥离时间戳与请求流水号对比核心业务字段差异。
        </p>
      )}
    </section>
  );
}
