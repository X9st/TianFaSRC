package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

type WorkerCheckpoint struct {
	Progress    string   `json:"progress"`
	NextStep    string   `json:"next_step"`
	Blockers    string   `json:"blockers,omitempty"`
	EvidenceIDs []string `json:"evidence_ids,omitempty"`
	SubTodos    []string `json:"sub_todos,omitempty"`
	UpdatedAt   string   `json:"updated_at,omitempty"`
}

type IntentFinishInput struct {
	Outcome     string   `json:"outcome"` // complete | partial | blocked
	Summary     string   `json:"summary"`
	Acceptance  string   `json:"acceptance,omitempty"`
	NextStep    string   `json:"next_step,omitempty"`
	Blockers    string   `json:"blockers,omitempty"`
	EvidenceIDs []string `json:"evidence_ids,omitempty"`
}

func decodeWorkerCheckpoint(raw json.RawMessage) (WorkerCheckpoint, error) {
	var in WorkerCheckpoint
	if err := decodeStrict(raw, &in); err != nil {
		return in, task.ErrInvalid
	}
	in.Progress = strings.TrimSpace(in.Progress)
	in.NextStep = strings.TrimSpace(in.NextStep)
	in.Blockers = strings.TrimSpace(in.Blockers)
	if in.Progress == "" || len(in.Progress) > 2000 || in.NextStep == "" || len(in.NextStep) > 2000 || len(in.Blockers) > 1000 || len(in.EvidenceIDs) > 16 || len(in.SubTodos) > 12 {
		return in, task.ErrInvalid
	}
	return in, nil
}

func decodeIntentFinish(raw json.RawMessage) (IntentFinishInput, error) {
	var in IntentFinishInput
	if err := decodeStrict(raw, &in); err != nil {
		return in, task.ErrInvalid
	}
	in.Outcome = strings.TrimSpace(in.Outcome)
	in.Summary = strings.TrimSpace(in.Summary)
	in.Acceptance = strings.TrimSpace(in.Acceptance)
	in.NextStep = strings.TrimSpace(in.NextStep)
	in.Blockers = strings.TrimSpace(in.Blockers)
	if in.Summary == "" || len(in.Summary) > 2000 || len(in.Acceptance) > 2000 || len(in.NextStep) > 2000 || len(in.Blockers) > 1000 || len(in.EvidenceIDs) > 16 {
		return in, task.ErrInvalid
	}
	switch in.Outcome {
	case "complete":
		if in.Acceptance == "" || len(in.EvidenceIDs) == 0 || in.NextStep != "" || in.Blockers != "" {
			return in, task.ErrInvalid
		}
	case "partial":
		if in.NextStep == "" {
			return in, task.ErrInvalid
		}
	case "blocked":
		if in.Blockers == "" {
			return in, task.ErrInvalid
		}
	default:
		return in, task.ErrInvalid
	}
	return in, nil
}

func (d Dispatcher) saveCheckpoint(ctx context.Context, call Call) (Result, error) {
	cp, err := decodeWorkerCheckpoint(call.Input)
	if err != nil {
		return Result{}, err
	}
	for _, eid := range cp.EvidenceIDs {
		if !uuidLike(eid) {
			return Result{}, task.ErrInvalid
		}
		var ok bool
		if err := d.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tool_calls WHERE id=$1 AND task_id=$2 AND organization_id=$3 AND status='succeeded')`, eid, call.TaskID, call.OrganizationID).Scan(&ok); err != nil || !ok {
			return Result{}, fmt.Errorf("%w: 检查点引用的证据 %s 不属于当前任务已完成工具调用", task.ErrInvalid, eid)
		}
	}
	cp.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	encoded, err := json.Marshal(cp)
	if err != nil || len(encoded) > 8192 {
		return Result{}, fmt.Errorf("%w: 检查点超过 8KB 上限，请仅保留证据 ID 引用而非原始报文", task.ErrInvalid)
	}
	if d.DataDir != "" && call.TaskID != "" && call.IntentID != "" {
		wsDir := filepath.Join(d.DataDir, "workspaces", call.TaskID, call.IntentID)
		if mkErr := os.MkdirAll(wsDir, 0700); mkErr == nil {
			_ = os.WriteFile(filepath.Join(wsDir, "checkpoint.json"), encoded, 0600)
		}
	}
	_, _ = d.Pool.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload) VALUES($1,$2,$3,'worker.checkpoint',$4)`,
		identity.NewID(), call.OrganizationID, call.TaskID, map[string]any{
			"intent_id":    call.IntentID,
			"run_id":       call.RunID,
			"progress":     cp.Progress,
			"next_step":    cp.NextStep,
			"blockers":     cp.Blockers,
			"evidence_ids": cp.EvidenceIDs,
			"sub_todos":    cp.SubTodos,
			"updated_at":   cp.UpdatedAt,
		})
	return Result{
		Summary:     "已保存结构化执行检查点：" + cp.Progress,
		Output:      encoded,
		ContentType: "application/json",
	}, nil
}

func (d Dispatcher) finishIntent(ctx context.Context, call Call) (Result, error) {
	in, err := decodeIntentFinish(call.Input)
	if err != nil {
		return Result{}, err
	}
	if in.Outcome == "complete" {
		for _, eid := range in.EvidenceIDs {
			if !uuidLike(eid) {
				return Result{}, task.ErrInvalid
			}
			var ok bool
			if err := d.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tool_calls WHERE id=$1 AND run_id=$2 AND task_id=$3 AND organization_id=$4 AND status='succeeded')`, eid, call.RunID, call.TaskID, call.OrganizationID).Scan(&ok); err != nil || !ok {
				return Result{}, fmt.Errorf("%w: complete 验收必须引用本次 Run 真实完成的工具调用 ID (%s)", task.ErrInvalid, eid)
			}
		}
	}
	if in.Outcome == "partial" || in.Outcome == "blocked" {
		cp := WorkerCheckpoint{
			Progress:    in.Summary,
			NextStep:    in.NextStep,
			Blockers:    in.Blockers,
			EvidenceIDs: in.EvidenceIDs,
			UpdatedAt:   time.Now().UTC().Format(time.RFC3339),
		}
		if cp.NextStep == "" {
			cp.NextStep = "解除阻塞条件后继续验证"
		}
		if encoded, mErr := json.Marshal(cp); mErr == nil && d.DataDir != "" && call.TaskID != "" && call.IntentID != "" {
			wsDir := filepath.Join(d.DataDir, "workspaces", call.TaskID, call.IntentID)
			if os.MkdirAll(wsDir, 0700) == nil {
				_ = os.WriteFile(filepath.Join(wsDir, "checkpoint.json"), encoded, 0600)
			}
		}
		_, _ = d.Pool.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload) VALUES($1,$2,$3,'worker.checkpoint',$4)`,
			identity.NewID(), call.OrganizationID, call.TaskID, map[string]any{
				"intent_id":    call.IntentID,
				"run_id":       call.RunID,
				"outcome":      in.Outcome,
				"progress":     in.Summary,
				"next_step":    cp.NextStep,
				"blockers":     in.Blockers,
				"evidence_ids": in.EvidenceIDs,
				"updated_at":   cp.UpdatedAt,
			})
	}
	encoded, _ := json.Marshal(in)
	return Result{
		Summary:     fmt.Sprintf("意图显式收口 [%s]：%s", in.Outcome, in.Summary),
		Output:      encoded,
		ContentType: "application/json",
	}, nil
}
