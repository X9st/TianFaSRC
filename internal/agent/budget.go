package agent

import (
	"context"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// BudgetDecision is produced by the Planner and validated by the runtime.
// It is never accepted in a user-facing task mutation.
type BudgetDecision struct {
	ModelRounds int    `json:"model_rounds"`
	ToolCalls   int    `json:"tool_calls"`
	Tokens      int    `json:"tokens"`
	Seconds     int    `json:"seconds"`
	Reason      string `json:"reason"`
}

func (b BudgetDecision) Valid() bool {
	return b.ModelRounds >= 1 && b.ModelRounds <= 8 &&
		b.ToolCalls >= 1 && b.ToolCalls <= 12 &&
		b.Tokens >= 1000 && b.Tokens <= 120000 &&
		b.Seconds >= 15 && b.Seconds <= 300 &&
		len(strings.TrimSpace(b.Reason)) >= 1 && len(b.Reason) <= 500
}

func defaultBudget(priority, attempt int) BudgetDecision {
	// The Planner can override this conservative fallback. A retry receives
	// less room unless the Planner explicitly finds a reason to extend it.
	decision := BudgetDecision{ModelRounds: 4, ToolCalls: 6, Tokens: 30000, Seconds: 120, Reason: "系统保守默认值"}
	if priority >= 8 && attempt <= 1 {
		decision = BudgetDecision{ModelRounds: 5, ToolCalls: 8, Tokens: 45000, Seconds: 180, Reason: "高优先级方向的系统默认值"}
	}
	if attempt >= 2 {
		decision = BudgetDecision{ModelRounds: 3, ToolCalls: 4, Tokens: 20000, Seconds: 90, Reason: "重复探索时收紧的系统默认值"}
	}
	return decision
}

// minWorkerBudget is the server-side floor for a Worker run. The Planner may
// grant more but never less: the prompt, scope, graph and trace context cost
// roughly 3k input tokens per round, and a run may take up to eight rounds, so
// anything under 24k ends in the middle of a baseline/probe sequence. The P0
// experiment (docs/experiments/2026-11-30-p0-unknown-lab.md) hit exactly that
// ceiling with 10k-15k allowances and produced no gateway request at all.
func minWorkerBudget() BudgetDecision {
	return BudgetDecision{ModelRounds: 4, ToolCalls: 6, Tokens: 24000, Seconds: 90, Reason: "系统下限"}
}

// WithFloor raises a Planner decision to the server floor. It is applied when
// an Intent is created and when a running budget is adjusted, so a small
// decision cannot silently truncate a discovery run.
func (b BudgetDecision) WithFloor() BudgetDecision {
	floor := minWorkerBudget()
	if b.ModelRounds < floor.ModelRounds {
		b.ModelRounds = floor.ModelRounds
	}
	if b.ToolCalls < floor.ToolCalls {
		b.ToolCalls = floor.ToolCalls
	}
	if b.Tokens < floor.Tokens {
		b.Tokens = floor.Tokens
	}
	if b.Seconds < floor.Seconds {
		b.Seconds = floor.Seconds
	}
	return b
}

// budgetPolicy is shown to the Planner with each planning round. Keeping it in
// the user context avoids changing the prompt hash for a runtime limit change.
func budgetPolicy() map[string]any {
	return map[string]any{
		"model_rounds": "1-8",
		"tool_calls":   "1-12",
		"tokens":       "1000-120000",
		"seconds":      "15-300",
		"note":         "按方向复杂度分配；完整证据链通常需要 20000-45000 Token 与 90-180 秒，单次 Finding 上报不要低于 8000 Token/60 秒。",
	}
}

type WorkerBudget struct {
	RunID            string    `json:"run_id"`
	IntentID         string    `json:"intent_id"`
	TaskID           string    `json:"task_id"`
	MaxModelRounds   int       `json:"max_model_rounds"`
	MaxToolCalls     int       `json:"max_tool_calls"`
	MaxTokens        int       `json:"max_tokens"`
	MaxSeconds       int       `json:"max_seconds"`
	ModelRoundsUsed  int       `json:"model_rounds_used"`
	ToolCallsUsed    int       `json:"tool_calls_used"`
	InputTokensUsed  int64     `json:"input_tokens_used"`
	OutputTokensUsed int64     `json:"output_tokens_used"`
	Reason           string    `json:"reason"`
	StartedAt        time.Time `json:"started_at"`
}

func GetWorkerBudget(ctx context.Context, pool *pgxpool.Pool, orgID, runID string) (WorkerBudget, error) {
	var item WorkerBudget
	err := pool.QueryRow(ctx, `SELECT run_id,intent_id,task_id,max_model_rounds,max_tool_calls,max_tokens,max_seconds,model_rounds_used,tool_calls_used,input_tokens_used,output_tokens_used,reason,started_at FROM worker_run_budgets WHERE run_id=$1 AND organization_id=$2`, runID, orgID).Scan(&item.RunID, &item.IntentID, &item.TaskID, &item.MaxModelRounds, &item.MaxToolCalls, &item.MaxTokens, &item.MaxSeconds, &item.ModelRoundsUsed, &item.ToolCallsUsed, &item.InputTokensUsed, &item.OutputTokensUsed, &item.Reason, &item.StartedAt)
	if err == pgx.ErrNoRows {
		return WorkerBudget{}, task.ErrNotFound
	}
	return item, err
}

func ListWorkerBudgets(ctx context.Context, pool *pgxpool.Pool, orgID, taskID string) ([]WorkerBudget, error) {
	rows, err := pool.Query(ctx, `SELECT b.run_id,b.intent_id,b.task_id,b.max_model_rounds,b.max_tool_calls,b.max_tokens,b.max_seconds,b.model_rounds_used,b.tool_calls_used,b.input_tokens_used,b.output_tokens_used,b.reason,b.started_at FROM worker_run_budgets b JOIN tasks t ON t.id=b.task_id WHERE t.id=$1 AND t.organization_id=$2 ORDER BY b.started_at DESC,b.run_id DESC LIMIT 200`, taskID, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []WorkerBudget{}
	for rows.Next() {
		var item WorkerBudget
		if err := rows.Scan(&item.RunID, &item.IntentID, &item.TaskID, &item.MaxModelRounds, &item.MaxToolCalls, &item.MaxTokens, &item.MaxSeconds, &item.ModelRoundsUsed, &item.ToolCallsUsed, &item.InputTokensUsed, &item.OutputTokensUsed, &item.Reason, &item.StartedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
