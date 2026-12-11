package review

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

// Review is one independent re-check of a finding at a fixed evidence version.
// The reviewing intent must differ from the intent that produced the finding.
type Review struct {
	ID              string     `json:"id"`
	TaskID          string     `json:"task_id"`
	FindingID       string     `json:"finding_id"`
	EvidenceVersion int64      `json:"evidence_version"`
	SourceIntentID  string     `json:"source_intent_id,omitempty"`
	ReviewIntentID  string     `json:"review_intent_id,omitempty"`
	State           string     `json:"state"`
	Verdict         string     `json:"verdict,omitempty"`
	BaselineID      string     `json:"baseline_id,omitempty"`
	ProofID         string     `json:"proof_id,omitempty"`
	ControlID       string     `json:"control_id,omitempty"`
	Note            string     `json:"note,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	FinishedAt      *time.Time `json:"finished_at,omitempty"`
}

type Store struct {
	Pool *pgxpool.Pool
}

const (
	// A review re-runs the proof request, pulls the stored traffic and compares
	// them; four rounds routinely ended in exhaustion before review.verify.
	reviewBudgetRounds  = 8
	reviewBudgetTools   = 12
	reviewBudgetTokens  = 60000
	reviewBudgetSeconds = 240
)

// CreateForFinding opens an independent review for the current evidence
// version of a finding and queues a dedicated intent for it. It is idempotent
// per (finding, evidence_version): a repeated report returns the open review.
func (s Store) CreateForFinding(ctx context.Context, orgID, findingID string) (Review, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Review{}, err
	}
	defer tx.Rollback(ctx)

	var taskID, title, status, sourceIntent string
	var evidenceVersion int64
	err = tx.QueryRow(ctx, `SELECT task_id,title,status,COALESCE(source_intent_id::text,''),evidence_version
FROM findings WHERE id=$1 AND organization_id=$2 FOR UPDATE`, findingID, orgID).
		Scan(&taskID, &title, &status, &sourceIntent, &evidenceVersion)
	if errors.Is(err, pgx.ErrNoRows) {
		return Review{}, task.ErrNotFound
	}
	if err != nil {
		return Review{}, err
	}
	if status == "fixed" {
		return Review{}, task.ErrConflict
	}

	var existing Review
	err = scanOne(tx.QueryRow(ctx, reviewSelect+` WHERE r.finding_id=$1 AND r.evidence_version=$2`, findingID, evidenceVersion), &existing)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Review{}, err
	}

	var goalID string
	if strings.TrimSpace(sourceIntent) != "" {
		err = tx.QueryRow(ctx, `SELECT goal_id FROM task_intents WHERE id=$1`, sourceIntent).Scan(&goalID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return Review{}, err
		}
	}
	if goalID == "" {
		err = tx.QueryRow(ctx, `SELECT id FROM task_goals WHERE task_id=$1 AND state='open' ORDER BY priority DESC, created_at LIMIT 1`, taskID).Scan(&goalID)
		if errors.Is(err, pgx.ErrNoRows) {
			err = tx.QueryRow(ctx, `SELECT id FROM task_goals WHERE task_id=$1 ORDER BY priority DESC, created_at LIMIT 1`, taskID).Scan(&goalID)
		}
		if err != nil {
			return Review{}, fmt.Errorf("%w: finding has no goal to attach a review", task.ErrInvalid)
		}
	}

	reviewID := identity.NewID()
	intentID := identity.NewID()
	objective := fmt.Sprintf("独立复核 Finding「%s」：用本方向的独立会话对同一接口发起三次互不相同的真实请求（基线、证明、负对照），每次各自 fact.write 得到三条 confirmed fact，再用 review.verify 提交结论。越权/IDOR 类必须用 http_identities 里两个不同身份的账号分别请求，同一个账号的三次请求不构成复核。review.verify 是本方向唯一的收尾方式（finding_id + verdict: verified/not_reproduced/needs_evidence + note），不调用它复核永远不会结束。", title)
	criteria := "对同一接口（method+主机+归一化路径一致）做三次互不相同的真实请求并各自 fact.write 取得 baseline/proof/control 三条互不相同的 confirmed fact；越权/IDOR 类至少涉及两个不同 auth_profile 的身份；再调用 review.verify：baseline_fact_id/proof_fact_id/control_fact_id 必须填本方向刚返回的 fact id（不是旧 finding 的证据 id），并给出 verified / not_reproduced / needs_evidence"
	dedupKey := fmt.Sprintf("review:%s:%d", findingID, evidenceVersion)

	if _, err = tx.Exec(ctx, `INSERT INTO exploration_nodes(id,task_id,kind,state,summary,source_intent_id,authored_by)
VALUES($1,$2,'intent','open',$3,$4,'system')`, intentID, taskID, objective, nullUUID(sourceIntent)); err != nil {
		return Review{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO task_intents(id,task_id,goal_id,objective,success_criteria,dedup_key,priority,budget_model_rounds,budget_tool_calls,budget_tokens,budget_seconds,budget_reason)
VALUES($1,$2,$3,$4,$5,$6,8,$7,$8,$9,$10,'独立复核')`,
		intentID, taskID, goalID, objective, criteria, dedupKey,
		reviewBudgetRounds, reviewBudgetTools, reviewBudgetTokens, reviewBudgetSeconds); err != nil {
		return Review{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO finding_reviews(id,organization_id,task_id,finding_id,evidence_version,source_intent_id,review_intent_id,state)
VALUES($1,$2,$3,$4,$5,$6,$7,'pending')`,
		reviewID, orgID, taskID, findingID, evidenceVersion, nullUUID(sourceIntent), intentID); err != nil {
		return Review{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE findings SET review_state='pending',updated_at=now() WHERE id=$1`, findingID); err != nil {
		return Review{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload)
VALUES($1,$2,$3,'finding.review_requested',$4)`,
		identity.NewID(), orgID, taskID, map[string]any{
			"finding_id": findingID, "review_id": reviewID, "review_intent_id": intentID,
			"evidence_version": evidenceVersion,
		}); err != nil {
		return Review{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Review{}, err
	}
	return Review{
		ID: reviewID, TaskID: taskID, FindingID: findingID, EvidenceVersion: evidenceVersion,
		SourceIntentID: sourceIntent, ReviewIntentID: intentID, State: "pending", CreatedAt: time.Now().UTC(),
	}, nil
}

// Submit records the verdict of a review. Evidence must be produced by the
// reviewing intent itself: three distinct confirmed facts for verified,
// baseline plus control for not_reproduced.
func (s Store) Submit(ctx context.Context, orgID, taskID, intentID, findingID, verdict, baseline, proof, control, note string) (Review, error) {
	verdict = strings.TrimSpace(verdict)
	switch verdict {
	case "verified", "not_reproduced", "needs_evidence":
	default:
		return Review{}, fmt.Errorf("%w: verdict must be verified/not_reproduced/needs_evidence", task.ErrInvalid)
	}

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Review{}, err
	}
	defer tx.Rollback(ctx)

	var item Review
	err = scanOne(tx.QueryRow(ctx, reviewSelect+` WHERE r.finding_id=$1 AND r.task_id=$2 AND r.state IN ('pending','running') FOR UPDATE OF r`, findingID, taskID), &item)
	if errors.Is(err, pgx.ErrNoRows) {
		return Review{}, task.ErrNotFound
	}
	if err != nil {
		return Review{}, err
	}
	if item.ReviewIntentID != intentID {
		return Review{}, fmt.Errorf("%w: review must run in its own intent", task.ErrConflict)
	}

	ids := []string{}
	for _, id := range []string{baseline, proof, control} {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		ids = append(ids, id)
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			return Review{}, fmt.Errorf("%w: baseline/proof/control must differ", task.ErrInvalid)
		}
		seen[id] = true
		var kind, state, source string
		err := tx.QueryRow(ctx, `SELECT kind,state,COALESCE(source_intent_id::text,'') FROM exploration_nodes
WHERE id=$1 AND task_id=$2`, id, taskID).Scan(&kind, &state, &source)
		if errors.Is(err, pgx.ErrNoRows) {
			return Review{}, fmt.Errorf("%w: evidence %s not found in task", task.ErrInvalid, id)
		}
		if err != nil {
			return Review{}, err
		}
		if kind != "fact" || state != "confirmed" || source != intentID {
			return Review{}, fmt.Errorf("%w: evidence %s must be a confirmed fact produced by the reviewing intent", task.ErrInvalid, id)
		}
	}

	required := 2
	if verdict == "verified" {
		required = 3
	}
	if verdict == "needs_evidence" {
		required = 0
	}
	if len(ids) < required {
		return Review{}, fmt.Errorf("%w: %s needs at least %d distinct facts", task.ErrInvalid, verdict, required)
	}
	// A fact only proves something if it is anchored to a real request. Without
	// this, one http.exchange plus three fact.write calls (all citing the same
	// tool_call) would satisfy the "three distinct facts" contract and let a
	// model self-certify a finding.
	evidence, err := reviewEvidence(ctx, tx, taskID, ids)
	if err != nil {
		return Review{}, err
	}
	var vulnType string
	if err = tx.QueryRow(ctx, `SELECT COALESCE(vulnerability_type,'') FROM findings WHERE id=$1 AND task_id=$2`, findingID, taskID).Scan(&vulnType); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Review{}, err
	}
	if err = checkReviewEvidence(evidence, len(ids), verdict, identityFamily(vulnType)); err != nil {
		return Review{}, err
	}
	if verdict == "verified" && (baseline == "" || proof == "" || control == "") {
		return Review{}, fmt.Errorf("%w: verified needs baseline, proof and control", task.ErrInvalid)
	}
	if verdict == "not_reproduced" && (baseline == "" || control == "") {
		return Review{}, fmt.Errorf("%w: not_reproduced needs baseline and control (absence of proof is not a fix)", task.ErrInvalid)
	}

	if _, err = tx.Exec(ctx, `UPDATE finding_reviews
SET state='done',verdict=$2,baseline_id=$3,proof_id=$4,control_id=$5,note=$6,finished_at=now()
WHERE id=$1`,
		item.ID, verdict, nullUUID(baseline), nullUUID(proof), nullUUID(control), strings.TrimSpace(note)); err != nil {
		return Review{}, err
	}
	reviewState := verdict
	// Machine review records review_state='verified' but leaves findings.status as
	// 'draft' until a human operator explicitly confirms via :confirm (fulfilling
	// the human-in-the-loop confirmation gate and preventing unconfirmed entries
	// from auto-populating the experience store).
	if _, err = tx.Exec(ctx, `UPDATE findings SET review_state=$2,version=version+1,updated_at=now() WHERE id=$1`, findingID, reviewState); err != nil {
		return Review{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO notification_outbox(id,organization_id,task_id,kind,payload)
VALUES($1,$2,$3,'finding.reviewed',$4)`, identity.NewID(), orgID, taskID, map[string]any{"finding_id": findingID, "verdict": verdict, "review_id": item.ID}); err != nil {
		return Review{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload)
VALUES($1,$2,$3,'finding.reviewed',$4)`,
		identity.NewID(), orgID, taskID, map[string]any{
			"finding_id": findingID, "review_id": item.ID, "verdict": verdict,
			"review_intent_id": intentID,
		}); err != nil {
		return Review{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Review{}, err
	}
	item.State, item.Verdict, item.Note = "done", verdict, note
	return item, nil
}

func (s Store) ListByTask(ctx context.Context, orgID, taskID string) ([]Review, error) {
	rows, err := s.Pool.Query(ctx, reviewSelect+` WHERE r.task_id=$1 AND r.organization_id=$2 ORDER BY r.created_at DESC LIMIT 200`, taskID, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Review{}
	for rows.Next() {
		var item Review
		if err := scanOne(rows, &item); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

const reviewSelect = `SELECT r.id,r.task_id,r.finding_id,r.evidence_version,
COALESCE(r.source_intent_id::text,''),COALESCE(r.review_intent_id::text,''),
r.state,COALESCE(r.verdict,''),
COALESCE(r.baseline_id::text,''),COALESCE(r.proof_id::text,''),COALESCE(r.control_id::text,''),
r.note,r.created_at,r.finished_at
FROM finding_reviews r`

func scanOne(row interface {
	Scan(dest ...any) error
}, item *Review) error {
	return row.Scan(
		&item.ID, &item.TaskID, &item.FindingID, &item.EvidenceVersion,
		&item.SourceIntentID, &item.ReviewIntentID,
		&item.State, &item.Verdict,
		&item.BaselineID, &item.ProofID, &item.ControlID,
		&item.Note, &item.CreatedAt, &item.FinishedAt,
	)
}

func nullUUID(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

// reviewEvidenceCounts is what the database can tell us about the three facts a
// review cites. The counts are gathered in one round trip; the verdict logic
// lives in checkReviewEvidence so it can be tested without a database.
type reviewEvidenceCounts struct {
	Facts            int // cited facts that sit on a real tool_call
	ToolCalls        int // distinct tool_calls behind them
	FactsWithTraffic int // facts with at least one recorded request
	CommonEndpoint   int // endpoints (method+host+normalised path) all facts share
	Identities       int // distinct auth profiles across those requests
}

func reviewEvidence(ctx context.Context, tx pgx.Tx, taskID string, ids []string) (reviewEvidenceCounts, error) {
	var counts reviewEvidenceCounts
	// IDOR probes deliberately change the object id, so the path is normalised
	// before comparing: /orders/1, /orders/2 and /orders/3 are one endpoint.
	err := tx.QueryRow(ctx, `
WITH f AS (
  SELECT n.id AS fact_id, n.tool_call_id
  FROM exploration_nodes n
  WHERE n.id = ANY($1) AND n.task_id = $2 AND n.kind = 'fact' AND n.tool_call_id IS NOT NULL
), pairs AS (
  SELECT DISTINCT f.fact_id, t.method, t.host,
         regexp_replace(t.path, '/[0-9]+|/[0-9a-f-]{8,}', '/{id}', 'g') AS norm_path,
         COALESCE(tc.input->>'auth_profile_id','') AS identity
  FROM f
  JOIN traffic t ON t.tool_call_id = f.tool_call_id AND t.task_id = $2
  LEFT JOIN tool_calls tc ON tc.id = t.tool_call_id
), common AS (
  SELECT 1 FROM pairs GROUP BY method, host, norm_path
  HAVING count(DISTINCT fact_id) = (SELECT count(*) FROM f)
  LIMIT 1
)
SELECT (SELECT count(*) FROM f),
       (SELECT count(DISTINCT tool_call_id) FROM f),
       (SELECT count(DISTINCT fact_id) FROM pairs),
       (SELECT count(*) FROM common),
       (SELECT count(DISTINCT identity) FROM pairs)`, ids, taskID).
		Scan(&counts.Facts, &counts.ToolCalls, &counts.FactsWithTraffic, &counts.CommonEndpoint, &counts.Identities)
	if err != nil {
		return counts, err
	}
	return counts, nil
}

// checkReviewEvidence refuses a verdict whose facts cannot be traced back to
// separate requests against one endpoint. "Three facts" alone is not evidence:
// a single response can be summarised three different ways.
func checkReviewEvidence(counts reviewEvidenceCounts, facts int, verdict string, identityFamily bool) error {
	if facts == 0 {
		return nil // needs_evidence may be submitted without facts
	}
	if counts.Facts != facts {
		return fmt.Errorf("%w: 每条复核事实都必须挂在一次真实工具调用上（实得 %d/%d）", task.ErrInvalid, counts.Facts, facts)
	}
	if counts.ToolCalls != facts {
		return fmt.Errorf("%w: 复核事实必须来自互不相同的请求，不能用一次请求拆分出多条事实（实得 %d 次调用/%d 条事实）", task.ErrInvalid, counts.ToolCalls, facts)
	}
	if counts.FactsWithTraffic != facts {
		return fmt.Errorf("%w: 复核事实缺少同任务流量记录（%d/%d 有流量），只记录在工具调用里不算验证", task.ErrInvalid, counts.FactsWithTraffic, facts)
	}
	if counts.CommonEndpoint < 1 {
		return fmt.Errorf("%w: 基线/证明/负对照必须指向同一接口（method+主机+归一化路径）", task.ErrInvalid)
	}
	if verdict == "verified" && identityFamily && counts.Identities < 2 {
		return fmt.Errorf("%w: 越权类复核需要至少两个不同的认证身份，当前只有 %d 个", task.ErrInvalid, counts.Identities)
	}
	return nil
}

// identityFamily reports whether a finding type is decided by comparing two
// authenticated identities. It mirrors the family rules in
// internal/tool/discovery.go so both places agree on what "authorization" means.
// Unauthenticated access is deliberately not in the list: reaching an admin page
// without logging in is a valid finding that one identity can demonstrate, and
// demanding two would reject it.
func identityFamily(vulnType string) bool {
	value := strings.ToLower(strings.TrimSpace(vulnType))
	if value == "" {
		return false
	}
	for _, marker := range []string{"idor", "authoriz", "access control", "bola", "越权", "权限"} {
		if strings.Contains(value, marker) {
			return true
		}
	}
	return false
}
