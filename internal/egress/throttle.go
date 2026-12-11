package egress

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/time/rate"
)

// ErrRateLimited means the target is being sent requests faster than its
// configured budget. Workers see this instead of a target timeout, so the
// planner can slow down or pick a different surface.
var ErrRateLimited = errors.New("目标超出出站 QPS 预算")

// ErrCircuitOpen means the target answered 429/503 repeatedly and egress is
// paused for this host. The window is derived from recorded traffic, not from
// process memory: every worker shares it without coordination.
var ErrCircuitOpen = errors.New("目标连续限流，出站已熔断")

// breakerThreshold is how many consecutive 429/503 responses trip the breaker.
// One 429 can be a single oversize response; three in a row is a pattern.
const breakerThreshold = 3

// breakerWindowSamples bounds how far back the breaker looks.
const breakerWindowSamples = 12

// Throttle paces outbound requests per host and pauses hosts that keep
// refusing them. A nil *Throttle disables both, which is what unit tests want.
type Throttle struct {
	QPS   float64
	Burst int
	Pool  *pgxpool.Pool
	Now   func() time.Time

	mu       sync.Mutex
	limiters map[string]*rate.Limiter
}

// NewThrottle returns nil when qps <= 0, so callers can switch it off with a
// single environment variable.
func NewThrottle(qps float64, burst int, pool *pgxpool.Pool) *Throttle {
	if qps <= 0 {
		return nil
	}
	if burst < 1 {
		burst = 1
	}
	return &Throttle{QPS: qps, Burst: burst, Pool: pool}
}

// ThrottleFromEnv builds the throttle both proxy entry points use.
// TIANFA_EGRESS_QPS defaults to 5 and 0 disables pacing (labs, benchmarks).
// TIANFA_EGRESS_BURST defaults to the ceiling of the QPS so a single worker can
// still issue a short burst.
func ThrottleFromEnv(pool *pgxpool.Pool) *Throttle {
	qps := 5.0
	if raw := strings.TrimSpace(os.Getenv("TIANFA_EGRESS_QPS")); raw != "" {
		if value, err := strconv.ParseFloat(raw, 64); err == nil {
			qps = value
		}
	}
	burst := int(math.Ceil(qps))
	if raw := strings.TrimSpace(os.Getenv("TIANFA_EGRESS_BURST")); raw != "" {
		if value, err := strconv.Atoi(raw); err == nil {
			burst = value
		}
	}
	return NewThrottle(qps, burst, pool)
}

func (t *Throttle) now() time.Time {
	if t.Now != nil {
		return t.Now()
	}
	return time.Now()
}

func (t *Throttle) limiter(host string) *rate.Limiter {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.limiters == nil {
		t.limiters = map[string]*rate.Limiter{}
	}
	if item, ok := t.limiters[host]; ok {
		return item
	}
	item := rate.NewLimiter(rate.Limit(t.QPS), t.Burst)
	t.limiters[host] = item
	return item
}

// Wait blocks until the host may receive another request. It returns
// ErrRateLimited when the caller's context expires first, which means the
// worker's own budget ran out while queueing.
func (t *Throttle) Wait(ctx context.Context, host string) error {
	if t == nil {
		return nil
	}
	if err := t.limiter(host).Wait(ctx); err != nil {
		return fmt.Errorf("%w: %s 限速 %.1f QPS: %v", ErrRateLimited, host, t.QPS, err)
	}
	return nil
}

type egressSample struct {
	Status int
	At     time.Time
}

// Breaker reports how long the host stays paused, if it is paused at all.
func (t *Throttle) Breaker(ctx context.Context, taskID, host string) (time.Duration, bool) {
	if t == nil || t.Pool == nil || taskID == "" || host == "" {
		return 0, false
	}
	rows, err := t.Pool.Query(ctx, `SELECT status_code,requested_at FROM traffic
WHERE task_id=$1 AND host=$2 ORDER BY requested_at DESC,id DESC LIMIT $3`, taskID, host, breakerWindowSamples)
	if err != nil {
		return 0, false
	}
	defer rows.Close()
	samples := make([]egressSample, 0, breakerWindowSamples)
	for rows.Next() {
		var item egressSample
		if err := rows.Scan(&item.Status, &item.At); err != nil {
			return 0, false
		}
		samples = append(samples, item)
	}
	if rows.Err() != nil {
		return 0, false
	}
	return breakerState(samples, t.now())
}

// breakerState is the whole rule, kept pure so the ladder can be tested without
// a database. Consecutive throttled responses from the newest backwards decide
// the wait: 3 in a row -> 1 min, 4-5 -> 5 min, 6+ -> 30 min.
func breakerState(samples []egressSample, now time.Time) (time.Duration, bool) {
	consecutive := 0
	for _, sample := range samples {
		if sample.Status != 429 && sample.Status != 503 {
			break
		}
		consecutive++
	}
	if consecutive < breakerThreshold || len(samples) == 0 {
		return 0, false
	}
	backoff := breakerBackoff(consecutive)
	until := samples[0].At.Add(backoff)
	if !now.Before(until) {
		return 0, false
	}
	return until.Sub(now), true
}

func breakerBackoff(consecutive int) time.Duration {
	switch {
	case consecutive <= 3:
		return time.Minute
	case consecutive <= 5:
		return 5 * time.Minute
	default:
		return 30 * time.Minute
	}
}

// RecordCircuitOpen wakes the planner once per open window instead of once per
// blocked request. Both the recording proxy and the in-process HTTP tool call
// this, so a host that trips on one path pauses the other too.
func (t *Throttle) RecordCircuitOpen(ctx context.Context, orgID, taskID, host string, wait time.Duration) {
	if t == nil || t.Pool == nil || taskID == "" {
		return
	}
	eventCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, _ = t.Pool.Exec(eventCtx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload)
SELECT $1,$2,$3,'egress.circuit_open',$4
WHERE NOT EXISTS (SELECT 1 FROM domain_events WHERE task_id=$3 AND event_type='egress.circuit_open' AND created_at > now()-interval '10 minutes')`,
		identity.NewID(), orgID, taskID,
		map[string]any{"host": host, "retry_after_seconds": int(wait.Round(time.Second).Seconds())})
}
