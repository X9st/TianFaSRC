package review

import (
	"errors"
	"strings"
	"testing"

	"github.com/X9st/TianFaSRC/internal/task"
)

func TestCheckReviewEvidenceAcceptsThreeSeparateProbes(t *testing.T) {
	err := checkReviewEvidence(reviewEvidenceCounts{
		Facts: 3, ToolCalls: 3, FactsWithTraffic: 3, CommonEndpoint: 1, Identities: 2,
	}, 3, "verified", true)
	if err != nil {
		t.Fatalf("three probes on one endpoint should pass: %v", err)
	}
}

func TestCheckReviewEvidenceRejectsFactsFromOneRequest(t *testing.T) {
	// The attack shape: one http.exchange, three fact.write calls citing the
	// same tool_call. Facts=3 but ToolCalls=1.
	err := checkReviewEvidence(reviewEvidenceCounts{
		Facts: 3, ToolCalls: 1, FactsWithTraffic: 1, CommonEndpoint: 1, Identities: 1,
	}, 3, "verified", false)
	if !errors.Is(err, task.ErrInvalid) {
		t.Fatalf("facts sharing one request must be rejected, got %v", err)
	}
	if !strings.Contains(err.Error(), "互不相同的请求") {
		t.Fatalf("error should name the reason, got %v", err)
	}
}

func TestCheckReviewEvidenceRejectsFactsWithoutTraffic(t *testing.T) {
	err := checkReviewEvidence(reviewEvidenceCounts{
		Facts: 3, ToolCalls: 3, FactsWithTraffic: 2, CommonEndpoint: 1, Identities: 2,
	}, 3, "verified", false)
	if !errors.Is(err, task.ErrInvalid) {
		t.Fatalf("facts without recorded traffic must be rejected, got %v", err)
	}
}

func TestCheckReviewEvidenceRejectsDifferentEndpoints(t *testing.T) {
	err := checkReviewEvidence(reviewEvidenceCounts{
		Facts: 3, ToolCalls: 3, FactsWithTraffic: 3, CommonEndpoint: 0, Identities: 2,
	}, 3, "verified", false)
	if !errors.Is(err, task.ErrInvalid) {
		t.Fatalf("probes on unrelated endpoints must be rejected, got %v", err)
	}
}

func TestCheckReviewEvidenceRequiresTwoIdentitiesForAccessControl(t *testing.T) {
	counts := reviewEvidenceCounts{Facts: 3, ToolCalls: 3, FactsWithTraffic: 3, CommonEndpoint: 1, Identities: 1}
	if err := checkReviewEvidence(counts, 3, "verified", true); !errors.Is(err, task.ErrInvalid) {
		t.Fatalf("access-control review with one identity must be rejected, got %v", err)
	}
	// A non-access-control family may legitimately run every probe anonymously.
	if err := checkReviewEvidence(counts, 3, "verified", false); err != nil {
		t.Fatalf("injection review with one identity should pass: %v", err)
	}
}

func TestCheckReviewEvidenceNeedsEvidenceMayBeEmpty(t *testing.T) {
	if err := checkReviewEvidence(reviewEvidenceCounts{}, 0, "needs_evidence", true); err != nil {
		t.Fatalf("needs_evidence without facts should pass: %v", err)
	}
}

func TestIdentityFamilyMarkers(t *testing.T) {
	for _, value := range []string{"idor", "IDOR", "Broken Access Control", "越权", "权限绕过", "BOLA"} {
		if !identityFamily(value) {
			t.Fatalf("%q should be an identity family", value)
		}
	}
	// Unauthenticated access is one identity by definition; requiring two would
	// reject a valid finding.
	for _, value := range []string{"", "sqli", "xss", "ssrf", "文件上传", "反射型注入", "未授权访问"} {
		if identityFamily(value) {
			t.Fatalf("%q should not be an identity family", value)
		}
	}
}
