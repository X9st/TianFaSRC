package tool

import (
	"context"
	"encoding/json"
	"strings"
)

// Spec is the provider-neutral tool description used for native function
// calling. Schema must be a JSON Schema object; validation stays in
// dispatcher.validateInput (which is stricter than the schema).
type Spec struct {
	Name        string
	Description string
	Schema      json.RawMessage
}

func objectSchema(required []string, properties map[string]any) json.RawMessage {
	body := map[string]any{
		"type":                 "object",
		"properties":           properties,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		body["required"] = required
	}
	encoded, _ := json.Marshal(body)
	return encoded
}

func str(description string) map[string]any {
	return map[string]any{"type": "string", "description": description}
}

func integer(description string) map[string]any {
	return map[string]any{"type": "integer", "description": description}
}

func boolean(description string) map[string]any {
	return map[string]any{"type": "boolean", "description": description}
}

func arrayOf(items map[string]any, description string) map[string]any {
	return map[string]any{"type": "array", "items": items, "description": description}
}

func stringMap(description string) map[string]any {
	return map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"}, "description": description}
}

// builtinSpecs is the single source of truth for tool descriptions shown to the
// model. Keep descriptions short: they are sent on every native tool loop.
var builtinSpecs = map[string]Spec{
	"http.read": {
		Description: "GET/HEAD a URL inside the authorized scope. No redirect following.",
		Schema: objectSchema([]string{"url"}, map[string]any{
			"url":    str("Absolute http(s) URL."),
			"method": str("GET or HEAD; default GET."),
		}),
	},
	"http.exchange": {
		Description: "Send one controlled HTTP request with optional body, auth profile, or multipart upload. Does not follow redirects.",
		Schema: objectSchema([]string{"url"}, map[string]any{
			"url":             str("Absolute http(s) URL."),
			"method":          str("HTTP method; default GET."),
			"headers":         stringMap("Extra request headers."),
			"body_text":       str("UTF-8 request body (mutually exclusive with body_base64/multipart)."),
			"body_base64":     str("Base64 request body."),
			"auth_profile_id": str("HTTP identity/profile id from http_identities."),
			"multipart": map[string]any{
				"type":        "object",
				"description": "Multipart form. Total <=768KiB, <=5 files, each <=512KiB.",
				"properties": map[string]any{
					"fields": stringMap("Plain form fields."),
					"files": arrayOf(map[string]any{
						"type": "object",
						"properties": map[string]any{
							"field_name":     str("Form field name."),
							"file_name":      str("File name."),
							"content_type":   str("MIME type."),
							"content_base64": str("Base64 file content."),
						},
						"required":             []string{"field_name", "file_name", "content_base64"},
						"additionalProperties": false,
					}, "Files to upload."),
				},
				"additionalProperties": false,
			},
		}),
	},
	"http.replay": {
		Description: "Replay a recorded traffic entry, optionally overriding URL/method/headers/body/auth.",
		Schema: objectSchema([]string{"source_traffic_id"}, map[string]any{
			"source_traffic_id": str("Traffic id to replay."),
			"url":               str("Override URL."),
			"method":            str("Override method."),
			"headers":           stringMap("Override headers."),
			"body_base64":       str("Override body."),
			"auth_profile_id":   str("Override auth profile id."),
		}),
	},
	"traffic.search": {
		Description: "Search this task's recorded traffic by host/path/status/response body. Returns lightweight ids.",
		Schema: objectSchema(nil, map[string]any{
			"host":          str("Exact host."),
			"path":          str("Path prefix."),
			"status_code":   integer("HTTP status."),
			"body_contains": str("Case-insensitive substring of the response body."),
			"limit":         integer("1-20; default 10."),
		}),
	},
	"traffic.get": {
		Description: "Read one recorded traffic entry by id. Large bodies are returned as blob references.",
		Schema:      objectSchema([]string{"id"}, map[string]any{"id": str("Traffic id.")}),
	},
	"traffic.blob": {
		Description: "Read a byte range of a recorded request/response body when traffic.get truncates it.",
		Schema: objectSchema([]string{"id"}, map[string]any{
			"id":     str("Traffic id."),
			"part":   str("request or response; default response."),
			"offset": integer("Byte offset; default 0."),
			"limit":  integer("1-65536; default 32768."),
		}),
	},
	"traffic.coverage": {
		Description: "Show the task's method/path/parameter/identity coverage matrix.",
		Schema:      objectSchema(nil, map[string]any{}),
	},
	"discovery.plan": {
		Description: "Generate baseline/probe/control candidates for one vulnerability family from a recorded request.",
		Schema: objectSchema([]string{"source_traffic_id", "family"}, map[string]any{
			"source_traffic_id": str("Recorded request id."),
			"family":            str("authorization|idor|injection|upload|ssrf."),
		}),
	},
	"discovery.compare": {
		Description: "Compare baseline/probe/control traffic and return inconclusive or review_required.",
		Schema: objectSchema([]string{"family", "baseline_traffic_id", "probe_traffic_id", "control_traffic_id"}, map[string]any{
			"family":              str("Vulnerability family."),
			"baseline_traffic_id": str("Baseline traffic id."),
			"probe_traffic_id":    str("Probe traffic id."),
			"control_traffic_id":  str("Negative-control traffic id."),
		}),
	},
	"crawl.frontier": {
		Description: "Extract same-origin links and form actions from a recorded HTML page. Read-only; candidates still need a request.",
		Schema: objectSchema([]string{"traffic_id"}, map[string]any{
			"traffic_id": str("Recorded HTML response id."),
			"limit":      integer("Max links; default 50."),
		}),
	},
	"js.endpoints": {
		Description: "Extract path-like string literals from a recorded JavaScript response. Read-only.",
		Schema: objectSchema([]string{"traffic_id"}, map[string]any{
			"traffic_id": str("Recorded JavaScript response id."),
			"limit":      integer("Max paths; default 50."),
		}),
	},
	"source.search": {
		Description: "Literal search inside an uploaded source snapshot.",
		Schema: objectSchema([]string{"snapshot_id", "query"}, map[string]any{
			"snapshot_id": str("Source snapshot id."),
			"query":       str("Literal text."),
			"limit":       integer("Max hits; default 50."),
		}),
	},
	"source.read": {
		Description: "Read up to 200 lines from a file in a source snapshot.",
		Schema: objectSchema([]string{"snapshot_id", "path"}, map[string]any{
			"snapshot_id": str("Source snapshot id."),
			"path":        str("Relative file path."),
			"start_line":  integer("1-based start."),
			"end_line":    integer("1-based end."),
		}),
	},
	"source.outline": {
		Description: "List declarations in a source file (Go AST; heuristic for other languages).",
		Schema: objectSchema([]string{"snapshot_id", "path"}, map[string]any{
			"snapshot_id": str("Source snapshot id."),
			"path":        str("Relative file path."),
		}),
	},
	"source.calls": {
		Description: "List call-site expressions in a Go source file (no type resolution).",
		Schema: objectSchema([]string{"snapshot_id", "path"}, map[string]any{
			"snapshot_id": str("Source snapshot id."),
			"path":        str("Relative file path."),
		}),
	},
	"source.diff": {
		Description: "Compare two source snapshots by file hash; returns added/modified paths only.",
		Schema: objectSchema([]string{"from_snapshot_id", "to_snapshot_id"}, map[string]any{
			"from_snapshot_id": str("Older snapshot id."),
			"to_snapshot_id":   str("Newer snapshot id."),
		}),
	},
	"workspace.read": {
		Description: "Read a file from this intent's workspace.",
		Schema:      objectSchema([]string{"name"}, map[string]any{"name": str("Relative file name.")}),
	},
	"workspace.write": {
		Description: "Write a file into this intent's workspace (small artifacts only).",
		Schema: objectSchema([]string{"name", "content"}, map[string]any{
			"name":    str("Relative file name."),
			"content": str("UTF-8 content."),
		}),
	},
	"workspace.list": {
		Description: "List files in this intent's workspace.",
		Schema:      objectSchema(nil, map[string]any{}),
	},
	"skill.load": {
		Description: "Load an installed skill's full text and enable its MCP tools for this run.",
		Schema:      objectSchema([]string{"name"}, map[string]any{"name": str("Skill name.")}),
	},
	"finding.report": {
		Description: "Create/merge a finding draft from evidence observed in THIS run. Use hypothesis=true when not yet reproducible.",
		Schema: objectSchema([]string{"title", "vulnerability_type", "location", "severity"}, map[string]any{
			"title":              str("Short title."),
			"vulnerability_type": str("SQLi/IDOR/SSRF/upload/auth bypass/..."),
			"location":           str("URL or source location."),
			"severity":           str("critical|high|medium|low|info."),
			"impact":             str("What an attacker gains."),
			"reproduction_steps": arrayOf(str("One step."), "Ordered steps."),
			"observed_result":    str("What was actually observed."),
			"recommendation":     str("Remediation."),
			"evidence_ids":       arrayOf(str("Tool call id from this run."), "Evidence tool call ids."),
			"asset_ids":          arrayOf(str("Asset id."), "Related asset ids."),
			"hypothesis":         boolean("True when this is an unverified hypothesis."),
		}),
	},
	"finding.verify": {
		Description: "Record the reviewing intent's verdict on a finding. verified needs baseline_id/proof_id/control_id, all distinct facts produced by THIS intent; not_reproduced needs baseline and control.",
		Schema: objectSchema([]string{"finding_id", "verdict"}, map[string]any{
			"finding_id":  str("Finding id under review."),
			"verdict":     str("verified|not_reproduced|needs_evidence."),
			"baseline_id": str("Fact id for the baseline observation (this intent)."),
			"proof_id":    str("Fact id proving the issue (this intent)."),
			"control_id":  str("Fact id for the negative control (this intent)."),
			"note":        str("Short reasoning, max 2000 chars."),
		}),
	},
	"capability.publish": {
		Description: "Register a verified precondition (identity/role/tenant/decryption/endpoint) with a confirmed fact from THIS intent. Publishing queues a logged-in incremental exploration intent.",
		Schema: objectSchema([]string{"kind", "scope_url", "evidence_id"}, map[string]any{
			"kind":        str("identity|role|tenant|decryption|endpoint."),
			"scope_url":   str("Application entry, http(s) without credentials/query/fragment."),
			"principal":   str("Who the capability belongs to (mask secrets)."),
			"description": str("What was verified, max 1000 chars."),
			"evidence_id": str("Fact id produced by this intent confirming the capability."),
			"session_ref": str("Relative artifact path under i{intentId}/, no secrets."),
		}),
	},
	"capability.invalidate": {
		Description: "Mark a capability stale when the session/identity no longer works. Queued intents built on it are blocked.",
		Schema: objectSchema([]string{"capability_id"}, map[string]any{
			"capability_id": str("Capability id."),
			"reason":        str("Why it no longer holds."),
		}),
	},
	"experience.adopt": {
		Description: "Adopt a delivered experience for the current intent. Requires a confirmed fact from THIS intent proving the entry's preconditions hold here.",
		Schema: objectSchema([]string{"entry_id", "revision", "applicability_fact_id"}, map[string]any{
			"entry_id":              str("Experience entry id."),
			"revision":              integer("Revision shown when delivered."),
			"applicability_fact_id": str("Fact from this intent proving the prerequisites hold."),
			"plan":                  str("How you will apply the method here, max 1200."),
		}),
	},
	"experience.feedback": {
		Description: "Report the outcome after applying an experience. helpful needs baseline/proof/control ids inside evidence_ids, all produced by this intent after adoption.",
		Schema: objectSchema([]string{"entry_id", "outcome"}, map[string]any{
			"entry_id":     str("Experience entry id."),
			"outcome":      str("helpful|not_applicable|inconclusive|contradicted."),
			"evidence_ids": arrayOf(str("Fact id from this intent."), "Evidence fact ids."),
			"roles": map[string]any{"type": "object", "additionalProperties": map[string]any{"type": "string"},
				"description": "For helpful: baseline_id/proof_id/control_id."},
			"feedback": str("Short note, max 1200."),
		}),
	},
	"task.pause": {
		Description: "Stop the task when the next step needs something only a human can supply: an account, an approval, a second identity, a business precondition. Record what is missing in needs (one line) and why in reason. Do not use it to escape a hard direction — the task stays paused until an operator acts.",
		Schema: objectSchema([]string{"reason", "needs"}, map[string]any{
			"reason": str("Why this step cannot continue without help, at least 10 chars."),
			"needs":  str("What exactly is missing, e.g. 'a second test account with order history'."),
		}),
	},
	"review.verify": {
		Description: "Submit the verdict for the finding this review is checking. Re-run the baseline and proof requests in this session and write what you observed with fact.write; the ids it returns are what baseline_fact_id / proof_fact_id / control_fact_id mean. verified needs three distinct facts produced by THIS direction; not_reproduced needs baseline and control; needs_evidence accepts an empty set. Call exactly once.",
		Schema: objectSchema([]string{"finding_id", "verdict", "note"}, map[string]any{
			"finding_id":       str("The finding under review."),
			"verdict":          str("verified | not_reproduced | needs_evidence"),
			"baseline_fact_id": str("Fact id (returned by fact.write in this direction) for the normal baseline request."),
			"proof_fact_id":    str("Fact id for the request that reproduces the finding."),
			"control_fact_id":  str("Fact id for the control request (no auth / other identity)."),
			"note":             str("How the re-run compared with the stored evidence, at least 10 chars."),
		}),
	},
	"context.search": {
		Description: "Search this run's earlier messages when a folded tool result is needed again. Compaction replaces old observations with a placeholder; use this to recover a header, status line or field value seen rounds ago.",
		Schema: objectSchema([]string{"query"}, map[string]any{
			"query": str("Keyword or exact fragment to find, 2-200 chars."),
			"limit": integer("Max hits, default 5, max 20."),
		}),
	},
	"budget.extend": {
		Description: "Ask for one bounded budget extension (+2 rounds, +4 tools, +12000 tokens) when you already have a concrete lead. Only one per run; give a specific reason.",
		Schema: objectSchema([]string{"reason"}, map[string]any{
			"reason": str("What is left to verify and why it matters, 8-200 chars."),
		}),
	},
	"fact.correct": {
		Description: "Supersede an old fact with new evidence from THIS intent. Dependent intents are blocked, findings need evidence again, capabilities go stale and a calibration intent is queued.",
		Schema: objectSchema([]string{"fact_id", "evidence_id"}, map[string]any{
			"fact_id":     str("Old fact that no longer holds."),
			"evidence_id": str("New confirmed fact from this intent."),
			"reason":      str("Why the old fact is superseded, max 1000."),
		}),
	},
	"crawl.run": {
		Description: "Run a bounded, Scope-enforced server-side BFS crawl from seed_url (default depth 2, max 60 requests). Automatically probes and skips SPA soft-404 pages, fetches same-origin HTML and JS bundles, records traffic, Fingerprints stack, and registers live endpoints into the asset graph in a single tool call.",
		Schema: objectSchema([]string{"seed_url"}, map[string]any{
			"seed_url":        str("In-scope http(s) entry URL to begin BFS discovery."),
			"max_depth":       integer("BFS depth 1..3, default 2."),
			"max_requests":    integer("Max total HTTP GET requests 1..60, default 20."),
			"auth_profile_id": str("Optional task HTTP identity id for authenticated surface discovery."),
		}),
	},
	"worker.checkpoint": {
		Description: "Save a compact (<8KB) structured execution checkpoint for this intent (progress, next_step, blockers, sub_todos, evidence_ids). If the run hits budget or pauses, the resumed worker receives this checkpoint first so completed steps are not repeated.",
		Schema: objectSchema([]string{"progress", "next_step"}, map[string]any{
			"progress":     str("What has been verified so far in this direction, max 2000 chars."),
			"next_step":    str("Exact next probe or sub-goal to execute, max 2000 chars."),
			"blockers":     str("Optional current obstacle or missing condition, max 1000 chars."),
			"evidence_ids": arrayOf(str("Succeeded tool_call_id from this task."), "Optional tool call evidence references."),
			"sub_todos":    arrayOf(str("Remaining sub-task item."), "Optional run-level sub-goal checklist."),
		}),
	},
	"intent.finish": {
		Description: "Explicitly close out the current intent with a verifiable contract: complete requires acceptance + evidence_ids from THIS run and empty next_step/blockers; partial saves a checkpoint with next_step for continuation; blocked records blockers.",
		Schema: objectSchema([]string{"outcome", "summary"}, map[string]any{
			"outcome":      str("complete | partial | blocked."),
			"summary":      str("Concise summary of verified findings or state, max 2000 chars."),
			"acceptance":   str("Required when outcome=complete: how success_criteria was met."),
			"next_step":    str("Required when outcome=partial: what the continuation run should do next."),
			"blockers":     str("Required when outcome=blocked: what condition blocked completion."),
			"evidence_ids": arrayOf(str("Succeeded tool_call_id from THIS run."), "Required when outcome=complete."),
		}),
	},
	"skill.kb_search": {
		Description: "BM25 section-level search across the built-in src-hunt knowledge base (60+ vulnerability playbooks, 13 operational rules, 6 attack chains, 16 checklists, 15 payload playbooks). Returns path, section heading, and exact start_line/end_line so you can read just the matching section via skill.kb_read.",
		Schema: objectSchema([]string{"query"}, map[string]any{
			"query": str("Keywords or scenario (Chinese or English, e.g. 'Spring Boot 403 网关绕过', 'MyBatis ORDER BY', '缓存投毒', '白盒 鉴权地图')."),
			"limit": integer("Max section hits 1..20, default 8."),
		}),
	},
	"skill.kb_read": {
		Description: "Read a targeted line window (max 250 lines per call) from any src-hunt knowledge base, rule, checklist, attack chain, payload playbook or dictionary file (e.g. '知识库/idor-test.md', 'rules/dig-scope-workflow.md', '知识库/打穿短表.md', '知识库/攻击链/01-通用Web与接管.md', '知识库/payload原文/14-auth-bypass-matrix.md').",
		Schema: objectSchema([]string{"path"}, map[string]any{
			"path":       str("Relative path inside src-hunt, e.g. '知识库/401-403-bypass.md' or 'rules/evidence-gates.md'."),
			"start_line": integer("1-based start line, default 1."),
			"end_line":   integer("Inclusive end line, default start_line+119 (capped at 250 lines per read)."),
		}),
	},
	"skill.corpus_query": {
		Description: "Search the 397 structured real-world SRC corpus records (negatives/false-positive exclusions, framework_fingerprints, methodologies, evidence_rules, api_paths, parameters, crypto_patterns, remediation_patterns).",
		Schema: objectSchema(nil, map[string]any{
			"query": str("Keywords to match tags, patterns or case notes (e.g. 'shiro', 'parseInt', 'sts', 'idor')."),
			"kind":  str("Optional filter: negative | framework_fingerprint | methodology | evidence_rule | api_path | parameter | crypto_pattern | remediation_pattern."),
			"limit": integer("Max hits 1..25, default 8."),
		}),
	},
	"fact.write": {
		Description: "Record one durable fact with at least one evidence tool_call_id. polarity=negative means the hypothesis is ruled out and requires two independent cross-checks plus a detail that explains what alternatives were excluded. A single weak observation (one empty body, one 404, one timeout) is not a negative: record it as observed and put the tentative reading in detail, e.g. '疑似不可注入，仅试过一次'. Whether to drop the direction is the planner's call, not yours.",
		Schema: objectSchema([]string{"summary", "evidence_ids"}, map[string]any{
			"summary":      str("One-sentence conclusion."),
			"detail":       str("Supporting detail, limits and caveats. A weak negative belongs here as a tentative reading, not as polarity=negative."),
			"confidence":   map[string]any{"type": "number", "minimum": 0, "maximum": 1, "description": "0..1; default 0.5."},
			"polarity":     str("observed (default) | negative (only after two independent cross-checks)."),
			"evidence_ids": arrayOf(map[string]any{"type": "string"}, "Tool call ids from this run, 1..10."),
		}),
	},
	"asset.upsert": {
		Description: "Register an endpoint/asset observed by this run.",
		Schema: objectSchema([]string{"kind", "value"}, map[string]any{
			"kind":  str("endpoint|subdomain|ip|service|application."),
			"value": str("Observed value (absolute URL for endpoints)."),
		}),
	},
	"browser.run": {
		Description: "Drive the isolated browser. Actions: snapshot/screenshot/click/fill/wait.",
		Schema: objectSchema([]string{"url"}, map[string]any{
			"url":             str("Absolute http(s) URL."),
			"auth_profile_id": str("Optional auth profile id."),
			"actions": arrayOf(map[string]any{
				"type": "object",
				"properties": map[string]any{
					"type":     str("snapshot|screenshot|click|fill|wait."),
					"selector": str("CSS selector for click/fill/wait."),
					"value":    str("Text for fill."),
				},
				"required":             []string{"type"},
				"additionalProperties": false,
			}, "Up to 12 actions."),
		}),
	},
	"bash.run": {
		Description: "Run a shell command inside this Worker's isolated Linux sandbox. Traffic goes through the task proxy; large output is saved as an artifact.",
		Schema: objectSchema([]string{"command"}, map[string]any{
			"command":         str("Shell command (executed with sh -lc)."),
			"timeout_seconds": integer("1-600; default 120."),
			"cwd":             str("Working directory under /work; default /work."),
			"background":      boolean("Reserved; currently must be false."),
		}),
	},
	"command.run": {
		Description: "Run an argv command in the legacy networkless container (deprecated; prefer bash.run).",
		Schema: objectSchema([]string{"args"}, map[string]any{
			"args": arrayOf(str("One argument."), "Command and arguments."),
		}),
	},
	"ssrf.canary": {
		Description: "Create a controlled webhook/DNS callback address for SSRF verification.",
		Schema: objectSchema(nil, map[string]any{
			"label":    str("Optional label."),
			"provider": str("Optional provider name."),
		}),
	},
	"ssrf.poll": {
		Description: "Poll a previously created SSRF callback address.",
		Schema:      objectSchema([]string{"canary_id"}, map[string]any{"canary_id": str("Canary id.")}),
	},
}

// SpecsForRun returns native tool descriptions for the tools visible to this
// run. MCP tools use their stored JSON Schema; unknown/custom tools are omitted
// (the JSON protocol fallback still reaches them).
func (d Dispatcher) SpecsForRun(ctx context.Context, orgID, runID string) ([]Spec, error) {
	names, err := d.AvailableForRun(ctx, orgID, runID)
	if err != nil {
		return nil, err
	}
	overrides := map[string]string{}
	if overrideRows, overrideErr := d.Pool.Query(ctx, `SELECT tool_name,description FROM tool_description_overrides WHERE organization_id=$1`, orgID); overrideErr == nil {
		for overrideRows.Next() {
			var name, description string
			if overrideRows.Scan(&name, &description) == nil {
				overrides[name] = description
			}
		}
		overrideRows.Close()
	}
	specs := make([]Spec, 0, len(names))
	missingMCP := false
	for _, name := range names {
		if item, ok := builtinSpecs[name]; ok {
			item.Name = name
			// An operator override is the documented way to say "do not reach for
			// this tool when X" without changing behaviour.
			if description, has := overrides[name]; has {
				item.Description = description
			}
			specs = append(specs, item)
			continue
		}
		if strings.HasPrefix(name, "mcp__") {
			missingMCP = true
		}
	}
	if d.browserToolsEnabled() {
		specs = append(specs, browserSpecs()...)
	}
	if missingMCP {
		schemas, err := d.MCPToolSchemasForRun(ctx, orgID, runID)
		if err != nil {
			return nil, err
		}
		for name, schema := range schemas {
			specs = append(specs, Spec{Name: name, Description: "MCP tool " + name, Schema: schema})
		}
	}
	return specs, nil
}
