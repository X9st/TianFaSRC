package agent

import (
	"context"
	"testing"
	"time"

	"github.com/X9st/TianFaSRC/internal/task"
)

func TestExtendTaskAddsTimeAndDirections(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	ctx := context.Background()
	var before time.Time
	var beforeIntents int
	var actorID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT deadline_at,max_intents,created_by FROM tasks WHERE id=$1`, taskID).Scan(&before, &beforeIntents, &actorID); err != nil {
		t.Fatal(err)
	}
	if err := s.ExtendTask(ctx, orgID, actorID, taskID, ExtendInput{Hours: 2, ExtraIntents: 5}); err != nil {
		t.Fatal(err)
	}
	var after time.Time
	var afterIntents int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT deadline_at,max_intents FROM tasks WHERE id=$1`, taskID).Scan(&after, &afterIntents); err != nil {
		t.Fatal(err)
	}
	if !after.After(before.Add(90 * time.Minute)) {
		t.Fatalf("deadline %s -> %s: expected roughly +2h", before, after)
	}
	if afterIntents != beforeIntents+5 {
		t.Fatalf("max_intents %d -> %d want +5", beforeIntents, afterIntents)
	}
}

// Extending the clock while a task is settling gives it its time back: the
// directions closed by the deadline are reopened and the planner wakes up.
func TestExtendTaskResumesSettlingTask(t *testing.T) {
	s, orgID, taskID, intentID := schedulerFixture(t)
	ctx := context.Background()
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE tasks SET status='running',settling_at=now(),deadline_at=now()-interval '1 minute' WHERE id=$1`, taskID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE task_intents SET status='stopped',terminal_reason='timeout',stop_reason='任务截止时间已到' WHERE id=$1`, intentID); err != nil {
		t.Fatal(err)
	}
	var actorID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT created_by FROM tasks WHERE id=$1`, taskID).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	if err := s.ExtendTask(ctx, orgID, actorID, taskID, ExtendInput{Hours: 3}); err != nil {
		t.Fatal(err)
	}
	var settling bool
	var intentStatus string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT (settling_at IS NOT NULL) FROM tasks WHERE id=$1`, taskID).Scan(&settling); err != nil {
		t.Fatal(err)
	}
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT status FROM task_intents WHERE id=$1`, intentID).Scan(&intentStatus); err != nil {
		t.Fatal(err)
	}
	if settling {
		t.Fatal("settling_at should be cleared after extending the deadline")
	}
	if intentStatus != "open" {
		t.Fatalf("intent status=%s want open", intentStatus)
	}
	var reason string
	var pending bool
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT reason,pending FROM planner_wakes WHERE task_id=$1`, taskID).Scan(&reason, &pending); err != nil {
		t.Fatal(err)
	}
	if reason != "task.extended" || !pending {
		t.Fatalf("wake=%s/%v want task.extended/true", reason, pending)
	}
}

func TestExtendTaskRejectsTerminalAndEmptyInput(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	ctx := context.Background()
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE tasks SET status='completed' WHERE id=$1`, taskID); err != nil {
		t.Fatal(err)
	}
	var actorID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT created_by FROM tasks WHERE id=$1`, taskID).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	if err := s.ExtendTask(ctx, orgID, actorID, taskID, ExtendInput{Hours: 1}); err != task.ErrConflict {
		t.Fatalf("terminal task: err=%v want ErrConflict", err)
	}
	if err := s.ExtendTask(ctx, orgID, actorID, taskID, ExtendInput{}); err != task.ErrInvalid {
		t.Fatalf("empty input: err=%v want ErrInvalid", err)
	}
	if err := s.ExtendTask(ctx, orgID, actorID, taskID, ExtendInput{Hours: 999}); err != task.ErrInvalid {
		t.Fatalf("out of range: err=%v want ErrInvalid", err)
	}
}

// A new task on the same target should see what earlier tasks already found, as
// long as the asset sits inside the new task's allowed scope.
func TestAssetQueryReusesEarlierTaskAssetsInsideScope(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	ctx := context.Background()
	var actorID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT created_by FROM tasks WHERE id=$1`, taskID).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	// An asset discovered by the fixture task, on a host the new task allows.
	if _, err := s.Engine.Pool.Exec(ctx, `INSERT INTO assets(id,organization_id,kind,canonical_key,display_value,raw_value,source_task_id)
VALUES('77777777-7777-7777-7777-777777777771',$1,'endpoint','http://reuse.bench.lab:8080/admin','http://reuse.bench.lab:8080/admin','http://reuse.bench.lab:8080/admin',$2)`, orgID, taskID); err != nil {
		t.Fatal(err)
	}
	newTask, err := (task.Store{Pool: s.Engine.Pool}).Create(ctx, orgID, actorID, task.CreateInput{
		Title: "同一目标的新任务",
		Goals: []task.GoalInput{{Text: "复用已知资产", Priority: 5}},
		Scope: struct {
			Entries []task.ScopeEntryInput `json:"entries"`
		}{Entries: []task.ScopeEntryInput{{Effect: "allow", Kind: "url_prefix", Value: "http://reuse.bench.lab:8080/"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	tools := plannerTools{Pool: s.Engine.Pool, OrgID: orgID, TaskID: newTask.Task.ID}
	out, err := tools.queryAssets(ctx, "value~reuse", 10)
	if err != nil {
		t.Fatal(err)
	}
	if !containsSubstring(out, "from_earlier_task") {
		t.Fatalf("expected an inherited asset, got %s", out)
	}

	// A task that does not allow that host must not see it.
	otherTask, err := (task.Store{Pool: s.Engine.Pool}).Create(ctx, orgID, actorID, task.CreateInput{
		Title: "不同目标的任务",
		Goals: []task.GoalInput{{Text: "不应看到别人的资产", Priority: 5}},
		Scope: struct {
			Entries []task.ScopeEntryInput `json:"entries"`
		}{Entries: []task.ScopeEntryInput{{Effect: "allow", Kind: "url_prefix", Value: "http://elsewhere.bench.lab/"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	otherTools := plannerTools{Pool: s.Engine.Pool, OrgID: orgID, TaskID: otherTask.Task.ID}
	out, err = otherTools.queryAssets(ctx, "value~reuse", 10)
	if err != nil {
		t.Fatal(err)
	}
	if containsSubstring(out, "reuse.bench.lab") {
		t.Fatalf("asset leaked outside scope: %s", out)
	}
}

func containsSubstring(haystack, needle string) bool {
	return len(haystack) >= len(needle) && (func() bool {
		for i := 0; i+len(needle) <= len(haystack); i++ {
			if haystack[i:i+len(needle)] == needle {
				return true
			}
		}
		return false
	})()
}
