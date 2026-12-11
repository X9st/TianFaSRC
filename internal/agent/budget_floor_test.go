package agent

import "testing"

func TestDefaultsCarryNoTokenAllowance(t *testing.T) {
	cases := []BudgetDecision{defaultBudget(5, 1), defaultBudget(9, 1), defaultBudget(5, 3), minWorkerBudget()}
	for _, budget := range cases {
		if !budget.Valid() {
			t.Fatalf("budget rejected by Valid(): %+v", budget)
		}
		// Token, round and tool-call allowances are retired: 0 means unlimited
		// and wall-clock time is the only binding limit.
		if budget.Tokens != 0 || budget.ModelRounds != 0 || budget.ToolCalls != 0 {
			t.Fatalf("budget %+v still carries a count allowance", budget)
		}
		if budget.Seconds < 15 {
			t.Fatalf("budget %+v has no wall-clock limit", budget)
		}
	}
}

func TestWithFloorRaisesSmallDecisions(t *testing.T) {
	raised := BudgetDecision{ModelRounds: 2, ToolCalls: 2, Tokens: 12000, Seconds: 30}.WithFloor()
	floor := minWorkerBudget()
	if raised.ModelRounds != 0 || raised.ToolCalls != 0 || raised.Tokens != 0 || raised.Seconds != floor.Seconds {
		t.Fatalf("raised=%+v floor=%+v", raised, floor)
	}
}
