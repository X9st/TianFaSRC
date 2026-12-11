package agent

import (
	"context"
	"fmt"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

// ExtendInput is what an operator can add to a live task. Both fields are
// additive: an extension never shortens a deadline or lowers the direction cap.
type ExtendInput struct {
	Hours        int `json:"hours"`
	ExtraIntents int `json:"max_intents"`
}

// ExtendTask buys a running task more time and/or more directions.
//
// Before this, the only ways out of a deadline were "let it time out and retry"
// or "cancel and start over" — both throw away the graph the task has built.
// Real runs routinely need one more hour at hour 23, and the operator should not
// have to restart to get it.
func (s Scheduler) ExtendTask(ctx context.Context, orgID, actorID, taskID string, input ExtendInput) error {
	if input.Hours < 0 || input.Hours > 168 || input.ExtraIntents < 0 || input.ExtraIntents > 200 {
		return task.ErrInvalid
	}
	if input.Hours == 0 && input.ExtraIntents == 0 {
		return task.ErrInvalid
	}
	tx, err := s.Engine.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var status string
	var settling bool
	if err := tx.QueryRow(ctx, `SELECT status,(settling_at IS NOT NULL) FROM tasks WHERE id=$1 AND organization_id=$2 AND deleted_at IS NULL FOR UPDATE`, taskID, orgID).Scan(&status, &settling); err != nil {
		return task.ErrNotFound
	}
	// A paused task can still be extended so the operator can line up the
	// deadline before resuming; a terminal task cannot, that is what retry is for.
	if status != "running" && status != "paused" {
		return task.ErrConflict
	}
	// Extending the clock cancels a settle that has not finalized yet: the task
	// gets its time back and the planner resumes. Raising only the direction cap
	// during settling would not help, since settling blocks new directions.
	clearSettle := input.Hours > 0 && settling
	if _, err := tx.Exec(ctx, `UPDATE tasks SET
  deadline_at=greatest(COALESCE(deadline_at,now()),now())+$3::bigint*interval '1 hour',
  max_intents=least(max_intents+$4,500),
  settling_at=CASE WHEN $5 THEN NULL ELSE settling_at END,
  version=version+1,updated_at=now()
WHERE id=$1 AND organization_id=$2`, taskID, orgID, input.Hours, input.ExtraIntents, clearSettle); err != nil {
		return err
	}
	if clearSettle {
		if _, err := tx.Exec(ctx, `UPDATE task_intents SET status='open',stop_reason=NULL,updated_at=now()
WHERE task_id=$1 AND status='stopped' AND terminal_reason='timeout'`, taskID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO planner_wakes(task_id,due_at,reason) VALUES($1,now(),'task.extended')
ON CONFLICT(task_id) DO UPDATE SET pending=true,due_at=now(),reason='task.extended',owner_id=NULL,expires_at=NULL,updated_at=now()`, taskID); err != nil {
			return err
		}
	}
	if err := event(ctx, tx, orgID, taskID, "task.extended", map[string]any{
		"hours": input.Hours, "extra_intents": input.ExtraIntents, "resumed_from_settling": clearSettle,
	}); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id)
VALUES($1,$2,$3,'task.extended','task',$4)`, identity.NewID(), orgID, actorID, taskID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ExtendDescription is used by the API error message so the operator sees the
// accepted range instead of a bare 400.
func ExtendDescription() string {
	return fmt.Sprintf("hours 0-168, max_intents 0-200; at least one must be > 0")
}
