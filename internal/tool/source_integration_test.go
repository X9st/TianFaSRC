package tool

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/X9st/TianFaSRC/internal/auth"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/source"
	"github.com/X9st/TianFaSRC/internal/store/postgres"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestTaskSourceToolsEndToEnd(t *testing.T) {
	base := os.Getenv("TIANFA_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("set TIANFA_TEST_DATABASE_URL")
	}
	ctx := context.Background()
	cfg, err := pgx.ParseConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	dbName := "tianfa_sourcetool_" + strings.ReplaceAll(identity.NewID(), "-", "")[16:]
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+dbName); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP DATABASE "+dbName) })
	poolCfg, err := pgxpool.ParseConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	poolCfg.ConnConfig.Database = dbName
	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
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
	input := task.CreateInput{Title: "source tools", Goals: []task.GoalInput{{Text: "audit", Priority: 5}}}
	input.Scope.Entries = []task.ScopeEntryInput{{Effect: "allow", Kind: "domain", Value: "example.test"}}
	first, err := (task.Store{Pool: pool}).Create(ctx, user.OrganizationID, user.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := (task.Store{Pool: pool}).Create(ctx, user.OrganizationID, user.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	var archive bytes.Buffer
	writer := zip.NewWriter(&archive)
	entry, err := writer.Create("src/main.go")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = entry.Write([]byte("package main\nfunc Handler() { validate() }\nfunc validate() {}\n")); err != nil {
		t.Fatal(err)
	}
	if err = writer.Close(); err != nil {
		t.Fatal(err)
	}
	snapshot, err := (source.Store{Pool: pool}).InstallZIP(ctx, user.OrganizationID, first.Task.ID, user.ID, "audit revision", archive.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	dispatcher := Dispatcher{Pool: pool}
	searchInput, _ := json.Marshal(sourceSearchInput{SnapshotID: snapshot.ID, Query: "validate"})
	search, err := dispatcher.searchSource(ctx, Call{OrganizationID: user.OrganizationID, TaskID: first.Task.ID, Input: searchInput})
	if err != nil || !bytes.Contains(search.Output, []byte(`"line":2`)) {
		t.Fatalf("search=%s err=%v", search.Output, err)
	}
	outlineInput, _ := json.Marshal(sourceOutlineInput{SnapshotID: snapshot.ID, Path: "src/main.go"})
	outline, err := dispatcher.outlineSource(ctx, Call{OrganizationID: user.OrganizationID, TaskID: first.Task.ID, Input: outlineInput})
	if err != nil || !bytes.Contains(outline.Output, []byte("Handler")) {
		t.Fatalf("outline=%s err=%v", outline.Output, err)
	}
	calls, err := dispatcher.sourceCalls(ctx, Call{OrganizationID: user.OrganizationID, TaskID: first.Task.ID, Input: outlineInput})
	if err != nil || !bytes.Contains(calls.Output, []byte(`"callee":"validate"`)) {
		t.Fatalf("calls=%s err=%v", calls.Output, err)
	}
	readInput, _ := json.Marshal(sourceReadInput{SnapshotID: snapshot.ID, Path: "src/main.go", StartLine: 2, EndLine: 2})
	read, err := dispatcher.readSource(ctx, Call{OrganizationID: user.OrganizationID, TaskID: first.Task.ID, Input: readInput})
	if err != nil || !bytes.Contains(read.Output, []byte(`"line":2`)) || !bytes.Contains(read.Output, []byte(`"sha256":"`)) {
		t.Fatalf("read=%s err=%v", read.Output, err)
	}
	other, err := dispatcher.searchSource(ctx, Call{OrganizationID: user.OrganizationID, TaskID: second.Task.ID, Input: searchInput})
	if err != nil || bytes.Contains(other.Output, []byte("main.go")) {
		t.Fatalf("cross-task search=%s err=%v", other.Output, err)
	}
	if _, err = dispatcher.readSource(ctx, Call{OrganizationID: user.OrganizationID, TaskID: second.Task.ID, Input: readInput}); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("cross-task read=%v", err)
	}
	nextArchive := bytes.Buffer{}
	nextWriter := zip.NewWriter(&nextArchive)
	nextFile, err := nextWriter.Create("src/main.go")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = nextFile.Write([]byte("package main\nfunc Handler() { changed() }\n")); err != nil {
		t.Fatal(err)
	}
	if err = nextWriter.Close(); err != nil {
		t.Fatal(err)
	}
	next, err := (source.Store{Pool: pool}).InstallZIP(ctx, user.OrganizationID, first.Task.ID, user.ID, "audit revision 2", nextArchive.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	diffInput, _ := json.Marshal(sourceDiffInput{FromSnapshotID: snapshot.ID, ToSnapshotID: next.ID})
	diff, err := dispatcher.sourceDiff(ctx, Call{OrganizationID: user.OrganizationID, TaskID: first.Task.ID, Input: diffInput})
	if err != nil || !bytes.Contains(diff.Output, []byte(`"changed_count":1`)) {
		t.Fatalf("diff=%s err=%v", diff.Output, err)
	}
	if _, err = dispatcher.sourceDiff(ctx, Call{OrganizationID: user.OrganizationID, TaskID: second.Task.ID, Input: diffInput}); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("cross-task diff=%v", err)
	}
}
