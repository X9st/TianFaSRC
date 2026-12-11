package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/llm"
)

// Cold/hot tiering.
//
// A worker transcript grows all run long: every tool result is appended and, in
// a long run, most of the old ones are replayed to the model on every round even
// though nothing reads them again. The hot tier is the newest turns, kept
// verbatim; the cold tier is everything older, compressed once in the background
// into a single digest message and swapped in at request time.
//
// The split matters for one reason: the digest is derived from persisted rows,
// so it is append-only safe. The request path never recomputes it — it either
// finds a usable digest or falls back to today's truncation ladder.
const (
	// Keep this many newest messages verbatim. Tool rounds are usually
	// call+result pairs, so an even number keeps pairs intact.
	coldKeepHot = 8
	// Build above this many bytes, apply only near the window (coldApplyRatio).
	// The gap is deliberate: building early means the digest already exists when
	// the prompt finally needs it, and the work happens while nothing is waiting.
	// Most runs never reach the apply threshold, so their digest is wasted CPU —
	// a few milliseconds of string joining, which is the cheap side of the trade.
	coldMinBytes = 48000
	// One digest per run per minute. The digest changes slowly and the work is
	// pure CPU; a hot loop would burn a core for nothing.
	coldCooldown = 60 * time.Second
	// Hard cap on the digest text. The point is to shrink the prompt, so a
	// digest that grows with the transcript defeats itself.
	coldDigestBudget = 6000
	// Only compress when the prompt is actually close to the window. Earlier than
	// this the full transcript is worth more than the tokens it costs.
	coldApplyRatio = 0.5
)

// coldRow is one persisted message, reduced to what the digest needs.
type coldRow struct {
	ordinal   int
	role      string
	content   string
	toolCalls int
}

// coldCandidate is one run with enough transcript to be worth compressing.
type coldCandidate struct {
	runID, orgID, taskID string
}

// CompactCold builds digests for long-running transcripts. It runs on the
// scheduler's maintenance tick, never on the request path, and takes a
// transaction-scoped advisory lock per run so two instances cannot race.
func (s Scheduler) CompactCold(ctx context.Context) (int, error) {
	rows, err := s.Engine.Pool.Query(ctx, `SELECT r.id,r.organization_id,r.task_id
FROM agent_runs r
WHERE r.status='running' AND r.started_at > now()-interval '12 hours'
  AND (SELECT COALESCE(sum(octet_length(m.content)),0) FROM agent_messages m WHERE m.run_id=r.id) >= $1
  AND NOT EXISTS(SELECT 1 FROM agent_context_digests d WHERE d.run_id=r.id AND d.created_at > now()-$2::bigint*interval '1 second')
ORDER BY r.started_at DESC LIMIT 8`, coldMinBytes, int64(coldCooldown/time.Second))
	if err != nil {
		return 0, err
	}
	candidates := []coldCandidate{}
	for rows.Next() {
		var item coldCandidate
		if err := rows.Scan(&item.runID, &item.orgID, &item.taskID); err != nil {
			rows.Close()
			return 0, err
		}
		candidates = append(candidates, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	built := 0
	for _, item := range candidates {
		ok, err := s.buildColdDigest(ctx, item)
		if err != nil {
			if s.Logger != nil {
				s.Logger.Warn("cold digest", "run", item.runID, "error", err)
			}
			continue
		}
		if ok {
			built++
		}
	}
	return built, nil
}

// buildColdDigest compresses one run's transcript. It returns false (no error)
// when the run is too short, already covered, or held by another instance.
func (s Scheduler) buildColdDigest(ctx context.Context, item coldCandidate) (bool, error) {
	tx, err := s.Engine.Pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var locked bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtext($1))`, item.runID).Scan(&locked); err != nil {
		return false, err
	}
	if !locked {
		return false, nil
	}
	rows, err := tx.Query(ctx, `SELECT ordinal,role,left(content,400),COALESCE(jsonb_array_length(tool_calls),0)
FROM agent_messages WHERE run_id=$1 ORDER BY ordinal`, item.runID)
	if err != nil {
		return false, err
	}
	all := []coldRow{}
	for rows.Next() {
		var r coldRow
		if err := rows.Scan(&r.ordinal, &r.role, &r.content, &r.toolCalls); err != nil {
			rows.Close()
			return false, err
		}
		all = append(all, r)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return false, err
	}
	// The first two messages are the system prompt and the task context; they
	// are never compressed.
	if len(all) <= 2+coldKeepHot+4 {
		return false, nil
	}
	through := len(all) - 1 - coldKeepHot
	// Never cut between an assistant tool call and its result: the provider
	// rejects a tool message whose call is gone, and an orphan call is just as
	// bad. Walk back until the boundary is clean.
	for through > 2 {
		next := all[through+1]
		if next.role == "tool" || all[through].toolCalls > 0 {
			through--
			continue
		}
		break
	}
	if through < 3 {
		return false, nil
	}
	digest := renderColdDigest(all[2:through+1], through, len(all))
	if strings.TrimSpace(digest) == "" {
		return false, nil
	}
	// Liveness recheck inside the lock: a run that finished while we were
	// reading must not get a digest it will never use.
	var status string
	if err := tx.QueryRow(ctx, `SELECT status FROM agent_runs WHERE id=$1`, item.runID).Scan(&status); err != nil {
		return false, err
	}
	if status != "running" {
		return false, nil
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%d:%d:%s", through, len(all), digest[:min(len(digest), 64)])))
	if _, err := tx.Exec(ctx, `INSERT INTO agent_context_digests(id,run_id,through_ordinal,summary,source_hash)
VALUES($1,$2,$3,$4,$5) ON CONFLICT(run_id,through_ordinal) DO UPDATE SET summary=EXCLUDED.summary,source_hash=EXCLUDED.source_hash,created_at=now()`,
		identity.NewID(), item.runID, through, digest, hex.EncodeToString(sum[:])); err != nil {
		return false, err
	}
	if err := event(ctx, tx, item.orgID, item.taskID, "context.cold_digest", map[string]any{
		"run_id": item.runID, "through_ordinal": through, "messages": len(all), "digest_chars": len(digest),
	}); err != nil {
		return false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// renderColdDigest turns the cold prefix into one readable message. Tool results
// are stored as JSON envelopes, so the digest reads the envelope instead of
// blindly truncating: tool name, status and the one-line summary are the parts a
// later round actually needs, and they survive even when the body is long gone.
func renderColdDigest(rows []coldRow, through, total int) string {
	var b strings.Builder
	b.WriteString(fmt.Sprintf("以下是本次运行第 2–%d 条消息的压缩视图（该轮共 %d 条，其余保留原文）。原始记录仍在 Run Transcript，可用 context.search 检索任意片段。\n", through, total))
	lines := 0
	for _, row := range rows {
		if b.Len() >= coldDigestBudget {
			b.WriteString("…（更早的消息已省略，用 context.search 检索）\n")
			break
		}
		line := coldDigestLine(row.role, row.content, row.toolCalls)
		if line == "" {
			continue
		}
		b.WriteString(line)
		lines++
	}
	if lines == 0 {
		return ""
	}
	return b.String()
}

func coldDigestLine(role, content string, toolCalls int) string {
	text := strings.TrimSpace(content)
	if text == "" {
		if toolCalls > 0 {
			return fmt.Sprintf("- assistant 发起了 %d 个工具调用\n", toolCalls)
		}
		return ""
	}
	// Tool observations are stored as {"tool":..,"status":..,"summary":..,"output":..}.
	if strings.HasPrefix(text, "{") {
		var envelope struct {
			Tool    string `json:"tool"`
			Status  string `json:"status"`
			Summary string `json:"summary"`
		}
		if json.Unmarshal([]byte(text), &envelope) == nil && envelope.Tool != "" {
			summary := truncateText(strings.Join(strings.Fields(envelope.Summary), " "), 160)
			return fmt.Sprintf("- %s [%s] %s\n", envelope.Tool, envelope.Status, summary)
		}
	}
	oneLine := strings.Join(strings.Fields(text), " ")
	if role == "assistant" {
		return fmt.Sprintf("- 我此前的判断：%s\n", truncateText(oneLine, 200))
	}
	return fmt.Sprintf("- %s：%s\n", role, truncateText(oneLine, 160))
}

// coldDigestFor returns the newest cold digest for a run, if any. The graph
// digest written by compactForModel uses ordinal 1, so anything >= 2 is a cold
// transcript digest.
func (e Engine) coldDigestFor(ctx context.Context, runID string) (int, string, bool) {
	var through int
	var summary string
	err := e.Pool.QueryRow(ctx, `SELECT through_ordinal,summary FROM agent_context_digests WHERE run_id=$1 AND through_ordinal>=2 ORDER BY through_ordinal DESC LIMIT 1`, runID).Scan(&through, &summary)
	if err != nil {
		return 0, "", false
	}
	return through, summary, true
}

// applyColdDigest replaces messages[2..through] with one digest message. The
// guard rails matter more than the swap: cutting between an assistant tool call
// and its result makes the provider reject the whole request, so a boundary that
// would orphan either half is refused and the caller falls back to truncation.
func applyColdDigest(messages []llm.Message, through int, summary string) ([]llm.Message, bool) {
	if through < 3 || through >= len(messages)-1 {
		return nil, false
	}
	if strings.TrimSpace(summary) == "" {
		return nil, false
	}
	if messages[through].Role == "tool" || messages[through+1].Role == "tool" {
		return nil, false
	}
	if len(messages[through].ToolCalls) > 0 {
		return nil, false
	}
	reduced := make([]llm.Message, 0, len(messages)-through+1)
	reduced = append(reduced, messages[0], messages[1], llm.Message{Role: "user", Content: summary})
	reduced = append(reduced, messages[through+1:]...)
	return reduced, true
}
