package llm_test

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/X9st/TianFaSRC/internal/auth"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/llm"
	"github.com/X9st/TianFaSRC/internal/store/postgres"
	"github.com/jackc/pgx/v5/pgxpool"
)

func promptFixture(t *testing.T) (context.Context, *pgxpool.Pool, llm.Store, auth.User) {
	t.Helper()
	base := os.Getenv("TIANFA_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("set TIANFA_TEST_DATABASE_URL")
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	name := "tianfa_prompt_" + strings.ReplaceAll(identity.NewID(), "-", "")[:16]
	adminCfg, err := pgxpool.ParseConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	adminCfg.ConnConfig.Database = "postgres"
	admin, err := pgxpool.NewWithConfig(ctx, adminCfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(ctx, "DROP DATABASE "+name); admin.Close() })
	cfg.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := postgres.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	user, err := (auth.Store{Pool: pool}).InitAdmin(ctx, "admin@example.invalid", "correct horse battery staple")
	if err != nil {
		t.Fatal(err)
	}
	return ctx, pool, llm.Store{Pool: pool}, user
}

func shipDefault(t *testing.T, ctx context.Context, pool *pgxpool.Pool, role, body string) {
	t.Helper()
	if _, err := pool.Exec(ctx, `INSERT INTO prompt_defaults(role,version,body,content_hash)
SELECT $1,coalesce(max(version),0)+1,$2,$3 FROM prompt_defaults WHERE role=$1`, role, body, body+"::hash"); err != nil {
		t.Fatal(err)
	}
}

// An untouched prompt follows a shipped default change automatically.
func TestPromptSyncUpgradesUntouchedPrompt(t *testing.T) {
	ctx, pool, store, user := promptFixture(t)
	before, err := store.ActivePrompt(ctx, user.OrganizationID, user.ID, "planner")
	if err != nil {
		t.Fatal(err)
	}
	shipDefault(t, ctx, pool, "planner", "新的规划契约正文")
	report, err := store.SyncPromptDefaults(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if report.Upgraded != 1 {
		t.Fatalf("report=%+v", report)
	}
	after, err := store.ActivePrompt(ctx, user.OrganizationID, user.ID, "planner")
	if err != nil {
		t.Fatal(err)
	}
	if after.Version <= before.Version || after.Body != "新的规划契约正文" {
		t.Fatalf("before=%d after=%+v", before.Version, after)
	}
}

// A customized prompt is never overwritten; the operator gets one drift event.
func TestPromptSyncFlagsCustomizedPromptWithoutOverwrite(t *testing.T) {
	ctx, pool, store, user := promptFixture(t)
	custom, err := store.UpdatePrompt(ctx, user.OrganizationID, user.ID, "planner", "我们自己改过的规划正文")
	if err != nil {
		t.Fatal(err)
	}
	shipDefault(t, ctx, pool, "planner", "上游新契约")
	// The shipped row inserted by the test is not the code constant, so the
	// boot registration adds the code body as an even newer default; point the
	// registry back at the test body to keep the scenario deterministic.
	if _, err := pool.Exec(ctx, `DELETE FROM prompt_defaults WHERE role='planner' AND body <> '上游新契约'`); err != nil {
		t.Fatal(err)
	}
	report, err := store.SyncPromptDefaults(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if report.Drifted != 1 {
		t.Fatalf("report=%+v", report)
	}
	after, err := store.ActivePrompt(ctx, user.OrganizationID, user.ID, "planner")
	if err != nil {
		t.Fatal(err)
	}
	if after.Version != custom.Version || after.Body != "我们自己改过的规划正文" {
		t.Fatalf("customized prompt overwritten: %+v", after)
	}
	var events int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM prompt_drifts WHERE organization_id=$1`, user.OrganizationID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("drift events=%d", events)
	}
	if _, err := store.SyncPromptDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM prompt_drifts WHERE organization_id=$1`, user.OrganizationID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("duplicate drift events=%d", events)
	}
}

// Applying the default is explicit, creates a new version, and reports drift=false.
func TestApplyDefaultPromptState(t *testing.T) {
	ctx, _, store, user := promptFixture(t)
	if _, err := store.UpdatePrompt(ctx, user.OrganizationID, user.ID, "worker", "定制 worker 正文"); err != nil {
		t.Fatal(err)
	}
	state, err := store.PromptState(ctx, user.OrganizationID, user.ID, "worker")
	if err != nil || !state.Drifted {
		t.Fatalf("state=%+v err=%v", state, err)
	}
	applied, err := store.ApplyDefaultPrompt(ctx, user.OrganizationID, user.ID, "worker")
	if err != nil {
		t.Fatal(err)
	}
	if applied.Version <= state.Version {
		t.Fatalf("applied=%+v state=%d", applied, state.Version)
	}
	after, err := store.PromptState(ctx, user.OrganizationID, user.ID, "worker")
	if err != nil || after.Drifted {
		t.Fatalf("after=%+v err=%v", after, err)
	}
}
