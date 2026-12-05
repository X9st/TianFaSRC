"use client";

import { Loader2, Plus, RefreshCw, UploadCloud, Wrench } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { api, redirectToLogin } from "../../lib/api";
import Rail from "./Rail";
import type { ApiUser } from "./types";

type Skill = {
  id: string;
  manifest: { name: string; version: string; description: string; agents: string[]; mcps: string[] };
  content_hash: string;
  enabled: boolean;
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

function toolHint(name: string): string {
  if (TOOL_HINTS[name]) return TOOL_HINTS[name];
  if (name.startsWith("asset.")) return "资产登记、关联与去重";
  if (name.startsWith("bash.")) return "隔离容器内执行命令";
  if (name.startsWith("browser.")) return "任务级隔离浏览器操作";
  if (name.startsWith("crawl.")) return "爬取与端点发现";
  if (name.startsWith("traffic.")) return "流量检索与正文读取";
  if (name.startsWith("finding.")) return "漏洞草稿与证据绑定";
  if (name.startsWith("workspace.")) return "任务工作区文件读写";
  if (name.startsWith("http.")) return "受控 HTTP 交互；按 Scope 校验";
  return "受控工具；调用会留下审计记录";
}

const TOOL_HINTS: Record<string, string> = {
  "http.read": "仅 GET/HEAD；自动记录请求与响应",
  "http.exchange": "受控 HTTP 交互；按 Scope 校验",
  "command.run": "隔离容器；无网络，需配置镜像",
  "browser.run": "任务级隔离浏览器；范围内流量与截图留证",
  "skill.load": "按需加载 Skill 内容",
  "finding.report": "依据真实观察创建漏洞草稿",
  "workspace.write": "任务工作区内执行",
};

function csrfToken(): string {
  return document.cookie.split("; ").find((part) => part.startsWith("tianfa_csrf="))?.split("=")[1] ?? "";
}

type Tab = "builtin" | "skills" | "mcp" | "custom";

export default function Tools() {
  const [me, setMe] = useState<ApiUser | null>(null);
  const [theme, setTheme] = useState<"dark" | "light">("dark");
  const [tab, setTab] = useState<Tab>("builtin");
  const [bindings, setBindings] = useState<Record<string, boolean>>({});
  const [skills, setSkills] = useState<Skill[]>([]);
  const [servers, setServers] = useState<MCPServer[]>([]);
  const [mcpTools, setMcpTools] = useState<Record<string, MCPTool[]>>({});
  const [custom, setCustom] = useState<CustomTool[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const [transport, setTransport] = useState("stdio");
  const [serverName, setServerName] = useState("");
  const [endpoint, setEndpoint] = useState("");
  const [command, setCommand] = useState("");
  const [args, setArgs] = useState("");

  const [customName, setCustomName] = useState("");
  const [customURL, setCustomURL] = useState("");
  const [customMethod, setCustomMethod] = useState("GET");
  const [customSchema, setCustomSchema] = useState('{"type":"object","properties":{}}');

  const isAdmin = me?.role === "admin";

  useEffect(() => {
    const saved = localStorage.getItem("wb-theme");
    if (saved === "light" || saved === "dark") setTheme(saved);
    api<ApiUser>("/me")
      .then(setMe)
      .catch((cause: Error & { status?: number }) => {
        if (cause.status === 401) redirectToLogin();
      });
  }, []);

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
      setError("");
    } catch (cause) {
      const message = cause instanceof Error ? cause.message : "加载工具失败";
      setError(message);
      if ((cause as Error & { status?: number }).status === 401) redirectToLogin();
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  async function act(action: () => Promise<unknown>, success: string) {
    if (!window.confirm("更改工具或服务策略？本组织后续 Worker 调用会立即受影响。")) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      await action();
      setNotice(success);
      await load();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "操作失败");
    } finally {
      setBusy(false);
    }
  }

  async function uploadSkill(file?: File) {
    if (!file) return;
    setBusy(true);
    setError("");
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
      setNotice("Skill 已安装；Worker 只会先看到名称和简述");
      await load();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "上传失败");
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
      setNotice("MCP 服务已登记，默认关闭");
      await load();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "登记失败");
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
      setNotice("自定义工具已登记，默认关闭");
      await load();
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "登记失败");
    } finally {
      setBusy(false);
    }
  }

  function toggleTheme() {
    setTheme((prior) => {
      const next = prior === "dark" ? "light" : "dark";
      localStorage.setItem("wb-theme", next);
      return next;
    });
  }

  return (
    <div className="wb-root" data-theme={theme}>
      <Rail active="tools" isAdmin={isAdmin} theme={theme} onToggleTheme={toggleTheme} />

      <div className="wb-main">
        <header className="wb-taskbar">
          <span className="wb-icon-btn" aria-hidden="true">
            <Wrench size={17} strokeWidth={1.75} />
          </span>
          <div className="wb-task-title">
            <h1>工具与 Skill</h1>
            <span className="wb-task-id">
              {Object.keys(bindings).length} 内置 · {skills.length} Skill · {servers.length} MCP
            </span>
          </div>
          <div className="wb-taskbar-spacer" />
          <button className="wb-icon-btn" onClick={() => void load()} aria-label="刷新" title="刷新">
            <RefreshCw size={15} strokeWidth={1.75} />
          </button>
        </header>

        {error && <div className="wb-error" role="alert">{error}</div>}
        {notice && <div className="wb-notice" role="status">{notice}</div>}

        <div className="wb-tabs" role="tablist">
          {[
            { key: "builtin" as Tab, label: "内置工具" },
            { key: "skills" as Tab, label: "Skill" },
            { key: "mcp" as Tab, label: "MCP 服务" },
            { key: "custom" as Tab, label: "自定义工具" },
          ].map((item) => (
            <button
              key={item.key}
              className={`wb-tab${tab === item.key ? " is-active" : ""}`}
              onClick={() => setTab(item.key)}
              role="tab"
              aria-selected={tab === item.key}
            >
              {item.label}
            </button>
          ))}
        </div>

        <div className="wb-tab-scroll">
          <div className="wb-tab-inner">
            {loading && <p className="wb-empty"><Loader2 size={15} className="wb-spin" /> 正在加载…</p>}

            {!loading && tab === "builtin" && (
              <>
                <p className="wb-form-hint" style={{ marginBottom: 14 }}>
                  Worker 调用前经过校验、策略判断、输出捕获与审计。关闭后，后续运行无法调用该工具。
                </p>
                <div className="wb-tool-grid">
                  {Object.entries(bindings).map(([name, enabled]) => (
                    <div className="wb-tool-card" key={name}>
                      <div className="wb-tool-card-head">
                        <span className="wb-mono wb-tool-card-name">{name}</span>
                        <span className={`wb-badge ${enabled ? "run" : "ghost"}`}>{enabled ? "已启用" : "已关闭"}</span>
                      </div>
                      <p className="wb-tool-card-desc">{toolHint(name)}</p>
                      {isAdmin && (
                        <button
                          className="wb-btn sm"
                          disabled={busy}
                          onClick={() =>
                            void act(
                              () => api(`/tools/${encodeURIComponent(name)}/binding`, { method: "PUT", body: JSON.stringify({ enabled: !enabled }) }),
                              enabled ? `${name} 已关闭` : `${name} 已启用`,
                            )
                          }
                        >
                          {enabled ? "关闭" : "启用"}
                        </button>
                      )}
                    </div>
                  ))}
                </div>
              </>
            )}

            {!loading && tab === "skills" && (
              <>
                <div className="wb-summary">
                  <span>仅安装摘要进入默认上下文；Worker 调用 skill.load 后读取全文</span>
                  <span className="wb-spacer" />
                  {isAdmin && (
                    <label className="wb-btn sm">
                      <UploadCloud size={12} /> 上传 Skill ZIP
                      <input
                        type="file"
                        accept=".zip,application/zip"
                        disabled={busy}
                        style={{ display: "none" }}
                        onChange={(event) => {
                          void uploadSkill(event.target.files?.[0]);
                          event.target.value = "";
                        }}
                      />
                    </label>
                  )}
                </div>

                {skills.length === 0 && <p className="wb-empty">尚未安装 Skill。</p>}

                <div className="wb-model-list">
                  {skills.map((item) => (
                    <div className="wb-model-card" key={item.id}>
                      <div className="wb-model-head">
                        <span className="wb-model-name">{item.manifest.name}</span>
                        <span className="wb-tag">v{item.manifest.version}</span>
                        <span className={`wb-badge ${item.enabled ? "run" : "ghost"}`}>{item.enabled ? "已启用" : "已关闭"}</span>
                        <span className="wb-spacer" />
                        <span className="wb-cell-dim">哈希 {item.content_hash.slice(0, 12)}</span>
                      </div>
                      <p className="wb-tool-card-desc">{item.manifest.description}</p>
                      <div className="wb-model-meta">
                        <span>适用：{item.manifest.agents?.join("、") || "未声明"}</span>
                        {item.manifest.mcps?.length > 0 && <span>延迟解锁 MCP：{item.manifest.mcps.join("、")}</span>}
                      </div>
                      {isAdmin && (
                        <div className="wb-tool-actions">
                          <button
                            className="wb-btn sm"
                            disabled={busy}
                            onClick={() =>
                              void act(
                                () => api(`/skills/${item.id}`, { method: "PUT", body: JSON.stringify({ enabled: !item.enabled }) }),
                                "Skill 状态已更新",
                              )
                            }
                          >
                            {item.enabled ? "关闭" : "启用"}
                          </button>
                        </div>
                      )}
                    </div>
                  ))}
                </div>
              </>
            )}

            {!loading && tab === "mcp" && (
              <>
                {isAdmin && (
                  <div className="wb-mcp-form">
                    <div className="wb-form-grid">
                      <label className="wb-field">
                        <span>服务名</span>
                        <input value={serverName} onChange={(event) => setServerName(event.target.value)} placeholder="browser" />
                      </label>
                      <label className="wb-field">
                        <span>传输</span>
                        <select value={transport} onChange={(event) => setTransport(event.target.value)}>
                          <option value="stdio">stdio（隔离容器）</option>
                          <option value="streamable_http">Streamable HTTP</option>
                        </select>
                      </label>
                    </div>
                    {transport === "stdio" ? (
                      <div className="wb-form-grid">
                        <label className="wb-field">
                          <span>容器镜像</span>
                          <input value={command} onChange={(event) => setCommand(event.target.value)} placeholder="已安装的 MCP 镜像" />
                        </label>
                        <label className="wb-field">
                          <span>启动参数</span>
                          <input value={args} onChange={(event) => setArgs(event.target.value)} placeholder="可选，空格分隔" />
                        </label>
                      </div>
                    ) : (
                      <label className="wb-field">
                        <span>HTTPS 端点</span>
                        <input value={endpoint} onChange={(event) => setEndpoint(event.target.value)} placeholder="https://mcp.example.com/mcp" />
                      </label>
                    )}
                    <div className="wb-tool-actions">
                      <button className="wb-btn primary sm" disabled={busy || !serverName.trim()} onClick={() => void addServer()}>
                        <Plus size={12} /> 登记服务
                      </button>
                    </div>
                  </div>
                )}

                {servers.length === 0 && <p className="wb-empty">还没有登记 MCP 服务。</p>}

                <div className="wb-model-list">
                  {servers.map((server) => (
                    <div className="wb-model-card" key={server.id}>
                      <div className="wb-model-head">
                        <span className="wb-model-name">{server.name}</span>
                        <span className="wb-tag">{server.transport}</span>
                        <span className={`wb-badge ${server.enabled ? "run" : "ghost"}`}>{server.enabled ? "已启用" : "已关闭"}</span>
                        <span className="wb-spacer" />
                      </div>
                      <div className="wb-model-meta">
                        <span className="wb-mono">
                          {server.transport === "stdio" ? `容器 ${server.command}` : server.endpoint}
                        </span>
                      </div>
                      {isAdmin && (
                        <div className="wb-tool-actions">
                          <button
                            className="wb-btn sm"
                            disabled={busy}
                            onClick={() => void act(() => api(`/mcp-servers/${server.name}/discover`, { method: "POST" }), "工具发现已更新；Schema 变化的工具会自动关闭")}
                          >
                            发现工具
                          </button>
                          <button
                            className="wb-btn sm ghost"
                            disabled={busy}
                            onClick={() =>
                              void act(
                                () => api(`/mcp-servers/${server.name}`, { method: "PUT", body: JSON.stringify({ enabled: !server.enabled }) }),
                                "服务状态已更新",
                              )
                            }
                          >
                            {server.enabled ? "关闭服务" : "启用服务"}
                          </button>
                        </div>
                      )}
                      {(mcpTools[server.name] ?? []).length > 0 && (
                        <div className="wb-mcp-tools">
                          {(mcpTools[server.name] ?? []).map((tool) => (
                            <div className="wb-mcp-tool" key={tool.name}>
                              <span className="wb-mono">{tool.name}</span>
                              <span className="wb-cell-dim">{tool.description}</span>
                              <span className={`wb-badge ${tool.enabled ? "run" : "ghost"}`}>{tool.enabled ? "启用" : "关闭"}</span>
                              {isAdmin && (
                                <button
                                  className="wb-btn sm ghost"
                                  disabled={busy}
                                  onClick={() =>
                                    void act(
                                      () =>
                                        api(`/mcp-servers/${server.name}/tools/${encodeURIComponent(tool.name)}`, {
                                          method: "PUT",
                                          body: JSON.stringify({ enabled: !tool.enabled }),
                                        }),
                                      "MCP 工具状态已更新",
                                    )
                                  }
                                >
                                  {tool.enabled ? "关闭" : "启用"}
                                </button>
                              )}
                            </div>
                          ))}
                        </div>
                      )}
                    </div>
                  ))}
                </div>
              </>
            )}

            {!loading && tab === "custom" && (
              <>
                {isAdmin && (
                  <div className="wb-mcp-form">
                    <p className="wb-form-hint">当前支持只读 GET/HEAD，目标在保存和每次执行时校验。</p>
                    <div className="wb-form-grid">
                      <label className="wb-field">
                        <span>工具名</span>
                        <input value={customName} onChange={(event) => setCustomName(event.target.value)} placeholder="headers" />
                      </label>
                      <label className="wb-field">
                        <span>方法</span>
                        <select value={customMethod} onChange={(event) => setCustomMethod(event.target.value)}>
                          <option>GET</option>
                          <option>HEAD</option>
                        </select>
                      </label>
                    </div>
                    <label className="wb-field">
                      <span>URL 模板</span>
                      <input value={customURL} onChange={(event) => setCustomURL(event.target.value)} placeholder="https://example.com/path/{{id}}" />
                    </label>
                    <label className="wb-field">
                      <span>输入 JSON Schema</span>
                      <textarea rows={4} value={customSchema} onChange={(event) => setCustomSchema(event.target.value)} spellCheck={false} />
                    </label>
                    <div className="wb-tool-actions">
                      <button className="wb-btn primary sm" disabled={busy || !customName.trim() || !customURL.trim()} onClick={() => void addCustom()}>
                        <Plus size={12} /> 登记工具
                      </button>
                    </div>
                  </div>
                )}

                {custom.length === 0 && <p className="wb-empty">还没有自定义工具。</p>}

                <div className="wb-model-list">
                  {custom.map((item) => (
                    <div className="wb-model-card" key={item.id}>
                      <div className="wb-model-head">
                        <span className="wb-model-name wb-mono">custom__{item.name}</span>
                        <span className="wb-tag">{item.method}</span>
                        <span className={`wb-badge ${item.enabled ? "run" : "ghost"}`}>{item.enabled ? "已启用" : "已关闭"}</span>
                        <span className="wb-spacer" />
                      </div>
                      <p className="wb-tool-card-desc wb-mono">{item.url_template}</p>
                      {isAdmin && (
                        <div className="wb-tool-actions">
                          <button
                            className="wb-btn sm"
                            disabled={busy}
                            onClick={() =>
                              void act(
                                () => api(`/custom-tools/${item.name}`, { method: "PUT", body: JSON.stringify({ enabled: !item.enabled }) }),
                                "自定义工具状态已更新",
                              )
                            }
                          >
                            {item.enabled ? "关闭" : "启用"}
                          </button>
                        </div>
                      )}
                    </div>
                  ))}
                </div>
              </>
            )}
          </div>
        </div>

        <footer className="wb-statusbar">
          <span className="wb-item"><span className="wb-mono">{Object.values(bindings).filter(Boolean).length}</span> 个内置启用</span>
          <span className="wb-sep" />
          <span className="wb-item"><span className="wb-mono">{skills.length}</span> 个 Skill</span>
          <span className="wb-spacer" />
          <span className="wb-item">策略变更立即生效</span>
        </footer>
      </div>
    </div>
  );
}
