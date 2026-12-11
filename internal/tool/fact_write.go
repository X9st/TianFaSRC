package tool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

type factWriteInput struct {
	Summary     string   `json:"summary"`
	Detail      string   `json:"detail"`
	Confidence  float64  `json:"confidence"`
	Polarity    string   `json:"polarity"`
	EvidenceIDs []string `json:"evidence_ids"`
}

// writeFact persists an explicit fact only when the run can point at the tool
// calls that support it. A negative fact is a first-class conclusion: it lets
// the planner skip a hypothesis instead of rediscovering the same dead end.
func (d Dispatcher) writeFact(ctx context.Context, call Call) (Result, error) {
	var input factWriteInput
	if err := decodeStrict(call.Input, &input); err != nil {
		return Result{}, task.ErrInvalid
	}
	summary := strings.TrimSpace(input.Summary)
	detail := strings.TrimSpace(input.Detail)
	polarity := strings.TrimSpace(input.Polarity)
	if polarity == "" {
		polarity = "observed"
	}
	if summary == "" || len(summary) > 500 || len(detail) > 2000 || (polarity != "observed" && polarity != "negative") {
		return Result{}, task.ErrInvalid
	}
	if input.Confidence < 0 || input.Confidence > 1 {
		return Result{}, task.ErrInvalid
	}
	confidence := input.Confidence
	if confidence == 0 {
		confidence = 0.5
	}
	evidence := []string{}
	seen := map[string]bool{}
	for _, id := range input.EvidenceIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		evidence = append(evidence, id)
	}
	if len(evidence) == 0 || len(evidence) > 10 {
		return Result{}, task.ErrInvalid
	}
	var owned int
	if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM tool_calls WHERE id=ANY($1) AND organization_id=$2 AND task_id=$3 AND run_id=$4 AND status='succeeded'`, evidence, call.OrganizationID, call.TaskID, call.RunID).Scan(&owned); err != nil {
		return Result{}, err
	}
	if owned != len(evidence) {
		return Result{}, errors.New("fact.write 的证据必须属于本 Run 且已成功")
	}
	// A negative fact removes a hypothesis for the whole task, so one ambiguous
	// observation (an empty body, a 404) must not be enough. Single observations
	// are still worth recording — as observed, not as a conclusion.
	if polarity == "negative" {
		if len(evidence) < 2 {
			return Result{}, errors.New("否定结论需要至少两条独立观察：请先用另一种方法交叉验证；如果只是单次空响应、404 或超时，请用 polarity=observed 记录这次观察，不要写成排除")
		}
		if len(detail) < 20 {
			return Result{}, errors.New("否定结论请在 detail 里说明排除了哪些替代解释（至少 20 字），例如“换用 B 账号与不同接口均返回 403”")
		}
	}
	factID := identity.NewID()
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback(ctx)
	// Two workers probing the same URL commit in parallel and each lookup misses
	// the other's uncommitted row, leaving twins. A transaction-scoped advisory
	// lock keyed on the conclusion serialises only same-summary writers; a hash
	// collision merely costs ordering, never correctness.
	if _, lockErr := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, call.TaskID+"|"+polarity+"|"+summary); lockErr != nil {
		return Result{}, lockErr
	}
	// Same conclusion, same run: a worker that re-reads one page writes the same
	// summary again. Keeping every copy inflates the graph and lets the planner
	// mistake repetition for corroboration, so the second write annotates the
	// existing fact instead of creating a twin.
	var existingID string
	if lookupErr := tx.QueryRow(ctx, `SELECT id::text FROM exploration_nodes
WHERE task_id=$1 AND kind='fact' AND polarity=$2 AND summary=$3 ORDER BY created_at LIMIT 1`,
		call.TaskID, polarity, summary).Scan(&existingID); lookupErr == nil && existingID != "" {
		if _, refreshErr := tx.Exec(ctx, `UPDATE exploration_nodes SET detail=detail || $2,updated_at=now() WHERE id=$1`,
			existingID, "\n[再次确认 "+time.Now().Format("15:04:05")+"]"); refreshErr != nil {
			return Result{}, refreshErr
		}
		if _, edgeErr := tx.Exec(ctx, `INSERT INTO exploration_edges(task_id,from_node_id,to_node_id,kind) VALUES($1,$2,$3,'yields') ON CONFLICT DO NOTHING`, call.TaskID, call.IntentID, existingID); edgeErr != nil {
			return Result{}, edgeErr
		}
		if err := tx.Commit(ctx); err != nil {
			return Result{}, err
		}
		output, _ := json.Marshal(map[string]any{"fact_id": existingID, "polarity": polarity, "reconfirmed": true})
		return Result{Summary: "已记录事实（重复观察，已合并）：" + summary, Output: output, ContentType: "application/json"}, nil
	}
	if _, err := tx.Exec(ctx, `INSERT INTO exploration_nodes(id,task_id,kind,state,summary,detail,confidence,polarity,source_intent_id,run_id,tool_call_id) VALUES($1,$2,'fact','confirmed',$3,$4,$5,$6,$7,$8,$9)`, factID, call.TaskID, summary, detail, confidence, polarity, call.IntentID, call.RunID, evidence[0]); err != nil {
		return Result{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO exploration_edges(task_id,from_node_id,to_node_id,kind) VALUES($1,$2,$3,'yields')`, call.TaskID, call.IntentID, factID); err != nil {
		return Result{}, err
	}
	payload, _ := json.Marshal(map[string]any{"fact_id": factID, "polarity": polarity, "evidence": evidence, "intent_id": call.IntentID, "run_id": call.RunID})
	if _, err := tx.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload) VALUES($1,$2,$3,'fact.created',$4)`, identity.NewID(), call.OrganizationID, call.TaskID, payload); err != nil {
		return Result{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Result{}, err
	}
	label := "已记录事实"
	if polarity == "negative" {
		label = "已记录否定结论"
	}
	output, _ := json.Marshal(map[string]any{"fact_id": factID, "polarity": polarity, "confidence": confidence, "evidence_ids": evidence})
	return Result{Summary: label + "：" + summary, Output: output, ContentType: "application/json"}, nil
}
