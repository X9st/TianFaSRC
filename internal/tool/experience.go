package tool

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/X9st/TianFaSRC/internal/experience"
	"github.com/X9st/TianFaSRC/internal/task"
)

type experienceAdoptInput struct {
	EntryID             string `json:"entry_id"`
	Revision            int    `json:"revision"`
	ApplicabilityFactID string `json:"applicability_fact_id"`
	Plan                string `json:"plan"`
}

type experienceFeedbackInput struct {
	EntryID     string            `json:"entry_id"`
	Outcome     string            `json:"outcome"`
	EvidenceIDs []string          `json:"evidence_ids,omitempty"`
	Roles       map[string]string `json:"roles,omitempty"`
	Feedback    string            `json:"feedback,omitempty"`
}

func decodeExperienceAdopt(raw json.RawMessage) (experienceAdoptInput, error) {
	var value experienceAdoptInput
	if err := decodeStrict(raw, &value); err != nil {
		return value, task.ErrInvalid
	}
	if strings.TrimSpace(value.EntryID) == "" || value.Revision <= 0 || strings.TrimSpace(value.ApplicabilityFactID) == "" {
		return value, task.ErrInvalid
	}
	if len(value.Plan) > 1200 {
		return value, task.ErrInvalid
	}
	return value, nil
}

func decodeExperienceFeedback(raw json.RawMessage) (experienceFeedbackInput, error) {
	var value experienceFeedbackInput
	if err := decodeStrict(raw, &value); err != nil {
		return value, task.ErrInvalid
	}
	if strings.TrimSpace(value.EntryID) == "" {
		return value, task.ErrInvalid
	}
	switch value.Outcome {
	case "helpful", "not_applicable", "inconclusive", "contradicted":
	default:
		return value, task.ErrInvalid
	}
	if len(value.EvidenceIDs) > 10 || len(value.Feedback) > 1200 {
		return value, task.ErrInvalid
	}
	return value, nil
}

func (d Dispatcher) adoptExperience(ctx context.Context, call Call) (Result, error) {
	input, err := decodeExperienceAdopt(call.Input)
	if err != nil {
		return Result{}, err
	}
	item, err := (experience.Store{Pool: d.Pool}).Adopt(ctx, call.OrganizationID, call.TaskID, call.IntentID,
		input.EntryID, input.Revision, input.ApplicabilityFactID, input.Plan)
	if err != nil {
		return Result{}, err
	}
	payload, _ := json.Marshal(map[string]any{"use": item})
	return Result{Summary: "已采用经验，执行后必须提交反馈", Output: payload, ContentType: "application/json"}, nil
}

func (d Dispatcher) feedbackExperience(ctx context.Context, call Call) (Result, error) {
	input, err := decodeExperienceFeedback(call.Input)
	if err != nil {
		return Result{}, err
	}
	item, err := (experience.Store{Pool: d.Pool}).Feedback(ctx, call.OrganizationID, call.TaskID, call.IntentID,
		input.EntryID, input.Outcome, input.EvidenceIDs, input.Roles, input.Feedback)
	if err != nil {
		return Result{}, err
	}
	payload, _ := json.Marshal(map[string]any{"use": item})
	return Result{Summary: "经验反馈已记录：" + item.Outcome, Output: payload, ContentType: "application/json"}, nil
}
