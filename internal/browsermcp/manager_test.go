package browsermcp

import (
	"context"
	"strings"
	"testing"
)

func TestWithProxyTokenKeepsSchemeAndAddsUserinfo(t *testing.T) {
	got, err := withProxyToken("http://172.30.0.2:8081", "abc123")
	if err != nil || got != "http://tianfa:abc123@172.30.0.2:8081" {
		t.Fatalf("proxy url %q err %v", got, err)
	}
	if _, err := withProxyToken("", "abc"); err == nil {
		t.Fatal("empty egress accepted")
	}
	if _, err := withProxyToken("http://x", ""); err == nil {
		t.Fatal("empty token accepted")
	}
}

func TestSnapshotFilePattern(t *testing.T) {
	for _, text := range []string{
		"### Snapshot\n- [Snapshot](.playwright-mcp/page-2026-12-02T00-44-42-726Z.yml)",
		"### Snapshot\n- [Snapshot](../../tmp/playwright-mcp/page-2026-12-02T02-05-22-819Z.yml)",
	} {
		match := snapshotFile.FindStringSubmatch(text)
		if match == nil || !strings.HasPrefix(match[1], "page-") {
			t.Fatalf("match=%v text=%s", match, text)
		}
	}
	if match := screenshotFile.FindStringSubmatch("- [Screenshot of viewport](../../tmp/playwright-mcp/page-2026-12-02T02-11-08-409Z.png)"); match == nil || !strings.HasPrefix(match[1], "page-") {
		t.Fatalf("screenshot match=%v", match)
	}
	if snapshotFile.MatchString("no snapshot here") {
		t.Fatal("unexpected match")
	}
}

func TestAllowlistExposesDistinctShortNames(t *testing.T) {
	seen := map[string]bool{}
	for full, short := range allowlist {
		if seen[short] {
			t.Fatalf("duplicate short name %q", short)
		}
		seen[short] = true
		if !strings.HasPrefix(full, "browser_") {
			t.Fatalf("unexpected MCP tool %q", full)
		}
	}
	for _, required := range []string{"navigate", "snapshot", "click", "type", "screenshot"} {
		if !seen[required] {
			t.Fatalf("missing %q", required)
		}
	}
}

func TestDisabledWhenImageEmpty(t *testing.T) {
	m := &Manager{}
	if m.Enabled() {
		t.Fatal("empty image should disable browser MCP")
	}
	if m.network() != "tianfa-egress" {
		t.Fatalf("default network %q", m.network())
	}
}

func TestCloseRunOnEmptyManagerIsSafe(t *testing.T) {
	m := &Manager{Image: "x"}
	m.CloseRun(context.Background(), "no-such-run")
	if len(m.sessions) != 0 {
		t.Fatalf("sessions mutated: %v", m.sessions)
	}
}
