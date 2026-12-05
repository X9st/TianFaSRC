// Command bench scores finished task runs against the lab benchmark cases.
//
// Usage:
//
//	go run ./cmd/bench -tasks <task-id>[,<task-id>]
//	go run ./cmd/bench -org <org-id> -json bench.json
//
// The lab must have been running for the task to have traffic; this command only
// reads what the task already stored (findings, tool calls, token usage).
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/X9st/TianFaSRC/internal/bench"
)

func main() {
	casesDir := flag.String("cases", "lab/bench/cases", "benchmark case directory")
	database := flag.String("database", "", "PostgreSQL URL (default $TIANFA_DATABASE_URL)")
	tasks := flag.String("tasks", "", "comma-separated task ids to score")
	org := flag.String("org", "", "organization id (score every finding in it)")
	jsonOut := flag.String("json", "", "write the full report as JSON to this path")
	minRecall := flag.Float64("min-recall", 0.8, "fail when recall is below this ratio")
	flag.Parse()

	dsn := strings.TrimSpace(*database)
	if dsn == "" {
		dsn = strings.TrimSpace(os.Getenv("TIANFA_DATABASE_URL"))
	}
	if dsn == "" {
		fail("missing database URL: pass -database or set TIANFA_DATABASE_URL")
	}
	taskIDs := splitList(*tasks)
	if len(taskIDs) == 0 && strings.TrimSpace(*org) == "" {
		fail("pass -tasks or -org so the score covers a known set of findings")
	}
	cases, err := bench.LoadCases(*casesDir)
	if err != nil {
		fail("load cases: " + err.Error())
	}
	if len(cases) == 0 {
		fail("no cases found in " + *casesDir)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		fail("connect: " + err.Error())
	}
	defer pool.Close()

	findings, err := loadFindings(ctx, pool, taskIDs, *org)
	if err != nil {
		fail("load findings: " + err.Error())
	}
	results, stats := bench.Match(cases, findings)

	fmt.Print(bench.Markdown(results, stats))
	if metrics, err := loadMetrics(ctx, pool, taskIDs, *org); err != nil {
		fmt.Fprintf(os.Stderr, "metrics unavailable: %v\n", err)
	} else {
		fmt.Printf("Token %d　费用(分) %d　工具调用 %d　时长 %ds\n",
			metrics.Tokens, metrics.CostMinor, metrics.ToolCalls, metrics.Seconds)
	}

	if *jsonOut != "" {
		payload := map[string]any{"cases": results, "stats": stats, "generated_at": time.Now().Format(time.RFC3339)}
		encoded, err := json.MarshalIndent(payload, "", "  ")
		if err != nil {
			fail("encode report: " + err.Error())
		}
		if err := os.WriteFile(*jsonOut, encoded, 0o644); err != nil {
			fail("write report: " + err.Error())
		}
		fmt.Println("report written to " + *jsonOut)
	}

	if stats.Recall < *minRecall {
		fmt.Fprintf(os.Stderr, "recall %.0f%% is below the %.0f%% gate\n", stats.Recall*100, *minRecall*100)
		os.Exit(1)
	}
}

func splitList(value string) []string {
	out := []string{}
	for _, item := range strings.Split(value, ",") {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

// scope builds the shared WHERE clause so findings and metrics cover exactly the
// same runs. Task ids are compared as text: the caller may pass an id copied from
// the UI, and a uuid cast failure would abort the whole report. prefix is "" or
// "f." depending on whether the query aliases the table; idColumn is "task_id"
// everywhere except on tasks itself, which keys on "id".
func scope(prefix, idColumn string, taskIDs []string, org string) (string, []any) {
	clauses := []string{"true"}
	args := []any{}
	if len(taskIDs) > 0 {
		args = append(args, taskIDs)
		clauses = append(clauses, fmt.Sprintf("%s%s::text = ANY($%d)", prefix, idColumn, len(args)))
	}
	if strings.TrimSpace(org) != "" {
		args = append(args, strings.TrimSpace(org))
		clauses = append(clauses, fmt.Sprintf("%sorganization_id::text = $%d", prefix, len(args)))
	}
	return strings.Join(clauses, " AND "), args
}

func loadFindings(ctx context.Context, pool *pgxpool.Pool, taskIDs []string, org string) ([]bench.Finding, error) {
	where, args := scope("f.", "task_id", taskIDs, org)
	query := `SELECT f.id::text,f.task_id::text,f.title,f.vulnerability_type,f.location,f.status,f.review_state,
COALESCE((SELECT a.display_value FROM finding_assets fa JOIN assets a ON a.id=fa.asset_id WHERE fa.finding_id=f.id ORDER BY a.kind LIMIT 1),'')
FROM findings f WHERE ` + where
	rows, err := pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []bench.Finding{}
	for rows.Next() {
		var item bench.Finding
		if err := rows.Scan(&item.ID, &item.TaskID, &item.Title, &item.VulnerabilityType, &item.Location, &item.Status, &item.ReviewState, &item.AssetValue); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

type metrics struct {
	Tokens    int64
	CostMinor int64
	ToolCalls int64
	Seconds   int64
}

func loadMetrics(ctx context.Context, pool *pgxpool.Pool, taskIDs []string, org string) (metrics, error) {
	var out metrics
	budgetWhere, budgetArgs := scope("", "task_id", taskIDs, org)
	budgetQuery := `SELECT COALESCE(SUM(input_tokens+output_tokens),0),COALESCE(SUM(cost_minor),0) FROM task_budgets WHERE ` + budgetWhere
	if err := pool.QueryRow(ctx, budgetQuery, budgetArgs...).Scan(&out.Tokens, &out.CostMinor); err != nil {
		return out, err
	}
	toolWhere, toolArgs := scope("", "task_id", taskIDs, org)
	toolQuery := `SELECT count(*) FROM tool_calls WHERE ` + toolWhere
	if err := pool.QueryRow(ctx, toolQuery, toolArgs...).Scan(&out.ToolCalls); err != nil {
		return out, err
	}
	// tasks keys on id, not task_id.
	clockWhere, clockArgs := scope("", "id", taskIDs, org)
	clockQuery := `SELECT COALESCE(EXTRACT(EPOCH FROM (MAX(updated_at)-MIN(created_at)))::bigint,0) FROM tasks WHERE ` + clockWhere
	if err := pool.QueryRow(ctx, clockQuery, clockArgs...).Scan(&out.Seconds); err != nil {
		return out, err
	}
	return out, nil
}

func fail(message string) {
	fmt.Fprintln(os.Stderr, message)
	os.Exit(2)
}
