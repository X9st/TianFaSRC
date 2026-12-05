package agent

import (
	"context"
	"fmt"
	"testing"
)

// A Planner round often steers the intent it has just seen finish. The steer is
// advisory; rejecting the whole round threw away the valid new intents in the
// same response and left the task idling until the next wakeup.
func TestStaleSteerDoesNotDiscardThePlanningRound(t *testing.T) {
	s, orgID, taskID, intentID := schedulerFixture(t)
	ctx := context.Background()
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE task_intents SET status='done' WHERE id=$1`, intentID); err != nil {
		t.Fatal(err)
	}
	var goalID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT goal_id FROM task_intents WHERE id=$1`, intentID).Scan(&goalID); err != nil {
		t.Fatal(err)
	}
	plan := fmt.Sprintf(`{"steers":[{"intent_id":%q,"message":"复核已完成的方向"}],"intents":[{"goal_id":%q,"objective":"验证新的授权边界","success_criteria":"得到一条真实响应"}]}`, intentID, goalID)
	created, err := s.Engine.insertIntents(ctx, orgID, taskID, plan, 4)
	if err != nil {
		t.Fatalf("planning round rejected: %v", err)
	}
	if len(created) != 1 || created[0].Objective != "验证新的授权边界" {
		t.Fatalf("created=%+v", created)
	}
}

// A blocked intent suppressed every later plan of the same direction: the
// unique dedup_key row matched, the planner skipped the candidate, and nothing
// was left that a worker could claim. The direction has to be requeued instead.
func TestBlockedIntentIsRequeuedInsteadOfSuppressingTheDirection(t *testing.T) {
	s, orgID, taskID, intentID := schedulerFixture(t)
	ctx := context.Background()
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE task_intents SET status='blocked',blocking_reason='预算用尽',attempt=1 WHERE id=$1`, intentID); err != nil {
		t.Fatal(err)
	}
	var goalID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT goal_id FROM task_intents WHERE id=$1`, intentID).Scan(&goalID); err != nil {
		t.Fatal(err)
	}
	plan := fmt.Sprintf(`{"intents":[{"goal_id":%q,"objective":"验证首页","success_criteria":"受控响应","worker_budget":{"model_rounds":5,"tool_calls":8,"tokens":40000,"seconds":180,"reason":"重试需要更多预算"}}]}`, goalID)
	created, err := s.Engine.insertIntents(ctx, orgID, taskID, plan, 4)
	if err != nil {
		t.Fatal(err)
	}
	if len(created) != 0 {
		t.Fatalf("duplicate direction created: %+v", created)
	}
	var status string
	var tokens int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT status,budget_tokens FROM task_intents WHERE id=$1`, intentID).Scan(&status, &tokens); err != nil {
		t.Fatal(err)
	}
	if status != "open" {
		t.Fatalf("blocked intent was not requeued: %s", status)
	}
	if tokens != 40000 {
		t.Fatalf("requeued intent kept the old budget: %d", tokens)
	}
}

// After max_attempts a blocked direction must stay blocked; the planner has to
// choose a different direction rather than loop on the same one.
func TestExhaustedIntentStaysBlocked(t *testing.T) {
	s, orgID, taskID, intentID := schedulerFixture(t)
	ctx := context.Background()
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE task_intents SET status='blocked',blocking_reason='尝试次数用尽',attempt=max_attempts WHERE id=$1`, intentID); err != nil {
		t.Fatal(err)
	}
	var goalID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT goal_id FROM task_intents WHERE id=$1`, intentID).Scan(&goalID); err != nil {
		t.Fatal(err)
	}
	plan := fmt.Sprintf(`{"intents":[{"goal_id":%q,"objective":"验证首页","success_criteria":"受控响应"}]}`, goalID)
	if _, err := s.Engine.insertIntents(ctx, orgID, taskID, plan, 4); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT status FROM task_intents WHERE id=$1`, intentID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "blocked" {
		t.Fatalf("exhausted intent was reopened: %s", status)
	}
}

func TestPlannerMustResolveOpenLeads(t *testing.T) {
	s, orgID, taskID, intentID := schedulerFixture(t)
	ctx := context.Background()
	var leadID string
	if err := s.Engine.Pool.QueryRow(ctx, `INSERT INTO intent_leads(id,organization_id,task_id,from_intent_id,title,why,priority) VALUES(gen_random_uuid(),$1,$2,$3,'admin panel','worker saw /admin',8) RETURNING id`, orgID, taskID, intentID).Scan(&leadID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Engine.insertIntents(ctx, orgID, taskID, `{"planning_blocked":""}`, 4); err == nil {
		t.Fatal("planner round without lead decisions was accepted")
	}
	plan := fmt.Sprintf(`{"lead_decisions":[{"id":%q,"action":"declined","reason":"out of current scope"}]}`, leadID)
	if _, err := s.Engine.insertIntents(ctx, orgID, taskID, plan, 4); err != nil {
		t.Fatal(err)
	}
	var status, reason string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT status,declined_reason FROM intent_leads WHERE id=$1`, leadID).Scan(&status, &reason); err != nil {
		t.Fatal(err)
	}
	if status != "declined" || reason != "out of current scope" {
		t.Fatalf("status=%s reason=%s", status, reason)
	}
}
