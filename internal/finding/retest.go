package finding

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
)

type Retest struct {
	ID              string          `json:"id"`
	FindingID       string          `json:"finding_id"`
	TaskID          string          `json:"task_id"`
	EvidenceVersion int64           `json:"evidence_version"`
	ScopeVersion    int64           `json:"scope_version"`
	Status          string          `json:"status"`
	Trigger         string          `json:"trigger"`
	Conclusion      *string         `json:"conclusion,omitempty"`
	Note            string          `json:"note"`
	Error           string          `json:"error,omitempty"`
	Observations    json.RawMessage `json:"observations,omitempty"`
	CreatedAt       time.Time       `json:"created_at"`
	StartedAt       *time.Time      `json:"started_at,omitempty"`
	CompletedAt     *time.Time      `json:"completed_at,omitempty"`
}

func (s Store) CreateRetest(ctx context.Context, orgID, actorID, findingID string) (Retest, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Retest{}, err
	}
	defer tx.Rollback(ctx)
	var item Retest
	var status string
	err = tx.QueryRow(ctx, `SELECT f.task_id,f.evidence_version,t.scope_version,f.status FROM findings f JOIN tasks t ON t.id=f.task_id WHERE f.id=$1 AND f.organization_id=$2 FOR SHARE OF f,t`, findingID, orgID).Scan(&item.TaskID, &item.EvidenceVersion, &item.ScopeVersion, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Retest{}, task.ErrNotFound
	}
	if err != nil {
		return Retest{}, err
	}
	if status != "confirmed" && status != "fixed" {
		return Retest{}, task.ErrConflict
	}
	item.ID = identity.NewID()
	item.FindingID = findingID
	item.Status = "pending"
	if err := tx.QueryRow(ctx, `INSERT INTO retests(id,finding_id,organization_id,task_id,evidence_version,scope_version,created_by) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING created_at`, item.ID, findingID, orgID, item.TaskID, item.EvidenceVersion, item.ScopeVersion, actorID).Scan(&item.CreatedAt); err != nil {
		return Retest{}, err
	}
	if err := audit(ctx, tx, orgID, actorID, "retest.created", "retest", item.ID, map[string]any{"finding_id": findingID, "evidence_version": item.EvidenceVersion, "scope_version": item.ScopeVersion}); err != nil {
		return Retest{}, err
	}
	return item, tx.Commit(ctx)
}

// CreateAutoRetest creates at most one automatic retest per evidence version.
// A second schedule returns the existing row instead of replaying again.
func (s Store) CreateAutoRetest(ctx context.Context, orgID, actorID, findingID string) (Retest, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Retest{}, err
	}
	defer tx.Rollback(ctx)
	var item Retest
	var status string
	err = tx.QueryRow(ctx, `SELECT f.task_id,f.evidence_version,t.scope_version,f.status FROM findings f JOIN tasks t ON t.id=f.task_id WHERE f.id=$1 AND f.organization_id=$2 FOR SHARE OF f,t`, findingID, orgID).Scan(&item.TaskID, &item.EvidenceVersion, &item.ScopeVersion, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		return Retest{}, task.ErrNotFound
	}
	if err != nil {
		return Retest{}, err
	}
	if status != "confirmed" {
		return Retest{}, task.ErrConflict
	}
	if item.EvidenceVersion <= 0 {
		return Retest{}, task.ErrConflict
	}
	item.ID = identity.NewID()
	item.FindingID = findingID
	item.Status = "pending"
	item.Trigger = "auto"
	item.Observations = json.RawMessage(`{}`)
	key := fmt.Sprintf("auto:v%d", item.EvidenceVersion)
	tag, err := tx.Exec(ctx, `INSERT INTO retests(id,finding_id,organization_id,task_id,evidence_version,scope_version,created_by,trigger,idempotency_key) VALUES($1,$2,$3,$4,$5,$6,$7,'auto',$8) ON CONFLICT (finding_id,idempotency_key) WHERE idempotency_key<>'' DO NOTHING`, item.ID, findingID, orgID, item.TaskID, item.EvidenceVersion, item.ScopeVersion, actorID, key)
	if err != nil {
		return Retest{}, err
	}
	if tag.RowsAffected() == 0 {
		if err := tx.QueryRow(ctx, `SELECT id,status,trigger,coalesce(conclusion,''),note,error,observations,created_at,started_at,completed_at FROM retests WHERE finding_id=$1 AND idempotency_key=$2`, findingID, key).Scan(&item.ID, &item.Status, &item.Trigger, new(string), &item.Note, &item.Error, &item.Observations, &item.CreatedAt, &item.StartedAt, &item.CompletedAt); err != nil {
			return Retest{}, err
		}
		return item, tx.Commit(ctx)
	}
	if err := tx.QueryRow(ctx, `SELECT created_at FROM retests WHERE id=$1`, item.ID).Scan(&item.CreatedAt); err != nil {
		return Retest{}, err
	}
	if err := audit(ctx, tx, orgID, actorID, "retest.auto_created", "retest", item.ID, map[string]any{"finding_id": findingID, "evidence_version": item.EvidenceVersion}); err != nil {
		return Retest{}, err
	}
	return item, tx.Commit(ctx)
}

// ClaimRetest moves a pending retest to running; false means another worker
// already claimed it or it is no longer pending.
func (s Store) ClaimRetest(ctx context.Context, orgID, id string) (bool, error) {
	tag, err := s.Pool.Exec(ctx, `UPDATE retests SET status='running',started_at=now() WHERE id=$1 AND organization_id=$2 AND status='pending'`, id, orgID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

func (s Store) FinishRetest(ctx context.Context, orgID, id, conclusion string, observations json.RawMessage) error {
	if len(observations) == 0 {
		observations = json.RawMessage(`{}`)
	}
	tag, err := s.Pool.Exec(ctx, `UPDATE retests SET status='completed',conclusion=$3,observations=$4,completed_at=now() WHERE id=$1 AND organization_id=$2 AND status='running'`, id, orgID, conclusion, observations)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return task.ErrConflict
	}
	return nil
}

func (s Store) FailRetest(ctx context.Context, orgID, id, reason string) error {
	_, err := s.Pool.Exec(ctx, `UPDATE retests SET status='failed',error=$3,completed_at=now() WHERE id=$1 AND organization_id=$2 AND status IN ('pending','running')`, id, orgID, reason)
	return err
}

// RecoverStaleRetests marks retests interrupted by a restart. A retest cannot
// resume because its in-flight request is gone, so it must be visible as failed
// rather than staying "running" forever.
func (s Store) RecoverStaleRetests(ctx context.Context, olderThan time.Duration) (int, error) {
	tag, err := s.Pool.Exec(ctx, `UPDATE retests SET status='failed',error='执行进程重启，复测中断',completed_at=now() WHERE status='running' AND started_at < now()-$1::interval`, fmt.Sprintf("%d seconds", int(olderThan.Seconds())))
	if err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}

func (s Store) GetRetest(ctx context.Context, orgID, id string) (Retest, error) {
	var item Retest
	err := s.Pool.QueryRow(ctx, `SELECT id,finding_id,task_id,evidence_version,scope_version,status,trigger,conclusion,note,error,observations,created_at,started_at,completed_at FROM retests WHERE id=$1 AND organization_id=$2`, id, orgID).Scan(&item.ID, &item.FindingID, &item.TaskID, &item.EvidenceVersion, &item.ScopeVersion, &item.Status, &item.Trigger, &item.Conclusion, &item.Note, &item.Error, &item.Observations, &item.CreatedAt, &item.StartedAt, &item.CompletedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Retest{}, task.ErrNotFound
	}
	return item, err
}

func (s Store) ListRetests(ctx context.Context, orgID, findingID string) ([]Retest, error) {
	rows, err := s.Pool.Query(ctx, `SELECT r.id FROM retests r JOIN findings f ON f.id=r.finding_id WHERE r.finding_id=$1 AND f.organization_id=$2 ORDER BY r.created_at DESC,r.id DESC`, findingID, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	items := []Retest{}
	for _, id := range ids {
		item, err := s.GetRetest(ctx, orgID, id)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func (s Store) CompleteRetest(ctx context.Context, orgID, actorID, id, conclusion, note string, bindingIDs []string) (Retest, error) {
	if conclusion != "still_vulnerable" && conclusion != "fixed" && conclusion != "inconclusive" || len(note) > 10000 || len(bindingIDs) == 0 || len(bindingIDs) > 50 {
		return Retest{}, task.ErrInvalid
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Retest{}, err
	}
	defer tx.Rollback(ctx)
	var findingID, taskID, nodeID, status string
	var createdAt time.Time
	err = tx.QueryRow(ctx, `SELECT r.finding_id,r.task_id,f.node_id,r.status,r.created_at FROM retests r JOIN findings f ON f.id=r.finding_id WHERE r.id=$1 AND r.organization_id=$2 FOR UPDATE OF r,f`, id, orgID).Scan(&findingID, &taskID, &nodeID, &status, &createdAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Retest{}, task.ErrNotFound
	}
	if err != nil {
		return Retest{}, err
	}
	if status != "pending" {
		return Retest{}, task.ErrConflict
	}
	seen := map[string]bool{}
	for _, bindingID := range bindingIDs {
		if seen[bindingID] {
			continue
		}
		seen[bindingID] = true
		var snapshotID string
		var capturedAt time.Time
		err := tx.QueryRow(ctx, `SELECT b.snapshot_id,s.captured_at FROM evidence_bindings b JOIN evidence_snapshots s ON s.id=b.snapshot_id WHERE b.id=$1 AND b.finding_id=$2 AND b.role='verification'`, bindingID, findingID).Scan(&snapshotID, &capturedAt)
		if errors.Is(err, pgx.ErrNoRows) || capturedAt.Before(createdAt) {
			return Retest{}, task.ErrInvalid
		}
		if err != nil {
			return Retest{}, err
		}
		proof, err := s.evidenceByID(ctx, orgID, bindingID, true)
		if err != nil {
			return Retest{}, err
		}
		for _, part := range []struct {
			name string
			hash *string
		}{{"request", proof.RequestSHA256}, {"response", proof.ResponseSHA256}, {"screenshot", proof.ScreenshotSHA256}} {
			if part.hash != nil {
				if _, err := s.ReadEvidence(ctx, orgID, bindingID, part.name); err != nil {
					return Retest{}, err
				}
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO retest_evidence(retest_id,snapshot_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, id, snapshotID); err != nil {
			return Retest{}, err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE retests SET status='completed',conclusion=$2,note=$3,completed_at=now() WHERE id=$1`, id, conclusion, note); err != nil {
		return Retest{}, err
	}
	if conclusion == "fixed" || conclusion == "still_vulnerable" {
		newState := "confirmed"
		if conclusion == "fixed" {
			newState = "fixed"
		}
		if _, err := tx.Exec(ctx, `UPDATE findings SET status=$2,version=version+1,updated_at=now() WHERE id=$1`, findingID, newState); err != nil {
			return Retest{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE exploration_nodes SET state=$2,version=version+1,updated_at=now() WHERE id=$1`, nodeID, newState); err != nil {
			return Retest{}, err
		}
	}
	if err := audit(ctx, tx, orgID, actorID, "retest.completed", "retest", id, map[string]any{"conclusion": conclusion, "finding_id": findingID}); err != nil {
		return Retest{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload) VALUES($1,$2,$3,'retest.completed',$4)`, identity.NewID(), orgID, taskID, map[string]any{"retest_id": id, "conclusion": conclusion}); err != nil {
		return Retest{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Retest{}, err
	}
	return s.GetRetest(ctx, orgID, id)
}
