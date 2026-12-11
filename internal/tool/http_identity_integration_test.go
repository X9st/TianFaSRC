package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/X9st/TianFaSRC/internal/auth"
	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/store/postgres"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/X9st/TianFaSRC/internal/traffic"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestHTTPIdentityEncryptedAndTaskBound(t *testing.T) {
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
	name := "tianfa_auth_" + strings.ReplaceAll(identity.NewID(), "-", "")[16:]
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
	input := task.CreateInput{Title: "identity test", Goals: []task.GoalInput{{Text: "verify", Priority: 5}}}
	input.Scope.Entries = []task.ScopeEntryInput{{Effect: "allow", Kind: "domain", Value: "example.test"}}
	created, err := (task.Store{Pool: pool}).Create(ctx, user.OrganizationID, user.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	store := HTTPIdentityStore{Pool: pool, DataDir: t.TempDir()}
	item, err := store.Create(ctx, user.OrganizationID, created.Task.ID, user.ID, HTTPIdentityInput{Name: "ordinary", Origin: "https://example.test", Headers: map[string]string{"Cookie": "session=very-secret"}})
	if err != nil {
		t.Fatal(err)
	}
	var ciphertext []byte
	if err := pool.QueryRow(ctx, `SELECT v.ciphertext FROM task_http_identities i JOIN secret_values v ON v.id=i.secret_ref WHERE i.id=$1`, item.ID).Scan(&ciphertext); err != nil || bytes.Contains(ciphertext, []byte("very-secret")) {
		t.Fatalf("credential persisted in plaintext: %v", err)
	}
	headers, err := store.Headers(ctx, user.OrganizationID, created.Task.ID, item.ID, "https://example.test:443/api")
	if err != nil || headers["Cookie"] != "session=very-secret" {
		t.Fatalf("headers=%v err=%v", headers, err)
	}
	if _, err := store.Headers(ctx, user.OrganizationID, created.Task.ID, item.ID, "https://outside.test:443/api"); !errors.Is(err, task.ErrInvalid) {
		t.Fatalf("cross-origin identity accepted: %v", err)
	}
	items, err := store.List(ctx, user.OrganizationID, created.Task.ID)
	if err != nil || len(items) != 1 || strings.Contains(items[0].Name, "very-secret") {
		t.Fatalf("list=%v err=%v", items, err)
	}
	if err := store.Delete(ctx, user.OrganizationID, created.Task.ID, item.ID, user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Headers(ctx, user.OrganizationID, created.Task.ID, item.ID, "https://example.test:443/api"); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("deleted identity remained usable: %v", err)
	}
	trafficStore := traffic.Store{Pool: pool, Blobs: blob.Store{Root: store.DataDir}}
	when := time.Now()
	exchange, err := trafficStore.Record(ctx, traffic.RecordInput{OrganizationID: user.OrganizationID, TaskID: created.Task.ID, Method: "POST", URL: "https://example.test:443/api", RemoteIP: "203.0.113.10", StatusCode: 200, RequestHeaders: map[string][]string{"Cookie": {"session=very-secret"}}, ResponseHeaders: map[string][]string{"Set-Cookie": {"renewed=secret"}}, RequestRaw: []byte("POST /api HTTP/1.1\r\nHost: example.test\r\nCookie: session=very-secret\r\n\r\n"), ResponseRaw: []byte("HTTP/1.1 200 OK\r\nContent-Length: 8\r\nSet-Cookie: renewed=secret\r\n\r\nobserved"), RequestedAt: when, RespondedAt: when.Add(time.Millisecond)})
	if err != nil {
		t.Fatal(err)
	}
	dispatcher := Dispatcher{Pool: pool, DataDir: store.DataDir}
	searchInput, _ := json.Marshal(trafficSearchInput{Host: "example.test"})
	search, err := dispatcher.searchTraffic(ctx, Call{OrganizationID: user.OrganizationID, TaskID: created.Task.ID, Input: searchInput})
	if err != nil || !bytes.Contains(search.Output, []byte(exchange.ID)) {
		t.Fatalf("traffic search=%s err=%v", search.Output, err)
	}
	getInput, _ := json.Marshal(trafficGetInput{ID: exchange.ID})
	got, err := dispatcher.getTraffic(ctx, Call{OrganizationID: user.OrganizationID, TaskID: created.Task.ID, Input: getInput})
	if err != nil || !bytes.Contains(got.Output, []byte("observed")) || bytes.Contains(got.Output, []byte("very-secret")) || bytes.Contains(got.Output, []byte("renewed=secret")) {
		t.Fatalf("traffic get=%s err=%v", got.Output, err)
	}
	if _, err := dispatcher.getTraffic(ctx, Call{OrganizationID: user.OrganizationID, TaskID: identity.NewID(), Input: getInput}); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("cross-task traffic read: %v", err)
	}
	coverage, err := dispatcher.trafficCoverage(ctx, Call{OrganizationID: user.OrganizationID, TaskID: created.Task.ID, Input: json.RawMessage(`{}`)})
	if err != nil || !bytes.Contains(coverage.Output, []byte(`"host":"example.test"`)) {
		t.Fatalf("coverage=%s err=%v", coverage.Output, err)
	}
	other, err := dispatcher.trafficCoverage(ctx, Call{OrganizationID: user.OrganizationID, TaskID: identity.NewID(), Input: json.RawMessage(`{}`)})
	if err != nil || bytes.Contains(other.Output, []byte("example.test")) {
		t.Fatalf("cross-task coverage=%s err=%v", other.Output, err)
	}
}
