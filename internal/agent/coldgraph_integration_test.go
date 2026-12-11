package agent

import (
	"context"
	"strings"
	"testing"

	"github.com/X9st/TianFaSRC/internal/identity"
)

// seedColdRun inserts a running run with n messages of roughly perMsg bytes.
func seedColdRun(t *testing.T, s Scheduler, orgID, taskID string, n, perMsg int) string {
	t.Helper()
	ctx := context.Background()
	runID := identity.NewID()
	if _, err := s.Engine.Pool.Exec(ctx, `INSERT INTO agent_runs(id,organization_id,task_id,role,status,prompt_version,prompt_hash,session_key)
VALUES($1,$2,$3,'worker','running',1,'x',$4)`, runID, orgID, taskID, "task/"+taskID+"/worker/"+runID); err != nil {
		t.Fatal(err)
	}
	body := strings.Repeat("观察", perMsg/6)
	for i := 0; i < n; i++ {
		role, content := "user", `{"tool":"http.exchange","status":"ok","summary":"GET /p`+itoaRunes(i)+` → 200","output":"`+body+`"}`
		if i < 2 {
			role, content = "system", "system prompt"
			if i == 1 {
				role, content = "user", "task context"
			}
		} else if i%2 == 1 {
			role, content = "assistant", "我判断这里可以继续"
		}
		if _, err := s.Engine.Pool.Exec(ctx, `INSERT INTO agent_messages(id,run_id,ordinal,role,trust_level,content,tool_calls)
VALUES($1,$2,$3,$4,'trusted',$5,'[]'::jsonb)`, identity.NewID(), runID, i, role, content); err != nil {
			t.Fatal(err)
		}
	}
	return runID
}

func TestCompactColdBuildsDigestForLongTranscript(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	ctx := context.Background()
	const total = 30
	runID := seedColdRun(t, s, orgID, taskID, total, 6000)

	built, err := s.CompactCold(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if built != 1 {
		t.Fatalf("built=%d want 1", built)
	}
	var through int
	var summary string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT through_ordinal,summary FROM agent_context_digests WHERE run_id=$1 AND through_ordinal>=2`, runID).Scan(&through, &summary); err != nil {
		t.Fatal(err)
	}
	// The newest coldKeepHot messages stay hot.
	if want := total - 1 - coldKeepHot; through != want {
		t.Fatalf("through=%d want %d", through, want)
	}
	if !strings.Contains(summary, "http.exchange") {
		t.Fatalf("digest should carry tool summaries: %s", summary)
	}
	if len(summary) > coldDigestBudget+200 {
		t.Fatalf("digest=%d chars exceeds budget", len(summary))
	}
	var events int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM domain_events WHERE task_id=$1 AND event_type='context.cold_digest'`, taskID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 1 {
		t.Fatalf("cold digest events=%d want 1", events)
	}

	// Cooldown: a second pass inside the window must not rewrite it.
	again, err := s.CompactCold(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if again != 0 {
		t.Fatalf("second pass built %d digests inside the cooldown", again)
	}
}

func TestCompactColdIgnoresShortTranscripts(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	ctx := context.Background()
	runID := seedColdRun(t, s, orgID, taskID, 10, 200)

	built, err := s.CompactCold(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if built != 0 {
		t.Fatalf("built=%d want 0 for a short transcript", built)
	}
	var count int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM agent_context_digests WHERE run_id=$1`, runID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("digest rows=%d want 0", count)
	}
}

// A finished run must not receive a digest it will never use.
func TestCompactColdSkipsFinishedRuns(t *testing.T) {
	s, orgID, taskID, _ := schedulerFixture(t)
	ctx := context.Background()
	runID := seedColdRun(t, s, orgID, taskID, 30, 6000)
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE agent_runs SET status='succeeded',completed_at=now() WHERE id=$1`, runID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CompactCold(ctx); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM agent_context_digests WHERE run_id=$1`, runID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("digest rows=%d want 0 for a finished run", count)
	}
}
