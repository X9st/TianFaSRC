package agent

import (
	"context"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/llm"
	"github.com/X9st/TianFaSRC/internal/tool"
)

// settlementPrompt is injected once when a worker run hits its turn, tool or
// token budget. The settlement phase stops probing, writes back what was
// already proven, and ends with one sentence.
// The budget is extended by exactly one model round and at most two tool calls
// so the run can persist a finding instead of losing the evidence it collected.
const settlementPrompt = "预算已耗尽，禁止再发起任何探测或新的验证。请只做两件事：(1) 如果本轮已经掌握可复现的真实证据但还没有上报，最多调用一次 finding.report 或 asset.upsert（结算阶段其他工具都会被拒绝）；(2) 无论是否上报，最后用一句话总结你已确认的结论、以及哪一步没做完。不要编造未观察到的结果。"

// settlementToolAllowlist is deliberately tiny: the settlement round must not
// open new attack surface, only persist what the run already observed.
var settlementToolAllowlist = map[string]bool{"finding.report": true, "asset.upsert": true}

func (s Scheduler) extendSettlementBudget(ctx context.Context, c Claim) error {
	_, err := s.Engine.Pool.Exec(ctx, `UPDATE worker_run_budgets
SET max_model_rounds=model_rounds_used+1,
    max_tool_calls=tool_calls_used+2,
    max_tokens=GREATEST(max_tokens,input_tokens_used+output_tokens_used+12000),
    max_seconds=GREATEST(max_seconds,EXTRACT(EPOCH FROM (now()-started_at))::int+60),
    updated_at=now()
WHERE run_id=$1 AND organization_id=$2`, c.RunID, c.OrganizationID)
	return err
}

// settleWorker runs the single wrap-up round. It returns the conclusion text and
// the observations produced by allowed write-back tools. A failure to extend or
// call the model is not fatal: the caller still finishes with the facts it has.
func (s Scheduler) settleWorker(ctx context.Context, c Claim, messages []llm.Message, facts []Observation) (string, []Observation, bool) {
	// The settlement round gets its own clock: a model that keeps generating
	// would otherwise extend the run far past its budget while writing nothing.
	settleCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	ctx = settleCtx
	if err := s.extendSettlementBudget(ctx, c); err != nil {
		return "", facts, false
	}
	message := llm.Message{Role: "user", Content: "系统提示（预算收尾，不是新指令）：" + settlementPrompt}
	if err := s.Engine.saveMessage(ctx, c.RunID, len(messages), "user", "trusted", message.Content); err != nil {
		return "", facts, false
	}
	messages = append(messages, message)
	modelMessages, err := s.Engine.compactForModel(ctx, c.OrganizationID, c.TaskID, c.RunID, "worker", messages)
	if err != nil {
		return "", facts, false
	}
	completion, err := s.Engine.Router.Complete(ctx, c.OrganizationID, c.TaskID, c.RunID, "worker", modelMessages)
	if completion.Text != "" {
		_ = s.Engine.saveMessage(ctx, c.RunID, len(messages), "assistant", "trusted", completion.Text)
	}
	if err != nil {
		return "", facts, false
	}
	var decision workerDecision
	summary := strings.TrimSpace(completion.Text)
	if parseObject(completion.Text, &decision) == nil {
		if strings.TrimSpace(decision.Summary) != "" {
			summary = strings.TrimSpace(decision.Summary)
		}
		allowed := 0
		for _, call := range decision.ToolCalls {
			if !settlementToolAllowlist[call.Name] || allowed >= 2 {
				continue
			}
			allowed++
			outcome, callErr := s.Tools.Execute(ctx, tool.Call{OrganizationID: c.OrganizationID, TaskID: c.TaskID, IntentID: c.IntentID, RunID: c.RunID, ActorID: c.ActorID, Name: call.Name, Input: call.Input, IdempotencyKey: "settle/" + c.RunID + "/" + call.Name})
			if callErr != nil {
				continue
			}
			facts = append(facts, Observation{Summary: outcome.Summary, ToolCallID: outcome.ID, Confirmed: true})
		}
	}
	// settled means the model actually finished: it produced a conclusion and is
	// not asking for another tool call. A wrap-up that still wants tools did not
	// settle the run, even though the round ran.
	settledOK := strings.TrimSpace(summary) != "" && len(decision.ToolCalls) == 0
	return summary, facts, settledOK
}
