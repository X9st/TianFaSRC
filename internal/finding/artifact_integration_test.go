package finding_test

import (
	"context"
	"encoding/base64"
	"os"
	"strings"
	"testing"

	"github.com/X9st/TianFaSRC/internal/auth"
	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/finding"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/store/postgres"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Non-HTTP evidence: bytes are hashed on write, re-hashed on read, immutable
// once stored, and invisible to another organization.
func TestArtifactBindingIntegrity(t *testing.T) {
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
	name := "tianfa_artifact_" + strings.ReplaceAll(identity.NewID(), "-", "")[16:]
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
	create := task.CreateInput{Title: "artifact", Goals: []task.GoalInput{{Text: "audit", Priority: 5}}}
	create.Scope.Entries = []task.ScopeEntryInput{{Effect: "allow", Kind: "domain", Value: "example.test"}}
	created, err := (task.Store{Pool: pool}).Create(ctx, user.OrganizationID, user.ID, create)
	if err != nil {
		t.Fatal(err)
	}
	asset, err := (task.Store{Pool: pool}).UpsertAsset(ctx, user.OrganizationID, user.ID, task.AssetInput{Kind: "root_domain", Value: "example.test", SourceTaskID: &created.Task.ID})
	if err != nil {
		t.Fatal(err)
	}
	item, err := (finding.Store{Pool: pool, Blobs: blob.Store{Root: t.TempDir()}}).Create(ctx, user.OrganizationID, user.ID, finding.Input{TaskID: created.Task.ID, Title: "cmd", VulnerabilityType: "misconfiguration", Location: "server", Severity: "medium", AssetIDs: []string{asset.ID}})
	if err != nil {
		t.Fatal(err)
	}
	store := finding.Store{Pool: pool, Blobs: blob.Store{Root: t.TempDir()}}
	content := []byte("uid=0(root) gid=0(root)\n")
	artifact, err := store.BindArtifact(ctx, user.OrganizationID, user.ID, item.ID, finding.ArtifactInput{Kind: "command_output", MediaType: "text/plain", ContentBase64: base64.StdEncoding.EncodeToString(content), Role: "proof", Note: "id"})
	if err != nil {
		t.Fatal(err)
	}
	if artifact.SizeBytes != int64(len(content)) || artifact.SHA256 == "" || artifact.Role != "proof" {
		t.Fatalf("artifact: %+v", artifact)
	}
	read, meta, err := store.ReadArtifact(ctx, user.OrganizationID, artifact.ID)
	if err != nil || string(read) != string(content) || meta.SHA256 != artifact.SHA256 {
		t.Fatalf("read: %q %+v %v", read, meta, err)
	}
	if _, _, err := store.ReadArtifact(ctx, identity.NewID(), artifact.ID); err == nil {
		t.Fatal("cross-organization artifact read succeeded")
	}
	if _, err := pool.Exec(ctx, `UPDATE evidence_artifacts SET media_type='text/html' WHERE id=$1`, artifact.ID); err == nil {
		t.Fatal("artifact mutation succeeded")
	}
	updated, err := store.Get(ctx, user.OrganizationID, item.ID)
	if err != nil || updated.EvidenceVersion != item.EvidenceVersion+1 {
		t.Fatalf("evidence version: %+v %v", updated, err)
	}
	listed, err := store.Artifacts(ctx, user.OrganizationID, item.ID)
	if err != nil || len(listed) != 1 || listed[0].BindingID != artifact.BindingID {
		t.Fatalf("list: %+v %v", listed, err)
	}
	if _, err := store.BindArtifact(ctx, user.OrganizationID, user.ID, item.ID, finding.ArtifactInput{}); err == nil {
		t.Fatal("empty artifact input accepted")
	}
}
