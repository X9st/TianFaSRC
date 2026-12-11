package tool

import (
	"encoding/json"
	"testing"
)

func TestDecodeIntentFinishEnforcesTriStateContract(t *testing.T) {
	// complete without acceptance or evidence_ids must fail
	if _, err := decodeIntentFinish(json.RawMessage(`{"outcome":"complete","summary":"done"}`)); err == nil {
		t.Fatal("complete without acceptance and evidence_ids must fail")
	}
	// complete with residual next_step or blockers must fail
	if _, err := decodeIntentFinish(json.RawMessage(`{"outcome":"complete","summary":"done","acceptance":"ok","evidence_ids":["11111111-1111-1111-1111-111111111111"],"next_step":"still more"}`)); err == nil {
		t.Fatal("complete with unresolved next_step must fail")
	}
	// valid complete
	if _, err := decodeIntentFinish(json.RawMessage(`{"outcome":"complete","summary":"verified IDOR","acceptance":"alice and bob differential confirmed","evidence_ids":["11111111-1111-1111-1111-111111111111"]}`)); err != nil {
		t.Fatalf("valid complete rejected: %v", err)
	}
	// partial requires next_step
	if _, err := decodeIntentFinish(json.RawMessage(`{"outcome":"partial","summary":"fetched JS"}`)); err == nil {
		t.Fatal("partial without next_step must fail")
	}
	if _, err := decodeIntentFinish(json.RawMessage(`{"outcome":"partial","summary":"fetched JS","next_step":"probe /api/orders"}`)); err != nil {
		t.Fatalf("valid partial rejected: %v", err)
	}
}
