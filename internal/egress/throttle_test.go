package egress

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestBreakerStateLadder(t *testing.T) {
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	samples := func(statuses ...int) []egressSample {
		out := make([]egressSample, 0, len(statuses))
		for i, status := range statuses {
			out = append(out, egressSample{Status: status, At: now.Add(-time.Duration(i) * time.Second)})
		}
		return out
	}
	cases := []struct {
		name    string
		samples []egressSample
		want    time.Duration
		open    bool
	}{
		{"two throttles are not a pattern", samples(429, 429), 0, false},
		{"three in a row", samples(429, 429, 429), time.Minute, true},
		{"503 counts too", samples(503, 503, 503), time.Minute, true},
		{"a success resets the run", samples(429, 429, 200, 429), 0, false},
		{"four needs five minutes", samples(429, 429, 429, 429), 5 * time.Minute, true},
		{"six needs thirty", samples(429, 429, 429, 429, 429, 429), 30 * time.Minute, true},
		{"403 is not throttling", samples(403, 429, 429), 0, false},
	}
	for _, item := range cases {
		wait, open := breakerState(item.samples, now)
		if open != item.open {
			t.Fatalf("%s: open=%v want %v", item.name, open, item.open)
		}
		if open && wait != item.want {
			t.Fatalf("%s: wait=%s want %s", item.name, wait, item.want)
		}
	}
}

func TestBreakerStateExpires(t *testing.T) {
	start := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	samples := []egressSample{
		{Status: 429, At: start},
		{Status: 429, At: start.Add(-time.Second)},
		{Status: 429, At: start.Add(-2 * time.Second)},
	}
	if _, open := breakerState(samples, start.Add(30*time.Second)); !open {
		t.Fatal("inside the window the breaker stays open")
	}
	if _, open := breakerState(samples, start.Add(2*time.Minute)); open {
		t.Fatal("after the window a single probe must be allowed")
	}
}

func TestThrottlePacesPerHost(t *testing.T) {
	throttle := NewThrottle(20, 1, nil)
	started := time.Now()
	for i := 0; i < 3; i++ {
		if err := throttle.Wait(context.Background(), "example.test"); err != nil {
			t.Fatal(err)
		}
	}
	if elapsed := time.Since(started); elapsed < 80*time.Millisecond {
		t.Fatalf("three requests at 20 QPS took %s, expected pacing", elapsed)
	}
	// A different host has its own bucket and must not wait for the first one.
	other := time.Now()
	if err := throttle.Wait(context.Background(), "other.test"); err != nil {
		t.Fatal(err)
	}
	if elapsed := time.Since(other); elapsed > 40*time.Millisecond {
		t.Fatalf("other host waited %s for a different bucket", elapsed)
	}
}

func TestThrottleDisabledWhenQPSZero(t *testing.T) {
	if throttle := NewThrottle(0, 5, nil); throttle != nil {
		t.Fatal("QPS=0 must disable throttling")
	}
	var disabled *Throttle
	if err := disabled.Wait(context.Background(), "example.test"); err != nil {
		t.Fatalf("nil throttle must be a no-op: %v", err)
	}
	if _, open := disabled.Breaker(context.Background(), "task", "example.test"); open {
		t.Fatal("nil throttle must not trip")
	}
}

func TestThrottleReturnsRateLimitedOnDeadline(t *testing.T) {
	throttle := NewThrottle(1, 1, nil)
	if err := throttle.Wait(context.Background(), "example.test"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := throttle.Wait(ctx, "example.test"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("wait=%v, want ErrRateLimited", err)
	}
}
