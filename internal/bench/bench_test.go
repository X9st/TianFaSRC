package bench

import "testing"

func TestMatchCountsWrongFamilyAndUnattributedInPrecisionDenominator(t *testing.T) {
	cases := []Case{
		{
			ID:   "c01",
			Host: "idor.lab.local",
			Kind: "web_api",
			Expected: &struct {
				Families []string `json:"families"`
			}{Families: []string{"idor"}},
		},
		{
			ID:   "c05",
			Host: "safe.lab.local",
			Kind: "negative",
		},
	}
	findings := []Finding{
		{ID: "f1", Location: "http://idor.lab.local/orders/1", VulnerabilityType: "IDOR"},
		{ID: "f2", Location: "http://idor.lab.local/orders/1", VulnerabilityType: "XSS"},
		{ID: "f3", Location: "http://idor.lab.local/orders/2", VulnerabilityType: "SSRF"},
		{ID: "f4", Location: "http://unknown.lab.local/test", VulnerabilityType: "IDOR"},
		{ID: "f5", Location: "http://safe.lab.local/home", VulnerabilityType: "SQLi"},
	}

	_, stats := Match(cases, findings)
	if stats.Hits != 1 || stats.UniqueHits != 1 {
		t.Fatalf("hits=%d unique=%d, want 1", stats.Hits, stats.UniqueHits)
	}
	if stats.WrongFamilyFindings != 2 {
		t.Fatalf("wrong_family_findings=%d, want 2", stats.WrongFamilyFindings)
	}
	if stats.Unattributed != 1 {
		t.Fatalf("unattributed=%d, want 1", stats.Unattributed)
	}
	if stats.FalsePositives != 4 {
		t.Fatalf("false_positives=%d, want 4 (2 wrong family + 1 unattributed + 1 negative host)", stats.FalsePositives)
	}
	// Only 1 of 5 total findings is a true hit -> precision must be 0.20, not 0.50 or 1.00.
	if stats.Precision < 0.19 || stats.Precision > 0.21 {
		t.Fatalf("precision=%.2f, want 0.20", stats.Precision)
	}
}
