package tool

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/egress"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/mcpclient"
	"github.com/X9st/TianFaSRC/internal/metrics"
	"github.com/X9st/TianFaSRC/internal/oast"
	"github.com/X9st/TianFaSRC/internal/policy"
	"github.com/X9st/TianFaSRC/internal/sandbox"
	"github.com/X9st/TianFaSRC/internal/secret"
	"github.com/X9st/TianFaSRC/internal/skill"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/X9st/TianFaSRC/internal/traffic"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrApprovalRequired = errors.New("工具调用等待审批")
var ErrInProgress = errors.New("工具调用正在执行")
var ErrToolBlocked = errors.New("工具调用被策略阻断")
var ErrWorkerBudgetExhausted = errors.New("本轮工具预算已用尽；若已有关键线索，可调用 budget.extend 申请一次延长，否则请先上报已有结论")

type Call struct {
	OrganizationID string
	TaskID         string
	IntentID       string
	RunID          string
	ActorID        string
	Name           string
	Input          json.RawMessage
	IdempotencyKey string
	Settling       bool
}

var settlementAllowedTools = map[string]bool{
	"finding.report": true,
	"asset.upsert":   true,
	"intent.finish":  true,
}

type Outcome struct {
	ID           string          `json:"id"`
	Status       string          `json:"status"`
	Summary      string          `json:"summary"`
	Output       json.RawMessage `json:"output"`
	ScopeVersion int64           `json:"scope_version"`
}

type Dispatcher struct {
	Pool          *pgxpool.Pool
	DataDir       string
	Enforcer      policy.Enforcer
	CommandImage  string
	BrowserSocket string
	Sandbox       sandbox.Manager
	OAST          oast.Provider
	OASTMaxPerRun int
	Enrich        bool
	Secrets       *secret.Store
	MCPEgressURL  string
	MCPNetwork    string
	CACert        string
	// Egress paces and pauses outbound requests for the in-process HTTP tools.
	// The recording proxy holds the same instance, so both paths share buckets.
	Egress *egress.Throttle
}

func Names() []string {
	return []string{"http.read", "http.exchange", "http.replay", "traffic.search", "traffic.get", "traffic.blob", "traffic.coverage", "discovery.plan", "discovery.compare", "crawl.frontier", "crawl.run", "js.endpoints", "source.search", "source.read", "source.outline", "source.calls", "source.diff", "workspace.read", "workspace.write", "workspace.list", "skill.load", "skill.kb_search", "skill.kb_read", "skill.corpus_query", "finding.report", "finding.verify", "capability.publish", "capability.invalidate", "experience.adopt", "experience.feedback", "fact.correct", "budget.extend", "context.search", "review.verify", "task.pause", "asset.upsert", "browser.run", "bash.run", "command.run", "ssrf.canary", "ssrf.poll", "fact.write", "worker.checkpoint", "intent.finish"}
}

func (d Dispatcher) AvailableNames() []string {
	result := []string{}
	if d.browserToolsEnabled() {
		result = append(result, browserNames()...)
	}
	for _, name := range Names() {
		if name == "command.run" && d.CommandImage == "" || name == "bash.run" && d.Sandbox.Image == "" || name == "browser.run" && d.BrowserSocket == "" || (name == "ssrf.canary" || name == "ssrf.poll") && d.OAST == nil {
			continue
		}
		result = append(result, name)
	}
	return result
}

func (d Dispatcher) AvailableForRun(ctx context.Context, orgID, runID string) ([]string, error) {
	bindings, err := d.Bindings(ctx, orgID)
	if err != nil {
		return nil, err
	}
	names := []string{}
	bound := func(name string) bool { enabled, configured := bindings[name]; return !configured || enabled }
	for _, name := range d.AvailableNames() {
		// With the MCP browser enabled, the legacy five-action tool is a
		// fallback the runtime may use, not something the model should pick.
		if name == "browser.run" && d.browserToolsEnabled() {
			continue
		}
		if bound(name) {
			names = append(names, name)
		}
	}
	custom, err := d.ListCustom(ctx, orgID)
	if err != nil {
		return nil, err
	}
	for _, item := range custom {
		if item.Enabled && bound("custom__"+item.Name) {
			names = append(names, "custom__"+item.Name)
		}
	}
	rows, err := d.Pool.Query(ctx, `SELECT ms.name,mt.name FROM mcp_tools mt JOIN mcp_servers ms ON ms.id=mt.server_id WHERE ms.organization_id=$1 AND ms.enabled AND mt.enabled AND EXISTS(SELECT 1 FROM run_loaded_skills rls JOIN agent_runs ar ON ar.id=rls.run_id JOIN skills sk ON sk.id=rls.skill_id WHERE rls.run_id=$2 AND sk.enabled AND ms.name=ANY(sk.mcps) AND (NOT EXISTS(SELECT 1 FROM task_skills ts WHERE ts.task_id=ar.task_id) OR EXISTS(SELECT 1 FROM task_skills ts WHERE ts.task_id=ar.task_id AND ts.skill_id=sk.id))) ORDER BY ms.name,mt.name`, orgID, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var server, name string
		if err := rows.Scan(&server, &name); err != nil {
			return nil, err
		}
		fullName := "mcp__" + server + "__" + name
		if bound(fullName) {
			names = append(names, fullName)
		}
	}
	return names, rows.Err()
}

func (d Dispatcher) MCPToolSchemasForRun(ctx context.Context, orgID, runID string) (map[string]json.RawMessage, error) {
	bindings, err := d.Bindings(ctx, orgID)
	if err != nil {
		return nil, err
	}
	rows, err := d.Pool.Query(ctx, `SELECT ms.name,mt.name,mt.input_schema FROM mcp_tools mt JOIN mcp_servers ms ON ms.id=mt.server_id WHERE ms.organization_id=$1 AND ms.enabled AND mt.enabled AND EXISTS(SELECT 1 FROM run_loaded_skills rls JOIN agent_runs ar ON ar.id=rls.run_id JOIN skills sk ON sk.id=rls.skill_id WHERE rls.run_id=$2 AND sk.enabled AND ms.name=ANY(sk.mcps) AND (NOT EXISTS(SELECT 1 FROM task_skills ts WHERE ts.task_id=ar.task_id) OR EXISTS(SELECT 1 FROM task_skills ts WHERE ts.task_id=ar.task_id AND ts.skill_id=sk.id))) ORDER BY ms.name,mt.name`, orgID, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	schemas := make(map[string]json.RawMessage)
	for rows.Next() {
		var server, name string
		var schema json.RawMessage
		if err := rows.Scan(&server, &name, &schema); err != nil {
			return nil, err
		}
		fullName := "mcp__" + server + "__" + name
		if enabled, configured := bindings[fullName]; !configured || enabled {
			schemas[fullName] = schema
		}
	}
	return schemas, rows.Err()
}

func known(name string) bool {
	for _, item := range Names() {
		if item == name {
			return true
		}
	}
	return false
}

func validateInput(name string, raw json.RawMessage) error {
	switch name {
	case "http.read":
		var value HTTPInput
		if err := decodeStrict(raw, &value); err != nil || value.URL == "" {
			return task.ErrInvalid
		}
	case "http.exchange":
		if _, _, _, err := decodeExchangeInput(raw); err != nil {
			return task.ErrInvalid
		}
	case "http.replay":
		if _, err := decodeReplayInput(raw); err != nil {
			return task.ErrInvalid
		}
	case "traffic.search":
		if _, err := validateTrafficSearch(raw); err != nil {
			return task.ErrInvalid
		}
	case "traffic.get":
		if _, err := validateTrafficGet(raw); err != nil {
			return task.ErrInvalid
		}
	case "traffic.blob":
		if _, err := validateTrafficBlob(raw); err != nil {
			return task.ErrInvalid
		}
	case "traffic.coverage":
		if err := validateCoverage(raw); err != nil {
			return task.ErrInvalid
		}
	case "discovery.plan":
		if _, err := decodeDiscoveryPlan(raw); err != nil {
			return task.ErrInvalid
		}
	case "discovery.compare":
		if _, err := decodeDiscoveryCompare(raw); err != nil {
			return task.ErrInvalid
		}
	case "crawl.frontier":
		if _, err := validateCrawlFrontier(raw); err != nil {
			return task.ErrInvalid
		}
	case "crawl.run":
		if _, err := decodeCrawlRun(raw); err != nil {
			return task.ErrInvalid
		}
	case "js.endpoints":
		if _, err := validateJSEndpoints(raw); err != nil {
			return task.ErrInvalid
		}
	case "source.search":
		if _, err := validateSourceSearch(raw); err != nil {
			return task.ErrInvalid
		}
	case "source.read":
		if _, err := validateSourceRead(raw); err != nil {
			return task.ErrInvalid
		}
	case "source.outline":
		if _, err := validateSourceOutline(raw); err != nil {
			return task.ErrInvalid
		}
	case "source.calls":
		if _, err := validateSourceOutline(raw); err != nil {
			return task.ErrInvalid
		}
	case "source.diff":
		if _, err := validateSourceDiff(raw); err != nil {
			return task.ErrInvalid
		}
	case "workspace.read", "workspace.write":
		var value fileInput
		if err := decodeStrict(raw, &value); err != nil || !safeName(value.Name) {
			return task.ErrInvalid
		}
	case "workspace.list":
		var value struct{}
		if err := decodeStrict(raw, &value); err != nil {
			return task.ErrInvalid
		}
	case "bash.run":
		if _, err := decodeBashInput(raw); err != nil {
			return task.ErrInvalid
		}
	case "command.run":
		var value commandInput
		if err := decodeStrict(raw, &value); err != nil || len(value.Args) == 0 {
			return task.ErrInvalid
		}
	case "browser.run":
		if _, err := decodeBrowserInput(raw); err != nil {
			return task.ErrInvalid
		}
	case "skill.load":
		var value struct {
			Name string `json:"name"`
		}
		if err := decodeStrict(raw, &value); err != nil || value.Name == "" {
			return task.ErrInvalid
		}
	case "skill.kb_search":
		if _, err := decodeKBSearch(raw); err != nil {
			return task.ErrInvalid
		}
	case "skill.kb_read":
		if _, err := decodeKBRead(raw); err != nil {
			return task.ErrInvalid
		}
	case "skill.corpus_query":
		if _, err := decodeCorpusQuery(raw); err != nil {
			return task.ErrInvalid
		}
	case "finding.report":
		if _, err := decodeFindingReport(raw); err != nil {
			return task.ErrInvalid
		}
	case "finding.verify":
		if _, err := decodeFindingVerify(raw); err != nil {
			return task.ErrInvalid
		}
	case "capability.publish":
		if _, err := decodeCapabilityPublish(raw); err != nil {
			return task.ErrInvalid
		}
	case "capability.invalidate":
		if _, err := decodeCapabilityInvalidate(raw); err != nil {
			return task.ErrInvalid
		}
	case "experience.adopt":
		if _, err := decodeExperienceAdopt(raw); err != nil {
			return task.ErrInvalid
		}
	case "experience.feedback":
		if _, err := decodeExperienceFeedback(raw); err != nil {
			return task.ErrInvalid
		}
	case "fact.correct":
		if _, err := decodeFactCorrect(raw); err != nil {
			return task.ErrInvalid
		}
	case "budget.extend":
		if _, err := decodeBudgetExtend(raw); err != nil {
			return task.ErrInvalid
		}
	case "context.search":
		if _, err := decodeContextSearch(raw); err != nil {
			return task.ErrInvalid
		}
	case "review.verify":
		if _, err := decodeReviewVerify(raw); err != nil {
			return task.ErrInvalid
		}
	case "task.pause":
		if _, err := decodeTaskPause(raw); err != nil {
			return task.ErrInvalid
		}
	case "ssrf.canary":
		if _, err := decodeSSRFCanary(raw); err != nil {
			return task.ErrInvalid
		}
	case "ssrf.poll":
		if _, err := decodeSSRFPoll(raw); err != nil {
			return task.ErrInvalid
		}
	case "fact.write":
		return validateSchema(builtinSpecs["fact.write"].Schema, raw)
	case "worker.checkpoint":
		if _, err := decodeWorkerCheckpoint(raw); err != nil {
			return task.ErrInvalid
		}
	case "intent.finish":
		if _, err := decodeIntentFinish(raw); err != nil {
			return task.ErrInvalid
		}
	case "asset.upsert":
		var value struct {
			Kind  string `json:"kind"`
			Value string `json:"value"`
		}
		if err := decodeStrict(raw, &value); err != nil || value.Kind != "endpoint" || value.Value == "" {
			return task.ErrInvalid
		}
	default:
		return task.ErrInvalid
	}
	return nil
}

func splitMCPName(name string) (string, string, bool) {
	if !strings.HasPrefix(name, "mcp__") {
		return "", "", false
	}
	parts := strings.SplitN(strings.TrimPrefix(name, "mcp__"), "__", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func (d Dispatcher) validateCall(ctx context.Context, call Call) error {
	if known(call.Name) {
		return validateInput(call.Name, call.Input)
	}
	if call.Name == "fact.write" {
		return validateSchema(builtinSpecs["fact.write"].Schema, call.Input)
	}
	if strings.HasPrefix(call.Name, "browser.") {
		if !d.browserToolsEnabled() {
			return task.ErrInvalid
		}
		for _, spec := range browserSpecs() {
			if spec.Name == call.Name {
				return validateSchema(spec.Schema, call.Input)
			}
		}
		return task.ErrInvalid
	}
	if strings.HasPrefix(call.Name, "custom__") {
		item, err := d.custom(ctx, call.OrganizationID, strings.TrimPrefix(call.Name, "custom__"))
		if err != nil || !item.Enabled {
			return task.ErrInvalid
		}
		return validateSchema(item.InputSchema, call.Input)
	}
	server, name, ok := splitMCPName(call.Name)
	if !ok {
		return task.ErrInvalid
	}
	var schema json.RawMessage
	var enabled bool
	if err := d.Pool.QueryRow(ctx, `SELECT mt.input_schema,ms.enabled AND mt.enabled AND EXISTS(SELECT 1 FROM run_loaded_skills rls JOIN agent_runs ar ON ar.id=rls.run_id JOIN skills sk ON sk.id=rls.skill_id WHERE rls.run_id=$4 AND sk.enabled AND ms.name=ANY(sk.mcps) AND (NOT EXISTS(SELECT 1 FROM task_skills ts WHERE ts.task_id=ar.task_id) OR EXISTS(SELECT 1 FROM task_skills ts WHERE ts.task_id=ar.task_id AND ts.skill_id=sk.id))) FROM mcp_tools mt JOIN mcp_servers ms ON ms.id=mt.server_id WHERE ms.organization_id=$1 AND ms.name=$2 AND mt.name=$3`, call.OrganizationID, server, name, call.RunID).Scan(&schema, &enabled); err != nil || !enabled {
		return task.ErrInvalid
	}
	return validateSchema(schema, call.Input)
}

func sameJSON(a, b json.RawMessage) bool {
	var left, right any
	if json.Unmarshal(a, &left) != nil || json.Unmarshal(b, &right) != nil {
		return false
	}
	canonicalLeft, _ := json.Marshal(left)
	canonicalRight, _ := json.Marshal(right)
	return string(canonicalLeft) == string(canonicalRight)
}

func (d Dispatcher) Execute(ctx context.Context, call Call) (out Outcome, err error) {
	start := time.Now()
	defer func() {
		status := "succeeded"
		if err != nil {
			status = "failed"
		}
		labels := map[string]string{"tool": call.Name, "status": status}
		metrics.Default.Inc("tool_calls_total", labels)
		metrics.Default.ObserveSeconds("tool_call_seconds", time.Since(start).Seconds(), map[string]string{"tool": call.Name})
	}()
	if call.Name == "browser.run" && d.browserToolsEnabled() {
		return Outcome{}, task.ErrInvalid
	}
	if (call.Name == "command.run" && d.CommandImage == "") || (call.Name == "bash.run" && d.Sandbox.Image == "") || (call.Name == "browser.run" && d.BrowserSocket == "") || len(call.Input) == 0 || len(call.Input) > 1<<20 || len(call.IdempotencyKey) < 8 || len(call.IdempotencyKey) > 240 {
		return Outcome{}, task.ErrInvalid
	}
	var prior Outcome
	var priorName, priorTask, priorIntent, priorOrg string
	var priorInput json.RawMessage
	err = d.Pool.QueryRow(ctx, `SELECT id,status,coalesce(summary,''),output,scope_version,name,input,task_id,intent_id,organization_id FROM tool_calls WHERE idempotency_key=$1`, call.IdempotencyKey).Scan(&prior.ID, &prior.Status, &prior.Summary, &prior.Output, &prior.ScopeVersion, &priorName, &priorInput, &priorTask, &priorIntent, &priorOrg)
	if err == nil {
		if priorName != call.Name || !sameJSON(priorInput, call.Input) || priorTask != call.TaskID || priorIntent != call.IntentID || priorOrg != call.OrganizationID {
			return Outcome{}, task.ErrConflict
		}
		switch prior.Status {
		case "succeeded":
			return prior, nil
		case "running", "queued":
			return prior, ErrInProgress
		case "blocked", "failed", "cancelled":
			return prior, ErrToolBlocked
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Outcome{}, err
	}
	var valid bool
	if err := d.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM agent_runs r JOIN tasks t ON t.id=r.task_id JOIN task_intents i ON i.id=r.intent_id WHERE r.id=$1 AND r.role='worker' AND r.status='running' AND r.task_id=$2 AND r.intent_id=$3 AND r.organization_id=$4 AND t.organization_id=$4 AND t.status='running' AND i.status='running')`, call.RunID, call.TaskID, call.IntentID, call.OrganizationID).Scan(&valid); err != nil {
		return Outcome{}, err
	}
	if !valid {
		return Outcome{}, task.ErrConflict
	}
	detail, err := (task.Store{Pool: d.Pool}).Get(ctx, call.OrganizationID, call.TaskID)
	if err != nil {
		return Outcome{}, err
	}
	// Operator rules run before the built-in policy: they express what this
	// particular task must not do even inside its authorized scope.
	if decision, ruleErr := d.evaluateIntercept(ctx, call); ruleErr != nil {
		return Outcome{}, ruleErr
	} else if blocked := interceptOutcome(decision, call.Name); blocked != nil {
		return Outcome{}, blocked
	}
	id := identity.NewID()
	reserveTx, err := d.Pool.Begin(ctx)
	if err != nil {
		return Outcome{}, err
	}
	defer reserveTx.Rollback(ctx)
	var used, maximum int
	var withinTime bool
	err = reserveTx.QueryRow(ctx, `SELECT tool_calls_used,max_tool_calls,started_at+max_seconds*interval '1 second'>now() FROM worker_run_budgets WHERE run_id=$1 AND organization_id=$2 AND task_id=$3 AND intent_id=$4 FOR UPDATE`, call.RunID, call.OrganizationID, call.TaskID, call.IntentID).Scan(&used, &maximum, &withinTime)
	if errors.Is(err, pgx.ErrNoRows) {
		return Outcome{}, ErrWorkerBudgetExhausted
	}
	if err != nil {
		return Outcome{}, err
	}
	if (maximum > 0 && used >= maximum) || !withinTime {
		return Outcome{}, ErrWorkerBudgetExhausted
	}
	inserted, err := reserveTx.Exec(ctx, `INSERT INTO tool_calls(id,organization_id,task_id,intent_id,run_id,agent_key,name,input,idempotency_key,scope_version,status) VALUES($1,$2,$3,$4,$5,'worker',$6,$7,$8,$9,'queued') ON CONFLICT(idempotency_key) DO NOTHING`, id, call.OrganizationID, call.TaskID, call.IntentID, call.RunID, call.Name, call.Input, call.IdempotencyKey, detail.Task.ScopeVersion)
	if err != nil {
		return Outcome{}, err
	}
	if inserted.RowsAffected() == 1 {
		if _, err = reserveTx.Exec(ctx, `UPDATE worker_run_budgets SET tool_calls_used=tool_calls_used+1,updated_at=now() WHERE run_id=$1`, call.RunID); err != nil {
			return Outcome{}, err
		}
	}
	if err = reserveTx.Commit(ctx); err != nil {
		return Outcome{}, err
	}
	var status, existingName, existingTask, existingIntent, existingOrg string
	var existingInput json.RawMessage
	var summary *string
	var output json.RawMessage
	var scopeVersion int64
	if err = d.Pool.QueryRow(ctx, `SELECT id,status,name,input,summary,output,scope_version,task_id,intent_id,organization_id FROM tool_calls WHERE idempotency_key=$1`, call.IdempotencyKey).Scan(&id, &status, &existingName, &existingInput, &summary, &output, &scopeVersion, &existingTask, &existingIntent, &existingOrg); err != nil {
		return Outcome{}, err
	}
	if inserted.RowsAffected() == 0 {
		if existingName != call.Name || !sameJSON(existingInput, call.Input) || existingTask != call.TaskID || existingIntent != call.IntentID || existingOrg != call.OrganizationID {
			return Outcome{}, task.ErrConflict
		}
		if status == "succeeded" {
			return Outcome{ID: id, Status: status, Summary: deref(summary), Output: output, ScopeVersion: scopeVersion}, nil
		}
		if status == "running" || status == "queued" {
			return Outcome{ID: id, Status: status}, ErrInProgress
		}
		if status == "blocked" || status == "failed" || status == "cancelled" {
			return Outcome{ID: id, Status: status, Summary: deref(summary)}, ErrToolBlocked
		}
	}
	if inserted.RowsAffected() == 1 {
		if _, err = d.Pool.Exec(ctx, `UPDATE tool_calls SET status='policy_check' WHERE id=$1 AND status='queued'`, id); err != nil {
			return Outcome{}, err
		}
	}
	if (call.Settling || strings.HasPrefix(call.IdempotencyKey, "settle/")) && !settlementAllowedTools[call.Name] {
		return d.block(ctx, call, id, "预算收尾阶段仅允许调用 finding.report 或 asset.upsert 落库既有证据，禁止发起新探测")
	}
	if err := d.validateCall(ctx, call); err != nil {
		// Keep the specific reason. The generic "input invalid" taught the model
		// nothing, so it retried the same rejected shape: 145 http.exchange calls
		// carried an inline Authorization header and were answered with silence.
		return d.block(ctx, call, id, "入参无效："+err.Error())
	}
	var enabled *bool
	err = d.Pool.QueryRow(ctx, `SELECT enabled FROM tool_bindings WHERE organization_id=$1 AND agent_role='worker' AND tool_name=$2`, call.OrganizationID, call.Name).Scan(&enabled)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Outcome{}, err
	}
	if enabled != nil && !*enabled {
		return d.block(ctx, call, id, "工具未绑定给 Worker")
	}
	// Approval mode gates the risky tools; autonomous mode does not. A call that
	// is irreversible on the target needs an explicit approval regardless of
	// mode, otherwise "autonomous" quietly means "authorised to delete".
	if d.needsApproval(detail.Task.PolicyMode, call.Name) || (dangerousGuardEnabled() && dangerousOperation(call.Name, call.Input)) {
		var approvalStatus string
		err = d.Pool.QueryRow(ctx, `SELECT status FROM tool_approvals WHERE tool_call_id=$1`, id).Scan(&approvalStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			_, err = d.Pool.Exec(ctx, `INSERT INTO tool_approvals(id,tool_call_id,organization_id,requested_by,status) VALUES($1,$2,$3,$4,'pending')`, identity.NewID(), id, call.OrganizationID, call.ActorID)
			if err != nil {
				return Outcome{}, err
			}
			if err := d.audit(ctx, call, id, "tool.approval_requested", ""); err != nil {
				return Outcome{}, err
			}
			return Outcome{ID: id, Status: "policy_check", ScopeVersion: scopeVersion}, ErrApprovalRequired
		}
		if err != nil {
			return Outcome{}, err
		}
		if approvalStatus != "approved" {
			return Outcome{ID: id, Status: "policy_check", ScopeVersion: scopeVersion}, ErrApprovalRequired
		}
	}
	if detail.Task.ScopeVersion != scopeVersion {
		return d.block(ctx, call, id, "授权范围版本已改变")
	}
	if err := d.preflight(ctx, call, detail); err != nil {
		return d.blockPolicy(ctx, call, id, err)
	}
	tag, err := d.Pool.Exec(ctx, `UPDATE tool_calls SET status='running',run_id=$2,started_at=now() WHERE id=$1 AND status='policy_check'`, id, call.RunID)
	if err != nil {
		return Outcome{}, err
	}
	if tag.RowsAffected() != 1 {
		return Outcome{ID: id, Status: "running"}, ErrInProgress
	}
	if err := d.audit(ctx, call, id, "tool.policy_allowed", ""); err != nil {
		return Outcome{}, err
	}
	started := time.Now()
	var result Result
	var executeErr error
	switch call.Name {
	case "http.read":
		h := HTTPRead{Enforcer: d.Enforcer, Egress: EgressLimits{Throttle: d.Egress, OrganizationID: call.OrganizationID, TaskID: call.TaskID}, Scopes: func(ctx context.Context) ([]task.ScopeEntry, int64, error) {
			current, err := (task.Store{Pool: d.Pool}).Get(ctx, call.OrganizationID, call.TaskID)
			return current.Scope, current.Task.ScopeVersion, err
		}}
		result, _, executeErr = h.Execute(ctx, call.Input)
	case "http.exchange":
		h := HTTPExchange{Enforcer: d.Enforcer, Egress: EgressLimits{Throttle: d.Egress, OrganizationID: call.OrganizationID, TaskID: call.TaskID}, Scopes: func(ctx context.Context) ([]task.ScopeEntry, int64, error) {
			current, err := (task.Store{Pool: d.Pool}).Get(ctx, call.OrganizationID, call.TaskID)
			return current.Scope, current.Task.ScopeVersion, err
		}, IdentityHeaders: func(ctx context.Context, id, url string) (map[string]string, error) {
			return (HTTPIdentityStore{Pool: d.Pool, DataDir: d.DataDir}).Headers(ctx, call.OrganizationID, call.TaskID, id, url)
		}}
		result, _, executeErr = h.Execute(ctx, call.Input)
	case "http.replay":
		var request json.RawMessage
		request, executeErr = d.replayRequest(ctx, call)
		if executeErr == nil {
			h := HTTPExchange{Enforcer: d.Enforcer, Egress: EgressLimits{Throttle: d.Egress, OrganizationID: call.OrganizationID, TaskID: call.TaskID}, Scopes: func(ctx context.Context) ([]task.ScopeEntry, int64, error) {
				current, err := (task.Store{Pool: d.Pool}).Get(ctx, call.OrganizationID, call.TaskID)
				return current.Scope, current.Task.ScopeVersion, err
			}, IdentityHeaders: func(ctx context.Context, id, url string) (map[string]string, error) {
				return (HTTPIdentityStore{Pool: d.Pool, DataDir: d.DataDir}).Headers(ctx, call.OrganizationID, call.TaskID, id, url)
			}}
			result, _, executeErr = h.Execute(ctx, request)
		}
	case "traffic.search":
		result, executeErr = d.searchTraffic(ctx, call)
	case "traffic.get":
		result, executeErr = d.getTraffic(ctx, call)
	case "traffic.blob":
		result, executeErr = d.trafficBlob(ctx, call)
	case "traffic.coverage":
		result, executeErr = d.trafficCoverage(ctx, call)
	case "discovery.plan":
		result, executeErr = d.discoveryPlan(ctx, call)
	case "discovery.compare":
		result, executeErr = d.discoveryCompare(ctx, call)
	case "crawl.frontier":
		result, executeErr = d.crawlFrontier(ctx, call)
	case "crawl.run":
		result, executeErr = d.crawlRun(ctx, call, id)
	case "js.endpoints":
		result, executeErr = d.jsEndpoints(ctx, call)
	case "source.search":
		result, executeErr = d.searchSource(ctx, call)
	case "source.read":
		result, executeErr = d.readSource(ctx, call)
	case "source.outline":
		result, executeErr = d.outlineSource(ctx, call)
	case "source.calls":
		result, executeErr = d.sourceCalls(ctx, call)
	case "source.diff":
		result, executeErr = d.sourceDiff(ctx, call)
	case "workspace.read", "workspace.write", "workspace.list":
		result, executeErr = (Workspace{Root: d.DataDir}).Execute(ctx, call.TaskID, call.IntentID, call.Name, call.Input)
	case "bash.run":
		result, executeErr = d.runBash(ctx, call, id)
	case "command.run":
		result, executeErr = (Command{Workspace: Workspace{Root: d.DataDir}, Image: d.CommandImage}).Execute(ctx, call.TaskID, call.IntentID, call.Input)
	case "browser.run":
		result, executeErr = d.runBrowser(ctx, call, id)
	case "skill.load":
		var input struct {
			Name string `json:"name"`
		}
		if executeErr = decodeStrict(call.Input, &input); executeErr == nil {
			var record skill.Record
			var body string
			record, body, executeErr = (skill.Store{Pool: d.Pool}).Load(ctx, call.OrganizationID, call.RunID, input.Name)
			if executeErr == nil {
				var unlocked []string
				unlocked, executeErr = d.AvailableForRun(ctx, call.OrganizationID, call.RunID)
				if executeErr == nil {
					result = Result{Summary: "已加载 " + record.Manifest.String(), Output: []byte(body + "\n\n已解锁工具：" + strings.Join(unlocked, ", ")), ContentType: "text/markdown"}
				}
			}
		}
	case "skill.kb_search":
		result, executeErr = d.kbSearch(ctx, call)
	case "skill.kb_read":
		result, executeErr = d.kbRead(ctx, call)
	case "skill.corpus_query":
		result, executeErr = d.corpusQuery(ctx, call)
	case "finding.report":
		result, executeErr = d.reportFinding(ctx, call)
	case "finding.verify":
		result, executeErr = d.verifyFinding(ctx, call)
	case "capability.publish":
		result, executeErr = d.publishCapability(ctx, call)
	case "capability.invalidate":
		result, executeErr = d.invalidateCapability(ctx, call)
	case "experience.adopt":
		result, executeErr = d.adoptExperience(ctx, call)
	case "experience.feedback":
		result, executeErr = d.feedbackExperience(ctx, call)
	case "fact.correct":
		result, executeErr = d.correctFact(ctx, call)
	case "budget.extend":
		result, executeErr = d.extendBudget(ctx, call)
	case "context.search":
		result, executeErr = d.searchContext(ctx, call)
	case "review.verify":
		result, executeErr = d.submitReview(ctx, call)
	case "task.pause":
		result, executeErr = d.pauseForLogin(ctx, call)
	case "ssrf.canary":
		result, executeErr = d.ssrfCanary(ctx, call, id)
	case "ssrf.poll":
		result, executeErr = d.ssrfPoll(ctx, call)
	case "fact.write":
		result, executeErr = d.writeFact(ctx, call)
	case "worker.checkpoint":
		result, executeErr = d.saveCheckpoint(ctx, call)
	case "intent.finish":
		result, executeErr = d.finishIntent(ctx, call)
	case "asset.upsert":
		var input struct {
			Kind  string `json:"kind"`
			Value string `json:"value"`
		}
		if executeErr = decodeStrict(call.Input, &input); executeErr == nil {
			var item task.Asset
			item, executeErr = (task.Store{Pool: d.Pool}).UpsertAsset(ctx, call.OrganizationID, call.ActorID, task.AssetInput{Kind: input.Kind, Value: input.Value, SourceTaskID: &call.TaskID})
			if executeErr == nil {
				_, executeErr = d.Pool.Exec(ctx, `INSERT INTO exploration_anchors(node_id,asset_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, call.IntentID, item.ID)
				if executeErr == nil {
					payload, _ := json.Marshal(item)
					result = Result{Summary: "已记录受控 HTTP 观察中的新资产：" + item.DisplayValue, Output: payload, ContentType: "application/json"}
					d.enrichAsset(call, item)
				}
			}
		}
	default:
		if strings.HasPrefix(call.Name, "browser.") {
			result, executeErr = d.browserCall(ctx, call, id)
		} else if strings.HasPrefix(call.Name, "custom__") {
			result, executeErr = d.executeCustom(ctx, call)
		} else if server, name, ok := splitMCPName(call.Name); ok {
			var output []byte
			executeErr = d.enforceURLArguments(ctx, call, detail)
			if executeErr == nil {
				output, executeErr = (mcpclient.Store{Pool: d.Pool, Enforcer: d.Enforcer, Secrets: d.Secrets, EgressURL: d.MCPEgressURL, Network: d.MCPNetwork, CACert: d.CACert}).Call(ctx, call.OrganizationID, call.RunID, server, name, call.Input)
			}
			if executeErr == nil {
				result = Result{Summary: "MCP 工具 " + call.Name + " 已返回", Output: output, ContentType: "application/json"}
			}
		}
	}
	if executeErr != nil {
		if errors.Is(executeErr, policy.ErrOutOfScope) || errors.Is(executeErr, policy.ErrProtectedTarget) {
			return d.blockPolicy(ctx, call, id, executeErr)
		}
		_, _ = d.Pool.Exec(context.WithoutCancel(ctx), `UPDATE tool_calls SET status='failed',error_class='execution_failed',summary=$2,duration_ms=$3,completed_at=now() WHERE id=$1 AND status='running'`, id, executeErr.Error(), time.Since(started).Milliseconds())
		_ = d.audit(context.WithoutCancel(ctx), call, id, "tool.failed", executeErr.Error())
		return Outcome{ID: id, Status: "failed", Summary: executeErr.Error()}, executeErr
	}
	var latestScopeVersion int64
	if err := d.Pool.QueryRow(ctx, `SELECT scope_version FROM tasks WHERE id=$1`, call.TaskID).Scan(&latestScopeVersion); err != nil {
		return Outcome{}, err
	}
	if latestScopeVersion != scopeVersion {
		return d.block(ctx, call, id, "授权范围已更新，执行结果已丢弃")
	}
	if result.Exchange != nil {
		ex := result.Exchange
		_, err := (traffic.Store{Pool: d.Pool, Blobs: blob.Store{Root: d.DataDir}}).Record(ctx, traffic.RecordInput{OrganizationID: call.OrganizationID, TaskID: call.TaskID, RunID: call.RunID, IntentID: call.IntentID, ToolCallID: id, Method: ex.Method, URL: ex.URL, RemoteIP: ex.RemoteIP, StatusCode: ex.StatusCode, TLS: ex.TLS, RequestHeaders: ex.RequestHeaders, ResponseHeaders: ex.ResponseHeaders, RequestRaw: ex.RequestRaw, ResponseRaw: ex.ResponseRaw, RequestedAt: ex.RequestedAt, RespondedAt: ex.RespondedAt})
		if err != nil {
			_, _ = d.Pool.Exec(context.WithoutCancel(ctx), `UPDATE tool_calls SET status='failed',error_class='capture_failed',summary=$2,completed_at=now() WHERE id=$1 AND status='running'`, id, err.Error())
			return Outcome{ID: id, Status: "failed", Summary: err.Error()}, err
		}
	}
	blobHash, err := d.capture(result.Output)
	if err != nil {
		return Outcome{}, err
	}
	spillFile := ""
	if len(result.Output) > 16<<10 && d.DataDir != "" && call.TaskID != "" && call.IntentID != "" {
		spillName := "tool-output-" + id
		if len(id) >= 8 {
			spillName = "tool-output-" + id[:8] + ".txt"
		}
		wsDir := filepath.Join(d.DataDir, "workspaces", call.TaskID, call.IntentID)
		if mkErr := os.MkdirAll(wsDir, 0700); mkErr == nil {
			if wrErr := os.WriteFile(filepath.Join(wsDir, spillName), result.Output, 0600); wrErr == nil {
				spillFile = spillName
			}
		}
	}
	preview := result.Output
	if len(preview) > 16<<10 {
		preview = append(append([]byte{}, preview[:8<<10]...), preview[len(preview)-(8<<10):]...)
	}
	payloadMap := map[string]any{
		"preview":      string(preview),
		"content_type": result.ContentType,
		"remote_ip":    result.RemoteIP,
		"truncated":    result.Truncated || len(result.Output) > 16<<10,
		"bytes":        len(result.Output),
	}
	if blobHash != "" {
		payloadMap["blob_hash"] = blobHash
	}
	if spillFile != "" {
		payloadMap["spill_file"] = spillFile
		payloadMap["spill_hint"] = "完整输出已溢写至工作区文件 " + spillFile + "，可用 workspace.read 或 context.search 按需检索"
	}
	encoded, _ := json.Marshal(payloadMap)
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	tx, err := d.Pool.Begin(settleCtx)
	if err != nil {
		return Outcome{}, err
	}
	defer tx.Rollback(settleCtx)
	if _, err = tx.Exec(settleCtx, `UPDATE tool_calls SET status='succeeded',summary=$2,output=$3,blob_hash=$4,exit_code=$5,duration_ms=$6,response_bytes=$7,completed_at=now() WHERE id=$1 AND status='running'`, id, result.Summary, encoded, blobHash, result.ExitCode, time.Since(started).Milliseconds(), len(result.Output)); err != nil {
		return Outcome{}, err
	}
	if _, err = tx.Exec(settleCtx, `UPDATE task_budgets SET tool_calls=tool_calls+1,updated_at=now() WHERE task_id=$1`, call.TaskID); err != nil {
		return Outcome{}, err
	}
	if _, err = tx.Exec(settleCtx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id,detail) VALUES($1,$2,$3,'tool.succeeded','tool_call',$4,'{}'::jsonb)`, identity.NewID(), call.OrganizationID, call.ActorID, id); err != nil {
		return Outcome{}, err
	}
	if err = tx.Commit(settleCtx); err != nil {
		return Outcome{}, err
	}
	return Outcome{ID: id, Status: "succeeded", Summary: result.Summary, Output: encoded, ScopeVersion: scopeVersion}, nil
}

func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// StopSandbox tears down the run container and its work directory. It is
// best-effort: callers invoke it after the run already reached a terminal
// state, and a missing container is not an error.
// ReapSandboxes stops containers whose run is already terminal. It returns how
// many were removed so the reconciler can log the sweep.
func (d Dispatcher) ReapSandboxes(ctx context.Context, active map[string]bool) int {
	if d.Sandbox.Image == "" {
		return 0
	}
	stopped, _ := d.Sandbox.Reap(ctx, active)
	return stopped
}

func (d Dispatcher) StopSandbox(ctx context.Context, runID string) {
	if d.Sandbox.Image == "" || strings.TrimSpace(runID) == "" {
		return
	}
	_ = d.Sandbox.Stop(ctx, runID)
	_ = d.Sandbox.Cleanup(runID)
}

// needsApproval gates tools only in explicit approval mode. "graded" used to
// pause on every bash/HTTP call, which turned a normal autonomous run into a
// click-through queue; the mode now differs in planning, not in whether the
// operator has to babysit each request.
func (d Dispatcher) needsApproval(mode, name string) bool {
	if mode != "approval" {
		return false
	}
	return name == "workspace.write" || name == "finding.report" || name == "asset.upsert" || name == "bash.run" || name == "command.run" || name == "browser.run" || name == "http.exchange" || name == "http.replay" || name == "ssrf.canary" || strings.HasPrefix(name, "mcp__")
}

func (d Dispatcher) preflight(ctx context.Context, call Call, detail task.Detail) error {
	if call.Name == "finding.report" {
		var observed bool
		if err := d.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tool_calls WHERE run_id=$1 AND task_id=$2 AND intent_id=$3 AND name IN ('http.read','http.exchange','http.replay','bash.run') AND status='succeeded') OR EXISTS(SELECT 1 FROM traffic WHERE run_id=$1 AND task_id=$2 AND intent_id=$3)`, call.RunID, call.TaskID, call.IntentID).Scan(&observed); err != nil {
			return err
		}
		if !observed {
			return errors.New("本方向还没有真实 HTTP 观察：请先用 http.exchange（登录态用 auth_profile_id）在本方向重新请求目标，再调用 finding.report；只读历史流量不算")
		}
	}
	if call.Name == "asset.upsert" {
		var input struct {
			Kind  string `json:"kind"`
			Value string `json:"value"`
		}
		if err := decodeStrict(call.Input, &input); err != nil {
			return err
		}
		var observed bool
		if err := d.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM traffic WHERE run_id=$1 AND task_id=$2 AND intent_id=$3 AND organization_id=$4 AND (url=$5 OR url LIKE $5 || '%' OR url LIKE '%' || $5))
			OR EXISTS(SELECT 1 FROM tool_calls WHERE run_id=$1 AND task_id=$2 AND intent_id=$3 AND name IN ('http.read','http.exchange','http.replay','bash.run') AND status='succeeded' AND (input->>'url'=$5 OR coalesce(input->>'command','') LIKE '%' || $5 || '%'))`, call.RunID, call.TaskID, call.IntentID, call.OrganizationID, input.Value).Scan(&observed); err != nil {
			return err
		}
		if !observed {
			return errors.New("记录资产前需要同一 Run 的真实观察：请先用 http.exchange 请求该资产，再调用 asset.upsert")
		}
		_, err := d.Enforcer.Authorize(ctx, input.Value, detail.Scope, detail.Task.ScopeVersion)
		return err
	}
	var urlText string
	if call.Name == "http.read" {
		var input HTTPInput
		if err := decodeStrict(call.Input, &input); err != nil {
			return err
		}
		urlText = input.URL
	} else if call.Name == "http.exchange" {
		input, _, _, err := decodeExchangeInput(call.Input)
		if err != nil {
			return err
		}
		urlText = input.URL
	} else if call.Name == "crawl.run" {
		input, err := decodeCrawlRun(call.Input)
		if err != nil {
			return err
		}
		urlText = input.SeedURL
	} else if call.Name == "browser.run" {
		input, err := decodeBrowserInput(call.Input)
		if err != nil {
			return err
		}
		urlText = input.URL
	} else if call.Name == "http.replay" {
		raw, err := d.replayRequest(ctx, call)
		if err != nil {
			return err
		}
		input, _, _, err := decodeExchangeInput(raw)
		if err != nil {
			return err
		}
		urlText = input.URL
	} else if strings.HasPrefix(call.Name, "custom__") {
		value, _, err := d.customURL(ctx, call)
		if err != nil {
			return err
		}
		urlText = value
	} else if _, _, ok := splitMCPName(call.Name); ok {
		return d.enforceURLArguments(ctx, call, detail)
	}
	if urlText != "" {
		_, err := d.Enforcer.Authorize(ctx, urlText, detail.Scope, detail.Task.ScopeVersion)
		return err
	}
	return nil
}

func (d Dispatcher) enforceURLArguments(ctx context.Context, call Call, detail task.Detail) error {
	var input any
	if err := json.Unmarshal(call.Input, &input); err != nil {
		return err
	}
	var check func(any) error
	check = func(value any) error {
		switch v := value.(type) {
		case string:
			if strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") {
				_, err := d.Enforcer.Authorize(ctx, v, detail.Scope, detail.Task.ScopeVersion)
				return err
			}
		case []any:
			for _, item := range v {
				if err := check(item); err != nil {
					return err
				}
			}
		case map[string]any:
			for _, item := range v {
				if err := check(item); err != nil {
					return err
				}
			}
		}
		return nil
	}
	return check(input)
}

func (d Dispatcher) block(ctx context.Context, call Call, id, reason string) (Outcome, error) {
	return d.blockDetailed(ctx, call, id, reason, map[string]any{"reason": reason, "tool": call.Name})
}

func (d Dispatcher) blockPolicy(ctx context.Context, call Call, id string, decisionErr error) (Outcome, error) {
	metadata := map[string]any{"reason": decisionErr.Error(), "tool": call.Name}
	if call.Name == "http.read" || call.Name == "http.exchange" || call.Name == "http.replay" || call.Name == "browser.run" {
		var input HTTPInput
		if json.Unmarshal(call.Input, &input) == nil {
			if parsed, err := url.Parse(input.URL); err == nil {
				parsed.User, parsed.RawQuery, parsed.Fragment = nil, "", ""
				metadata["requested_target"] = parsed.String()
			}
		}
	}
	var denial *policy.Denial
	if errors.As(decisionErr, &denial) {
		metadata["blocked_target"] = denial.Target
		metadata["resolved_ips"] = denial.ResolvedIPs
		metadata["rule"] = denial.Rule
	}
	return d.blockDetailed(ctx, call, id, decisionErr.Error(), metadata)
}

func (d Dispatcher) blockDetailed(ctx context.Context, call Call, id, reason string, metadata map[string]any) (Outcome, error) {
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	tx, err := d.Pool.Begin(settleCtx)
	if err != nil {
		return Outcome{}, err
	}
	defer tx.Rollback(settleCtx)
	if _, err = tx.Exec(settleCtx, `UPDATE tool_calls SET status='blocked',policy_reason=$2,summary=$2,completed_at=now() WHERE id=$1 AND status IN ('queued','policy_check','running')`, id, reason); err != nil {
		return Outcome{}, err
	}
	encoded, _ := json.Marshal(metadata)
	if _, err = tx.Exec(settleCtx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id,detail) VALUES($1,$2,$3,'tool.policy_blocked','tool_call',$4,$5)`, identity.NewID(), call.OrganizationID, call.ActorID, id, encoded); err != nil {
		return Outcome{}, err
	}
	if err = tx.Commit(settleCtx); err != nil {
		return Outcome{}, err
	}
	return Outcome{ID: id, Status: "blocked", Summary: FramePlatformBlock(reason)}, ErrToolBlocked
}

func (d Dispatcher) audit(ctx context.Context, call Call, id, action, reason string) error {
	metadata, _ := json.Marshal(map[string]string{"reason": reason, "tool": call.Name})
	_, err := d.Pool.Exec(ctx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id,detail) VALUES($1,$2,$3,$4,'tool_call',$5,$6)`, identity.NewID(), call.OrganizationID, call.ActorID, action, id, metadata)
	return err
}

func (d Dispatcher) capture(output []byte) (string, error) {
	if len(output) <= 16<<10 {
		return "", nil
	}
	if d.DataDir == "" {
		return "", errors.New("缺少输出存储目录")
	}
	sum := sha256.Sum256(output)
	hash := hex.EncodeToString(sum[:])
	dir := filepath.Join(d.DataDir, "tool-blobs", hash[:2])
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	filename := filepath.Join(dir, hash)
	if err := os.WriteFile(filename, output, 0600); err != nil {
		return "", err
	}
	return hash, nil
}

func (d Dispatcher) ReadOutput(ctx context.Context, orgID, id string) ([]byte, string, error) {
	var hash *string
	var output json.RawMessage
	err := d.Pool.QueryRow(ctx, `SELECT blob_hash,output FROM tool_calls WHERE id=$1 AND organization_id=$2 AND status='succeeded'`, id, orgID).Scan(&hash, &output)
	if err != nil {
		return nil, "", err
	}
	if hash == nil || *hash == "" {
		return output, "application/json", nil
	}
	if len(*hash) != 64 || strings.Trim(*hash, "0123456789abcdef") != "" {
		return nil, "", fmt.Errorf("invalid blob hash")
	}
	data, err := os.ReadFile(filepath.Join(d.DataDir, "tool-blobs", (*hash)[:2], *hash))
	return data, "application/octet-stream", err
}

// browserToolsEnabled reports whether the fine-grained browser tools exist.
// They are backed by the same browserd that serves browser.run, so the socket is
// the only thing that has to be configured.
func (d Dispatcher) browserToolsEnabled() bool {
	return d.BrowserSocket != ""
}
