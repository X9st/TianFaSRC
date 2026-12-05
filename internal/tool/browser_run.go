package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/browser"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/recordproxy"
	"github.com/X9st/TianFaSRC/internal/task"
)

type browserInput struct {
	URL           string           `json:"url"`
	AuthProfileID string           `json:"auth_profile_id,omitempty"`
	Actions       []browser.Action `json:"actions"`
}

func decodeBrowserInput(raw json.RawMessage) (browserInput, error) {
	var input browserInput
	if err := decodeStrict(raw, &input); err != nil {
		return input, err
	}
	u, err := url.Parse(input.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" || (u.Scheme != "http" && u.Scheme != "https") || len(input.URL) > 4096 || len(input.Actions) > 12 {
		return input, task.ErrInvalid
	}
	if input.AuthProfileID != "" && !uuidLike(input.AuthProfileID) {
		return input, task.ErrInvalid
	}
	for _, action := range input.Actions {
		if len(action.Selector) > 512 || len(action.Value) > 8192 {
			return input, task.ErrInvalid
		}
		switch action.Type {
		case "click", "fill", "wait":
			if strings.TrimSpace(action.Selector) == "" || action.Type != "fill" && action.Value != "" {
				return input, task.ErrInvalid
			}
		case "snapshot", "screenshot":
			if action.Selector != "" || action.Value != "" {
				return input, task.ErrInvalid
			}
		default:
			return input, task.ErrInvalid
		}
	}
	return input, nil
}

func (d Dispatcher) runBrowser(ctx context.Context, call Call, toolCallID string) (Result, error) {
	input, err := decodeBrowserInput(call.Input)
	if err != nil {
		return Result{}, err
	}
	var budgetDeadline time.Time
	if err := d.Pool.QueryRow(ctx, `SELECT started_at + max_seconds * interval '1 second' FROM worker_run_budgets WHERE run_id=$1 AND organization_id=$2`, call.RunID, call.OrganizationID).Scan(&budgetDeadline); err != nil {
		return Result{}, err
	}
	if budgetDeadline.Before(time.Now()) {
		return Result{}, ErrWorkerBudgetExhausted
	}
	deadline := time.Now().Add(50 * time.Second)
	if budgetDeadline.Before(deadline) {
		deadline = budgetDeadline
	}
	ctx, stop := context.WithDeadline(ctx, deadline)
	defer stop()
	tokens := recordproxy.TokenStore{Pool: d.Pool}
	token, err := tokens.IssueWorker(ctx, call.OrganizationID, call.ActorID, call.TaskID, call.RunID, call.IntentID, toolCallID, input.AuthProfileID)
	if err != nil {
		return Result{}, err
	}
	defer func() {
		revokeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = tokens.Revoke(revokeCtx, token.Value)
	}()
	requestBody, _ := json.Marshal(browser.Request{TaskID: call.TaskID, AuthProfileID: input.AuthProfileID, URL: input.URL, Actions: input.Actions, ProxyToken: token.Value})
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", d.BrowserSocket)
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 100 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://browserd/run", bytes.NewReader(requestBody))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	response, err := client.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return Result{}, errors.New("browser service unavailable")
	}
	var observed browser.Response
	if err := json.NewDecoder(io.LimitReader(response.Body, 8<<20)).Decode(&observed); err != nil {
		return Result{}, err
	}
	if observed.Error != "" {
		return Result{}, errors.New(observed.Error)
	}
	if len(observed.Screenshot) > 4<<20 {
		return Result{}, errors.New("browser screenshot exceeds limit")
	}
	if len(observed.Screenshot) > 0 && (!bytes.HasPrefix(observed.Screenshot, []byte("\x89PNG\r\n\x1a\n")) || observed.CapturedAt.IsZero()) {
		return Result{}, errors.New("browser screenshot is not a timestamped PNG")
	}
	var screenshotHash *string
	if len(observed.Screenshot) > 0 {
		hash, err := (blob.Store{Root: d.DataDir}).Put(ctx, observed.Screenshot)
		if err != nil {
			return Result{}, err
		}
		screenshotHash = &hash
	}
	observationID := identity.NewID()
	cleanURL := stripBrowserURL(observed.URL)
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback(ctx)
	if screenshotHash != nil {
		if _, err := tx.Exec(ctx, `INSERT INTO blobs(sha256,size_bytes,browser_refs) VALUES($1,$2,1) ON CONFLICT(sha256) DO UPDATE SET browser_refs=blobs.browser_refs+1,orphaned_at=NULL WHERE blobs.size_bytes=excluded.size_bytes`, *screenshotHash, len(observed.Screenshot)); err != nil {
			return Result{}, err
		}
		if _, err := (blob.Store{Root: d.DataDir}).Put(ctx, observed.Screenshot); err != nil {
			return Result{}, err
		}
	}
	capturedAt := observed.CapturedAt
	if capturedAt.IsZero() {
		capturedAt = time.Now().UTC()
	}
	if _, err := tx.Exec(ctx, `INSERT INTO browser_observations(id,organization_id,task_id,run_id,intent_id,tool_call_id,url,title,screenshot_sha256,captured_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, observationID, call.OrganizationID, call.TaskID, call.RunID, call.IntentID, toolCallID, cleanURL, observed.Title, screenshotHash, capturedAt); err != nil {
		return Result{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload) VALUES($1,$2,$3,'browser.observed',$4)`, identity.NewID(), call.OrganizationID, call.TaskID, map[string]any{"observation_id": observationID, "tool_call_id": toolCallID, "screenshot_sha256": screenshotHash}); err != nil {
		return Result{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Result{}, err
	}
	for i := range observed.Events {
		observed.Events[i].URL = stripBrowserURL(observed.Events[i].URL)
	}
	output, _ := json.Marshal(map[string]any{"observation_id": observationID, "url": cleanURL, "title": observed.Title, "html": observed.HTML, "network_events": observed.Events, "screenshot_sha256": screenshotHash})
	return Result{Summary: "受控浏览器已记录页面观察与网络流量", Output: output, ContentType: "application/json"}, nil
}

func stripBrowserURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	u.User, u.RawQuery, u.Fragment = nil, "", ""
	return u.String()
}
