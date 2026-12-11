package agent

import (
	"context"
	"encoding/json"
	"strings"
)

// PreviousProgressForTest exposes the resume loader to tests.
func (s Scheduler) PreviousProgressForTest(ctx context.Context, c Claim) map[string]any {
	return s.previousProgress(ctx, c)
}

// previousProgress loads what an earlier run of the same intent already did.
// A resumed run starts from this instead of re-probing the same endpoints.
func (s Scheduler) previousProgress(ctx context.Context, c Claim) map[string]any {
	var runID, status string
	// interrupted belongs here: a run killed by a restart never wrote a
	// conclusion, and leaving it out meant the replacement run started blind,
	// repeating work the dead run had already done.
	err := s.Engine.Pool.QueryRow(ctx, `SELECT id,status FROM agent_runs WHERE intent_id=$1 AND id<>$2 AND status IN ('exhausted','blocked','succeeded','failed','interrupted') ORDER BY completed_at DESC NULLS LAST, started_at DESC LIMIT 1`, c.IntentID, c.RunID).Scan(&runID, &status)
	if err != nil || runID == "" {
		return nil
	}
	progress := map[string]any{"run_id": runID, "status": status}
	var cpRaw json.RawMessage
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT payload FROM domain_events WHERE task_id=$1 AND event_type='worker.checkpoint' AND payload->>'intent_id'=$2 ORDER BY occurred_at DESC LIMIT 1`, c.TaskID, c.IntentID).Scan(&cpRaw); err == nil && len(cpRaw) > 0 {
		var cp map[string]any
		if json.Unmarshal(cpRaw, &cp) == nil {
			progress["checkpoint"] = cp
		}
	}
	if status == "interrupted" {
		progress["interrupted"] = true
	}
	var conclusion string
	// An interrupted run has no closing summary, so fall back to whatever it was
	// doing last: the tail of its own transcript is better context than nothing.
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT content FROM agent_messages WHERE run_id=$1 AND role='assistant' AND content<>'' ORDER BY ordinal DESC LIMIT 1`, runID).Scan(&conclusion); err != nil || strings.TrimSpace(conclusion) == "" {
		_ = s.Engine.Pool.QueryRow(ctx, `SELECT content FROM agent_messages WHERE run_id=$1 AND content<>'' ORDER BY ordinal DESC LIMIT 1`, runID).Scan(&conclusion)
	}
	conclusion = strings.TrimSpace(conclusion)
	if len(conclusion) > 800 {
		conclusion = conclusion[:800] + "…"
	}
	if conclusion != "" {
		progress["conclusion"] = conclusion
	}
	facts := []map[string]any{}
	rows, err := s.Engine.Pool.Query(ctx, `SELECT summary,detail,confidence,polarity FROM exploration_nodes WHERE task_id=$1 AND kind='fact' AND source_intent_id=$2 ORDER BY created_at DESC LIMIT 12`, c.TaskID, c.IntentID)
	if err == nil {
		for rows.Next() {
			var summary, detail, polarity string
			var confidence float64
			if rows.Scan(&summary, &detail, &confidence, &polarity) == nil {
				if len(detail) > 200 {
					detail = detail[:200]
				}
				facts = append(facts, map[string]any{"summary": summary, "detail": detail, "confidence": confidence, "polarity": polarity})
			}
		}
		rows.Close()
	}
	if len(facts) > 0 {
		progress["facts"] = facts
	}
	endpoints := []string{}
	if rows, err := s.Engine.Pool.Query(ctx, `SELECT DISTINCT host||path FROM traffic WHERE run_id=$1 ORDER BY 1 LIMIT 20`, runID); err == nil {
		for rows.Next() {
			var value string
			if rows.Scan(&value) == nil {
				endpoints = append(endpoints, value)
			}
		}
		rows.Close()
	}
	if len(endpoints) > 0 {
		progress["tested_endpoints"] = endpoints
	}
	leads := []map[string]any{}
	if rows, err := s.Engine.Pool.Query(ctx, `SELECT title,why,priority FROM intent_leads WHERE task_id=$1 AND from_intent_id=$2 AND status='open' ORDER BY priority DESC LIMIT 10`, c.TaskID, c.IntentID); err == nil {
		for rows.Next() {
			var title, why string
			var priority int
			if rows.Scan(&title, &why, &priority) == nil {
				leads = append(leads, map[string]any{"title": title, "why": why, "priority": priority})
			}
		}
		rows.Close()
	}
	if len(leads) > 0 {
		progress["open_leads"] = leads
	}
	var artifacts int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM evidence_artifacts a JOIN tool_calls t ON t.id=a.tool_call_id WHERE t.intent_id=$1 AND t.run_id=$2`, c.IntentID, runID).Scan(&artifacts); err == nil && artifacts > 0 {
		progress["artifacts"] = artifacts
	}
	return progress
}
