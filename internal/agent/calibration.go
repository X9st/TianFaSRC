package agent

import (
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

// runCalibration queues a periodic re-check of conclusions the task has already
// given up on: negative facts and stopped/exhausted directions. Absence of a
// finding is only a conclusion if the identity, state and method were actually
// varied, so the review is scheduled on a fixed cadence rather than on demand.
func (e Engine) runCalibration(ctx context.Context, orgID, actorID, taskID string, detail task.Detail) {
	// Calibration inserts a direction directly (it does not go through
	// insertIntents), so it must check settling itself or a deadline would still
	// grow the task after it was supposed to stop.
	var settling bool
	if err := e.Pool.QueryRow(ctx, `SELECT settling_at IS NOT NULL FROM tasks WHERE id=$1`, taskID).Scan(&settling); err != nil || settling {
		return
	}
	var rounds int
	if err := e.Pool.QueryRow(ctx, `SELECT count(*) FROM agent_runs WHERE task_id=$1 AND role='planner'`, taskID).Scan(&rounds); err != nil {
		return
	}
	// One checkpoint per three rounds. Using a bucket instead of rounds%3==0
	// keeps rounds 4 and 5 eligible when round 3 found nothing to re-check.
	bucket := rounds / 3
	if bucket == 0 {
		return
	}
	var existing int
	if err := e.Pool.QueryRow(ctx, `SELECT count(*) FROM task_intents WHERE task_id=$1 AND dedup_key LIKE 'calibrate:checkpoint:%'`, taskID).Scan(&existing); err != nil {
		return
	}
	if existing >= 3 {
		return
	}

	rows, err := e.Pool.Query(ctx, `SELECT summary FROM exploration_nodes
WHERE task_id=$1 AND kind='fact' AND polarity='negative' AND state='confirmed'
  AND COALESCE(assessment_state,'active')='active'
ORDER BY created_at DESC LIMIT 3`, taskID)
	if err != nil {
		return
	}
	excluded := []string{}
	for rows.Next() {
		var summary string
		if err := rows.Scan(&summary); err != nil {
			rows.Close()
			return
		}
		excluded = append(excluded, truncateText(strings.TrimSpace(summary), 120))
	}
	rows.Close()
	if len(excluded) == 0 {
		rows, err = e.Pool.Query(ctx, `SELECT summary FROM exploration_nodes
WHERE task_id=$1 AND kind='intent' AND state IN ('stopped','exhausted')
ORDER BY created_at DESC LIMIT 3`, taskID)
		if err != nil {
			return
		}
		for rows.Next() {
			var summary string
			if err := rows.Scan(&summary); err != nil {
				rows.Close()
				return
			}
			excluded = append(excluded, truncateText(strings.TrimSpace(summary), 120))
		}
		rows.Close()
	}
	if len(excluded) == 0 {
		return
	}
	dedup := fmt.Sprintf("calibrate:checkpoint:%d", bucket)
	var dup int
	if err := e.Pool.QueryRow(ctx, `SELECT count(*) FROM task_intents WHERE task_id=$1 AND dedup_key=$2`, taskID, dedup).Scan(&dup); err != nil || dup > 0 {
		return
	}
	var goalID string
	if err := e.Pool.QueryRow(ctx, `SELECT id FROM task_goals WHERE task_id=$1 AND state='open' ORDER BY priority DESC,created_at LIMIT 1`, taskID).Scan(&goalID); err != nil {
		return
	}

	objective := "复查已排除的判断：确认排除依据是否因为身份没换、状态没覆盖或验证方法单一面而不成立。重点核对：" + strings.Join(excluded, "；")
	criteria := "对至少一条排除结论给出新的对照观察；无法确认时保持排除，不要为了结论而制造证据"
	intentID := identity.NewID()
	// Insert atomically against the goal state: the planner can prove the goal
	// between the SELECT above and this write, and an intent created for a met
	// goal blocks task completion forever.
	tx, err := e.Pool.Begin(ctx)
	if err != nil {
		return
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `INSERT INTO task_intents
(id,task_id,goal_id,objective,success_criteria,dedup_key,priority,budget_model_rounds,budget_tool_calls,budget_tokens,budget_seconds,budget_reason)
SELECT $1,$2,g.id,$4,$5,$6,6,4,8,18000,150,'周期性校准' FROM task_goals g WHERE g.id=$3 AND g.state='open'`,
		intentID, taskID, goalID, objective, criteria, dedup)
	if err != nil {
		slog.Warn("calibration: insert intent failed", "task", taskID, "error", err)
		return
	}
	if tag.RowsAffected() == 0 {
		return
	}
	if _, err := tx.Exec(ctx, `INSERT INTO exploration_nodes(id,task_id,kind,state,summary,authored_by,information_gain)
VALUES($1,$2,'intent','open',$3,'system',2)`, intentID, taskID, truncateText(objective, 2000)); err != nil {
		slog.Warn("calibration: insert node failed", "task", taskID, "error", err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		return
	}
	_, _ = e.Pool.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload)
VALUES($1,$2,$3,'calibration.queued',$4)`, identity.NewID(), orgID, taskID, map[string]any{
		"intent_id": intentID, "rounds": rounds, "excluded": len(excluded),
	})
}
