package oast

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestWebhookCreateAndPoll(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/token":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"uuid":"canary-1"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/token/canary-1/requests":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"data":[{"uuid":"hit-1","method":"GET","url":"https://webhook.site/canary-1?x=1","ip":"203.0.113.9","created_at":"2026-11-30 13:00:00","query":{"x":"1"},"headers":{"User-Agent":["target-agent"],"Authorization":["secret"]}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	provider, err := New(Options{Provider: "webhook", WebhookBase: server.URL, TTL: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	canary, err := provider.Create(context.Background(), "ssrf")
	if err != nil {
		t.Fatal(err)
	}
	if canary.PublicURL != server.URL+"/canary-1" || canary.PollRef != "canary-1" || canary.Provider != "webhook" {
		t.Fatalf("canary=%+v", canary)
	}
	hits, err := provider.Poll(context.Background(), canary)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].RemoteIP != "203.0.113.9" || hits[0].Query["x"] != "1" {
		t.Fatalf("hits=%+v", hits)
	}
	if _, ok := hits[0].Headers["authorization"]; ok {
		t.Fatal("authorization header must not be retained")
	}
	if hits[0].Headers["user-agent"] != "target-agent" {
		t.Fatalf("headers=%+v", hits[0].Headers)
	}
}

func TestWebhookCreateRejectsNon2xx(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer server.Close()
	provider, err := New(Options{Provider: "webhook", WebhookBase: server.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Create(context.Background(), "ssrf"); err == nil || !errors.Is(err, ErrRateLimited) {
		t.Fatalf("err=%v", err)
	}
}

func TestNewRejectsUnknownProvider(t *testing.T) {
	if _, err := New(Options{Provider: "interactsh"}); err == nil {
		t.Fatal("unknown provider must fail")
	}
	if provider, err := New(Options{Provider: "none"}); err != nil || provider != nil {
		t.Fatalf("provider=%v err=%v", provider, err)
	}
}
