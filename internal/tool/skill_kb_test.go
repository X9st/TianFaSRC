package tool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestSkillKBToolsSearchReadAndCorpus(t *testing.T) {
	ctx := context.Background()
	var d Dispatcher

	if err := validateInput("skill.kb_search", json.RawMessage(`{}`)); err == nil {
		t.Fatal("empty kb_search query must be rejected")
	}
	if err := validateInput("skill.kb_search", json.RawMessage(`{"query":"若依 权限绕过","limit":5}`)); err != nil {
		t.Fatalf("valid kb_search rejected: %v", err)
	}

	searchRes, err := d.kbSearch(ctx, Call{Name: "skill.kb_search", Input: json.RawMessage(`{"query":"若依 权限绕过","limit":5}`)})
	if err != nil {
		t.Fatalf("kbSearch failed: %v", err)
	}
	var parsedSearch struct {
		Count int `json:"count"`
		Hits  []struct {
			Path      string `json:"path"`
			StartLine int    `json:"start_line"`
			EndLine   int    `json:"end_line"`
		} `json:"hits"`
	}
	if err := json.Unmarshal(searchRes.Output, &parsedSearch); err != nil {
		t.Fatalf("unmarshal kbSearch output: %v", err)
	}
	if parsedSearch.Count == 0 || len(parsedSearch.Hits) == 0 {
		t.Fatalf("expected BM25 search hits for 若依 权限绕过, got %s", string(searchRes.Output))
	}

	top := parsedSearch.Hits[0]
	readInput, _ := json.Marshal(map[string]any{
		"path":       top.Path,
		"start_line": top.StartLine,
		"end_line":   top.EndLine,
	})
	if err := validateInput("skill.kb_read", readInput); err != nil {
		t.Fatalf("valid kb_read rejected: %v", err)
	}
	readRes, err := d.kbRead(ctx, Call{Name: "skill.kb_read", Input: readInput})
	if err != nil {
		t.Fatalf("kbRead failed: %v", err)
	}
	if !strings.Contains(string(readRes.Output), top.Path) {
		t.Fatalf("expected kbRead output to contain %s", top.Path)
	}

	corpusInput := json.RawMessage(`{"query":"越权","kind":"negatives","limit":5}`)
	if err := validateInput("skill.corpus_query", corpusInput); err != nil {
		t.Fatalf("valid corpus_query rejected: %v", err)
	}
	corpusRes, err := d.corpusQuery(ctx, Call{Name: "skill.corpus_query", Input: corpusInput})
	if err != nil {
		t.Fatalf("corpusQuery failed: %v", err)
	}
	if !strings.Contains(string(corpusRes.Output), `"hits"`) {
		t.Fatalf("expected corpusQuery hits in output: %s", string(corpusRes.Output))
	}
}
