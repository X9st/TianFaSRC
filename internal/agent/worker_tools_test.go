package agent

import (
	"encoding/json"
	"testing"

	"github.com/X9st/TianFaSRC/internal/llm"
	"github.com/X9st/TianFaSRC/internal/tool"
)

func TestDecisionToolCalls(t *testing.T) {
	decision := workerDecision{ToolCalls: []struct {
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	}{
		{Name: "http.read", Input: json.RawMessage(`{"url":"http://lab/"}`)},
		{Name: "traffic.search", Input: json.RawMessage(`{}`)},
	}}
	calls := decisionToolCalls(decision, 3)
	if len(calls) != 2 || calls[0].Name != "http.read" || calls[0].ID != "call_3_0" {
		t.Fatalf("calls = %+v", calls)
	}
	if string(calls[1].Arguments) != `{}` {
		t.Fatalf("args = %s", calls[1].Arguments)
	}
}

func TestMergeLLMToolsDeduplicates(t *testing.T) {
	existing := []llm.ToolSpec{{Name: "http.read"}}
	merged := mergeLLMTools(existing, []tool.Spec{
		{Name: "http.read", Description: "duplicate"},
		{Name: "mcp__x__y", Description: "mcp"},
	})
	if len(merged) != 2 || merged[1].Name != "mcp__x__y" {
		t.Fatalf("merged = %+v", merged)
	}
}

func TestProviderRejectedTools(t *testing.T) {
	if !providerRejectedTools(&llm.ProviderError{Class: "invalid_request"}) {
		t.Fatal("invalid_request should trigger fallback")
	}
	if providerRejectedTools(&llm.ProviderError{Class: "rate_limit"}) {
		t.Fatal("rate_limit must not trigger fallback")
	}
}

func TestObservedToolIncludesBash(t *testing.T) {
	if !observedTool("bash.run") {
		t.Fatal("bash.run must count as an observation")
	}
	if observedTool("asset.upsert") {
		t.Fatal("asset.upsert is not an observation")
	}
}
