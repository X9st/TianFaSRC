package api

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/X9st/TianFaSRC/internal/auth"
	"github.com/X9st/TianFaSRC/internal/browser"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/recordproxy"
	"github.com/X9st/TianFaSRC/internal/task"
)

// takeoverRegistry remembers which proxy token belongs to which live takeover,
// so release can revoke it. It is in-memory on purpose: a restart drops the
// mapping, and the token then expires on its own instead of lingering.
type takeoverRegistry struct {
	mu     sync.Mutex
	tokens map[string]string
	since  map[string]time.Time
}

func newTakeoverRegistry() *takeoverRegistry {
	return &takeoverRegistry{tokens: map[string]string{}, since: map[string]time.Time{}}
}

func takeoverKey(taskID, authProfileID string) string { return taskID + ":" + authProfileID }

func (r *takeoverRegistry) set(taskID, authProfileID, token string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	key := takeoverKey(taskID, authProfileID)
	r.tokens[key] = token
	r.since[key] = time.Now()
}

func (r *takeoverRegistry) held(taskID, authProfileID string) (time.Time, bool) {
	if r == nil {
		return time.Time{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	started, ok := r.since[takeoverKey(taskID, authProfileID)]
	return started, ok
}

func (r *takeoverRegistry) take(taskID, authProfileID string) string {
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	key := takeoverKey(taskID, authProfileID)
	token := r.tokens[key]
	delete(r.tokens, key)
	delete(r.since, key)
	return token
}

func (api phase1API) browserClient() browser.Client {
	return browser.Client{Socket: api.browserSocket, Timeout: 20 * time.Second}
}

type takeoverInput struct {
	AuthProfileID string `json:"auth_profile_id"`
	Minutes       int    `json:"minutes"`
}

func (api phase1API) decodeTakeoverInput(r *http.Request) (takeoverInput, bool) {
	var input takeoverInput
	if err := decodeJSON(r, &input); err != nil {
		return input, false
	}
	input.AuthProfileID = strings.TrimSpace(input.AuthProfileID)
	if input.AuthProfileID != "" && !looksLikeUUID(input.AuthProfileID) {
		return input, false
	}
	return input, true
}

// browserTakeover locks the task's browser session for the operator. The proxy
// token issued here is what keeps the human's requests recorded and scope
// checked — the same enforcer that governs a worker governs the person.
func (api phase1API) browserTakeover(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator")
	if !ok {
		return
	}
	input, ok := api.decodeTakeoverInput(r)
	if !ok {
		apiError(w, r, task.ErrInvalid)
		return
	}
	minutes := input.Minutes
	if minutes <= 0 || minutes > 30 {
		minutes = 15
	}
	taskID := r.PathValue("id")
	if _, err := api.tasks.Get(r.Context(), user.OrganizationID, taskID); err != nil {
		apiError(w, r, err)
		return
	}
	token, err := (recordproxy.TokenStore{Pool: api.tasks.Pool}).IssueTakeover(r.Context(), user.OrganizationID, user.ID, taskID, input.AuthProfileID, time.Duration(minutes)*time.Minute)
	if err != nil {
		apiError(w, r, err)
		return
	}
	state, err := api.browserClient().Takeover(r.Context(), browser.TakeoverRequest{
		TaskID: taskID, AuthProfileID: input.AuthProfileID, ProxyToken: token.Value, Seconds: minutes * 60,
	})
	if err != nil {
		revokeCtx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
		defer cancel()
		_ = (recordproxy.TokenStore{Pool: api.tasks.Pool}).Revoke(revokeCtx, token.Value)
		writeProblem(w, r, 502, "browser-unavailable", "接管失败", err.Error())
		return
	}
	// A second takeover on the same session replaces the first; the old token
	// would otherwise stay valid for its full lifetime with nobody able to
	// revoke it.
	if previous := api.takeover.take(taskID, input.AuthProfileID); previous != "" {
		revokeCtx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
		_ = (recordproxy.TokenStore{Pool: api.tasks.Pool}).Revoke(revokeCtx, previous)
		cancel()
	}
	api.takeover.set(taskID, input.AuthProfileID, token.Value)
	api.recordTakeoverAudit(r.Context(), user, taskID, input.AuthProfileID, "browser.takeover", map[string]any{
		"minutes": minutes, "release_at": state.ReleaseAt, "url": state.URL,
	})
	writeData(w, r, 200, state)
}

// browserFrame returns the current viewport. It is a view, not evidence: the
// image is never persisted and never bound to a finding.
func (api phase1API) browserFrame(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator")
	if !ok {
		return
	}
	input, ok := api.decodeTakeoverInput(r)
	if !ok {
		apiError(w, r, task.ErrInvalid)
		return
	}
	taskID := r.PathValue("id")
	if _, err := api.tasks.Get(r.Context(), user.OrganizationID, taskID); err != nil {
		apiError(w, r, err)
		return
	}
	frame, err := api.browserClient().Frame(r.Context(), browser.FrameRequest{TaskID: taskID, AuthProfileID: input.AuthProfileID})
	if err != nil {
		writeProblem(w, r, 502, "browser-unavailable", "读取画面失败", err.Error())
		return
	}
	writeData(w, r, 200, frame)
}

func (api phase1API) browserInput(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator")
	if !ok {
		return
	}
	var input struct {
		AuthProfileID string               `json:"auth_profile_id"`
		Events        []browser.InputEvent `json:"events"`
	}
	if err := decodeJSON(r, &input); err != nil || len(input.Events) == 0 || len(input.Events) > 32 {
		apiError(w, r, task.ErrInvalid)
		return
	}
	taskID := r.PathValue("id")
	if _, err := api.tasks.Get(r.Context(), user.OrganizationID, taskID); err != nil {
		apiError(w, r, err)
		return
	}
	if err := api.browserClient().Input(r.Context(), browser.InputRequest{TaskID: taskID, AuthProfileID: input.AuthProfileID, Events: input.Events}); err != nil {
		writeProblem(w, r, 502, "browser-unavailable", "浏览器输入未生效", err.Error())
		return
	}
	writeData(w, r, 200, map[string]any{"ok": true})
}

func (api phase1API) browserRelease(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator")
	if !ok {
		return
	}
	input, ok := api.decodeTakeoverInput(r)
	if !ok {
		apiError(w, r, task.ErrInvalid)
		return
	}
	taskID := r.PathValue("id")
	if _, err := api.tasks.Get(r.Context(), user.OrganizationID, taskID); err != nil {
		apiError(w, r, err)
		return
	}
	state, err := api.browserClient().Release(r.Context(), browser.FrameRequest{TaskID: taskID, AuthProfileID: input.AuthProfileID})
	if held, ok := api.takeover.held(taskID, input.AuthProfileID); ok {
		detail := map[string]any{"seconds": int(time.Since(held).Seconds())}
		var requests int
		// What the operator did while holding the page is the point of the audit
		// entry: the count comes from the traffic table, not from the browser.
		_ = api.tasks.Pool.QueryRow(r.Context(), `SELECT count(*) FROM traffic WHERE task_id=$1 AND organization_id=$2 AND created_at >= $3`, taskID, user.OrganizationID, held).Scan(&requests)
		detail["requests"] = requests
		api.recordTakeoverAudit(r.Context(), user, taskID, input.AuthProfileID, "browser.release", detail)
		// Whatever the operator just cleared (captcha, slider, SMS code) was holding
		// directions the worker could not pass. Only a real takeover may release
		// them, otherwise a stray release call would reopen parked work nobody solved.
		resumed, _ := api.tasks.Pool.Exec(r.Context(), `UPDATE task_intents SET status='open',blocking_reason=NULL,ready_at=now(),updated_at=now() WHERE task_id=$1 AND status='blocked' AND blocking_reason LIKE 'needs_operator%'`, taskID)
		if resumed.RowsAffected() > 0 {
			api.recordTakeoverAudit(r.Context(), user, taskID, input.AuthProfileID, "browser.resume", map[string]any{"intents": resumed.RowsAffected()})
		}
	}
	if token := api.takeover.take(taskID, input.AuthProfileID); token != "" {
		revokeCtx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
		defer cancel()
		_ = (recordproxy.TokenStore{Pool: api.tasks.Pool}).Revoke(revokeCtx, token)
	}
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, state)
}

// looksLikeUUID keeps a malformed auth_profile_id from reaching Postgres as a
// cast error; the value is only used as a lookup key.
func looksLikeUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i, r := range value {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F')) {
				return false
			}
		}
	}
	return true
}

// recordTakeoverAudit writes the operator's takeover into the append-only audit
// log. Takeover hands a human the same session a worker uses, so "who held the
// page and for how long" has to survive longer than the request.
func (api phase1API) recordTakeoverAudit(ctx context.Context, user auth.Session, taskID, authProfileID, action string, detail map[string]any) {
	if detail == nil {
		detail = map[string]any{}
	}
	if authProfileID != "" {
		detail["auth_profile_id"] = authProfileID
	}
	_, _ = api.tasks.Pool.Exec(ctx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id,detail) VALUES($1,$2,$3,$4,'task',$5,$6)`,
		identity.NewID(), user.OrganizationID, user.ID, action, taskID, detail)
}
