package agent

import (
	"strings"
	"testing"
)

func TestWorkerToolRulesStayCompact(t *testing.T) {
	rules := workerToolRules(true)
	t.Logf("worker tool rules: %d chars", len(rules))
	if len(rules) > 2800 {
		t.Fatalf("tool rules too long: %d chars", len(rules))
	}
	for _, required := range []string{"http.exchange", "finding.report", "fact.write", "previous_progress", "bash.run", "browser.navigate", "traffic.blob", "discovery.compare", "asset.upsert", "leads:"} {
		if !strings.Contains(rules, required) {
			t.Fatalf("missing %q", required)
		}
	}
	// One browser backend now: the rule must teach ref-first and name both entry
	// points, and it must warn that a ref dies when the page changes under it.
	if !strings.Contains(rules, "browser.snapshot") || !strings.Contains(rules, "ref") {
		t.Fatal("ref-first guidance missing")
	}
	// The batch channel (browser.run) is still exposed in the schema list; the
	// prompt budget is better spent naming the passthrough the model should reach
	// for once the fixed verbs run out.
	if !strings.Contains(rules, "browser.exec") {
		t.Fatal("passthrough channel missing from rules")
	}
	if !strings.Contains(rules, "needs_operator") {
		t.Fatal("captcha parking guidance missing")
	}
	without := workerToolRules(false)
	if strings.Contains(without, "browser.navigate") {
		t.Fatal("browser rules present without a browser")
	}
}
