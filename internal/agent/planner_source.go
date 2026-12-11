package agent

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/X9st/TianFaSRC/internal/source"
	"github.com/X9st/TianFaSRC/internal/task"
)

// plannerSourceWindow caps how many lines one source.read call returns so a
// Planner round cannot blow up its context on a generated bundle.
const plannerSourceWindow = 120

// plannerSourceBytes caps the payload of one source.read response.
const plannerSourceBytes = 32 << 10

// latestSnapshot resolves the snapshot a Planner query should target. An empty
// id means "the newest snapshot of this task", which keeps the tool usable
// without forcing the Planner to know snapshot ids.
func (p plannerTools) latestSnapshot(ctx context.Context, snapshotID string) (string, error) {
	if id := strings.TrimSpace(snapshotID); id != "" {
		return id, nil
	}
	items, err := (source.Store{Pool: p.Pool}).List(ctx, p.OrgID, p.TaskID)
	if err != nil {
		return "", err
	}
	if len(items) == 0 {
		return "", nil
	}
	return items[0].ID, nil
}

func (p plannerTools) sourceSearch(ctx context.Context, snapshotID, query string, limit int) (string, error) {
	query = strings.TrimSpace(query)
	if query == "" || len(query) > 120 {
		return "", task.ErrInvalid
	}
	id, err := p.latestSnapshot(ctx, snapshotID)
	if err != nil {
		return "", err
	}
	if id == "" {
		encoded, _ := json.Marshal(map[string]any{"snapshot_id": "", "query": query, "hits": []any{}, "note": "本任务还没有源码快照"})
		return string(encoded), nil
	}
	hits, err := (source.Store{Pool: p.Pool}).Search(ctx, p.OrgID, p.TaskID, id, query, limit)
	if err != nil {
		return "", err
	}
	encoded, _ := json.Marshal(map[string]any{"snapshot_id": id, "query": query, "hits": hits, "count": len(hits)})
	return string(encoded), nil
}

func (p plannerTools) sourceRead(ctx context.Context, snapshotID, path string, startLine, endLine int) (string, error) {
	path = strings.TrimSpace(path)
	if path == "" || len(path) > 512 {
		return "", task.ErrInvalid
	}
	id, err := p.latestSnapshot(ctx, snapshotID)
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", task.ErrNotFound
	}
	file, body, err := (source.Store{Pool: p.Pool}).Content(ctx, p.OrgID, p.TaskID, id, path)
	if err != nil {
		return "", err
	}
	lines := strings.Split(string(body), "\n")
	start, end, truncated, selected, ok := sourceWindow(lines, startLine, endLine)
	if !ok {
		return "", task.ErrInvalid
	}
	encoded, _ := json.Marshal(map[string]any{
		"snapshot_id": id, "path": file.Path, "language": file.Language, "sha256": file.SHA256,
		"total_lines": file.LineCount, "start_line": start, "end_line": end,
		"truncated": truncated, "lines": selected,
	})
	return string(encoded), nil
}

// sourceWindow clamps a requested line range to the file, the per-call line
// window and the byte budget. It returns the effective range plus the selected
// lines; ok is false when start_line points past the end of the file.
func sourceWindow(lines []string, startLine, endLine int) (int, int, bool, []map[string]any, bool) {
	if startLine <= 0 {
		startLine = 1
	}
	if startLine > len(lines) {
		return 0, 0, false, nil, false
	}
	if endLine <= 0 || endLine > len(lines) {
		endLine = len(lines)
	}
	if endLine < startLine {
		endLine = startLine
	}
	if endLine-startLine+1 > plannerSourceWindow {
		endLine = startLine + plannerSourceWindow - 1
	}
	truncated := endLine < len(lines)
	selected := make([]map[string]any, 0, endLine-startLine+1)
	size := 0
	for i := startLine; i <= endLine; i++ {
		text := lines[i-1]
		if size+len(text) > plannerSourceBytes && len(selected) > 0 {
			endLine = i - 1
			truncated = true
			break
		}
		size += len(text)
		selected = append(selected, map[string]any{"line": i, "text": text})
	}
	return startLine, endLine, truncated, selected, true
}
