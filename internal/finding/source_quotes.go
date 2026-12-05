package finding

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
)

type SourceQuoteInput struct {
	SnapshotID string `json:"snapshot_id"`
	Path       string `json:"path"`
	StartLine  int    `json:"start_line"`
	EndLine    int    `json:"end_line"`
	Note       string `json:"note"`
}
type SourceQuote struct {
	ID            string    `json:"id"`
	FindingID     string    `json:"finding_id"`
	SnapshotID    string    `json:"snapshot_id"`
	Path          string    `json:"path"`
	StartLine     int       `json:"start_line"`
	EndLine       int       `json:"end_line"`
	FileSHA256    string    `json:"file_sha256"`
	ExcerptSHA256 string    `json:"excerpt_sha256"`
	Excerpt       string    `json:"excerpt"`
	Note          string    `json:"note"`
	CreatedAt     time.Time `json:"created_at"`
}

func quoteHash(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func validQuoteID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i, c := range value {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
			return false
		}
	}
	return true
}
func validQuotePath(value string) bool {
	if value == "" || len(value) > 512 || !utf8.ValidString(value) || strings.ContainsAny(value, "\\\x00\r\n") || strings.HasPrefix(value, "/") || strings.Contains(value, ":") {
		return false
	}
	for _, segment := range strings.Split(value, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}
func validQuote(input SourceQuoteInput) bool {
	return validQuoteID(input.SnapshotID) && validQuotePath(input.Path) && input.StartLine >= 1 && input.EndLine >= input.StartLine && input.EndLine-input.StartLine < 200 && len(input.Note) <= 4000
}

func (s Store) BindSourceQuote(ctx context.Context, orgID, actorID, findingID string, input SourceQuoteInput) (SourceQuote, error) {
	if !validQuoteID(findingID) || !validQuote(input) {
		return SourceQuote{}, task.ErrInvalid
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return SourceQuote{}, err
	}
	defer tx.Rollback(ctx)
	var taskID string
	err = tx.QueryRow(ctx, `SELECT task_id FROM findings WHERE id=$1 AND organization_id=$2 FOR UPDATE`, findingID, orgID).Scan(&taskID)
	if errors.Is(err, pgx.ErrNoRows) {
		return SourceQuote{}, task.ErrNotFound
	}
	if err != nil {
		return SourceQuote{}, err
	}
	var existingID string
	err = tx.QueryRow(ctx, `SELECT id FROM finding_source_quotes WHERE finding_id=$1 AND snapshot_id=$2 AND path=$3 AND start_line=$4 AND end_line=$5`, findingID, input.SnapshotID, input.Path, input.StartLine, input.EndLine).Scan(&existingID)
	if err == nil {
		if err = tx.Commit(ctx); err != nil {
			return SourceQuote{}, err
		}
		return s.sourceQuoteByID(ctx, orgID, existingID)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return SourceQuote{}, err
	}
	var count int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM finding_source_quotes WHERE finding_id=$1`, findingID).Scan(&count); err != nil {
		return SourceQuote{}, err
	}
	if count >= 100 {
		return SourceQuote{}, task.ErrInvalid
	}
	var content []byte
	var fileHash string
	err = tx.QueryRow(ctx, `SELECT f.content,f.sha256 FROM source_files f JOIN source_snapshots snap ON snap.id=f.snapshot_id WHERE snap.id=$1 AND snap.organization_id=$2 AND snap.task_id=$3 AND f.path=$4 FOR SHARE OF f,snap`, input.SnapshotID, orgID, taskID, input.Path).Scan(&content, &fileHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return SourceQuote{}, task.ErrNotFound
	}
	if err != nil {
		return SourceQuote{}, err
	}
	if quoteHash(content) != fileHash {
		return SourceQuote{}, errors.New("source file integrity check failed")
	}
	lines := strings.Split(string(content), "\n")
	if input.EndLine > len(lines) {
		return SourceQuote{}, task.ErrInvalid
	}
	excerpt := strings.Join(lines[input.StartLine-1:input.EndLine], "\n")
	if len(excerpt) == 0 || len(excerpt) > 32768 {
		return SourceQuote{}, task.ErrInvalid
	}
	item := SourceQuote{ID: identity.NewID(), FindingID: findingID, SnapshotID: input.SnapshotID, Path: input.Path, StartLine: input.StartLine, EndLine: input.EndLine, FileSHA256: fileHash, ExcerptSHA256: quoteHash([]byte(excerpt)), Excerpt: excerpt, Note: input.Note}
	err = tx.QueryRow(ctx, `INSERT INTO finding_source_quotes(id,finding_id,organization_id,task_id,snapshot_id,path,start_line,end_line,file_sha256,excerpt_sha256,excerpt,note,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13) RETURNING created_at`, item.ID, findingID, orgID, taskID, item.SnapshotID, item.Path, item.StartLine, item.EndLine, item.FileSHA256, item.ExcerptSHA256, item.Excerpt, item.Note, actorID).Scan(&item.CreatedAt)
	if err != nil {
		return SourceQuote{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE findings SET evidence_version=evidence_version+1,version=version+1,updated_at=now() WHERE id=$1`, findingID); err != nil {
		return SourceQuote{}, err
	}
	if err = audit(ctx, tx, orgID, actorID, "source_quote.bound", "finding", findingID, map[string]any{"quote_id": item.ID, "snapshot_id": item.SnapshotID, "path": item.Path, "start_line": item.StartLine, "end_line": item.EndLine}); err != nil {
		return SourceQuote{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload) VALUES($1,$2,$3,'evidence.bound',$4)`, identity.NewID(), orgID, taskID, map[string]any{"finding_id": findingID, "source_quote_id": item.ID}); err != nil {
		return SourceQuote{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return SourceQuote{}, err
	}
	return item, nil
}

func (s Store) sourceQuoteByID(ctx context.Context, orgID, id string) (SourceQuote, error) {
	var item SourceQuote
	var currentHash string
	var currentContent []byte
	err := s.Pool.QueryRow(ctx, `SELECT q.id,q.finding_id,q.snapshot_id,q.path,q.start_line,q.end_line,q.file_sha256,q.excerpt_sha256,q.excerpt,q.note,q.created_at,f.sha256,f.content FROM finding_source_quotes q JOIN source_files f ON f.snapshot_id=q.snapshot_id AND f.path=q.path WHERE q.id=$1 AND q.organization_id=$2`, id, orgID).Scan(&item.ID, &item.FindingID, &item.SnapshotID, &item.Path, &item.StartLine, &item.EndLine, &item.FileSHA256, &item.ExcerptSHA256, &item.Excerpt, &item.Note, &item.CreatedAt, &currentHash, &currentContent)
	if errors.Is(err, pgx.ErrNoRows) {
		return SourceQuote{}, task.ErrNotFound
	}
	if err != nil {
		return SourceQuote{}, err
	}
	if currentHash != item.FileSHA256 || quoteHash(currentContent) != item.FileSHA256 || quoteHash([]byte(item.Excerpt)) != item.ExcerptSHA256 {
		return SourceQuote{}, errors.New("source quote integrity check failed")
	}
	lines := strings.Split(string(currentContent), "\n")
	if item.EndLine > len(lines) || strings.Join(lines[item.StartLine-1:item.EndLine], "\n") != item.Excerpt {
		return SourceQuote{}, errors.New("source quote lines changed")
	}
	return item, nil
}

func (s Store) SourceQuotes(ctx context.Context, orgID, findingID string) ([]SourceQuote, error) {
	if !validQuoteID(findingID) {
		return nil, task.ErrInvalid
	}
	var exists bool
	if err := s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM findings WHERE id=$1 AND organization_id=$2)`, findingID, orgID).Scan(&exists); err != nil {
		return nil, err
	}
	if !exists {
		return nil, task.ErrNotFound
	}
	rows, err := s.Pool.Query(ctx, `SELECT id FROM finding_source_quotes WHERE finding_id=$1 AND organization_id=$2 ORDER BY created_at,id`, findingID, orgID)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	items := make([]SourceQuote, 0, len(ids))
	for _, id := range ids {
		item, err := s.sourceQuoteByID(ctx, orgID, id)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}
