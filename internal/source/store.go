package source

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const MaxArchive = 10 << 20
const maxFile = 1 << 20
const maxTotal = 30 << 20

type Store struct{ Pool *pgxpool.Pool }
type Snapshot struct {
	ID            string    `json:"id"`
	TaskID        string    `json:"task_id"`
	Label         string    `json:"label"`
	ArchiveSHA256 string    `json:"archive_sha256"`
	FileCount     int       `json:"file_count"`
	TotalBytes    int64     `json:"total_bytes"`
	CreatedAt     time.Time `json:"created_at"`
}
type File struct {
	Path      string `json:"path"`
	Language  string `json:"language"`
	SHA256    string `json:"sha256"`
	LineCount int    `json:"line_count"`
}
type Hit struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Excerpt string `json:"excerpt"`
	SHA256  string `json:"sha256"`
}
type indexedFile struct {
	File
	Content []byte
}

func digest(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func validID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i, c := range value {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F') {
			return false
		}
	}
	return true
}

func safePath(p string) bool {
	if p == "" || len(p) > 512 || strings.ContainsAny(p, "\\\x00\r\n") || strings.HasPrefix(p, "/") || strings.Contains(p, ":") || !utf8.ValidString(p) {
		return false
	}
	for _, segment := range strings.Split(p, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	return true
}

func language(p string) string {
	switch strings.ToLower(path.Ext(p)) {
	case ".go":
		return "go"
	case ".ts", ".tsx", ".js", ".jsx":
		return "typescript"
	case ".java":
		return "java"
	case ".py":
		return "python"
	}
	return ""
}

func excluded(p string) bool {
	for _, part := range strings.Split(p, "/") {
		switch strings.ToLower(part) {
		case ".git", "node_modules", "vendor", "dist", "build", "target", "__pycache__":
			return true
		}
	}
	return false
}

func parseArchive(data []byte) ([]indexedFile, int64, error) {
	if len(data) == 0 || len(data) > MaxArchive {
		return nil, 0, task.ErrInvalid
	}
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(archive.File) > 2000 {
		return nil, 0, task.ErrInvalid
	}
	result := make([]indexedFile, 0)
	seen := map[string]bool{}
	var total int64
	for _, entry := range archive.File {
		name := entry.Name
		if strings.HasSuffix(name, "/") {
			name = strings.TrimSuffix(name, "/")
		}
		if !safePath(name) || seen[name] || entry.Mode()&os.ModeType != 0 && !entry.FileInfo().IsDir() {
			return nil, 0, task.ErrInvalid
		}
		seen[name] = true
		if entry.FileInfo().IsDir() || language(name) == "" || excluded(name) {
			continue
		}
		if entry.UncompressedSize64 > maxFile || total+int64(entry.UncompressedSize64) > maxTotal {
			return nil, 0, task.ErrInvalid
		}
		reader, err := entry.Open()
		if err != nil {
			return nil, 0, task.ErrInvalid
		}
		content, readErr := io.ReadAll(io.LimitReader(reader, maxFile+1))
		closeErr := reader.Close()
		if readErr != nil || closeErr != nil || len(content) > maxFile || !utf8.Valid(content) || bytes.IndexByte(content, 0) >= 0 {
			return nil, 0, task.ErrInvalid
		}
		total += int64(len(content))
		if total > maxTotal {
			return nil, 0, task.ErrInvalid
		}
		lines := bytes.Count(content, []byte{'\n'}) + 1
		if lines > 50000 {
			return nil, 0, task.ErrInvalid
		}
		result = append(result, indexedFile{File: File{Path: name, Language: language(name), SHA256: digest(content), LineCount: lines}, Content: content})
	}
	if len(result) == 0 || total == 0 {
		return nil, 0, task.ErrInvalid
	}
	return result, total, nil
}

func (s Store) InstallZIP(ctx context.Context, orgID, taskID, actorID, label string, data []byte) (Snapshot, error) {
	label = strings.TrimSpace(label)
	if label == "" || len(label) > 120 || !utf8.ValidString(label) || strings.ContainsAny(label, "\x00\r\n") {
		return Snapshot{}, task.ErrInvalid
	}
	files, total, err := parseArchive(data)
	if err != nil {
		return Snapshot{}, err
	}
	if _, err = (task.Store{Pool: s.Pool}).Get(ctx, orgID, taskID); err != nil {
		return Snapshot{}, err
	}
	item := Snapshot{ID: identity.NewID(), TaskID: taskID, Label: label, ArchiveSHA256: digest(data), FileCount: len(files), TotalBytes: total}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	defer tx.Rollback(ctx)
	err = tx.QueryRow(ctx, `INSERT INTO source_snapshots(id,organization_id,task_id,label,archive_sha256,file_count,total_bytes,created_by) VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING created_at`, item.ID, orgID, taskID, label, item.ArchiveSHA256, item.FileCount, item.TotalBytes, actorID).Scan(&item.CreatedAt)
	if err != nil {
		var dbErr *pgconn.PgError
		if errors.As(err, &dbErr) && dbErr.Code == "23505" {
			return Snapshot{}, task.ErrConflict
		}
		return Snapshot{}, err
	}
	for _, file := range files {
		if _, err = tx.Exec(ctx, `INSERT INTO source_files(snapshot_id,path,language,content,sha256,line_count) VALUES($1,$2,$3,$4,$5,$6)`, item.ID, file.Path, file.Language, file.Content, file.SHA256, file.LineCount); err != nil {
			return Snapshot{}, err
		}
	}
	if _, err = tx.Exec(ctx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id,detail) VALUES($1,$2,$3,'source.snapshot_imported','source_snapshot',$4,$5)`, identity.NewID(), orgID, actorID, item.ID, map[string]any{"task_id": taskID, "files": item.FileCount, "sha256": item.ArchiveSHA256}); err != nil {
		return Snapshot{}, err
	}
	if err = tx.Commit(ctx); err != nil {
		return Snapshot{}, err
	}
	return item, nil
}

func (s Store) List(ctx context.Context, orgID, taskID string) ([]Snapshot, error) {
	if _, err := (task.Store{Pool: s.Pool}).Get(ctx, orgID, taskID); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT id,task_id,label,archive_sha256,file_count,total_bytes,created_at FROM source_snapshots WHERE organization_id=$1 AND task_id=$2 ORDER BY created_at DESC,id DESC LIMIT 100`, orgID, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Snapshot{}
	for rows.Next() {
		var item Snapshot
		if err = rows.Scan(&item.ID, &item.TaskID, &item.Label, &item.ArchiveSHA256, &item.FileCount, &item.TotalBytes, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s Store) Files(ctx context.Context, orgID, taskID, snapshotID string) ([]File, error) {
	if !validID(snapshotID) {
		return nil, task.ErrInvalid
	}
	rows, err := s.Pool.Query(ctx, `SELECT f.path,f.language,f.sha256,f.line_count FROM source_files f JOIN source_snapshots s ON s.id=f.snapshot_id WHERE s.id=$1 AND s.organization_id=$2 AND s.task_id=$3 ORDER BY f.path`, snapshotID, orgID, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	files := []File{}
	for rows.Next() {
		var file File
		if err = rows.Scan(&file.Path, &file.Language, &file.SHA256, &file.LineCount); err != nil {
			return nil, err
		}
		files = append(files, file)
	}
	return files, rows.Err()
}

func (s Store) Search(ctx context.Context, orgID, taskID, snapshotID, query string, limit int) ([]Hit, error) {
	if !validID(snapshotID) || query == "" || len(query) > 120 || limit < 1 || limit > 30 {
		return nil, task.ErrInvalid
	}
	rows, err := s.Pool.Query(ctx, `SELECT f.path,f.sha256,f.content FROM source_files f JOIN source_snapshots s ON s.id=f.snapshot_id WHERE s.id=$1 AND s.organization_id=$2 AND s.task_id=$3 ORDER BY f.path`, snapshotID, orgID, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	hits := []Hit{}
	for rows.Next() {
		var name, hash string
		var body []byte
		if err = rows.Scan(&name, &hash, &body); err != nil {
			return nil, err
		}
		for i, line := range strings.Split(string(body), "\n") {
			if !strings.Contains(line, query) {
				continue
			}
			excerpt := []rune(strings.TrimSpace(line))
			if len(excerpt) > 240 {
				excerpt = excerpt[:240]
			}
			hits = append(hits, Hit{Path: name, Line: i + 1, Excerpt: string(excerpt), SHA256: hash})
			if len(hits) >= limit {
				break
			}
		}
		if len(hits) >= limit {
			break
		}
	}
	return hits, rows.Err()
}

func (s Store) Content(ctx context.Context, orgID, taskID, snapshotID, filePath string) (File, []byte, error) {
	if !validID(snapshotID) || !safePath(filePath) {
		return File{}, nil, task.ErrInvalid
	}
	var file File
	var content []byte
	err := s.Pool.QueryRow(ctx, `SELECT f.path,f.language,f.sha256,f.line_count,f.content FROM source_files f JOIN source_snapshots s ON s.id=f.snapshot_id WHERE s.id=$1 AND s.organization_id=$2 AND s.task_id=$3 AND f.path=$4`, snapshotID, orgID, taskID, filePath).Scan(&file.Path, &file.Language, &file.SHA256, &file.LineCount, &content)
	if errors.Is(err, pgx.ErrNoRows) {
		return File{}, nil, task.ErrNotFound
	}
	return file, content, err
}
