package report

import (
	"strings"
	"testing"
	"time"

	"github.com/X9st/TianFaSRC/internal/finding"
)

// A report must keep discovery evidence and verification evidence apart: a
// retest replay is not the observation that established the vulnerability.
func TestMarkdownSeparatesDiscoveryAndVerification(t *testing.T) {
	hash := func(value string) *string { return &value }
	doc := Document{
		Title:           "demo",
		GeneratedAt:     time.Unix(0, 0).UTC(),
		EvidenceVersion: 3,
		Findings: []exportedFinding{{
			Finding: finding.Finding{Title: "IDOR", Severity: "high", VulnerabilityType: "authorization", Location: "/parcels/1", Status: "confirmed"},
			Evidence: []finding.Evidence{
				{BindingID: "b1", Role: "proof", Note: "越权读取", CapturedAt: time.Unix(1, 0), RequestSHA256: hash("req-proof"), ResponseSHA256: hash("res-proof")},
				{BindingID: "b2", Role: "verification", Note: "复测仍可读", CapturedAt: time.Unix(2, 0), RequestSHA256: hash("req-verify"), ResponseSHA256: hash("res-verify")},
			},
			Artifacts: []finding.Artifact{
				{BindingID: "a1", Kind: "command_output", Role: "proof", Note: "id 输出", MediaType: "text/plain", SizeBytes: 12, SHA256: "artifact-discovery"},
				{BindingID: "a2", Kind: "log", Role: "verification", Note: "复测日志", MediaType: "text/plain", SizeBytes: 8, SHA256: "artifact-verification"},
			},
			Retests: []finding.Retest{{ID: "r1", EvidenceVersion: 2, Status: "completed", CreatedAt: time.Unix(3, 0)}},
		}},
	}
	out := string(markdown(doc, "结论"))
	discoveryAt := strings.Index(out, "发现证据")
	verificationAt := strings.Index(out, "验证证据")
	if discoveryAt < 0 || verificationAt < 0 || discoveryAt > verificationAt {
		t.Fatalf("sections missing or out of order:\n%s", out)
	}
	discovery := out[discoveryAt:verificationAt]
	verification := out[verificationAt:]
	if !strings.Contains(discovery, "越权读取") || strings.Contains(discovery, "复测仍可读") {
		t.Fatalf("discovery section wrong:\n%s", discovery)
	}
	if !strings.Contains(verification, "复测仍可读") || !strings.Contains(verification, "不能替代发现证据") {
		t.Fatalf("verification section wrong:\n%s", verification)
	}
	if !strings.Contains(discovery, "artifact-discovery") || !strings.Contains(verification, "artifact-verification") {
		t.Fatalf("artifacts not grouped:\n%s", out)
	}
	if !strings.Contains(out, "结论为建议性") {
		t.Fatalf("retest advisory missing:\n%s", out)
	}
	hypothesis := Document{Title: "h", GeneratedAt: time.Unix(0, 0).UTC(), Findings: []exportedFinding{{Finding: finding.Finding{Title: "guess", Severity: "info", Status: "draft"}}}}
	if text := string(markdown(hypothesis, "")); !strings.Contains(text, "未验证假设") {
		t.Fatalf("unverified finding not labelled:\n%s", text)
	}
}
