package agent

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/X9st/TianFaSRC/internal/task"
)

func factNodes(n int) []task.Node {
	nodes := make([]task.Node, 0, n)
	base := time.Now().Add(-time.Duration(n) * time.Minute)
	for i := 0; i < n; i++ {
		node := task.Node{ID: "f" + string(rune('a'+i%26)) + string(rune('0'+i/26)), Kind: "fact", State: "confirmed", Summary: "fact summary", CreatedAt: base.Add(time.Duration(i) * time.Minute)}
		if i%10 == 0 {
			node.Polarity = "negative"
			node.Summary = "negative conclusion"
		}
		nodes = append(nodes, node)
	}
	return nodes
}

func TestDigestFactsKeepsRecentAndSummarisesOlder(t *testing.T) {
	nodes := factNodes(100)
	summary, covered, ok := digestFacts(nodes, 15)
	if !ok {
		t.Fatal("expected a digest at 100 facts")
	}
	if len(covered) != 85 {
		t.Fatalf("covered=%d", len(covered))
	}
	if !strings.Contains(summary, "共 85 条") || !strings.Contains(summary, "negative 9") {
		t.Fatalf("summary=%q", summary)
	}
	if len(summary) > 1500 {
		t.Fatalf("summary too long: %d", len(summary))
	}
	recent := map[string]bool{}
	for _, node := range nodes[85:] {
		recent[node.ID] = true
	}
	for _, id := range covered {
		if recent[id] {
			t.Fatalf("covered recent fact %s", id)
		}
	}
}

func TestDigestFactsSkipsSmallGraphs(t *testing.T) {
	if _, _, ok := digestFacts(factNodes(30), 15); ok {
		t.Fatal("digest created below threshold")
	}
	if _, _, ok := digestFacts(nil, 15); ok {
		t.Fatal("digest created for empty graph")
	}
}

func TestDigestReducesPlannerContextByHalf(t *testing.T) {
	nodes := factNodes(100)
	for i := range nodes {
		nodes[i].Summary = strings.Repeat("observed endpoint with parameter and response detail ", 4)
	}
	full, err := json.Marshal(nodes)
	if err != nil {
		t.Fatal(err)
	}
	summary, covered, ok := digestFacts(nodes, 15)
	if !ok {
		t.Fatal("no digest")
	}
	dropped := map[string]bool{}
	for _, id := range covered {
		dropped[id] = true
	}
	kept := []task.Node{{ID: "digest", Kind: "digest", State: "confirmed", Summary: summary}}
	for _, node := range nodes {
		if !dropped[node.ID] {
			kept = append(kept, node)
		}
	}
	slim, err := json.Marshal(kept)
	if err != nil {
		t.Fatal(err)
	}
	if len(slim)*2 > len(full) {
		t.Fatalf("context not halved: full=%d slim=%d", len(full), len(slim))
	}
}
