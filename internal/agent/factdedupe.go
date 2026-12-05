package agent

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

// existingFact finds a fact with the same conclusion already recorded for this
// task. Observation extraction writes facts from three places — the fact.write
// tool and two automatic paths — and only the tool had dedup, which is why a
// worker that read one page three times produced three nodes.
func existingFact(ctx context.Context, tx pgx.Tx, taskID, polarity, summary string) string {
	summary = strings.TrimSpace(summary)
	if summary == "" {
		return ""
	}
	if strings.TrimSpace(polarity) == "" {
		polarity = "observed"
	}
	var id string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM exploration_nodes
WHERE task_id=$1 AND kind='fact' AND polarity=$2 AND summary=$3 ORDER BY created_at LIMIT 1`,
		taskID, polarity, summary).Scan(&id); err != nil {
		return ""
	}
	return id
}

// reconfirmFact annotates an existing fact instead of creating a twin, and links
// the current intent to it so the graph still records who re-observed it.
func reconfirmFact(ctx context.Context, tx pgx.Tx, taskID, intentID, factID string) error {
	if _, err := tx.Exec(ctx, `UPDATE exploration_nodes SET detail=detail || $2,updated_at=now() WHERE id=$1`,
		factID, "\n[再次确认]"); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO exploration_edges(task_id,from_node_id,to_node_id,kind) VALUES($1,$2,$3,'yields') ON CONFLICT DO NOTHING`,
		taskID, intentID, factID)
	return err
}
