package strategy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Score is a scheduling heuristic, not evidence. It never feeds facts or
// findings; only the claim order reads it.
type Score struct {
	NodeID  string   `json:"node_id"`
	Kind    string   `json:"kind"`
	Score   int      `json:"score"`
	Policy  string   `json:"policy"`
	Factors []Factor `json:"factors"`
}

type Factor struct {
	Label  string `json:"label"`
	Points int    `json:"points"`
}

type Store struct {
	Pool *pgxpool.Pool
}

func clamp(value int) int {
	if value < 0 {
		return 0
	}
	if value > 100 {
		return 100
	}
	return value
}

type node struct {
	ID          string
	Kind        string
	State       string
	Assessment  string
	Confidence  string
	Polarity    string
	Priority    int
	Attempt     int
	InfoGain    int
	HasDetail   bool
	GoalID      string
	HasFinding  bool
	Severity    string
	ReviewState string
}

type edge struct {
	From string
	To   string
	Kind string
}

// Refresh recomputes scores for one task and stores them for the claim query.
// It is advisory: a failure only leaves the previous ordering in place.
func (s Store) Refresh(ctx context.Context, orgID, taskID string) error {
	rows, err := s.Pool.Query(ctx, `SELECT n.id::text,n.kind,n.state,n.assessment_state,
COALESCE(n.confidence,0),COALESCE(n.polarity,''),COALESCE(n.information_gain,0),
length(COALESCE(n.detail,''))>0
FROM exploration_nodes n WHERE n.task_id=$1 AND n.kind IN ('intent','fact','finding','goal')`, taskID)
	if err != nil {
		return err
	}
	nodes := map[string]*node{}
	for rows.Next() {
		var item node
		if err := rows.Scan(&item.ID, &item.Kind, &item.State, &item.Assessment, &item.Confidence,
			&item.Polarity, &item.InfoGain, &item.HasDetail); err != nil {
			rows.Close()
			return err
		}
		nodes[item.ID] = &item
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	intentRows, err := s.Pool.Query(ctx, `SELECT id::text,priority,attempt,goal_id::text,
COALESCE((SELECT max_attempts FROM task_intents t2 WHERE t2.id=task_intents.id),0)
FROM task_intents WHERE task_id=$1`, taskID)
	if err != nil {
		return err
	}
	attempts := map[string]int{}
	for intentRows.Next() {
		var id, goal string
		var priority, attempt, maxAttempts int
		if err := intentRows.Scan(&id, &priority, &attempt, &goal, &maxAttempts); err != nil {
			intentRows.Close()
			return err
		}
		if n := nodes[id]; n != nil {
			n.Priority = priority
			n.Attempt = attempt
			n.GoalID = goal
		}
		attempts[id] = attempt
	}
	intentRows.Close()
	if err := intentRows.Err(); err != nil {
		return err
	}

	findingRows, err := s.Pool.Query(ctx, `SELECT node_id::text,severity,review_state FROM findings WHERE task_id=$1`, taskID)
	if err != nil {
		return err
	}
	for findingRows.Next() {
		var id, severity, reviewState string
		if err := findingRows.Scan(&id, &severity, &reviewState); err != nil {
			findingRows.Close()
			return err
		}
		if n := nodes[id]; n != nil {
			n.HasFinding = true
			n.Severity = severity
			n.ReviewState = reviewState
		}
	}
	findingRows.Close()
	if err := findingRows.Err(); err != nil {
		return err
	}

	edgeRows, err := s.Pool.Query(ctx, `SELECT from_node_id::text,to_node_id::text,kind FROM exploration_edges WHERE task_id=$1`, taskID)
	if err != nil {
		return err
	}
	edges := []edge{}
	for edgeRows.Next() {
		var item edge
		if err := edgeRows.Scan(&item.From, &item.To, &item.Kind); err != nil {
			edgeRows.Close()
			return err
		}
		edges = append(edges, item)
	}
	edgeRows.Close()
	if err := edgeRows.Err(); err != nil {
		return err
	}

	capRows, err := s.Pool.Query(ctx, `SELECT evidence_id::text FROM task_capabilities WHERE task_id=$1 AND state='active'`, taskID)
	if err != nil {
		return err
	}
	capability := map[string]bool{}
	for capRows.Next() {
		var id string
		if err := capRows.Scan(&id); err != nil {
			capRows.Close()
			return err
		}
		capability[id] = true
	}
	capRows.Close()
	if err := capRows.Err(); err != nil {
		return err
	}

	costRows, err := s.Pool.Query(ctx, `SELECT node_id::text,COALESCE(charged_seconds,0) FROM strategy_dispatch WHERE task_id=$1`, taskID)
	if err != nil {
		return err
	}
	spent := map[string]int{}
	for costRows.Next() {
		var id string
		var seconds int
		if err := costRows.Scan(&id, &seconds); err != nil {
			costRows.Close()
			return err
		}
		spent[id] = seconds
	}
	costRows.Close()
	if err := costRows.Err(); err != nil {
		return err
	}

	incoming := map[string][]string{}
	outgoing := map[string][]string{}
	for _, item := range edges {
		incoming[item.To] = append(incoming[item.To], item.From)
		outgoing[item.From] = append(outgoing[item.From], item.To)
	}

	scores := []Score{}
	revisionParts := []string{}
	ids := make([]string, 0, len(nodes))
	for id := range nodes {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	for _, id := range ids {
		item := nodes[id]
		factors := []Factor{}
		add := func(label string, points int) { factors = append(factors, Factor{label, points}) }
		switch item.Kind {
		case "intent":
			add("基础探索机会", 40)
			add("任务派发优先级", clampPriority(item.Priority)*2)
			add("预期判别信息", item.InfoGain*4)
			observedPremises := 0
			capUnlock := false
			for _, parent := range incoming[id] {
				if source := nodes[parent]; source != nil && source.Kind == "fact" &&
					source.State == "confirmed" && source.Polarity == "observed" && source.Assessment == "active" {
					observedPremises++
				}
				if capability[parent] {
					capUnlock = true
				}
			}
			if observedPremises > 0 {
				add("已有有效事实前提", minInt(12, observedPremises*4))
			}
			if capUnlock {
				add("已解锁后续能力", 12)
			}
			switch item.State {
			case "open", "running":
				add("仍可推进", 8)
			case "done":
				add("当前步骤已完成", -18)
			case "blocked", "exhausted", "stopped":
				add("当前执行条件或方法受阻", -22)
			}
			if item.Attempt > 1 {
				add("重复尝试成本", -minInt(16, (item.Attempt-1)*4))
			}
			if seconds := spent[id]; seconds > 60 {
				add("已消耗执行时间", -minInt(12, seconds/120))
			}
		case "fact":
			if item.Polarity == "observed" {
				add("实际观察", 18)
			} else {
				add("待验证假设的探索机会", 5)
			}
			if item.HasDetail {
				add("存在可追溯记录", 7)
			}
			if capability[id] {
				add("可复用的已验证能力", 22)
			}
			next := 0
			for _, child := range outgoing[id] {
				if target := nodes[child]; target != nil && target.Kind == "intent" &&
					(target.State == "open" || target.State == "running") {
					next++
				}
			}
			if next > 0 {
				add("可支撑后续检查", minInt(12, next*4))
			}
		case "finding":
			severity := map[string]int{"critical": 20, "high": 15, "medium": 8, "low": 3}[item.Severity]
			switch item.ReviewState {
			case "verified":
				add("登记的影响级别", severity)
				add("独立复核支持", 20)
			case "not_reproduced":
				add("登记的影响级别", severity)
				add("独立复核未复现", -22)
			default:
				add("尚需独立核实", 5)
			}
		default:
			add("基础探索机会", 10)
		}
		if item.Assessment != "" && item.Assessment != "active" {
			add("依据已失效或待校准", -30)
		}
		if item.State == "deleted" {
			add("节点已移除", -100)
		}
		total := 0
		for _, factor := range factors {
			total += factor.Points
		}
		score := clamp(total)
		policy := "normal"
		if score >= 70 {
			policy = "priority"
		} else if score < 35 {
			policy = "low_frequency"
		}
		scores = append(scores, Score{NodeID: id, Kind: item.Kind, Score: score, Policy: policy, Factors: factors})
		revisionParts = append(revisionParts, fmt.Sprintf("%s:%d:%s", id, score, item.State))
	}

	sum := sha256.Sum256([]byte(join(revisionParts)))
	revision := hex.EncodeToString(sum[:])[:24]
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, item := range scores {
		details, _ := json.Marshal(item)
		if _, err := tx.Exec(ctx, `INSERT INTO exploration_scores(task_id,node_id,score,previous_score,delta,revision,details)
VALUES($1,$2,$3,(SELECT score FROM exploration_scores WHERE node_id=$2),0,$4,$5)
ON CONFLICT(node_id) DO UPDATE SET
  score=EXCLUDED.score,
  previous_score=exploration_scores.score,
  delta=EXCLUDED.score-exploration_scores.score,
  revision=EXCLUDED.revision,details=EXCLUDED.details,updated_at=now()`,
			taskID, item.NodeID, item.Score, revision, details); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO task_strategy_state(task_id,enabled,score_revision,score_updated_at)
VALUES($1,true,$2,now())
ON CONFLICT(task_id) DO UPDATE SET score_revision=EXCLUDED.score_revision,score_updated_at=now()`,
		taskID, revision); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func clampPriority(value int) int {
	if value < 0 {
		return 0
	}
	if value > 10 {
		return 10
	}
	return value
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func join(values []string) string {
	out := ""
	for _, value := range values {
		out += value + "|"
	}
	return out
}

// ListByTask returns the latest stored scores, highest first.
func (s Store) ListByTask(ctx context.Context, taskID string) ([]Score, error) {
	rows, err := s.Pool.Query(ctx, `SELECT node_id::text,COALESCE(details->>'kind',''),
score,COALESCE(details->>'policy','normal'),COALESCE(details->'factors','[]'::jsonb)
FROM exploration_scores WHERE task_id=$1 ORDER BY score DESC LIMIT 200`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Score{}
	for rows.Next() {
		var item Score
		var factors []byte
		if err := rows.Scan(&item.NodeID, &item.Kind, &item.Score, &item.Policy, &factors); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(factors, &item.Factors)
		out = append(out, item)
	}
	return out, rows.Err()
}
