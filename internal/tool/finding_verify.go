package tool

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/X9st/TianFaSRC/internal/review"
	"github.com/X9st/TianFaSRC/internal/task"
)

// findingVerifyInput is the reviewing intent's verdict. Evidence ids must be
// facts produced by the reviewing intent itself; the server rejects any id that
// came from the original run.
type findingVerifyInput struct {
	FindingID  string `json:"finding_id"`
	Verdict    string `json:"verdict"`
	BaselineID string `json:"baseline_id,omitempty"`
	ProofID    string `json:"proof_id,omitempty"`
	ControlID  string `json:"control_id,omitempty"`
	Note       string `json:"note,omitempty"`
}

func decodeFindingVerify(raw json.RawMessage) (findingVerifyInput, error) {
	var value findingVerifyInput
	if err := decodeStrict(raw, &value); err != nil {
		return value, task.ErrInvalid
	}
	if strings.TrimSpace(value.FindingID) == "" {
		return value, task.ErrInvalid
	}
	for _, id := range []string{value.BaselineID, value.ProofID, value.ControlID} {
		if id != "" && !uuidLike(id) {
			return value, task.ErrInvalid
		}
	}
	switch value.Verdict {
	case "verified", "not_reproduced", "needs_evidence":
	default:
		return value, task.ErrInvalid
	}
	if len(value.Note) > 2000 {
		return value, task.ErrInvalid
	}
	return value, nil
}

func (d Dispatcher) verifyFinding(ctx context.Context, call Call) (Result, error) {
	input, err := decodeFindingVerify(call.Input)
	if err != nil {
		return Result{}, err
	}
	item, err := (review.Store{Pool: d.Pool}).Submit(ctx,
		call.OrganizationID, call.TaskID, call.IntentID, input.FindingID,
		input.Verdict, input.BaselineID, input.ProofID, input.ControlID, input.Note)
	if err != nil {
		return Result{}, err
	}
	payload, _ := json.Marshal(map[string]any{"review": item})
	summary := "复核结论已记录：" + item.Verdict
	if item.Verdict == "not_reproduced" {
		summary += "（未复现不等于已修复）"
	}
	return Result{Summary: summary, Output: payload, ContentType: "application/json"}, nil
}
