package oast

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDNSLogCreateAndPoll(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/getdomain.php":
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "test"})
			_, _ = w.Write([]byte("abc.dnslog.cn"))
		case "/getrecords.php":
			cookie, err := r.Cookie("sid")
			if err != nil || cookie.Value != "test" {
				http.Error(w, "missing cookie", http.StatusForbidden)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`[["x.abc.dnslog.cn","203.0.113.7","2026-11-30 13:00:00"]]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	provider, err := New(Options{Provider: "dnslog", DNSLogBase: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	canary, err := provider.Create(context.Background(), "ssrf")
	if err != nil {
		t.Fatal(err)
	}
	if canary.PublicURL != "http://abc.dnslog.cn/" || canary.PollRef != "abc.dnslog.cn" || canary.PollSecret == "" {
		t.Fatalf("canary=%+v", canary)
	}
	hits, err := provider.Poll(context.Background(), canary)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].Method != "DNS" || hits[0].RemoteIP != "203.0.113.7" || hits[0].URL != "dns://x.abc.dnslog.cn" {
		t.Fatalf("hits=%+v", hits)
	}
}
