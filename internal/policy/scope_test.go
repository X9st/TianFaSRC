package policy

import (
	"context"
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/X9st/TianFaSRC/internal/task"
)

func scope(t *testing.T, effect, kind, value string) task.ScopeEntry {
	t.Helper()
	entry, err := task.NormalizeScope(task.ScopeEntryInput{Effect: effect, Kind: kind, Value: value})
	if err != nil {
		t.Fatal(err)
	}
	return entry
}

func TestScopeEnforcerDenyAndAllDNSAddresses(t *testing.T) {
	ctx := context.Background()
	e := Enforcer{Resolver: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("203.0.113.10"), netip.MustParseAddr("203.0.113.11")}, nil
	}}
	entries := []task.ScopeEntry{scope(t, "allow", "domain", "*.example.test"), scope(t, "deny", "ip", "203.0.113.11")}
	if _, err := e.Authorize(ctx, "https://app.example.test/", entries, 3); !errors.Is(err, ErrOutOfScope) {
		t.Fatalf("deny did not win: %v", err)
	}
	entries = entries[:1]
	target, err := e.Authorize(ctx, "https://app.example.test/admin/", entries, 3)
	if err != nil || target.ScopeVersion != 3 || len(target.Addresses) != 2 {
		t.Fatalf("authorized target=%+v err=%v", target, err)
	}
	if _, err := e.Authorize(ctx, "https://example.test/", entries, 3); !errors.Is(err, ErrOutOfScope) {
		t.Fatalf("wildcard incorrectly matched apex: %v", err)
	}
}

func TestScopeEnforcerProtectedAndAmbiguousTargets(t *testing.T) {
	ctx := context.Background()
	e := Enforcer{Resolver: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}}
	entries := []task.ScopeEntry{scope(t, "allow", "domain", "example.test"), scope(t, "allow", "cidr", "127.0.0.0/8")}
	for _, raw := range []string{"https://example.test/", "http://127.0.0.1/", "http://[::ffff:127.0.0.1]/"} {
		if _, err := e.Authorize(ctx, raw, entries, 1); !errors.Is(err, ErrProtectedTarget) {
			t.Errorf("protected target %q: %v", raw, err)
		}
	}
	e.TestOnlyAllowPrivate = true
	e.Resolver = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("203.0.113.2")}, nil
	}
	for _, raw := range []string{"file:///etc/passwd", "https://user:pass@example.test/", "https://example.test/a\x00b"} {
		if _, err := e.Authorize(ctx, raw, entries, 1); !errors.Is(err, ErrOutOfScope) {
			t.Errorf("ambiguous target %q: %v", raw, err)
		}
	}
	// Encoded traversal is a test vector, not an ambiguous target: a domain
	// grant covers every path on the host, so these must reach the target and be
	// judged by its own behaviour.
	for _, raw := range []string{"https://example.test/%2e%2e/private", "https://example.test/a%2fb", "https://example.test/a/../b"} {
		if _, err := e.Authorize(ctx, raw, entries, 1); err != nil {
			t.Errorf("domain scope should allow %q: %v", raw, err)
		}
	}
}

func TestURLPrefixResolvesTraversalAndEscapes(t *testing.T) {
	ctx := context.Background()
	e := Enforcer{Resolver: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("203.0.113.42")}, nil
	}}
	entries := []task.ScopeEntry{scope(t, "allow", "url_prefix", "https://app.example.test/admin/")}
	allowed := []string{
		"https://app.example.test/admin/",
		"https://app.example.test/admin",
		"https://app.example.test/admin/users",
		"https://app.example.test/admin//users",
		"https://app.example.test/admin/x?id=..%2e",
	}
	for _, raw := range allowed {
		if _, err := e.Authorize(ctx, raw, entries, 1); err != nil {
			t.Errorf("prefix should allow %q: %v", raw, err)
		}
	}
	denied := []string{
		"https://app.example.test/admin/../public",
		"https://app.example.test/admin/%2e%2e/secret",
		"https://app.example.test/admin%2f..%2fpublic",
		"https://app.example.test/public",
		"https://app.example.test/administrator",
		"https://app.example.test/admin\\..\\public",
	}
	for _, raw := range denied {
		if _, err := e.Authorize(ctx, raw, entries, 1); !errors.Is(err, ErrOutOfScope) {
			t.Errorf("prefix should deny %q: %v", raw, err)
		}
	}
}

func TestCheckDestinationBlocksInternalTargets(t *testing.T) {
	ctx := context.Background()
	e := Enforcer{Resolver: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("10.1.2.3")}, nil
	}}
	for _, host := range []string{"169.254.169.254", "metadata.google.internal", "localhost", "127.0.0.1", "10.1.2.3", "internal.corp"} {
		if _, err := e.CheckDestination(ctx, host); err == nil {
			t.Errorf("internal target %q must be refused", host)
		}
	}
	public := Enforcer{Resolver: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("203.0.113.7")}, nil
	}}
	addresses, err := public.CheckDestination(ctx, "mcp.example.test")
	if err != nil || len(addresses) != 1 || addresses[0].String() != "203.0.113.7" {
		t.Fatalf("public destination=%v err=%v", addresses, err)
	}
}

func TestURLPrefixAndCIDR(t *testing.T) {
	ctx := context.Background()
	e := Enforcer{Resolver: func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("203.0.113.42")}, nil
	}}
	entries := []task.ScopeEntry{scope(t, "allow", "url_prefix", "https://app.example.test/admin/"), scope(t, "deny", "cidr", "198.51.100.0/24")}
	if _, err := e.Authorize(ctx, "https://app.example.test/admin/users", entries, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Authorize(ctx, "https://app.example.test/public", entries, 1); !errors.Is(err, ErrOutOfScope) {
		t.Fatalf("escaped URL prefix: %v", err)
	}
	entries = []task.ScopeEntry{scope(t, "allow", "cidr", "203.0.113.0/24")}
	if _, err := e.Authorize(ctx, "https://app.example.test/", entries, 1); err != nil {
		t.Fatal(err)
	}
}

func TestDeniedDecisionCarriesRuleAndRedactedTarget(t *testing.T) {
	entry := scope(t, "allow", "ip", "127.0.0.1")
	e := Enforcer{TestOnlyAllowPrivate: true}
	_, err := e.Authorize(context.Background(), "http://127.0.0.2/private?token=secret", []task.ScopeEntry{entry}, 7)
	var denial *Denial
	if !errors.As(err, &denial) || !errors.Is(err, ErrOutOfScope) {
		t.Fatalf("expected structured scope denial: %v", err)
	}
	if denial.Rule != "allowlist_miss" || denial.Target != "http://127.0.0.2/private" || len(denial.ResolvedIPs) != 1 || denial.ResolvedIPs[0] != "127.0.0.2" || strings.Contains(denial.Target, "secret") {
		t.Fatalf("unsafe or incomplete decision: %+v", denial)
	}
}
