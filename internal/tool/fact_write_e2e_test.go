package tool_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/tool"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TestFactWriteE2E records a negative fact with evidence and checks the row.
func TestFactWriteE2E(t *testing.T) {
	if os.Getenv("TIANFA_BROWSER_MCP_E2E") == "" {
		t.Skip("set TIANFA_BROWSER_MCP_E2E=1 (needs the app database)")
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
	taskID, intentID, runID, callID, goalID := identity.NewID(), identity.NewID(), identity.NewID(), identity.NewID(), identity.NewID()
	if _, err := pool.Exec(ctx, `INSERT INTO tasks(id,organization_id,title,status,policy_mode,worker_limit,scope_version,created_by) VALUES($1,$2,'fact-write-e2e','running','autonomous',3,1,$3)`, taskID, orgID, actorID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO task_goals(id,task_id,text,priority) VALUES($1,$2,'fact',5)`, goalID, taskID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO exploration_nodes(id,task_id,kind,state,summary) VALUES($1,$2,'intent','open','fact')`, intentID, taskID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO task_intents(id,task_id,goal_id,objective,success_criteria,dedup_key) VALUES($1,$2,$3,'fact','evidence','fact-e2e')`, intentID, taskID, goalID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO agent_runs(id,organization_id,task_id,intent_id,role,status,prompt_version,prompt_hash,session_key) VALUES($1,$2,$3,$4,'worker','running',1,'e2e','fact-e2e')`, runID, orgID, taskID, intentID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE task_intents SET status='running' WHERE id=$1`, intentID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO worker_leases(intent_id,task_id,run_id,owner_id,fence,attempt,expires_at) VALUES($1,$2,$3,$4,1,1,now()+interval '5 minutes')`, intentID, taskID, runID, actorID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO worker_run_budgets(run_id,organization_id,task_id,intent_id,max_model_rounds,max_tool_calls,max_tokens,max_seconds,reason) SELECT $1,$2,$3,$4,budget_model_rounds,budget_tool_calls,budget_tokens,budget_seconds,'e2e' FROM task_intents WHERE id=$4`, runID, orgID, taskID, intentID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO tool_calls(id,organization_id,task_id,intent_id,run_id,agent_key,name,input,idempotency_key,scope_version,status) VALUES($1,$2,$3,$4,$5,'worker','http.read','{}',$6,1,'succeeded')`, callID, orgID, taskID, intentID, runID, "fact-e2e-"+callID); err != nil {
		t.Fatal(err)
	}
	d := tool.Dispatcher{Pool: pool}
	input, _ := json.Marshal(map[string]any{
		"summary":      "该路径不存在",
		"detail":       "负对照返回 404",
		"confidence":   0.9,
		"polarity":     "negative",
		"evidence_ids": []string{callID},
	})
	if _, err := d.Execute(ctx, tool.Call{OrganizationID: orgID, TaskID: taskID, IntentID: intentID, RunID: runID, ActorID: actorID, Name: "fact.write", Input: input, IdempotencyKey: "fact-e2e-" + runID}); err != nil {
		t.Fatalf("write fact: %v", err)
	}
	var polarity, detail string
	var confidence float64
	if err := pool.QueryRow(ctx, `SELECT polarity,detail,confidence FROM exploration_nodes WHERE task_id=$1 AND kind='fact' ORDER BY created_at DESC LIMIT 1`, taskID).Scan(&polarity, &detail, &confidence); err != nil {
		t.Fatal(err)
	}
	if polarity != "negative" || detail == "" || confidence < 0.89 || confidence > 0.91 {
		t.Fatalf("polarity=%s detail=%q confidence=%v", polarity, detail, confidence)
	}
	// A fact without evidence must be rejected before any row is written.
	bad, _ := json.Marshal(map[string]any{"summary": "无证据"})
	if _, err := d.Execute(ctx, tool.Call{OrganizationID: orgID, TaskID: taskID, IntentID: intentID, RunID: runID, ActorID: actorID, Name: "fact.write", Input: bad, IdempotencyKey: "fact-e2e-bad-" + runID}); err == nil {
		t.Fatal("fact without evidence accepted")
	}
}
