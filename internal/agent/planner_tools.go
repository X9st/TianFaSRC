package agent

import (
	"context"
	"encoding/json"
	"net"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/X9st/TianFaSRC/internal/assetquery"
	"github.com/X9st/TianFaSRC/internal/llm"
	"github.com/X9st/TianFaSRC/internal/skill"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// plannerTools is the read-only surface the Planner may query before it emits
// its one-shot atomic decision. Every query is scoped by organization + task.
type plannerTools struct {
	Pool   *pgxpool.Pool
	OrgID  string
	TaskID string
}

func plannerSchema(properties map[string]any, required ...string) json.RawMessage {
	if properties == nil {
		properties = map[string]any{}
	}
	body := map[string]any{"type": "object", "properties": properties, "additionalProperties": false}
	// OpenAI-compatible providers reject "required": null, so the key is only
	// emitted when the tool actually has mandatory fields.
	if len(required) > 0 {
		body["required"] = required
	}
	encoded, _ := json.Marshal(body)
	return encoded
}

type leadDecision struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	Reason string `json:"reason"`
}

func openLeads(ctx context.Context, pool *pgxpool.Pool, taskID string) ([]map[string]any, error) {
	rows, err := pool.Query(ctx, `SELECT id,title,why,suggested_intent,priority FROM intent_leads WHERE task_id=$1 AND status='open' ORDER BY priority DESC,created_at LIMIT 50`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, title, why, suggested string
		var priority int
		if err := rows.Scan(&id, &title, &why, &suggested, &priority); err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"id": id, "title": title, "why": why, "suggested_intent": suggested, "priority": priority})
	}
	return items, rows.Err()
}

const leadRule = "open_leads 非空时，必须在 lead_decisions 中逐条处理：consumed 表示已转成 Intent，declined 必须写 reason；不能忽略任何一条。"

func validateLeadDecisions(decisions []leadDecision, openIDs []string) error {
	open := map[string]bool{}
	for _, id := range openIDs {
		open[id] = true
	}
	seen := map[string]bool{}
	for _, decision := range decisions {
		if !open[decision.ID] || seen[decision.ID] {
			return task.ErrInvalid
		}
		seen[decision.ID] = true
		switch strings.ToLower(strings.TrimSpace(decision.Action)) {
		case "consumed":
		case "declined":
			if strings.TrimSpace(decision.Reason) == "" || len(decision.Reason) > 1000 {
				return task.ErrInvalid
			}
		default:
			return task.ErrInvalid
		}
	}
	if len(open) != len(seen) {
		return task.ErrInvalid
	}
	return nil
}

// plannerToolResultBytes caps one fresh tool result. Results from earlier
// rounds are aged down to plannerAgedToolBytes: keeping the full transcript was
// the dominant cost in the A/B (each round resent every previous observation).
const (
	plannerToolResultBytes = 4 << 10
	plannerAgedToolBytes   = 512
)

func compactToolResult(result string) string {
	return envelopeToolResult(result, plannerToolResultBytes, "结果超过 4KB，已压缩为预览；请缩小 limit 或换更精确的条件重查。")
}

// envelopeToolResult keeps a bounded head preview inside a JSON envelope so the
// message stays parseable and the model can tell truncation from real data.
func envelopeToolResult(result string, limit int, note string) string {
	if len(result) <= limit {
		return result
	}
	head := result[:limit]
	if index := strings.LastIndexByte(head, '\n'); index > limit/2 {
		head = head[:index]
	}
	head = strings.ToValidUTF8(head, "")
	encoded, _ := json.Marshal(map[string]any{
		"compacted": true,
		"bytes":     len(result),
		"note":      note,
		"head":      head,
	})
	return string(encoded)
}

// ageToolResult keeps a short head of an older observation and marks it so a
// second pass does not re-wrap the same message.
func ageToolResult(result string) string {
	if len(result) <= plannerAgedToolBytes || strings.HasPrefix(result, `{"aged":true`) {
		return result
	}
	head := result[:plannerAgedToolBytes]
	head = strings.ToValidUTF8(head, "")
	encoded, _ := json.Marshal(map[string]any{
		"aged":  true,
		"bytes": len(result),
		"note":  "早前轮的观察，已压缩；需要细节请重查该工具。",
		"head":  head,
	})
	return string(encoded)
}

// ageStaleToolResults shrinks every tool message that is not part of the round
// that just ran. The database keeps the full observation; only the in-memory
// transcript used for the next model call is bounded.
func ageStaleToolResults(messages []llm.Message, current map[string]bool) {
	for i := range messages {
		if messages[i].Role != "tool" || current[messages[i].ToolCallID] {
			continue
		}
		messages[i].Content = ageToolResult(messages[i].Content)
	}
}

// canonicalArguments renders arguments with sorted keys and no insignificant
// whitespace, so the same logical call keys the same cache entry.
func canonicalArguments(raw json.RawMessage) string {
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return string(raw)
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return string(raw)
	}
	return string(encoded)
}

// toolCallSignature canonicalizes a tool round so two rounds that ask for the
// same work compare equal regardless of key order or call order.
func toolCallSignature(calls []llm.ToolCall) string {
	parts := make([]string, 0, len(calls))
	for _, call := range calls {
		parts = append(parts, call.Name+"|"+canonicalArguments(call.Arguments))
	}
	sort.Strings(parts)
	return strings.Join(parts, "\n")
}

func (p plannerTools) Specs() []llm.ToolSpec {
	str := func(description string) map[string]any {
		return map[string]any{"type": "string", "description": description}
	}
	integer := func(description string) map[string]any {
		return map[string]any{"type": "integer", "description": description}
	}
	return []llm.ToolSpec{
		{Name: "graph.overview", Description: "Task graph overview: goals, intent statuses, fact/finding/asset counts and traffic summary.", Schema: plannerSchema(nil)},
		{Name: "fact.list", Description: "List confirmed facts, optionally filtered by a summary substring.", Schema: plannerSchema(map[string]any{"query": str("Optional summary substring."), "limit": integer("1-50; default 20.")})},
		{Name: "fact.detail", Description: "Read one fact with its evidence counts.", Schema: plannerSchema(map[string]any{"id": str("Fact id.")}, "id")},
		{Name: "digest.expand", Description: "List the facts covered by a graph digest.", Schema: plannerSchema(map[string]any{"digest_id": str("Digest node id.")}, "digest_id")},
		{Name: "finding.list", Description: "List findings with severity and status.", Schema: plannerSchema(map[string]any{"limit": integer("1-50; default 20.")})},
		{Name: "asset.list", Description: "List assets, optionally filtered by kind or value.", Schema: plannerSchema(map[string]any{"kind": str("Optional asset kind."), "query": str("Optional value substring."), "limit": integer("1-100; default 50.")})},
		{Name: "asset.neighbors", Description: "Show an asset's parent and children.", Schema: plannerSchema(map[string]any{"id": str("Asset id.")}, "id")},
		{Name: "asset.untested", Description: "List assets that no finding references yet.", Schema: plannerSchema(map[string]any{"limit": integer("1-100; default 50.")})},
		{Name: "asset.query", Description: "Filter assets with a small read-only expression, e.g. kind=endpoint AND tech~nginx, port=8080, status>=400. Covers this task's assets plus assets earlier tasks already found inside this task's allowed scope (those carry from_earlier_task=true). Fields: kind,value,host,url,tech,ip,server,title,generator,powered_by,status,port,confidence. Operators: = != ~ !~ > >= < <= (~ is case-insensitive contains; > < only on status/port/confidence). AND binds tighter than OR; parentheses allowed.", Schema: plannerSchema(map[string]any{"query": str("Filter expression."), "limit": integer("1-100; default 50.")}, "query")},
		{Name: "trace.search", Description: "Search prior worker/planner messages for a substring.", Schema: plannerSchema(map[string]any{"query": str("Substring to search."), "limit": integer("1-20; default 8.")}, "query")},
		{Name: "trace.get", Description: "Read one run's messages in order.", Schema: plannerSchema(map[string]any{"run_id": str("Run id."), "limit": integer("1-50; default 20.")}, "run_id")},
		{Name: "traffic.coverage", Description: "Show this task's observed method/path/status coverage.", Schema: plannerSchema(nil)},
		{Name: "source.search", Description: "Literal search in this task's source snapshot. Omit snapshot_id to use the newest one.", Schema: plannerSchema(map[string]any{"query": str("Literal substring, max 120 bytes."), "snapshot_id": str("Optional snapshot id."), "limit": integer("1-30; default 10.")}, "query")},
		{Name: "source.read", Description: "Read a line window of one source file. Omit snapshot_id to use the newest one.", Schema: plannerSchema(map[string]any{"path": str("File path inside the snapshot."), "snapshot_id": str("Optional snapshot id."), "start_line": integer("1-based; default 1."), "end_line": integer("Inclusive; default start+119.")}, "path")},
		{Name: "skill.kb_search", Description: "BM25 section search across the built-in src-hunt knowledge base (60+ vulnerability playbooks, 13 operational rules, 6 attack chains, 16 checklists, 15 payload guides). Returns path + start_line/end_line.", Schema: plannerSchema(map[string]any{"query": str("Keywords or scenario, e.g. 'API 网关 403', '缓存投毒', '白盒 鉴权地图'."), "limit": integer("1-20; default 8.")}, "query")},
		{Name: "skill.kb_read", Description: "Read a targeted line range (max 250 lines) of any src-hunt doc, rule, checklist, attack chain or dictionary.", Schema: plannerSchema(map[string]any{"path": str("Relative path, e.g. '知识库/idor-test.md' or 'rules/dig-scope-workflow.md'."), "start_line": integer("1-based; default 1."), "end_line": integer("Inclusive; default start+119.")}, "path")},
		{Name: "skill.corpus_query", Description: "Search 397 structured SRC corpus entries (negative false-positive exclusions, framework_fingerprints, methodologies, evidence_rules, api_paths, parameters).", Schema: plannerSchema(map[string]any{"query": str("Keywords."), "kind": str("Optional: negative|framework_fingerprint|methodology|evidence_rule|api_path|parameter|crypto_pattern."), "limit": integer("1-25; default 8.")})},
	}
}

func (p plannerTools) Call(ctx context.Context, name string, input json.RawMessage) (string, error) {
	switch name {
	case "graph.overview":
		return p.overview(ctx)
	case "fact.list":
		var args struct {
			Query string `json:"query"`
			Limit int    `json:"limit"`
		}
		_ = json.Unmarshal(input, &args)
		return p.facts(ctx, args.Query, clamp(args.Limit, 20, 50))
	case "fact.detail":
		var args struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(input, &args)
		return p.factDetail(ctx, args.ID)
	case "digest.expand":
		var args struct {
			DigestID string `json:"digest_id"`
		}
		_ = json.Unmarshal(input, &args)
		return p.digestExpand(ctx, args.DigestID)
	case "finding.list":
		var args struct {
			Limit int `json:"limit"`
		}
		_ = json.Unmarshal(input, &args)
		return p.findings(ctx, clamp(args.Limit, 20, 50))
	case "asset.list":
		var args struct {
			Kind  string `json:"kind"`
			Query string `json:"query"`
			Limit int    `json:"limit"`
		}
		_ = json.Unmarshal(input, &args)
		return p.assets(ctx, args.Kind, args.Query, clamp(args.Limit, 50, 100))
	case "asset.neighbors":
		var args struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(input, &args)
		return p.assetNeighbors(ctx, args.ID)
	case "asset.untested":
		var args struct {
			Limit int `json:"limit"`
		}
		_ = json.Unmarshal(input, &args)
		return p.untestedAssets(ctx, clamp(args.Limit, 50, 100))
	case "asset.query":
		var args struct {
			Query string `json:"query"`
			Limit int    `json:"limit"`
		}
		_ = json.Unmarshal(input, &args)
		return p.queryAssets(ctx, args.Query, clamp(args.Limit, 50, 100))
	case "trace.search":
		var args struct {
			Query string `json:"query"`
			Limit int    `json:"limit"`
		}
		_ = json.Unmarshal(input, &args)
		return p.traceSearch(ctx, args.Query, clamp(args.Limit, 8, 20))
	case "trace.get":
		var args struct {
			RunID string `json:"run_id"`
			Limit int    `json:"limit"`
		}
		_ = json.Unmarshal(input, &args)
		return p.traceGet(ctx, args.RunID, clamp(args.Limit, 20, 50))
	case "traffic.coverage":
		return p.coverage(ctx)
	case "source.search":
		var args struct {
			Query      string `json:"query"`
			SnapshotID string `json:"snapshot_id"`
			Limit      int    `json:"limit"`
		}
		_ = json.Unmarshal(input, &args)
		return p.sourceSearch(ctx, args.SnapshotID, args.Query, clamp(args.Limit, 10, 30))
	case "source.read":
		var args struct {
			Path       string `json:"path"`
			SnapshotID string `json:"snapshot_id"`
			StartLine  int    `json:"start_line"`
			EndLine    int    `json:"end_line"`
		}
		_ = json.Unmarshal(input, &args)
		return p.sourceRead(ctx, args.SnapshotID, args.Path, args.StartLine, args.EndLine)
	case "skill.kb_search":
		var args struct {
			Query string `json:"query"`
			Limit int    `json:"limit"`
		}
		_ = json.Unmarshal(input, &args)
		hits, err := skill.SearchKB(args.Query, clamp(args.Limit, 8, 20))
		if err != nil {
			return "", err
		}
		encoded, _ := json.Marshal(map[string]any{"count": len(hits), "hits": hits})
		return string(encoded), nil
	case "skill.kb_read":
		var args struct {
			Path      string `json:"path"`
			StartLine int    `json:"start_line"`
			EndLine   int    `json:"end_line"`
		}
		_ = json.Unmarshal(input, &args)
		res, err := skill.ReadKB(args.Path, args.StartLine, args.EndLine)
		if err != nil {
			return "", err
		}
		encoded, _ := json.Marshal(res)
		return string(encoded), nil
	case "skill.corpus_query":
		var args struct {
			Query string `json:"query"`
			Kind  string `json:"kind"`
			Limit int    `json:"limit"`
		}
		_ = json.Unmarshal(input, &args)
		hits, err := skill.QueryCorpus(args.Query, args.Kind, clamp(args.Limit, 8, 25))
		if err != nil {
			return "", err
		}
		encoded, _ := json.Marshal(map[string]any{"count": len(hits), "hits": hits})
		return string(encoded), nil
	default:
		return "", task.ErrInvalid
	}
}

func clamp(value, fallback, maximum int) int {
	if value <= 0 {
		value = fallback
	}
	if value > maximum {
		value = maximum
	}
	return value
}

func (p plannerTools) overview(ctx context.Context) (string, error) {
	var title, status, description string
	if err := p.Pool.QueryRow(ctx, `SELECT title,status,description FROM tasks WHERE id=$1 AND organization_id=$2 AND deleted_at IS NULL`, p.TaskID, p.OrgID).Scan(&title, &status, &description); err != nil {
		return "", err
	}
	goals := []map[string]any{}
	rows, err := p.Pool.Query(ctx, `SELECT id,text,state,priority FROM task_goals WHERE task_id=$1 ORDER BY priority DESC, created_at`, p.TaskID)
	if err != nil {
		return "", err
	}
	for rows.Next() {
		var id, text, state string
		var priority int
		if err := rows.Scan(&id, &text, &state, &priority); err != nil {
			rows.Close()
			return "", err
		}
		goals = append(goals, map[string]any{"id": id, "text": text, "state": state, "priority": priority})
	}
	rows.Close()
	counts := map[string]int{}
	for key, query := range map[string]string{
		"facts":          `SELECT count(*) FROM exploration_nodes WHERE task_id=$1 AND kind='fact'`,
		"negative_facts": `SELECT count(*) FROM exploration_nodes WHERE task_id=$1 AND kind='fact' AND polarity='negative'`,
		"findings":       `SELECT count(*) FROM findings WHERE task_id=$1`,
		"assets":         `SELECT count(*) FROM assets WHERE source_task_id=$1`,
		"traffic":        `SELECT count(*) FROM traffic WHERE task_id=$1`,
		"open_intents":   `SELECT count(*) FROM task_intents WHERE task_id=$1 AND status IN ('open','running','paused')`,
	} {
		var value int
		if err := p.Pool.QueryRow(ctx, query, p.TaskID).Scan(&value); err != nil {
			return "", err
		}
		counts[key] = value
	}
	encoded, _ := json.Marshal(map[string]any{"task": map[string]any{"title": title, "status": status, "description": description}, "goals": goals, "counts": counts})
	return string(encoded), nil
}

func (p plannerTools) facts(ctx context.Context, query string, limit int) (string, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,summary,state,coalesce(run_id::text,''),detail,confidence,polarity,created_at FROM exploration_nodes WHERE task_id=$1 AND kind='fact' AND ($2='' OR summary ILIKE '%'||$2||'%') ORDER BY created_at DESC LIMIT $3`, p.TaskID, strings.TrimSpace(query), limit)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, summary, state, runID, detail, polarity string
		var confidence float64
		var created any
		if err := rows.Scan(&id, &summary, &state, &runID, &detail, &confidence, &polarity, &created); err != nil {
			return "", err
		}
		if len(detail) > 240 {
			detail = detail[:240]
		}
		items = append(items, map[string]any{"id": id, "summary": summary, "state": state, "run_id": runID, "detail": detail, "confidence": confidence, "polarity": polarity})
	}
	encoded, _ := json.Marshal(items)
	return string(encoded), rows.Err()
}

func (p plannerTools) factDetail(ctx context.Context, id string) (string, error) {
	var summary, state, runID, toolCallID, detail, polarity string
	var confidence float64
	if err := p.Pool.QueryRow(ctx, `SELECT summary,state,coalesce(run_id::text,''),coalesce(tool_call_id::text,''),detail,confidence,polarity FROM exploration_nodes WHERE id=$1 AND task_id=$2 AND kind='fact'`, id, p.TaskID).Scan(&summary, &state, &runID, &toolCallID, &detail, &confidence, &polarity); err != nil {
		if err == pgx.ErrNoRows {
			return "", task.ErrNotFound
		}
		return "", err
	}
	var artifacts, traffic int
	if toolCallID != "" {
		_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM evidence_artifacts WHERE tool_call_id=$1 AND task_id=$2`, toolCallID, p.TaskID).Scan(&artifacts)
		_ = p.Pool.QueryRow(ctx, `SELECT count(*) FROM traffic WHERE tool_call_id=$1 AND task_id=$2`, toolCallID, p.TaskID).Scan(&traffic)
	}
	encoded, _ := json.Marshal(map[string]any{"id": id, "summary": summary, "state": state, "run_id": runID, "tool_call_id": toolCallID, "detail": detail, "confidence": confidence, "polarity": polarity, "artifacts": artifacts, "traffic": traffic})
	return string(encoded), nil
}

func (p plannerTools) digestExpand(ctx context.Context, digestID string) (string, error) {
	var exists bool
	if err := p.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM exploration_nodes WHERE id=$1 AND task_id=$2 AND kind='digest')`, digestID, p.TaskID).Scan(&exists); err != nil {
		return "", err
	}
	if !exists {
		return "", task.ErrNotFound
	}
	rows, err := p.Pool.Query(ctx, `SELECT n.id,n.summary,n.detail,n.confidence,n.polarity FROM exploration_edges e JOIN exploration_nodes n ON n.id=e.to_node_id WHERE e.task_id=$1 AND e.from_node_id=$2 AND e.kind='covers' ORDER BY n.created_at LIMIT 50`, p.TaskID, digestID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, summary, detail, polarity string
		var confidence float64
		if err := rows.Scan(&id, &summary, &detail, &confidence, &polarity); err != nil {
			return "", err
		}
		if len(detail) > 240 {
			detail = detail[:240]
		}
		items = append(items, map[string]any{"id": id, "summary": summary, "detail": detail, "confidence": confidence, "polarity": polarity})
	}
	encoded, _ := json.Marshal(items)
	return string(encoded), rows.Err()
}

func (p plannerTools) findings(ctx context.Context, limit int) (string, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,title,severity,status,location FROM findings WHERE task_id=$1 ORDER BY created_at DESC LIMIT $2`, p.TaskID, limit)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, title, severity, status, location string
		if err := rows.Scan(&id, &title, &severity, &status, &location); err != nil {
			return "", err
		}
		items = append(items, map[string]any{"id": id, "title": title, "severity": severity, "status": status, "location": location})
	}
	encoded, _ := json.Marshal(items)
	return string(encoded), rows.Err()
}

func (p plannerTools) assets(ctx context.Context, kind, query string, limit int) (string, error) {
	rows, err := p.Pool.Query(ctx, `SELECT id,kind,display_value,confidence FROM assets WHERE source_task_id=$1 AND ($2='' OR kind=$2) AND ($3='' OR display_value ILIKE '%'||$3||'%') ORDER BY last_seen_at DESC LIMIT $4`, p.TaskID, strings.TrimSpace(kind), strings.TrimSpace(query), limit)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, assetKind, value string
		var confidence float32
		if err := rows.Scan(&id, &assetKind, &value, &confidence); err != nil {
			return "", err
		}
		items = append(items, map[string]any{"id": id, "kind": assetKind, "value": value, "confidence": confidence})
	}
	encoded, _ := json.Marshal(items)
	return string(encoded), rows.Err()
}

func (p plannerTools) assetNeighbors(ctx context.Context, id string) (string, error) {
	var value string
	var parent *string
	if err := p.Pool.QueryRow(ctx, `SELECT display_value,parent_id::text FROM assets WHERE id=$1 AND source_task_id=$2`, id, p.TaskID).Scan(&value, &parent); err != nil {
		if err == pgx.ErrNoRows {
			return "", task.ErrNotFound
		}
		return "", err
	}
	children := []map[string]any{}
	rows, err := p.Pool.Query(ctx, `SELECT id,kind,display_value FROM assets WHERE parent_id=$1 ORDER BY display_value LIMIT 50`, id)
	if err != nil {
		return "", err
	}
	for rows.Next() {
		var childID, kind, childValue string
		if err := rows.Scan(&childID, &kind, &childValue); err != nil {
			rows.Close()
			return "", err
		}
		children = append(children, map[string]any{"id": childID, "kind": kind, "value": childValue})
	}
	rows.Close()
	encoded, _ := json.Marshal(map[string]any{"id": id, "value": value, "parent_id": parent, "children": children})
	return string(encoded), nil
}

func (p plannerTools) untestedAssets(ctx context.Context, limit int) (string, error) {
	rows, err := p.Pool.Query(ctx, `SELECT a.id,a.kind,a.display_value FROM assets a WHERE a.source_task_id=$1 AND NOT EXISTS(SELECT 1 FROM finding_assets fa WHERE fa.asset_id=a.id) ORDER BY a.last_seen_at DESC LIMIT $2`, p.TaskID, limit)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, kind, value string
		if err := rows.Scan(&id, &kind, &value); err != nil {
			return "", err
		}
		items = append(items, map[string]any{"id": id, "kind": kind, "value": value})
	}
	encoded, _ := json.Marshal(items)
	return string(encoded), rows.Err()
}

// allowedHostPatterns lists the hosts this task may touch, as ILIKE patterns.
// It is used to let a new task reuse assets an earlier task already discovered on
// the same target: re-fingerprinting a host on every task is pure waste, and the
// scope is what makes the reuse safe — an asset outside it never matches.
func (p plannerTools) allowedHostPatterns(ctx context.Context) ([]string, error) {
	rows, err := p.Pool.Query(ctx, `SELECT kind,COALESCE(normalized_value,value) FROM task_scopes WHERE task_id=$1 AND effect='allow'`, p.TaskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	patterns := []string{}
	for rows.Next() {
		var kind, value string
		if err := rows.Scan(&kind, &value); err != nil {
			return nil, err
		}
		host := ""
		switch kind {
		case "domain":
			host = strings.TrimPrefix(value, "*.")
		case "ip":
			host = value
		case "service":
			if parsed, _, err := net.SplitHostPort(value); err == nil {
				host = parsed
			}
		case "url_prefix":
			if parsed, err := url.Parse(value); err == nil {
				host = parsed.Hostname()
			}
		}
		if host != "" {
			patterns = append(patterns, "%"+host+"%")
		}
	}
	return patterns, rows.Err()
}

// queryAssets runs the filter language against this task's assets plus the assets
// other tasks in the same organization already found inside this task's allowed
// scope. A parse error is returned to the model verbatim: it names the offset and
// the allowed fields, which is usually enough for the next round to correct itself.
func (p plannerTools) queryAssets(ctx context.Context, filter string, limit int) (string, error) {
	parsed, err := assetquery.Parse(filter)
	if err != nil {
		return "", err
	}
	patterns, err := p.allowedHostPatterns(ctx)
	if err != nil {
		return "", err
	}
	where, filterArgs := parsed.WhereFrom("a", 4)
	args := []any{p.TaskID, p.OrgID, patterns}
	args = append(args, filterArgs...)
	args = append(args, limit)
	scopeClause := "a.source_task_id=$1"
	if len(patterns) > 0 {
		scopeClause = "(a.source_task_id=$1 OR a.display_value ILIKE ANY($3::text[]))"
	}
	statement := `SELECT a.id,a.kind,a.display_value,a.confidence,(a.source_task_id IS DISTINCT FROM $1::uuid),
COALESCE(a.attributes_json->'enrichment'->>'title',''),
COALESCE(a.attributes_json->'enrichment'->>'server',''),
COALESCE(a.attributes_json->'enrichment'->>'http_status',''),
COALESCE(a.attributes_json->'enrichment'->'tech','[]'::jsonb)::text
FROM assets a WHERE a.organization_id=$2 AND ` + scopeClause + ` AND ` + where + ` ORDER BY a.last_seen_at DESC LIMIT $` + strconv.Itoa(len(args))
	rows, err := p.Pool.Query(ctx, statement, args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, kind, value, title, server, status, techJSON string
		var confidence float32
		var inherited bool
		if err := rows.Scan(&id, &kind, &value, &confidence, &inherited, &title, &server, &status, &techJSON); err != nil {
			return "", err
		}
		item := map[string]any{"id": id, "kind": kind, "value": value, "confidence": confidence}
		if inherited {
			// The planner should know it did not have to discover this one.
			item["from_earlier_task"] = true
		}
		if title != "" {
			item["title"] = title
		}
		if server != "" {
			item["server"] = server
		}
		if status != "" {
			item["status"] = status
		}
		var tech []string
		if json.Unmarshal([]byte(techJSON), &tech) == nil && len(tech) > 0 {
			item["tech"] = tech
		}
		items = append(items, item)
	}
	encoded, _ := json.Marshal(items)
	return string(encoded), rows.Err()
}

func (p plannerTools) traceSearch(ctx context.Context, query string, limit int) (string, error) {
	rows, err := p.Pool.Query(ctx, `SELECT m.run_id,m.ordinal,m.role,left(m.content,1200) FROM agent_messages m JOIN agent_runs r ON r.id=m.run_id WHERE r.task_id=$1 AND m.content ILIKE '%'||$2||'%' ORDER BY m.created_at DESC LIMIT $3`, p.TaskID, strings.TrimSpace(query), limit)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var runID, role, content string
		var ordinal int
		if err := rows.Scan(&runID, &ordinal, &role, &content); err != nil {
			return "", err
		}
		items = append(items, map[string]any{"run_id": runID, "ordinal": ordinal, "role": role, "content": content})
	}
	encoded, _ := json.Marshal(items)
	return string(encoded), rows.Err()
}

func (p plannerTools) traceGet(ctx context.Context, runID string, limit int) (string, error) {
	var role string
	if err := p.Pool.QueryRow(ctx, `SELECT role FROM agent_runs WHERE id=$1 AND task_id=$2`, runID, p.TaskID).Scan(&role); err != nil {
		if err == pgx.ErrNoRows {
			return "", task.ErrNotFound
		}
		return "", err
	}
	rows, err := p.Pool.Query(ctx, `SELECT ordinal,role,left(content,2000) FROM agent_messages WHERE run_id=$1 ORDER BY ordinal LIMIT $2`, runID, limit)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var ordinal int
		var messageRole, content string
		if err := rows.Scan(&ordinal, &messageRole, &content); err != nil {
			return "", err
		}
		items = append(items, map[string]any{"ordinal": ordinal, "role": messageRole, "content": content})
	}
	encoded, _ := json.Marshal(map[string]any{"run_id": runID, "role": role, "messages": items})
	return string(encoded), rows.Err()
}

func (p plannerTools) coverage(ctx context.Context) (string, error) {
	rows, err := p.Pool.Query(ctx, `SELECT host,path,method,status_code,count(*) FROM traffic WHERE task_id=$1 GROUP BY host,path,method,status_code ORDER BY count(*) DESC LIMIT 50`, p.TaskID)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var host, path, method string
		var status, count int
		if err := rows.Scan(&host, &path, &method, &status, &count); err != nil {
			return "", err
		}
		items = append(items, map[string]any{"host": host, "path": path, "method": method, "status_code": status, "requests": count})
	}
	encoded, _ := json.Marshal(map[string]any{"observed": len(items), "items": items})
	return string(encoded), rows.Err()
}
