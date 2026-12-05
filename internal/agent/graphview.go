package agent

import "github.com/X9st/TianFaSRC/internal/task"

// compactGraph bounds what the planner sees. A long task accumulates hundreds of
// facts and the full node list plus edges plus anchors is tens of thousands of
// tokens per planning round. The planner needs the recent shape of the graph, not
// every historical node, and it needs to know the view is partial — otherwise it
// concludes "no such fact exists" when the fact is merely outside the window.
func compactGraph(graph task.Graph, limit int) map[string]any {
	total := len(graph.Nodes)
	nodes := graph.Nodes
	if limit > 0 && len(nodes) > limit {
		nodes = nodes[len(nodes)-limit:]
	}
	// Detail carries the whole observation body; 80 nodes at full detail is
	// still too much. Keep the conclusion, trim the body, and leave recovery to
	// context.search.
	for i := range nodes {
		if len(nodes[i].Detail) > 300 {
			nodes[i].Detail = truncateMiddle(nodes[i].Detail, 180, 100)
		}
	}
	kept := make(map[string]bool, len(nodes))
	for _, node := range nodes {
		kept[node.ID] = true
	}
	edges := []task.Edge{}
	for _, edge := range graph.Edges {
		if kept[edge.FromNodeID] && kept[edge.ToNodeID] {
			edges = append(edges, edge)
		}
	}
	omitted := total - len(nodes)
	note := ""
	if omitted > 0 {
		note = "只显示最近 " + itoaAgent(len(nodes)) + " 个节点；更早的 " + itoaAgent(omitted) + " 个未显示，不代表不存在——需要时先检索上下文，不要据此判定事实缺失。"
	}
	return map[string]any{
		"nodes": nodes, "edges": edges, "anchors": graph.Anchors,
		"total_nodes": total, "shown": len(nodes), "omitted": omitted, "note": note,
	}
}

func itoaAgent(n int) string {
	if n <= 0 {
		return "0"
	}
	out := []byte{}
	for n > 0 {
		out = append([]byte{byte('0' + n%10)}, out...)
		n /= 10
	}
	return string(out)
}
