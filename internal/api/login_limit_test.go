package api

import (
	"testing"
	"time"
)

func TestLoginLimiterBlocksAfterFailuresAndClearsOnSuccess(t *testing.T) {
	l := newLoginLimiter()
	now := time.Now()
	l.now = func() time.Time { return now }
	for i := 0; i < l.max-1; i++ {
		l.Fail("admin@example.test", "203.0.113.5:5555")
	}
	if blocked, _ := l.Blocked("admin@example.test", "203.0.113.5:5555"); blocked {
		t.Fatal("blocked before reaching the threshold")
	}
	l.Fail("admin@example.test", "203.0.113.5:5555")
	if blocked, wait := l.Blocked("admin@example.test", "203.0.113.5:5555"); !blocked || wait <= 0 {
		t.Fatalf("not blocked after threshold: blocked=%v wait=%v", blocked, wait)
	}
	// Another client is unaffected.
	if blocked, _ := l.Blocked("admin@example.test", "198.51.100.9:5555"); blocked {
		t.Fatal("different remote blocked")
	}
	// Success clears the window.
	l.Success("admin@example.test", "203.0.113.5:5555")
	if blocked, _ := l.Blocked("admin@example.test", "203.0.113.5:5555"); blocked {
		t.Fatal("still blocked after successful login")
	}
	// The window expires on its own.
	l.Fail("admin@example.test", "203.0.113.5:5555")
	now = now.Add(l.window + time.Minute)
	if blocked, _ := l.Blocked("admin@example.test", "203.0.113.5:5555"); blocked {
		t.Fatal("blocked after window expiry")
	}
}
