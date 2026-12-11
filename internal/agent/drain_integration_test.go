package agent

import (
	"context"
	"testing"

	"github.com/X9st/TianFaSRC/internal/identity"
)

// A deploy must not cost an attempt: the in-flight run is interrupted, its
// intent returns to open, and the retry counter stays where it was.
func TestDrainRequeuesRunningIntentWithoutAttempt(t *testing.T) {
	s, _, taskID, _ := schedulerFixture(t)
	defer draining.Store(false)
	ctx := context.Background()
	claim, ok, err := s.ClaimWorker(ctx)
	if err != nil || !ok {
		t.Fatalf("claim=%v err=%v", ok, err)
	}
	var attemptBefore int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT attempt FROM task_intents WHERE id=$1`, claim.IntentID).Scan(&attemptBefore); err != nil {
		t.Fatal(err)
	}
	interrupted, err := s.Drain(ctx, 0)
	if err != nil || interrupted != 1 {
		t.Fatalf("drained=%d err=%v", interrupted, err)
	}
	var status string
	var attemptAfter int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT status,attempt FROM task_intents WHERE id=$1`, claim.IntentID).Scan(&status, &attemptAfter); err != nil {
		t.Fatal(err)
	}
	if status != "open" {
		t.Fatalf("intent status=%s want open", status)
	}
	if attemptAfter != attemptBefore {
		t.Fatalf("attempt changed %d → %d; a deploy must not consume an attempt", attemptBefore, attemptAfter)
	}
	var runStatus, class string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT status,coalesce(error_class,'') FROM agent_runs WHERE id=$1`, claim.RunID).Scan(&runStatus, &class); err != nil {
		t.Fatal(err)
	}
	if runStatus != "interrupted" || class != "shutdown" {
		t.Fatalf("run=%s/%s want interrupted/shutdown", runStatus, class)
	}
	var events int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM domain_events WHERE task_id=$1 AND event_type='worker.drained'`, taskID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("worker.drained events=%d want 1", events)
	}
}

// A planner round must not stay "running" across a deploy: it is interrupted and
// its wake re-pended, otherwise the task looks stuck until the lease expires.
func TestDrainInterruptsPlannerRoundAndRependsWake(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	defer draining.Store(false)
	ctx := context.Background()
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE tasks SET status='running',version=version+1 WHERE id=$1 AND status='draft'`, taskID); err != nil {
		t.Fatal(err)
	}
	runID := identity.NewID()
	if _, err := s.Engine.Pool.Exec(ctx, `INSERT INTO agent_runs(id,organization_id,task_id,role,status,prompt_version,prompt_hash,session_key,started_at)
VALUES($1,$2,$3,'planner','running',1,'test','test',now())`, runID, orgID, taskID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Engine.Pool.Exec(ctx, `INSERT INTO planner_wakes(task_id,due_at,pending,owner_id,expires_at,reason) VALUES($1,now(),false,$2,now()+interval '30 seconds','test')
ON CONFLICT(task_id) DO UPDATE SET pending=false,owner_id=$2,expires_at=now()+interval '30 seconds'`, taskID, identity.NewID()); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Drain(ctx, 0); err != nil {
		t.Fatal(err)
	}
	var status, class string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT status,coalesce(error_class,'') FROM agent_runs WHERE id=$1`, runID).Scan(&status, &class); err != nil {
		t.Fatal(err)
	}
	if status != "interrupted" || class != "shutdown" {
		t.Fatalf("planner run status=%s class=%s", status, class)
	}
	var pending, due bool
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT pending,due_at<=now() FROM planner_wakes WHERE task_id=$1`, taskID).Scan(&pending, &due); err != nil {
		t.Fatal(err)
	}
	if !pending || !due {
		t.Fatalf("planner wake pending=%v due=%v", pending, due)
	}
	var runs int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM agent_runs WHERE task_id=$1 AND role='planner' AND status='running'`, taskID).Scan(&runs); err != nil {
		t.Fatal(err)
	}
	if runs != 0 {
		t.Fatalf("planner still running=%d", runs)
	}
}
