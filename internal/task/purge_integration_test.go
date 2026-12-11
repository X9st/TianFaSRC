package task_test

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

type purgeFixture struct {
	Pool  *pgxpool.Pool
	Store task.Store
	OrgID string
	User  string
}

func newPurgeFixture(t *testing.T) purgeFixture {
	t.Helper()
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
	dbName := "tianfa_purge_" + strings.ReplaceAll(identity.NewID(), "-", "")[16:]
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
	user, err := (auth.Store{Pool: pool}).InitAdmin(ctx, "purge@example.invalid", "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	return purgeFixture{Pool: pool, Store: task.Store{Pool: pool}, OrgID: user.OrganizationID, User: user.ID}
}

func (f purgeFixture) createTask(t *testing.T, title string) string {
	t.Helper()
	item, err := f.Store.Create(context.Background(), f.OrgID, f.User, task.CreateInput{
		Title: title, Description: "purge test",
		Goals: []task.GoalInput{{Text: "验证清理", Priority: 5}},
		Scope: struct {
			Entries []task.ScopeEntryInput `json:"entries"`
		}{Entries: []task.ScopeEntryInput{{Effect: "allow", Kind: "domain", Value: "example.invalid"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return item.Task.ID
}

func count(t *testing.T, pool *pgxpool.Pool, query string, args ...any) int {
	t.Helper()
	var value int
	if err := pool.QueryRow(context.Background(), query, args...).Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestDeletePurgesSelectedDataOnly(t *testing.T) {
	f := newPurgeFixture(t)
	ctx := context.Background()
	taskA := f.createTask(t, "待清理任务")
	taskB := f.createTask(t, "保留任务")

	// Traffic owned by A (Record creates the blobs and increments traffic_refs).
	trafficStore := traffic.Store{Pool: f.Pool, Blobs: blob.Store{Root: t.TempDir()}}
	now := time.Now().UTC()
	recorded, err := trafficStore.Record(ctx, traffic.RecordInput{
		OrganizationID: f.OrgID, TaskID: taskA, Method: "GET", URL: "https://example.invalid/a",
		RemoteIP: "203.0.113.1", StatusCode: 200,
		RequestRaw:  []byte("GET /a HTTP/1.1\r\nHost: example.invalid\r\n\r\n"),
		ResponseRaw: []byte("HTTP/1.1 200 OK\r\n\r\nsecret-a"),
		RequestedAt: now, RespondedAt: now.Add(time.Millisecond),
	})
	if err != nil {
		t.Fatal(err)
	}

	// Finding + evidence snapshot + artifact + retest.
	var originA string
	if err := f.Pool.QueryRow(ctx, `SELECT id FROM exploration_nodes WHERE task_id=$1 AND kind='origin'`, taskA).Scan(&originA); err != nil {
		t.Fatal(err)
	}
	findingA := identity.NewID()
	if _, err := f.Pool.Exec(ctx, `INSERT INTO findings(id,organization_id,task_id,node_id,fingerprint,title,vulnerability_type,location,severity)
VALUES($1,$2,$3,$4,$5,'越权','idor','GET /a','high')`, findingA, f.OrgID, taskA, originA, "fp-"+findingA); err != nil {
		t.Fatal(err)
	}
	snapshotSHA := strings.Repeat("a", 64)
	for _, sha := range []string{snapshotSHA, strings.Repeat("b", 64)} {
		if _, err := f.Pool.Exec(ctx, `INSERT INTO blobs(sha256,size_bytes,evidence_refs) VALUES($1,10,1)
ON CONFLICT (sha256) DO UPDATE SET evidence_refs=blobs.evidence_refs+1`, sha); err != nil {
			t.Fatal(err)
		}
	}
	snapshotID := identity.NewID()
	if _, err := f.Pool.Exec(ctx, `INSERT INTO evidence_snapshots(id,organization_id,task_id,source_traffic_id,metadata,request_headers,response_headers,request_sha256,captured_at)
VALUES($1,$2,$3,$4,'{}','{}','{}',$5,now())`, snapshotID, f.OrgID, taskA, recorded.ID, snapshotSHA); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Pool.Exec(ctx, `INSERT INTO evidence_bindings(id,finding_id,snapshot_id,role,position) VALUES($1,$2,$3,'proof',0)`, identity.NewID(), findingA, snapshotID); err != nil {
		t.Fatal(err)
	}
	artifactID := identity.NewID()
	if _, err := f.Pool.Exec(ctx, `INSERT INTO evidence_artifacts(id,organization_id,task_id,kind,media_type,size_bytes,sha256,metadata,captured_at,created_by)
VALUES($1,$2,$3,'file','text/plain',10,$4,'{}',now(),$5)`, artifactID, f.OrgID, taskA, strings.Repeat("b", 64), f.User); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Pool.Exec(ctx, `INSERT INTO artifact_bindings(id,finding_id,artifact_id,role,position) VALUES($1,$2,$3,'proof',0)`, identity.NewID(), findingA, artifactID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Pool.Exec(ctx, `INSERT INTO retests(id,finding_id,organization_id,task_id,evidence_version,scope_version,created_by)
VALUES($1,$2,$3,$4,1,1,$5)`, identity.NewID(), findingA, f.OrgID, taskA, f.User); err != nil {
		t.Fatal(err)
	}

	// Assets: one owned solely by A, one shared with B, one owned by B under A.
	assetOnlyA := identity.NewID()
	assetShared := identity.NewID()
	assetChildB := identity.NewID()
	for _, item := range []struct{ id, kind, key, source string }{
		{assetOnlyA, "endpoint", "https://a.example.invalid/only-a", taskA},
		{assetShared, "endpoint", "https://shared.example.invalid/x", taskA},
		{assetChildB, "endpoint", "https://b.example.invalid/child", taskB},
	} {
		parent := any(nil)
		if item.id == assetChildB {
			parent = assetOnlyA
		}
		if _, err := f.Pool.Exec(ctx, `INSERT INTO assets(id,organization_id,kind,canonical_key,display_value,raw_value,parent_id,source_task_id)
VALUES($1,$2,$3,$4,$4,$4,$5,$6)`, item.id, f.OrgID, item.kind, item.key, parent, item.source); err != nil {
			t.Fatal(err)
		}
	}
	for _, link := range []struct{ taskID, assetID string }{{taskA, assetOnlyA}, {taskA, assetShared}, {taskB, assetShared}, {taskB, assetChildB}} {
		if _, err := f.Pool.Exec(ctx, `INSERT INTO task_asset_links(task_id,asset_id) VALUES($1,$2)`, link.taskID, link.assetID); err != nil {
			t.Fatal(err)
		}
	}

	counts, err := f.Store.Delete(ctx, f.OrgID, f.User, taskA, task.PurgeOptions{Traffic: true, Findings: true, Evidence: true, Assets: true})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	want := task.PurgeCounts{Traffic: 1, Findings: 1, Artifacts: 1, Snapshots: 1, Assets: 1}
	if counts != want {
		t.Fatalf("counts=%+v want %+v", counts, want)
	}

	// A's data is gone, B's is untouched.
	if n := count(t, f.Pool, `SELECT count(*) FROM traffic WHERE task_id=$1`, taskA); n != 0 {
		t.Fatalf("traffic left: %d", n)
	}
	if n := count(t, f.Pool, `SELECT count(*) FROM findings WHERE task_id=$1`, taskA); n != 0 {
		t.Fatalf("findings left: %d", n)
	}
	if n := count(t, f.Pool, `SELECT count(*) FROM retests WHERE task_id=$1`, taskA); n != 0 {
		t.Fatalf("retests left: %d", n)
	}
	if n := count(t, f.Pool, `SELECT count(*) FROM evidence_snapshots WHERE task_id=$1`, taskA); n != 0 {
		t.Fatalf("snapshots left: %d", n)
	}
	if n := count(t, f.Pool, `SELECT count(*) FROM evidence_artifacts WHERE task_id=$1`, taskA); n != 0 {
		t.Fatalf("artifacts left: %d", n)
	}

	// The shared asset survives because task B still links it; it just loses A's link.
	if n := count(t, f.Pool, `SELECT count(*) FROM assets WHERE id=$1`, assetShared); n != 1 {
		t.Fatal("shared asset must survive")
	}
	if n := count(t, f.Pool, `SELECT count(*) FROM task_asset_links WHERE task_id=$1`, taskA); n != 0 {
		t.Fatalf("links left: %d", n)
	}
	// B's asset is detached from the deleted parent instead of being removed.
	var parent *string
	if err := f.Pool.QueryRow(ctx, `SELECT parent_id::text FROM assets WHERE id=$1`, assetChildB).Scan(&parent); err != nil {
		t.Fatal(err)
	}
	if parent != nil {
		t.Fatalf("child parent_id=%s, want NULL", *parent)
	}
	// A's own asset is gone.
	if n := count(t, f.Pool, `SELECT count(*) FROM assets WHERE id=$1`, assetOnlyA); n != 0 {
		t.Fatal("asset owned by the deleted task must be removed")
	}

	// The task row is soft-deleted, not dropped.
	var deleted bool
	if err := f.Pool.QueryRow(ctx, `SELECT deleted_at IS NOT NULL FROM tasks WHERE id=$1`, taskA).Scan(&deleted); err != nil {
		t.Fatal(err)
	}
	if !deleted {
		t.Fatal("task must be soft-deleted")
	}
	if n := count(t, f.Pool, `SELECT count(*) FROM traffic WHERE task_id=$1`, taskB); n != 0 {
		t.Fatalf("task B traffic changed: %d", n)
	}

	// Snapshot and artifact blobs lost their evidence reference; traffic blobs are
	// also released, and both should be marked orphaned for the collector.
	for _, sha := range []string{snapshotSHA, strings.Repeat("b", 64)} {
		var refs int
		var orphaned bool
		if err := f.Pool.QueryRow(ctx, `SELECT evidence_refs, orphaned_at IS NOT NULL FROM blobs WHERE sha256=$1`, sha).Scan(&refs, &orphaned); err != nil {
			t.Fatal(err)
		}
		if refs != 0 || !orphaned {
			t.Fatalf("blob %s refs=%d orphaned=%v", sha[:6], refs, orphaned)
		}
	}
}

func TestDeleteWithoutPurgeKeepsData(t *testing.T) {
	f := newPurgeFixture(t)
	ctx := context.Background()
	taskA := f.createTask(t, "仅软删除")
	now := time.Now().UTC()
	trafficStore := traffic.Store{Pool: f.Pool, Blobs: blob.Store{Root: t.TempDir()}}
	if _, err := trafficStore.Record(ctx, traffic.RecordInput{
		OrganizationID: f.OrgID, TaskID: taskA, Method: "GET", URL: "https://example.invalid/keep",
		RemoteIP: "203.0.113.2", StatusCode: 200,
		RequestRaw:  []byte("GET /keep HTTP/1.1\r\nHost: example.invalid\r\n\r\n"),
		ResponseRaw: []byte("HTTP/1.1 200 OK\r\n\r\nkeep"),
		RequestedAt: now, RespondedAt: now.Add(time.Millisecond),
	}); err != nil {
		t.Fatal(err)
	}
	counts, err := f.Store.Delete(ctx, f.OrgID, f.User, taskA, task.PurgeOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if counts != (task.PurgeCounts{}) {
		t.Fatalf("counts=%+v, want zero", counts)
	}
	if n := count(t, f.Pool, `SELECT count(*) FROM traffic WHERE task_id=$1`, taskA); n != 1 {
		t.Fatalf("traffic=%d, want 1 (plain soft delete keeps data)", n)
	}
}
