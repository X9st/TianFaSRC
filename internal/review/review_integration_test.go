package review

import (
	"context"
	"errors"
	"fmt"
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

type reviewSetup struct {
	Store        Store
	Traffic      traffic.Store
	OrgID        string
	TaskID       string
	RunID        string
	FindingID    string
	ReviewID     string
	ReviewIntent string
}

// reviewSetup builds a real database with one draft finding and an open
// review, so Submit is exercised against actual rows instead of mocks.
func newReviewSetup(t *testing.T) reviewSetup {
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
	dbName := "tianfa_review_" + strings.ReplaceAll(identity.NewID(), "-", "")[16:]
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
	user, err := (auth.Store{Pool: pool}).InitAdmin(ctx, "review@example.invalid", "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	item, err := (task.Store{Pool: pool}).Create(ctx, user.OrganizationID, user.ID, task.CreateInput{
		Title: "复核验收", Description: "授权测试",
		Goals: []task.GoalInput{{Text: "验证越权", Priority: 5}},
		Scope: struct {
			Entries []task.ScopeEntryInput `json:"entries"`
		}{Entries: []task.ScopeEntryInput{{Effect: "allow", Kind: "domain", Value: "example.invalid"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `UPDATE tasks SET status='running' WHERE id=$1`, item.Task.ID); err != nil {
		t.Fatal(err)
	}

	// One worker run is enough: every probe below is attributed to it.
	runID := identity.NewID()
	intentID := identity.NewID()
	if _, err = pool.Exec(ctx, `INSERT INTO exploration_nodes(id,task_id,kind,state,summary) VALUES($1,$2,'intent','open','验证订单越权')`, intentID, item.Task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO task_intents(id,task_id,goal_id,objective,success_criteria,dedup_key) VALUES($1,$2,$3,'验证订单越权','取得跨身份差异','worker')`, intentID, item.Task.ID, item.Goals[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err = pool.Exec(ctx, `INSERT INTO agent_runs(id,organization_id,task_id,intent_id,role,status,prompt_version,prompt_hash,session_key)
VALUES($1,$2,$3,$4,'worker','running',1,'hash',$5)`, runID, user.OrganizationID, item.Task.ID, intentID, "session-"+runID); err != nil {
		t.Fatal(err)
	}

	nodeID := identity.NewID()
	if _, err = pool.Exec(ctx, `INSERT INTO exploration_nodes(id,task_id,kind,state,summary) VALUES($1,$2,'finding','draft','订单详情越权')`, nodeID, item.Task.ID); err != nil {
		t.Fatal(err)
	}
	findingID := identity.NewID()
	if _, err = pool.Exec(ctx, `INSERT INTO findings(id,organization_id,task_id,node_id,fingerprint,title,vulnerability_type,location,severity)
VALUES($1,$2,$3,$4,$5,'订单详情越权','idor','GET /orders/1','high')`,
		findingID, user.OrganizationID, item.Task.ID, nodeID, "fp-"+findingID); err != nil {
		t.Fatal(err)
	}
	store := Store{Pool: pool}
	created, err := store.CreateForFinding(ctx, user.OrganizationID, findingID)
	if err != nil {
		t.Fatal(err)
	}
	return reviewSetup{
		Store: store, Traffic: traffic.Store{Pool: pool, Blobs: blob.Store{Root: t.TempDir()}},
		OrgID: user.OrganizationID, TaskID: item.Task.ID, RunID: runID,
		FindingID: findingID, ReviewID: created.ID, ReviewIntent: created.ReviewIntentID,
	}
}

// probe records one tool call plus the traffic it produced, the way the
// dispatcher and the recording proxy would.
func (f reviewSetup) probe(t *testing.T, path, authProfile, body string) string {
	t.Helper()
	ctx := context.Background()
	toolCallID := identity.NewID()
	if _, err := f.Store.Pool.Exec(ctx, `INSERT INTO tool_calls(id,organization_id,task_id,intent_id,run_id,agent_key,name,input,idempotency_key,scope_version,status)
VALUES($1,$2,$3,$4,$5,'worker','http.exchange',$6,$7,1,'succeeded')`,
		toolCallID, f.OrgID, f.TaskID, f.ReviewIntent, f.RunID,
		fmt.Sprintf(`{"url":"https://example.invalid%s","auth_profile_id":"%s"}`, path, authProfile),
		"call-"+toolCallID); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := f.Traffic.Record(ctx, traffic.RecordInput{
		OrganizationID: f.OrgID, TaskID: f.TaskID, RunID: f.RunID, IntentID: f.ReviewIntent,
		ToolCallID: toolCallID, Method: "GET", URL: "https://example.invalid" + path,
		RemoteIP: "203.0.113.10", StatusCode: 200,
		RequestHeaders:  map[string][]string{"Accept": {"*/*"}},
		ResponseHeaders: map[string][]string{"Content-Type": {"application/json"}},
		RequestRaw:      []byte("GET " + path + " HTTP/1.1\r\nHost: example.invalid\r\n\r\n"),
		ResponseRaw:     []byte("HTTP/1.1 200 OK\r\n\r\n" + body),
		RequestedAt:     now, RespondedAt: now.Add(120 * time.Millisecond),
	}); err != nil {
		t.Fatal(err)
	}
	return toolCallID
}

// fact records a confirmed fact produced by the reviewing intent. The tool call
// is passed in so a test can deliberately cite the same request twice.
func (f reviewSetup) fact(t *testing.T, toolCallID, summary string) string {
	t.Helper()
	factID := identity.NewID()
	if _, err := f.Store.Pool.Exec(context.Background(), `INSERT INTO exploration_nodes(id,task_id,kind,state,summary,detail,source_intent_id,run_id,tool_call_id)
VALUES($1,$2,'fact','confirmed',$3,'复核证据',$4,$5,$6)`,
		factID, f.TaskID, summary, f.ReviewIntent, f.RunID, toolCallID); err != nil {
		t.Fatal(err)
	}
	return factID
}

func (f reviewSetup) submit(t *testing.T, verdict, baseline, proof, control string) error {
	t.Helper()
	_, err := f.Store.Submit(context.Background(), f.OrgID, f.TaskID, f.ReviewIntent, f.FindingID, verdict, baseline, proof, control, "测试")
	return err
}

func (f reviewSetup) findingStatus(t *testing.T) string {
	t.Helper()
	var status string
	if err := f.Store.Pool.QueryRow(context.Background(), `SELECT status FROM findings WHERE id=$1`, f.FindingID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	return status
}

func TestSubmitRejectsThreeFactsFromOneRequest(t *testing.T) {
	f := newReviewSetup(t)
	call := f.probe(t, "/orders/1", "alice", `{"order_id":1,"owner":"alice"}`)
	first := f.fact(t, call, "基线：alice 读取自己的订单")
	second := f.fact(t, call, "证明：从 bob 会话读到同一订单")
	third := f.fact(t, call, "负对照：不存在的订单返回 404")

	err := f.submit(t, "verified", first, second, third)
	if !errors.Is(err, task.ErrInvalid) {
		t.Fatalf("submit=%v, want ErrInvalid", err)
	}
	if status := f.findingStatus(t); status != "draft" {
		t.Fatalf("finding status=%q, want draft", status)
	}
	var verdict *string
	if err := f.Store.Pool.QueryRow(context.Background(), `SELECT verdict FROM finding_reviews WHERE id=$1`, f.ReviewID).Scan(&verdict); err != nil {
		t.Fatal(err)
	}
	if verdict != nil {
		t.Fatalf("rejected review must not record a verdict, got %q", *verdict)
	}
}

func TestSubmitAcceptsThreeProbesOnOneEndpoint(t *testing.T) {
	f := newReviewSetup(t)
	baselineCall := f.probe(t, "/orders/1", "alice", `{"order_id":1,"owner":"alice"}`)
	proofCall := f.probe(t, "/orders/2", "bob", `{"order_id":2,"owner":"alice"}`)
	controlCall := f.probe(t, "/orders/999", "bob", `{"error":"not found"}`)
	baseline := f.fact(t, baselineCall, "基线：alice 读取订单 1")
	proof := f.fact(t, proofCall, "证明：bob 读取 alice 的订单 2")
	control := f.fact(t, controlCall, "负对照：订单 999 不存在")

	if err := f.submit(t, "verified", baseline, proof, control); err != nil {
		t.Fatalf("three real probes on /orders/{id} should verify: %v", err)
	}
	if status := f.findingStatus(t); status != "draft" {
		t.Fatalf("machine-verified finding must remain draft until human confirm, got %q", status)
	}
	var reviewState string
	if err := f.Store.Pool.QueryRow(context.Background(), `SELECT review_state FROM findings WHERE id=$1`, f.FindingID).Scan(&reviewState); err != nil {
		t.Fatal(err)
	}
	if reviewState != "verified" {
		t.Fatalf("finding review_state=%q, want verified", reviewState)
	}
}

func TestSubmitRejectsProbesOnDifferentEndpoints(t *testing.T) {
	f := newReviewSetup(t)
	baseline := f.fact(t, f.probe(t, "/orders/1", "alice", `{"a":1}`), "基线：订单详情")
	proof := f.fact(t, f.probe(t, "/users/2", "bob", `{"a":2}`), "证明：用户详情")
	control := f.fact(t, f.probe(t, "/admin/3", "bob", `{"a":3}`), "负对照：管理页面")

	if err := f.submit(t, "verified", baseline, proof, control); !errors.Is(err, task.ErrInvalid) {
		t.Fatalf("submit=%v, want ErrInvalid", err)
	}
}

func TestSubmitRejectsFactWithoutTraffic(t *testing.T) {
	f := newReviewSetup(t)
	baseline := f.fact(t, f.probe(t, "/orders/1", "alice", `{"a":1}`), "基线：订单 1")
	proof := f.fact(t, f.probe(t, "/orders/2", "bob", `{"a":2}`), "证明：订单 2")
	// A tool call with no recorded request: the proxy never saw it.
	orphan := identity.NewID()
	if _, err := f.Store.Pool.Exec(context.Background(), `INSERT INTO tool_calls(id,organization_id,task_id,intent_id,run_id,agent_key,name,input,idempotency_key,scope_version,status)
VALUES($1,$2,$3,$4,$5,'worker','workspace.list','{}',$6,1,'succeeded')`,
		orphan, f.OrgID, f.TaskID, f.ReviewIntent, f.RunID, "call-"+orphan); err != nil {
		t.Fatal(err)
	}
	control := f.fact(t, orphan, "负对照：目录列表显示没有这个订单")

	if err := f.submit(t, "verified", baseline, proof, control); !errors.Is(err, task.ErrInvalid) {
		t.Fatalf("submit=%v, want ErrInvalid", err)
	}
}

func TestSubmitRejectsSingleIdentityForAccessControl(t *testing.T) {
	f := newReviewSetup(t)
	baseline := f.fact(t, f.probe(t, "/orders/1", "alice", `{"a":1}`), "基线：alice 订单 1")
	proof := f.fact(t, f.probe(t, "/orders/2", "alice", `{"a":2}`), "证明：alice 订单 2")
	control := f.fact(t, f.probe(t, "/orders/3", "alice", `{"a":3}`), "负对照：订单 3")

	err := f.submit(t, "verified", baseline, proof, control)
	if !errors.Is(err, task.ErrInvalid) {
		t.Fatalf("submit=%v, want ErrInvalid for one identity", err)
	}
	if !strings.Contains(err.Error(), "认证身份") {
		t.Fatalf("error should name the missing identity, got %v", err)
	}
}
