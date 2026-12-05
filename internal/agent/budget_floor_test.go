package agent

import "testing"

func TestBudgetFloorRaisesSmallDecision(t *testing.T) {
	small := BudgetDecision{ModelRounds: 2, ToolCalls: 2, Tokens: 12000, Seconds: 45, Reason: "planner decided small"}
	got := small.WithFloor()
	if got.ModelRounds != 4 || got.ToolCalls != 6 || got.Tokens != 24000 || got.Seconds != 90 {
		t.Fatalf("floor not applied: %+v", got)
	}
	if !got.Valid() {
		t.Fatalf("floored decision must stay valid: %+v", got)
	}
	if got.Reason != small.Reason {
		t.Fatalf("floor must not rewrite the planner reason: %q", got.Reason)
	}
}

func TestBudgetFloorKeepsLargeDecision(t *testing.T) {
	large := BudgetDecision{ModelRounds: 6, ToolCalls: 10, Tokens: 60000, Seconds: 240, Reason: "full chain"}
	got := large.WithFloor()
	if got != large {
		t.Fatalf("floor must not lower a larger decision: %+v", got)
	}
}
