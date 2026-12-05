package tool

import (
	"encoding/json"
	"testing"
)

func reportJSON(extra string) json.RawMessage {
	base := `{"title":"SQL 注入","vulnerability_type":"sql_injection","location":"/search?q=","severity":"high"`
	if extra != "" {
		base += "," + extra
	}
	return json.RawMessage(base + "}")
}

func TestDecodeFindingReportAllowsServerDerivedAsset(t *testing.T) {
	value, err := decodeFindingReport(reportJSON(""))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(value.AssetIDs) != 0 || len(value.EvidenceIDs) != 0 {
		t.Fatalf("unexpected ids: %+v", value)
	}
}

func TestDecodeFindingReportAcceptsEvidenceIDs(t *testing.T) {
	value, err := decodeFindingReport(reportJSON(`"evidence_ids":["01a22c6d-f00d-7601-99fa-4fed9d2544da","01a22c6d-f00e-7601-99fa-4fed9d2544da"]`))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(value.EvidenceIDs) != 2 {
		t.Fatalf("evidence ids = %d", len(value.EvidenceIDs))
	}
}

func TestDecodeFindingReportNormalizesStringSteps(t *testing.T) {
	value, err := decodeFindingReport(reportJSON(`"reproduction_steps":"GET /?q=apple；GET /?q=apple%27"`))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(value.ReproductionSteps) != 1 || value.ReproductionSteps[0] == "" {
		t.Fatalf("steps = %+v", value.ReproductionSteps)
	}
}

func TestDecodeFindingReportRejectsInjectedRunFields(t *testing.T) {
	if _, err := decodeFindingReport(reportJSON(`"task_id":"01a22c6d-f00d-7601-99fa-4fed9d2544da"`)); err == nil {
		t.Fatal("task_id must be rejected")
	}
	if _, err := decodeFindingReport(reportJSON(`"run_id":"01a22c6d-f00d-7601-99fa-4fed9d2544da"`)); err == nil {
		t.Fatal("run_id must be rejected")
	}
}

func TestDecodeFindingReportRejectsBadEvidenceIDs(t *testing.T) {
	if _, err := decodeFindingReport(reportJSON(`"evidence_ids":["not-a-uuid"]`)); err == nil {
		t.Fatal("non-uuid evidence id must be rejected")
	}
	ids := make([]string, 21)
	for i := range ids {
		ids[i] = "01a22c6d-f00d-7601-99fa-4fed9d2544da"
	}
	payload, _ := json.Marshal(map[string]any{"title": "t", "vulnerability_type": "v", "location": "/", "severity": "high", "evidence_ids": ids})
	if _, err := decodeFindingReport(payload); err == nil {
		t.Fatal("too many evidence ids must be rejected")
	}
}

func TestDecodeFindingReportRejectsUnknownFields(t *testing.T) {
	if _, err := decodeFindingReport(reportJSON(`"unknown":"x"`)); err == nil {
		t.Fatal("unknown field must be rejected")
	}
}

func TestValidateReportEvidenceRequiresEvidenceOrHypothesis(t *testing.T) {
	if err := validateReportEvidence(false, nil, nil, nil); err == nil {
		t.Fatal("report without evidence was accepted")
	}
	if err := validateReportEvidence(false, []string{"tool"}, nil, nil); err != nil {
		t.Fatalf("report with evidence rejected: %v", err)
	}
	if err := validateReportEvidence(true, nil, nil, nil); err != nil {
		t.Fatalf("hypothesis rejected: %v", err)
	}
	if err := validateReportEvidence(true, []string{"tool"}, nil, nil); err == nil {
		t.Fatal("hypothesis with evidence was accepted")
	}
	if err := validateReportEvidence(false, nil, []string{"traffic"}, nil); err != nil {
		t.Fatalf("traffic-only evidence rejected: %v", err)
	}
	if err := validateReportEvidence(false, nil, nil, []string{"artifact"}); err != nil {
		t.Fatalf("artifact-only evidence rejected: %v", err)
	}
}
