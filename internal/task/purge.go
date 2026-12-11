package task

import (
	"context"
	"errors"
	"fmt"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/jackc/pgx/v5"
)

// PurgeOptions selects which task-owned data is deleted together with the task.
// The task row itself is always soft-deleted; these flags only decide whether the
// data that hangs off it goes away too.
type PurgeOptions struct {
	Traffic  bool
	Findings bool
	Evidence bool
	Assets   bool
}

// Empty reports whether the caller asked for a plain soft delete.
func (o PurgeOptions) Empty() bool {
	return !o.Traffic && !o.Findings && !o.Evidence && !o.Assets
}

// PurgeCounts is what the API returns so the UI can say what actually went away.
type PurgeCounts struct {
	Traffic   int64 `json:"traffic"`
	Findings  int64 `json:"findings"`
	Artifacts int64 `json:"artifacts"`
	Snapshots int64 `json:"snapshots"`
	Assets    int64 `json:"assets"`
}

// Delete soft-deletes a task and, when asked, removes the data it produced.
//
// Everything runs in one transaction: a task that is gone while half its traffic
// survived would be worse than refusing the delete. Order matters and follows the
// foreign keys — retests block findings, bindings block artifacts and snapshots,
// findings block asset links — so each step clears its children first.
func (s Store) Delete(ctx context.Context, orgID, actorID, id string, purge PurgeOptions) (PurgeCounts, error) {
	var counts PurgeCounts
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return counts, err
	}
	defer tx.Rollback(ctx)

	var exists int
	err = tx.QueryRow(ctx, `SELECT 1 FROM tasks WHERE organization_id=$1 AND id=$2 AND deleted_at IS NULL FOR UPDATE`, orgID, id).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return counts, ErrNotFound
	}
	if err != nil {
		return counts, err
	}

	if purge.Findings {
		if counts.Findings, err = deleteFindings(ctx, tx, orgID, id); err != nil {
			return PurgeCounts{}, err
		}
	}
	if purge.Evidence {
		if counts.Artifacts, counts.Snapshots, err = deleteEvidence(ctx, tx, orgID, id); err != nil {
			return PurgeCounts{}, err
		}
	}
	if purge.Traffic {
		if counts.Traffic, err = deleteTraffic(ctx, tx, id); err != nil {
			return PurgeCounts{}, err
		}
	}
	if purge.Assets {
		if counts.Assets, err = deleteTaskAssets(ctx, tx, id); err != nil {
			return PurgeCounts{}, err
		}
	}

	tag, err := tx.Exec(ctx, `UPDATE tasks
SET deleted_at=now(),
    status=CASE WHEN status IN ('running','queued','settling') THEN 'cancelled' ELSE status END,
    version=version+1,
    updated_at=now()
WHERE organization_id=$1 AND id=$2 AND deleted_at IS NULL`, orgID, id)
	if err != nil {
		return PurgeCounts{}, err
	}
	if tag.RowsAffected() != 1 {
		return PurgeCounts{}, ErrNotFound
	}
	if _, err := tx.Exec(ctx, `DELETE FROM worker_leases WHERE task_id=$1`, id); err != nil {
		return PurgeCounts{}, err
	}
	if actorID != "" {
		action := "task.deleted"
		if !purge.Empty() {
			action = "task.purged"
		}
		if _, err := tx.Exec(ctx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id,detail)
VALUES($1,$2,$3,$4,'task',$5,$6)`, identity.NewID(), orgID, actorID, action, id, map[string]any{
			"traffic": counts.Traffic, "findings": counts.Findings, "artifacts": counts.Artifacts,
			"snapshots": counts.Snapshots, "assets": counts.Assets,
		}); err != nil {
			return PurgeCounts{}, err
		}
	}
	return counts, tx.Commit(ctx)
}

func deleteFindings(ctx context.Context, tx pgx.Tx, orgID, taskID string) (int64, error) {
	// retests reference findings without ON DELETE CASCADE.
	if _, err := tx.Exec(ctx, `DELETE FROM retest_evidence WHERE retest_id IN (SELECT id FROM retests WHERE task_id=$1)`, taskID); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM retests WHERE task_id=$1`, taskID); err != nil {
		return 0, err
	}
	// A method learned from this finding is still useful; dropping the pointer
	// keeps the experience entry while letting the finding go.
	if _, err := tx.Exec(ctx, `UPDATE experience_entries SET source_finding_id=NULL
WHERE source_finding_id IN (SELECT id FROM findings WHERE task_id=$1 AND organization_id=$2)`, taskID, orgID); err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM findings WHERE task_id=$1 AND organization_id=$2`, taskID, orgID)
	if err != nil {
		return 0, fmt.Errorf("删除漏洞失败: %w", err)
	}
	return tag.RowsAffected(), nil
}

func deleteEvidence(ctx context.Context, tx pgx.Tx, orgID, taskID string) (int64, int64, error) {
	// Artifacts are immutable by trigger; this transaction is the one explicit
	// exception (see 000043_evidence_purge.sql). SET LOCAL keeps it scoped here.
	if _, err := tx.Exec(ctx, `SET LOCAL tianfa.evidence_purge = 'on'`); err != nil {
		return 0, 0, err
	}
	// Bindings belong to findings; artifacts and snapshots cannot go while a
	// binding still points at them.
	if _, err := tx.Exec(ctx, `DELETE FROM evidence_bindings
WHERE finding_id IN (SELECT id FROM findings WHERE task_id=$1 AND organization_id=$2)`, taskID, orgID); err != nil {
		return 0, 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM retest_evidence
WHERE snapshot_id IN (SELECT id FROM evidence_snapshots WHERE task_id=$1 AND organization_id=$2)`, taskID, orgID); err != nil {
		return 0, 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM artifact_bindings
WHERE artifact_id IN (SELECT id FROM evidence_artifacts WHERE task_id=$1 AND organization_id=$2)`, taskID, orgID); err != nil {
		return 0, 0, err
	}
	// Release blob references before deleting the rows that hold them.
	if _, err := tx.Exec(ctx, `WITH affected AS (
  SELECT sha256 AS sha FROM evidence_artifacts WHERE task_id=$1 AND organization_id=$2
  UNION ALL
  SELECT request_sha256 FROM evidence_snapshots WHERE task_id=$1 AND organization_id=$2
  UNION ALL
  SELECT response_sha256 FROM evidence_snapshots WHERE task_id=$1 AND organization_id=$2
), agg AS (
  SELECT sha, count(*) AS used FROM affected WHERE sha IS NOT NULL GROUP BY sha
)
UPDATE blobs b SET evidence_refs=b.evidence_refs-agg.used,
  orphaned_at=CASE WHEN b.evidence_refs-agg.used<=0 AND b.traffic_refs=0 AND b.browser_refs=0 THEN now() ELSE b.orphaned_at END
FROM agg WHERE b.sha256=agg.sha`, taskID, orgID); err != nil {
		return 0, 0, err
	}
	artifacts, err := tx.Exec(ctx, `DELETE FROM evidence_artifacts WHERE task_id=$1 AND organization_id=$2`, taskID, orgID)
	if err != nil {
		return 0, 0, fmt.Errorf("删除证据附件失败: %w", err)
	}
	snapshots, err := tx.Exec(ctx, `DELETE FROM evidence_snapshots WHERE task_id=$1 AND organization_id=$2`, taskID, orgID)
	if err != nil {
		return 0, 0, fmt.Errorf("删除证据快照失败: %w", err)
	}
	return artifacts.RowsAffected(), snapshots.RowsAffected(), nil
}

func deleteTraffic(ctx context.Context, tx pgx.Tx, taskID string) (int64, error) {
	if _, err := tx.Exec(ctx, `WITH affected AS (
  SELECT request_sha256 AS sha FROM traffic WHERE task_id=$1
  UNION ALL
  SELECT response_sha256 FROM traffic WHERE task_id=$1
), agg AS (
  SELECT sha, count(*) AS used FROM affected WHERE sha IS NOT NULL GROUP BY sha
)
UPDATE blobs b SET traffic_refs=b.traffic_refs-agg.used,
  orphaned_at=CASE WHEN b.traffic_refs-agg.used<=0 AND b.evidence_refs=0 AND b.browser_refs=0 THEN now() ELSE b.orphaned_at END
FROM agg WHERE b.sha256=agg.sha`, taskID); err != nil {
		return 0, err
	}
	tag, err := tx.Exec(ctx, `DELETE FROM traffic WHERE task_id=$1`, taskID)
	if err != nil {
		return 0, fmt.Errorf("删除流量失败: %w", err)
	}
	return tag.RowsAffected(), nil
}

// assetDeleteOrder goes leaf-first so a parent is never removed while its child
// still references it.
var assetDeleteOrder = []string{"endpoint", "application", "service", "ip", "subdomain", "root_domain", "company"}

func deleteTaskAssets(ctx context.Context, tx pgx.Tx, taskID string) (int64, error) {
	if _, err := tx.Exec(ctx, `DELETE FROM task_asset_links WHERE task_id=$1`, taskID); err != nil {
		return 0, err
	}
	// Unbind from findings that stay behind, otherwise the FK blocks the delete.
	if _, err := tx.Exec(ctx, `DELETE FROM finding_assets
WHERE asset_id IN (SELECT id FROM assets WHERE source_task_id=$1)`, taskID); err != nil {
		return 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM exploration_anchors
WHERE asset_id IN (SELECT id FROM assets WHERE source_task_id=$1)`, taskID); err != nil {
		return 0, err
	}
	// Children owned by another task must survive: detach them first.
	if _, err := tx.Exec(ctx, `UPDATE assets SET parent_id=NULL
WHERE parent_id IN (SELECT id FROM assets WHERE source_task_id=$1) AND source_task_id IS DISTINCT FROM $1`, taskID); err != nil {
		return 0, err
	}
	var total int64
	for _, kind := range assetDeleteOrder {
		// An asset another task still links to is shared, not owned: keep it.
		tag, err := tx.Exec(ctx, `DELETE FROM assets a
WHERE a.source_task_id=$1 AND a.kind=$2
  AND NOT EXISTS (SELECT 1 FROM task_asset_links l WHERE l.asset_id=a.id AND l.task_id<>$1)`, taskID, kind)
		if err != nil {
			return 0, fmt.Errorf("删除资产失败: %w", err)
		}
		total += tag.RowsAffected()
	}
	return total, nil
}
