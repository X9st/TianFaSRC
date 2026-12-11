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
	// Tokens are no longer part of the contract: a run is bounded by rounds and
	// wall-clock time (0 tokens = unlimited). Older planners may still send the
	// field; it is ignored rather than validated.
	// Rounds and tool calls may be 0 (unlimited): the run is bounded by
	// wall-clock time, like ARTEX maxTurns=0 + runTimeout.
	return (b.ModelRounds == 0 || (b.ModelRounds >= 1 && b.ModelRounds <= 8)) &&
		(b.ToolCalls == 0 || (b.ToolCalls >= 1 && b.ToolCalls <= 12)) &&
		b.Seconds >= 15 && b.Seconds <= 1800 &&
		len(strings.TrimSpace(b.Reason)) >= 1 && len(b.Reason) <= 500
}

// Normalized repairs a planner decision that predates the time-only contract:
// the token field (and any round/tool counts) are dropped, a missing duration
// falls back to the default instead of invalidating the whole direction.
func (b BudgetDecision) Normalized() BudgetDecision {
	b.ModelRounds, b.ToolCalls, b.Tokens = 0, 0, 0
	if b.Seconds < 15 || b.Seconds > 1800 {
		b.Seconds = 900
	}
	if strings.TrimSpace(b.Reason) == "" {
		b.Reason = "Planner 未给出时长，按默认 900 秒"
	}
	if len(b.Reason) > 500 {
		b.Reason = b.Reason[:500]
	}
	return b
}

func defaultBudget(priority, attempt int) BudgetDecision {
	// The Planner can override this conservative fallback. A retry receives
	// less room unless the Planner explicitly finds a reason to extend it.
	// Wall clock is the only bound, and model rounds are slow: one round with the
	// worker prompt costs 10-25 seconds on a gateway, so 300s ends a run in the
	// middle of a probe sequence. 15 minutes covers a real sweep; 30 for the
	// directions that need DNSLog waits or multi-pass payload variation.
	decision := BudgetDecision{ModelRounds: 0, ToolCalls: 0, Seconds: 1800, Reason: "系统默认值：不限轮次与工具数，按墙钟收尾"}

	return decision
}

// minWorkerBudget is the server-side floor for a Worker run. The Planner may
// grant more but never less: the prompt, scope, graph and trace context cost
// roughly 3k input tokens per round, and a run may take up to eight rounds, so
// anything under 24k ends in the middle of a baseline/probe sequence. The P0
// experiment (docs/experiments/2026-11-30-p0-unknown-lab.md) hit exactly that
// ceiling with 10k-15k allowances and produced no gateway request at all.
func minWorkerBudget() BudgetDecision {
	// The only floor left is time: rounds and tool calls are unlimited, so the
	// run ends when the model stops calling tools or the clock says so.
	// The time cap is an upper bound, not a spend: a direction that finishes in
	// two minutes still ends then. A low cap only cuts runs that are still
	// working, which is exactly what the operator kept hitting.
	return BudgetDecision{ModelRounds: 0, ToolCalls: 0, Seconds: 1800, Reason: "系统下限：仅墙钟"}
}

// WithFloor raises a Planner decision to the server floor. It is applied when
// an Intent is created and when a running budget is adjusted, so a small
// decision cannot silently truncate a discovery run.
func (b BudgetDecision) WithFloor() BudgetDecision {
	floor := minWorkerBudget()
	// Unlimited stays unlimited: the floor only raises time.
	b.ModelRounds = 0
	b.ToolCalls = 0
	// Token allowances are retired: a Worker run is capped by rounds and time.
	b.Tokens = 0
	if b.Seconds < floor.Seconds {
		b.Seconds = floor.Seconds
	}
	return b
}

// budgetPolicy is shown to the Planner with each planning round. Keeping it in
// the user context avoids changing the prompt hash for a runtime limit change.
func budgetPolicy() map[string]any {
	return map[string]any{
		"seconds": "15-1800",
		"note":    "只设墙钟时长，不设轮次与工具数上限：方向跑多久由你和任务截止时间决定。常规方向 600 秒，需要多接口比对、JS 解析或复核时给到 900-1800 秒。",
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
