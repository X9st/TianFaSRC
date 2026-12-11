package recordproxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/X9st/TianFaSRC/internal/policy"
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
	proxy := Proxy{Enforcer: policy.Enforcer{TestOnlyAllowPrivate: true}}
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

func TestForwardMCPRefusesPrivateResolution(t *testing.T) {
	// An allow-listed name is not enough: if it resolves to a private address the
	// request must be refused before it is dialled.
	proxy := Proxy{Enforcer: policy.Enforcer{Resolver: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("10.0.0.5")}, nil
	}}}
	request := httptest.NewRequest("GET", "http://internal.corp/v1/search", nil)
	request.RequestURI = ""
	if _, err := proxy.forwardMCP(context.Background(), Session{Scope: "mcp", AllowedHosts: []string{"internal.corp"}}, request, "http://internal.corp/v1/search"); err == nil {
		t.Fatal("private resolution must be refused")
	}
}
