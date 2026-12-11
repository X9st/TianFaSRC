export type Task = {
  id: string;
  title: string;
  description: string;
  status: string;
  version: number;
  scope_version: number;
  policy_mode: string;
  worker_limit: number;
  deadline_at: string | null;
  created_at: string;
  updated_at: string;
};

export type Goal = { id: string; text: string; state: string; priority: number };

export type Constraint = { id: string; effect: string; text: string };

export type ScopeEntry = {
  id: string;
  effect: "allow" | "deny";
  kind: string;
  value: string;
  normalized_value?: string;
  ports?: number[];
  path_prefix?: string;
};

export type Detail = {
  task: Task;
  goals: Goal[];
  constraints: Constraint[];
  scope: ScopeEntry[];
};

export type Intent = {
  id: string;
  goal_id: string;
  objective: string;
  success_criteria: string;
  status: string;
  blocking_reason?: string | null;
  stop_reason?: string | null;
  attempt: number;
  priority: number;
};

export type Message = {
  id: string;
  role: string;
  action: string;
  content: string;
  run_id?: string;
  intent_id?: string;
  created_at: string;
};

export type ToolCall = {
  id: string;
  task_id?: string;
  intent_id?: string;
  run_id?: string;
  name: string;
  input: Record<string, unknown>;
  status: string;
  summary?: string;
  policy_reason?: string;
  output?: { preview?: string; bytes?: number; remote_ip?: string };
  scope_version: number;
  evidence_count: number;
  created_at: string;
};

export type Approval = {
  id: string;
  tool_call_id: string;
  task_id: string;
  tool_name: string;
  status: string;
  reason?: string;
  requested_at: string;
};

export type WorkerBudget = {
  run_id: string;
  intent_id: string;
  max_model_rounds: number;
  max_tool_calls: number;
  max_tokens: number;
  max_seconds: number;
  model_rounds_used: number;
  tool_calls_used: number;
  input_tokens_used: number;
  output_tokens_used: number;
  reason: string;
  started_at: string;
};

export type Usage = {
  task_id: string;
  runs: WorkerBudget[];
  totals: Record<string, number>;
};

export type ApiUser = {
  id: string;
  email: string;
  role: "admin" | "operator" | "reviewer" | "viewer";
};

export type TimelineItem =
  | { kind: "message"; id: string; at: string; message: Message }
  | { kind: "tool"; id: string; at: string; call: ToolCall }
  | { kind: "approval"; id: string; at: string; approval: Approval };

export type Todo = {
  id: string;
  title: string;
  detail: string;
  status: string;
  depends_on: string[];
  intent_id?: string | null;
  created_at: string;
};

export type Finding = {
  id: string;
  task_id: string;
  title: string;
  vulnerability_type: string;
  location: string;
  severity: string;
  status: string;
  review_state?: string;
  cvss?: { version: string; vector: string; score: number } | null;
  evidence_version?: number;
  report_evidence_version?: number;
  version: number;
  created_at?: string;
  updated_at?: string;
};

export type Traffic = {
  id: string;
  task_id?: string;
  method: string;
  url: string;
  host?: string;
  path?: string;
  status_code: number;
  remote_ip: string;
  request_bytes: number;
  response_bytes: number;
  requested_at: string;
};

export type TrafficDetail = Traffic & {
  request_headers?: Record<string, string | string[]> | null;
  response_headers?: Record<string, string | string[]> | null;
  request_sha256?: string;
  response_sha256?: string;
};

export type SkillRecord = {
  id: string;
  manifest: {
    name: string;
    version: string;
    description: string;
    agents: string[];
    mcps: string[];
    capabilities?: string[];
  };
  content_hash: string;
  enabled: boolean;
  source?: string;
  installed_at?: string;
};

export type Report = {
  task_id: string;
  body: string;
  version: number;
  evidence_version: number;
  current_evidence_version: number;
  stale: boolean;
  updated_at: string;
};

export type WorkbenchTab = "overview" | "chat" | "graph" | "directions" | "evidence" | "traffic" | "browser" | "report" | "settings";
export type InspectorTab = "overview" | "tool" | "message" | "evidence" | "traffic";

export type FindingDetail = Finding & {
  node_id?: string;
  fingerprint?: string;
  cvss?: { version: string; vector: string; score: number } | null;
  preconditions?: string;
  impact?: string;
  reproduction_steps?: string[];
  observed_result?: string;
  recommendation?: string;
  source_intent_id?: string;
  evidence_version?: number;
  report_evidence_version?: number;
};

export type Evidence = {
  binding_id: string;
  finding_id: string;
  snapshot_id: string;
  role: string;
  note: string;
  position: number;
  metadata: Record<string, unknown>;
  request_sha256?: string;
  response_sha256?: string;
  screenshot_sha256?: string;
  captured_at: string;
};

export type Asset = {
  id: string;
  kind: string;
  canonical_key: string;
  display_value: string;
  parent_id?: string | null;
  source_task_id?: string | null;
  confidence: number;
  last_seen_at: string;
};

export type AssetEdge = { from_asset_id: string; to_asset_id: string };
export type AssetGraph = { nodes: Asset[]; edges: AssetEdge[] };

export type WorkerTrace = {
  run_id: string;
  intent_id: string;
  ordinal: number;
  role: string;
  excerpt: string;
  created_at: string;
};

export type AgentRun = {
  id: string;
  role: string;
  status: string;
  prompt_version: number;
  error_class?: string;
  started_at: string;
};

export type AgentRunDetail = {
  run: AgentRun;
  messages: { ordinal: number; role: string; trust_level: string; content: string }[];
  attempts: { profile_id: string; status: string; error_class?: string; input_tokens: number; output_tokens: number; estimated: boolean }[];
};

export type HTTPIdentity = {
  id: string;
  task_id: string;
  name: string;
  origin: string;
  created_at: string;
};
