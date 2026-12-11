package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// drainNotifications delivers queued finding notifications to the configured
// webhook. Rows are written in the same transaction as the finding change, so a
// crash between "finding verified" and "webhook sent" loses nothing: the row is
// simply retried on the next reconcile.
func (s Scheduler) drainNotifications(ctx context.Context) {
	if s.NotifyWebhook == "" {
		return
	}
	rows, err := s.Engine.Pool.Query(ctx, `SELECT id::text,task_id::text,kind,payload,attempts
FROM notification_outbox
WHERE state='pending' AND next_at<=now()
ORDER BY next_at LIMIT 20`)
	if err != nil {
		return
	}
	type pending struct {
		id, taskID, kind string
		payload          json.RawMessage
		attempts         int
	}
	items := []pending{}
	for rows.Next() {
		var item pending
		if rows.Scan(&item.id, &item.taskID, &item.kind, &item.payload, &item.attempts) == nil {
			items = append(items, item)
		}
	}
	rows.Close()
	for _, item := range items {
		body, _ := json.Marshal(map[string]any{
			"event":   item.kind,
			"task_id": item.taskID,
			"data":    item.payload,
		})
		deliverCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		request, err := http.NewRequestWithContext(deliverCtx, http.MethodPost, s.NotifyWebhook, bytes.NewReader(body))
		if err == nil {
			request.Header.Set("Content-Type", "application/json")
			var response *http.Response
			response, err = http.DefaultClient.Do(request)
			if err == nil {
				response.Body.Close()
				if response.StatusCode >= 200 && response.StatusCode < 300 {
					err = nil
				} else {
					err = httpStatusError(response.StatusCode)
				}
			}
		}
		cancel()
		if err == nil {
			_, _ = s.Engine.Pool.Exec(ctx, `UPDATE notification_outbox SET state='sent',attempts=attempts+1,updated_at=now() WHERE id=$1`, item.id)
			continue
		}
		// Backoff grows with attempts; five failures retire the row so a dead
		// endpoint cannot hold the queue open forever.
		next := item.attempts + 1
		state := "pending"
		if next >= 5 {
			state = "failed"
		}
		_, _ = s.Engine.Pool.Exec(ctx, `UPDATE notification_outbox
SET state=$2,attempts=$3,last_error=$4,next_at=now()+make_interval(secs=>($3*$3*10)::int),updated_at=now()
WHERE id=$1`, item.id, state, next, truncateError(err))
	}
}

type httpStatusError int

func (e httpStatusError) Error() string { return "webhook returned non-2xx status" }

func truncateError(err error) string {
	value := err.Error()
	if len(value) > 300 {
		return value[:300]
	}
	return value
}
