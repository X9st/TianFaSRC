package agent

import (
	"context"
	"encoding/json"
	"testing"
)

// A planner adjustment may extend the clock but never shorten a run below the
// server policy: 300-second adjustments used to cut live runs after 5 minutes.
func TestBudgetAdjustmentCannotShortenBelowFloor(t *testing.T) {
	s, _, _, _ := schedulerFixture(t)
	ctx := context.Background()
	claim, ok, err := s.ClaimWorker(ctx)
	if err != nil || !ok {
		t.Fatalf("claim=%v err=%v", ok, err)
	}
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE worker_run_budgets SET max_seconds=1800,model_rounds_used=1 WHERE run_id=$1`, claim.RunID); err != nil {
		t.Fatal(err)
	}
	adjust := func(seconds int) {
		plan, _ := json.Marshal(map[string]any{"budget_adjustments": []map[string]any{{"intent_id": claim.IntentID, "worker_budget": map[string]any{"seconds": seconds, "reason": "test"}}}})
		if _, err := s.Engine.insertIntents(ctx, claim.OrganizationID, claim.TaskID, string(plan), 10); err != nil {
			t.Fatal(err)
		}
	}
	adjust(300)
	var seconds int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT max_seconds FROM worker_run_budgets WHERE run_id=$1`, claim.RunID).Scan(&seconds); err != nil {
		t.Fatal(err)
	}
	if seconds != 1800 {
		t.Fatalf("seconds=%d, adjustment shortened a live run below the floor", seconds)
	}
}
