package finding

import "testing"

func TestVulnerabilityFamilyCollapsesSynonyms(t *testing.T) {
	cases := []string{"IDOR", "idor", "Broken Object Level Authorization (IDOR)", "BOLA", "对象级越权", "越权访问"}
	for _, value := range cases {
		if got := vulnerabilityFamily(value); got != "idor" {
			t.Fatalf("family(%q)=%q", value, got)
		}
	}
	if got := vulnerabilityFamily("SQL Injection"); got != "sqli" {
		t.Fatalf("sql family=%q", got)
	}
	if got := vulnerabilityFamily("SSRF"); got != "ssrf" {
		t.Fatalf("ssrf family=%q", got)
	}
	if got := vulnerabilityFamily("Open Redirect"); got != "open redirect" {
		t.Fatalf("unknown family must be preserved: %q", got)
	}
}

func TestNormalizeFindingLocationCollapsesObjectIDs(t *testing.T) {
	cases := map[string]string{
		"GET /gateway/parcels/1002":                                "/gateway/parcels/{id}",
		"/gateway/parcels/1003/":                                   "/gateway/parcels/{id}",
		"/gateway/parcels/{id}":                                    "/gateway/parcels/{id}",
		"POST /api/users/01a22cdc-6428-7928-9d7a-28b58fdc6c7f?x=1": "/api/users/{id}",
	}
	for input, want := range cases {
		if got := normalizeFindingLocation(input); got != want {
			t.Fatalf("normalize(%q)=%q want %q", input, got, want)
		}
	}
}

func TestFindingFingerprintMergesSameRootCause(t *testing.T) {
	base := findingFingerprint("org", "endpoint:http://lab/gateway/parcels/{id}", "IDOR", "GET /gateway/parcels/1002")
	same := findingFingerprint("org", "endpoint:http://lab/gateway/parcels/{id}", "对象级越权", "/gateway/parcels/1003")
	if base != same {
		t.Fatal("same root cause must share a fingerprint")
	}
	other := findingFingerprint("org", "endpoint:http://lab/gateway/parcels/{id}", "IDOR", "/gateway/orders/7")
	if base == other {
		t.Fatal("different locations must not merge")
	}
	otherType := findingFingerprint("org", "endpoint:http://lab/gateway/parcels/{id}", "SSRF", "GET /gateway/parcels/1002")
	if base == otherType {
		t.Fatal("different vulnerability families must not merge")
	}
}

// TestFingerprintIgnoresLocationCommentary pins the case that produced three
// findings for one IDOR: the model appends Chinese commentary to the location.
func TestFingerprintIgnoresLocationCommentary(t *testing.T) {
	variants := []string{
		"http://lab-juice:3000/rest/basket/31",
		"http://lab-juice:3000/rest/basket/{id}（本次验证 id=30 与 id=31）",
		"http://lab-juice:3000/rest/basket/{id}（具体：/rest/basket/31，对照 /rest/basket/30）",
	}
	first := findingFingerprint("org", "lab-juice:3000", "IDOR", variants[0])
	for _, variant := range variants[1:] {
		if got := findingFingerprint("org", "lab-juice:3000", "IDOR", variant); got != first {
			t.Fatalf("variant %q produced a different fingerprint", variant)
		}
	}
}
