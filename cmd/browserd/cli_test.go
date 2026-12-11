package main

import (
	"strings"
	"testing"
)

// The snapshot parser is the whole value of the Playwright driver: if it drops or
// mangles a ref, the model clicks the wrong node, and the failure looks like a
// page problem rather than a parsing bug.
func TestParseSnapshotRefs(t *testing.T) {
	snapshot := `### Snapshot
` + "```yaml" + `
- generic [ref=e1]:
  - button "dismiss cookie message" [ref=e2] [cursor=pointer]:
  - link "Sign in" [ref=e12]:
  - textbox "Username" [ref=e20]:
  - heading "登录" [level=1] [ref=e21]:
  - textbox "Email" [ref=f1e57]:
    - paragraph: no ref here
  - generic:
    - img "logo"
` + "```"
	items := parseSnapshotRefs(snapshot)
	if len(items) != 6 {
		t.Fatalf("want 4 refs, got %d: %+v", len(items), items)
	}
	want := []struct{ ref, role, name string }{
		{"e1", "generic", ""},
		{"e2", "button", "dismiss cookie message"},
		{"e12", "link", "Sign in"},
		{"e20", "textbox", "Username"},
		{"e21", "heading", "登录"},
		{"f1e57", "textbox", "Email"},
	}
	for i, w := range want {
		if items[i].Ref != w.ref || items[i].Role != w.role || items[i].Name != w.name {
			t.Errorf("item %d = %+v, want %s/%s/%s", i, items[i], w.ref, w.role, w.name)
		}
	}
}

func TestParseSnapshotRefsIgnoresNonRefLines(t *testing.T) {
	if items := parseSnapshotRefs("- paragraph: plain text\n- list:\n"); len(items) != 0 {
		t.Fatalf("want no refs, got %+v", items)
	}
}

// Session names end up as CLI arguments and as daemon-side file names; a slash or
// a space there turns a working session into a confusing attach failure.
func TestSafeSessionName(t *testing.T) {
	cases := []struct{ task, profile, want string }{
		{"01a241e9-4663", "default", "01a241e9-4663-default"},
		{"task/with space", "prof x", "task-with-space-prof-x"},
		{"a:b", "c:d", "a-b-c-d"},
	}
	for _, c := range cases {
		if got := safeSessionName(c.task, c.profile); got != c.want {
			t.Errorf("safeSessionName(%q,%q) = %q, want %q", c.task, c.profile, got, c.want)
		}
	}
	if got := safeSessionName(strings.Repeat("a", 80), "x"); len(got) > 64 {
		t.Errorf("session name must be capped, got %d chars", len(got))
	}
}

// A browser without a published debugging port must degrade to "no CLI", not
// panic: chromedp still drives the page in that case.
func TestReadDevToolsPortMissing(t *testing.T) {
	if got := readDevToolsPort(t.TempDir()); got != "" {
		t.Fatalf("want empty for missing file, got %q", got)
	}
}
