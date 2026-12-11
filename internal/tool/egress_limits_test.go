package tool

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/X9st/TianFaSRC/internal/egress"
)

func TestEgressLimitsDisabledByDefault(t *testing.T) {
	var limits EgressLimits
	if err := limits.Guard(context.Background(), "example.test"); err != nil {
		t.Fatalf("nil throttle must be a no-op: %v", err)
	}
}

func TestEgressLimitsWaitsForToken(t *testing.T) {
	limits := EgressLimits{Throttle: egress.NewThrottle(1, 1, nil)}
	if err := limits.Guard(context.Background(), "example.test"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := limits.Guard(ctx, "example.test"); !errors.Is(err, egress.ErrRateLimited) {
		t.Fatalf("guard=%v, want ErrRateLimited", err)
	}
}
