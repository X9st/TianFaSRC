// Command scalecheck produces reproducible capacity numbers for the Phase 8
// scale gate. It deliberately measures two different things:
//
//   - api: read latency and throughput against a running server, at several
//     concurrency levels, with percentiles rather than averages;
//   - claim: scheduler claim throughput against a throwaway database, including
//     the run, budget and lease rows a claim writes.
//
// It is not a synthetic benchmark of Postgres: both modes go through the
// product's own query paths.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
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

type result struct {
	Mode        string         `json:"mode"`
	Path        string         `json:"path,omitempty"`
	Concurrency int            `json:"concurrency,omitempty"`
	Requests    int64          `json:"requests"`
	Errors      int64          `json:"errors"`
	RPS         float64        `json:"rps"`
	P50MS       float64        `json:"p50_ms"`
	P95MS       float64        `json:"p95_ms"`
	P99MS       float64        `json:"p99_ms"`
	MaxMS       float64        `json:"max_ms"`
	Tasks       int            `json:"tasks,omitempty"`
	Intents     int            `json:"intents,omitempty"`
	Workers     int            `json:"workers,omitempty"`
	DurationMS  int64          `json:"duration_ms"`
	Extra       map[string]any `json:"extra,omitempty"`
}

func main() {
	mode := flag.String("mode", "api", "api or claim")
	base := flag.String("base", "http://127.0.0.1:8080", "server base URL")
	email := flag.String("email", "admin@tianfa.local", "login email")
	password := flag.String("password", "", "login password")
	paths := flag.String("paths", "/api/v1/tasks?limit=50", "comma separated GET paths")
	levels := flag.String("concurrency", "1,8,32", "comma separated concurrency levels")
	duration := flag.Duration("duration", 5*time.Second, "per level duration")
	dsn := flag.String("dsn", os.Getenv("TIANFA_TEST_DATABASE_URL"), "admin DSN for claim mode")
	tasks := flag.Int("tasks", 50, "tasks to seed in claim mode")
	intents := flag.Int("intents", 100, "intents per task in claim mode")
	workers := flag.Int("workers", 32, "concurrent claimers in claim mode")
	out := flag.String("out", "", "write JSON results here")
	flag.Parse()

	var results []result
	var err error
	switch *mode {
	case "api":
		results, err = runAPI(*base, *email, *password, strings.Split(*paths, ","), *levels, *duration)
	case "claim":
		results, err = runClaim(*dsn, *tasks, *intents, *workers)
	default:
		err = fmt.Errorf("unknown mode %q", *mode)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "scalecheck:", err)
		os.Exit(1)
	}
	encoded, _ := json.MarshalIndent(results, "", "  ")
	fmt.Println(string(encoded))
	if *out != "" {
		if err := os.WriteFile(*out, append(encoded, '\n'), 0600); err != nil {
			fmt.Fprintln(os.Stderr, "scalecheck:", err)
			os.Exit(1)
		}
	}
}

func runAPI(base, email, password string, paths []string, levels string, duration time.Duration) ([]result, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	body, _ := json.Marshal(map[string]string{"email": email, "password": password})
	response, err := client.Post(base+"/api/v1/auth/login", "application/json", strings.NewReader(string(body)))
	if err != nil {
		return nil, err
	}
	response.Body.Close()
	if response.StatusCode != 200 {
		return nil, fmt.Errorf("login returned %d", response.StatusCode)
	}
	var results []result
	for _, path := range paths {
		path = strings.TrimSpace(path)
		if path == "" {
			continue
		}
		for _, level := range parseInts(levels) {
			item, err := loadPath(client, base, path, level, duration)
			if err != nil {
				return nil, err
			}
			results = append(results, item)
		}
	}
	return results, nil
}

func loadPath(client *http.Client, base, path string, concurrency int, duration time.Duration) (result, error) {
	var latencies []time.Duration
	var failures atomic.Int64
	var mu sync.Mutex
	var wg sync.WaitGroup
	deadline := time.Now().Add(duration)
	started := time.Now()
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			local := []time.Duration{}
			for time.Now().Before(deadline) {
				begin := time.Now()
				response, err := client.Get(base + path)
				if err != nil {
					failures.Add(1)
					continue
				}
				_, _ = response.Body.Read(make([]byte, 1))
				response.Body.Close()
				if response.StatusCode >= 400 {
					failures.Add(1)
					continue
				}
				local = append(local, time.Since(begin))
			}
			mu.Lock()
			latencies = append(latencies, local...)
			mu.Unlock()
		}()
	}
	wg.Wait()
	elapsed := time.Since(started)
	return summarize("api", path, concurrency, latencies, failures.Load(), elapsed), nil
}

func summarize(mode, path string, concurrency int, latencies []time.Duration, failures int64, elapsed time.Duration) result {
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	percentile := func(p float64) float64 {
		if len(latencies) == 0 {
			return 0
		}
		index := int(float64(len(latencies)-1) * p)
		return float64(latencies[index].Microseconds()) / 1000
	}
	item := result{Mode: mode, Path: path, Concurrency: concurrency, Requests: int64(len(latencies)), Errors: failures, P50MS: percentile(0.50), P95MS: percentile(0.95), P99MS: percentile(0.99), DurationMS: elapsed.Milliseconds()}
	if len(latencies) > 0 {
		item.MaxMS = float64(latencies[len(latencies)-1].Microseconds()) / 1000
	}
	if elapsed > 0 {
		item.RPS = float64(len(latencies)) / elapsed.Seconds()
	}
	return item
}

func runClaim(dsn string, tasks, intents, workers int) ([]result, error) {
	if dsn == "" {
		return nil, fmt.Errorf("claim mode needs -dsn or TIANFA_TEST_DATABASE_URL")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, dsn)
	if err != nil {
		return nil, err
	}
	defer admin.Close(ctx)
	name := "tianfa_scale_" + strings.ReplaceAll(identity.NewID(), "-", "")[16:]
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		return nil, err
	}
	defer func() { _, _ = admin.Exec(context.Background(), "DROP DATABASE "+name) }()
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	config.ConnConfig.Database = name
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, err
	}
	defer pool.Close()
	if err := postgres.Migrate(ctx, pool); err != nil {
		return nil, err
	}
	user, err := (auth.Store{Pool: pool}).InitAdmin(ctx, "scale@example.invalid", "correct horse battery staple")
	if err != nil {
		return nil, err
	}
	tasksStore := task.Store{Pool: pool}
	for i := 0; i < tasks; i++ {
		create := task.CreateInput{Title: fmt.Sprintf("scale-%d", i), Goals: []task.GoalInput{{Text: "audit", Priority: 5}}}
		create.Scope.Entries = []task.ScopeEntryInput{{Effect: "allow", Kind: "domain", Value: "example.invalid"}}
		created, err := tasksStore.Create(ctx, user.OrganizationID, user.ID, create)
		if err != nil {
			return nil, err
		}
		if _, err := pool.Exec(ctx, `UPDATE tasks SET status='running',worker_limit=$2 WHERE id=$1`, created.Task.ID, workers); err != nil {
			return nil, err
		}
		goalID := identity.NewID()
		if _, err := pool.Exec(ctx, `INSERT INTO task_goals(id,task_id,text,priority) VALUES($1,$2,'scale goal',5)`, goalID, created.Task.ID); err != nil {
			return nil, err
		}
		if _, err := pool.Exec(ctx, `INSERT INTO exploration_nodes(id,task_id,kind,state,summary) SELECT gen_random_uuid(),$1,'intent','open','scale intent' FROM generate_series(1,$2)`, created.Task.ID, intents); err != nil {
			return nil, err
		}
		if _, err := pool.Exec(ctx, `INSERT INTO task_intents(id,task_id,goal_id,objective,success_criteria,dedup_key,budget_model_rounds,budget_tool_calls,budget_tokens,budget_seconds) SELECT n.id,$1,$2,'objective','success','scale-'||n.id,4,8,20000,300 FROM exploration_nodes n WHERE n.task_id=$1 AND n.kind='intent'`, created.Task.ID, goalID); err != nil {
			return nil, err
		}
	}
	scheduler := agent.Scheduler{Engine: agent.Engine{Pool: pool, Profiles: llm.Store{Pool: pool}}, OwnerID: user.ID}
	var claims atomic.Int64
	var failures atomic.Int64
	var latencies []time.Duration
	var mu sync.Mutex
	var wg sync.WaitGroup
	started := time.Now()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			local := []time.Duration{}
			for {
				begin := time.Now()
				claim, ok, err := scheduler.ClaimWorker(ctx)
				if err != nil {
					failures.Add(1)
					return
				}
				if !ok {
					break
				}
				local = append(local, time.Since(begin))
				claims.Add(1)
				// Finish the claim immediately: the next claim must see a free
				// slot, and the intent must not be claimable twice.
				if _, err := pool.Exec(ctx, `UPDATE task_intents SET status='done' WHERE id=$1`, claim.IntentID); err != nil {
					failures.Add(1)
					return
				}
				if _, err := pool.Exec(ctx, `DELETE FROM worker_leases WHERE run_id=$1`, claim.RunID); err != nil {
					failures.Add(1)
					return
				}
			}
			mu.Lock()
			latencies = append(latencies, local...)
			mu.Unlock()
		}()
	}
	wg.Wait()
	item := summarize("claim", "", workers, latencies, failures.Load(), time.Since(started))
	item.Tasks = tasks
	item.Intents = tasks * intents
	item.Workers = workers
	item.Extra = map[string]any{"claims": claims.Load()}
	return []result{item}, nil
}

func parseInts(value string) []int {
	items := []int{}
	for _, part := range strings.Split(value, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		var n int
		if _, err := fmt.Sscanf(part, "%d", &n); err == nil && n > 0 {
			items = append(items, n)
		}
	}
	return items
}
