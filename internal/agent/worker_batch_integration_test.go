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

// A model may batch several requests in one decision. Every real observation
// must survive as its own Fact instead of collapsing into the last response.
func TestWorkerBatchToolCallsRecordEveryFact(t *testing.T) {
	s, orgID, taskID, intentID := schedulerFixture(t)
	ctx := context.Background()
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		_, _ = w.Write([]byte("batch target " + r.URL.Path))
	}))
	defer target.Close()
	port, _ := strconv.Atoi(strings.Split(target.URL, ":")[2])
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE task_scopes SET kind='ip',value='127.0.0.1',normalized_value='127.0.0.1',ports=ARRAY[$2]::int[] WHERE task_id=$1`, taskID, port); err != nil {
		t.Fatal(err)
	}
	var modelCalls atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Messages []llm.Message `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			return
		}
		text := fmt.Sprintf(`{"tool_calls":[{"name":"http.read","input":{"url":%q}},{"name":"http.read","input":{"url":%q}}]}`, target.URL+"/one", target.URL+"/two")
		if modelCalls.Add(1) == 2 {
			var seen strings.Builder
			for _, message := range payload.Messages {
				seen.WriteString(message.Content)
				seen.WriteString("\n")
			}
			if !strings.Contains(seen.String(), "/one") || !strings.Contains(seen.String(), "/two") {
				t.Error("model did not receive both tool observations")
			}
			text = `{"summary":"两条真实观察均已记录"}`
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
	profile, err := s.Engine.Profiles.Create(ctx, orgID, actorID, llm.CreateInput{Name: "batch worker", Format: "openai-chat", BaseURL: model.URL + "/v1", Model: "fake", Credential: llm.CredentialWrite{SecretValue: "local-test"}, Enabled: &enabled, Stream: &stream, ContextWindow: 8192, MaxOutputTokens: 512, RatePerSecond: 100, RatePerMinute: 1000})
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
	if err := s.RunWorker(ctx, claim); err != nil {
		t.Fatal(err)
	}
	if targetHits.Load() != 2 || modelCalls.Load() != 2 {
		t.Fatalf("target=%d model=%d", targetHits.Load(), modelCalls.Load())
	}
	var facts, calls int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM exploration_nodes WHERE task_id=$1 AND source_intent_id=$2 AND kind='fact' AND state='confirmed' AND tool_call_id IS NOT NULL`, taskID, intentID).Scan(&facts); err != nil {
		t.Fatal(err)
	}
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM tool_calls WHERE task_id=$1 AND status='succeeded'`, taskID).Scan(&calls); err != nil {
		t.Fatal(err)
	}
	if facts != 2 || calls != 2 {
		t.Fatalf("facts=%d calls=%d", facts, calls)
	}
	var intentStatus string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT status FROM task_intents WHERE id=$1`, intentID).Scan(&intentStatus); err != nil || intentStatus != "done" {
		t.Fatalf("intent=%s err=%v", intentStatus, err)
	}
}
