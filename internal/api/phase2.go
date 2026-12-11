package api

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/X9st/TianFaSRC/internal/agent"
	"github.com/X9st/TianFaSRC/internal/llm"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5/pgconn"
)

type phase2API struct {
	phase1API
	profiles llm.Store
}

func (api phase2API) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/llm-profiles", api.listProfiles)
	mux.HandleFunc("POST /api/v1/llm-profiles", api.createProfile)
	mux.HandleFunc("GET /api/v1/llm-profiles/{id}", api.getProfile)
	mux.HandleFunc("PATCH /api/v1/llm-profiles/{id}", api.updateProfile)
	mux.HandleFunc("DELETE /api/v1/llm-profiles/{id}", api.deleteProfile)
	mux.HandleFunc("POST /api/v1/llm-profiles/{id}/test", api.testProfile)
	mux.HandleFunc("GET /api/v1/llm-default-chain", api.getDefaultChain)
	mux.HandleFunc("PUT /api/v1/llm-default-chain", api.setDefaultChain)
	mux.HandleFunc("GET /api/v1/tasks/{id}/llm-chain", api.getTaskChain)
	mux.HandleFunc("PUT /api/v1/tasks/{id}/llm-chain", api.setTaskChain)
	mux.HandleFunc("GET /api/v1/tasks/{id}/agent-routes/{role}", api.getAgentRoute)
	mux.HandleFunc("PUT /api/v1/tasks/{id}/agent-routes/{role}", api.setAgentRoute)
	mux.HandleFunc("GET /api/v1/tasks/{id}/intents", api.listIntents)
	mux.HandleFunc("GET /api/v1/tasks/{id}/agent-runs", api.listRuns)
	mux.HandleFunc("GET /api/v1/tasks/{id}/usage", api.taskUsage)
	mux.HandleFunc("GET /api/v1/agent-runs/{id}", api.getRun)
	mux.HandleFunc("GET /api/v1/agent-prompts/{role}", api.getPrompt)
	mux.HandleFunc("PUT /api/v1/agent-prompts/{role}", api.updatePrompt)
	mux.HandleFunc("POST /api/v1/agent-prompts/{action}", api.applyDefaultPrompt)
	mux.HandleFunc("POST /api/v1/task-drafts", api.parseTaskDraft)
}

// parseTaskDraft turns pasted intake text (URL, curl, HTTP packet, paragraph of
// requirements) into form fields. Scope values are re-validated with the same
// normalizer the create form uses: the model may only propose, the server
// decides what a legal authorization entry is.
func (api phase2API) parseTaskDraft(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator")
	if !ok {
		return
	}
	var input struct {
		Raw string `json:"raw"`
	}
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	// Reject short input here: DraftTask also guards it, but llm.ErrInvalid maps
	// to "模型输出无效", which would blame the model for the operator's typo.
	if n := utf8.RuneCountInString(strings.TrimSpace(input.Raw)); n < 4 {
		writeProblem(w, r, 400, "invalid-input", "输入过短", "请至少粘贴 4 个字符的目标地址或需求描述")
		return
	}
	draft, err := api.profiles.DraftTask(r.Context(), user.OrganizationID, user.ID, input.Raw)
	if err != nil {
		apiError(w, r, err)
		return
	}
	entries := make([]task.ScopeEntry, 0, len(draft.Scope))
	for _, entry := range draft.Scope {
		normalized, err := task.NormalizeScope(task.ScopeEntryInput{
			Effect: entry.Effect, Kind: entry.Kind, Value: entry.Value, Ports: entry.Ports,
		})
		if err != nil {
			draft.Notes = append(draft.Notes, "已忽略无法规范的授权条目："+entry.Value)
			if len(draft.Notes) > 5 {
				draft.Notes = draft.Notes[:5]
			}
			continue
		}
		entries = append(entries, normalized)
	}
	writeData(w, r, 200, map[string]any{
		"title": draft.Title, "description": draft.Description,
		"scope": entries, "constraints": draft.Constraints,
		"policy_mode": draft.PolicyMode, "worker_limit": draft.WorkerLimit,
		"notes": draft.Notes,
	})
}

// taskUsage reports what the run actually consumed. The benchmark reads this
// instead of trusting a runner's own accounting: allocated vs used tokens,
// model rounds and tool calls all come from worker_run_budgets.
func (api phase2API) taskUsage(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	taskID := r.PathValue("id")
	if _, err := api.tasks.Get(r.Context(), user.OrganizationID, taskID); err != nil {
		apiError(w, r, err)
		return
	}
	runs, err := agent.ListWorkerBudgets(r.Context(), api.auth.Pool, user.OrganizationID, taskID)
	if err != nil {
		apiError(w, r, err)
		return
	}
	var toolCalls int
	if err := api.auth.Pool.QueryRow(r.Context(), `SELECT count(*) FROM tool_calls WHERE task_id=$1 AND organization_id=$2`, taskID, user.OrganizationID).Scan(&toolCalls); err != nil {
		apiError(w, r, err)
		return
	}
	totals := map[string]int64{"runs": int64(len(runs)), "tool_calls": int64(toolCalls)}
	for _, run := range runs {
		totals["model_rounds_used"] += int64(run.ModelRoundsUsed)
		totals["tool_calls_used"] += int64(run.ToolCallsUsed)
		totals["input_tokens"] += run.InputTokensUsed
		totals["output_tokens"] += run.OutputTokensUsed
		totals["allocated_tokens"] += int64(run.MaxTokens)
		totals["allocated_seconds"] += int64(run.MaxSeconds)
	}
	// Token totals come from the call ledger, not from worker run budgets: every
	// role (planner, decomposer, advisory) spends tokens, and the gateway reports
	// cache hits per call. Summing attempts makes the header match what was
	// actually billed, including the cached share.
	var inputTokens, outputTokens, cachedTokens int64
	if err := api.auth.Pool.QueryRow(r.Context(), `SELECT coalesce(sum(a.input_tokens),0),coalesce(sum(a.output_tokens),0),coalesce(sum(a.cache_read_tokens),0)
FROM llm_attempts a JOIN agent_runs r ON r.id=a.run_id WHERE r.task_id=$1`, taskID).Scan(&inputTokens, &outputTokens, &cachedTokens); err != nil {
		apiError(w, r, err)
		return
	}
	totals["input_tokens"] = inputTokens
	totals["output_tokens"] = outputTokens
	totals["cached_tokens"] = cachedTokens
	totals["tokens"] = inputTokens + outputTokens
	writeData(w, r, 200, map[string]any{"task_id": taskID, "runs": runs, "totals": totals})
}

func phase2Error(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, llm.ErrInvalid) {
		writeProblem(w, r, 422, "invalid-profile", "配置无效", "请检查格式、模型、地址、额度；角色 Profile 必须属于任务主备链")
		return
	}
	if errors.Is(err, llm.ErrCredentialRequired) {
		writeProblem(w, r, 422, "credential-required", "需要新凭据", "更换服务主机时请重新填写 API Key")
		return
	}
	if errors.Is(err, llm.ErrNotFound) {
		writeProblem(w, r, 404, "not-found", "资源不存在", "找不到请求的配置")
		return
	}
	if errors.Is(err, llm.ErrConflict) {
		writeProblem(w, r, 409, "profile-in-use", "配置正在使用", "此配置已被主备链、任务或历史运行引用；可以先停用")
		return
	}
	var pgerr *pgconn.PgError
	if errors.As(err, &pgerr) && pgerr.Code == "23505" {
		writeProblem(w, r, 409, "duplicate", "名称已存在", "请使用不同的配置名称")
		return
	}
	apiError(w, r, err)
}

func (api phase2API) listProfiles(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	items, err := api.profiles.List(r.Context(), user.OrganizationID)
	if err != nil {
		phase2Error(w, r, err)
		return
	}
	writeData(w, r, 200, items)
}
func (api phase2API) getProfile(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	item, err := api.profiles.Get(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		phase2Error(w, r, err)
		return
	}
	writeData(w, r, 200, item)
}
func (api phase2API) createProfile(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin")
	if !ok {
		return
	}
	var input llm.CreateInput
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	item, err := api.profiles.Create(r.Context(), user.OrganizationID, user.ID, input)
	if err != nil {
		phase2Error(w, r, err)
		return
	}
	writeData(w, r, 201, item)
}
func (api phase2API) updateProfile(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin")
	if !ok {
		return
	}
	var input llm.PatchInput
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	item, err := api.profiles.Update(r.Context(), user.OrganizationID, user.ID, r.PathValue("id"), input)
	if err != nil {
		phase2Error(w, r, err)
		return
	}
	writeData(w, r, 200, item)
}
func (api phase2API) testProfile(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin")
	if !ok {
		return
	}
	result, err := api.profiles.Test(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, result)
}

func (api phase2API) deleteProfile(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin")
	if !ok {
		return
	}
	if err := api.profiles.Delete(r.Context(), user.OrganizationID, user.ID, r.PathValue("id")); err != nil {
		phase2Error(w, r, err)
		return
	}
	w.WriteHeader(204)
}

type chainInput struct {
	Profiles []string `json:"profiles"`
}

func (api phase2API) getDefaultChain(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	ids, err := api.profiles.GetDefaultChain(r.Context(), user.OrganizationID)
	if err != nil {
		phase2Error(w, r, err)
		return
	}
	writeData(w, r, 200, chainInput{Profiles: ids})
}
func (api phase2API) setDefaultChain(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin")
	if !ok {
		return
	}
	var input chainInput
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	if err := api.profiles.SetDefaultChain(r.Context(), user.OrganizationID, user.ID, input.Profiles); err != nil {
		phase2Error(w, r, err)
		return
	}
	writeData(w, r, 200, input)
}
func (api phase2API) getTaskChain(w http.ResponseWriter, r *http.Request) {
	api.readTaskChain(w, r, "")
}
func (api phase2API) getAgentRoute(w http.ResponseWriter, r *http.Request) {
	api.readTaskChain(w, r, r.PathValue("role"))
}
func (api phase2API) readTaskChain(w http.ResponseWriter, r *http.Request, role string) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	ids, err := api.profiles.GetTaskChain(r.Context(), user.OrganizationID, r.PathValue("id"), role)
	if err != nil {
		phase2Error(w, r, err)
		return
	}
	writeData(w, r, 200, chainInput{Profiles: ids})
}
func (api phase2API) setTaskChain(w http.ResponseWriter, r *http.Request) {
	api.writeTaskChain(w, r, "")
}
func (api phase2API) setAgentRoute(w http.ResponseWriter, r *http.Request) {
	api.writeTaskChain(w, r, r.PathValue("role"))
}
func (api phase2API) writeTaskChain(w http.ResponseWriter, r *http.Request, role string) {
	user, _, ok := api.principal(w, r, "admin", "operator")
	if !ok {
		return
	}
	var input chainInput
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	if err := api.profiles.SetTaskChain(r.Context(), user.OrganizationID, user.ID, r.PathValue("id"), role, input.Profiles); err != nil {
		phase2Error(w, r, err)
		return
	}
	writeData(w, r, 200, input)
}

func (api phase2API) listIntents(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	items, err := api.engine.ListIntents(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		phase2Error(w, r, err)
		return
	}
	writeData(w, r, 200, items)
}
func (api phase2API) listRuns(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	items, err := api.engine.ListRuns(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		phase2Error(w, r, err)
		return
	}
	writeData(w, r, 200, items)
}

func (api phase2API) getRun(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	item, err := api.engine.GetRun(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		phase2Error(w, r, err)
		return
	}
	writeData(w, r, 200, item)
}
func (api phase2API) getPrompt(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin")
	if !ok {
		return
	}
	item, err := api.profiles.PromptState(r.Context(), user.OrganizationID, user.ID, r.PathValue("role"))
	if err != nil {
		phase2Error(w, r, err)
		return
	}
	writeData(w, r, 200, item)
}

// applyDefaultPrompt is the operator's explicit choice when a prompt has been
// customized: activate the shipped body as a new version.
func (api phase2API) applyDefaultPrompt(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin")
	if !ok {
		return
	}
	role := strings.TrimSuffix(r.PathValue("action"), ":apply-default")
	if role == r.PathValue("action") || !strings.Contains(r.PathValue("action"), ":apply-default") {
		writeProblem(w, r, 404, "route-not-found", "接口不存在", "未知 Prompt 操作")
		return
	}
	item, err := api.profiles.ApplyDefaultPrompt(r.Context(), user.OrganizationID, user.ID, role)
	if err != nil {
		phase2Error(w, r, err)
		return
	}
	writeData(w, r, 200, item)
}

func (api phase2API) updatePrompt(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin")
	if !ok {
		return
	}
	var input struct {
		Body string `json:"body"`
	}
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	item, err := api.profiles.UpdatePrompt(r.Context(), user.OrganizationID, user.ID, r.PathValue("role"), input.Body)
	if err != nil {
		phase2Error(w, r, err)
		return
	}
	writeData(w, r, 200, item)
}
