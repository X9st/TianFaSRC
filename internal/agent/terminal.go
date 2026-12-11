package agent

import (
	"sort"
	"strings"
)

// Terminal reasons answer one question for the planner: should this direction
// be re-dispatched, re-dispatched differently, or dropped? "Exhausted" and
// "blocked" are not enough — a run that ran out of rounds needs another attempt,
// a run that was refused by scope must never be retried, and a model outage says
// nothing about the target.
//
// The vocabulary is modelled on ARTEX's terminalreason.go, adapted to what this
// platform can actually observe:
//
//	ARTEX                    TianFa
//	Completed                completed
//	MaxTurns                 max_turns
//	Timeout                  timeout
//	ModelError               model_error
//	BlockingLimit            prompt_too_long
//	PromptTooLong            prompt_too_long
//	ImageError               tool_unsupported
//	StopHookPrevented        tool_blocked
//	HookStopped              out_of_scope / tool_blocked
//	AbortedStreaming/Tools   interrupted
//	(no equivalent)          budget_denied, approval_pending
const (
	TerminalCompleted       = "completed"
	TerminalRoundLimit      = "round_limit"
	TerminalTimeExhausted   = "time_exhausted"
	TerminalToolLimit       = "tool_limit"
	TerminalBudgetDenied    = "budget_denied"
	TerminalTimeout         = "timeout"
	TerminalModelError      = "model_error"
	TerminalPromptTooLong   = "prompt_too_long"
	TerminalApprovalPending = "approval_pending"
	TerminalOutOfScope      = "out_of_scope"
	TerminalToolBlocked     = "tool_blocked"
	TerminalToolUnsupported = "tool_unsupported"
	TerminalInterrupted     = "interrupted"
	// Operational states, not failure classes: the direction was stopped on
	// purpose and the planner should not resurrect it.
	TerminalStopped = "stopped"
	TerminalPaused  = "paused"

	// TerminalMaxTurns is the pre-unification name; keep it as an alias so
	// existing comparisons and stored rows still resolve.
	TerminalMaxTurns = TerminalRoundLimit
)

// terminalSpec is what the planner reads. Action is written as an instruction,
// not a description: the model follows "可重派" far more reliably than "该原因表示
// 预算耗尽".
type terminalSpec struct {
	Label  string
	Action string
}

var terminalSpecs = map[string]terminalSpec{
	TerminalCompleted:       {"方向正常完成并写回了事实", "不要重派"},
	TerminalRoundLimit:      {"模型轮次达到上限，方向可能只是没做完", "可以重派；服务端轮次默认不限，先确认是否被调整过"},
	TerminalTimeExhausted:   {"单次运行时长用尽", "可以重派；需要更久就把 TIANFA_WORKER_RUN_SECONDS 调大"},
	TerminalToolLimit:       {"工具调用次数达到上限", "可以重派；服务端工具数默认不限"},
	TerminalBudgetDenied:    {"预算在模型调用前就被拒绝，这一轮基本没真正执行", "先调大预算再重派，否则会以同样方式失败"},
	TerminalTimeout:         {"任务到达截止时间被收尾", "不要原样重派；需要继续就新开任务或延长时限"},
	TerminalModelError:      {"模型或传输故障（网络、鉴权、限流、供应商 5xx）", "先确认模型已恢复再重派，不要据此判断目标不可行"},
	TerminalPromptTooLong:   {"上下文超过模型硬上限，压缩后仍放不下", "把方向拆小，或换上下文更大的模型"},
	TerminalApprovalPending: {"命中审批规则，等待人工批准", "等审批通过后再派同一方向"},
	TerminalOutOfScope:      {"目标不在授权范围内被拒绝", "永远不要重派，也不要换写法绕过"},
	TerminalToolBlocked:     {"工具被策略或拦截规则拒绝，或工具执行失败", "换一种方法，不要重复同一调用"},
	TerminalToolUnsupported: {"工具不可用，或当前模型不支持原生工具调用", "换模型或换工具后再派"},
	TerminalInterrupted:     {"进程中断或租约过期，执行结果未确认", "可以直接重派，重派前用 trace 确认上次做到哪"},
	TerminalStopped:         {"被人工或本轮规划主动停止", "不要重派，除非人工要求"},
	TerminalPaused:          {"随任务暂停而中止", "任务恢复后可以重新打开"},
}

// TerminalLabel returns the human-readable label for a reason, for reports.
func TerminalLabel(reason string) string {
	if spec, ok := terminalSpecs[reason]; ok {
		return spec.Label
	}
	return reason
}

// classifyTerminal maps a finished run onto the vocabulary. It reads the reason
// text because the call sites pass a human sentence, not an enum; every branch
// below is matched against a string this repository actually produces.
func classifyTerminal(status, reason string) string {
	// New call sites tag the cause as "cause: human sentence"; parse it first so
	// classification never depends on prose wording.
	for _, marker := range []struct{ prefix, code string }{
		{"time_exhausted:", TerminalTimeExhausted},
		{"round_limit:", TerminalRoundLimit},
		{"tool_limit:", TerminalToolLimit},
		{"budget_exhausted:", TerminalBudgetDenied},
		{"model_error:", TerminalModelError},
		{"deadline:", TerminalTimeout},
	} {
		if strings.HasPrefix(reason, marker.prefix) {
			return marker.code
		}
	}
	lower := strings.ToLower(reason)
	switch status {
	case "done":
		return TerminalCompleted
	case "paused":
		return TerminalPaused
	case "stopped":
		if strings.Contains(reason, "截止") {
			return TerminalTimeout
		}
		return TerminalStopped
	case "exhausted":
		// The deadline path finishes the run as exhausted with a deadline
		// reason; that is a timeout, not a spent budget.
		if strings.Contains(reason, "截止") {
			return TerminalTimeout
		}
		// "Worker 模型预算已用尽" is raised before a model call, so the
		// direction never really ran — retrying with the same budget repeats it.
		if strings.Contains(reason, "预算已用尽") {
			return TerminalBudgetDenied
		}
		if strings.Contains(reason, "轮次") {
			return TerminalRoundLimit
		}
		if strings.Contains(reason, "运行时长") {
			return TerminalTimeExhausted
		}
		return TerminalBudgetDenied
	case "interrupted":
		return TerminalInterrupted
	case "blocked":
		switch {
		case strings.Contains(reason, "授权范围") || strings.Contains(lower, "out of scope"):
			return TerminalOutOfScope
		case strings.Contains(reason, "审批"):
			return TerminalApprovalPending
		case strings.Contains(reason, "上下文") || strings.Contains(lower, "context"):
			return TerminalPromptTooLong
		case strings.Contains(reason, "工具协议") || strings.Contains(lower, "tools_unsupported"):
			return TerminalToolUnsupported
		case strings.Contains(reason, "模型") || strings.Contains(lower, "model") ||
			strings.Contains(lower, "profile") || strings.Contains(lower, "限流") ||
			strings.Contains(lower, "provider"):
			return TerminalModelError
		}
		return TerminalToolBlocked
	}
	return TerminalToolBlocked
}

// finalRoundHint tells the planner this is the last round before the task lands
// on a terminal status. Without it the model keeps proposing directions that the
// runtime refuses (settling blocks new intents), and the last round is wasted.
func finalRoundHint(settling bool) string {
	if !settling {
		return ""
	}
	return "任务已到截止时间，这是最后一轮：只做两件事——用已有证据调用 prove_goal 判定目标是否达成，或对确实无法完成的方向输出 stop。不要再创建新 Intent（运行时会拒绝），也不要再派发探索。"
}

// terminalHintFor renders only the reasons this task has actually produced. A
// fixed legend on every planning round costs tokens and buries the one line that
// matters; an empty task gets no hint at all.
func terminalHintFor(intents []Intent) string {
	seen := map[string]bool{}
	for _, intent := range intents {
		if reason := strings.TrimSpace(intent.TerminalReason); reason != "" {
			seen[reason] = true
		}
	}
	if len(seen) == 0 {
		return ""
	}
	reasons := make([]string, 0, len(seen))
	for reason := range seen {
		reasons = append(reasons, reason)
	}
	// Deterministic order: the prompt hash must not change between rounds with
	// identical state, or every wake looks like a new prompt.
	sort.Strings(reasons)
	var b strings.Builder
	b.WriteString("本任务已出现的方向结束原因（按此决定重派、换法还是放弃）：")
	for i, reason := range reasons {
		if i > 0 {
			b.WriteString("；")
		}
		spec, ok := terminalSpecs[reason]
		if !ok {
			b.WriteString(reason)
			continue
		}
		b.WriteString(reason + "=" + spec.Label + "，建议" + spec.Action)
	}
	b.WriteString("。")
	return b.String()
}
