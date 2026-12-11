package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/business"
	"github.com/X9st/TianFaSRC/internal/capability"
	"github.com/X9st/TianFaSRC/internal/experience"
	"github.com/X9st/TianFaSRC/internal/finding"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/recordproxy"
	"github.com/X9st/TianFaSRC/internal/report"
	"github.com/X9st/TianFaSRC/internal/retest"
	"github.com/X9st/TianFaSRC/internal/review"
	"github.com/X9st/TianFaSRC/internal/strategy"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/X9st/TianFaSRC/internal/traffic"
)

type phase5API struct {
	phase1API
	caCertificate []byte
}

func newID() string { return identity.NewID() }

func (api phase5API) trafficStore() traffic.Store {
	return traffic.Store{Pool: api.tasks.Pool, Blobs: blob.Store{Root: api.scheduler.Tools.DataDir}}
}
func (api phase5API) findingStore() finding.Store {
	return finding.Store{Pool: api.tasks.Pool, Blobs: blob.Store{Root: api.scheduler.Tools.DataDir}}
}
func (api phase5API) reportStore() report.Store {
	return report.Store{Pool: api.tasks.Pool, Blobs: blob.Store{Root: api.scheduler.Tools.DataDir}}
}

func (api phase5API) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/traffic", api.listTraffic)
	mux.HandleFunc("GET /api/v1/browser-observations", api.listBrowserObservations)
	mux.HandleFunc("GET /api/v1/traffic/{id}", api.getTraffic)
	mux.HandleFunc("GET /api/v1/traffic/{id}/body", api.trafficBody)
	mux.HandleFunc("DELETE /api/v1/traffic/{id}", api.deleteTraffic)
	mux.HandleFunc("POST /api/v1/traffic/batch-delete", api.batchDeleteTraffic)
	mux.HandleFunc("GET /api/v1/findings", api.listFindings)
	mux.HandleFunc("POST /api/v1/findings", api.createFinding)
	mux.HandleFunc("GET /api/v1/findings/{id}", api.getFinding)
	mux.HandleFunc("POST /api/v1/findings/{action}", api.findingAction)
	mux.HandleFunc("GET /api/v1/findings/{id}/evidence", api.listEvidence)
	mux.HandleFunc("GET /api/v1/findings/{id}/artifacts", api.listArtifacts)
	mux.HandleFunc("POST /api/v1/findings/{id}/artifacts", api.bindArtifact)
	mux.HandleFunc("GET /api/v1/artifacts/{id}/body", api.artifactBody)
	mux.HandleFunc("POST /api/v1/findings/{id}/evidence", api.bindEvidence)
	mux.HandleFunc("GET /api/v1/findings/{id}/source-quotes", api.listSourceQuotes)
	mux.HandleFunc("POST /api/v1/findings/{id}/source-quotes", api.bindSourceQuote)
	mux.HandleFunc("GET /api/v1/evidence-bindings/{id}/body", api.evidenceBody)
	mux.HandleFunc("DELETE /api/v1/evidence-bindings/{id}", api.unbindEvidence)
	mux.HandleFunc("PATCH /api/v1/evidence-bindings/{id}", api.updateEvidenceBinding)
	mux.HandleFunc("PUT /api/v1/findings/{id}/evidence-order", api.reorderEvidence)
	mux.HandleFunc("GET /api/v1/tasks/{id}/report", api.getReport)
	mux.HandleFunc("PUT /api/v1/tasks/{id}/report", api.updateReport)
	mux.HandleFunc("GET /api/v1/tasks/{id}/export", api.exportReport)
	mux.HandleFunc("GET /api/v1/tasks/{id}/finding-reviews", api.listFindingReviews)
	mux.HandleFunc("GET /api/v1/tasks/{id}/capabilities", api.listCapabilities)
	mux.HandleFunc("GET /api/v1/tasks/{id}/strategy-reviews", api.listStrategyReviews)
	mux.HandleFunc("GET /api/v1/tasks/{id}/scenarios", api.listScenarios)
	mux.HandleFunc("GET /api/v1/tasks/{id}/fact-revisions", api.listFactRevisions)
	mux.HandleFunc("GET /api/v1/tasks/{id}/scores", api.listScores)
	mux.HandleFunc("POST /api/v1/tasks/{id}/scores", api.refreshScores)
	mux.HandleFunc("GET /api/v1/experiences", api.listExperiences)
	mux.HandleFunc("PUT /api/v1/experiences/{id}", api.toggleExperience)
	mux.HandleFunc("POST /api/v1/tasks/{id}/scenarios", api.saveScenario)
	mux.HandleFunc("POST /api/v1/findings/{id}/review", api.createFindingReview)
	mux.HandleFunc("GET /api/v1/findings/{id}/retests", api.listRetests)
	mux.HandleFunc("POST /api/v1/findings/{id}/retests", api.createRetest)
	mux.HandleFunc("GET /api/v1/retests/{id}", api.getRetest)
	mux.HandleFunc("POST /api/v1/retests/{action}", api.retestAction)
	mux.HandleFunc("POST /api/v1/tasks/{id}/proxy-token", api.issueProxyToken)
	mux.HandleFunc("GET /api/v1/proxy/ca", api.downloadCA)
}

func (api phase5API) listTraffic(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	status, err := strconv.Atoi(query.Get("status_code"))
	if query.Get("status_code") != "" && err != nil {
		apiError(w, r, task.ErrInvalid)
		return
	}
	limit, err := strconv.Atoi(query.Get("limit"))
	if query.Get("limit") != "" && err != nil {
		apiError(w, r, task.ErrInvalid)
		return
	}
	filter := traffic.Filter{TaskID: query.Get("task_id"), Host: query.Get("host"), Path: query.Get("path"), BodyKeyword: query.Get("body_keyword"), StatusCode: status, Cursor: query.Get("cursor"), Limit: limit}
	if query.Get("after") != "" {
		value, err := time.Parse(time.RFC3339, query.Get("after"))
		if err != nil {
			apiError(w, r, task.ErrInvalid)
			return
		}
		filter.After = &value
	}
	if query.Get("before") != "" {
		value, err := time.Parse(time.RFC3339, query.Get("before"))
		if err != nil {
			apiError(w, r, task.ErrInvalid)
			return
		}
		filter.Before = &value
	}
	if query.Get("min_response_bytes") != "" {
		value, err := strconv.ParseInt(query.Get("min_response_bytes"), 10, 64)
		if err != nil || value < 0 {
			apiError(w, r, task.ErrInvalid)
			return
		}
		filter.MinResponseBytes = value
	}
	if query.Get("max_response_bytes") != "" {
		value, err := strconv.ParseInt(query.Get("max_response_bytes"), 10, 64)
		if err != nil || value < 0 {
			apiError(w, r, task.ErrInvalid)
			return
		}
		filter.MaxResponseBytes = value
	}
	items, err := api.trafficStore().List(r.Context(), user.OrganizationID, filter)
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, items)
}

func (api phase5API) getTraffic(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	reveal := r.URL.Query().Get("reveal") == "1"
	if reveal && user.Role != "reviewer" && user.Role != "admin" {
		writeProblem(w, r, 403, "forbidden", "权限不足", "查看原始敏感 Header 需要 Reviewer 或 Admin 角色")
		return
	}
	item, err := api.trafficStore().Get(r.Context(), user.OrganizationID, r.PathValue("id"), reveal)
	if err != nil {
		apiError(w, r, err)
		return
	}
	if reveal {
		if _, err := api.tasks.Pool.Exec(r.Context(), `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id) VALUES($1,$2,$3,'traffic.revealed','traffic',$4)`, newID(), user.OrganizationID, user.ID, item.ID); err != nil {
			apiError(w, r, err)
			return
		}
	}
	writeData(w, r, 200, item)
}

func (api phase5API) trafficBody(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "reviewer", "admin")
	if !ok {
		return
	}
	part := r.URL.Query().Get("part")
	data, err := api.trafficStore().ReadBody(r.Context(), user.OrganizationID, r.PathValue("id"), part)
	if err != nil {
		apiError(w, r, err)
		return
	}
	if _, err := api.tasks.Pool.Exec(r.Context(), `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id,detail) VALUES($1,$2,$3,'traffic.body_read','traffic',$4,$5)`, newID(), user.OrganizationID, user.ID, r.PathValue("id"), map[string]any{"part": part}); err != nil {
		apiError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	_, _ = w.Write(data)
}

func (api phase5API) deleteTraffic(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator")
	if !ok {
		return
	}
	if err := api.trafficStore().Delete(r.Context(), user.OrganizationID, r.PathValue("id"), user.ID); err != nil {
		apiError(w, r, err)
		return
	}
	w.WriteHeader(204)
}

func (api phase5API) batchDeleteTraffic(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator")
	if !ok {
		return
	}
	var input struct {
		IDs    []string `json:"ids"`
		TaskID string   `json:"task_id"`
	}
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	deleted, err := api.trafficStore().DeleteBatch(r.Context(), user.OrganizationID, user.ID, input.IDs, input.TaskID)
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, map[string]int{"deleted": deleted})
}

func (api phase5API) listFindings(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	items, err := api.findingStore().List(r.Context(), user.OrganizationID, r.URL.Query().Get("task_id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, items)
}
func (api phase5API) getFinding(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	item, err := api.findingStore().Get(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, item)
}
func (api phase5API) createFinding(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator")
	if !ok {
		return
	}
	var input finding.Input
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	item, err := api.findingStore().Create(r.Context(), user.OrganizationID, user.ID, input)
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 201, item)
}
func (api phase5API) findingAction(w http.ResponseWriter, r *http.Request) {
	value := r.PathValue("action")
	if !strings.HasSuffix(value, ":confirm") {
		writeProblem(w, r, 404, "route-not-found", "接口不存在", "未知 Finding 操作")
		return
	}
	user, _, ok := api.principal(w, r, "admin", "reviewer")
	if !ok {
		return
	}
	var input struct {
		Version int64 `json:"version"`
	}
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	item, err := api.findingStore().Confirm(r.Context(), user.OrganizationID, user.ID, strings.TrimSuffix(value, ":confirm"), input.Version)
	if errors.Is(err, finding.ErrVersionConflict) {
		writeProblem(w, r, 409, "version-conflict", "版本冲突", err.Error())
		return
	}
	if err != nil {
		apiError(w, r, err)
		return
	}
	_, _ = (experience.Store{Pool: api.tasks.Pool}).Propose(r.Context(), user.OrganizationID, item.TaskID, item.ID)
	writeData(w, r, 200, item)
}
func (api phase5API) listEvidence(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	items, err := api.findingStore().Evidence(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, items)
}
func (api phase5API) listArtifacts(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	items, err := api.findingStore().Artifacts(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, items)
}

func (api phase5API) bindArtifact(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator", "reviewer")
	if !ok {
		return
	}
	var input finding.ArtifactInput
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 422, "invalid", "请求无效", err.Error())
		return
	}
	item, err := api.findingStore().BindArtifact(r.Context(), user.OrganizationID, user.ID, r.PathValue("id"), input)
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 201, item)
}

func (api phase5API) artifactBody(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	content, item, err := api.findingStore().ReadArtifact(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	w.Header().Set("Content-Type", item.MediaType)
	w.Header().Set("Content-Disposition", `attachment; filename="`+item.Kind+`-`+item.ID+`.bin"`)
	w.Header().Set("X-Content-SHA256", item.SHA256)
	w.WriteHeader(200)
	_, _ = w.Write(content)
}
func (api phase5API) bindEvidence(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator", "reviewer")
	if !ok {
		return
	}
	var input struct {
		TrafficID            string `json:"traffic_id"`
		BrowserObservationID string `json:"browser_observation_id"`
		Manual               *struct {
			Method   string `json:"method"`
			URL      string `json:"url"`
			Status   int    `json:"status"`
			Title    string `json:"title"`
			Request  string `json:"request"`
			Response string `json:"response"`
		} `json:"manual"`
		Role string `json:"role"`
		Note string `json:"note"`
	}
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	if input.Manual == nil && (input.TrafficID == "") == (input.BrowserObservationID == "") {
		apiError(w, r, task.ErrInvalid)
		return
	}
	var item finding.Evidence
	var err error
	if input.Manual != nil {
		item, err = api.findingStore().BindManual(r.Context(), user.OrganizationID, user.ID, r.PathValue("id"), input.Role, input.Note, finding.ManualEvidence{
			Method:   input.Manual.Method,
			URL:      input.Manual.URL,
			Status:   input.Manual.Status,
			Title:    input.Manual.Title,
			Request:  input.Manual.Request,
			Response: input.Manual.Response,
		})
	} else if input.TrafficID != "" {
		item, err = api.findingStore().BindTraffic(r.Context(), user.OrganizationID, user.ID, r.PathValue("id"), input.TrafficID, input.Role, input.Note)
	} else {
		item, err = api.findingStore().BindBrowser(r.Context(), user.OrganizationID, user.ID, r.PathValue("id"), input.BrowserObservationID, input.Role, input.Note)
	}
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 201, item)
}

func (api phase5API) listBrowserObservations(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	taskID := r.URL.Query().Get("task_id")
	if taskID == "" {
		apiError(w, r, task.ErrInvalid)
		return
	}
	if _, err := api.tasks.Get(r.Context(), user.OrganizationID, taskID); err != nil {
		apiError(w, r, err)
		return
	}
	items, err := api.findingStore().BrowserObservations(r.Context(), user.OrganizationID, taskID)
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, items)
}
func (api phase5API) evidenceBody(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "reviewer", "admin")
	if !ok {
		return
	}
	part := r.URL.Query().Get("part")
	data, err := api.findingStore().ReadEvidence(r.Context(), user.OrganizationID, r.PathValue("id"), part)
	if err != nil {
		apiError(w, r, err)
		return
	}
	if _, err := api.tasks.Pool.Exec(r.Context(), `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id,detail) VALUES($1,$2,$3,'evidence.body_read','evidence_binding',$4,$5)`, newID(), user.OrganizationID, user.ID, r.PathValue("id"), map[string]any{"part": part}); err != nil {
		apiError(w, r, err)
		return
	}
	if part == "screenshot" {
		w.Header().Set("Content-Type", "image/png")
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	_, _ = w.Write(data)
}
func (api phase5API) unbindEvidence(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "reviewer")
	if !ok {
		return
	}
	if err := api.findingStore().Unbind(r.Context(), user.OrganizationID, user.ID, r.PathValue("id")); err != nil {
		apiError(w, r, err)
		return
	}
	w.WriteHeader(204)
}

func (api phase5API) updateEvidenceBinding(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "reviewer")
	if !ok {
		return
	}
	var input struct {
		Role string `json:"role"`
		Note string `json:"note"`
	}
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	item, err := api.findingStore().UpdateBinding(r.Context(), user.OrganizationID, user.ID, r.PathValue("id"), input.Role, input.Note)
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, item)
}

func (api phase5API) reorderEvidence(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "reviewer")
	if !ok {
		return
	}
	var input struct {
		BindingIDs []string `json:"binding_ids"`
	}
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	items, err := api.findingStore().Reorder(r.Context(), user.OrganizationID, user.ID, r.PathValue("id"), input.BindingIDs)
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, items)
}

func (api phase5API) getReport(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	item, err := api.reportStore().Get(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, item)
}

func (api phase5API) updateReport(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "reviewer")
	if !ok {
		return
	}
	var input struct {
		Body            string `json:"body"`
		Version         int64  `json:"version"`
		EvidenceVersion int64  `json:"evidence_version"`
	}
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	item, err := api.reportStore().Update(r.Context(), user.OrganizationID, user.ID, r.PathValue("id"), input.Body, input.Version, input.EvidenceVersion)
	if errors.Is(err, report.ErrVersionConflict) {
		writeProblem(w, r, 409, "version-conflict", "版本冲突", err.Error())
		return
	}
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, item)
}

func (api phase5API) exportReport(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "reviewer", "operator")
	if !ok {
		return
	}
	format := r.URL.Query().Get("format")
	if format == "" {
		format = "markdown"
	}
	data, contentType, err := api.reportStore().Export(r.Context(), user.OrganizationID, r.PathValue("id"), format)
	if err != nil {
		apiError(w, r, err)
		return
	}
	if _, err := api.tasks.Pool.Exec(r.Context(), `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id,detail) VALUES($1,$2,$3,'report.exported','task',$4,$5)`, newID(), user.OrganizationID, user.ID, r.PathValue("id"), map[string]any{"format": format}); err != nil {
		apiError(w, r, err)
		return
	}
	ext := "md"
	if format == "json" {
		ext = "json"
	} else if format == "md-zip" {
		ext = "zip"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", "attachment; filename=tianfa-report-"+r.PathValue("id")+"."+ext)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	_, _ = w.Write(data)
}

func (api phase5API) listFactRevisions(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	rows, err := api.tasks.Pool.Query(r.Context(), `SELECT id::text,fact_id::text,evidence_id::text,
COALESCE(reason,''),affected_ids::text[],created_at
FROM fact_revisions WHERE task_id=$1 AND organization_id=$2 ORDER BY created_at DESC LIMIT 100`,
		r.PathValue("id"), user.OrganizationID)
	if err != nil {
		apiError(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, factID, evidenceID, reason string
		var affected []string
		var createdAt any
		if err := rows.Scan(&id, &factID, &evidenceID, &reason, &affected, &createdAt); err != nil {
			apiError(w, r, err)
			return
		}
		items = append(items, map[string]any{
			"id": id, "fact_id": factID, "evidence_id": evidenceID,
			"reason": reason, "affected_ids": affected, "created_at": createdAt,
		})
	}
	writeData(w, r, 200, items)
}
func (api phase5API) refreshScores(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator")
	if !ok {
		return
	}
	taskID := r.PathValue("id")
	var owned int
	if err := api.tasks.Pool.QueryRow(r.Context(), `SELECT count(*) FROM tasks WHERE id=$1 AND organization_id=$2`, taskID, user.OrganizationID).Scan(&owned); err != nil || owned == 0 {
		writeProblem(w, r, 404, "not-found", "任务不存在", "请检查任务 ID")
		return
	}
	if err := (strategy.Store{Pool: api.tasks.Pool}).Refresh(r.Context(), user.OrganizationID, taskID); err != nil {
		apiError(w, r, err)
		return
	}
	items, err := (strategy.Store{Pool: api.tasks.Pool}).ListByTask(r.Context(), taskID)
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, items)
}
func (api phase5API) listScores(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	taskID := r.PathValue("id")
	var owned int
	if err := api.tasks.Pool.QueryRow(r.Context(), `SELECT count(*) FROM tasks WHERE id=$1 AND organization_id=$2`, taskID, user.OrganizationID).Scan(&owned); err != nil || owned == 0 {
		writeProblem(w, r, 404, "not-found", "任务不存在", "请检查任务 ID")
		return
	}
	items, err := (strategy.Store{Pool: api.tasks.Pool}).ListByTask(r.Context(), taskID)
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, items)
}
func (api phase5API) listExperiences(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	items, err := (experience.Store{Pool: api.tasks.Pool}).List(r.Context(), user.OrganizationID,
		r.URL.Query().Get("query"), r.URL.Query().Get("state"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, items)
}
func (api phase5API) toggleExperience(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator")
	if !ok {
		return
	}
	var input struct {
		Enabled bool `json:"enabled"`
	}
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	if err := (experience.Store{Pool: api.tasks.Pool}).SetEnabled(r.Context(), user.OrganizationID, r.PathValue("id"), input.Enabled); err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, map[string]any{"enabled": input.Enabled})
}
func (api phase5API) saveScenario(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator")
	if !ok {
		return
	}
	var input business.Input
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	item, err := (business.Store{Pool: api.tasks.Pool}).Save(r.Context(), user.OrganizationID, r.PathValue("id"), input)
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 201, item)
}
func (api phase5API) listScenarios(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	items, err := (business.Store{Pool: api.tasks.Pool}).ListByTask(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, items)
}
func (api phase5API) listStrategyReviews(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	rows, err := api.tasks.Pool.Query(r.Context(), `SELECT id::text,round_token,phase,body,created_at
FROM strategy_reviews WHERE task_id=$1 AND organization_id=$2 ORDER BY created_at DESC LIMIT 50`,
		r.PathValue("id"), user.OrganizationID)
	if err != nil {
		apiError(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var id, token, phase string
		var body []byte
		var createdAt any
		if err := rows.Scan(&id, &token, &phase, &body, &createdAt); err != nil {
			apiError(w, r, err)
			return
		}
		items = append(items, map[string]any{
			"id": id, "round_token": token, "phase": phase,
			"body": json.RawMessage(body), "created_at": createdAt,
		})
	}
	writeData(w, r, 200, items)
}
func (api phase5API) listCapabilities(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	items, err := (capability.Store{Pool: api.tasks.Pool}).ListByTask(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, items)
}
func (api phase5API) listFindingReviews(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	items, err := (review.Store{Pool: api.tasks.Pool}).ListByTask(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, items)
}
func (api phase5API) createFindingReview(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator")
	if !ok {
		return
	}
	item, err := (review.Store{Pool: api.tasks.Pool}).CreateForFinding(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 201, item)
}
func (api phase5API) listRetests(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	items, err := api.findingStore().ListRetests(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, items)
}
func (api phase5API) createRetest(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator", "reviewer")
	if !ok {
		return
	}
	var body struct {
		Mode string `json:"mode"`
	}
	if r.ContentLength > 0 {
		if err := decodeJSON(r, &body); err != nil {
			writeProblem(w, r, 422, "invalid", "请求无效", err.Error())
			return
		}
	}
	if body.Mode == "auto" {
		item, err := api.findingStore().CreateAutoRetest(r.Context(), user.OrganizationID, user.ID, r.PathValue("id"))
		if err != nil {
			apiError(w, r, err)
			return
		}
		if item.Status == "pending" {
			tools := api.scheduler.Tools
			executor := retest.Executor{Pool: api.tasks.Pool, DataDir: tools.DataDir, Enforcer: tools.Enforcer, Throttle: tools.Egress}
			go func(id string) {
				ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Minute)
				defer cancel()
				if _, err := executor.Run(ctx, user.OrganizationID, user.ID, id); err != nil {
					slog.Error("auto retest failed", "retest", id, "error", err)
				}
			}(item.ID)
		}
		writeData(w, r, 201, item)
		return
	}
	item, err := api.findingStore().CreateRetest(r.Context(), user.OrganizationID, user.ID, r.PathValue("id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 201, item)
}
func (api phase5API) getRetest(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	item, err := api.findingStore().GetRetest(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, item)
}
func (api phase5API) retestAction(w http.ResponseWriter, r *http.Request) {
	value := r.PathValue("action")
	if !strings.HasSuffix(value, ":complete") {
		writeProblem(w, r, 404, "route-not-found", "接口不存在", "未知复测操作")
		return
	}
	user, _, ok := api.principal(w, r, "admin", "reviewer")
	if !ok {
		return
	}
	var input struct {
		Conclusion string   `json:"conclusion"`
		Note       string   `json:"note"`
		BindingIDs []string `json:"binding_ids"`
	}
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	item, err := api.findingStore().CompleteRetest(r.Context(), user.OrganizationID, user.ID, strings.TrimSuffix(value, ":complete"), input.Conclusion, input.Note, input.BindingIDs)
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, item)
}

func (api phase5API) issueProxyToken(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator")
	if !ok {
		return
	}
	token, err := (recordproxy.TokenStore{Pool: api.tasks.Pool}).Issue(r.Context(), user.OrganizationID, user.ID, r.PathValue("id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 201, token)
}

func (api phase5API) downloadCA(w http.ResponseWriter, r *http.Request) {
	_, _, ok := api.principal(w, r, "admin", "operator", "reviewer")
	if !ok {
		return
	}
	if len(api.caCertificate) == 0 {
		writeProblem(w, r, 503, "proxy-unavailable", "代理未就绪", "记录代理 CA 未初始化")
		return
	}
	w.Header().Set("Content-Type", "application/x-pem-file")
	w.Header().Set("Content-Disposition", "attachment; filename=tianfa-recording-ca.crt")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(200)
	_, _ = w.Write(api.caCertificate)
}
