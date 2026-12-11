package tool

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSummarizeCoverageGroupsAndOmitsQueryValues(t *testing.T) {
	report := summarizeCoverage([]coverageRow{
		{method: "GET", url: "https://EXAMPLE.test/api?id=secret-value&sort=asc", status: 200, identity: "first"},
		{method: "GET", url: "https://example.test/api?id=other", status: 403, identity: "second"},
		{method: "POST", url: "https://example.test/api", status: 201},
	})
	if report.EntriesScanned != 3 || report.Truncated || len(report.Endpoints) != 2 {
		t.Fatalf("report=%+v", report)
	}
	first := report.Endpoints[0]
	if first.Host != "example.test" || first.Path != "/api" || first.Method != "GET" || first.Requests != 2 || len(first.StatusCodes) != 2 || len(first.QueryParameters) != 2 || len(first.AuthProfileIDs) != 2 {
		t.Fatalf("endpoint=%+v", first)
	}
	encoded, _ := json.Marshal(report)
	if strings.Contains(string(encoded), "secret-value") || strings.Contains(string(encoded), "other") {
		t.Fatalf("query value leaked: %s", encoded)
	}
}
func TestCoverageInputRejectsUnexpectedFields(t *testing.T) {
	if err := validateCoverage(json.RawMessage(`{"task_id":"other"}`)); err == nil {
		t.Fatal("model selected task")
	}
}

func TestCoverageCellsSeparateIdentityValueAndProof(t *testing.T) {
	first := "11111111-1111-4111-8111-111111111111"
	second := "22222222-2222-4222-8222-222222222222"
	report := summarizeCoverageWithIdentities([]coverageRow{
		{id: "traffic-1", method: "GET", url: "https://example.test/items?id=owner-1", status: 200, identity: first, parameters: []coverageParameter{{"json", "kind", `"a"`}}},
		{id: "traffic-2", method: "GET", url: "https://example.test/items?id=owner-2", status: 200, identity: first, findingID: "finding-1"},
	}, []coverageIdentity{{first, "https://example.test:443"}, {second, "https://example.test:443"}, {"third", "https://outside.test:443"}})
	if len(report.Cells) != 6 {
		t.Fatalf("cells=%+v", report.Cells)
	}
	var observed, untested, evidenced bool
	for _, cell := range report.Cells {
		if cell.AuthProfileID == "third" {
			t.Fatal("cross-origin identity inferred")
		}
		if cell.Parameter == "id" && cell.AuthProfileID == first {
			evidenced = cell.State == "evidenced" && cell.ValueVariants == 2 && cell.Requests == 2 && len(cell.FindingIDs) == 1
		}
		if cell.Parameter == "id" && cell.AuthProfileID == second {
			untested = cell.State == "untested" && cell.Requests == 0
		}
		if cell.Parameter == "kind" && cell.AuthProfileID == first {
			observed = cell.State == "observed" && cell.Location == "json"
		}
	}
	if !observed || !untested || !evidenced {
		t.Fatalf("cells=%+v", report.Cells)
	}
	encoded, _ := json.Marshal(report)
	if strings.Contains(string(encoded), "owner-1") || strings.Contains(string(encoded), "owner-2") {
		t.Fatalf("values leaked: %s", encoded)
	}
}

func TestRequestParametersBoundedAndNoValuesInReport(t *testing.T) {
	raw := []byte("POST /items HTTP/1.1\r\nHost: example.test\r\nContent-Type: application/json\r\nContent-Length: 34\r\n\r\n{\"item_id\":\"secret\",\"role\":\"user\"}")
	params := requestParameters(raw)
	if len(params) != 2 {
		t.Fatalf("params=%+v", params)
	}
	report := summarizeCoverage([]coverageRow{{method: "POST", url: "https://example.test/items", parameters: params}})
	encoded, _ := json.Marshal(report)
	if strings.Contains(string(encoded), "secret") || strings.Contains(string(encoded), "user") {
		t.Fatalf("body values leaked: %s", encoded)
	}
}
