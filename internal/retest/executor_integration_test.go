package retest_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/X9st/TianFaSRC/internal/auth"
	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/finding"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/policy"
	"github.com/X9st/TianFaSRC/internal/retest"
	"github.com/X9st/TianFaSRC/internal/store/postgres"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/X9st/TianFaSRC/internal/traffic"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// The three verdicts a retest can produce, plus the two operational guarantees:
// one external request per evidence version, and an interrupted run becomes
// failed instead of staying running forever.
func TestAutoRetestVerdictsAndIdempotency(t *testing.T) {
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
	name := "tianfa_retest_" + strings.ReplaceAll(identity.NewID(), "-", "")[16:]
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

	var body atomic.Value
	body.Store("vulnerable")
	var hits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(body.Load().(string)))
	}))
	defer target.Close()
	parsed, err := url.Parse(target.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(parsed.Port())
	if err != nil {
		t.Fatal(err)
	}

	tasks := task.Store{Pool: pool}
	create := task.CreateInput{Title: "retest", Goals: []task.GoalInput{{Text: "audit", Priority: 5}}}
	create.Scope.Entries = []task.ScopeEntryInput{{Effect: "allow", Kind: "ip", Value: "127.0.0.1", Ports: []int{port}}}
	created, err := tasks.Create(ctx, user.OrganizationID, user.ID, create)
	if err != nil {
		t.Fatal(err)
	}
	asset, err := tasks.UpsertAsset(ctx, user.OrganizationID, user.ID, task.AssetInput{Kind: "ip", Value: "127.0.0.1", SourceTaskID: &created.Task.ID})
	if err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	findings := finding.Store{Pool: pool, Blobs: blob.Store{Root: dataDir}}
	item, err := findings.Create(ctx, user.OrganizationID, user.ID, finding.Input{TaskID: created.Task.ID, Title: "probe", VulnerabilityType: "authorization", Location: "/probe", Severity: "high", AssetIDs: []string{asset.ID}})
	if err != nil {
		t.Fatal(err)
	}

	trafficStore := traffic.Store{Pool: pool, Blobs: blob.Store{Root: dataDir}}
	baseline := recordTraffic(ctx, t, trafficStore, user.OrganizationID, created.Task.ID, target.URL+"/probe?ref=1", "safe")
	proof := recordTraffic(ctx, t, trafficStore, user.OrganizationID, created.Task.ID, target.URL+"/probe?ref=1", "vulnerable")
	if _, err := findings.BindTraffic(ctx, user.OrganizationID, user.ID, item.ID, baseline, "baseline", "before"); err != nil {
		t.Fatal(err)
	}
	if _, err := findings.BindTraffic(ctx, user.OrganizationID, user.ID, item.ID, proof, "proof", "after"); err != nil {
		t.Fatal(err)
	}
	current, err := findings.Get(ctx, user.OrganizationID, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := findings.Confirm(ctx, user.OrganizationID, user.ID, item.ID, current.Version); err != nil {
		t.Fatal(err)
	}

	executor := retest.Executor{Pool: pool, DataDir: dataDir, Enforcer: policy.Enforcer{TestOnlyAllowPrivate: true}}

	first, err := findings.CreateAutoRetest(ctx, user.OrganizationID, user.ID, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := findings.CreateAutoRetest(ctx, user.OrganizationID, user.ID, item.ID)
	if err != nil || duplicate.ID != first.ID {
		t.Fatalf("duplicate schedule: %+v %v", duplicate, err)
	}
	ran, err := executor.Run(ctx, user.OrganizationID, user.ID, first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if ran.Conclusion == nil || *ran.Conclusion != "still_vulnerable" {
		t.Fatalf("still verdict: %+v", ran)
	}
	if listed, err := findings.Evidence(ctx, user.OrganizationID, item.ID); err != nil || len(listed) != 3 {
		t.Fatalf("verification binding: %d %+v %v", len(listed), ran.Observations, err)
	}
	if hits.Load() != 1 {
		t.Fatalf("duplicate schedule sent %d requests", hits.Load())
	}
	if _, err := executor.Run(ctx, user.OrganizationID, user.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 1 {
		t.Fatalf("second run sent another request: %d", hits.Load())
	}

	body.Store("safe")
	fixedRun := runNew(ctx, t, findings, executor, user.OrganizationID, user.ID, item.ID)
	if fixedRun.Conclusion == nil || *fixedRun.Conclusion != "fixed" {
		t.Fatalf("fixed verdict: %+v", fixedRun)
	}

	body.Store("changed")
	unknown := runNew(ctx, t, findings, executor, user.OrganizationID, user.ID, item.ID)
	if unknown.Conclusion == nil || *unknown.Conclusion != "inconclusive" {
		t.Fatalf("inconclusive verdict: %+v", unknown)
	}

	// A run interrupted by a restart must be visible as failed.
	if _, err := pool.Exec(ctx, `UPDATE retests SET status='running',started_at=now()-interval '1 hour' WHERE id=$1`, unknown.ID); err != nil {
		t.Fatal(err)
	}
	recovered, err := findings.RecoverStaleRetests(ctx, 10*time.Minute)
	if err != nil || recovered != 1 {
		t.Fatalf("recover: %d %v", recovered, err)
	}
	stale, err := findings.GetRetest(ctx, user.OrganizationID, unknown.ID)
	if err != nil || stale.Status != "failed" || !strings.Contains(stale.Error, "重启") {
		t.Fatalf("stale: %+v %v", stale, err)
	}
}

func runNew(ctx context.Context, t *testing.T, findings finding.Store, executor retest.Executor, orgID, actorID, findingID string) finding.Retest {
	t.Helper()
	item, err := findings.CreateAutoRetest(ctx, orgID, actorID, findingID)
	if err != nil {
		t.Fatal(err)
	}
	ran, err := executor.Run(ctx, orgID, actorID, item.ID)
	if err != nil {
		t.Fatal(err)
	}
	return ran
}

func recordTraffic(ctx context.Context, t *testing.T, store traffic.Store, orgID, taskID, target, response string) string {
	t.Helper()
	request, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := httputil.DumpRequestOut(request, true)
	if err != nil {
		t.Fatal(err)
	}
	entry, err := store.Record(ctx, traffic.RecordInput{
		OrganizationID: orgID, TaskID: taskID, Method: http.MethodGet, URL: target, RemoteIP: "127.0.0.1",
		StatusCode: 200, RequestRaw: raw,
		ResponseRaw: []byte("HTTP/1.1 200 OK\r\nContent-Length: " + strconv.Itoa(len(response)) + "\r\n\r\n" + response),
		RequestedAt: time.Now().Add(-time.Minute), RespondedAt: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	return entry.ID
}
