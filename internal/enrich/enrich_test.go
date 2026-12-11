package enrich

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/X9st/TianFaSRC/internal/policy"
	"github.com/X9st/TianFaSRC/internal/task"
)

func scope(t *testing.T, value string) ([]task.ScopeEntry, int64) {
	t.Helper()
	entry, err := task.NormalizeScope(task.ScopeEntryInput{Effect: "allow", Kind: "url_prefix", Value: value})
	if err != nil {
		t.Fatal(err)
	}
	return []task.ScopeEntry{entry}, 1
}

func TestEnrichHTTPFingerprint(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "nginx/1.25")
		w.Header().Set("X-Powered-By", "PHP/8.2")
		_, _ = w.Write([]byte(`<html><head><title> Demo &amp; Shop </title></head><body>wp-content/react</body></html>`))
	}))
	defer server.Close()
	entries, version := scope(t, server.URL+"/")
	result := (Enricher{Enforcer: policy.Enforcer{TestOnlyAllowPrivate: true}, Timeout: 3 * time.Second}).Enrich(context.Background(), server.URL, entries, version)
	if result["http_status"] != 200 {
		t.Fatalf("status=%v error=%v", result["http_status"], result["error"])
	}
	if result["title"] != "Demo & Shop" {
		t.Fatalf("title=%v", result["title"])
	}
	if result["server"] != "nginx/1.25" {
		t.Fatalf("server=%v", result["server"])
	}
	if tech, ok := result["tech"].([]string); !ok || !contains(tech, "php") || !contains(tech, "react") {
		t.Fatalf("tech=%v", result["tech"])
	}
	if ips, ok := result["resolved_ips"].([]string); !ok || len(ips) == 0 {
		t.Fatalf("ips=%v", result["resolved_ips"])
	}
}

func TestEnrichOutOfScopeSkipsNetwork(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("out-of-scope target was probed")
	}))
	defer server.Close()
	entries, version := scope(t, "https://other.example/")
	result := (Enricher{Enforcer: policy.Enforcer{TestOnlyAllowPrivate: true}}).Enrich(context.Background(), server.URL, entries, version)
	if result["error"] != "out_of_scope" {
		t.Fatalf("result=%v", result)
	}
	if _, ok := result["http_status"]; ok {
		t.Fatalf("unexpected HTTP probe: %v", result)
	}
}

func TestEnrichTLSMetadata(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><head><title>TLS</title></head></html>`))
	}))
	defer server.Close()
	entries, version := scope(t, server.URL+"/")
	result := (Enricher{Enforcer: policy.Enforcer{TestOnlyAllowPrivate: true}, Client: server.Client()}).Enrich(context.Background(), server.URL, entries, version)
	if result["error"] != nil {
		t.Fatalf("error=%v", result["error"])
	}
	if _, ok := result["tls"].(map[string]any); !ok {
		t.Fatalf("tls=%v", result["tls"])
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if strings.EqualFold(value, want) {
			return true
		}
	}
	return false
}

func TestEnrichDialsResolvedAddressInsteadOfTheName(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><head><title>Pinned</title></head></html>`))
	}))
	defer server.Close()
	host, port, err := net.SplitHostPort(strings.TrimPrefix(server.URL, "http://"))
	if err != nil || host != "127.0.0.1" {
		t.Fatalf("unexpected test server address %q", server.URL)
	}
	// pinned.invalid does not exist in system DNS. Only the injected resolver
	// knows it, so the request can only succeed if the HTTP client dials the
	// address Authorize resolved instead of resolving the name a second time.
	entries, version := scope(t, "http://pinned.invalid:"+port+"/")
	// A client without a proxy keeps the test independent of HTTP_PROXY: when a
	// proxy is configured the proxy resolves the name, so there is nothing to pin.
	enricher := Enricher{
		Enforcer: policy.Enforcer{TestOnlyAllowPrivate: true, Resolver: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr(host)}, nil
		}},
		Client:  &http.Client{Transport: &http.Transport{}},
		Timeout: 3 * time.Second,
	}
	result := enricher.Enrich(context.Background(), "http://pinned.invalid:"+port+"/", entries, version)
	if result["http_status"] != 200 {
		t.Fatalf("status=%v error=%v", result["http_status"], result["error"])
	}
	if result["title"] != "Pinned" {
		t.Fatalf("title=%v", result["title"])
	}
}
