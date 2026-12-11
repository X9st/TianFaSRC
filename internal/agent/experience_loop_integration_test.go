package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/X9st/TianFaSRC/internal/experience"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

// seedSourceTask creates an earlier task in the same organization. An entry is
// never delivered back to the task it came from, so the fixture task cannot be
// its own source.
func seedSourceTask(t *testing.T, s Scheduler, orgID, actorID, title string) string {
	t.Helper()
	created, err := (task.Store{Pool: s.Engine.Pool}).Create(context.Background(), orgID, actorID, task.CreateInput{
		Title: title,
		Goals: []task.GoalInput{{Text: "沉淀一条方法", Priority: 5}},
		Scope: struct {
			Entries []task.ScopeEntryInput `json:"entries"`
		}{Entries: []task.ScopeEntryInput{{Effect: "allow", Kind: "domain", Value: "source.bench.lab"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return created.Task.ID
}

// The loop that used to be open: an entry was delivered to the planner, but the
// only role that can adopt (the worker) never received it, so nothing was ever
// adopted or scored. This test drives delivery → adopt → feedback end to end.
func TestExperienceLoopDeliversToWorkerAndRecordsContradiction(t *testing.T) {
	s, orgID, taskID, intentID := schedulerFixture(t)
	ctx := context.Background()
	store := experience.Store{Pool: s.Engine.Pool}

	var actorID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT created_by FROM tasks WHERE id=$1`, taskID).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	srcTask := seedSourceTask(t, s, orgID, actorID, "来源任务")
	entryID := identity.NewID()
	if _, err := s.Engine.Pool.Exec(ctx, `INSERT INTO experience_entries
(id,organization_id,title,tags,prerequisites,steps,success_condition,failure_condition,auth_context,scope,source_task_id,source_kind,method_key,state)
VALUES($1,$2,'对象归属对比','{"idor","越权"}','目标存在可枚举的对象 id','{"以身份 A 读取对象","以身份 B 读取同一对象"}','两个身份返回同一对象','对象带主体校验','any','application',$3,'worker','test:method:1','ready')`,
		entryID, orgID, srcTask); err != nil {
		t.Fatal(err)
	}

	// Delivery is term-matched against the task title/description/goals, and the
	// fixture task is deliberately generic. Give it the domain terms this test is
	// about (idor/越权) so the entry is eligible; an unrelated task must not get it.
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE tasks SET title='对象归属对比验证',description='越权 idor 对象归属校验' WHERE id=$1`, taskID); err != nil {
		t.Fatal(err)
	}

	// The worker asks for experiences for its own intent.
	delivered, err := store.Deliver(ctx, orgID, taskID, intentID, "worker")
	if err != nil {
		t.Fatal(err)
	}
	if len(delivered) != 1 || delivered[0].ID != entryID {
		t.Fatalf("worker delivery=%v", delivered)
	}
	var stage string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT stage FROM experience_deliveries WHERE task_id=$1 AND entry_id=$2`, taskID, entryID).Scan(&stage); err != nil {
		t.Fatal(err)
	}
	if stage != "worker" {
		t.Fatalf("delivery stage=%s want worker", stage)
	}

	// Adoption requires a confirmed fact produced by this intent.
	factID := identity.NewID()
	if _, err := s.Engine.Pool.Exec(ctx, `INSERT INTO exploration_nodes(id,task_id,kind,state,summary,source_intent_id)
VALUES($1,$2,'fact','confirmed','目标返回对象所属主体字段，可用于对比',$3)`, factID, taskID, intentID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Adopt(ctx, orgID, taskID, intentID, entryID, 1, factID, "按经验比较两次响应"); err != nil {
		t.Fatal(err)
	}

	// A contradiction must leave a reason on the entry, not only on this use.
	if _, err := store.Feedback(ctx, orgID, taskID, intentID, entryID, "contradicted", nil, nil, "目标对两个身份都返回 403，归属校验存在"); err != nil {
		t.Fatal(err)
	}
	var note string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT validation_note FROM experience_entries WHERE id=$1`, entryID).Scan(&note); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "反证：") || !strings.Contains(note, "403") {
		t.Fatalf("validation_note=%q", note)
	}

	// And the next delivery carries it, so the next reader sees why.
	again, err := store.Deliver(ctx, orgID, taskID, intentID, "worker")
	if err != nil {
		t.Fatal(err)
	}
	if len(again) != 1 || !strings.Contains(again[0].ValidationNote, "403") {
		t.Fatalf("delivered entry lost the contradiction note: %+v", again)
	}
}

// Adoption without a local applicability fact must be refused: an entry is a
// method borrowed from another target, not evidence about this one.
func TestAdoptRequiresLocalApplicabilityFact(t *testing.T) {
	s, orgID, taskID, intentID := schedulerFixture(t)
	ctx := context.Background()
	store := experience.Store{Pool: s.Engine.Pool}
	var actorID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT created_by FROM tasks WHERE id=$1`, taskID).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	srcTask := seedSourceTask(t, s, orgID, actorID, "来源任务二")
	entryID := identity.NewID()
	if _, err := s.Engine.Pool.Exec(ctx, `INSERT INTO experience_entries
(id,organization_id,title,tags,steps,source_task_id,method_key,state)
VALUES($1,$2,'对象归属对比','{"idor"}','{"a","b"}',$3,'test:method:2','ready')`, entryID, orgID, srcTask); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Deliver(ctx, orgID, taskID, intentID, "worker"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Adopt(ctx, orgID, taskID, intentID, entryID, 1, identity.NewID(), ""); err == nil {
		t.Fatal("adopt with an unknown applicability fact must fail")
	}
}

func TestExperienceHintOnlyWhenDelivered(t *testing.T) {
	if got := experienceHint(nil); got != "" {
		t.Fatalf("empty delivery should add no hint, got %q", got)
	}
	got := experienceHint([]experience.Entry{{ID: "x"}})
	if !strings.Contains(got, "不是本目标的结论") {
		t.Fatalf("hint=%q", got)
	}
	if !strings.Contains(workerExperienceRule, "experience.adopt") {
		t.Fatal("worker rule must name the adopt tool, otherwise the model cannot follow it")
	}
}
