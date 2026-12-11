package tool

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/X9st/TianFaSRC/internal/policy"
	"github.com/X9st/TianFaSRC/internal/task"
)

func TestNormalizeHTTPIdentityOrigin(t *testing.T) {
	for raw, want := range map[string]string{"https://EXAMPLE.test": "https://example.test:443", "http://example.test:8080": "http://example.test:8080"} {
		got, err := normalizeIdentityOrigin(raw)
		if err != nil || got != want {
			t.Fatalf("origin %s => %s, %v", raw, got, err)
		}
	}
	for _, raw := range []string{"https://example.test/path", "https://user:pass@example.test", "https://example.test:99999", "ftp://example.test"} {
		if _, err := normalizeIdentityOrigin(raw); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}

func TestHTTPExchangeDoesNotFollowIdentityRedirect(t *testing.T) {
	var reached atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { reached.Add(1); w.WriteHeader(200) }))
	defer destination.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, destination.URL+"/other", http.StatusFound)
	}))
	defer source.Close()
	var scopes []task.ScopeEntry
	for _, server := range []*httptest.Server{source, destination} {
		entry, err := task.NormalizeScope(task.ScopeEntryInput{Effect: "allow", Kind: "ip", Value: "127.0.0.1", Ports: []int{portOf(t, strings.TrimPrefix(server.URL, "http://"))}})
		if err != nil {
			t.Fatal(err)
		}
		scopes = append(scopes, entry)
	}
	h := HTTPExchange{Enforcer: policy.Enforcer{TestOnlyAllowPrivate: true}, Scopes: func(context.Context) ([]task.ScopeEntry, int64, error) { return scopes, 1, nil }, IdentityHeaders: func(_ context.Context, _, rawURL string) (map[string]string, error) {
		if !strings.HasPrefix(rawURL, source.URL+"/") {
			return nil, task.ErrInvalid
		}
		return map[string]string{"Cookie": "session=secret"}, nil
	}}
	in, _ := json.Marshal(ExchangeInput{URL: source.URL + "/start", AuthProfileID: "00000000-0000-0000-0000-000000000001"})
	result, _, err := h.Execute(context.Background(), in)
	if err != nil || result.Exchange == nil || result.Exchange.StatusCode != http.StatusFound || reached.Load() != 0 {
		t.Fatalf("redirect forwarded credentials: result=%+v reached=%d err=%v", result, reached.Load(), err)
	}
}
