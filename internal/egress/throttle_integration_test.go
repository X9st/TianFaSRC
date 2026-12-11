package egress

import (
	"context"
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

func TestBreakerReadsRecordedThrottling(t *testing.T) {
	base := os.Getenv("TIANFA_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("set TIANFA_TEST_DATABASE_URL")
	}
	ctx := context.Background()
	adminConfig, err := pgx.ParseConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.ConnectConfig(ctx, adminConfig)
	if err != nil {
		t.Fatal(err)
	}
	dbName := "tianfa_throttle_" + strings.ReplaceAll(identity.NewID(), "-", "")[16:]
	if _, err = admin.Exec(ctx, "CREATE DATABASE "+dbName); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP DATABASE "+dbName); _ = admin.Close(ctx) })
	config, err := pgxpool.ParseConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.Database = dbName
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	user, err := (auth.Store{Pool: pool}).InitAdmin(ctx, "egress@example.invalid", "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	item, err := (task.Store{Pool: pool}).Create(ctx, user.OrganizationID, user.ID, task.CreateInput{
		Title: "熔断验收", Description: "授权测试",
		Goals: []task.GoalInput{{Text: "验证熔断", Priority: 5}},
		Scope: struct {
			Entries []task.ScopeEntryInput `json:"entries"`
		}{Entries: []task.ScopeEntryInput{{Effect: "allow", Kind: "domain", Value: "example.invalid"}}},
	})
	if err != nil {
		t.Fatal(err)
	}

	store := traffic.Store{Pool: pool, Blobs: blob.Store{Root: t.TempDir()}}
	record := func(status int) {
		now := time.Now().UTC()
		if _, err := store.Record(ctx, traffic.RecordInput{
			OrganizationID: user.OrganizationID, TaskID: item.Task.ID,
			Method: "GET", URL: "https://example.invalid/", RemoteIP: "203.0.113.9", StatusCode: status,
			RequestRaw:  []byte("GET / HTTP/1.1\r\nHost: example.invalid\r\n\r\n"),
			ResponseRaw: []byte("HTTP/1.1 " + statusLine(status) + "\r\n\r\nno"),
			RequestedAt: now, RespondedAt: now.Add(10 * time.Millisecond),
		}); err != nil {
			t.Fatal(err)
		}
	}

	throttle := NewThrottle(5, 1, pool)
	if _, open := throttle.Breaker(ctx, item.Task.ID, "example.invalid"); open {
		t.Fatal("an empty host must not be paused")
	}
	record(429)
	record(429)
	if _, open := throttle.Breaker(ctx, item.Task.ID, "example.invalid"); open {
		t.Fatal("two 429s are not a pattern yet")
	}
	record(429)
	wait, open := throttle.Breaker(ctx, item.Task.ID, "example.invalid")
	if !open || wait <= 0 || wait > time.Minute {
		t.Fatalf("three 429s must open the breaker for a minute, got %s open=%v", wait, open)
	}
	// Another host on the same task is unaffected.
	if _, other := throttle.Breaker(ctx, item.Task.ID, "other.invalid"); other {
		t.Fatal("breaker state must be per host")
	}
}

func statusLine(status int) string {
	switch status {
	case 429:
		return "429 Too Many Requests"
	case 503:
		return "503 Service Unavailable"
	}
	return "200 OK"
}
