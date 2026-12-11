package skill_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/X9st/TianFaSRC/internal/auth"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/skill"
	"github.com/X9st/TianFaSRC/internal/store/postgres"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func skillZIP(t *testing.T, name string) []byte {
	t.Helper()
	body := "---\nname: " + name + "\nversion: 1.0.0\ndescription: 测试技能\nagents: [worker]\nmcps: [demo]\ncapabilities: [network.http]\n---\n只读。"
	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	file, err := writer.Create("SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// A task with no pinned skills may load anything; once one skill is pinned, an
// unbound skill is invisible to that task's runs.
func TestTaskSkillBindingGatesLoad(t *testing.T) {
	base := os.Getenv("TIANFA_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("set TIANFA_TEST_DATABASE_URL")
	}
	ctx := context.Background()
	config, err := pgx.ParseConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.ConnectConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	name := "tianfa_skill_" + strings.ReplaceAll(identity.NewID(), "-", "")[16:]
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP DATABASE "+name) })
	poolConfig, err := pgxpool.ParseConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	poolConfig.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, poolConfig)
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
	store := skill.Store{Pool: pool}
	first, err := store.InstallZIP(ctx, user.OrganizationID, user.ID, skillZIP(t, "alpha"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.InstallZIP(ctx, user.OrganizationID, user.ID, skillZIP(t, "beta"))
	if err != nil {
		t.Fatal(err)
	}
	create := task.CreateInput{Title: "skills", Goals: []task.GoalInput{{Text: "audit", Priority: 5}}}
	create.Scope.Entries = []task.ScopeEntryInput{{Effect: "allow", Kind: "domain", Value: "example.test"}}
	created, err := (task.Store{Pool: pool}).Create(ctx, user.OrganizationID, user.ID, create)
	if err != nil {
		t.Fatal(err)
	}
	runID := identity.NewID()
	if _, err := pool.Exec(ctx, `INSERT INTO agent_runs(id,organization_id,task_id,role,status,prompt_version,prompt_hash,session_key) VALUES($1,$2,$3,'worker','running',1,'test',1)`, runID, user.OrganizationID, created.Task.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Load(ctx, user.OrganizationID, runID, "alpha"); err != nil {
		t.Fatalf("unrestricted load: %v", err)
	}
	if err := store.BindTaskSkills(ctx, user.OrganizationID, user.ID, created.Task.ID, []string{second.ID}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Load(ctx, user.OrganizationID, runID, "alpha"); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("unbound skill loaded: %v", err)
	}
	if _, _, err := store.Load(ctx, user.OrganizationID, runID, "beta"); err != nil {
		t.Fatalf("bound skill denied: %v", err)
	}
	bound, err := store.TaskSkills(ctx, user.OrganizationID, created.Task.ID)
	if err != nil || len(bound) != 1 || bound[0].ID != second.ID {
		t.Fatalf("task skills: %+v %v", bound, err)
	}
	if err := store.BindTaskSkills(ctx, user.OrganizationID, user.ID, created.Task.ID, []string{first.ID, first.ID}); !errors.Is(err, task.ErrInvalid) {
		t.Fatalf("duplicate ids: %v", err)
	}
	if err := store.BindTaskSkills(ctx, user.OrganizationID, user.ID, created.Task.ID, []string{identity.NewID()}); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("foreign skill: %v", err)
	}
	if err := store.BindTaskSkills(ctx, user.OrganizationID, user.ID, created.Task.ID, nil); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.Load(ctx, user.OrganizationID, runID, "alpha"); err != nil {
		t.Fatalf("clear binding did not restore access: %v", err)
	}
}
