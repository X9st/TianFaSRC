package tool_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/X9st/TianFaSRC/internal/browsermcp"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/tool"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestBrowserMCPE2E drives the real tool path without a model: it starts a
// sidecar for a seeded run, navigates through the egress proxy and asserts that
// the request lands in traffic under that run.
func TestBrowserMCPE2E(t *testing.T) {
	if os.Getenv("TIANFA_BROWSER_MCP_E2E") == "" {
		t.Skip("set TIANFA_BROWSER_MCP_E2E=1 (needs docker socket and the browser image)")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("TIANFA_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var orgID, actorID string
	if err := pool.QueryRow(ctx, `SELECT organization_id,id FROM users WHERE role='admin' LIMIT 1`).Scan(&orgID, &actorID); err != nil {
		t.Fatal(err)
	}
	taskID, intentID := identity.NewID(), identity.NewID()
	goalID := identity.NewID()
	if _, err := pool.Exec(ctx, `INSERT INTO tasks(id,organization_id,title,status,policy_mode,worker_limit,scope_version,created_by) VALUES($1,$2,$3,'running','autonomous',3,1,$4)`, taskID, orgID, "browser-mcp-e2e", actorID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO task_scopes(id,task_id,scope_version,effect,kind,value,normalized_value,path_prefix,created_by) VALUES($1,$2,1,'allow','domain','lab-juice','lab-juice','',$3)`, identity.NewID(), taskID, actorID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO task_goals(id,task_id,text,priority) VALUES($1,$2,'browser e2e',5)`, goalID, taskID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO exploration_nodes(id,task_id,kind,state,summary) VALUES($1,$2,'intent','open','browser e2e')`, intentID, taskID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO task_intents(id,task_id,goal_id,objective,success_criteria,dedup_key) VALUES($1,$2,$3,'browser e2e','renders','browser-e2e')`, intentID, taskID, goalID); err != nil {
		t.Fatal(err)
	}
	runID := identity.NewID()
	if _, err := pool.Exec(ctx, `INSERT INTO agent_runs(id,organization_id,task_id,intent_id,role,status,prompt_version,prompt_hash,session_key) VALUES($1,$2,$3,$4,'worker','running',1,'e2e','browser-e2e')`, runID, orgID, taskID, intentID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE task_intents SET status='running' WHERE id=$1`, intentID); err != nil {
		t.Fatal(err)
	}
	// Without a lease the scheduler's reconciler marks the run interrupted
	// within a second, which invalidates the proxy token.
	if _, err := pool.Exec(ctx, `INSERT INTO worker_leases(intent_id,task_id,run_id,owner_id,fence,attempt,expires_at) VALUES($1,$2,$3,$4,1,1,now()+interval '5 minutes')`, intentID, taskID, runID, actorID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO worker_run_budgets(run_id,organization_id,task_id,intent_id,max_model_rounds,max_tool_calls,max_tokens,max_seconds,reason) SELECT $1,$2,$3,$4,budget_model_rounds,budget_tool_calls,budget_tokens,budget_seconds,'e2e' FROM task_intents WHERE id=$4`, runID, orgID, taskID, intentID); err != nil {
		t.Fatal(err)
	}
	d := tool.Dispatcher{Pool: pool, DataDir: t.TempDir(), Browser: &browsermcp.Manager{
		Pool: pool, Image: "tianfa-browser-mcp:latest", Network: "tianfa-egress",
		EgressURL: "http://172.30.0.2:8081", DataDir: t.TempDir(), TTL: 5 * time.Minute,
	}}
	defer d.Browser.CloseRun(ctx, runID)
	if _, err := d.Browser.Ensure(ctx, orgID, runID); err != nil {
		t.Fatalf("ensure: %v", err)
	}
	payload, _ := json.Marshal(map[string]string{"url": "http://lab-juice:3000/"})
	output, err := d.Browser.Call(ctx, runID, "browser.navigate", payload)
	if err != nil {
		t.Fatalf("navigate: %v", err)
	}
	text := string(output)
	if len(text) > 500 {
		text = text[:500]
	}
	t.Logf("navigate output: %s", text)
	if !strings.Contains(string(output), "Juice Shop") {
		t.Fatalf("page did not render Juice Shop")
	}
	shot, err := d.Browser.Call(ctx, runID, "browser.screenshot", json.RawMessage(`{}`))
	if err != nil {
		t.Fatalf("screenshot: %v", err)
	}
	var shotResult struct {
		Artifacts []string `json:"artifacts"`
	}
	if err := json.Unmarshal(shot, &shotResult); err != nil || len(shotResult.Artifacts) == 0 {
		t.Fatalf("screenshot artifact missing: %s", string(shot)[:200])
	}
	path := strings.Split(shotResult.Artifacts[0], "#")[0]
	if info, err := os.Stat(path); err != nil || info.Size() == 0 {
		t.Fatalf("artifact not written: %v", err)
	}
	var rows int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM traffic WHERE run_id=$1`, runID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows == 0 {
		t.Fatal("no traffic recorded for the browser run")
	}
	t.Logf("browser navigate ok: traffic=%d", rows)
}
