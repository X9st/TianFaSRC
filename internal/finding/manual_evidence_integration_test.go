package finding_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/X9st/TianFaSRC/internal/auth"
	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/finding"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/store/postgres"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5/pgxpool"
)

// A finding born from operator review has no recorded traffic. Pasting the
// request/response pair must produce a real snapshot, satisfy the proof rule,
// and let the finding be confirmed like a worker-reported one.
func TestManualEvidenceUnblocksConfirmation(t *testing.T) {
	base := os.Getenv("TIANFA_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("set TIANFA_TEST_DATABASE_URL")
	}
	ctx := context.Background()
	config, err := pgxpool.ParseConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	name := "tianfa_manual_" + strings.ReplaceAll(identity.NewID(), "-", "")[:16]
	adminConfig, err := pgxpool.ParseConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	adminConfig.ConnConfig.Database = "postgres"
	admin, err := pgxpool.NewWithConfig(ctx, adminConfig)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	defer admin.Close()
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP DATABASE "+name) })
	config.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, config)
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
	create := task.CreateInput{Title: "manual", Goals: []task.GoalInput{{Text: "audit", Priority: 5}}}
	create.Scope.Entries = []task.ScopeEntryInput{{Effect: "allow", Kind: "domain", Value: "example.test"}}
	created, err := (task.Store{Pool: pool}).Create(ctx, user.OrganizationID, user.ID, create)
	if err != nil {
		t.Fatal(err)
	}
	asset, err := (task.Store{Pool: pool}).UpsertAsset(ctx, user.OrganizationID, user.ID, task.AssetInput{Kind: "root_domain", Value: "example.test", SourceTaskID: &created.Task.ID})
	if err != nil {
		t.Fatal(err)
	}
	store := finding.Store{Pool: pool, Blobs: blob.Store{Root: t.TempDir()}}
	item, err := store.Create(ctx, user.OrganizationID, user.ID, finding.Input{TaskID: created.Task.ID, Title: "xss", VulnerabilityType: "xss", Location: "page param", Severity: "medium", AssetIDs: []string{asset.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Confirm(ctx, user.OrganizationID, user.ID, item.ID, item.Version); err == nil {
		t.Fatal("confirm without proof was accepted")
	}
	proof, err := store.BindManual(ctx, user.OrganizationID, user.ID, item.ID, "proof", "反射回显", finding.ManualEvidence{
		Method:   "GET",
		URL:      "https://example.test/page?q=1%27%2Balert(1)%2B%27",
		Status:   200,
		Request:  "GET /page?q=1'+alert(1)+' HTTP/1.1",
		Response: "HTTP/1.1 200 OK\n\n<script>var q='1'+alert(1)+''</script>",
	})
	if err != nil {
		t.Fatal(err)
	}
	if proof.Role != "proof" || proof.ResponseSHA256 == nil || proof.SnapshotID == "" || proof.SourceTrafficID != nil {
		t.Fatalf("manual evidence: %+v", proof)
	}
	confirmed, err := store.Confirm(ctx, user.OrganizationID, user.ID, item.ID, item.Version+1)
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.Status != "confirmed" {
		t.Fatalf("status=%s", confirmed.Status)
	}
	if _, err := store.BindManual(ctx, user.OrganizationID, user.ID, item.ID, "proof", "", finding.ManualEvidence{URL: "https://example.test/x"}); err == nil {
		t.Fatal("empty response accepted")
	}
	if _, err := store.BindManual(ctx, user.OrganizationID, user.ID, item.ID, "nope", "", finding.ManualEvidence{URL: "https://example.test/x", Response: "x"}); err == nil {
		t.Fatal("invalid role accepted")
	}
}
