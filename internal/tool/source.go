package tool

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/X9st/TianFaSRC/internal/source"
	"github.com/X9st/TianFaSRC/internal/task"
)

type sourceSearchInput struct {
	SnapshotID string `json:"snapshot_id"`
	Query      string `json:"query"`
	Limit      int    `json:"limit,omitempty"`
}
type sourceReadInput struct {
	SnapshotID string `json:"snapshot_id"`
	Path       string `json:"path"`
	StartLine  int    `json:"start_line"`
	EndLine    int    `json:"end_line"`
}
type sourceOutlineInput struct {
	SnapshotID string `json:"snapshot_id"`
	Path       string `json:"path"`
}
type sourceDiffInput struct {
	FromSnapshotID string `json:"from_snapshot_id"`
	ToSnapshotID   string `json:"to_snapshot_id"`
}

func validateSourceSearch(raw json.RawMessage) (sourceSearchInput, error) {
	var v sourceSearchInput
	if err := decodeStrict(raw, &v); err != nil {
		return v, task.ErrInvalid
	}
	if !uuidLike(v.SnapshotID) || v.Query == "" || len(v.Query) > 120 || strings.ContainsAny(v.Query, "\x00\r\n") || v.Limit < 0 || v.Limit > 30 {
		return v, task.ErrInvalid
	}
	if v.Limit == 0 {
		v.Limit = 20
	}
	return v, nil
}
func validateSourceRead(raw json.RawMessage) (sourceReadInput, error) {
	var v sourceReadInput
	if err := decodeStrict(raw, &v); err != nil {
		return v, task.ErrInvalid
	}
	if !uuidLike(v.SnapshotID) || v.Path == "" || v.StartLine < 1 || v.EndLine < v.StartLine || v.EndLine-v.StartLine >= 200 {
		return v, task.ErrInvalid
	}
	return v, nil
}
func validateSourceOutline(raw json.RawMessage) (sourceOutlineInput, error) {
	var v sourceOutlineInput
	if err := decodeStrict(raw, &v); err != nil || !uuidLike(v.SnapshotID) || v.Path == "" {
		return v, task.ErrInvalid
	}
	return v, nil
}
func validateSourceDiff(raw json.RawMessage) (sourceDiffInput, error) {
	var v sourceDiffInput
	if err := decodeStrict(raw, &v); err != nil || !uuidLike(v.FromSnapshotID) || !uuidLike(v.ToSnapshotID) || v.FromSnapshotID == v.ToSnapshotID {
		return v, task.ErrInvalid
	}
	return v, nil
}
func (d Dispatcher) searchSource(ctx context.Context, call Call) (Result, error) {
	input, err := validateSourceSearch(call.Input)
	if err != nil {
		return Result{}, err
	}
	hits, err := (source.Store{Pool: d.Pool}).Search(ctx, call.OrganizationID, call.TaskID, input.SnapshotID, input.Query, input.Limit)
	if err != nil {
		return Result{}, err
	}
	output, _ := json.Marshal(map[string]any{"snapshot_id": input.SnapshotID, "query": input.Query, "hits": hits})
	return Result{Summary: "源码字面检索：" + input.Query, Output: output, ContentType: "application/json"}, nil
}
func (d Dispatcher) readSource(ctx context.Context, call Call) (Result, error) {
	input, err := validateSourceRead(call.Input)
	if err != nil {
		return Result{}, err
	}
	file, body, err := (source.Store{Pool: d.Pool}).Content(ctx, call.OrganizationID, call.TaskID, input.SnapshotID, input.Path)
	if err != nil {
		return Result{}, err
	}
	lines := strings.Split(string(body), "\n")
	if input.StartLine > len(lines) {
		return Result{}, task.ErrInvalid
	}
	if input.EndLine > len(lines) {
		input.EndLine = len(lines)
	}
	selected := make([]map[string]any, 0, input.EndLine-input.StartLine+1)
	for i := input.StartLine; i <= input.EndLine; i++ {
		selected = append(selected, map[string]any{"line": i, "text": lines[i-1]})
	}
	output, _ := json.Marshal(map[string]any{"snapshot_id": input.SnapshotID, "path": file.Path, "language": file.Language, "sha256": file.SHA256, "lines": selected})
	return Result{Summary: "源码读取：" + file.Path, Output: output, ContentType: "application/json"}, nil
}
func (d Dispatcher) outlineSource(ctx context.Context, call Call) (Result, error) {
	input, err := validateSourceOutline(call.Input)
	if err != nil {
		return Result{}, err
	}
	file, body, err := (source.Store{Pool: d.Pool}).Content(ctx, call.OrganizationID, call.TaskID, input.SnapshotID, input.Path)
	if err != nil {
		return Result{}, err
	}
	declarations := source.Outline(file, body)
	output, _ := json.Marshal(map[string]any{"snapshot_id": input.SnapshotID, "path": file.Path, "sha256": file.SHA256, "declarations": declarations})
	return Result{Summary: "源码结构定位：" + file.Path, Output: output, ContentType: "application/json"}, nil
}

func (d Dispatcher) sourceCalls(ctx context.Context, call Call) (Result, error) {
	input, err := validateSourceOutline(call.Input)
	if err != nil {
		return Result{}, err
	}
	file, body, err := (source.Store{Pool: d.Pool}).Content(ctx, call.OrganizationID, call.TaskID, input.SnapshotID, input.Path)
	if err != nil {
		return Result{}, err
	}
	if file.Language != "go" {
		return Result{}, task.ErrInvalid
	}
	calls := source.GoCalls(file, body)
	output, _ := json.Marshal(map[string]any{"snapshot_id": input.SnapshotID, "path": file.Path, "sha256": file.SHA256, "calls": calls, "resolution": "syntactic_only"})
	return Result{Summary: "Go 调用形态表达式：" + file.Path, Output: output, ContentType: "application/json"}, nil
}
func (d Dispatcher) sourceDiff(ctx context.Context, call Call) (Result, error) {
	input, err := validateSourceDiff(call.Input)
	if err != nil {
		return Result{}, err
	}
	diff, err := (source.Store{Pool: d.Pool}).Diff(ctx, call.OrganizationID, call.TaskID, input.FromSnapshotID, input.ToSnapshotID)
	if err != nil {
		return Result{}, err
	}
	total := diff.AddedCount + diff.RemovedCount + diff.ChangedCount
	remaining := 100
	if len(diff.Changed) > remaining {
		diff.Changed = diff.Changed[:remaining]
	}
	remaining -= len(diff.Changed)
	if len(diff.Added) > remaining {
		diff.Added = diff.Added[:remaining]
	}
	remaining -= len(diff.Added)
	if len(diff.Removed) > remaining {
		diff.Removed = diff.Removed[:remaining]
	}
	diff.Truncated = total > 100
	output, _ := json.Marshal(diff)
	return Result{Summary: "源码快照文件差异", Output: output, ContentType: "application/json", Truncated: diff.Truncated}, nil
}
