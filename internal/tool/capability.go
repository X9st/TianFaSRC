package tool

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/X9st/TianFaSRC/internal/capability"
	"github.com/X9st/TianFaSRC/internal/task"
)

type capabilityPublishInput struct {
	Kind        string `json:"kind"`
	ScopeURL    string `json:"scope_url"`
	Principal   string `json:"principal,omitempty"`
	Description string `json:"description,omitempty"`
	EvidenceID  string `json:"evidence_id"`
	SessionRef  string `json:"session_ref,omitempty"`
}

type capabilityInvalidateInput struct {
	CapabilityID string `json:"capability_id"`
	Reason       string `json:"reason,omitempty"`
}

func decodeCapabilityPublish(raw json.RawMessage) (capabilityPublishInput, error) {
	var value capabilityPublishInput
	if err := decodeStrict(raw, &value); err != nil {
		return value, task.ErrInvalid
	}
	switch value.Kind {
	case "identity", "role", "tenant", "decryption", "endpoint":
	default:
		return value, task.ErrInvalid
	}
	if strings.TrimSpace(value.ScopeURL) == "" || strings.TrimSpace(value.EvidenceID) == "" {
		return value, task.ErrInvalid
	}
	if len(value.Principal) > 200 || len(value.Description) > 1000 || len(value.SessionRef) > 500 {
		return value, task.ErrInvalid
	}
	return value, nil
}

func decodeCapabilityInvalidate(raw json.RawMessage) (capabilityInvalidateInput, error) {
	var value capabilityInvalidateInput
	if err := decodeStrict(raw, &value); err != nil || strings.TrimSpace(value.CapabilityID) == "" {
		return value, task.ErrInvalid
	}
	if len(value.Reason) > 1000 {
		return value, task.ErrInvalid
	}
	return value, nil
}

func (d Dispatcher) publishCapability(ctx context.Context, call Call) (Result, error) {
	input, err := decodeCapabilityPublish(call.Input)
	if err != nil {
		return Result{}, err
	}
	item, err := (capability.Store{Pool: d.Pool}).Publish(ctx, call.OrganizationID, call.TaskID, call.IntentID, capability.Input{
		Kind: input.Kind, ScopeURL: input.ScopeURL, Principal: input.Principal,
		Description: input.Description, EvidenceID: input.EvidenceID, SessionRef: input.SessionRef,
	})
	if err != nil {
		return Result{}, err
	}
	payload, _ := json.Marshal(map[string]any{"capability": item})
	summary := "能力已登记：" + item.Kind
	if item.Principal != "" {
		summary += "「" + item.Principal + "」"
	}
	summary += "，已派发登录后增量测绘方向"
	return Result{Summary: summary, Output: payload, ContentType: "application/json"}, nil
}

func (d Dispatcher) invalidateCapability(ctx context.Context, call Call) (Result, error) {
	input, err := decodeCapabilityInvalidate(call.Input)
	if err != nil {
		return Result{}, err
	}
	item, err := (capability.Store{Pool: d.Pool}).Invalidate(ctx, call.OrganizationID, call.TaskID, input.CapabilityID, input.Reason)
	if err != nil {
		return Result{}, err
	}
	payload, _ := json.Marshal(map[string]any{"capability": item})
	return Result{Summary: "能力已失效，依赖它的排队方向已阻止", Output: payload, ContentType: "application/json"}, nil
}
