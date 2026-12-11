package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/X9st/TianFaSRC/internal/llm"
	"github.com/X9st/TianFaSRC/internal/policy"
	"github.com/X9st/TianFaSRC/internal/secret"
	"github.com/X9st/TianFaSRC/internal/tool"
)

// A run that hits its model-round budget used to end with only a fact count.
// The settlement round must still ask the model for one conclusion and record it
// in the run transcript, so the planner can tell "tried and saw X" from "silent".
func TestWorkerSettlementRoundRecordsConclusion(t *testing.T) {
	s, orgID, taskID, intentID := schedulerFixture(t)
	ctx := context.Background()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("settlement target body"))
	}))
	defer target.Close()
	port, _ := strconv.Atoi(strings.Split(target.URL, ":")[2])
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE task_scopes SET kind='ip',value='127.0.0.1',normalized_value='127.0.0.1',ports=ARRAY[$2]::int[] WHERE task_id=$1`, taskID, port); err != nil {
		t.Fatal(err)
	}
	var modelCalls atomic.Int32
	var sawSettlement atomic.Bool
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Messages []llm.Message `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			return
		}
		text := fmt.Sprintf(`{"tool_calls":[{"name":"http.read","input":{"url":%q}}]}`, target.URL+"/probe")
		if modelCalls.Add(1) > 1 {
			var seen strings.Builder
			for _, message := range payload.Messages {
				seen.WriteString(message.Content)
				seen.WriteString("\n")
			}
			if !strings.Contains(seen.String(), "预算已耗尽") {
				t.Error("settlement round did not receive the wrap-up instruction")
			}
			sawSettlement.Store(true)
			text = `{"summary":"已确认目标返回固定正文，未完成进一步验证"}`
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": text}}}, "usage": map[string]any{"prompt_tokens": 20, "completion_tokens": 10}})
	}))
	defer model.Close()

	secured, err := secret.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.Engine.Profiles = llm.Store{Pool: s.Engine.Pool, Secrets: secured}
	s.Engine.Router = llm.Router{Store: s.Engine.Profiles}
	var actorID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT created_by FROM tasks WHERE id=$1`, taskID).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	enabled, stream := true, false
	profile, err := s.Engine.Profiles.Create(ctx, orgID, actorID, llm.CreateInput{Name: "settlement worker", Format: "openai-chat", BaseURL: model.URL + "/v1", Model: "fake", Credential: llm.CredentialWrite{SecretValue: "local-test"}, Enabled: &enabled, Stream: &stream, ContextWindow: 8192, MaxOutputTokens: 512, RatePerSecond: 100, RatePerMinute: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Engine.Profiles.SetDefaultChain(ctx, orgID, actorID, []string{profile.ID}); err != nil {
		t.Fatal(err)
	}
	s.Tools = &tool.Dispatcher{Pool: s.Engine.Pool, DataDir: t.TempDir(), Enforcer: policy.Enforcer{TestOnlyAllowPrivate: true}}

	claim, ok, err := s.ClaimWorker(ctx)
	if err != nil || !ok {
		t.Fatalf("claim=%v err=%v", ok, err)
	}
	// One model round only: the second main-loop call is rejected, which is the
	// exact path the settlement round has to recover from. The allowance is set
	// on the run, not the intent, because Claim raises every budget to the server
	// floor.
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE worker_run_budgets SET max_model_rounds=1,max_tool_calls=4,max_seconds=90 WHERE run_id=$1`, claim.RunID); err != nil {
		t.Fatal(err)
	}
	if err := s.RunWorker(ctx, claim); err != nil {
		t.Fatal(err)
	}
	var dbgStatus, dbgReason string
	_ = s.Engine.Pool.QueryRow(ctx, `SELECT status,coalesce(blocking_reason,'') FROM task_intents WHERE id=$1`, intentID).Scan(&dbgStatus, &dbgReason)
	if modelCalls.Load() != 2 || !sawSettlement.Load() {
		t.Fatalf("model calls=%d settlement=%v intent=%s reason=%s", modelCalls.Load(), sawSettlement.Load(), dbgStatus, dbgReason)
	}
	var status, reason string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT status,coalesce(blocking_reason,'') FROM task_intents WHERE id=$1`, intentID).Scan(&status, &reason); err != nil {
		t.Fatal(err)
	}
	if status != "exhausted" || !(strings.Contains(reason, "时长") || strings.Contains(reason, "预算")) {
		t.Fatalf("intent=%s reason=%s", status, reason)
	}
	var transcript string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT content FROM agent_messages WHERE run_id=$1 AND role='assistant' ORDER BY ordinal DESC LIMIT 1`, claim.RunID).Scan(&transcript); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(transcript, "已确认目标返回固定正文") {
		t.Fatalf("settlement summary not persisted: %s", transcript)
	}
}

// The wrap-up must not become a second attack surface: only finding.report and
// asset.upsert are executed, everything else is ignored.
func TestSettlementRoundIgnoresProbingTools(t *testing.T) {
	s, orgID, taskID, intentID := schedulerFixture(t)
	ctx := context.Background()
	var modelCalls, probeHits atomic.Int32
	probe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		probeHits.Add(1)
	}))
	defer probe.Close()
	port, _ := strconv.Atoi(strings.Split(probe.URL, ":")[2])
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE task_scopes SET kind='ip',value='127.0.0.1',normalized_value='127.0.0.1',ports=ARRAY[$2]::int[] WHERE task_id=$1`, taskID, port); err != nil {
		t.Fatal(err)
	}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		text := `{"summary":"没有可写回的结论"}`
		if modelCalls.Add(1) == 1 {
			// Settlement is not active yet; ask for one harmless tool call so the
			// run consumes its only model round.
			text = fmt.Sprintf(`{"tool_calls":[{"name":"http.read","input":{"url":%q}}]}`, probe.URL)
		} else {
			// This is the settlement round: asking for http.read must be ignored.
			text = fmt.Sprintf(`{"tool_calls":[{"name":"http.read","input":{"url":%q}}],"summary":"收尾未执行探测"}`, probe.URL+"/again")
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": text}}}, "usage": map[string]any{"prompt_tokens": 20, "completion_tokens": 10}})
	}))
	defer model.Close()
	secured, err := secret.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s.Engine.Profiles = llm.Store{Pool: s.Engine.Pool, Secrets: secured}
	s.Engine.Router = llm.Router{Store: s.Engine.Profiles}
	var actorID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT created_by FROM tasks WHERE id=$1`, taskID).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	enabled, stream := true, false
	profile, err := s.Engine.Profiles.Create(ctx, orgID, actorID, llm.CreateInput{Name: "settlement guard", Format: "openai-chat", BaseURL: model.URL + "/v1", Model: "fake", Credential: llm.CredentialWrite{SecretValue: "local-test"}, Enabled: &enabled, Stream: &stream, ContextWindow: 8192, MaxOutputTokens: 512, RatePerSecond: 100, RatePerMinute: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Engine.Profiles.SetDefaultChain(ctx, orgID, actorID, []string{profile.ID}); err != nil {
		t.Fatal(err)
	}
	s.Tools = &tool.Dispatcher{Pool: s.Engine.Pool, DataDir: t.TempDir(), Enforcer: policy.Enforcer{TestOnlyAllowPrivate: true}}
	claim, ok, err := s.ClaimWorker(ctx)
	if err != nil || !ok {
		t.Fatalf("claim=%v err=%v", ok, err)
	}
	// One model round only: the second main-loop call is rejected, which is the
	// exact path the settlement round has to recover from. The allowance is set
	// on the run, not the intent, because Claim raises every budget to the server
	// floor.
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE worker_run_budgets SET max_model_rounds=1,max_tool_calls=4,max_seconds=90 WHERE run_id=$1`, claim.RunID); err != nil {
		t.Fatal(err)
	}
	if err := s.RunWorker(ctx, claim); err != nil {
		t.Fatal(err)
	}
	if probeHits.Load() != 1 {
		t.Fatalf("settlement executed a probing tool: hits=%d", probeHits.Load())
	}
	var facts int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM exploration_nodes WHERE task_id=$1 AND source_intent_id=$2 AND kind='fact'`, taskID, intentID).Scan(&facts); err != nil {
		t.Fatal(err)
	}
	if facts != 1 {
		t.Fatalf("facts=%d, want only the pre-settlement observation", facts)
	}
}
