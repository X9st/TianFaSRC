package agent

import (
	"context"
	"errors"
	"testing"

	"github.com/X9st/TianFaSRC/internal/identity"
)

func TestBackoffSecondsCaps(t *testing.T) {
	cases := []struct {
		round, base, max, want int
	}{
		{1, 10, 300, 10},
		{2, 10, 300, 20},
		{3, 10, 300, 40},
		{6, 10, 300, 300},
		{1, 60, 1800, 60},
		{6, 60, 1800, 1800},
	}
	for _, item := range cases {
		if got := backoffSeconds(item.round, item.base, item.max); got != item.want {
			t.Fatalf("backoff(%d,%d,%d)=%d want %d", item.round, item.base, item.max, got, item.want)
		}
	}
}

func TestPlannerAutoPausesAfterConsecutiveFailures(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	ctx := context.Background()
	if _, err := s.Engine.Pool.Exec(ctx, `INSERT INTO planner_wakes(task_id,due_at,reason) VALUES($1,now(),'test') ON CONFLICT(task_id) DO UPDATE SET pending=true,due_at=now()`, taskID); err != nil {
		t.Fatal(err)
	}
	claim, ok, err := s.ClaimPlanner(ctx)
	if err != nil || !ok {
		t.Fatalf("claim=%v err=%v", ok, err)
	}
	for i := 0; i < maxPlannerFailures; i++ {
		if err := s.FinishPlanner(ctx, claim, errors.New("provider exploded")); err != nil {
			t.Fatalf("finish %d: %v", i+1, err)
		}
	}
	var status string
	var failures int
	var pending bool
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT t.status,w.consecutive_failures,w.pending FROM tasks t JOIN planner_wakes w ON w.task_id=t.id WHERE t.id=$1 AND t.organization_id=$2`, taskID, orgID).Scan(&status, &failures, &pending); err != nil {
		t.Fatal(err)
	}
	if status != "paused" || failures != maxPlannerFailures || pending {
		t.Fatalf("status=%s failures=%d pending=%v", status, failures, pending)
	}
}

func TestPlannerAutoPausesAfterIdleRounds(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	ctx := context.Background()
	if _, err := s.Engine.Pool.Exec(ctx, `INSERT INTO planner_wakes(task_id,due_at,reason) VALUES($1,now(),'test') ON CONFLICT(task_id) DO UPDATE SET pending=true,due_at=now()`, taskID); err != nil {
		t.Fatal(err)
	}
	claim, ok, err := s.ClaimPlanner(ctx)
	if err != nil || !ok {
		t.Fatalf("claim=%v err=%v", ok, err)
	}
	for i := 0; i < maxPlannerIdleRounds; i++ {
		if err := s.FinishPlanner(ctx, claim, nil); err != nil {
			t.Fatalf("finish %d: %v", i+1, err)
		}
	}
	var status string
	var idle int
	var pending bool
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT t.status,w.idle_rounds,w.pending FROM tasks t JOIN planner_wakes w ON w.task_id=t.id WHERE t.id=$1 AND t.organization_id=$2`, taskID, orgID).Scan(&status, &idle, &pending); err != nil {
		t.Fatal(err)
	}
	if status != "paused" || idle != maxPlannerIdleRounds || pending {
		t.Fatalf("status=%s idle=%d pending=%v", status, idle, pending)
	}
}

func TestPlannerKeepsWakeScheduledDuringRun(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	ctx := context.Background()
	if _, err := s.Engine.Pool.Exec(ctx, `INSERT INTO planner_wakes(task_id,due_at,reason) VALUES($1,now(),'test') ON CONFLICT(task_id) DO UPDATE SET pending=true,due_at=now()`, taskID); err != nil {
		t.Fatal(err)
	}
	claim, ok, err := s.ClaimPlanner(ctx)
	if err != nil || !ok {
		t.Fatalf("claim=%v err=%v", ok, err)
	}
	// Simulate a worker finishing inside the planner window: a progress event
	// is written and the outbox consumption schedules a new wake.
	if _, err := s.Engine.Pool.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload) VALUES($1,$2,$3,'fact.created','{}')`, identity.NewID(), orgID, taskID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE planner_wakes SET pending=true,reason='fact.created' WHERE task_id=$1`, taskID); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishPlanner(ctx, claim, nil); err != nil {
		t.Fatal(err)
	}
	var pending bool
	var idle int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT pending,idle_rounds FROM planner_wakes WHERE task_id=$1`, taskID).Scan(&pending, &idle); err != nil {
		t.Fatal(err)
	}
	if !pending || idle != 0 {
		t.Fatalf("progress finished with pending=%v idle=%d; a wake scheduled during the run was lost", pending, idle)
	}
}

// The deadline no longer pauses the task: pausing left it half-finished with no
// terminal verdict. It enters settling, closes directions that never started,
// and lets the last planning round judge the goals.
func TestReconcileEntersSettlingAtDeadline(t *testing.T) {
	s, orgID, taskID, intentID := schedulerFixture(t)
	ctx := context.Background()
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE tasks SET status='running',deadline_at=now()-interval '1 minute' WHERE id=$1 AND organization_id=$2`, taskID, orgID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	var status string
	var settling bool
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT status,(settling_at IS NOT NULL) FROM tasks WHERE id=$1`, taskID).Scan(&status, &settling); err != nil {
		t.Fatal(err)
	}
	if status != "running" || !settling {
		t.Fatalf("deadline task status=%s settling=%v want running/true", status, settling)
	}
	// The direction never started, so it is closed instead of being left open and
	// blocking the task forever.
	var intentStatus, terminal string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT status,terminal_reason FROM task_intents WHERE id=$1`, intentID).Scan(&intentStatus, &terminal); err != nil {
		t.Fatal(err)
	}
	if intentStatus != "stopped" || terminal != TerminalTimeout {
		t.Fatalf("intent status=%s terminal=%s want stopped/timeout", intentStatus, terminal)
	}
	var events int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM domain_events WHERE task_id=$1 AND event_type='task.settling'`, taskID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("settling events=%d want 1", events)
	}
	// A last planning round is queued so the goals get one final judgement.
	var reason string
	var pending bool
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT reason,pending FROM planner_wakes WHERE task_id=$1`, taskID).Scan(&reason, &pending); err != nil {
		t.Fatal(err)
	}
	if reason != "task.deadline" || !pending {
		t.Fatalf("wake reason=%s pending=%v want task.deadline/true", reason, pending)
	}
}

// Once the tail has drained the task lands on a terminal status instead of
// sitting in paused waiting for a human.
func TestReconcileFinalizesSettledTaskAsTimeout(t *testing.T) {
	s, orgID, taskID, intentID := schedulerFixture(t)
	ctx := context.Background()
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE tasks SET status='running',settling_at=now()-interval '3 minutes' WHERE id=$1 AND organization_id=$2`, taskID, orgID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE task_intents SET status='stopped' WHERE id=$1`, intentID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE planner_wakes SET pending=false WHERE task_id=$1`, taskID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT status FROM tasks WHERE id=$1`, taskID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	// The fixture's goal is still open, so the honest verdict is timeout, not
	// completed.
	if status != "timeout" {
		t.Fatalf("settled task status=%s want timeout", status)
	}
	var events int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM domain_events WHERE task_id=$1 AND event_type='task.settled'`, taskID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("settled events=%d want 1", events)
	}
}

// A token threshold is an alert line, not a cap: crossing it must NOT pause the
// task or freeze exploration, because token spend is not knowable up front. The
// real ceilings are the deadline and max_intents.
func TestReconcileAlertsAtTokenThreshold(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	ctx := context.Background()
	s.TokenAlert = 1000
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE tasks SET status='running' WHERE id=$1 AND organization_id=$2`, taskID, orgID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE task_budgets SET input_tokens=900,output_tokens=200 WHERE task_id=$1`, taskID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	var status string
	var frozen, alerted bool
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT status,exploration_frozen,token_alerted FROM tasks WHERE id=$1`, taskID).Scan(&status, &frozen, &alerted); err != nil {
		t.Fatal(err)
	}
	if status != "running" || frozen {
		t.Fatalf("token alert must not pause or freeze: status=%s frozen=%v", status, frozen)
	}
	if !alerted {
		t.Fatal("token_alerted not set")
	}
	var events int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM domain_events WHERE task_id=$1 AND event_type='task.token_alert'`, taskID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("token alert events=%d want 1", events)
	}
	// The alert fires once: a second reconcile must not spam the event stream.
	if _, err := s.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM domain_events WHERE task_id=$1 AND event_type='task.token_alert'`, taskID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("token alert events=%d after second reconcile, want 1", events)
	}
}

func TestTaskFailAndRetry(t *testing.T) {
	s, orgID, taskID, intentID := schedulerFixture(t)
	ctx := context.Background()
	var actorID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT created_by FROM tasks WHERE id=$1`, taskID).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	if err := s.TaskCommand(ctx, orgID, actorID, taskID, "fail"); err != nil {
		t.Fatal(err)
	}
	var status, intentStatus string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT status FROM tasks WHERE id=$1`, taskID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT status FROM task_intents WHERE id=$1`, intentID).Scan(&intentStatus); err != nil {
		t.Fatal(err)
	}
	if status != "failed" || intentStatus != "stopped" {
		t.Fatalf("after fail: task=%s intent=%s", status, intentStatus)
	}
	if err := s.TaskCommand(ctx, orgID, actorID, taskID, "retry"); err != nil {
		t.Fatal(err)
	}
	var pending bool
	var failures, idle int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT t.status,i.status,w.pending,w.consecutive_failures,w.idle_rounds FROM tasks t JOIN task_intents i ON i.task_id=t.id JOIN planner_wakes w ON w.task_id=t.id WHERE t.id=$1 AND i.id=$2`, taskID, intentID).Scan(&status, &intentStatus, &pending, &failures, &idle); err != nil {
		t.Fatal(err)
	}
	if status != "queued" || intentStatus != "open" || !pending || failures != 0 || idle != 0 {
		t.Fatalf("after retry: task=%s intent=%s pending=%v failures=%d idle=%d", status, intentStatus, pending, failures, idle)
	}
}
