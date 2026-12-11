package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/llm"
)

type sideQuestionRecord struct {
	ID        string    `json:"id"`
	IntentID  string    `json:"intent_id,omitempty"`
	Question  string    `json:"question"`
	Answer    string    `json:"answer"`
	Model     string    `json:"model,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

func (api phase3API) listSideQuestions(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	taskID := r.PathValue("id")
	if _, err := api.tasks.Get(r.Context(), user.OrganizationID, taskID); err != nil {
		apiError(w, r, err)
		return
	}
	rows, err := api.tasks.Pool.Query(r.Context(), `SELECT id,payload,occurred_at FROM domain_events WHERE task_id=$1 AND organization_id=$2 AND event_type='side_question.answered' ORDER BY occurred_at DESC LIMIT 30`, taskID, user.OrganizationID)
	if err != nil {
		apiError(w, r, err)
		return
	}
	defer rows.Close()
	items := []sideQuestionRecord{}
	for rows.Next() {
		var id string
		var raw json.RawMessage
		var at time.Time
		if rows.Scan(&id, &raw, &at) != nil {
			continue
		}
		var p struct {
			IntentID string `json:"intent_id"`
			Question string `json:"question"`
			Answer   string `json:"answer"`
			Model    string `json:"model"`
		}
		if json.Unmarshal(raw, &p) == nil && p.Question != "" {
			items = append(items, sideQuestionRecord{
				ID:        id,
				IntentID:  p.IntentID,
				Question:  p.Question,
				Answer:    p.Answer,
				Model:     p.Model,
				CreatedAt: at,
			})
		}
	}
	// Reverse to chronological order for display.
	for i, j := 0, len(items)-1; i < j; i, j = i+1, j-1 {
		items[i], items[j] = items[j], items[i]
	}
	writeData(w, r, 200, items)
}

// askSideQuestion implements the isolated `/btw` side-channel query inspired by
// ARTEX: it reads an immutable snapshot of the task (and optional target intent)
// without writing to agent_messages, agent_runs, task_intents or tool budgets.
func (api phase3API) askSideQuestion(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	taskID := r.PathValue("id")
	detail, err := api.tasks.Get(r.Context(), user.OrganizationID, taskID)
	if err != nil {
		apiError(w, r, err)
		return
	}
	var input struct {
		Question string `json:"question"`
		IntentID string `json:"intent_id,omitempty"`
	}
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	q := strings.TrimSpace(input.Question)
	q = strings.TrimSpace(strings.TrimPrefix(q, "/btw"))
	if q == "" || len(q) > 4000 {
		writeProblem(w, r, 422, "invalid-question", "问题长度无效", "旁路提问不能为空且不超过 4000 字符")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()

	snapshot := map[string]any{
		"task_title":       detail.Task.Title,
		"task_status":      detail.Task.Status,
		"task_description": detail.Task.Description,
		"goals":            detail.Goals,
		"scope":            detail.Scope,
	}

	// Collect recent exploration facts & findings (read-only).
	facts := []map[string]any{}
	if fRows, fErr := api.tasks.Pool.Query(ctx, `SELECT kind,state,summary,left(coalesce(detail,''),300) FROM exploration_nodes WHERE task_id=$1 ORDER BY created_at DESC LIMIT 25`, taskID); fErr == nil {
		for fRows.Next() {
			var kind, state, summary, d string
			if fRows.Scan(&kind, &state, &summary, &d) == nil {
				facts = append(facts, map[string]any{"kind": kind, "state": state, "summary": summary, "detail": d})
			}
		}
		fRows.Close()
	}
	snapshot["recent_graph_nodes"] = facts

	findings := []map[string]any{}
	if fnRows, fnErr := api.tasks.Pool.Query(ctx, `SELECT title,vulnerability_type,severity,status,coalesce(review_state,''),location FROM findings WHERE task_id=$1 AND organization_id=$2 ORDER BY created_at DESC LIMIT 15`, taskID, user.OrganizationID); fnErr == nil {
		for fnRows.Next() {
			var title, vtype, sev, st, rev, loc string
			if fnRows.Scan(&title, &vtype, &sev, &st, &rev, &loc) == nil {
				findings = append(findings, map[string]any{"title": title, "type": vtype, "severity": sev, "status": st, "review_state": rev, "location": loc})
			}
		}
		fnRows.Close()
	}
	snapshot["findings"] = findings

	if intentID := strings.TrimSpace(input.IntentID); intentID != "" {
		intentTranscript := []map[string]string{}
		if mRows, mErr := api.tasks.Pool.Query(ctx, `SELECT m.role,left(m.content,1200) FROM agent_messages m JOIN agent_runs ar ON ar.id=m.run_id WHERE ar.task_id=$1 AND ar.intent_id=$2 ORDER BY ar.started_at DESC, m.ordinal DESC LIMIT 12`, taskID, intentID); mErr == nil {
			for mRows.Next() {
				var role, content string
				if mRows.Scan(&role, &content) == nil {
					intentTranscript = append(intentTranscript, map[string]string{"role": role, "content": content})
				}
			}
			mRows.Close()
		}
		snapshot["focused_intent_id"] = intentID
		snapshot["focused_intent_recent_messages"] = intentTranscript
	}

	snapBytes, _ := json.Marshal(snapshot)
	profiles, pErr := api.scheduler.Engine.Profiles.ResolvedChain(ctx, user.OrganizationID, taskID, "planner")
	if pErr != nil || len(profiles) == 0 {
		writeProblem(w, r, 503, "model-unavailable", "模型不可用", "请先配置可用的模型主备链")
		return
	}
	ordered := llm.DefaultHealth.Order(profiles)
	var answerText, usedModel string
	var callErr error
	sysPrompt := "你是天罚安全工作台的「旁路分析助手（/btw）」。你只基于下方只读任务快照回答安全工程师的分析问题（如解读流量特征、分析某接口鉴权逻辑、评估下一步验证思路）。严格遵守：不编造未出现在快照中的证据，不执行任何外部操作，回答简明专业、直击技术重点。"
	msgs := []llm.Message{
		{Role: "system", Content: sysPrompt},
		{Role: "user", Content: "【当前任务只读快照】：\n" + string(snapBytes) + "\n\n【旁路问题】：\n" + q},
	}
	for _, prof := range ordered {
		cred, cErr := api.scheduler.Engine.Profiles.Credential(ctx, user.OrganizationID, prof.ID)
		if cErr != nil {
			continue
		}
		comp, err := api.scheduler.Engine.Router.Provider.Complete(ctx, prof, cred, msgs)
		if err == nil && strings.TrimSpace(comp.Text) != "" {
			llm.DefaultHealth.Pass(prof.ID)
			answerText = strings.TrimSpace(comp.Text)
			usedModel = prof.Model
			callErr = nil
			break
		}
		callErr = err
		llm.DefaultHealth.Trip(prof.ID, "side_question_error", false)
	}
	if answerText == "" {
		detailMsg := "模型未返回有效回答"
		if callErr != nil {
			detailMsg = callErr.Error()
		}
		writeProblem(w, r, 502, "model-error", "旁路提问调用失败", detailMsg)
		return
	}

	eventID := identity.NewID()
	now := time.Now().UTC()
	payload := map[string]any{
		"intent_id": strings.TrimSpace(input.IntentID),
		"question":  q,
		"answer":    answerText,
		"model":     usedModel,
	}
	_, _ = api.tasks.Pool.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload,occurred_at) VALUES($1,$2,$3,'side_question.answered',$4,$5)`,
		eventID, user.OrganizationID, taskID, payload, now)

	writeData(w, r, 200, sideQuestionRecord{
		ID:        eventID,
		IntentID:  strings.TrimSpace(input.IntentID),
		Question:  q,
		Answer:    answerText,
		Model:     usedModel,
		CreatedAt: now,
	})
}
