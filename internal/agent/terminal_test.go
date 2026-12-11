package agent

import (
	"strings"
	"testing"
)

// Every reason string below is produced somewhere in this repository; the table
// is the contract between the runtime and the planner.
func TestClassifyTerminal(t *testing.T) {
	cases := []struct {
		status, reason, want string
	}{
		{"done", "", TerminalCompleted},
		{"exhausted", "任务截止时间已到", TerminalTimeout},
		{"exhausted", "Worker 模型预算已用尽", TerminalBudgetDenied},
		{"exhausted", "本轮轮次用完", TerminalMaxTurns},
		{"blocked", "没有可用的模型 Profile；请配置主备链", TerminalModelError},
		{"blocked", "模型上下文窗口无法容纳输出预留与安全缓冲", TerminalPromptTooLong},
		{"blocked", "目标不在授权范围内：路径未规范化", TerminalOutOfScope},
		{"blocked", "等待工具审批：abc", TerminalApprovalPending},
		{"blocked", "Worker 输出不符合工具协议", TerminalToolUnsupported},
		{"blocked", "真实工具未返回可验证的结果", TerminalToolBlocked},
		{"blocked", "已批准工具执行失败：timeout", TerminalToolBlocked},
		{"interrupted", "lease_expired", TerminalInterrupted},
		{"stopped", "任务已取消", TerminalStopped},
		{"stopped", "任务截止时间已到", TerminalTimeout},
		{"paused", "任务已暂停", TerminalPaused},
	}
	for _, item := range cases {
		if got := classifyTerminal(item.status, item.reason); got != item.want {
			t.Fatalf("classify(%s,%q)=%s want %s", item.status, item.reason, got, item.want)
		}
	}
}

// An out-of-scope refusal must never be reported as a generic block: the planner
// would retry it, and retrying an authorization refusal is the one thing the
// platform must not encourage.
func TestClassifyOutOfScopeBeatsModelError(t *testing.T) {
	got := classifyTerminal("blocked", "目标不在授权范围内：模型请求的主机被拒绝")
	if got != TerminalOutOfScope {
		t.Fatalf("got %s want %s", got, TerminalOutOfScope)
	}
}

func TestTerminalHintForOnlyListsSeenReasons(t *testing.T) {
	intents := []Intent{
		{TerminalReason: TerminalMaxTurns},
		{TerminalReason: TerminalOutOfScope},
		{TerminalReason: ""},
	}
	hint := terminalHintFor(intents)
	if hint == "" {
		t.Fatal("expected a hint")
	}
	if !strings.Contains(hint, TerminalMaxTurns) || !strings.Contains(hint, TerminalOutOfScope) {
		t.Fatalf("hint misses a seen reason: %s", hint)
	}
	if strings.Contains(hint, TerminalModelError) || strings.Contains(hint, TerminalTimeout) {
		t.Fatalf("hint lists a reason that never happened: %s", hint)
	}
	if strings.Contains(hint, "；；") {
		t.Fatalf("empty separator in hint: %s", hint)
	}
}

func TestTerminalHintIsEmptyWithoutFinishedDirections(t *testing.T) {
	if hint := terminalHintFor(nil); hint != "" {
		t.Fatalf("hint=%q want empty", hint)
	}
	if hint := terminalHintFor([]Intent{{TerminalReason: ""}}); hint != "" {
		t.Fatalf("hint=%q want empty", hint)
	}
}

// Identical state must render an identical hint, otherwise every planning round
// looks like a new prompt and the prompt hash churns.
func TestTerminalHintIsDeterministic(t *testing.T) {
	a := terminalHintFor([]Intent{{TerminalReason: TerminalMaxTurns}, {TerminalReason: TerminalOutOfScope}})
	b := terminalHintFor([]Intent{{TerminalReason: TerminalOutOfScope}, {TerminalReason: TerminalMaxTurns}})
	if a != b {
		t.Fatalf("order changed the hint:\n%s\n%s", a, b)
	}
}

func TestEveryTerminalReasonHasASpec(t *testing.T) {
	all := []string{
		TerminalCompleted, TerminalMaxTurns, TerminalBudgetDenied, TerminalTimeout,
		TerminalModelError, TerminalPromptTooLong, TerminalApprovalPending,
		TerminalOutOfScope, TerminalToolBlocked, TerminalToolUnsupported,
		TerminalInterrupted, TerminalStopped, TerminalPaused,
	}
	for _, reason := range all {
		spec, ok := terminalSpecs[reason]
		if !ok {
			t.Fatalf("missing spec for %s", reason)
		}
		if strings.TrimSpace(spec.Label) == "" || strings.TrimSpace(spec.Action) == "" {
			t.Fatalf("incomplete spec for %s: %+v", reason, spec)
		}
	}
}
