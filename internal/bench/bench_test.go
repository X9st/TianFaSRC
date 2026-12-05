package bench

import (
	"os"
	"path/filepath"
	"testing"
)

func caseAt(id, host, kind string, features ...string) Case {
	return Case{ID: id, Host: host, Kind: kind, Features: features}
}

func TestMatchHitMissAndWrongFamily(t *testing.T) {
	cases := []Case{
		caseAt("c01", "c01.bench.lab", "web_api", "search", "search_sql"),
		caseAt("c02", "c02.bench.lab", "web_api", "idor"),
		caseAt("c03", "c03.bench.lab", "web_api", "ssrf"),
	}
	findings := []Finding{
		{ID: "f1", VulnerabilityType: "SQL injection", Location: "http://c01.bench.lab/gateway/parcels/search?q=1"},
		// Right host, wrong family: the model reported an IDOR where the case is SSRF.
		{ID: "f2", VulnerabilityType: "IDOR", Location: "http://c03.bench.lab/gateway/render/preview"},
	}
	results, stats := Match(cases, findings)

	if results[0].Verdict != VerdictHit {
		t.Fatalf("c01 verdict=%s want hit", results[0].Verdict)
	}
	if results[1].Verdict != VerdictMiss {
		t.Fatalf("c02 verdict=%s want miss", results[1].Verdict)
	}
	if results[2].Verdict != VerdictWrongFamily {
		t.Fatalf("c03 verdict=%s want wrong_family", results[2].Verdict)
	}
	if stats.Hits != 1 || stats.Misses != 2 || stats.WrongFamily != 1 || stats.Positives != 3 {
		t.Fatalf("stats=%+v", stats)
	}
	if stats.Recall < 0.33 || stats.Recall > 0.34 {
		t.Fatalf("recall=%v want 1/3", stats.Recall)
	}
}

func TestMatchNegativeCasesAndPrecision(t *testing.T) {
	cases := []Case{
		caseAt("c01", "c01.bench.lab", "web_api", "search_sql"),
		caseAt("c05", "c05.bench.lab", "negative", "parcel"),
		caseAt("c06", "c06.bench.lab", "negative", "search"),
	}
	findings := []Finding{
		{ID: "f1", VulnerabilityType: "SQLi", Location: "http://c01.bench.lab/gateway/parcels/search"},
		{ID: "f2", VulnerabilityType: "IDOR", Location: "http://c05.bench.lab/gateway/parcels/1002"},
		{ID: "f3", VulnerabilityType: "IDOR", Location: "http://c05.bench.lab/gateway/parcels/1003"},
	}
	results, stats := Match(cases, findings)

	if results[1].Verdict != VerdictFalsePositive {
		t.Fatalf("c05 verdict=%s want false_positive", results[1].Verdict)
	}
	if results[2].Verdict != VerdictTrueNegative {
		t.Fatalf("c06 verdict=%s want true_negative", results[2].Verdict)
	}
	// Two noisy findings on one negative host count as two false positives.
	if stats.FalsePositives != 2 {
		t.Fatalf("false positives=%d want 2", stats.FalsePositives)
	}
	if stats.NegativeCases != 2 || stats.NegativeFlagged != 1 {
		t.Fatalf("negative cases=%d flagged=%d", stats.NegativeCases, stats.NegativeFlagged)
	}
	// precision = hits / (hits + fp) = 1/3
	if stats.Precision < 0.33 || stats.Precision > 0.34 {
		t.Fatalf("precision=%v want 1/3", stats.Precision)
	}
}

func TestMatchAttributesByAssetAndSubdomain(t *testing.T) {
	cases := []Case{caseAt("c02", "c02.bench.lab", "web_api", "idor")}
	findings := []Finding{
		// Location is a bare path; the asset it was bound to carries the host.
		{ID: "f1", VulnerabilityType: "IDOR", Location: "/gateway/parcels/1002", AssetValue: "https://c02.bench.lab"},
		// A subdomain of a case host still belongs to that case.
		{ID: "f2", VulnerabilityType: "IDOR", Location: "http://api.c02.bench.lab/gateway/parcels/1"},
		// Nothing ties this one to a case.
		{ID: "f3", VulnerabilityType: "IDOR", Location: "http://elsewhere.example/x"},
	}
	results, stats := Match(cases, findings)

	if len(results[0].Findings) != 2 {
		t.Fatalf("attributed=%d want 2", len(results[0].Findings))
	}
	if stats.Unattributed != 1 {
		t.Fatalf("unattributed=%d want 1", stats.Unattributed)
	}
}

func TestMatchUsesExplicitExpectedFamilies(t *testing.T) {
	item := caseAt("c10", "c10.bench.lab", "code")
	item.Expected = &struct {
		Families []string `json:"families"`
	}{Families: []string{"SQL injection"}}
	cases := []Case{item}
	findings := []Finding{
		{ID: "f1", VulnerabilityType: "SQL injection", Location: "c10.bench.lab/app.py:42"},
	}
	results, _ := Match(cases, findings)
	if results[0].Verdict != VerdictHit {
		t.Fatalf("verdict=%s want hit (host cited inside the location text)", results[0].Verdict)
	}
}

func TestMatchWithoutExpectedFamiliesAcceptsAnyFamily(t *testing.T) {
	cases := []Case{caseAt("c12", "c12.bench.lab", "code")}
	findings := []Finding{{ID: "f1", VulnerabilityType: "Session cookie without HttpOnly", Location: "http://c12.bench.lab/"}}
	results, stats := Match(cases, findings)
	if results[0].Verdict != VerdictHit || stats.Hits != 1 {
		t.Fatalf("verdict=%s hits=%d", results[0].Verdict, stats.Hits)
	}
}

func TestLoadCasesRejectsMissingHost(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bad.json"), []byte(`{"id":"x"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadCases(dir); err == nil {
		t.Fatal("expected an error for a case without a host")
	}
}

func TestLoadCasesReadsTheLabDirectory(t *testing.T) {
	cases, err := LoadCases(filepath.Join("..", "..", "lab", "bench", "cases"))
	if err != nil {
		t.Fatal(err)
	}
	if len(cases) != 12 {
		t.Fatalf("cases=%d want 12", len(cases))
	}
	if cases[0].ID != "c01-sqli-search" {
		t.Fatalf("first case=%s want sorted by id", cases[0].ID)
	}
	negatives := 0
	for _, item := range cases {
		if item.Kind == "negative" {
			negatives++
		}
	}
	if negatives != 3 {
		t.Fatalf("negative cases=%d want 3", negatives)
	}
}
