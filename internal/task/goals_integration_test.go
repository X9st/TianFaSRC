package task_test

import (
	"context"
	"testing"

	"github.com/X9st/TianFaSRC/internal/task"
)

func TestCreateWithBriefAndDerivedGoals(t *testing.T) {
	f := newPurgeFixture(t)
	ctx := context.Background()
	scope := struct {
		Entries []task.ScopeEntryInput `json:"entries"`
	}{Entries: []task.ScopeEntryInput{{Effect: "allow", Kind: "domain", Value: "example.invalid"}}}

	item, err := f.Store.Create(ctx, f.OrgID, f.User, task.CreateInput{
		Title: "简报任务", Description: "对目标做一次授权审计，重点是登录后的越权与上传。", Scope: scope,
	})
	if err != nil {
		t.Fatalf("create without goals: %v", err)
	}
	if len(item.Goals) != 0 {
		t.Fatalf("goals=%d, want none before planning", len(item.Goals))
	}
	if _, err := f.Store.Create(ctx, f.OrgID, f.User, task.CreateInput{Title: "空任务", Scope: scope}); err == nil {
		t.Fatal("a task with neither goals nor a brief must be rejected")
	}

	// The planner adds the goals it derived from the brief; duplicates collapse.
	goals, err := f.Store.AddGoals(ctx, f.OrgID, item.Task.ID, []string{"验证 A 越权", "验证 A 越权", "验证 B 上传"})
	if err != nil {
		t.Fatalf("add goals: %v", err)
	}
	if len(goals) != 2 {
		t.Fatalf("goals=%d, want 2 after dedupe", len(goals))
	}
	if n := count(t, f.Pool, `SELECT count(*) FROM exploration_nodes WHERE task_id=$1 AND kind='goal'`, item.Task.ID); n != 2 {
		t.Fatalf("goal nodes=%d", n)
	}
	if n := count(t, f.Pool, `SELECT count(*) FROM exploration_edges WHERE task_id=$1 AND kind='derived_from'`, item.Task.ID); n != 2 {
		t.Fatalf("derived_from edges=%d", n)
	}
	detail, err := f.Store.Get(ctx, f.OrgID, item.Task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Goals) != 2 {
		t.Fatalf("detail goals=%d", len(detail.Goals))
	}
}
