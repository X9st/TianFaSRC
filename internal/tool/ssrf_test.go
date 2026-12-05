package tool

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDecodeSSRFCanary(t *testing.T) {
	for _, raw := range []string{`{}`, `{"label":"login-param"}`, `{"provider":"webhook"}`, `{"provider":"dnslog"}`} {
		if _, err := decodeSSRFCanary(json.RawMessage(raw)); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
	}
	for _, raw := range []string{`{"provider":"interactsh"}`, `{"label":"` + strings.Repeat("x", 121) + `"}`, `{"unknown":true}`} {
		if _, err := decodeSSRFCanary(json.RawMessage(raw)); err == nil {
			t.Fatalf("%s: expected rejection", raw)
		}
	}
}

func TestDecodeSSRFPoll(t *testing.T) {
	if _, err := decodeSSRFPoll(json.RawMessage(`{"canary_id":"01a22c6d-f00d-7601-99fa-4fed9d2544da"}`)); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`{}`, `{"canary_id":"not-a-uuid"}`, `{"canary_id":"01a22c6d-f00d-7601-99fa-4fed9d2544da","extra":1}`} {
		if _, err := decodeSSRFPoll(json.RawMessage(raw)); err == nil {
			t.Fatalf("%s: expected rejection", raw)
		}
	}
}
