package correction

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

// Result is what a correction changed. The original fact is preserved; only its
// assessment state moves to superseded, and every dependent conclusion is
// flagged for re-checking.
type Result struct {
	FactID         string   `json:"fact_id"`
	EvidenceID     string   `json:"evidence_id"`
	AffectedIDs    []string `json:"affected_ids"`
	CalibrationID  string   `json:"calibration_intent_id,omitempty"`
	FindingsMarked int      `json:"findings_marked"`
	CapsStale      int      `json:"capabilities_stale"`
}

type Store struct {
	Pool *pgxpool.Pool
}

// Correct supersedes an old fact with new evidence produced by the calling
// intent, then propagates the change down the dependency edges: intents get
// blocked, findings need evidence again, capabilities go stale, and a
// calibration intent is queued so the conclusion is re-checked with new
// observations rather than silently overturned.
func (s Store) Correct(ctx context.Context, orgID, taskID, intentID, factID, evidenceID, reason string) (Result, error) {
	if strings.TrimSpace(factID) == "" || strings.TrimSpace(evidenceID) == "" || factID == evidenceID {
		return Result{}, fmt.Errorf("%w: 纠错需要不同的新证据", task.ErrInvalid)
	}
	reason = strings.TrimSpace(reason)
	if len(reason) > 1000 {
		return Result{}, task.ErrInvalid
	}

	var evidenceState, evidenceSource string
	err := s.Pool.QueryRow(ctx, `SELECT state,COALESCE(source_intent_id::text,'') FROM exploration_nodes
WHERE id=$1 AND task_id=$2 AND kind='fact'`, evidenceID, taskID).Scan(&evidenceState, &evidenceSource)
	if errors.Is(err, pgx.ErrNoRows) {
		return Result{}, fmt.Errorf("%w: 新证据不在本任务", task.ErrInvalid)
	}
	if err != nil {
		return Result{}, err
	}
	if evidenceState != "confirmed" || evidenceSource != intentID {
		return Result{}, fmt.Errorf("%w: 新证据必须是本意图产出的 confirmed fact", task.ErrInvalid)
	}

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback(ctx)

	var oldState, oldAssessment string
	var oldVersion int64
	err = tx.QueryRow(ctx, `SELECT state,assessment_state,content_version FROM exploration_nodes
WHERE id=$1 AND task_id=$2 AND kind='fact' FOR UPDATE`, factID, taskID).Scan(&oldState, &oldAssessment, &oldVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return Result{}, task.ErrNotFound
	}
	if err != nil {
		return Result{}, err
	}
	if oldAssessment == "superseded" {
		return Result{}, fmt.Errorf("%w: 该事实已被纠正过", task.ErrConflict)
	}
	// Self-confirmation guard: the same intent must not produce the evidence and
	// overturn its own conclusion.
	var selfProved int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM exploration_edges
WHERE task_id=$1 AND from_node_id=$2 AND to_node_id=$3 AND kind='yields'`, taskID, intentID, factID).Scan(&selfProved); err != nil {
		return Result{}, err
	}
	if selfProved > 0 {
		return Result{}, fmt.Errorf("%w: 纠错需由不同意图独立验证，不能自我确认", task.ErrInvalid)
	}

	rows, err := tx.Query(ctx, `WITH RECURSIVE descendants(id) AS (
  SELECT to_node_id FROM exploration_edges
  WHERE task_id=$1 AND from_node_id=$2 AND kind IN ('derived_from','proves','resolves')
  UNION
  SELECT e.to_node_id FROM exploration_edges e JOIN descendants d ON d.id=e.from_node_id
  WHERE e.task_id=$1 AND e.kind IN ('derived_from','yields','proves','resolves')
)
SELECT d.id, n.kind FROM descendants d JOIN exploration_nodes n ON n.id=d.id
WHERE n.task_id=$1 AND n.id<>$2 AND n.id<>$3`, taskID, factID, evidenceID)
	if err != nil {
		return Result{}, err
	}
	affected := []string{}
	for rows.Next() {
		var id, kind string
		if err := rows.Scan(&id, &kind); err != nil {
			rows.Close()
			return Result{}, err
		}
		affected = append(affected, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Result{}, err
	}

	if _, err = tx.Exec(ctx, `UPDATE exploration_nodes
SET assessment_state='superseded',content_version=content_version+1,updated_at=now()
WHERE id=$1`, factID); err != nil {
		return Result{}, err
	}
	if len(affected) > 0 {
		if _, err = tx.Exec(ctx, `UPDATE exploration_nodes
SET assessment_state='requires_review',
    state=CASE WHEN kind='intent' AND state IN ('open','paused') THEN 'blocked' ELSE state END,
    blocked_reason=CASE WHEN kind='intent' THEN 'evidence_superseded' ELSE blocked_reason END,
    content_version=content_version+1,updated_at=now()
WHERE task_id=$1 AND id=ANY($2::uuid[])`, taskID, affected); err != nil {
			return Result{}, err
		}
		if _, err = tx.Exec(ctx, `UPDATE task_intents i
SET status='blocked',blocking_reason='evidence_superseded',updated_at=now()
WHERE i.task_id=$1 AND i.status IN ('open','paused')
  AND EXISTS(SELECT 1 FROM unnest($2::uuid[]) x WHERE x=i.id)`, taskID, affected); err != nil {
			return Result{}, err
		}
	}

	targets := append([]string{factID}, affected...)
	tag, err := tx.Exec(ctx, `UPDATE findings SET review_state='needs_evidence',updated_at=now()
WHERE task_id=$1 AND node_id=ANY($2::uuid[]) AND review_state<>'needs_evidence'`, taskID, targets)
	if err != nil {
		return Result{}, err
	}
	findingCount := int(tag.RowsAffected())
	tag, err = tx.Exec(ctx, `UPDATE task_capabilities SET state='stale'
WHERE task_id=$1 AND state='active' AND evidence_id=ANY($2::uuid[])`, taskID, targets)
	if err != nil {
		return Result{}, err
	}
	capCount := int(tag.RowsAffected())

	var goalID string
	_ = tx.QueryRow(ctx, `SELECT goal_id FROM task_intents WHERE id=$1`, intentID).Scan(&goalID)
	if goalID == "" {
		_ = tx.QueryRow(ctx, `SELECT id FROM task_goals WHERE task_id=$1 ORDER BY priority DESC,created_at LIMIT 1`, taskID).Scan(&goalID)
	}
	calibrationID := ""
	if goalID != "" {
		calibrationID = identity.NewID()
		objective := "校准被推翻的事实：用新的独立观察确认或否定旧结论，不要直接沿用原始发现"
		criteria := "给出新的 baseline 与对照，说明旧结论为何不再成立；无法确认时保持 needs_evidence"
		dedup := fmt.Sprintf("calibrate:%s:%s", factID, evidenceID)
		if _, err = tx.Exec(ctx, `INSERT INTO exploration_nodes(id,task_id,kind,state,summary,source_intent_id,authored_by,information_gain)
VALUES($1,$2,'intent','open',$3,$4,'system',2)`, calibrationID, taskID, objective, nullUUID(intentID)); err != nil {
			return Result{}, err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO task_intents
(id,task_id,goal_id,objective,success_criteria,dedup_key,priority,budget_model_rounds,budget_tool_calls,budget_tokens,budget_seconds,budget_reason)
VALUES($1,$2,$3,$4,$5,$6,9,4,8,18000,150,'事实纠错校准')`,
			calibrationID, taskID, goalID, objective, criteria, dedup); err != nil {
			return Result{}, err
		}
	}

	if _, err = tx.Exec(ctx, `INSERT INTO fact_revisions
(id,organization_id,task_id,fact_id,evidence_id,old_state,old_assessment,old_content_version,reason,review_intent_id,affected_ids)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		identity.NewID(), orgID, taskID, factID, evidenceID, oldState, oldAssessment, oldVersion,
		reason, nullUUID(calibrationID), affected); err != nil {
		return Result{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload)
VALUES($1,$2,$3,'fact.corrected',$4)`, identity.NewID(), orgID, taskID, map[string]any{
		"fact_id": factID, "evidence_id": evidenceID, "affected": len(affected),
		"calibration_intent_id": calibrationID, "reason": reason,
	}); err != nil {
		return Result{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Result{}, err
	}
	return Result{
		FactID: factID, EvidenceID: evidenceID, AffectedIDs: affected,
		CalibrationID: calibrationID, FindingsMarked: findingCount, CapsStale: capCount,
	}, nil
}

func nullUUID(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}
