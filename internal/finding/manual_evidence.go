package finding

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

// ManualEvidence is operator-supplied proof for a finding that has no captured
// traffic: a pasted request/response pair (typically from curl) that the
// reviewer can inspect the same way as recorded evidence.
type ManualEvidence struct {
	Method   string `json:"method"`
	URL      string `json:"url"`
	Status   int    `json:"status"`
	Title    string `json:"title"`
	Request  string `json:"request"`
	Response string `json:"response"`
}

const manualEvidenceLimit = 512 << 10

// BindManual stores the pasted pair as a content-addressed snapshot and binds it
// to the finding. Without this path an operator-confirmed bug can never satisfy
// the "at least one proof binding" rule and stays draft forever.
func (s Store) BindManual(ctx context.Context, orgID, actorID, findingID, role, note string, in ManualEvidence) (Evidence, error) {
	switch role {
	case "baseline", "proof", "verification", "supporting":
	default:
		return Evidence{}, task.ErrInvalid
	}
	if len(note) > 4000 || len(in.Request) > manualEvidenceLimit || len(in.Response) > manualEvidenceLimit {
		return Evidence{}, task.ErrInvalid
	}
	url := strings.TrimSpace(in.URL)
	if url == "" || !strings.HasPrefix(url, "http") || strings.TrimSpace(in.Response) == "" {
		return Evidence{}, task.ErrInvalid
	}
	method := strings.ToUpper(strings.TrimSpace(in.Method))
	if method == "" {
		method = "GET"
	}

	requestHash := ""
	if strings.TrimSpace(in.Request) != "" {
		hash, err := s.Blobs.Put(ctx, []byte(in.Request))
		if err != nil {
			return Evidence{}, err
		}
		requestHash = hash
	}
	responseHash, err := s.Blobs.Put(ctx, []byte(in.Response))
	if err != nil {
		return Evidence{}, err
	}

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Evidence{}, err
	}
	defer tx.Rollback(ctx)
	var taskID string
	if err := tx.QueryRow(ctx, `SELECT task_id FROM findings WHERE id=$1 AND organization_id=$2 FOR UPDATE`, findingID, orgID).Scan(&taskID); errors.Is(err, pgx.ErrNoRows) {
		return Evidence{}, task.ErrNotFound
	} else if err != nil {
		return Evidence{}, err
	}

	metadata, err := json.Marshal(map[string]any{
		"kind":           "manual",
		"method":         method,
		"url":            url,
		"status_code":    in.Status,
		"title":          strings.TrimSpace(in.Title),
		"source":         "operator",
		"request_bytes":  len(in.Request),
		"response_bytes": len(in.Response),
	})
	if err != nil {
		return Evidence{}, err
	}
	// Blob rows must exist before the snapshot: request_sha256/response_sha256
	// are foreign keys into blobs.
	for hash, size := range map[string]int{requestHash: len(in.Request), responseHash: len(in.Response)} {
		if hash == "" {
			continue
		}
		if _, err := tx.Exec(ctx, `INSERT INTO blobs(sha256,size_bytes,evidence_refs) VALUES($1,$2,1)
ON CONFLICT (sha256) DO UPDATE SET evidence_refs=blobs.evidence_refs+1,orphaned_at=NULL`, hash, size); err != nil {
			return Evidence{}, err
		}
	}

	snapshotID := identity.NewID()
	var requestRef any
	if requestHash != "" {
		requestRef = requestHash
	}
	if _, err := tx.Exec(ctx, `INSERT INTO evidence_snapshots(id,organization_id,task_id,metadata,request_headers,response_headers,request_sha256,response_sha256,captured_at)
VALUES($1,$2,$3,$4,'{}'::jsonb,'{}'::jsonb,$5,$6,$7)`, snapshotID, orgID, taskID, metadata, requestRef, responseHash, time.Now().UTC()); err != nil {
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
	if err := audit(ctx, tx, orgID, actorID, "evidence.bound_manual", "finding", findingID, map[string]any{"binding_id": bindingID, "url": url, "role": role}); err != nil {
		return Evidence{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload) VALUES($1,$2,$3,'evidence.bound',$4)`, identity.NewID(), orgID, taskID, map[string]any{"finding_id": findingID, "binding_id": bindingID, "source": "manual"}); err != nil {
		return Evidence{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Evidence{}, err
	}
	return s.evidenceByID(ctx, orgID, bindingID, false)
}
