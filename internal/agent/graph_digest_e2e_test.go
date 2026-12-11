package agent_test

import (
	"context"
	"fmt"
	"os"
	"testing"

	"github.com/X9st/TianFaSRC/internal/agent"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5/pgxpool"
)

func TestDigestGraphE2E(t *testing.T) {
	if os.Getenv("TIANFA_BROWSER_MCP_E2E") == "" {
		t.Skip("set TIANFA_BROWSER_MCP_E2E=1 (needs the app database)")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("TIANFA_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var orgID, actorID string
	if err := pool.QueryRow(ctx, `SELECT organization_id,id FROM users WHERE role='admin' LIMIT 1`).Scan(&orgID, &actorID); err != nil {
		t.Fatal(err)
	}
	taskID := identity.NewID()
	if _, err := pool.Exec(ctx, `INSERT INTO tasks(id,organization_id,title,status,policy_mode,worker_limit,scope_version,created_by) VALUES($1,$2,'digest-e2e','draft','autonomous',3,1,$3)`, taskID, orgID, actorID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		polarity := "observed"
		if i%10 == 0 {
			polarity = "negative"
		}
		if _, err := pool.Exec(ctx, `INSERT INTO exploration_nodes(id,task_id,kind,state,summary,detail,confidence,polarity) VALUES($1,$2,'fact','confirmed',$3,$4,0.6,$5)`, identity.NewID(), taskID, fmt.Sprintf("fact %03d", i), "detail", polarity); err != nil {
			t.Fatal(err)
		}
	}
	engine := agent.Engine{Pool: pool}
	graph, err := (task.Store{Pool: pool}).Graph(ctx, orgID, taskID)
	if err != nil {
		t.Fatal(err)
	}
	slim := engine.DigestGraphForTest(ctx, orgID, taskID, graph)
	if len(slim.Nodes) != 16 {
		t.Fatalf("nodes=%d, want 16", len(slim.Nodes))
	}
	var digests, covers int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM exploration_nodes WHERE task_id=$1 AND kind='digest'`, taskID).Scan(&digests); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM exploration_edges WHERE task_id=$1 AND kind='covers'`, taskID).Scan(&covers); err != nil {
		t.Fatal(err)
	}
	if digests != 1 || covers != 85 {
		t.Fatalf("digests=%d covers=%d", digests, covers)
	}
	// A second planning pass must not add another digest nor show covered facts.
	graph, err = (task.Store{Pool: pool}).Graph(ctx, orgID, taskID)
	if err != nil {
		t.Fatal(err)
	}
	again := engine.DigestGraphForTest(ctx, orgID, taskID, graph)
	if len(again.Nodes) != 16 {
		t.Fatalf("second pass nodes=%d", len(again.Nodes))
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM exploration_nodes WHERE task_id=$1 AND kind='digest'`, taskID).Scan(&digests); err != nil {
		t.Fatal(err)
	}
	if digests != 1 {
		t.Fatalf("duplicate digests: %d", digests)
	}
}
