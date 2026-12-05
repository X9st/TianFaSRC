package agent

import (
	"strings"
	"testing"
)

func TestWorkerToolRulesStayCompact(t *testing.T) {
	rules := workerToolRules(true, true)
	t.Logf("worker tool rules: %d chars", len(rules))
	if len(rules) > 2800 {
		t.Fatalf("tool rules too long: %d chars", len(rules))
	}
	for _, required := range []string{"http.exchange", "finding.report", "fact.write", "previous_progress", "bash.run", "browser.navigate", "traffic.blob", "discovery.compare", "asset.upsert", "leads:"} {
		if !strings.Contains(rules, required) {
			t.Fatalf("missing %q", required)
		}
	}
	if strings.Contains(rules, "browser.run{url") {
		t.Fatal("legacy browser syntax leaked into MCP mode")
	}
	legacy := workerToolRules(false, true)
	if !strings.Contains(legacy, "browser.run{url") || strings.Contains(legacy, "browser.navigate") {
		t.Fatal("legacy browser rules wrong")
	}
	if len(legacy) > 2800 {
		t.Fatalf("legacy rules too long: %d", len(legacy))
	}
}
