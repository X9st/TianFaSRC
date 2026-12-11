package task_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/X9st/TianFaSRC/internal/auth"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/store/postgres"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Transcript pruning must delete old rows and keep both recent ones and rows of
// a run that is still marked running.
func TestRetentionPrunesOnlyOldTranscripts(t *testing.T) {
	base := os.Getenv("TIANFA_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("set TIANFA_TEST_DATABASE_URL")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	name := "tianfa_retention_" + strings.ReplaceAll(identity.NewID(), "-", "")[:16]
	adminCfg, _ := pgxpool.ParseConfig(base)
	adminCfg.ConnConfig.Database = "postgres"
	admin, err := pgxpool.NewWithConfig(ctx, adminCfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP DATABASE "+name); admin.Close() })
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	user, err := (auth.Store{Pool: pool}).InitAdmin(ctx, "admin@example.invalid", "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	create := task.CreateInput{Title: "retention", Goals: []task.GoalInput{{Text: "x", Priority: 5}}}
	create.Scope.Entries = []task.ScopeEntryInput{{Effect: "allow", Kind: "domain", Value: "example.test"}}
	created, err := (task.Store{Pool: pool}).Create(ctx, user.OrganizationID, user.ID, create)
	if err != nil {
		t.Fatal(err)
	}
	finishedRun := identity.NewID()
	runningRun := identity.NewID()
	for runID, status := range map[string]string{finishedRun: "succeeded", runningRun: "running"} {
		if _, err := pool.Exec(ctx, `INSERT INTO agent_runs(id,organization_id,task_id,role,status,prompt_version,prompt_hash,session_key,started_at)
VALUES($1,$2,$3,'worker',$4,1,'test-hash','test-session',now())`, runID, user.OrganizationID, created.Task.ID, status); err != nil {
			t.Fatal(err)
		}
	}
	insertMessage := func(runID, content string, age time.Duration) {
		if _, err := pool.Exec(ctx, `INSERT INTO agent_messages(id,run_id,ordinal,role,trust_level,content,created_at) VALUES($1,$2,(SELECT coalesce(max(ordinal),0)+1 FROM agent_messages WHERE run_id=$2),'user','trusted',$3,now()-make_interval(secs => $4))`, identity.NewID(), runID, content, age.Seconds()); err != nil {
			t.Fatal(err)
		}
	}
	insertMessage(finishedRun, "old-finished", 40*24*time.Hour)
	insertMessage(finishedRun, "new-finished", time.Hour)
	insertMessage(runningRun, "old-running", 40*24*time.Hour)

	pruner := task.Retention{Pool: pool, MessageDays: 30, AttemptDays: 90}
	if _, _, err := pruner.Prune(ctx); err != nil {
		t.Fatal(err)
	}
	var remaining []string
	rows, err := pool.Query(ctx, `SELECT content FROM agent_messages ORDER BY content`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var content string
		rows.Scan(&content)
		remaining = append(remaining, content)
	}
	rows.Close()
	want := map[string]bool{"new-finished": true, "old-running": true}
	if len(remaining) != len(want) {
		t.Fatalf("remaining=%v", remaining)
	}
	for _, content := range remaining {
		if !want[content] {
			t.Fatalf("unexpected remaining row %q (rows=%v)", content, remaining)
		}
	}
}
