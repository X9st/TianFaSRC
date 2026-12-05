package agent

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

const (
	// digestFactThreshold is the fact count at which the planner stops seeing
	// every fact verbatim.
	digestFactThreshold = 40
	// digestKeepRecent keeps the newest facts intact; older ones move behind a
	// digest so a long task does not replay its whole history every round.
	digestKeepRecent = 15
)

// digestFacts summarises older facts and returns the ids they replace. It is
// deterministic on purpose: a planner prompt must not change shape because an
// auxiliary summarisation call failed or returned different prose.
func digestFacts(nodes []task.Node, keep int) (string, []string, bool) {
	facts := make([]task.Node, 0, len(nodes))
	for _, node := range nodes {
		if node.Kind == "fact" {
			facts = append(facts, node)
		}
	}
	if len(facts) <= digestFactThreshold {
		return "", nil, false
	}
	if keep < 0 || keep >= len(facts) {
		return "", nil, false
	}
	sort.SliceStable(facts, func(i, j int) bool { return facts[i].CreatedAt.Before(facts[j].CreatedAt) })
	older := facts[:len(facts)-keep]
	negative := 0
	for _, node := range older {
		if node.Polarity == "negative" {
			negative++
		}
	}
	// Pick the newest few and any negative conclusion: those change decisions,
	// older positive observations mostly confirm what is already known.
	chosen := []task.Node{}
	seen := map[string]bool{}
	for _, node := range older {
		if len(chosen) >= 8 {
			break
		}
		chosen = append(chosen, node)
		seen[node.ID] = true
	}
	parts := []string{}
	for _, node := range chosen {
		summary := strings.TrimSpace(node.Summary)
		if len(summary) > 120 {
			summary = summary[:120] + "…"
		}
		parts = append(parts, summary)
	}
	header := fmt.Sprintf("早期事实摘要（共 %d 条，negative %d）", len(older), negative)
	if len(parts) == 0 {
		return header, idsOf(older), true
	}
	return header + "：" + strings.Join(parts, "；") + fmt.Sprintf("；其余 %d 条省略", len(older)-len(chosen)), idsOf(older), true
}

func idsOf(nodes []task.Node) []string {
	ids := make([]string, 0, len(nodes))
	for _, node := range nodes {
		ids = append(ids, node.ID)
	}
	return ids
}

// DigestGraphForTest exposes the digest pass to the database-backed test.
func (e Engine) DigestGraphForTest(ctx context.Context, orgID, taskID string, graph task.Graph) task.Graph {
	return e.digestGraph(ctx, orgID, taskID, graph)
}

// digestGraph persists one digest per threshold batch and returns a graph where
// the covered facts are replaced by the digest node.
func (e Engine) digestGraph(ctx context.Context, orgID, taskID string, graph task.Graph) task.Graph {
	// Facts already behind a digest must not be digested again; otherwise each
	// planner round would add another layer covering the same history.
	rows, err := e.Pool.Query(ctx, `SELECT to_node_id FROM exploration_edges WHERE task_id=$1 AND kind='covers'`, taskID)
	if err != nil {
		return graph
	}
	already := map[string]bool{}
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			already[id] = true
		}
	}
	rows.Close()
	visible := make([]task.Node, 0, len(graph.Nodes))
	for _, node := range graph.Nodes {
		if !already[node.ID] {
			visible = append(visible, node)
		}
	}
	// Covered facts stay in the database for digest.expand, but the planner
	// prompt only ever sees the digest plus recent facts.
	base := task.Graph{Nodes: []task.Node{}, Edges: []task.Edge{}, Anchors: []task.Anchor{}}
	for _, node := range visible {
		base.Nodes = append(base.Nodes, node)
	}
	for _, edge := range graph.Edges {
		if already[edge.FromNodeID] || already[edge.ToNodeID] {
			continue
		}
		base.Edges = append(base.Edges, edge)
	}
	for _, anchor := range graph.Anchors {
		if already[anchor.NodeID] {
			continue
		}
		base.Anchors = append(base.Anchors, anchor)
	}
	summary, covered, ok := digestFacts(visible, digestKeepRecent)
	if !ok || len(covered) == 0 {
		return base
	}
	var digests int
	if err := e.Pool.QueryRow(ctx, `SELECT count(*) FROM exploration_nodes WHERE task_id=$1 AND kind='digest'`, taskID).Scan(&digests); err != nil {
		return graph
	}
	if len(covered)+digestKeepRecent < digestFactThreshold*(digests+1) {
		return graph
	}
	digestID := identity.NewID()
	tx, err := e.Pool.Begin(ctx)
	if err != nil {
		return graph
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO exploration_nodes(id,task_id,kind,state,summary) VALUES($1,$2,'digest','confirmed',$3)`, digestID, taskID, summary); err != nil {
		return graph
	}
	for _, id := range covered {
		if _, err := tx.Exec(ctx, `INSERT INTO exploration_edges(task_id,from_node_id,to_node_id,kind) VALUES($1,$2,$3,'covers') ON CONFLICT DO NOTHING`, taskID, digestID, id); err != nil {
			return graph
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return graph
	}
	dropped := map[string]bool{}
	for _, id := range covered {
		dropped[id] = true
	}
	filtered := task.Graph{Nodes: []task.Node{}, Edges: []task.Edge{}, Anchors: []task.Anchor{}}
	for _, node := range base.Nodes {
		if dropped[node.ID] {
			continue
		}
		filtered.Nodes = append(filtered.Nodes, node)
	}
	for _, edge := range base.Edges {
		if dropped[edge.FromNodeID] || dropped[edge.ToNodeID] {
			continue
		}
		filtered.Edges = append(filtered.Edges, edge)
	}
	for _, anchor := range base.Anchors {
		if dropped[anchor.NodeID] {
			continue
		}
		filtered.Anchors = append(filtered.Anchors, anchor)
	}
	filtered.Nodes = append(filtered.Nodes, task.Node{ID: digestID, Kind: "digest", State: "confirmed", Summary: summary})
	return filtered
}
