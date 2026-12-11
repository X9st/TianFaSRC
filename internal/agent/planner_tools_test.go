package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/X9st/TianFaSRC/internal/llm"
)

func TestPlannerToolSpecsAreValid(t *testing.T) {
	tools := plannerTools{}
	specs := tools.Specs()
	if len(specs) < 8 {
		t.Fatalf("specs=%d", len(specs))
	}
	seen := map[string]bool{}
	for _, spec := range specs {
		if spec.Name == "" || spec.Description == "" || len(spec.Schema) == 0 {
			t.Fatalf("empty spec: %+v", spec)
		}
		if seen[spec.Name] {
			t.Fatalf("duplicate %s", spec.Name)
		}
		seen[spec.Name] = true
		var schema map[string]any
		if err := json.Unmarshal(spec.Schema, &schema); err != nil || schema["type"] != "object" {
			t.Fatalf("%s schema=%s err=%v", spec.Name, spec.Schema, err)
		}
	}
	for _, name := range []string{"graph.overview", "fact.list", "asset.list", "trace.search", "traffic.coverage"} {
		if !seen[name] {
			t.Fatalf("missing %s", name)
		}
	}
}

func TestClamp(t *testing.T) {
	if clamp(0, 20, 50) != 20 || clamp(100, 20, 50) != 50 || clamp(7, 20, 50) != 7 {
		t.Fatal("clamp")
	}
}

func TestValidateLeadDecisions(t *testing.T) {
	open := []string{"a", "b"}
	if err := validateLeadDecisions([]leadDecision{{ID: "a", Action: "consumed"}, {ID: "b", Action: "declined", Reason: "out of scope"}}, open); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name      string
		decisions []leadDecision
	}{
		{"missing", []leadDecision{{ID: "a", Action: "consumed"}}},
		{"unknown", []leadDecision{{ID: "a", Action: "consumed"}, {ID: "b", Action: "declined", Reason: "x"}, {ID: "c", Action: "consumed"}}},
		{"declined-no-reason", []leadDecision{{ID: "a", Action: "consumed"}, {ID: "b", Action: "declined"}}},
		{"bad-action", []leadDecision{{ID: "a", Action: "maybe"}, {ID: "b", Action: "declined", Reason: "x"}}},
	}
	for _, tc := range cases {
		if err := validateLeadDecisions(tc.decisions, open); err == nil {
			t.Fatalf("%s: expected rejection", tc.name)
		}
	}
}

func TestSourceWindow(t *testing.T) {
	lines := make([]string, 300)
	for i := range lines {
		lines[i] = strings.Repeat("x", 10)
	}
	start, end, truncated, selected, ok := sourceWindow(lines, 0, 0)
	if !ok || start != 1 || end != plannerSourceWindow || !truncated || len(selected) != plannerSourceWindow {
		t.Fatalf("default window: start=%d end=%d truncated=%v len=%d", start, end, truncated, len(selected))
	}
	if _, _, _, _, ok := sourceWindow(lines, 400, 0); ok {
		t.Fatal("start past EOF must be rejected")
	}
	if _, _, _, _, ok := sourceWindow(lines, 10, 5); !ok {
		t.Fatal("reversed range must be clamped, not rejected")
	}
	start, end, truncated, _, ok = sourceWindow(lines, 10, 5)
	if !ok || start != 10 || end != 10 || !truncated {
		t.Fatalf("reversed clamp: start=%d end=%d truncated=%v", start, end, truncated)
	}
	big := []string{strings.Repeat("y", plannerSourceBytes), "tail"}
	_, end, truncated, selected, ok = sourceWindow(big, 1, 2)
	if !ok || end != 1 || !truncated || len(selected) != 1 {
		t.Fatalf("byte cap: end=%d truncated=%v len=%d", end, truncated, len(selected))
	}
}

func TestPlannerSchemaNeverEmitsNullRequired(t *testing.T) {
	for _, spec := range (plannerTools{}).Specs() {
		var decoded map[string]any
		if err := json.Unmarshal(spec.Schema, &decoded); err != nil {
			t.Fatalf("%s: %v", spec.Name, err)
		}
		if value, ok := decoded["required"]; ok {
			if _, ok := value.([]any); !ok {
				t.Fatalf("%s: required must be an array, got %v", spec.Name, value)
			}
		}
	}
}

func TestCompactToolResult(t *testing.T) {
	small := `{"ok":true}`
	if got := compactToolResult(small); got != small {
		t.Fatalf("small result must pass through, got %q", got)
	}
	large := strings.Repeat("端点 -> /api/Products\n", 600)
	got := compactToolResult(large)
	if !strings.Contains(got, `"compacted":true`) {
		t.Fatalf("large result must be enveloped: %q", got[:80])
	}
	var decoded struct {
		Compacted bool   `json:"compacted"`
		Bytes     int    `json:"bytes"`
		Head      string `json:"head"`
		Note      string `json:"note"`
	}
	if err := json.Unmarshal([]byte(got), &decoded); err != nil {
		t.Fatalf("envelope must stay valid JSON: %v", err)
	}
	if !decoded.Compacted || decoded.Bytes != len(large) || decoded.Head == "" || decoded.Note == "" {
		t.Fatalf("bad envelope: %+v", decoded)
	}
	if !strings.HasPrefix(large, decoded.Head) {
		t.Fatal("head must be a prefix of the original result")
	}
}

func TestToolCallSignatureIgnoresOrderAndWhitespace(t *testing.T) {
	a := []llm.ToolCall{{Name: "asset.list", Arguments: json.RawMessage(`{"limit":50,"kind":"endpoint"}`)}, {Name: "graph.overview", Arguments: json.RawMessage(`{}`)}}
	b := []llm.ToolCall{{Name: "graph.overview", Arguments: json.RawMessage(`{ }`)}, {Name: "asset.list", Arguments: json.RawMessage("{ \"kind\": \"endpoint\", \"limit\": 50 }")}}
	if toolCallSignature(a) != toolCallSignature(b) {
		t.Fatalf("signatures differ:/n%s/n%s", toolCallSignature(a), toolCallSignature(b))
	}
	c := []llm.ToolCall{{Name: "asset.list", Arguments: json.RawMessage(`{"limit":10,"kind":"endpoint"}`)}}
	if toolCallSignature(a) == toolCallSignature(c) {
		t.Fatal("different arguments must not collide")
	}
}

func TestAgeToolResult(t *testing.T) {
	small := `{"ok":true}`
	if got := ageToolResult(small); got != small {
		t.Fatalf("small observation must pass through: %q", got)
	}
	large := strings.Repeat("HTTP/1.1 200 OK\n", 400)
	aged := ageToolResult(large)
	var decoded struct {
		Aged  bool   `json:"aged"`
		Bytes int    `json:"bytes"`
		Head  string `json:"head"`
	}
	if err := json.Unmarshal([]byte(aged), &decoded); err != nil {
		t.Fatalf("aged envelope must be JSON: %v", err)
	}
	if !decoded.Aged || decoded.Bytes != len(large) || !strings.HasPrefix(large, decoded.Head) {
		t.Fatalf("bad aged envelope: %+v", decoded)
	}
	if again := ageToolResult(aged); again != aged {
		t.Fatal("aging must be idempotent")
	}
}

func TestAgeStaleToolResultsKeepsCurrentRound(t *testing.T) {
	messages := []llm.Message{
		{Role: "system", Content: "policy"},
		{Role: "assistant", ToolCalls: []llm.ToolCall{{ID: "old"}}},
		{Role: "tool", ToolCallID: "old", Content: strings.Repeat("x", 5000)},
		{Role: "tool", ToolCallID: "new", Content: strings.Repeat("y", 5000)},
	}
	ageStaleToolResults(messages, map[string]bool{"new": true})
	if len(messages[2].Content) >= 5000 || !strings.HasPrefix(messages[2].Content, `{"aged":true`) {
		t.Fatalf("stale tool result not aged: %d bytes", len(messages[2].Content))
	}
	if len(messages[3].Content) != 5000 {
		t.Fatalf("current round must stay intact: %d bytes", len(messages[3].Content))
	}
	if messages[0].Content != "policy" || messages[1].Role != "assistant" {
		t.Fatal("non-tool messages must not be touched")
	}
}
