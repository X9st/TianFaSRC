package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/X9st/TianFaSRC/internal/skill"
	"github.com/X9st/TianFaSRC/internal/task"
)

type kbSearchInput struct {
	Query string `json:"query"`
	Limit int    `json:"limit,omitempty"`
}

type kbReadInput struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line,omitempty"`
	EndLine   int    `json:"end_line,omitempty"`
}

type corpusQueryInput struct {
	Query string `json:"query,omitempty"`
	Kind  string `json:"kind,omitempty"`
	Limit int    `json:"limit,omitempty"`
}

func decodeKBSearch(raw json.RawMessage) (kbSearchInput, error) {
	var in kbSearchInput
	if err := decodeStrict(raw, &in); err != nil {
		return in, task.ErrInvalid
	}
	in.Query = strings.TrimSpace(in.Query)
	if in.Query == "" || len(in.Query) > 200 || in.Limit < 0 || in.Limit > 20 {
		return in, task.ErrInvalid
	}
	return in, nil
}

func decodeKBRead(raw json.RawMessage) (kbReadInput, error) {
	var in kbReadInput
	if err := decodeStrict(raw, &in); err != nil {
		return in, task.ErrInvalid
	}
	in.Path = strings.TrimSpace(in.Path)
	if in.Path == "" || len(in.Path) > 240 || in.StartLine < 0 || in.EndLine < 0 || (in.EndLine > 0 && in.StartLine > 0 && in.EndLine < in.StartLine) {
		return in, task.ErrInvalid
	}
	return in, nil
}

func decodeCorpusQuery(raw json.RawMessage) (corpusQueryInput, error) {
	var in corpusQueryInput
	if err := decodeStrict(raw, &in); err != nil {
		return in, task.ErrInvalid
	}
	in.Query = strings.TrimSpace(in.Query)
	in.Kind = strings.TrimSpace(in.Kind)
	if (in.Query == "" && in.Kind == "") || len(in.Query) > 200 || len(in.Kind) > 80 || in.Limit < 0 || in.Limit > 25 {
		return in, task.ErrInvalid
	}
	return in, nil
}

func (d Dispatcher) kbSearch(_ context.Context, call Call) (Result, error) {
	in, err := decodeKBSearch(call.Input)
	if err != nil {
		return Result{}, err
	}
	hits, err := skill.SearchKB(in.Query, in.Limit)
	if err != nil {
		return Result{}, err
	}
	encoded, _ := json.Marshal(map[string]any{
		"query": in.Query,
		"count": len(hits),
		"hits":  hits,
		"note":  "请用 skill.kb_read{path,start_line,end_line} 定点读取命中节，切勿整篇通读。",
	})
	return Result{
		Summary:     fmt.Sprintf("知识库 BM25 检索 %q 命中 %d 节", in.Query, len(hits)),
		Output:      encoded,
		ContentType: "application/json",
	}, nil
}

func (d Dispatcher) kbRead(_ context.Context, call Call) (Result, error) {
	in, err := decodeKBRead(call.Input)
	if err != nil {
		return Result{}, err
	}
	res, err := skill.ReadKB(in.Path, in.StartLine, in.EndLine)
	if err != nil {
		return Result{}, err
	}
	encoded, _ := json.Marshal(res)
	return Result{
		Summary:     fmt.Sprintf("读取知识库 %s 第 %d-%d 行（共 %d 行）", res.Path, res.StartLine, res.EndLine, res.TotalLines),
		Output:      encoded,
		ContentType: "application/json",
		Truncated:   res.Truncated,
	}, nil
}

func (d Dispatcher) corpusQuery(_ context.Context, call Call) (Result, error) {
	in, err := decodeCorpusQuery(call.Input)
	if err != nil {
		return Result{}, err
	}
	hits, err := skill.QueryCorpus(in.Query, in.Kind, in.Limit)
	if err != nil {
		return Result{}, err
	}
	encoded, _ := json.Marshal(map[string]any{
		"query": in.Query,
		"kind":  in.Kind,
		"count": len(hits),
		"hits":  hits,
		"note":  "语料记录仅供方法与排噪参考（尤其 negative 误报反证），不构成当前目标结论。",
	})
	return Result{
		Summary:     fmt.Sprintf("实战语料库检索 %q (kind=%s) 命中 %d 条", in.Query, in.Kind, len(hits)),
		Output:      encoded,
		ContentType: "application/json",
	}, nil
}
