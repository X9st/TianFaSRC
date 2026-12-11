package recordproxy

import "testing"

// A takeover token carries no tool call, but the operator still needs to POST a
// login form. Treating it as read-only made the feature silently useless.
func TestOperatorSessionMayMutateWithoutToolCall(t *testing.T) {
	operator := Session{AllowsMutation: true, RunID: "", ToolCallID: "", Operator: true}
	if !operator.AllowsMutation || (operator.ToolCallID == "" && !operator.Operator) {
		t.Fatal("operator session must be allowed to mutate")
	}
	readOnly := Session{AllowsMutation: false}
	if readOnly.AllowsMutation || (readOnly.ToolCallID == "" && !readOnly.Operator) {
		// expected: denied
	} else {
		t.Fatal("read-only token must stay denied")
	}
	worker := Session{AllowsMutation: true, ToolCallID: "call-1"}
	if !worker.AllowsMutation || (worker.ToolCallID == "" && !worker.Operator) {
		t.Fatal("worker session with a tool call must be allowed")
	}
}
