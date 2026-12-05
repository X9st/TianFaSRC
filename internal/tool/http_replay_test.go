package tool

import (
	"encoding/base64"
	"net/http"
	"net/http/httputil"
	"strings"
	"testing"
)

func TestReplayFromRawKeepsBodyAndDropsCredentials(t *testing.T) {
	request, _ := http.NewRequest("POST", "https://example.test/api/one", strings.NewReader(`{"id":1}`))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Cookie", "session=secret")
	request.Header.Set("Authorization", "Bearer secret")
	raw, err := httputil.DumpRequestOut(request, true)
	if err != nil {
		t.Fatal(err)
	}
	changed := base64.StdEncoding.EncodeToString([]byte(`{"id":2}`))
	out, err := replayFromRaw(raw, "https://example.test/api/one", ReplayInput{URL: "https://example.test/api/two", BodyBase64: &changed})
	if err != nil || out.URL != "https://example.test/api/two" || out.BodyBase64 != changed || out.Headers["Cookie"] != "" || out.Headers["Authorization"] != "" || out.Headers["Content-Type"] != "application/json" {
		t.Fatalf("replay=%+v err=%v", out, err)
	}
	if _, err := replayFromRaw(raw, "https://example.test/api/one", ReplayInput{URL: "https://outside.test/api/two"}); err == nil {
		t.Fatal("cross-origin replay accepted")
	}
	if _, err := replayFromRaw(raw, "https://example.test:443/api/one", ReplayInput{URL: "https://example.test/api/two"}); err != nil {
		t.Fatalf("default-port same-origin replay rejected: %v", err)
	}
}
