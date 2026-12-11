package agent_test

import (
	"context"
	"os"
	"testing"

	"github.com/X9st/TianFaSRC/internal/agent"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestPreviousProgressE2E(t *testing.T) {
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
	taskID, intentID, goalID := identity.NewID(), identity.NewID(), identity.NewID()
	priorID, currentID := identity.NewID(), identity.NewID()
	if _, err := pool.Exec(ctx, `INSERT INTO tasks(id,organization_id,title,status,policy_mode,worker_limit,scope_version,created_by) VALUES($1,$2,'resume-e2e','running','autonomous',3,1,$3)`, taskID, orgID, actorID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO task_goals(id,task_id,text,priority) VALUES($1,$2,'resume',5)`, goalID, taskID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO exploration_nodes(id,task_id,kind,state,summary) VALUES($1,$2,'intent','exhausted','resume')`, intentID, taskID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO task_intents(id,task_id,goal_id,objective,success_criteria,dedup_key) VALUES($1,$2,$3,'resume','done','resume-e2e')`, intentID, taskID, goalID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO agent_runs(id,organization_id,task_id,intent_id,role,status,prompt_version,prompt_hash,session_key,completed_at) VALUES($1,$2,$3,$4,'worker','exhausted',1,'x','resume-prior',now())`, priorID, orgID, taskID, intentID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO agent_runs(id,organization_id,task_id,intent_id,role,status,prompt_version,prompt_hash,session_key) VALUES($1,$2,$3,$4,'worker','running',1,'x','resume-current')`, currentID, orgID, taskID, intentID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO agent_messages(id,run_id,ordinal,role,trust_level,content) VALUES($1,$2,0,'assistant','trusted',$3)`, identity.NewID(), priorID, `{"summary":"已枚举 /rest/products，下一步测 /rest/basket"}`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if _, err := pool.Exec(ctx, `INSERT INTO exploration_nodes(id,task_id,kind,state,summary,detail,confidence,polarity,source_intent_id,run_id) VALUES($1,$2,'fact','confirmed',$3,'d',0.7,'observed',$4,$5)`, identity.NewID(), taskID, "fact", intentID, priorID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO intent_leads(id,organization_id,task_id,from_intent_id,title,why,suggested_intent,priority) VALUES($1,$2,$3,$4,'lead','why','next',5)`, identity.NewID(), orgID, taskID, intentID); err != nil {
		t.Fatal(err)
	}
	s := agent.Scheduler{Engine: agent.Engine{Pool: pool}}
	progress := s.PreviousProgressForTest(ctx, agent.Claim{OrganizationID: orgID, TaskID: taskID, IntentID: intentID, RunID: currentID})
	if progress == nil {
		t.Fatal("no progress loaded")
	}
	if progress["run_id"] != priorID {
		t.Fatalf("prior run=%v", progress["run_id"])
	}
	if _, ok := progress["conclusion"]; !ok {
		t.Fatal("conclusion missing")
	}
	if facts, ok := progress["facts"].([]map[string]any); !ok || len(facts) != 3 {
		t.Fatalf("facts=%v", progress["facts"])
	}
	if leads, ok := progress["open_leads"].([]map[string]any); !ok || len(leads) != 1 {
		t.Fatalf("leads=%v", progress["open_leads"])
	}
}
