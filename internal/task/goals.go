package task

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/jackc/pgx/v5"
)

// AddGoals appends goals to an existing task and anchors them in the exploration
// graph, exactly like the goals supplied at creation time. It exists so a task
// can be created from a plain brief: the planner derives the verifiable goals
// from that brief at start, instead of asking the operator to pre-split a
// paragraph into one goal per line.
func (s Store) AddGoals(ctx context.Context, orgID, taskID string, texts []string) ([]Goal, error) {
	cleaned := make([]string, 0, len(texts))
	seen := map[string]bool{}
	for _, text := range texts {
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		if utf8.RuneCountInString(text) > 4000 {
			text = string([]rune(text)[:4000])
		}
		key := strings.ToLower(text)
		if seen[key] {
			continue
		}
		seen[key] = true
		cleaned = append(cleaned, text)
	}
	if len(cleaned) == 0 || len(cleaned) > 50 {
		return nil, ErrInvalid
	}

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)

	var exists int
	err = tx.QueryRow(ctx, `SELECT 1 FROM tasks WHERE organization_id=$1 AND id=$2 AND deleted_at IS NULL FOR UPDATE`, orgID, taskID).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var originID string
	if err := tx.QueryRow(ctx, `SELECT id FROM exploration_nodes WHERE task_id=$1 AND kind='origin' ORDER BY created_at LIMIT 1`, taskID).Scan(&originID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// A task created before the origin node existed: keep the goals usable
			// rather than failing the run.
			originID = ""
		} else {
			return nil, err
		}
	}
	goals := make([]Goal, 0, len(cleaned))
	for _, text := range cleaned {
		goalID := identity.NewID()
		if _, err := tx.Exec(ctx, `INSERT INTO task_goals(id,task_id,text,priority) VALUES($1,$2,$3,$4)`, goalID, taskID, text, 5); err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO exploration_nodes(id,task_id,kind,state,summary) VALUES($1,$2,'goal','open',$3)`, goalID, taskID, text); err != nil {
			return nil, err
		}
		if originID != "" {
			if _, err := tx.Exec(ctx, `INSERT INTO exploration_edges(task_id,from_node_id,to_node_id,kind) VALUES($1,$2,$3,'derived_from')`, taskID, originID, goalID); err != nil {
				return nil, err
			}
		}
		goals = append(goals, Goal{ID: goalID, Text: text})
	}
	if _, err := tx.Exec(ctx, `UPDATE tasks SET version=version+1,updated_at=now() WHERE id=$1`, taskID); err != nil {
		return nil, err
	}
	return goals, tx.Commit(ctx)
}
