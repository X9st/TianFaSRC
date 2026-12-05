package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

func toolSpecs() []ToolSpec {
	return []ToolSpec{{
		Name:        "http.read",
		Description: "read a URL",
		Schema:      json.RawMessage(`{"type":"object","properties":{"url":{"type":"string"}},"required":["url"]}`),
	}}
}

func TestNativeToolCallsAcrossFormats(t *testing.T) {
	tests := []struct {
		name, format, response string
	}{
		{
			name:     "chat",
			format:   "openai-chat",
			response: `{"choices":[{"message":{"content":"","tool_calls":[{"id":"call_1","type":"function","function":{"name":"http.read","arguments":"{\"url\":\"http://lab/\"}"}}]}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`,
		},
		{
			name:     "responses",
			format:   "openai-responses",
			response: `{"output":[{"type":"function_call","call_id":"call_2","name":"http.read","arguments":"{\"url\":\"http://lab/\"}"}],"usage":{"input_tokens":10,"output_tokens":5}}`,
		},
		{
			name:     "anthropic",
			format:   "anthropic",
			response: `{"content":[{"type":"text","text":"checking"},{"type":"tool_use","id":"toolu_1","name":"http.read","input":{"url":"http://lab/"}}],"usage":{"input_tokens":10,"output_tokens":5}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var body map[string]any
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				raw, _ := io.ReadAll(r.Body)
				if err := json.Unmarshal(raw, &body); err != nil {
					t.Error(err)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(tt.response))
			}))
			defer server.Close()
			profile := Profile{Format: tt.format, BaseURL: server.URL + "/v1", Model: "stub", MaxOutputTokens: 64}
			out, err := (HTTPProvider{}).CompleteTools(context.Background(), profile, "secret", []Message{
				{Role: "system", Content: "policy"},
				{Role: "user", Content: "go"},
			}, toolSpecs())
			if err != nil {
				t.Fatal(err)
			}
			if len(out.ToolCalls) != 1 || out.ToolCalls[0].Name != "http.read" {
				t.Fatalf("tool calls = %+v", out.ToolCalls)
			}
			var args map[string]string
			if err := json.Unmarshal(out.ToolCalls[0].Arguments, &args); err != nil || args["url"] != "http://lab/" {
				t.Fatalf("arguments = %s (%v)", out.ToolCalls[0].Arguments, err)
			}
			tools, _ := body["tools"].([]any)
			if len(tools) != 1 {
				t.Fatalf("request tools = %v", body["tools"])
			}
			first, _ := tools[0].(map[string]any)
			// Providers only accept ^[a-zA-Z0-9_-]+$, so the dotted internal
			// name must reach the wire as http__read.
			switch tt.format {
			case "anthropic":
				if first["name"] != "http__read" || first["input_schema"] == nil {
					t.Fatalf("anthropic tool = %v", first)
				}
			case "openai-responses":
				if first["name"] != "http__read" || first["parameters"] == nil {
					t.Fatalf("responses tool = %v", first)
				}
			default:
				inner, _ := first["function"].(map[string]any)
				if inner["name"] != "http__read" || inner["parameters"] == nil {
					t.Fatalf("chat tool = %v", first)
				}
			}
		})
	}
}

func TestStreamingToolCallAccumulation(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"call_1","function":{"name":"http.read","arguments":"{\"url\":"}}]}}]}`,
		"",
		`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"http://lab/\"}"}}]}}]}`,
		"",
		`data: [DONE]`,
		"",
	}, "\n")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, stream)
	}))
	defer server.Close()
	profile := Profile{Format: "openai-chat", BaseURL: server.URL + "/v1", Model: "stub", MaxOutputTokens: 64, Stream: true}
	out, err := (HTTPProvider{}).CompleteTools(context.Background(), profile, "secret", []Message{{Role: "user", Content: "go"}}, toolSpecs())
	if err != nil {
		t.Fatal(err)
	}
	if len(out.ToolCalls) != 1 || out.ToolCalls[0].Name != "http.read" {
		t.Fatalf("tool calls = %+v", out.ToolCalls)
	}
	if !strings.Contains(string(out.ToolCalls[0].Arguments), "http://lab/") {
		t.Fatalf("arguments = %s", out.ToolCalls[0].Arguments)
	}
}

func TestAnthropicStreamingToolCall(t *testing.T) {
	stream := strings.Join([]string{
		`data: {"type":"message_start","message":{"usage":{"input_tokens":3}}}`,
		"",
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"toolu_1","name":"http.read"}}`,
		"",
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"url\":\"http://lab/\"}"}}`,
		"",
		`data: {"type":"message_stop"}`,
		"",
	}, "\n")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, stream)
	}))
	defer server.Close()
	profile := Profile{Format: "anthropic", BaseURL: server.URL + "/v1", Model: "stub", MaxOutputTokens: 64, Stream: true}
	out, err := (HTTPProvider{}).CompleteTools(context.Background(), profile, "secret", []Message{{Role: "user", Content: "go"}}, toolSpecs())
	if err != nil {
		t.Fatal(err)
	}
	if len(out.ToolCalls) != 1 || out.ToolCalls[0].ID != "toolu_1" {
		t.Fatalf("tool calls = %+v", out.ToolCalls)
	}
	if !strings.Contains(string(out.ToolCalls[0].Arguments), "http://lab/") {
		t.Fatalf("arguments = %s", out.ToolCalls[0].Arguments)
	}
}

func TestAnthropicMessageEncodingMergesToolResults(t *testing.T) {
	messages := []Message{
		{Role: "system", Content: "policy"},
		{Role: "user", Content: "go"},
		{Role: "assistant", Content: "", ToolCalls: []ToolCall{{ID: "call_1", Name: "http.read", Arguments: json.RawMessage(`{"url":"http://lab/"}`)}}},
		{Role: "tool", ToolCallID: "call_1", Name: "http.read", Content: "ok"},
		{Role: "assistant", Content: "done"},
	}
	encoded := encodeAnthropicMessages(messages)
	if len(encoded) != 4 {
		t.Fatalf("turns = %d: %+v", len(encoded), encoded)
	}
	first := encoded[1]["content"].([]map[string]any)
	if first[0]["type"] != "tool_use" || first[0]["id"] != "call_1" {
		t.Fatalf("assistant blocks = %+v", first)
	}
	second := encoded[2]["content"].([]map[string]any)
	if second[0]["type"] != "tool_result" || second[0]["tool_use_id"] != "call_1" {
		t.Fatalf("tool result blocks = %+v", second)
	}
}

func TestWireToolName(t *testing.T) {
	cases := map[string]string{
		"graph.overview":    "graph__overview",
		"bash.run":          "bash__run",
		"mcp__fofa__search": "mcp__fofa__search",
		"a b":               "a__b",
		"":                  "tool",
	}
	for input, want := range cases {
		if got := WireToolName(input); got != want {
			t.Fatalf("%q => %q, want %q", input, got, want)
		}
	}
	for _, spec := range []ToolSpec{{Name: "graph.overview"}, {Name: "traffic.blob"}, {Name: "mcp__probe__probe"}} {
		encoded := WireToolName(spec.Name)
		if !regexp.MustCompile(`^[a-zA-Z0-9_-]+$`).MatchString(encoded) {
			t.Fatalf("wire name %q is not provider safe", encoded)
		}
	}
}

func TestDecodeToolNamesRoundTrip(t *testing.T) {
	tools := []ToolSpec{{Name: "graph.overview"}, {Name: "bash.run"}}
	calls := []ToolCall{{Name: "graph__overview"}, {Name: "bash__run"}, {Name: "unknown__tool"}}
	DecodeToolNames(calls, tools)
	if calls[0].Name != "graph.overview" || calls[1].Name != "bash.run" {
		t.Fatalf("decoded=%q,%q", calls[0].Name, calls[1].Name)
	}
	if calls[2].Name != "unknown__tool" {
		t.Fatalf("unknown name must stay untouched, got %q", calls[2].Name)
	}
}
