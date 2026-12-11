"use client";

import { BookOpen, Plus, RefreshCw, Search, Sparkles, UploadCloud, Wrench } from "lucide-react";
import { useCallback, useEffect, useMemo, useState } from "react";
import { api } from "@/lib/api";
import { AppShell } from "@/components/layout/AppShell";
import { Badge } from "@/components/ui/Badge";
import { cn } from "@/components/ui/cn";
import { ConfirmDialog } from "@/components/ui/Modal";
import { Skeleton } from "@/components/ui/Skeleton";
import { useToast } from "@/components/ui/Toast";

type Skill = {
  id: string;
  manifest: { name: string; version: string; description: string; agents: string[]; mcps: string[] };
  content_hash: string;
  enabled: boolean;
  source?: string;
};

type MCPServer = {
  id: string;
  name: string;
  transport: string;
  endpoint?: string;
  command?: string;
  args?: string[];
  enabled: boolean;
};

type MCPTool = { name: string; description: string; schema_hash: string; enabled: boolean };

type CustomTool = {
  id: string;
  name: string;
  description: string;
  url_template: string;
  method: string;
  enabled: boolean;
};

const TOOL_HINTS: Record<string, string> = {
  "http.read": "仅 GET/HEAD 受控请求；连接前校验 Scope 并自动归档流量",
  "http.exchange": "全方法受控 HTTP 交互（支持 Multipart 上传与身份注入）；不自动跟随跨域重定向",
  "crawl.run": "受控同源确定性测绘：软 404 基线探测、BFS 抓取与前端 JS 打包隐藏 API 提取并自动入图",
  "crawl.frontier": "查看当前任务的未抓取同源 URL 边界队列",
  "js.endpoints": "静态解析前端 JS Bundle 提取潜在 API 路由、GraphQL 与内部前缀",
  "discovery.plan": "按 8 大高频漏洞族生成基线 / 探针 / 负对照三步最小验证方案",
  "discovery.compare": "JSON / HTML 语义级三方差分：剥离动态时间戳与流水号，识别归属越界并过滤软 404",
  "skill.load": "按需加载已启用 Skill 的主控总纲指令",
  "skill.kb_search": "Go 原生 Okapi BM25 章节检索：毫秒级定位内置 src-hunt 60+ 技法、规则与检查表小节行号",
  "skill.kb_read": "按路径与行号窗口定点精读 src-hunt 知识库、攻击链、检查表、Payload 参考或字典",
  "skill.corpus_query": "检索 397 条实战正负向 JSONL 语料（含 negative 常见假阳性反证与框架指纹）",
  "worker.checkpoint": "中途持久化已测端点、阶段发现与待验证假设，保障中断续跑零重复",
  "intent.finish": "方向三态显式收口契约（complete | partial | blocked），强制校验验收判据与证据绑定",
  "finding.report": "基于同一 Run 真实有效观察提报漏洞草稿（进入人工复核门禁）",
  "finding.verify": "独立复核上下文提交基线、证明与负对照三项核实结论",
  "fact.write": "向探索图写入带真实证据引用的正向/负向客观事实",
  "fact.correct": "基于新证据修正既有事实并自动标记受影响的下游结论",
  "bash.run": "每 Run 一次性隔离沙箱容器执行命令（内置 /etc/tianfa/src-hunt 与字典，流量经代理录制）",
  "command.run": "无网络离线工作区命令沙箱",
  "browser.run": "隔离浏览器自动化交互与页面快照截图留证",
  "traffic.search": "按 Host、路径、状态码或正文子串检索已录制 HTTP 流量",
  "traffic.get": "读取单条录制流量的请求/响应头与正文摘要",
  "traffic.blob": "分块按偏移读取大体积原始请求或响应正文，避免截断失真",
  "traffic.coverage": "统计当前任务已测方法、路径与状态码覆盖矩阵",
};

type ToolCategory = "all" | "kb" | "http" | "diff" | "exec" | "source" | "state";

const TOOL_CATEGORIES: { key: ToolCategory; label: string }[] = [
  { key: "all", label: "全部工具" },
  { key: "kb", label: "知识库与 Skill" },
  { key: "http", label: "HTTP 与测绘" },
  { key: "diff", label: "差分与漏洞" },
  { key: "exec", label: "沙箱与浏览器" },
  { key: "source", label: "白盒源码" },
  { key: "state", label: "状态与图谱" },
];

function toolCategory(name: string): ToolCategory {
  if (name.startsWith("skill.")) return "kb";
  if (name.startsWith("http.") || name.startsWith("crawl.") || name.startsWith("js.") || name.startsWith("traffic.") || name.startsWith("asset.")) return "http";
  if (name.startsWith("discovery.") || name.startsWith("finding.")) return "diff";
  if (name.startsWith("bash.") || name.startsWith("command.") || name.startsWith("browser.") || name.startsWith("workspace.")) return "exec";
  if (name.startsWith("source.")) return "source";
  return "state";
}

function toolHint(name: string): string {
  if (TOOL_HINTS[name]) return TOOL_HINTS[name];
  if (name.startsWith("skill.")) return "内置知识库检索或按需技能加载";
  if (name.startsWith("asset.")) return "客观资产登记、关联查询与 35+ 技术栈指纹富化";
  if (name.startsWith("bash.")) return "隔离沙箱容器内执行工具链，出站经记录代理";
  if (name.startsWith("browser.")) return "每 Run 独立 Playwright MCP 浏览器操作与截图取证";
  if (name.startsWith("crawl.")) return "受控同源测绘与前端端点提取";
  if (name.startsWith("source.")) return "白盒源码快照检索、AST 轮廓、调用链定位与快照 Diff";
  if (name.startsWith("traffic.")) return "录制流量检索与原始报文分块回读";
  if (name.startsWith("finding.")) return "漏洞草稿提报、独立复核与证据绑定";
  if (name.startsWith("workspace.")) return "任务隔离工作区文件读写";
  if (name.startsWith("experience.")) return "跨任务可迁移方法采用与正负反馈记录";
  if (name.startsWith("http.")) return "受控 HTTP 交互；连接前强制 Scope 校验";
  return "受控内置工具；每次调用均留存完整审计与证据归属";
}

function csrfToken(): string {
  return document.cookie.split("; ").find((p) => p.startsWith("tianfa_csrf="))?.split("=")[1] ?? "";
}

type Tab = "builtin" | "skills" | "mcp" | "custom";

export default function ToolsView() {
  const [bindings, setBindings] = useState<Record<string, boolean>>({});
  const [skills, setSkills] = useState<Skill[]>([]);
  const [servers, setServers] = useState<MCPServer[]>([]);
  const [mcpTools, setMcpTools] = useState<Record<string, MCPTool[]>>({});
  const [custom, setCustom] = useState<CustomTool[]>([]);
  const [loading, setLoading] = useState(true);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [nextBindings, nextSkills, nextServers, nextTools, nextCustom] = await Promise.all([
        api<Record<string, boolean>>("/tools"),
        api<Skill[]>("/skills").catch(() => [] as Skill[]),
        api<MCPServer[]>("/mcp-servers").catch(() => [] as MCPServer[]),
        api<Record<string, MCPTool[]>>("/mcp-tools").catch(() => ({}) as Record<string, MCPTool[]>),
        api<CustomTool[]>("/custom-tools").catch(() => [] as CustomTool[]),
      ]);
      setBindings(nextBindings);
      setSkills(nextSkills);
      setServers(nextServers);
      setMcpTools(nextTools);
      setCustom(nextCustom);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const enabledBuiltin = Object.values(bindings).filter(Boolean).length;

  return (
    <AppShell
      active="tools"
      title="工具与 Skill"
      subtitle={`${Object.keys(bindings).length} TOOLS · ${skills.length} SKILLS`}
      icon={<Wrench size={16} />}
      headerActions={
        <button
          type="button"
          onClick={() => void load()}
          title="刷新"
          className="flex h-7.5 w-7.5 items-center justify-center rounded-lg border border-[var(--tf-border)] text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
        >
          <RefreshCw size={13} />
        </button>
      }
      footerLeft={
        <>
          <span className="tf-mono tabular-nums">{enabledBuiltin} 个内置工具启用</span>
          <span className="h-3 w-px bg-[var(--tf-border)]" />
          <span className="tf-mono tabular-nums">{skills.length} 个 Skill</span>
          <span className="h-3 w-px bg-[var(--tf-border)]" />
          <span className="tf-mono tabular-nums">{servers.length} 个 MCP 服务</span>
        </>
      }
      footerRight={<span>策略变更对后续 Worker 运行立即生效</span>}
    >
      {({ isAdmin }) => (
        <ToolsInner
          isAdmin={isAdmin}
          bindings={bindings}
          skills={skills}
          servers={servers}
          mcpTools={mcpTools}
          custom={custom}
          loading={loading}
          onReload={load}
        />
      )}
    </AppShell>
  );
}

function ToolsInner({
  isAdmin,
  bindings,
  skills,
  servers,
  mcpTools,
  custom,
  loading,
  onReload,
}: {
  isAdmin: boolean;
  bindings: Record<string, boolean>;
  skills: Skill[];
  servers: MCPServer[];
  mcpTools: Record<string, MCPTool[]>;
  custom: CustomTool[];
  loading: boolean;
  onReload: () => Promise<void>;
}) {
  const toast = useToast();
  const [tab, setTab] = useState<Tab>("builtin");
  const [category, setCategory] = useState<ToolCategory>("all");
  const [toolQuery, setToolQuery] = useState("");
  const [busy, setBusy] = useState(false);
  const [pendingAction, setPendingAction] = useState<{ run: () => Promise<unknown>; success: string; desc: string } | null>(null);

  const [transport, setTransport] = useState("stdio");
  const [serverName, setServerName] = useState("");
  const [endpoint, setEndpoint] = useState("");
  const [command, setCommand] = useState("");
  const [args, setArgs] = useState("");

  const [customName, setCustomName] = useState("");
  const [customURL, setCustomURL] = useState("");
  const [customMethod, setCustomMethod] = useState("GET");
  const [customSchema, setCustomSchema] = useState('{"type":"object","properties":{}}');

  async function executePending() {
    if (!pendingAction) return;
    setBusy(true);
    try {
      await pendingAction.run();
      toast.success(pendingAction.success);
      await onReload();
    } catch (cause) {
      toast.error("操作失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
      setPendingAction(null);
    }
  }

  async function uploadSkill(file?: File) {
    if (!file) return;
    setBusy(true);
    try {
      const response = await fetch("/api/v1/skills", {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "application/zip", "X-CSRF-Token": csrfToken() },
        body: file,
      });
      if (!response.ok) {
        const problem = await response.json().catch(() => ({}));
        throw new Error(problem.detail || `上传失败 (${response.status})`);
      }
      toast.success("Skill 已安装");
      await onReload();
    } catch (cause) {
      toast.error("上传失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  async function addServer() {
    if (!serverName.trim() || busy) return;
    setBusy(true);
    try {
      await api("/mcp-servers", {
        method: "POST",
        body: JSON.stringify({
          name: serverName.trim(),
          transport,
          endpoint: transport === "streamable_http" ? endpoint.trim() : "",
          command: transport === "stdio" ? command.trim() : "",
          args: transport === "stdio" ? args.trim().split(/\s+/).filter(Boolean) : [],
        }),
      });
      setServerName("");
      setEndpoint("");
      setCommand("");
      setArgs("");
      toast.success("MCP 服务已登记（默认关闭）");
      await onReload();
    } catch (cause) {
      toast.error("登记失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  async function addCustom() {
    if (!customName.trim() || !customURL.trim() || busy) return;
    setBusy(true);
    try {
      await api("/custom-tools", {
        method: "POST",
        body: JSON.stringify({
          name: customName.trim(),
          description: "自定义只读 HTTP 工具",
          url_template: customURL.trim(),
          method: customMethod,
          input_schema: JSON.parse(customSchema),
        }),
      });
      setCustomName("");
      setCustomURL("");
      toast.success("自定义工具已登记（默认关闭）");
      await onReload();
    } catch (cause) {
      toast.error("登记失败", cause instanceof Error ? cause.message : undefined);
    } finally {
      setBusy(false);
    }
  }

  const filteredBuiltins = useMemo(() => {
    const q = toolQuery.trim().toLowerCase();
    return Object.entries(bindings)
      .filter(([name]) => (category === "all" ? true : toolCategory(name) === category))
      .filter(([name]) => (!q ? true : name.toLowerCase().includes(q) || toolHint(name).toLowerCase().includes(q)))
      .sort(([a], [b]) => a.localeCompare(b));
  }, [bindings, category, toolQuery]);

  const inputClass =
    "h-9 w-full rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] px-3 text-[12.5px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent)]";

  return (
    <div className="mx-auto max-w-[1040px] space-y-5 p-6">
      <div className="inline-flex items-center gap-1 rounded-xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-1">
        {[
          { key: "builtin" as Tab, label: "内置工具" },
          { key: "skills" as Tab, label: "Skill" },
          { key: "mcp" as Tab, label: "MCP 服务" },
          { key: "custom" as Tab, label: "自定义 HTTP 工具" },
        ].map((item) => (
          <button
            key={item.key}
            type="button"
            onClick={() => setTab(item.key)}
            className={cn(
              "h-7.5 rounded-lg px-3.5 text-[12.5px] font-medium transition",
              tab === item.key
                ? "bg-[var(--tf-active)] text-[var(--tf-text)]"
                : "text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text-secondary)]",
            )}
          >
            {item.label}
          </button>
        ))}
      </div>

      {loading ? (
        <div className="grid gap-3 sm:grid-cols-2">
          <Skeleton className="h-24 w-full" />
          <Skeleton className="h-24 w-full" />
        </div>
      ) : tab === "builtin" ? (
        <div className="space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-2.5">
            <div className="flex flex-wrap items-center gap-1">
              {TOOL_CATEGORIES.map((cat) => (
                <button
                  key={cat.key}
                  type="button"
                  onClick={() => setCategory(cat.key)}
                  className={cn(
                    "h-7 rounded-lg px-2.5 text-[11.5px] font-medium transition",
                    category === cat.key
                      ? "bg-[var(--tf-accent-soft)] text-[var(--tf-accent)] shadow-[inset_0_0_0_1px_var(--tf-accent-border)]"
                      : "text-[var(--tf-text-muted)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text-secondary)]",
                  )}
                >
                  {cat.label}
                </button>
              ))}
            </div>
            <div className="relative flex items-center">
              <Search size={12.5} className="pointer-events-none absolute left-2.5 text-[var(--tf-text-muted)]" />
              <input
                value={toolQuery}
                onChange={(e) => setToolQuery(e.target.value)}
                placeholder="搜索工具名或功能说明…"
                className="h-8 w-[220px] rounded-lg border border-[var(--tf-border-strong)] bg-[var(--tf-surface)] pr-3 pl-7.5 text-[12px] text-[var(--tf-text)] outline-none placeholder:text-[var(--tf-text-muted)] focus:border-[var(--tf-accent-border)]"
              />
            </div>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            {filteredBuiltins.map(([name, enabled]) => (
              <div
                key={name}
                className="flex flex-col justify-between gap-3 rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-4 shadow-[var(--tf-highlight)]"
              >
                <div>
                  <div className="flex items-center justify-between gap-2">
                    <span className="tf-mono text-[13px] font-semibold text-[var(--tf-text)]">{name}</span>
                    <Badge tone={enabled ? "success" : "neutral"} dot>
                      {enabled ? "已启用" : "已关闭"}
                    </Badge>
                  </div>
                  <p className="mt-1.5 text-[12px] leading-relaxed text-[var(--tf-text-muted)]">{toolHint(name)}</p>
                </div>
                {isAdmin && (
                  <div>
                    <button
                      type="button"
                      disabled={busy}
                      onClick={() =>
                        setPendingAction({
                          desc: `确认${enabled ? "关闭" : "启用"}内置工具 ${name}？后续 Worker 调用将立即受影响。`,
                          success: enabled ? `${name} 已关闭` : `${name} 已启用`,
                          run: () =>
                            api(`/tools/${encodeURIComponent(name)}/binding`, {
                              method: "PUT",
                              body: JSON.stringify({ enabled: !enabled }),
                            }),
                        })
                      }
                      className="h-7.5 rounded-lg border border-[var(--tf-border-strong)] px-3 text-[12px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)] hover:text-[var(--tf-text)]"
                    >
                      {enabled ? "关闭" : "启用"}
                    </button>
                  </div>
                )}
              </div>
            ))}
          </div>
        </div>
      ) : tab === "skills" ? (
        <div className="space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <span className="text-[12.5px] text-[var(--tf-text-secondary)]">
              默认仅注入名称与简介，Worker 按需调用 skill.load 读取全文。
            </span>
            {isAdmin && (
              <label className="inline-flex h-8.5 cursor-pointer items-center gap-1.5 rounded-xl bg-[var(--tf-accent)] px-3.5 text-[12.5px] font-medium text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)]">
                <UploadCloud size={14} /> 上传 Skill ZIP
                <input
                  type="file"
                  accept=".zip,application/zip"
                  disabled={busy}
                  className="hidden"
                  onChange={(e) => {
                    void uploadSkill(e.target.files?.[0]);
                    e.target.value = "";
                  }}
                />
              </label>
            )}
          </div>

          {skills.length === 0 ? (
            <div className="rounded-2xl border border-dashed border-[var(--tf-border)] py-14 text-center text-[13px] text-[var(--tf-text-muted)]">
              尚未安装任何 Skill
            </div>
          ) : (
            <div className="space-y-3">
              {skills.map((item) => (
                <div key={item.id} className="rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5 shadow-[var(--tf-highlight)]">
                  <div className="flex flex-wrap items-center gap-2">
                    <BookOpen size={15} className="text-[var(--tf-accent)]" />
                    <span className="text-[14px] font-semibold text-[var(--tf-text)]">{item.manifest.name}</span>
                    <Badge tone="neutral">v{item.manifest.version}</Badge>
                    {(item.source === "builtin" || item.manifest.name === "src-hunt") && (
                      <Badge tone="accent">官方内置全量知识库</Badge>
                    )}
                    <Badge tone={item.enabled ? "success" : "neutral"} dot>
                      {item.enabled ? "已启用" : "已关闭"}
                    </Badge>
                    <span className="tf-mono ml-auto text-[11px] text-[var(--tf-text-muted)]">
                      {item.content_hash.slice(0, 12)}
                    </span>
                  </div>
                  <p className="mt-2 text-[12.5px] leading-relaxed text-[var(--tf-text-secondary)]">
                    {item.manifest.description}
                  </p>

                  {item.manifest.name === "src-hunt" && (
                    <div className="mt-4 space-y-3 rounded-xl border border-[var(--tf-border)] bg-[var(--tf-canvas)]/70 p-4">
                      <div className="flex flex-wrap items-center gap-2 text-[12px] font-medium text-[var(--tf-text)]">
                        <Sparkles size={13} className="text-[var(--tf-planner)]" />
                        <span>已嵌入 148 个原版文件（编译进单二进制 + 挂载于沙箱 /etc/tianfa/src-hunt/）：</span>
                      </div>
                      <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                        {[
                          { label: "专项技法手册", val: "60 篇" },
                          { label: "执行与证据门禁", val: "13 份" },
                          { label: "场景检查表 & 攻击链", val: "22 份" },
                          { label: "实战正负经验语料", val: "397 条" },
                        ].map((stat) => (
                          <div key={stat.label} className="rounded-lg border border-[var(--tf-border)] bg-[var(--tf-surface)] px-3 py-2">
                            <div className="text-[11px] text-[var(--tf-text-muted)]">{stat.label}</div>
                            <div className="tf-mono mt-0.5 text-[14px] font-semibold text-[var(--tf-accent)]">{stat.val}</div>
                          </div>
                        ))}
                      </div>
                      <p className="text-[11.5px] leading-relaxed text-[var(--tf-text-muted)]">
                        检索链路：Planner 与 Worker 通过 <code className="tf-mono text-[var(--tf-text-secondary)]">skill.kb_search</code>（中文双字 Bigram + 英文子词 Okapi BM25）毫秒级定位小节 →{" "}
                        <code className="tf-mono text-[var(--tf-text-secondary)]">skill.kb_read</code> 按行号窗口定点精读 →{" "}
                        <code className="tf-mono text-[var(--tf-text-secondary)]">skill.corpus_query</code> 核对假阳性反证，既享完整知识深度又不膨胀上下文。
                      </p>
                    </div>
                  )}

                  {isAdmin && (
                    <div className="mt-3">
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() =>
                          setPendingAction({
                            desc: `确认${item.enabled ? "关闭" : "启用"} Skill「${item.manifest.name}」？`,
                            success: "Skill 状态已更新",
                            run: () => api(`/skills/${item.id}`, { method: "PUT", body: JSON.stringify({ enabled: !item.enabled }) }),
                          })
                        }
                        className="h-7.5 rounded-lg border border-[var(--tf-border-strong)] px-3 text-[12px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)]"
                      >
                        {item.enabled ? "关闭" : "启用"}
                      </button>
                    </div>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>
      ) : tab === "mcp" ? (
        <div className="space-y-4">
          {isAdmin && (
            <div className="space-y-3 rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5">
              <div className="grid gap-3 sm:grid-cols-2">
                <input value={serverName} onChange={(e) => setServerName(e.target.value)} placeholder="服务名称，例如 browser" className={inputClass} />
                <select value={transport} onChange={(e) => setTransport(e.target.value)} className={inputClass}>
                  <option value="stdio">stdio（隔离容器）</option>
                  <option value="streamable_http">Streamable HTTP</option>
                </select>
              </div>
              {transport === "stdio" ? (
                <div className="grid gap-3 sm:grid-cols-2">
                  <input value={command} onChange={(e) => setCommand(e.target.value)} placeholder="容器镜像" className={inputClass} />
                  <input value={args} onChange={(e) => setArgs(e.target.value)} placeholder="启动参数（空格分隔，可选）" className={inputClass} />
                </div>
              ) : (
                <input value={endpoint} onChange={(e) => setEndpoint(e.target.value)} placeholder="https://mcp.example.com/mcp" className={inputClass} />
              )}
              <button
                type="button"
                disabled={busy || !serverName.trim()}
                onClick={() => void addServer()}
                className="inline-flex h-8.5 items-center gap-1.5 rounded-xl bg-[var(--tf-accent)] px-3.5 text-[12px] font-medium text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)] disabled:opacity-40"
              >
                <Plus size={13} /> 登记 MCP 服务
              </button>
            </div>
          )}

          {servers.length === 0 ? (
            <div className="rounded-2xl border border-dashed border-[var(--tf-border)] py-14 text-center text-[13px] text-[var(--tf-text-muted)]">
              尚未登记 MCP 服务
            </div>
          ) : (
            <div className="space-y-3">
              {servers.map((server) => (
                <div key={server.id} className="rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-[14px] font-semibold text-[var(--tf-text)]">{server.name}</span>
                    <Badge tone="neutral">{server.transport}</Badge>
                    <Badge tone={server.enabled ? "success" : "neutral"}>{server.enabled ? "已启用" : "已关闭"}</Badge>
                  </div>
                  <p className="tf-mono mt-1.5 text-[12px] text-[var(--tf-text-muted)]">
                    {server.transport === "stdio" ? `容器 ${server.command}` : server.endpoint}
                  </p>
                  {isAdmin && (
                    <div className="mt-3 flex gap-2">
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() =>
                          setPendingAction({
                            desc: `重新发现 ${server.name} 的工具列表？Schema 变更的工具将自动关闭。`,
                            success: "MCP 工具发现已更新",
                            run: () => api(`/mcp-servers/${server.name}/discover`, { method: "POST" }),
                          })
                        }
                        className="h-7.5 rounded-lg border border-[var(--tf-border-strong)] px-3 text-[12px] text-[var(--tf-text)] hover:bg-[var(--tf-hover)]"
                      >
                        发现工具
                      </button>
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() =>
                          setPendingAction({
                            desc: `确认${server.enabled ? "关闭" : "启用"} MCP 服务 ${server.name}？`,
                            success: "MCP 服务状态已更新",
                            run: () =>
                              api(`/mcp-servers/${server.name}`, {
                                method: "PUT",
                                body: JSON.stringify({ enabled: !server.enabled }),
                              }),
                          })
                        }
                        className="h-7.5 rounded-lg px-3 text-[12px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)]"
                      >
                        {server.enabled ? "关闭服务" : "启用服务"}
                      </button>
                    </div>
                  )}
                  {(mcpTools[server.name] ?? []).length > 0 && (
                    <div className="mt-3 divide-y divide-[var(--tf-border)] rounded-xl border border-[var(--tf-border)] bg-[var(--tf-canvas)]/50">
                      {(mcpTools[server.name] ?? []).map((t) => (
                        <div key={t.name} className="grid grid-cols-[160px_minmax(0,1fr)_64px_64px] items-center gap-3 px-3.5 py-2 text-[12px]">
                          <span className="tf-mono truncate text-[var(--tf-text)]">{t.name}</span>
                          <span className="truncate text-[var(--tf-text-muted)]">{t.description}</span>
                          <Badge tone={t.enabled ? "success" : "neutral"}>{t.enabled ? "启用" : "关闭"}</Badge>
                          {isAdmin && (
                            <button
                              type="button"
                              disabled={busy}
                              onClick={() =>
                                setPendingAction({
                                  desc: `确认${t.enabled ? "关闭" : "启用"} MCP 工具 ${t.name}？`,
                                  success: "MCP 工具状态已更新",
                                  run: () =>
                                    api(`/mcp-servers/${server.name}/tools/${encodeURIComponent(t.name)}`, {
                                      method: "PUT",
                                      body: JSON.stringify({ enabled: !t.enabled }),
                                    }),
                                })
                              }
                              className="text-right text-[11.5px] text-[var(--tf-accent)] hover:underline"
                            >
                              {t.enabled ? "关闭" : "启用"}
                            </button>
                          )}
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>
      ) : (
        <div className="space-y-4">
          {isAdmin && (
            <div className="space-y-3 rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5">
              <div className="grid gap-3 sm:grid-cols-2">
                <input value={customName} onChange={(e) => setCustomName(e.target.value)} placeholder="工具名，例如 headers" className={inputClass} />
                <select value={customMethod} onChange={(e) => setCustomMethod(e.target.value)} className={inputClass}>
                  <option>GET</option>
                  <option>HEAD</option>
                </select>
              </div>
              <input value={customURL} onChange={(e) => setCustomURL(e.target.value)} placeholder="URL 模板，例如 https://example.com/path/{{id}}" className={inputClass} />
              <textarea
                rows={3}
                spellCheck={false}
                value={customSchema}
                onChange={(e) => setCustomSchema(e.target.value)}
                className="tf-mono w-full rounded-xl border border-[var(--tf-border-strong)] bg-[var(--tf-canvas)] p-3 text-[12px] text-[var(--tf-text)] outline-none focus:border-[var(--tf-accent)]"
              />
              <button
                type="button"
                disabled={busy || !customName.trim() || !customURL.trim()}
                onClick={() => void addCustom()}
                className="inline-flex h-8.5 items-center gap-1.5 rounded-xl bg-[var(--tf-accent)] px-3.5 text-[12px] font-medium text-[var(--tf-on-accent)] hover:bg-[var(--tf-accent-hover)] disabled:opacity-40"
              >
                <Plus size={13} /> 登记自定义工具
              </button>
            </div>
          )}

          {custom.length === 0 ? (
            <div className="rounded-2xl border border-dashed border-[var(--tf-border)] py-14 text-center text-[13px] text-[var(--tf-text-muted)]">
              暂无自定义 HTTP 工具
            </div>
          ) : (
            <div className="space-y-3">
              {custom.map((item) => (
                <div key={item.id} className="rounded-2xl border border-[var(--tf-border)] bg-[var(--tf-surface)] p-5">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="tf-mono text-[13.5px] font-semibold text-[var(--tf-text)]">custom__{item.name}</span>
                    <Badge tone="accent">{item.method}</Badge>
                    <Badge tone={item.enabled ? "success" : "neutral"}>{item.enabled ? "已启用" : "已关闭"}</Badge>
                  </div>
                  <p className="tf-mono mt-1.5 text-[12px] text-[var(--tf-text-muted)]">{item.url_template}</p>
                  {isAdmin && (
                    <div className="mt-3">
                      <button
                        type="button"
                        disabled={busy}
                        onClick={() =>
                          setPendingAction({
                            desc: `确认${item.enabled ? "关闭" : "启用"}自定义工具 custom__${item.name}？`,
                            success: "自定义工具状态已更新",
                            run: () =>
                              api(`/custom-tools/${item.name}`, {
                                method: "PUT",
                                body: JSON.stringify({ enabled: !item.enabled }),
                              }),
                          })
                        }
                        className="h-7.5 rounded-lg border border-[var(--tf-border-strong)] px-3 text-[12px] text-[var(--tf-text-secondary)] hover:bg-[var(--tf-hover)]"
                      >
                        {item.enabled ? "关闭" : "启用"}
                      </button>
                    </div>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>
      )}

      <ConfirmDialog
        open={Boolean(pendingAction)}
        title="确认变更工具策略？"
        description={pendingAction?.desc ?? ""}
        confirmLabel="确认生效"
        busy={busy}
        onConfirm={() => void executePending()}
        onClose={() => setPendingAction(null)}
      />
    </div>
  );
}
