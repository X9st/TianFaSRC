package tool

import "testing"

func TestNeedsApprovalOnlyInApprovalMode(t *testing.T) {
	d := Dispatcher{}
	if d.needsApproval("graded", "bash.run") || d.needsApproval("autonomous", "http.exchange") {
		t.Fatal("only explicit approval mode may pause a tool call")
	}
	if !d.needsApproval("approval", "bash.run") || !d.needsApproval("approval", "mcp__x__y") {
		t.Fatal("approval mode must still gate risky tools")
	}
	if d.needsApproval("approval", "http.read") {
		t.Fatal("read-only HTTP must not require approval")
	}
}

func TestDangerousGuardIsOptIn(t *testing.T) {
	t.Setenv("TIANFA_DANGEROUS_GUARD", "")
	if dangerousGuardEnabled() {
		t.Fatal("guard must default off")
	}
	t.Setenv("TIANFA_DANGEROUS_GUARD", "1")
	if !dangerousGuardEnabled() {
		t.Fatal("guard must be enabled with =1")
	}
}
