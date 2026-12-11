package main

import (
	"path/filepath"
	"testing"
)

// A named identity keeps one profile across tasks, so a login survives into the
// next task; anonymous sessions stay scoped to their task.
func TestProfileFor(t *testing.T) {
	profileDir = filepath.FromSlash("/var/lib/tianfa/browser")
	if got := profileFor("task-1", "id-9"); got != filepath.FromSlash("/var/lib/tianfa/browser/identities/id-9") {
		t.Errorf("identity profile = %s", got)
	}
	if got := profileFor("task-1", ""); got != filepath.FromSlash("/var/lib/tianfa/browser/tasks/task-1") {
		t.Errorf("task profile = %s", got)
	}
	// Same identity from two tasks must land on the same directory; that is the
	// whole point of the shared profile.
	a := profileFor("task-1", "id-9")
	b := profileFor("task-2", "id-9")
	if a != b {
		t.Errorf("identity profile differs across tasks: %s vs %s", a, b)
	}
}

func TestMaxSessions(t *testing.T) {
	t.Setenv("TIANFA_BROWSER_MAX_SESSIONS", "6")
	if maxSessions() != 6 {
		t.Errorf("env ignored: %d", maxSessions())
	}
	t.Setenv("TIANFA_BROWSER_MAX_SESSIONS", "0")
	if maxSessions() != 4 {
		t.Errorf("out-of-range value not clamped: %d", maxSessions())
	}
	t.Setenv("TIANFA_BROWSER_MAX_SESSIONS", "nope")
	if maxSessions() != 4 {
		t.Errorf("garbage accepted: %d", maxSessions())
	}
}
