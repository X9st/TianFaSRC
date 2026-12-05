package source

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/X9st/TianFaSRC/internal/auth"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/store/postgres"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestSnapshotTaskIsolation(t *testing.T) {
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
	name := "tianfa_source_" + strings.ReplaceAll(identity.NewID(), "-", "")[16:]
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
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
	if err = postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	user, err := (auth.Store{Pool: pool}).InitAdmin(ctx, "admin@example.invalid", "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	input := task.CreateInput{Title: "source", Goals: []task.GoalInput{{Text: "audit", Priority: 5}}}
	input.Scope.Entries = []task.ScopeEntryInput{{Effect: "allow", Kind: "domain", Value: "example.test"}}
	one, err := (task.Store{Pool: pool}).Create(ctx, user.OrganizationID, user.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	two, err := (task.Store{Pool: pool}).Create(ctx, user.OrganizationID, user.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	store := Store{Pool: pool}
	snapshot, err := store.InstallZIP(ctx, user.OrganizationID, one.Task.ID, user.ID, "revision 1", testZIP(t, map[string]string{"src/main.go": "package main\nfunc main() {}\n"}))
	if err != nil {
		t.Fatal(err)
	}
	files, err := store.Files(ctx, user.OrganizationID, one.Task.ID, snapshot.ID)
	if err != nil || len(files) != 1 {
		t.Fatalf("files=%v err=%v", files, err)
	}
	file, content, err := store.Content(ctx, user.OrganizationID, one.Task.ID, snapshot.ID, "src/main.go")
	if err != nil || file.SHA256 != digest(content) {
		t.Fatalf("content=%s err=%v", content, err)
	}
	other, err := store.Files(ctx, user.OrganizationID, two.Task.ID, snapshot.ID)
	if err != nil || len(other) != 0 {
		t.Fatalf("cross-task files=%v err=%v", other, err)
	}
	if _, _, err = store.Content(ctx, user.OrganizationID, two.Task.ID, snapshot.ID, "src/main.go"); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("cross-task content: %v", err)
	}
	hits, err := store.Search(ctx, user.OrganizationID, one.Task.ID, snapshot.ID, "func", 10)
	if err != nil || len(hits) != 1 || hits[0].Line != 2 || hits[0].SHA256 != file.SHA256 {
		t.Fatalf("hits=%v err=%v", hits, err)
	}
	hits, err = store.Search(ctx, user.OrganizationID, two.Task.ID, snapshot.ID, "func", 10)
	if err != nil || len(hits) != 0 {
		t.Fatalf("cross-task hits=%v err=%v", hits, err)
	}
	updated, err := store.InstallZIP(ctx, user.OrganizationID, one.Task.ID, user.ID, "revision 2", testZIP(t, map[string]string{"src/main.go": "package main\nfunc main() { changed() }\n", "src/new.py": "def added():\n    pass\n"}))
	if err != nil {
		t.Fatal(err)
	}
	diff, err := store.Diff(ctx, user.OrganizationID, one.Task.ID, snapshot.ID, updated.ID)
	if err != nil || len(diff.Added) != 1 || len(diff.Changed) != 1 || len(diff.Removed) != 0 {
		t.Fatalf("diff=%+v err=%v", diff, err)
	}
	if _, err = store.Diff(ctx, user.OrganizationID, two.Task.ID, snapshot.ID, updated.ID); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("cross-task diff: %v", err)
	}
}
