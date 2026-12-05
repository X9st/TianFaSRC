package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/X9st/TianFaSRC/internal/task"
)

// The direction count is the only ceiling that can be stated before a run, so it
// must be enforced by the runtime and not by the planner's good behaviour.
func TestInsertIntentsStopsAtMaxIntents(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	ctx := context.Background()
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE tasks SET max_intents=2 WHERE id=$1`, taskID); err != nil {
		t.Fatal(err)
	}
	var goalID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT id FROM task_goals WHERE task_id=$1 LIMIT 1`, taskID).Scan(&goalID); err != nil {
		t.Fatal(err)
	}
	plan, err := json.Marshal(map[string]any{"intents": []map[string]any{
		{"goal_id": goalID, "objective": "方向A：测试查询接口", "success_criteria": "受控响应出现差异"},
		{"goal_id": goalID, "objective": "方向B：测试上传接口", "success_criteria": "受控响应出现差异"},
		{"goal_id": goalID, "objective": "方向C：测试预览接口", "success_criteria": "受控响应出现差异"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	created, err := s.Engine.insertIntents(ctx, orgID, taskID, string(plan), 10)
	if err != nil {
		t.Fatal(err)
	}
	// The fixture already created one intent, so a cap of 2 leaves room for one.
	if len(created) != 1 {
		t.Fatalf("created=%d want 1 (cap 2, one pre-existing)", len(created))
	}
	var total int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM task_intents WHERE task_id=$1`, taskID).Scan(&total); err != nil {
		t.Fatal(err)
	}
	if total != 2 {
		t.Fatalf("intents=%d want 2", total)
	}
	var events int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM domain_events WHERE task_id=$1 AND event_type='task.intent_limit'`, taskID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("intent_limit events=%d want 1", events)
	}
}

// A frozen task keeps its existing directions and reviews but must not receive
// new ones: the flag used to be a prompt hint with no effect.
func TestInsertIntentsRefusesNewDirectionsWhenFrozen(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	ctx := context.Background()
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE tasks SET exploration_frozen=true WHERE id=$1`, taskID); err != nil {
		t.Fatal(err)
	}
	var goalID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT id FROM task_goals WHERE task_id=$1 LIMIT 1`, taskID).Scan(&goalID); err != nil {
		t.Fatal(err)
	}
	plan, err := json.Marshal(map[string]any{"intents": []map[string]any{
		{"goal_id": goalID, "objective": "方向D：冻结后不应派发", "success_criteria": "受控响应出现差异"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	created, err := s.Engine.insertIntents(ctx, orgID, taskID, string(plan), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(created) != 0 {
		t.Fatalf("created=%d want 0 while frozen", len(created))
	}
}

// A task created without a deadline has no ceiling at all, so the store fills the
// platform default; max_intents is likewise filled from the default.
func TestCreateTaskGetsDefaultCeilings(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	ctx := context.Background()
	var actorID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT created_by FROM tasks WHERE id=$1`, taskID).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	item, err := (task.Store{Pool: s.Engine.Pool}).Create(ctx, orgID, actorID, task.CreateInput{
		Title:       "默认上限验收",
		Description: "不填截止时间与方向数上限",
		Goals:       []task.GoalInput{{Text: "验证默认上限", Priority: 5}},
		Scope: struct {
			Entries []task.ScopeEntryInput `json:"entries"`
		}{Entries: []task.ScopeEntryInput{{Effect: "allow", Kind: "domain", Value: "example.invalid"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if item.Task.DeadlineAt == nil {
		t.Fatal("expected a default deadline")
	}
	if item.Task.MaxIntents != task.DefaultMaxIntents {
		t.Fatalf("max_intents=%d want %d", item.Task.MaxIntents, task.DefaultMaxIntents)
	}
}
