package source

import (
	"context"
	"errors"
	"sort"

	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
)

type FileChange struct {
	Path         string `json:"path"`
	BeforeSHA256 string `json:"before_sha256,omitempty"`
	AfterSHA256  string `json:"after_sha256,omitempty"`
}
type Diff struct {
	FromSnapshotID string       `json:"from_snapshot_id"`
	ToSnapshotID   string       `json:"to_snapshot_id"`
	AddedCount     int          `json:"added_count"`
	RemovedCount   int          `json:"removed_count"`
	ChangedCount   int          `json:"changed_count"`
	Added          []FileChange `json:"added"`
	Removed        []FileChange `json:"removed"`
	Changed        []FileChange `json:"changed"`
	UnchangedCount int          `json:"unchanged_count"`
	Truncated      bool         `json:"truncated"`
}

func compareFiles(fromID, toID string, from, to []File) Diff {
	result := Diff{FromSnapshotID: fromID, ToSnapshotID: toID, Added: []FileChange{}, Removed: []FileChange{}, Changed: []FileChange{}}
	before := map[string]string{}
	after := map[string]string{}
	for _, file := range from {
		before[file.Path] = file.SHA256
	}
	for _, file := range to {
		after[file.Path] = file.SHA256
	}
	paths := make([]string, 0, len(before)+len(after))
	seen := map[string]bool{}
	for name := range before {
		paths = append(paths, name)
		seen[name] = true
	}
	for name := range after {
		if !seen[name] {
			paths = append(paths, name)
		}
	}
	sort.Strings(paths)
	for _, name := range paths {
		old, hadOld := before[name]
		now, hasNow := after[name]
		switch {
		case !hadOld:
			result.Added = append(result.Added, FileChange{Path: name, AfterSHA256: now})
		case !hasNow:
			result.Removed = append(result.Removed, FileChange{Path: name, BeforeSHA256: old})
		case old != now:
			result.Changed = append(result.Changed, FileChange{Path: name, BeforeSHA256: old, AfterSHA256: now})
		default:
			result.UnchangedCount++
		}
	}
	result.AddedCount, result.RemovedCount, result.ChangedCount = len(result.Added), len(result.Removed), len(result.Changed)
	return result
}

func (s Store) Diff(ctx context.Context, orgID, taskID, fromID, toID string) (Diff, error) {
	if !validID(fromID) || !validID(toID) || fromID == toID {
		return Diff{}, task.ErrInvalid
	}
	for _, id := range []string{fromID, toID} {
		var exists string
		err := s.Pool.QueryRow(ctx, `SELECT id FROM source_snapshots WHERE id=$1 AND organization_id=$2 AND task_id=$3`, id, orgID, taskID).Scan(&exists)
		if errors.Is(err, pgx.ErrNoRows) {
			return Diff{}, task.ErrNotFound
		}
		if err != nil {
			return Diff{}, err
		}
	}
	before, err := s.Files(ctx, orgID, taskID, fromID)
	if err != nil {
		return Diff{}, err
	}
	after, err := s.Files(ctx, orgID, taskID, toID)
	if err != nil {
		return Diff{}, err
	}
	return compareFiles(fromID, toID, before, after), nil
}
