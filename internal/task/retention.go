package task

import (
	"context"
	"log/slog"
	"time"

	"github.com/X9st/TianFaSRC/internal/metrics"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Retention trims the two fastest-growing tables. Transcripts are for operators
// debugging a run; once a task is long past its deadline they are dead weight.
// Facts, findings and evidence are deliberately untouched.
type Retention struct {
	Pool        *pgxpool.Pool
	MessageDays int
	AttemptDays int
}

func (r Retention) enabled(days int) bool { return days > 0 && r.Pool != nil }

// Prune deletes transcript rows older than the configured windows and returns
// how many rows were removed.
func (r Retention) Prune(ctx context.Context) (messages, attempts int64, err error) {
	if r.enabled(r.MessageDays) {
		tag, err := r.Pool.Exec(ctx, `DELETE FROM agent_messages
WHERE created_at < now() - make_interval(days => $1)
  AND run_id IN (SELECT id FROM agent_runs WHERE status <> 'running')`, r.MessageDays)
		if err != nil {
			return messages, attempts, err
		}
		messages = tag.RowsAffected()
	}
	if r.enabled(r.AttemptDays) {
		tag, err := r.Pool.Exec(ctx, `DELETE FROM llm_attempts WHERE started_at < now() - make_interval(days => $1)`, r.AttemptDays)
		if err != nil {
			return messages, attempts, err
		}
		attempts = tag.RowsAffected()
	}
	if messages > 0 {
		metrics.Default.Inc("retention_deleted_total", map[string]string{"table": "agent_messages"})
	}
	if attempts > 0 {
		metrics.Default.Inc("retention_deleted_total", map[string]string{"table": "llm_attempts"})
	}
	return messages, attempts, nil
}

// RunLoop prunes once at boot and then every interval.
func (r Retention) RunLoop(ctx context.Context, interval time.Duration, logger *slog.Logger) {
	if !r.enabled(r.MessageDays) && !r.enabled(r.AttemptDays) {
		return
	}
	run := func() {
		pruneCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		messages, attempts, err := r.Prune(pruneCtx)
		if err != nil {
			if logger != nil {
				logger.Warn("retention prune failed", "error", err)
			}
			return
		}
		if (messages > 0 || attempts > 0) && logger != nil {
			logger.Info("retention pruned", "messages", messages, "attempts", attempts,
				"message_days", r.MessageDays, "attempt_days", r.AttemptDays)
		}
	}
	run()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}
