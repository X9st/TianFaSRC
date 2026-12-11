package agent

import (
	"context"
	"testing"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

// Advisory roles (counter review, business scenarios) start detached and can be
// mid-run when the deadline hits. They must not hold a settled task open: the
// first real run stalled exactly here, with the task sitting in settling because
// a counter_planner run was still marked running.
func TestSettledTaskFinalizesWhileAdvisoryRunIsRunning(t *testing.T) {
	s, orgID, taskID, intentID := schedulerFixture(t)
	ctx := context.Background()
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE tasks SET status='running',settling_at=now()-interval '3 minutes' WHERE id=$1 AND organization_id=$2`, taskID, orgID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE task_intents SET status='stopped' WHERE id=$1`, intentID); err != nil {
		t.Fatal(err)
	}
	runID := identity.NewID()
	if _, err := s.Engine.Pool.Exec(ctx, `INSERT INTO agent_runs(id,organization_id,task_id,role,status,prompt_version,prompt_hash,session_key)
VALUES($1,$2,$3,'counter_planner','running',1,'x',$4)`, runID, orgID, taskID, "task/"+taskID+"/counter/"+runID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT status FROM tasks WHERE id=$1`, taskID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "timeout" {
		t.Fatalf("status=%s want timeout: an advisory run must not block settling", status)
	}
}

// A real worker run, on the other hand, does block finalization: its evidence is
// still being written.
func TestSettledTaskWaitsForRunningWorker(t *testing.T) {
	s, orgID, taskID, intentID := schedulerFixture(t)
	ctx := context.Background()
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE tasks SET status='running',settling_at=now()-interval '3 minutes' WHERE id=$1 AND organization_id=$2`, taskID, orgID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE task_intents SET status='stopped' WHERE id=$1`, intentID); err != nil {
		t.Fatal(err)
	}
	runID := identity.NewID()
	if _, err := s.Engine.Pool.Exec(ctx, `INSERT INTO agent_runs(id,organization_id,task_id,role,status,prompt_version,prompt_hash,session_key)
VALUES($1,$2,$3,'worker','running',1,'x',$4)`, runID, orgID, taskID, "task/"+taskID+"/worker/"+runID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	var status string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT status FROM tasks WHERE id=$1`, taskID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "running" {
		t.Fatalf("status=%s want running: a live worker must be allowed to write back", status)
	}
}

// Calibration inserts a direction directly instead of going through
// insertIntents, so it has to check settling itself — otherwise a deadline keeps
// growing the task it was supposed to stop.
func TestCalibrationSkipsSettlingTask(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	ctx := context.Background()
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE tasks SET settling_at=now() WHERE id=$1`, taskID); err != nil {
		t.Fatal(err)
	}
	var before int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM task_intents WHERE task_id=$1`, taskID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	detail, err := (task.Store{Pool: s.Engine.Pool}).Get(ctx, orgID, taskID)
	if err != nil {
		t.Fatal(err)
	}
	s.Engine.runCalibration(ctx, orgID, detail.Task.CreatedBy, taskID, detail)
	var after int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM task_intents WHERE task_id=$1`, taskID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("calibration added %d directions to a settling task", after-before)
	}
}
