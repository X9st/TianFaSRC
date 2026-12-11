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
	"regexp"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/browser"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/recordproxy"
	"github.com/X9st/TianFaSRC/internal/task"
)

// refPattern is the shape Playwright hands out: e12 on a flat page, f1e57 once
// the target sits inside an iframe. Anything else is
// rejected so a model cannot smuggle a selector through the ref field.
var refPattern = regexp.MustCompile(`^f?\d*e\d{1,5}$`)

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
		if len(action.Selector) > 512 || len(action.Value) > 8192 || len(action.Ref) > 8 {
			return input, task.ErrInvalid
		}
		switch action.Type {
		case "click", "fill":
			// A ref (Playwright snapshot) or a selector (CDP) names the target,
			// exactly one of them, so the driver is never ambiguous.
			targeted := strings.TrimSpace(action.Selector) != "" || strings.TrimSpace(action.Ref) != ""
			if !targeted || action.Selector != "" && action.Ref != "" {
				return input, task.ErrInvalid
			}
			if action.Ref != "" && !refPattern.MatchString(action.Ref) {
				return input, task.ErrInvalid
			}
			if action.Type != "fill" && action.Value != "" {
				return input, task.ErrInvalid
			}
		case "wait":
			if strings.TrimSpace(action.Selector) == "" || action.Value != "" {
				return input, task.ErrInvalid
			}
		case "type", "press":
			if action.Value == "" || action.Selector != "" || action.Ref != "" {
				return input, task.ErrInvalid
			}
		case "back":
			if action.Value != "" || action.Selector != "" || action.Ref != "" {
				return input, task.ErrInvalid
			}
		case "exec":
			if action.Exec == "" || len(action.Exec) > 64 || action.Selector != "" || action.Ref != "" || action.Value != "" {
				return input, task.ErrInvalid
			}
			if len(action.Args) > 8 {
				return input, task.ErrInvalid
			}
			for _, arg := range action.Args {
				if len(arg) > 2048 {
					return input, task.ErrInvalid
				}
			}
		case "snapshot", "screenshot", "html":
			if action.Selector != "" || action.Value != "" || action.Ref != "" {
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
	return d.runBrowserRequest(ctx, call, toolCallID, input)
}

// runBrowserRequest is the single execution path for every browser action. The
// fine-grained browser.* tools translate into the same request shape so both
// surfaces share one browser, one proxy, one recorder and one takeover lock.
func (d Dispatcher) runBrowserRequest(ctx context.Context, call Call, toolCallID string, input browserInput) (Result, error) {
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
	requestBody, _ := json.Marshal(browser.Request{TaskID: call.TaskID, AuthProfileID: input.AuthProfileID, URL: input.URL, Actions: input.Actions, ProxyToken: token.Value, Seed: d.identitySeed(ctx, call, input)})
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
	// A captcha or slider cannot be solved by the worker. Parking the direction
	// here is what keeps it alive: retrying only burns the run budget and
	// eventually exhausts the direction for a reason that has nothing to do with
	// the target.
	if observed.Blocked != "" {
		if err := d.parkForOperator(ctx, call, observed.Blocked); err != nil {
			return Result{}, err
		}
		return Result{
			Summary:     "页面出现需要人工处理的验证（" + observed.Blocked + "），该方向已挂起等待接管",
			Output:      mustJSON(map[string]any{"status": "needs_operator", "kind": observed.Blocked, "url": observed.URL, "message": "已挂起本方向，等待人工接管完成后自动恢复"}),
			ContentType: "application/json",
		}, nil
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
	output, _ := json.Marshal(map[string]any{
		"observation_id": observationID, "url": cleanURL, "title": observed.Title,
		"html": observed.HTML, "snapshot": observed.Snapshot, "items": observed.Items,
		"output":         observed.Output,
		"network_events": observed.Events, "screenshot_sha256": screenshotHash,
	})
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

// parkForOperator marks the direction as waiting for a human, not as failed. The
// scheduler must not pick it up again until takeover finishes; the resume path
// lives in the release handler.
func (d Dispatcher) parkForOperator(ctx context.Context, call Call, kind string) error {
	if call.IntentID == "" {
		return nil
	}
	reason := "needs_operator:" + kind
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE task_intents SET status='blocked',blocking_reason=$2,updated_at=now() WHERE id=$1 AND status IN ('open','leased','running')`, call.IntentID, reason); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE exploration_nodes SET state='blocked',updated_at=now() WHERE id=$1`, call.IntentID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload) VALUES($1,$2,$3,'intent.needs_operator',$4)`,
		identity.NewID(), call.OrganizationID, call.TaskID, map[string]any{"intent_id": call.IntentID, "kind": kind}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func mustJSON(value any) []byte {
	raw, _ := json.Marshal(value)
	return raw
}

// identitySeed turns a stored identity into something the browser can start
// from. Without it a task that names an auth profile still had to log in by
// hand, which is the cost the identity was supposed to remove.
func (d Dispatcher) identitySeed(ctx context.Context, call Call, input browserInput) *browser.Seed {
	if strings.TrimSpace(input.AuthProfileID) == "" || input.URL == "" {
		return nil
	}
	headers, err := (HTTPIdentityStore{Pool: d.Pool, DataDir: d.DataDir}).Headers(ctx, call.OrganizationID, call.TaskID, input.AuthProfileID, input.URL)
	if err != nil || len(headers) == 0 {
		return nil
	}
	seed := &browser.Seed{Headers: map[string]string{}}
	if cookie, ok := headers["Cookie"]; ok {
		for _, part := range strings.Split(cookie, ";") {
			part = strings.TrimSpace(part)
			name, value, found := strings.Cut(part, "=")
			if !found || name == "" {
				continue
			}
			seed.Cookies = append(seed.Cookies, browser.Cookie{Name: name, Value: value})
		}
		delete(seed.Headers, "Cookie")
	}
	for name, value := range headers {
		if strings.EqualFold(name, "Cookie") {
			continue
		}
		seed.Headers[name] = value
	}
	if len(seed.Headers) == 0 {
		seed.Headers = nil
	}
	if len(seed.Cookies) == 0 && seed.Headers == nil {
		return nil
	}
	return seed
}
