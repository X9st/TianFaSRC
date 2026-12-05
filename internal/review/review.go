package review

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

// Review is one independent re-check of a finding at a fixed evidence version.
// The reviewing intent must differ from the intent that produced the finding.
type Review struct {
	ID              string     `json:"id"`
	TaskID          string     `json:"task_id"`
	FindingID       string     `json:"finding_id"`
	EvidenceVersion int64      `json:"evidence_version"`
	SourceIntentID  string     `json:"source_intent_id,omitempty"`
	ReviewIntentID  string     `json:"review_intent_id,omitempty"`
	State           string     `json:"state"`
	Verdict         string     `json:"verdict,omitempty"`
	BaselineID      string     `json:"baseline_id,omitempty"`
	ProofID         string     `json:"proof_id,omitempty"`
	ControlID       string     `json:"control_id,omitempty"`
	Note            string     `json:"note,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	FinishedAt      *time.Time `json:"finished_at,omitempty"`
}

type Store struct {
	Pool *pgxpool.Pool
}

const (
	// A review re-runs the proof request, pulls the stored traffic and compares
	// them; four rounds routinely ended in exhaustion before review.verify.
	reviewBudgetRounds  = 8
	reviewBudgetTools   = 12
	reviewBudgetTokens  = 60000
	reviewBudgetSeconds = 240
)

// CreateForFinding opens an independent review for the current evidence
// version of a finding and queues a dedicated intent for it. It is idempotent
// per (finding, evidence_version): a repeated report returns the open review.
func (s Store) CreateForFinding(ctx context.Context, orgID, findingID string) (Review, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Review{}, err
	}
	defer tx.Rollback(ctx)

	var taskID, title, status, sourceIntent string
	var evidenceVersion int64
	err = tx.QueryRow(ctx, `SELECT task_id,title,status,COALESCE(source_intent_id::text,''),evidence_version
FROM findings WHERE id=$1 AND organization_id=$2 FOR UPDATE`, findingID, orgID).
		Scan(&taskID, &title, &status, &sourceIntent, &evidenceVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return Review{}, task.ErrNotFound
	}
	if err != nil {
		return Review{}, err
	}
	if status == "fixed" {
		return Review{}, task.ErrConflict
	}

	var existing Review
	err = scanOne(tx.QueryRow(ctx, reviewSelect+` WHERE r.finding_id=$1 AND r.evidence_version=$2`, findingID, evidenceVersion), &existing)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Review{}, err
	}

	var goalID string
	if strings.TrimSpace(sourceIntent) != "" {
		err = tx.QueryRow(ctx, `SELECT goal_id FROM task_intents WHERE id=$1`, sourceIntent).Scan(&goalID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return Review{}, err
		}
	}
	if goalID == "" {
		err = tx.QueryRow(ctx, `SELECT id FROM task_goals WHERE task_id=$1 AND state='open' ORDER BY priority DESC, created_at LIMIT 1`, taskID).Scan(&goalID)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `SELECT id FROM task_goals WHERE task_id=$1 ORDER BY priority DESC, created_at LIMIT 1`, taskID).Scan(&goalID)
		}
		if err != nil {
			return Review{}, fmt.Errorf("%w: finding has no goal to attach a review", task.ErrInvalid)
		}
	}

	reviewID := identity.NewID()
	intentID := identity.NewID()
	objective := fmt.Sprintf("独立复核 Finding「%s」：用本方向的独立会话重新取得 baseline、proof、control 三条新事实，再用 review.verify 提交结论。review.verify 是本方向唯一的收尾方式（finding_id + verdict: verified/not_reproduced/needs_evidence + note），不调用它复核永远不会结束。", title)
	criteria := "用本方向会话重新请求并各自 fact.write 取得 baseline/proof/control 三条互不相同的 confirmed fact，再调用 review.verify：baseline_fact_id/proof_fact_id/control_fact_id 必须填本方向刚返回的 fact id（不是旧 finding 的证据 id），并给出 verified / not_reproduced / needs_evidence"
	dedupKey := fmt.Sprintf("review:%s:%d", findingID, evidenceVersion)

	if _, err = tx.Exec(ctx, `INSERT INTO exploration_nodes(id,task_id,kind,state,summary,source_intent_id,authored_by)
VALUES($1,$2,'intent','open',$3,$4,'system')`, intentID, taskID, objective, nullUUID(sourceIntent)); err != nil {
		return Review{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO task_intents(id,task_id,goal_id,objective,success_criteria,dedup_key,priority,budget_model_rounds,budget_tool_calls,budget_tokens,budget_seconds,budget_reason)
VALUES($1,$2,$3,$4,$5,$6,8,$7,$8,$9,$10,'独立复核')`,
		intentID, taskID, goalID, objective, criteria, dedupKey,
		reviewBudgetRounds, reviewBudgetTools, reviewBudgetTokens, reviewBudgetSeconds); err != nil {
		return Review{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO finding_reviews(id,organization_id,task_id,finding_id,evidence_version,source_intent_id,review_intent_id,state)
VALUES($1,$2,$3,$4,$5,$6,$7,'pending')`,
		reviewID, orgID, taskID, findingID, evidenceVersion, nullUUID(sourceIntent), intentID); err != nil {
		return Review{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE findings SET review_state='pending',updated_at=now() WHERE id=$1`, findingID); err != nil {
		return Review{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload)
VALUES($1,$2,$3,'finding.review_requested',$4)`,
		identity.NewID(), orgID, taskID, map[string]any{
			"finding_id": findingID, "review_id": reviewID, "review_intent_id": intentID,
			"evidence_version": evidenceVersion,
		}); err != nil {
		return Review{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Review{}, err
	}
	return Review{
		ID: reviewID, TaskID: taskID, FindingID: findingID, EvidenceVersion: evidenceVersion,
		SourceIntentID: sourceIntent, ReviewIntentID: intentID, State: "pending", CreatedAt: time.Now().UTC(),
	}, nil
}

// Submit records the verdict of a review. Evidence must be produced by the
// reviewing intent itself: three distinct confirmed facts for verified,
// baseline plus control for not_reproduced.
func (s Store) Submit(ctx context.Context, orgID, taskID, intentID, findingID, verdict, baseline, proof, control, note string) (Review, error) {
	verdict = strings.TrimSpace(verdict)
	switch verdict {
	case "verified", "not_reproduced", "needs_evidence":
	default:
		return Review{}, fmt.Errorf("%w: verdict must be verified/not_reproduced/needs_evidence", task.ErrInvalid)
	}

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Review{}, err
	}
	defer tx.Rollback(ctx)

	var item Review
	err = scanOne(tx.QueryRow(ctx, reviewSelect+` WHERE r.finding_id=$1 AND r.task_id=$2 AND r.state IN ('pending','running') FOR UPDATE OF r`, findingID, taskID), &item)
	if errors.Is(err, pgx.ErrNoRows) {
		return Review{}, task.ErrNotFound
	}
	if err != nil {
		return Review{}, err
	}
	if item.ReviewIntentID != intentID {
		return Review{}, fmt.Errorf("%w: review must run in its own intent", task.ErrConflict)
	}

	ids := []string{}
	for _, id := range []string{baseline, proof, control} {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		ids = append(ids, id)
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			return Review{}, fmt.Errorf("%w: baseline/proof/control must differ", task.ErrInvalid)
		}
		seen[id] = true
		var kind, state, source string
		err := tx.QueryRow(ctx, `SELECT kind,state,COALESCE(source_intent_id::text,'') FROM exploration_nodes
WHERE id=$1 AND task_id=$2`, id, taskID).Scan(&kind, &state, &source)
		if errors.Is(err, pgx.ErrNoRows) {
			return Review{}, fmt.Errorf("%w: evidence %s not found in task", task.ErrInvalid, id)
		}
		if err != nil {
			return Review{}, err
		}
		if kind != "fact" || state != "confirmed" || source != intentID {
			return Review{}, fmt.Errorf("%w: evidence %s must be a confirmed fact produced by the reviewing intent", task.ErrInvalid, id)
		}
	}

	required := 2
	if verdict == "verified" {
		required = 3
	}
	if verdict == "needs_evidence" {
		required = 0
	}
	if len(ids) < required {
		return Review{}, fmt.Errorf("%w: %s needs at least %d distinct facts", task.ErrInvalid, verdict, required)
	}
	if verdict == "verified" && (baseline == "" || proof == "" || control == "") {
		return Review{}, fmt.Errorf("%w: verified needs baseline, proof and control", task.ErrInvalid)
	}
	if verdict == "not_reproduced" && (baseline == "" || control == "") {
		return Review{}, fmt.Errorf("%w: not_reproduced needs baseline and control (absence of proof is not a fix)", task.ErrInvalid)
	}

	if _, err = tx.Exec(ctx, `UPDATE finding_reviews
SET state='done',verdict=$2,baseline_id=$3,proof_id=$4,control_id=$5,note=$6,finished_at=now()
WHERE id=$1`,
		item.ID, verdict, nullUUID(baseline), nullUUID(proof), nullUUID(control), strings.TrimSpace(note)); err != nil {
		return Review{}, err
	}
	reviewState := verdict
	// A verified review is the point where a finding stops being a draft. Without
	// this the finding stays draft forever and nothing downstream (experience,
	// reports) ever sees a confirmed result.
	if verdict == "verified" {
		if _, err = tx.Exec(ctx, `UPDATE findings SET review_state=$2,status='confirmed',version=version+1,updated_at=now() WHERE id=$1`, findingID, reviewState); err != nil {
			return Review{}, err
		}
	} else if _, err = tx.Exec(ctx, `UPDATE findings SET review_state=$2,updated_at=now() WHERE id=$1`, findingID, reviewState); err != nil {
		return Review{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO notification_outbox(id,organization_id,task_id,kind,payload)
VALUES($1,$2,$3,'finding.reviewed',$4)`, identity.NewID(), orgID, taskID, map[string]any{"finding_id": findingID, "verdict": verdict, "review_id": item.ID}); err != nil {
		return Review{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload)
VALUES($1,$2,$3,'finding.reviewed',$4)`,
		identity.NewID(), orgID, taskID, map[string]any{
			"finding_id": findingID, "review_id": item.ID, "verdict": verdict,
			"review_intent_id": intentID,
		}); err != nil {
		return Review{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Review{}, err
	}
	item.State, item.Verdict, item.Note = "done", verdict, note
	return item, nil
}

func (s Store) ListByTask(ctx context.Context, orgID, taskID string) ([]Review, error) {
	rows, err := s.Pool.Query(ctx, reviewSelect+` WHERE r.task_id=$1 AND r.organization_id=$2 ORDER BY r.created_at DESC LIMIT 200`, taskID, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Review{}
	for rows.Next() {
		var item Review
		if err := scanOne(rows, &item); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

const reviewSelect = `SELECT r.id,r.task_id,r.finding_id,r.evidence_version,
COALESCE(r.source_intent_id::text,''),COALESCE(r.review_intent_id::text,''),
r.state,COALESCE(r.verdict,''),
COALESCE(r.baseline_id::text,''),COALESCE(r.proof_id::text,''),COALESCE(r.control_id::text,''),
r.note,r.created_at,r.finished_at
FROM finding_reviews r`

func scanOne(row interface {
	Scan(dest ...any) error
}, item *Review) error {
	return row.Scan(
		&item.ID, &item.TaskID, &item.FindingID, &item.EvidenceVersion,
		&item.SourceIntentID, &item.ReviewIntentID,
		&item.State, &item.Verdict,
		&item.BaselineID, &item.ProofID, &item.ControlID,
		&item.Note, &item.CreatedAt, &item.FinishedAt,
	)
}

func nullUUID(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}
