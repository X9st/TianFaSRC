package tool

import (
	"testing"

	"github.com/X9st/TianFaSRC/internal/traffic"
)

func TestSemanticTriDiffHandlesDynamicTimestampsAndRejectsIdempotentAck(t *testing.T) {
	h1, h2, h3 := "req1", "req2", "req3"
	entries := []traffic.Entry{
		{StatusCode: 200, RequestSHA256: &h1, ResponseBodySHA256: "rawA"},
		{StatusCode: 200, RequestSHA256: &h2, ResponseBodySHA256: "rawB_differs_due_to_timestamp"},
		{StatusCode: 404, RequestSHA256: &h3, ResponseBodySHA256: "rawC"},
	}
	bodies := [][]byte{
		[]byte(`{"code":0,"request_id":"11111111-1111-1111-1111-111111111111","timestamp":"2026-12-08T10:00:01Z","data":{"order_id":1001,"owner":"alice","amount":99}}`),
		[]byte(`{"code":0,"request_id":"22222222-2222-2222-2222-222222222222","timestamp":"2026-12-08T10:00:05Z","data":{"order_id":1001,"owner":"alice","amount":99}}`),
		[]byte(`{"code":404,"request_id":"33333333-3333-3333-3333-333333333333","msg":"order not found"}`),
	}
	out := assessDiscoveryResponsesWithBodies("idor", entries, []string{"alice", "bob", "bob"}, bodies)
	if out.State != "review_required" {
		t.Fatalf("expected review_required despite volatile request_id/timestamp, got state=%s reason=%s", out.State, out.Reason)
	}
	if !out.NormalizedMatch || len(out.OwnershipMatches) == 0 {
		t.Fatalf("expected NormalizedMatch and OwnershipMatches, got %+v", out)
	}

	// Idempotent fake-success on nonexistent object must remain inconclusive.
	entriesAck := []traffic.Entry{
		{StatusCode: 200, RequestSHA256: &h1, ResponseBodySHA256: "ack1"},
		{StatusCode: 200, RequestSHA256: &h2, ResponseBodySHA256: "ack2"},
		{StatusCode: 200, RequestSHA256: &h3, ResponseBodySHA256: "ack3"},
	}
	bodiesAck := [][]byte{
		[]byte(`{"code":0,"msg":"ok","request_id":"aaaa1111-1111-1111-1111-111111111111"}`),
		[]byte(`{"code":0,"msg":"ok","request_id":"bbbb2222-2222-2222-2222-222222222222"}`),
		[]byte(`{"code":0,"msg":"ok","request_id":"cccc3333-3333-3333-3333-333333333333"}`),
	}
	outAck := assessDiscoveryResponsesWithBodies("idor", entriesAck, []string{"alice", "bob", "bob"}, bodiesAck)
	if outAck.State != "inconclusive" {
		t.Fatalf("idempotent fake-success ack should be excluded as inconclusive, got %+v", outAck)
	}
}
