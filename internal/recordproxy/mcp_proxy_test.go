package recordproxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCPHostAllowed(t *testing.T) {
	allowed := []string{"api.example.com", "*.shodan.io"}
	cases := map[string]bool{
		"api.example.com":      true,
		"API.EXAMPLE.COM":      true,
		"api.shodan.io":        true,
		"shodan.io":            false,
		"evil-api.example.com": false,
		"example.com.evil":     false,
	}
	for host, want := range cases {
		if got := mcpHostAllowed(host, allowed); got != want {
			t.Errorf("%s: got %v want %v", host, got, want)
		}
	}
}

func TestForwardMCPUsesAllowlist(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer server.Close()
	proxy := Proxy{}
	request := httptest.NewRequest("GET", server.URL+"/v1/search", nil)
	request.RequestURI = ""
	result, err := proxy.forwardMCP(context.Background(), Session{Scope: "mcp", AllowedHosts: []string{"127.0.0.1"}}, request, server.URL+"/v1/search")
	if err != nil {
		t.Fatal(err)
	}
	if result.StatusCode != 200 {
		t.Fatalf("status=%d", result.StatusCode)
	}
	_, err = proxy.forwardMCP(context.Background(), Session{Scope: "mcp", AllowedHosts: []string{"api.example.com"}}, request, server.URL+"/v1/search")
	if err == nil || !strings.Contains(err.Error(), "allowed_hosts") {
		t.Fatalf("err=%v", err)
	}
}
