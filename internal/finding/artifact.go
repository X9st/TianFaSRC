package finding

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"

	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
)

type Artifact struct {
	ID         string          `json:"id"`
	TaskID     string          `json:"task_id"`
	Kind       string          `json:"kind"`
	MediaType  string          `json:"media_type"`
	SizeBytes  int64           `json:"size_bytes"`
	SHA256     string          `json:"sha256"`
	Metadata   json.RawMessage `json:"metadata"`
	ToolCallID *string         `json:"tool_call_id,omitempty"`
	CapturedAt time.Time       `json:"captured_at"`
	BindingID  string          `json:"binding_id"`
	Role       string          `json:"role"`
	Note       string          `json:"note"`
	Position   int             `json:"position"`
}

// ArtifactInput binds either a recorded tool call's output or caller supplied
// bytes. Supplying both is rejected: an artifact has exactly one source.
type ArtifactInput struct {
	ToolCallID    string `json:"tool_call_id,omitempty"`
	Kind          string `json:"kind,omitempty"`
	MediaType     string `json:"media_type,omitempty"`
	ContentBase64 string `json:"content_base64,omitempty"`
	Role          string `json:"role,omitempty"`
	Note          string `json:"note,omitempty"`
}

func (s Store) BindArtifact(ctx context.Context, orgID, actorID, findingID string, input ArtifactInput) (Artifact, error) {
	if input.Role == "" {
		input.Role = "supporting"
	}
	switch input.Role {
	case "baseline", "proof", "verification", "supporting":
	default:
		return Artifact{}, task.ErrInvalid
	}
	if len(input.Note) > 4000 {
		return Artifact{}, task.ErrInvalid
	}
	if (input.ToolCallID == "") == (input.ContentBase64 == "") {
		return Artifact{}, task.ErrInvalid
	}
	content, kind, mediaType, toolCallID, err := s.artifactContent(ctx, orgID, input)
	if err != nil {
		return Artifact{}, err
	}
	hash, err := s.Blobs.Put(ctx, content)
	if err != nil {
		return Artifact{}, err
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Artifact{}, err
	}
	defer tx.Rollback(ctx)
	var taskID string
	if err := tx.QueryRow(ctx, `SELECT task_id FROM findings WHERE id=$1 AND organization_id=$2 FOR UPDATE`, findingID, orgID).Scan(&taskID); errors.Is(err, pgx.ErrNoRows) {
		return Artifact{}, task.ErrNotFound
	} else if err != nil {
		return Artifact{}, err
	}
	item := Artifact{ID: identity.NewID(), TaskID: taskID, Kind: kind, MediaType: mediaType, SizeBytes: int64(len(content)), SHA256: hash, ToolCallID: toolCallID, CapturedAt: time.Now().UTC(), Role: input.Role, Note: input.Note, Metadata: json.RawMessage(`{}`)}
	if _, err := tx.Exec(ctx, `INSERT INTO blobs(sha256,size_bytes,evidence_refs) VALUES($1,$2,1) ON CONFLICT(sha256) DO UPDATE SET evidence_refs=blobs.evidence_refs+1,orphaned_at=NULL`, hash, len(content)); err != nil {
		return Artifact{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO evidence_artifacts(id,organization_id,task_id,tool_call_id,kind,media_type,size_bytes,sha256,metadata,captured_at,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, item.ID, orgID, taskID, toolCallID, item.Kind, item.MediaType, item.SizeBytes, item.SHA256, item.Metadata, item.CapturedAt, actorID); err != nil {
		return Artifact{}, err
	}
	var position int
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(position),-1)+1 FROM artifact_bindings WHERE finding_id=$1`, findingID).Scan(&position); err != nil {
		return Artifact{}, err
	}
	item.BindingID = identity.NewID()
	item.Position = position
	if _, err := tx.Exec(ctx, `INSERT INTO artifact_bindings(id,finding_id,artifact_id,role,note,position) VALUES($1,$2,$3,$4,$5,$6)`, item.BindingID, findingID, item.ID, item.Role, item.Note, position); err != nil {
		return Artifact{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE findings SET evidence_version=evidence_version+1,version=version+1,updated_at=now() WHERE id=$1`, findingID); err != nil {
		return Artifact{}, err
	}
	if err := audit(ctx, tx, orgID, actorID, "artifact.bound", "finding", findingID, map[string]any{"artifact_id": item.ID, "kind": item.Kind, "sha256": item.SHA256}); err != nil {
		return Artifact{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload) VALUES($1,$2,$3,'artifact.bound',$4)`, identity.NewID(), orgID, taskID, map[string]any{"finding_id": findingID, "artifact_id": item.ID}); err != nil {
		return Artifact{}, err
	}
	return item, tx.Commit(ctx)
}

func (s Store) artifactContent(ctx context.Context, orgID string, input ArtifactInput) ([]byte, string, string, *string, error) {
	if input.ToolCallID != "" {
		var output []byte
		var name, status, taskID string
		err := s.Pool.QueryRow(ctx, `SELECT output,name,status,task_id FROM tool_calls WHERE id=$1 AND organization_id=$2`, input.ToolCallID, orgID).Scan(&output, &name, &status, &taskID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, "", "", nil, task.ErrNotFound
		}
		if err != nil {
			return nil, "", "", nil, err
		}
		if status != "succeeded" || len(output) == 0 {
			return nil, "", "", nil, task.ErrConflict
		}
		return output, "command_output", "application/json", &input.ToolCallID, nil
	}
	if input.Kind != "command_output" && input.Kind != "file" && input.Kind != "log" {
		return nil, "", "", nil, task.ErrInvalid
	}
	if input.MediaType == "" {
		return nil, "", "", nil, task.ErrInvalid
	}
	content, err := base64.StdEncoding.DecodeString(input.ContentBase64)
	if err != nil || len(content) == 0 || len(content) > 8<<20 {
		return nil, "", "", nil, task.ErrInvalid
	}
	return content, input.Kind, input.MediaType, nil, nil
}

func (s Store) Artifacts(ctx context.Context, orgID, findingID string) ([]Artifact, error) {
	rows, err := s.Pool.Query(ctx, `SELECT a.id,a.task_id,a.kind,a.media_type,a.size_bytes,a.sha256,a.metadata,a.tool_call_id,a.captured_at,b.id,b.role,b.note,b.position FROM artifact_bindings b JOIN evidence_artifacts a ON a.id=b.artifact_id JOIN findings f ON f.id=b.finding_id WHERE b.finding_id=$1 AND f.organization_id=$2 ORDER BY b.position,b.id`, findingID, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Artifact{}
	for rows.Next() {
		var item Artifact
		if err := rows.Scan(&item.ID, &item.TaskID, &item.Kind, &item.MediaType, &item.SizeBytes, &item.SHA256, &item.Metadata, &item.ToolCallID, &item.CapturedAt, &item.BindingID, &item.Role, &item.Note, &item.Position); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// ReadArtifact returns the stored bytes after re-hashing them. A blob whose
// content no longer matches its identifier is corruption, not a stale cache.
func (s Store) ReadArtifact(ctx context.Context, orgID, artifactID string) ([]byte, Artifact, error) {
	var item Artifact
	err := s.Pool.QueryRow(ctx, `SELECT id,task_id,kind,media_type,size_bytes,sha256,metadata,tool_call_id,captured_at FROM evidence_artifacts WHERE id=$1 AND organization_id=$2`, artifactID, orgID).Scan(&item.ID, &item.TaskID, &item.Kind, &item.MediaType, &item.SizeBytes, &item.SHA256, &item.Metadata, &item.ToolCallID, &item.CapturedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, Artifact{}, task.ErrNotFound
	}
	if err != nil {
		return nil, Artifact{}, err
	}
	content, err := s.Blobs.Read(ctx, item.SHA256)
	if err != nil {
		return nil, Artifact{}, err
	}
	sum := sha256.Sum256(content)
	if hex.EncodeToString(sum[:]) != item.SHA256 || int64(len(content)) != item.SizeBytes {
		return nil, Artifact{}, blob.ErrCorrupt
	}
	return content, item, nil
}
