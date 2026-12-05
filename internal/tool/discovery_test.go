package tool

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/X9st/TianFaSRC/internal/traffic"
)

func TestDiscoveryPlanCandidatesAndLimits(t *testing.T) {
	parameters := []coverageParameter{{"query", "item_id", "private-object"}, {"json", "callback_url", `"http://example.test/"`}, {"form", "search", "term"}}
	for _, test := range []struct {
		family, method, path, contentType string
		wantLocation                      string
	}{
		{"authorization", "GET", "/items/12", "", "identity"},
		{"idor", "GET", "/items/12", "", "path"},
		{"injection", "POST", "/search", "application/json", "query"},
		{"upload", "POST", "/upload", "multipart/form-data", "body"},
		{"ssrf", "POST", "/fetch", "application/json", "json"},
	} {
		candidates, err := discoveryCandidates(test.family, test.method, test.path, parameters, test.contentType)
		if err != nil || len(candidates) == 0 || candidates[0].Location != test.wantLocation || len(discoverySteps(test.family)) != 3 {
			t.Fatalf("%s: candidates=%+v err=%v", test.family, candidates, err)
		}
		encoded, _ := json.Marshal(candidates)
		if string(encoded) == "" || containsSecret(string(encoded)) {
			t.Fatalf("candidate includes a parameter value: %s", encoded)
		}
	}
	if _, err := discoveryCandidates("upload", "GET", "/items", nil, ""); err == nil {
		t.Fatal("invented upload candidate")
	}
	if _, err := decodeDiscoveryPlan(json.RawMessage(`{"family":"ssrf","source_traffic_id":"11111111-1111-4111-8111-111111111111","url":"http://outside.test"}`)); err == nil {
		t.Fatal("accepted model-selected target URL")
	}
}

func containsSecret(value string) bool {
	for _, secret := range []string{"private-object", "http://example.test/", "term"} {
		if strings.Contains(value, secret) {
			return true
		}
	}
	return false
}

func TestDiscoveryCompareRejectsSimilarAndUnrelatedResponses(t *testing.T) {
	entry := func(path string, status int, digest, requestHash string) traffic.Entry {
		return traffic.Entry{Method: "GET", URL: "https://example.test" + path, StatusCode: status, ResponseBodySHA256: digest, RequestSHA256: &requestHash}
	}
	baseline := entry("/items/12", 200, "object-a", "request-a")
	probe := entry("/items/13", 200, "object-a", "request-b")
	control := entry("/items/14", 404, "missing", "request-c")
	if !sameDiscoveryTarget(baseline, probe, "idor") || sameDiscoveryTarget(baseline, probe, "authorization") || sameDiscoveryTarget(baseline, entry("/other/13", 200, "object-a", "request-b"), "idor") || sameDiscoveryTarget(baseline, entry("/items/12", 200, "object-a", "request-b"), "ssrf") == false {
		t.Fatal("target comparison failed")
	}
	if sameDiscoveryTarget(baseline, traffic.Entry{Method: "GET", URL: "https://outside.test/items/12"}, "idor") {
		t.Fatal("accepted cross-origin comparison")
	}
	if got := assessDiscoveryResponses("idor", []traffic.Entry{baseline, probe, control}, []string{"owner", "owner", ""}); got.State != "inconclusive" {
		t.Fatalf("same identity: %+v", got)
	}
	if got := assessDiscoveryResponses("idor", []traffic.Entry{baseline, probe, probe}, []string{"owner", "guest", ""}); got.State != "inconclusive" {
		t.Fatalf("same negative control: %+v", got)
	}
	if got := assessDiscoveryResponses("idor", []traffic.Entry{baseline, probe, control}, []string{"owner", "guest", ""}); got.State != "review_required" {
		t.Fatalf("human review needed: %+v", got)
	}
	duplicateRequest := entry("/items/14", 404, "missing", "request-b")
	if got := assessDiscoveryResponses("idor", []traffic.Entry{baseline, probe, duplicateRequest}, []string{"owner", "guest", ""}); got.State != "inconclusive" {
		t.Fatalf("duplicate request cannot advance: %+v", got)
	}
	if got := assessDiscoveryResponses("injection", []traffic.Entry{baseline, probe, control}, nil); got.State != "inconclusive" {
		t.Fatalf("similar status cannot confirm: %+v", got)
	}
}
