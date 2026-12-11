package agent

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/X9st/TianFaSRC/internal/llm"
)

// A direction parked on a captcha must not be reopened by the planner: the page
// needs a human, and retrying would fail identically while spending budget.
func TestShouldRequeue(t *testing.T) {
	cases := []struct {
		name    string
		status  string
		reason  string
		attempt int
		max     int
		want    bool
	}{
		{"parked for operator", "blocked", "needs_operator:slider", 0, 3, false},
		{"parked at last attempt", "blocked", "needs_operator:recaptcha", 3, 3, false},
		{"blocked with room", "blocked", "模型主备链暂时不可用", 1, 3, true},
		{"exhausted with room", "exhausted", "预算用尽", 0, 2, true},
		{"exhausted at cap", "exhausted", "预算用尽", 2, 2, false},
		{"done is final", "done", "", 0, 3, false},
		{"stopped is final", "stopped", "", 0, 3, false},
	}
	for _, c := range cases {
		if got := shouldRequeue(c.status, c.reason, c.attempt, c.max); got != c.want {
			t.Errorf("%s: shouldRequeue = %v, want %v", c.name, got, c.want)
		}
	}
}

// A provider rejection must read like something an operator can act on, and must
// be marked so the scheduler refunds the attempt instead of retiring the
// direction for a failure that happened on our side.
func TestProviderFailureReason(t *testing.T) {
	err := &llm.ProviderError{Class: "invalid_request", Status: 413, Detail: "context length exceeded"}
	got := providerFailureReason(err)
	for _, want := range []string{providerReasonPrefix, "413", "上下文"} {
		if !strings.Contains(got, want) {
			t.Errorf("reason %q missing %q", got, want)
		}
	}
	if plain := providerFailureReason(errors.New("boom")); plain != "boom" {
		t.Errorf("non-provider error changed: %q", plain)
	}
}

func TestProviderDetailKeepsStatusAndBody(t *testing.T) {
	err := &llm.ProviderError{Class: "invalid_request", Status: 400, Detail: `{"error":"tools[3].schema is invalid"}`}
	got := providerDetail(err)
	if !strings.Contains(got, "HTTP 400") || !strings.Contains(got, "tools[3]") {
		t.Fatalf("detail lost the diagnosis: %q", got)
	}
	if providerDetail(errors.New("plain")) != "" {
		t.Fatal("non-provider error should not fill detail")
	}
	long := &llm.ProviderError{Class: "invalid_request", Status: 413, Detail: strings.Repeat("x", 900)}
	if len(providerDetail(long)) > 620 {
		t.Fatal("detail must be capped")
	}
}

// A run killed by a restart must be visible to its replacement: leaving
// "interrupted" out of the lookup meant the new run started blind.
func TestProgressQueryIncludesInterrupted(t *testing.T) {
	raw := readFile(t, "resume.go")
	for _, want := range []string{"'interrupted'", `progress["interrupted"] = true`, "content<>''"} {
		if !strings.Contains(raw, want) {
			t.Errorf("resume.go missing %q", want)
		}
	}
}

func readFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	return string(data)
}
