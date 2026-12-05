package finding

import (
	"context"
	"errors"
	"time"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
)

type BrowserObservation struct {
	ID               string    `json:"id"`
	TaskID           string    `json:"task_id"`
	ToolCallID       string    `json:"tool_call_id"`
	URL              string    `json:"url"`
	Title            string    `json:"title"`
	ScreenshotSHA256 *string   `json:"screenshot_sha256,omitempty"`
	CapturedAt       time.Time `json:"captured_at"`
}

func (s Store) BrowserObservations(ctx context.Context, orgID, taskID string) ([]BrowserObservation, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id,task_id,tool_call_id,url,title,screenshot_sha256,captured_at FROM browser_observations WHERE organization_id=$1 AND task_id=$2 ORDER BY captured_at DESC,id DESC LIMIT 100`, orgID, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []BrowserObservation{}
	for rows.Next() {
		var item BrowserObservation
		if err := rows.Scan(&item.ID, &item.TaskID, &item.ToolCallID, &item.URL, &item.Title, &item.ScreenshotSHA256, &item.CapturedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s Store) BindBrowser(ctx context.Context, orgID, actorID, findingID, observationID, role, note string) (Evidence, error) {
	switch role {
	case "baseline", "proof", "verification", "supporting":
	default:
		return Evidence{}, task.ErrInvalid
	}
	if len(note) > 4000 {
		return Evidence{}, task.ErrInvalid
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Evidence{}, err
	}
	defer tx.Rollback(ctx)
	var taskID string
	err = tx.QueryRow(ctx, `SELECT task_id FROM findings WHERE id=$1 AND organization_id=$2 FOR UPDATE`, findingID, orgID).Scan(&taskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Evidence{}, task.ErrNotFound
	}
	if err != nil {
		return Evidence{}, err
	}
	var snapshotID string
	err = tx.QueryRow(ctx, `SELECT id FROM evidence_snapshots WHERE task_id=$1 AND source_browser_observation_id=$2`, taskID, observationID).Scan(&snapshotID)
	if errors.Is(err, pgx.ErrNoRows) {
		var screenshotHash, url, title, runID, intentID, toolCallID string
		var capturedAt time.Time
		err = tx.QueryRow(ctx, `SELECT screenshot_sha256,url,title,run_id,intent_id,tool_call_id,captured_at FROM browser_observations WHERE id=$1 AND organization_id=$2 AND task_id=$3 AND screenshot_sha256 IS NOT NULL FOR SHARE`, observationID, orgID, taskID).Scan(&screenshotHash, &url, &title, &runID, &intentID, &toolCallID, &capturedAt)
		if errors.Is(err, pgx.ErrNoRows) {
			return Evidence{}, task.ErrNotFound
		}
		if err != nil {
			return Evidence{}, err
		}
		if _, err := s.Blobs.Read(ctx, screenshotHash); err != nil {
			return Evidence{}, err
		}
		snapshotID = identity.NewID()
		metadata := map[string]any{"type": "browser_screenshot", "url": url, "title": title, "observation_id": observationID, "run_id": runID, "intent_id": intentID, "tool_call_id": toolCallID}
		if _, err := tx.Exec(ctx, `INSERT INTO evidence_snapshots(id,organization_id,task_id,source_browser_observation_id,metadata,request_headers,response_headers,screenshot_sha256,captured_at) VALUES($1,$2,$3,$4,$5,'{}'::jsonb,'{}'::jsonb,$6,$7)`, snapshotID, orgID, taskID, observationID, metadata, screenshotHash, capturedAt); err != nil {
			return Evidence{}, err
		}
		if _, err := tx.Exec(ctx, `UPDATE blobs SET evidence_refs=evidence_refs+1,orphaned_at=NULL WHERE sha256=$1`, screenshotHash); err != nil {
			return Evidence{}, err
		}
	} else if err != nil {
		return Evidence{}, err
	}
	var existingID string
	err = tx.QueryRow(ctx, `SELECT id FROM evidence_bindings WHERE finding_id=$1 AND snapshot_id=$2`, findingID, snapshotID).Scan(&existingID)
	if err == nil {
		if err := tx.Commit(ctx); err != nil {
			return Evidence{}, err
		}
		return s.evidenceByID(ctx, orgID, existingID, false)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Evidence{}, err
	}
	var next int
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(position),-1)+1 FROM evidence_bindings WHERE finding_id=$1`, findingID).Scan(&next); err != nil {
		return Evidence{}, err
	}
	bindingID := identity.NewID()
	if _, err := tx.Exec(ctx, `INSERT INTO evidence_bindings(id,finding_id,snapshot_id,role,note,position) VALUES($1,$2,$3,$4,$5,$6)`, bindingID, findingID, snapshotID, role, note, next); err != nil {
		return Evidence{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE findings SET evidence_version=evidence_version+1,version=version+1,updated_at=now() WHERE id=$1`, findingID); err != nil {
		return Evidence{}, err
	}
	if err := audit(ctx, tx, orgID, actorID, "evidence.bound", "finding", findingID, map[string]any{"binding_id": bindingID, "browser_observation_id": observationID}); err != nil {
		return Evidence{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload) VALUES($1,$2,$3,'evidence.bound',$4)`, identity.NewID(), orgID, taskID, map[string]any{"finding_id": findingID, "binding_id": bindingID}); err != nil {
		return Evidence{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Evidence{}, err
	}
	return s.evidenceByID(ctx, orgID, bindingID, false)
}

// CollectBrowserObservations removes only unbound screenshots from terminal
// tasks after 30 days. Bound snapshots keep their own evidence reference.
func (s Store) CollectBrowserObservations(ctx context.Context, before time.Time) (int, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT o.id,o.screenshot_sha256 FROM browser_observations o JOIN tasks t ON t.id=o.task_id
		WHERE t.status IN ('completed','failed','cancelled') AND o.captured_at<$1
		AND NOT EXISTS (SELECT 1 FROM evidence_snapshots e WHERE e.source_browser_observation_id=o.id)
		ORDER BY o.captured_at,o.id LIMIT 500 FOR UPDATE OF o SKIP LOCKED`, before)
	if err != nil {
		return 0, err
	}
	type candidate struct {
		id   string
		hash *string
	}
	items := []candidate{}
	for rows.Next() {
		var item candidate
		if err := rows.Scan(&item.id, &item.hash); err != nil {
			rows.Close()
			return 0, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return 0, err
	}
	rows.Close()
	for _, item := range items {
		if _, err := tx.Exec(ctx, `DELETE FROM browser_observations WHERE id=$1`, item.id); err != nil {
			return 0, err
		}
		if item.hash != nil {
			if _, err := tx.Exec(ctx, `UPDATE blobs SET browser_refs=browser_refs-1,orphaned_at=CASE WHEN browser_refs=1 AND traffic_refs=0 AND evidence_refs=0 THEN now() ELSE orphaned_at END WHERE sha256=$1`, *item.hash); err != nil {
				return 0, err
			}
		}
	}
	return len(items), tx.Commit(ctx)
}
