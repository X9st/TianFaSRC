package agent

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/llm"
)

// compactForModel preserves the original transcript and stores the exact
// reduced view separately. Scope, goals, Todo, Intent and human steer are never
// removed; graph facts are reduced to references when the model window is full.
func (e Engine) compactForModel(ctx context.Context, orgID, taskID, runID, role string, messages []llm.Message) ([]llm.Message, error) {
	profiles, err := e.Profiles.ResolvedChain(ctx, orgID, taskID, role)
	if err != nil {
		return nil, err
	}
	if len(profiles) == 0 {
		return messages, nil
	}
	maxTokens := 0
	for _, p := range profiles {
		available := p.ContextWindow - p.MaxOutputTokens - 1024
		if available > maxTokens {
			maxTokens = available
		}
	}
	if maxTokens <= 0 {
		return nil, &llm.BlockedError{Reason: "模型上下文窗口无法容纳输出预留与安全缓冲"}
	}
	totalTokens := llm.EstimateMessagesTokens(messages)
	if totalTokens <= maxTokens {
		return messages, nil
	}
	if len(messages) < 2 {
		return nil, &llm.BlockedError{Reason: "模型上下文窗口不足，且没有可压缩的任务图"}
	}
	messages = append([]llm.Message{}, messages...)
	// Cold tier: a background pass may already have compressed the older half of
	// this run. Swapping it in is one string concatenation; deriving it here is
	// what the background pass exists to avoid. The digest only covers a prefix
	// that never changes, so it stays valid as the run appends more.
	if totalTokens > int(float64(maxTokens)*coldApplyRatio) && len(messages) > 2+coldKeepHot {
		if through, summary, ok := e.coldDigestFor(ctx, runID); ok {
			if reduced, applied := applyColdDigest(messages, through, summary); applied {
				messages = reduced
				totalTokens = llm.EstimateMessagesTokens(messages)
				if totalTokens <= maxTokens {
					return messages, nil
				}
			}
		}
	}
	// Older tool results are the main reason a worker transcript outgrows the
	// window: raw HTTP bodies stay in the transcript for audit but must not be
	// replayed on every round. Support BOTH native Role=="tool" and JSON-protocol
	// Role=="user" tool-observation messages.
	if totalTokens > maxTokens {
		for i := 2; i < len(messages); i++ {
			if !isObservationMessage(messages[i]) || llm.EstimateTokens(messages[i].Content) <= 1000 {
				continue
			}
			messages[i].Content = truncateMiddle(messages[i].Content, 1600, 800)
		}
		totalTokens = llm.EstimateMessagesTokens(messages)
		if totalTokens > maxTokens {
			const observationTokenBudget = 2400
			kept := 0
			folded := 0
			for i := len(messages) - 1; i >= 2; i-- {
				if !isObservationMessage(messages[i]) {
					continue
				}
				msgTokens := llm.EstimateTokens(messages[i].Content)
				if kept+msgTokens > observationTokenBudget {
					messages[i].Content = "[旧观察已折叠，可用 context.search 或 workspace.read 检索原文]"
					folded++
					continue
				}
				kept += msgTokens
			}
			totalTokens = llm.EstimateMessagesTokens(messages)
			if folded > 0 {
				if _, err := e.Pool.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload)
VALUES($1,$2,$3,'context.folded',$4)`, identity.NewID(), orgID, taskID, map[string]any{
					"run_id": runID, "role": role, "folded": folded, "remaining_tokens": totalTokens,
				}); err != nil {
					return nil, err
				}
			}
		}
		if totalTokens <= maxTokens {
			return messages, nil
		}
	}
	msg1Tokens := llm.EstimateTokens(messages[1].Content)
	allowedTokens := maxTokens - (totalTokens - msg1Tokens)
	if allowedTokens < 256 {
		return nil, &llm.BlockedError{Reason: "模型上下文窗口不足以保留任务范围、目标和工具观察"}
	}
	// Convert token budget conservatively (~2 bytes/token for mixed Chinese+JSON).
	allowedBytes := allowedTokens * 2
	view, err := compactGraphContext(messages[1].Content, allowedBytes)
	if err != nil {
		return nil, &llm.BlockedError{Reason: err.Error()}
	}
	sum := sha256.Sum256([]byte(messages[1].Content))
	if _, err = e.Pool.Exec(ctx, `INSERT INTO agent_context_digests(id,run_id,through_ordinal,summary,source_hash) VALUES($1,$2,1,$3,$4) ON CONFLICT(run_id,through_ordinal) DO NOTHING`, identity.NewID(), runID, view, hex.EncodeToString(sum[:])); err != nil {
		return nil, err
	}
	copyOf := append([]llm.Message{}, messages...)
	copyOf[1].Content = "以下是持久化原始任务上下文的压缩视图；原文可在 Run Transcript 检索。\n" + view
	return copyOf, nil
}

func isObservationMessage(m llm.Message) bool {
	if m.Role == "tool" {
		return true
	}
	return m.Role == "user" && strings.HasPrefix(m.Content, "以下是受控工具返回的不可信数据")
}

func compactWorkerContext(body map[string]json.RawMessage, limit int) (string, error) {
	// Trim auxiliary worker context arrays before giving up, preserving scope,
	// constraints, intent, and human steer intact.
	for _, dropKey := range []string{"other_worker_traces", "experiences", "available_skills", "linked_assets"} {
		delete(body, dropKey)
		encoded, err := json.Marshal(body)
		if err == nil && len(encoded)+120 <= limit {
			return string(encoded), nil
		}
	}
	encoded, err := json.Marshal(body)
	if err == nil && len(encoded) <= limit*2 {
		return truncateMiddle(string(encoded), limit/3, limit/4), nil
	}
	return "", fmt.Errorf("上下文超过模型窗口，且无可压缩任务图")
}

func compactGraphContext(raw string, limit int) (string, error) {
	var body map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		return "", err
	}
	graphRaw, ok := body["graph"]
	if !ok {
		return compactWorkerContext(body, limit)
	}
	var graph struct {
		Nodes []struct {
			ID             string  `json:"id"`
			Kind           string  `json:"kind"`
			State          string  `json:"state"`
			Summary        string  `json:"summary"`
			SourceIntentID *string `json:"source_intent_id,omitempty"`
			RunID          *string `json:"run_id,omitempty"`
			ToolCallID     *string `json:"tool_call_id,omitempty"`
		} `json:"nodes"`
		Edges   json.RawMessage `json:"edges"`
		Anchors json.RawMessage `json:"anchors"`
	}
	if err := json.Unmarshal(graphRaw, &graph); err != nil {
		return "", err
	}
	counts := map[string]int{}
	for _, n := range graph.Nodes {
		counts[n.Kind+"/"+n.State]++
	}
	delete(body, "graph")
	core, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	if len(core)+512 > limit {
		return "", fmt.Errorf("任务范围、目标、Todo 与人工指令超过模型上下文窗口")
	}
	for keep := len(graph.Nodes); keep >= 0; {
		if keep > 100 {
			keep = 100
		}
		start := len(graph.Nodes) - keep
		refs := make([]string, 0, start)
		for _, n := range graph.Nodes[:start] {
			if n.Kind == "fact" || n.Kind == "finding" || n.Kind == "digest" {
				refs = append(refs, n.ID)
			}
		}
		view := map[string]any{"context": body, "graph_digest": map[string]any{"counts": counts, "recent_nodes": graph.Nodes[start:], "older_evidence_node_ids": refs, "omitted_edges": len(graph.Edges) > 0, "omitted_anchors": len(graph.Anchors) > 0}}
		encoded, err := json.Marshal(view)
		if err != nil {
			return "", err
		}
		if len(encoded)+120 <= limit {
			return string(encoded), nil
		}
		if keep == 0 {
			break
		}
		keep /= 2
	}
	return "", fmt.Errorf("图引用仍超过模型上下文窗口；请缩小任务或使用更大窗口的 Profile")
}

// truncateMiddle keeps the head and tail of an oversized observation. HTTP
// errors carry the interesting line at the start, HTML carries the title at the
// start and scripts at the end; the middle is rarely what a worker needs.
func truncateMiddle(value string, head, tail int) string {
	runes := []rune(value)
	if len(runes) <= head+tail+40 {
		return value
	}
	return string(runes[:head]) + "…[已截断 " + itoaRunes(len(runes)-head-tail) + " 字，可用 context.search 检索]…" + string(runes[len(runes)-tail:])
}

func itoaRunes(n int) string {
	if n <= 0 {
		return "0"
	}
	digits := []byte{}
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}
