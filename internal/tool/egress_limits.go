package tool

import (
	"context"
	"fmt"
	"time"

	"github.com/X9st/TianFaSRC/internal/egress"
)

// EgressLimits is what an in-process HTTP tool needs to respect the same pacing
// and breaker the recording proxy uses. The tool path does not go through the
// proxy, so without this http.exchange would be the one unthrottled route.
type EgressLimits struct {
	Throttle       *egress.Throttle
	OrganizationID string
	TaskID         string
}

// Guard pauses the host when it keeps answering 429/503, then waits for a token.
func (e EgressLimits) Guard(ctx context.Context, host string) error {
	if e.Throttle == nil {
		return nil
	}
	if wait, open := e.Throttle.Breaker(ctx, e.TaskID, host); open {
		e.Throttle.RecordCircuitOpen(ctx, e.OrganizationID, e.TaskID, host, wait)
		return fmt.Errorf("%w：%s 连续返回 429/503，%s 后重试", egress.ErrCircuitOpen, host, wait.Round(time.Second))
	}
	return e.Throttle.Wait(ctx, host)
}
