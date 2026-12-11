package tool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

type budgetExtendInput struct {
	Reason string `json:"reason"`
}

func decodeBudgetExtend(raw json.RawMessage) (budgetExtendInput, error) {
	var value budgetExtendInput
	if err := decodeStrict(raw, &value); err != nil {
		return value, task.ErrInvalid
	}
	value.Reason = strings.TrimSpace(value.Reason)
	if len(value.Reason) < 8 || len(value.Reason) > 200 {
		return value, task.ErrInvalid
	}
	return value, nil
}

// extendBudget lets a worker ask for one bounded extension when it already has a
// concrete lead but the round budget is about to run out. One extension per run:
// repeated requests would just let a stuck direction burn tokens.
func (d Dispatcher) extendBudget(ctx context.Context, call Call) (Result, error) {
	input, err := decodeBudgetExtend(call.Input)
	if err != nil {
		return Result{}, err
	}
	var used bool
	if err := d.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM domain_events
WHERE event_type='worker.budget_extended' AND payload->>'run_id'=$1 AND task_id=$2)`, call.RunID, call.TaskID).Scan(&used); err != nil {
		return Result{}, err
	}
	if used {
		return Result{}, errors.New("本次运行已经申请过一次预算延长；请先完成当前观察或上报已有结论")
	}
	var rounds, tools, tokens, seconds int
	err = d.Pool.QueryRow(ctx, `UPDATE worker_run_budgets
SET max_model_rounds=CASE WHEN max_model_rounds=0 THEN 0 ELSE max_model_rounds+2 END,
    max_tool_calls=CASE WHEN max_tool_calls=0 THEN 0 ELSE max_tool_calls+4 END,
    max_tokens=max_tokens+12000,
    max_seconds=max_seconds+60,
    updated_at=now()
WHERE run_id=$1 AND organization_id=$2 AND task_id=$3
RETURNING max_model_rounds,max_tool_calls,max_tokens,max_seconds`,
		call.RunID, call.OrganizationID, call.TaskID).Scan(&rounds, &tools, &tokens, &seconds)
	if err != nil {
		return Result{}, err
	}
	payload, _ := json.Marshal(map[string]any{
		"run_id": call.RunID, "reason": input.Reason,
		"max_model_rounds": rounds, "max_tool_calls": tools,
		"max_tokens": tokens, "max_seconds": seconds,
	})
	if _, err := d.Pool.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload)
VALUES($1,$2,$3,'worker.budget_extended',$4)`, identity.NewID(), call.OrganizationID, call.TaskID, payload); err != nil {
		return Result{}, err
	}
	return Result{
		Summary: "预算已延长：+2 轮 / +4 工具 / +12000 Token；请优先完成当前线索并上报",
		Output:  payload, ContentType: "application/json",
	}, nil
}
