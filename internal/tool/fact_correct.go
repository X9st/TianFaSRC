package tool

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/X9st/TianFaSRC/internal/correction"
	"github.com/X9st/TianFaSRC/internal/task"
)

type factCorrectInput struct {
	FactID     string `json:"fact_id"`
	EvidenceID string `json:"evidence_id"`
	Reason     string `json:"reason,omitempty"`
}

func decodeFactCorrect(raw json.RawMessage) (factCorrectInput, error) {
	var value factCorrectInput
	if err := decodeStrict(raw, &value); err != nil {
		return value, task.ErrInvalid
	}
	if strings.TrimSpace(value.FactID) == "" || strings.TrimSpace(value.EvidenceID) == "" {
		return value, task.ErrInvalid
	}
	if len(value.Reason) > 1000 {
		return value, task.ErrInvalid
	}
	return value, nil
}

func (d Dispatcher) correctFact(ctx context.Context, call Call) (Result, error) {
	input, err := decodeFactCorrect(call.Input)
	if err != nil {
		return Result{}, err
	}
	result, err := (correction.Store{Pool: d.Pool}).Correct(ctx,
		call.OrganizationID, call.TaskID, call.IntentID, input.FactID, input.EvidenceID, input.Reason)
	if err != nil {
		return Result{}, err
	}
	payload, _ := json.Marshal(map[string]any{"correction": result})
	summary := "旧事实已标记为被推翻，下游结论需重新核对"
	if result.CalibrationID != "" {
		summary += "，已派发校准方向"
	}
	return Result{Summary: summary, Output: payload, ContentType: "application/json"}, nil
}
