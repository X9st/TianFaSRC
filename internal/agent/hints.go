package agent

import (
	"context"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
)

type Hint struct {
	ID        string    `json:"id"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
}

// AddHint records an operator hint for the planner. Unlike hint.steer (which
// talks to one running intent), this steers what the task aims at next.
func (s Scheduler) AddHint(ctx context.Context, orgID, actorID, taskID, text string) (Hint, error) {
	text = strings.TrimSpace(text)
	if text == "" || len(text) > 2000 {
		return Hint{}, task.ErrInvalid
	}
	tx, err := s.Engine.Pool.Begin(ctx)
	if err != nil {
		return Hint{}, err
	}
	defer tx.Rollback(ctx)
	var exists bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tasks WHERE id=$1 AND organization_id=$2)`, taskID, orgID).Scan(&exists); err != nil {
		return Hint{}, err
	}
	if !exists {
		return Hint{}, task.ErrNotFound
	}
	var item Hint
	var author any
	if strings.TrimSpace(actorID) != "" {
		author = actorID
	}
	if err := tx.QueryRow(ctx, `INSERT INTO task_hints(id,organization_id,task_id,text,author_id) VALUES($1,$2,$3,$4,$5) RETURNING id,text,created_at`,
		identity.NewID(), orgID, taskID, text, author).Scan(&item.ID, &item.Text, &item.CreatedAt); err != nil {
		return Hint{}, err
	}
	if err := event(ctx, tx, orgID, taskID, "hint.created", map[string]any{"hint_id": item.ID, "text": item.Text}); err != nil {
		return Hint{}, err
	}
	return item, tx.Commit(ctx)
}

// recentHints returns the newest hints for a task, newest first. Bounded: old
// hints that the operator already acted on should not keep steering forever.
func (s Scheduler) recentHints(ctx context.Context, taskID string) []Hint {
	rows, err := s.Engine.Pool.Query(ctx, `SELECT id::text,text,created_at FROM task_hints WHERE task_id=$1 ORDER BY created_at DESC LIMIT 5`, taskID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []Hint{}
	for rows.Next() {
		var item Hint
		if rows.Scan(&item.ID, &item.Text, &item.CreatedAt) == nil {
			out = append(out, item)
		}
	}
	return out
}

// ListHints returns a task's hints for the UI, newest first.
func (s Scheduler) ListHints(ctx context.Context, orgID, taskID string) []Hint {
	rows, err := s.Engine.Pool.Query(ctx, `SELECT h.id::text,h.text,h.created_at FROM task_hints h JOIN tasks t ON t.id=h.task_id
WHERE h.task_id=$1 AND t.organization_id=$2 ORDER BY h.created_at DESC LIMIT 50`, taskID, orgID)
	if err != nil {
		return []Hint{}
	}
	defer rows.Close()
	out := []Hint{}
	for rows.Next() {
		var item Hint
		if rows.Scan(&item.ID, &item.Text, &item.CreatedAt) == nil {
			out = append(out, item)
		}
	}
	return out
}

var _ = pgx.ErrNoRows
