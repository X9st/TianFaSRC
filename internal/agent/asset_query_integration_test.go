package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/X9st/TianFaSRC/internal/task"
)

// assetRows seeds three assets with different enrichment so the filter language
// is exercised against the real jsonb layout, not a mock.
func assetRows(t *testing.T, s Scheduler, orgID, taskID string) {
	t.Helper()
	ctx := context.Background()
	rows := []struct {
		id, kind, value string
		attrs           string
	}{
		{"66666666-6666-6666-6666-666666666661", "endpoint", "https://c01.bench.lab/gateway/parcels/search",
			`{"enrichment":{"tech":["nginx","php"],"server":"nginx/1.24","http_status":200,"title":"包裹查询"}}`},
		{"66666666-6666-6666-6666-666666666662", "endpoint", "https://c01.bench.lab/admin",
			`{"enrichment":{"tech":["nginx"],"server":"nginx/1.24","http_status":403,"title":"后台登录"}}`},
		{"66666666-6666-6666-6666-666666666663", "subdomain", "c02.bench.lab", `{}`},
	}
	for _, row := range rows {
		if _, err := s.Engine.Pool.Exec(ctx, `INSERT INTO assets(id,organization_id,kind,canonical_key,display_value,raw_value,source_task_id,attributes_json)
VALUES($1,$2,$3,$4,$4,$4,$5,$6::jsonb)`, row.id, orgID, row.kind, row.value, taskID, row.attrs); err != nil {
			t.Fatal(err)
		}
	}
}

func runAssetQuery(t *testing.T, s Scheduler, orgID, taskID, filter string) []map[string]any {
	t.Helper()
	tools := plannerTools{Pool: s.Engine.Pool, OrgID: orgID, TaskID: taskID}
	input, _ := json.Marshal(map[string]any{"query": filter, "limit": 20})
	out, err := tools.Call(context.Background(), "asset.query", input)
	if err != nil {
		t.Fatalf("query %q: %v", filter, err)
	}
	items := []map[string]any{}
	if err := json.Unmarshal([]byte(out), &items); err != nil {
		t.Fatalf("decode %q: %v (%s)", filter, err, out)
	}
	return items
}

func TestAssetQueryFiltersByTechnologyAndKind(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	assetRows(t, s, orgID, taskID)

	if got := runAssetQuery(t, s, orgID, taskID, "kind=endpoint AND tech~nginx"); len(got) != 2 {
		t.Fatalf("kind+tech returned %d want 2: %v", len(got), got)
	}
	if got := runAssetQuery(t, s, orgID, taskID, "title~登录"); len(got) != 1 {
		t.Fatalf("title returned %d want 1: %v", len(got), got)
	}
	if got := runAssetQuery(t, s, orgID, taskID, "status>=400"); len(got) != 1 {
		t.Fatalf("status returned %d want 1: %v", len(got), got)
	}
	if got := runAssetQuery(t, s, orgID, taskID, "(kind=endpoint OR kind=subdomain) AND value~bench"); len(got) != 3 {
		t.Fatalf("parenthesised query returned %d want 3: %v", len(got), got)
	}
	if got := runAssetQuery(t, s, orgID, taskID, "kind=endpoint AND value~admin"); len(got) != 1 {
		t.Fatalf("value filter returned %d want 1", len(got))
	}
}

// The enrichment fields must survive the round trip: a planner that cannot see
// the technology cannot pick the next target.
func TestAssetQueryReturnsEnrichment(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	assetRows(t, s, orgID, taskID)

	items := runAssetQuery(t, s, orgID, taskID, "value~admin")
	if len(items) != 1 {
		t.Fatalf("got %d items", len(items))
	}
	item := items[0]
	if item["server"] != "nginx/1.24" {
		t.Fatalf("server=%v", item["server"])
	}
	if item["title"] != "后台登录" {
		t.Fatalf("title=%v", item["title"])
	}
	tech, ok := item["tech"].([]any)
	if !ok || len(tech) != 1 || tech[0] != "nginx" {
		t.Fatalf("tech=%v", item["tech"])
	}
}

// A broken filter must come back as a message the model can act on, not a 500.
func TestAssetQueryReportsParseErrors(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	tools := plannerTools{Pool: s.Engine.Pool, OrgID: orgID, TaskID: taskID}
	input, _ := json.Marshal(map[string]any{"query": "hostname=x"})
	_, err := tools.Call(context.Background(), "asset.query", input)
	if err == nil {
		t.Fatal("expected a parse error")
	}
	if !strings.Contains(err.Error(), "unknown field") {
		t.Fatalf("error should name the problem: %v", err)
	}
}

// Assets from another task must never leak into the result.
func TestAssetQueryIsScopedToTheTask(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	assetRows(t, s, orgID, taskID)

	ctx := context.Background()
	var actorID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT created_by FROM tasks WHERE id=$1`, taskID).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	other := "99999999-9999-9999-9999-999999999999"
	if _, err := s.Engine.Pool.Exec(ctx, `INSERT INTO tasks(id,organization_id,title,created_by) VALUES($1,$2,'另一个任务',$3)`, other, orgID, actorID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Engine.Pool.Exec(ctx, `INSERT INTO assets(id,organization_id,kind,canonical_key,display_value,raw_value,source_task_id)
VALUES('88888888-8888-8888-8888-888888888888',$1,'endpoint','https://leak.bench.lab/','https://leak.bench.lab/','https://leak.bench.lab/',$2)`, orgID, other); err != nil {
		t.Fatal(err)
	}
	items := runAssetQuery(t, s, orgID, taskID, "value~leak")
	if len(items) != 0 {
		t.Fatalf("cross-task asset leaked: %v", items)
	}
}

// The port is written by asset.upsert from the canonical key, so it is queryable
// even for an asset the enricher never touched.
func TestAssetUpsertStoresPortAndQueryFiltersIt(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	ctx := context.Background()
	var actorID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT created_by FROM tasks WHERE id=$1`, taskID).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	store := task.Store{Pool: s.Engine.Pool}
	created, err := store.UpsertAsset(ctx, orgID, actorID, task.AssetInput{
		Kind: "endpoint", Value: "http://c09.bench.lab:8080/admin", SourceTaskID: &taskID,
	})
	if err != nil {
		t.Fatal(err)
	}
	var attrs map[string]any
	if err := json.Unmarshal(created.Attributes, &attrs); err != nil {
		t.Fatal(err)
	}
	if port, ok := attrs["port"].(float64); !ok || int(port) != 8080 {
		t.Fatalf("attributes=%s", created.Attributes)
	}
	items := runAssetQuery(t, s, orgID, taskID, "port=8080")
	if len(items) != 1 {
		t.Fatalf("port filter returned %d want 1: %v", len(items), items)
	}
	if got := runAssetQuery(t, s, orgID, taskID, "port>=8000"); len(got) != 1 {
		t.Fatalf("port>= returned %d want 1", len(got))
	}
	if got := runAssetQuery(t, s, orgID, taskID, "port=443"); len(got) != 0 {
		t.Fatalf("port=443 returned %d want 0", len(got))
	}
}
