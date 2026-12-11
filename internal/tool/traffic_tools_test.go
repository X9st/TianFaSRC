package tool

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDecodeTrafficSearchBodyContains(t *testing.T) {
	if _, err := validateTrafficSearch(json.RawMessage(`{"body_contains":"password","limit":5}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := validateTrafficSearch(json.RawMessage(`{"body_contains":"` + strings.Repeat("x", 201) + `"}`)); err == nil {
		t.Fatal("oversized body_contains must be rejected")
	}
}

func TestDecodeTrafficBlob(t *testing.T) {
	valid := []string{
		`{"id":"01a22c6d-f00d-7601-99fa-4fed9d2544da"}`,
		`{"id":"01a22c6d-f00d-7601-99fa-4fed9d2544da","part":"request","offset":0,"limit":1024}`,
	}
	for _, raw := range valid {
		if _, err := validateTrafficBlob(json.RawMessage(raw)); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
	}
	invalid := []string{
		`{}`,
		`{"id":"not-a-uuid"}`,
		`{"id":"01a22c6d-f00d-7601-99fa-4fed9d2544da","part":"headers"}`,
		`{"id":"01a22c6d-f00d-7601-99fa-4fed9d2544da","limit":65537}`,
		`{"id":"01a22c6d-f00d-7601-99fa-4fed9d2544da","offset":-1}`,
	}
	for _, raw := range invalid {
		if _, err := validateTrafficBlob(json.RawMessage(raw)); err == nil {
			t.Fatalf("%s: expected rejection", raw)
		}
	}
}

func TestPayloadBody(t *testing.T) {
	raw := []byte("HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\n\r\nhello")
	if got := string(payloadBody(raw)); got != "hello" {
		t.Fatalf("body=%q", got)
	}
	if payloadBody([]byte("no headers")) != nil {
		t.Fatal("missing separator must yield no body")
	}
}
