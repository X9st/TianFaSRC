package recordproxy

import (
	"context"
	"net/http"
	"testing"
)

func TestProxyRejectsProtocolUpgradeBeforeTaskLookup(t *testing.T) {
	for _, headers := range []http.Header{
		{"Upgrade": {"websocket"}, "Connection": {"keep-alive, Upgrade"}},
		{"Connection": {"keep-alive, uPgRaDe"}},
		{"Proxy-Connection": {"Upgrade"}},
		{"Sec-WebSocket-Key": {"test-key"}},
	} {
		request, err := http.NewRequest(http.MethodGet, "http://example.test/", nil)
		if err != nil {
			t.Fatal(err)
		}
		request.Header = headers
		if !protocolUpgrade(request) {
			t.Fatalf("upgrade not recognized: %#v", headers)
		}
		if _, err := (Proxy{}).forward(context.Background(), Session{}, request, request.URL.String()); err == nil {
			t.Fatalf("upgrade accepted: %#v", headers)
		}
	}
	request, err := http.NewRequest(http.MethodGet, "http://example.test/", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Connection", "keep-alive")
	if protocolUpgrade(request) {
		t.Fatal("ordinary keep-alive misclassified")
	}
}
