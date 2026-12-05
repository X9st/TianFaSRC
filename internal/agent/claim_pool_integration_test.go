package agent_test

import (
	"context"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/X9st/TianFaSRC/internal/agent"
	"github.com/X9st/TianFaSRC/internal/auth"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/llm"
	"github.com/X9st/TianFaSRC/internal/store/postgres"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ClaimWorker must not need a second pool connection while holding its claim
// transaction. With a two-connection pool and eight claimers, the old code
// deadlocked: every connection was inside a claim waiting for another one to
// resolve the prompt.
func TestClaimWorkerDoesNotStarveSmallPool(t *testing.T) {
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
	name := "tianfa_claim_" + strings.ReplaceAll(identity.NewID(), "-", "")[16:]
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), "DROP DATABASE "+name) })
	poolConfig, err := pgxpool.ParseConfig(base)
	if err != nil {
		t.Fatal(err)
	}
	poolConfig.ConnConfig.Database = name
	poolConfig.MaxConns = 2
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
	create := task.CreateInput{Title: "claim", Goals: []task.GoalInput{{Text: "audit", Priority: 5}}}
	create.Scope.Entries = []task.ScopeEntryInput{{Effect: "allow", Kind: "domain", Value: "example.invalid"}}
	created, err := (task.Store{Pool: pool}).Create(ctx, user.OrganizationID, user.ID, create)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE tasks SET status='running' WHERE id=$1`, created.Task.ID); err != nil {
		t.Fatal(err)
	}
	goalID := identity.NewID()
	if _, err := pool.Exec(ctx, `INSERT INTO task_goals(id,task_id,text,priority) VALUES($1,$2,'claim goal',5)`, goalID, created.Task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO exploration_nodes(id,task_id,kind,state,summary) SELECT gen_random_uuid(),$1,'intent','open','claim intent' FROM generate_series(1,8)`, created.Task.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO task_intents(id,task_id,goal_id,objective,success_criteria,dedup_key,budget_model_rounds,budget_tool_calls,budget_tokens,budget_seconds) SELECT n.id,$1,$2,'objective','success','claim-'||n.id,4,8,20000,300 FROM exploration_nodes n WHERE n.task_id=$1 AND n.kind='intent'`, created.Task.ID, goalID); err != nil {
		t.Fatal(err)
	}
	scheduler := agent.Scheduler{Engine: agent.Engine{Pool: pool, Profiles: llm.Store{Pool: pool}}, OwnerID: user.ID}
	var claimed int
	var mu sync.Mutex
	var wg sync.WaitGroup
	deadline, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				claim, ok, err := scheduler.ClaimWorker(deadline)
				if err != nil {
					t.Errorf("claim: %v", err)
					return
				}
				if !ok {
					return
				}
				mu.Lock()
				claimed++
				mu.Unlock()
				if _, err := pool.Exec(ctx, `DELETE FROM worker_leases WHERE run_id=$1`, claim.RunID); err != nil {
					t.Errorf("release: %v", err)
					return
				}
			}
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("claimers deadlocked with a two-connection pool")
	}
	if claimed == 0 {
		t.Fatal("no intents were claimed")
	}
}
