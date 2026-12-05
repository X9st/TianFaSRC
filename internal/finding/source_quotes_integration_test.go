package finding_test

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
	"github.com/X9st/TianFaSRC/internal/finding"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/report"
	"github.com/X9st/TianFaSRC/internal/source"
	"github.com/X9st/TianFaSRC/internal/store/postgres"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func sourceArchive(t *testing.T, path, content string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	w := zip.NewWriter(&buffer)
	f, err := w.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

func TestSourceQuoteBindingAndReportIntegrity(t *testing.T) {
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
	name := "tianfa_quote_" + strings.ReplaceAll(identity.NewID(), "-", "")[16:]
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
	tasks := task.Store{Pool: pool}
	create := task.CreateInput{Title: "source quote", Goals: []task.GoalInput{{Text: "audit", Priority: 5}}}
	create.Scope.Entries = []task.ScopeEntryInput{{Effect: "allow", Kind: "domain", Value: "example.test"}}
	one, err := tasks.Create(ctx, user.OrganizationID, user.ID, create)
	if err != nil {
		t.Fatal(err)
	}
	two, err := tasks.Create(ctx, user.OrganizationID, user.ID, create)
	if err != nil {
		t.Fatal(err)
	}
	asset, err := tasks.UpsertAsset(ctx, user.OrganizationID, user.ID, task.AssetInput{Kind: "root_domain", Value: "example.test", SourceTaskID: &one.Task.ID})
	if err != nil {
		t.Fatal(err)
	}
	findings := finding.Store{Pool: pool}
	f, err := findings.Create(ctx, user.OrganizationID, user.ID, finding.Input{TaskID: one.Task.ID, Title: "Example", VulnerabilityType: "authorization", Location: "/items", Severity: "high", AssetIDs: []string{asset.ID}})
	if err != nil {
		t.Fatal(err)
	}
	sources := source.Store{Pool: pool}
	body := "package demo\nfunc Read(id string) string {\n return lookup(id)\n}\n"
	snapshot, err := sources.InstallZIP(ctx, user.OrganizationID, one.Task.ID, user.ID, "reviewed revision", sourceArchive(t, "src/read.go", body))
	if err != nil {
		t.Fatal(err)
	}
	otherSnapshot, err := sources.InstallZIP(ctx, user.OrganizationID, two.Task.ID, user.ID, "other task", sourceArchive(t, "src/read.go", body))
	if err != nil {
		t.Fatal(err)
	}
	input := finding.SourceQuoteInput{SnapshotID: snapshot.ID, Path: "src/read.go", StartLine: 2, EndLine: 3, Note: "entrypoint"}
	if _, err := findings.BindSourceQuote(ctx, user.OrganizationID, user.ID, f.ID, finding.SourceQuoteInput{SnapshotID: otherSnapshot.ID, Path: input.Path, StartLine: 2, EndLine: 3}); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("cross task quote: %v", err)
	}
	if _, err := findings.BindSourceQuote(ctx, user.OrganizationID, user.ID, f.ID, finding.SourceQuoteInput{SnapshotID: snapshot.ID, Path: "../read.go", StartLine: 2, EndLine: 3}); !errors.Is(err, task.ErrInvalid) {
		t.Fatalf("unsafe path: %v", err)
	}
	if _, err := findings.BindSourceQuote(ctx, user.OrganizationID, user.ID, f.ID, finding.SourceQuoteInput{SnapshotID: "invalid", Path: input.Path, StartLine: 2, EndLine: 3}); !errors.Is(err, task.ErrInvalid) {
		t.Fatalf("invalid snapshot ID: %v", err)
	}
	if _, err := findings.BindSourceQuote(ctx, user.OrganizationID, user.ID, f.ID, finding.SourceQuoteInput{SnapshotID: snapshot.ID, Path: input.Path, StartLine: 2, EndLine: 20}); !errors.Is(err, task.ErrInvalid) {
		t.Fatalf("line bound: %v", err)
	}
	quote, err := findings.BindSourceQuote(ctx, user.OrganizationID, user.ID, f.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	if quote.Excerpt != "func Read(id string) string {\n return lookup(id)" || len(quote.FileSHA256) != 64 || len(quote.ExcerptSHA256) != 64 {
		t.Fatalf("quote: %+v", quote)
	}
	duplicate, err := findings.BindSourceQuote(ctx, user.OrganizationID, user.ID, f.ID, input)
	if err != nil || duplicate.ID != quote.ID {
		t.Fatalf("duplicate: %+v %v", duplicate, err)
	}
	updated, err := findings.Get(ctx, user.OrganizationID, f.ID)
	if err != nil || updated.EvidenceVersion != f.EvidenceVersion+1 {
		t.Fatalf("evidence version: %+v %v", updated, err)
	}
	listed, err := findings.SourceQuotes(ctx, user.OrganizationID, f.ID)
	if err != nil || len(listed) != 1 || listed[0].ID != quote.ID {
		t.Fatalf("list: %+v %v", listed, err)
	}
	if _, err := findings.SourceQuotes(ctx, user.OrganizationID, identity.NewID()); !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("other finding: %v", err)
	}
	reports := report.Store{Pool: pool}
	data, _, err := reports.Export(ctx, user.OrganizationID, one.Task.ID, "json")
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Findings []struct {
			SourceQuotes []finding.SourceQuote `json:"source_quotes"`
		} `json:"findings"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Findings) != 1 || len(doc.Findings[0].SourceQuotes) != 1 || doc.Findings[0].SourceQuotes[0].ID != quote.ID {
		t.Fatalf("report source quote: %s", data)
	}
	md, _, err := reports.Export(ctx, user.OrganizationID, one.Task.ID, "markdown")
	if err != nil || !bytes.Contains(md, []byte("src/read.go:2-3")) || !bytes.Contains(md, []byte(quote.ExcerptSHA256)) {
		t.Fatalf("markdown: %s %v", md, err)
	}
	archive, _, err := reports.Export(ctx, user.OrganizationID, one.Task.ID, "md-zip")
	if err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, file := range zr.File {
		if file.Name == "source-quotes/"+quote.ID+".txt" {
			found = true
			reader, err := file.Open()
			if err != nil {
				t.Fatal(err)
			}
			var excerpt bytes.Buffer
			if _, err := excerpt.ReadFrom(reader); err != nil {
				t.Fatal(err)
			}
			_ = reader.Close()
			if excerpt.String() != quote.Excerpt {
				t.Fatalf("zip quote: %q", excerpt.String())
			}
		}
	}
	if !found {
		t.Fatal("zip missing source quote")
	}
	if _, err := pool.Exec(ctx, `UPDATE source_files SET content=$3 WHERE snapshot_id=$1 AND path=$2`, snapshot.ID, input.Path, []byte("tampered")); err != nil {
		t.Fatal(err)
	}
	if _, err := findings.SourceQuotes(ctx, user.OrganizationID, f.ID); err == nil {
		t.Fatal("tampered source quote accepted")
	}
	if _, _, err := reports.Export(ctx, user.OrganizationID, one.Task.ID, "json"); err == nil {
		t.Fatal("tampered report exported")
	}
}
