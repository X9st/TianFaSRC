package agent

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/llm"
	"github.com/X9st/TianFaSRC/internal/tool"
)

// budgetCause names the limit that actually stopped this run. Three different
// exits all surfaced as "单次运行时长用尽", so the planner could not tell a
// spent clock from a spent turn budget.
func (s Scheduler) budgetCause(ctx context.Context, c Claim) string {
	var maxSeconds, maxRounds, maxTools, usedRounds, usedTools int
	var startedAt time.Time
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT max_seconds,max_model_rounds,max_tool_calls,model_rounds_used,tool_calls_used,started_at FROM worker_run_budgets WHERE run_id=$1`, c.RunID).Scan(&maxSeconds, &maxRounds, &maxTools, &usedRounds, &usedTools, &startedAt); err != nil {
		return "budget_exhausted"
	}
	elapsed := time.Since(startedAt).Seconds()
	if maxSeconds > 0 && elapsed >= float64(maxSeconds)-2 {
		return "time_exhausted"
	}
	if maxRounds > 0 && usedRounds >= maxRounds {
		return "round_limit"
	}
	if maxTools > 0 && usedTools >= maxTools {
		return "tool_limit"
	}
	return "budget_exhausted"
}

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
SET max_model_rounds=model_rounds_used+10,
    max_tool_calls=tool_calls_used+10,
    max_seconds=GREATEST(max_seconds,EXTRACT(EPOCH FROM (now()-started_at))::int+300),
    updated_at=now()
WHERE run_id=$1 AND organization_id=$2`, c.RunID, c.OrganizationID)
	return err
}

func (s Scheduler) settlementLLMTools(ctx context.Context, orgID, runID string) []llm.ToolSpec {
	if s.Tools == nil || s.Engine.ToolProtocol == "json" {
		return nil
	}
	specs, err := s.Tools.SpecsForRun(ctx, orgID, runID)
	if err != nil {
		return nil
	}
	out := make([]llm.ToolSpec, 0, len(settlementToolAllowlist))
	for _, spec := range specs {
		if settlementToolAllowlist[spec.Name] {
			out = append(out, llm.ToolSpec{Name: spec.Name, Description: spec.Description, Schema: spec.Schema})
		}
	}
	return out
}

// settleWorker runs the single wrap-up round. It returns the conclusion text and
// the observations produced by allowed write-back tools. A failure to extend or
// call the model is not fatal: the caller still finishes with the facts it has.
func (s Scheduler) settleWorker(ctx context.Context, c Claim, messages []llm.Message, facts []Observation) (string, []Observation, bool) {
	// Two attempts inside 120s. A single 18-second call that comes back empty
	// used to end the run with no verdict at all: that is where "收尾回合未返回
	// 结论" in 5 of 8 exhausted runs came from.
	settleCtx, cancel := context.WithTimeout(ctx, 300*time.Second)
	defer cancel()
	ctx = settleCtx
	if err := s.extendSettlementBudget(ctx, c); err != nil {
		slog.Warn("settle: extend budget failed", "run", c.RunID, "error", err)
		return "", facts, false
	}
	message := llm.Message{Role: "user", Content: "系统提示（预算收尾，不是新指令）：" + settlementPrompt}
	if err := s.Engine.saveMessage(ctx, c.RunID, len(messages), "user", "trusted", message.Content); err != nil {
		return "", facts, false
	}
	messages = append(messages, message)
	settleTools := s.settlementLLMTools(ctx, c.OrganizationID, c.RunID)

	var summary string
	var calls []llm.ToolCall
	for attempt := 0; attempt < 2; attempt++ {
		extra := ""
		if attempt == 1 {
			extra = "上一次收尾没有返回结论。只输出一个 JSON 对象：{\"summary\":\"一句话结论（做了什么、确认了什么、缺什么）\"}；不要再调用探测工具。"
		}
		outgoing := messages
		if extra != "" {
			outgoing = append(append([]llm.Message{}, messages...), llm.Message{Role: "user", Content: extra})
		}
		modelMessages, err := s.Engine.compactForModel(ctx, c.OrganizationID, c.TaskID, c.RunID, "worker", outgoing)
		if err != nil {
			slog.Warn("settle: compact failed", "run", c.RunID, "error", err)
			continue
		}
		completion, err := s.completeSettlement(ctx, c, modelMessages, settleTools)
		if err != nil {
			slog.Warn("settle: model call failed", "run", c.RunID, "error", err)
			continue
		}
		if completion.Text != "" || len(completion.ToolCalls) > 0 {
			_ = s.Engine.saveMessageFull(ctx, c.RunID, len(messages), llm.Message{Role: "assistant", Content: completion.Text, ToolCalls: completion.ToolCalls}, "trusted")
		}
		summary = strings.TrimSpace(completion.Text)
		var decision workerDecision
		parsed := parseObject(completion.Text, &decision) == nil
		if parsed && strings.TrimSpace(decision.Summary) != "" {
			summary = strings.TrimSpace(decision.Summary)
		}
		calls = completion.ToolCalls
		if len(calls) == 0 && parsed && len(decision.ToolCalls) > 0 {
			calls = decisionToolCalls(decision, 99)
		}
		if summary != "" || len(calls) > 0 {
			break
		}
	}

	allowed := 0
	disallowedRequested := false
	for _, call := range calls {
		if !settlementToolAllowlist[call.Name] {
			disallowedRequested = true
			continue
		}
		if allowed >= 2 {
			continue
		}
		allowed++
		outcome, callErr := s.Tools.Execute(ctx, tool.Call{
			OrganizationID: c.OrganizationID,
			TaskID:         c.TaskID,
			IntentID:       c.IntentID,
			RunID:          c.RunID,
			ActorID:        c.ActorID,
			Name:           call.Name,
			Input:          call.Arguments,
			IdempotencyKey: fmt.Sprintf("settle/%s/%d/%s", c.RunID, allowed, call.Name),
			Settling:       true,
		})
		if callErr != nil {
			continue
		}
		facts = append(facts, Observation{Summary: outcome.Summary, ToolCallID: outcome.ID, Confirmed: true})
		if summary == "" {
			summary = outcome.Summary
		}
	}
	if strings.TrimSpace(summary) == "" {
		// Never leave a run without a verdict: state the raw count so the
		// operator sees how much work happened and that it was inconclusive.
		summary = fmt.Sprintf("本次运行累计 %d 条观察，收尾回合未返回结论；结论待下一次运行复核。", len(facts))
	}
	// settled means the model actually finished: it produced a conclusion or
	// persisted write-back evidence without requesting disallowed probing tools.
	settledOK := strings.TrimSpace(summary) != "" && !disallowedRequested
	return summary, facts, settledOK
}

// completeSettlement asks the settlement round for its verdict, tolerating
// providers that reject native tool schemas.
func (s Scheduler) completeSettlement(ctx context.Context, c Claim, modelMessages []llm.Message, settleTools []llm.ToolSpec) (llm.Completion, error) {
	if len(settleTools) == 0 {
		return s.Engine.Router.Complete(ctx, c.OrganizationID, c.TaskID, c.RunID, "worker", modelMessages)
	}
	completion, err := s.Engine.Router.CompleteTools(ctx, c.OrganizationID, c.TaskID, c.RunID, "worker", modelMessages, settleTools)
	if err != nil && providerRejectedTools(err) {
		return s.Engine.Router.Complete(ctx, c.OrganizationID, c.TaskID, c.RunID, "worker", modelMessages)
	}
	return completion, err
}
