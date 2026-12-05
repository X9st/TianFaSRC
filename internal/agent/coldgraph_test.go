package agent

import (
	"strings"
	"testing"

	"github.com/X9st/TianFaSRC/internal/llm"
)

func TestColdDigestReadsToolEnvelopes(t *testing.T) {
	rows := []coldRow{
		{ordinal: 2, role: "assistant", content: "我先读首页"},
		{ordinal: 3, role: "user", content: `{"tool_call_id":"t1","tool":"http.exchange","status":"ok","summary":"GET / → 200，nginx","output":"<html>..."}`},
		{ordinal: 4, role: "user", content: "普通观察，没有信封"},
	}
	digest := renderColdDigest(rows, 4, 20)
	if !strings.Contains(digest, "http.exchange [ok] GET / → 200，nginx") {
		t.Fatalf("tool envelope not summarised: %s", digest)
	}
	if !strings.Contains(digest, "我此前的判断") {
		t.Fatalf("assistant line missing: %s", digest)
	}
	if !strings.Contains(digest, "第 2–4 条") {
		t.Fatalf("header missing range: %s", digest)
	}
}

func TestColdDigestStopsAtBudget(t *testing.T) {
	rows := []coldRow{}
	for i := 0; i < 200; i++ {
		rows = append(rows, coldRow{ordinal: i + 2, role: "user", content: strings.Repeat("观察内容", 30)})
	}
	digest := renderColdDigest(rows, 201, 400)
	if len(digest) > coldDigestBudget+200 {
		t.Fatalf("digest grew to %d chars, budget is %d", len(digest), coldDigestBudget)
	}
	if !strings.Contains(digest, "context.search") {
		t.Fatalf("truncated digest should tell the model how to recover: %s", digest)
	}
}

func TestColdDigestSkipsEmptyMessages(t *testing.T) {
	rows := []coldRow{
		{ordinal: 2, role: "assistant", content: "   "},
		{ordinal: 3, role: "assistant", content: "", toolCalls: 2},
	}
	digest := renderColdDigest(rows, 3, 10)
	if !strings.Contains(digest, "发起了 2 个工具调用") {
		t.Fatalf("tool-call-only assistant message lost: %s", digest)
	}
}

func TestApplyColdDigestKeepsSystemAndContext(t *testing.T) {
	messages := []llm.Message{
		{Role: "system", Content: "system"},
		{Role: "user", Content: "context"},
		{Role: "assistant", Content: "a1"},
		{Role: "user", Content: "o1"},
		{Role: "assistant", Content: "a2"},
		{Role: "user", Content: "o2"},
		{Role: "assistant", Content: "a3"},
		{Role: "user", Content: "o3"},
		{Role: "assistant", Content: "a4"},
		{Role: "user", Content: "o4"},
	}
	reduced, ok := applyColdDigest(messages, 5, "DIGEST")
	if !ok {
		t.Fatal("expected the digest to apply")
	}
	if len(reduced) != 3+len(messages)-6 {
		t.Fatalf("len=%d", len(reduced))
	}
	if reduced[0].Content != "system" || reduced[1].Content != "context" {
		t.Fatalf("system or context was replaced: %+v", reduced[:2])
	}
	if reduced[2].Content != "DIGEST" {
		t.Fatalf("digest not inserted at index 2: %q", reduced[2].Content)
	}
	if reduced[3].Content != "a3" {
		t.Fatalf("tail did not survive: %q", reduced[3].Content)
	}
}

// Cutting between a tool call and its result makes the provider reject the
// request, so both halves must refuse the digest.
func TestApplyColdDigestRefusesToOrphanToolPairs(t *testing.T) {
	base := []llm.Message{
		{Role: "system", Content: "system"},
		{Role: "user", Content: "context"},
		{Role: "assistant", Content: "a1"},
		{Role: "user", Content: "o1"},
		{Role: "assistant", Content: "a2"},
		{Role: "tool", Content: "result"},
		{Role: "assistant", Content: "a3"},
		{Role: "user", Content: "o3"},
		{Role: "assistant", Content: "a4"},
		{Role: "user", Content: "o4"},
	}
	// Boundary at 4 would leave the tool result at 5 without its call.
	if _, ok := applyColdDigest(base, 4, "DIGEST"); ok {
		t.Fatal("must not cut before a tool result")
	}
	// Boundary at 5 lands on the tool message itself.
	if _, ok := applyColdDigest(base, 5, "DIGEST"); ok {
		t.Fatal("must not cut on a tool message")
	}
	withCall := append([]llm.Message{}, base...)
	withCall[3] = llm.Message{Role: "assistant", Content: "a1", ToolCalls: []llm.ToolCall{{ID: "t1"}}}
	if _, ok := applyColdDigest(withCall, 3, "DIGEST"); ok {
		t.Fatal("must not cut after an assistant tool call")
	}
}

func TestApplyColdDigestRejectsOutOfRange(t *testing.T) {
	messages := make([]llm.Message, 6)
	for i := range messages {
		messages[i] = llm.Message{Role: "user", Content: "x"}
	}
	messages[0].Role = "system"
	if _, ok := applyColdDigest(messages, 2, "D"); ok {
		t.Fatal("through=2 would drop the context message")
	}
	if _, ok := applyColdDigest(messages, 5, "D"); ok {
		t.Fatal("through at the last index leaves no tail")
	}
	if _, ok := applyColdDigest(messages, 3, "  "); ok {
		t.Fatal("empty digest must be refused")
	}
}
