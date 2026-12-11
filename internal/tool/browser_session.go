package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/browser"
	"github.com/X9st/TianFaSRC/internal/task"
)

// A browser login produces a session the HTTP side could not use: the worker may
// only send credentials through a registered identity, and until now nothing
// turned a real login into one. That gap is why 145 tool calls tried to paste an
// Authorization header and were refused.
//
// session-export closes the loop: read the cookies and storage of the page the
// worker just logged in on, store them as this task's identity, and let
// http.exchange{profile_id} use it from then on.

type exportInput struct {
	Name          string `json:"name"`
	AuthProfileID string `json:"auth_profile_id"`
	// TokenKey names a localStorage entry that holds a bearer token
	// (Juice Shop keeps it under "token"). When set, it becomes the
	// Authorization header, which is how an SPA authenticates its API calls.
	TokenKey   string `json:"token_key"`
	HeaderName string `json:"header_name"`
}

func (d Dispatcher) exportBrowserSession(ctx context.Context, call Call, toolCallID string) (Result, error) {
	var input exportInput
	if err := decodeStrict(call.Input, &input); err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(input.Name) == "" || len(input.Name) > 120 {
		return Result{}, task.ErrInvalid
	}
	state, err := d.browserState(ctx, call.TaskID, input.AuthProfileID)
	if err != nil {
		return Result{}, err
	}
	headers := map[string]string{}
	if cookie := cookieHeaderFor(state.Cookies, state.Origin); cookie != "" {
		headers["Cookie"] = cookie
	}
	headerName := strings.TrimSpace(input.HeaderName)
	if headerName == "" {
		headerName = "Authorization"
	}
	if key := strings.TrimSpace(input.TokenKey); key != "" {
		token := strings.TrimSpace(state.LocalStore[key])
		if token == "" {
			return Result{}, fmt.Errorf("localStorage 里没有 %q，可用 browser.exec 的 eval 先确认键名", key)
		}
		if !strings.HasPrefix(strings.ToLower(token), "bearer ") {
			token = "Bearer " + token
		}
		headers[headerName] = token
	}
	if len(headers) == 0 {
		return Result{}, errors.New("页面没有可导出的 Cookie 或令牌；先完成登录再导出")
	}
	item, err := (HTTPIdentityStore{Pool: d.Pool, DataDir: d.DataDir}).Create(ctx, call.OrganizationID, call.TaskID, call.ActorID, HTTPIdentityInput{
		Name: input.Name, Origin: state.Origin, Headers: headers,
	})
	if err != nil {
		return Result{}, err
	}
	keys := make([]string, 0, len(headers))
	for name := range headers {
		keys = append(keys, name)
	}
	return Result{
		Summary:     fmt.Sprintf("已把浏览器会话导出为身份 %s（%s，含 %s）", item.Name, state.Origin, strings.Join(keys, "+")),
		Output:      mustJSON(map[string]any{"id": item.ID, "name": item.Name, "origin": state.Origin, "headers": keys, "next": "http.exchange{auth_profile_id:" + item.ID + "}"}),
		ContentType: "application/json",
	}, nil
}

// browserState reads the exported session from the daemon. It is a POST on the
// unix socket like every other browser call; no proxy token is needed because
// this reads state, it does not touch the target.
func (d Dispatcher) browserState(ctx context.Context, taskID, authProfileID string) (browser.SessionState, error) {
	if d.BrowserSocket == "" {
		return browser.SessionState{}, task.ErrInvalid
	}
	body, _ := json.Marshal(map[string]string{"task_id": taskID, "auth_profile_id": authProfileID})
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", d.BrowserSocket)
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 40 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://browserd/state", bytes.NewReader(body))
	if err != nil {
		return browser.SessionState{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return browser.SessionState{}, err
	}
	defer resp.Body.Close()
	var state browser.SessionState
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&state); err != nil {
		return browser.SessionState{}, err
	}
	if state.Error != "" {
		return browser.SessionState{}, errors.New(state.Error)
	}
	return state, nil
}

// cookieHeaderFor builds the Cookie header for one origin. Cookies belonging to
// other hosts are left out: exporting them would send another site's session.
func cookieHeaderFor(cookies []browser.Cookie, origin string) string {
	host := ""
	if parsed, err := url.Parse(origin); err == nil {
		host = strings.ToLower(parsed.Hostname())
	}
	parts := []string{}
	for _, c := range cookies {
		if host != "" && c.Domain != "" {
			domain := strings.ToLower(strings.TrimPrefix(c.Domain, "."))
			if domain != host && !strings.HasSuffix(host, "."+domain) {
				continue
			}
		}
		if c.Value == "" {
			continue
		}
		parts = append(parts, c.Name+"="+c.Value)
	}
	return strings.Join(parts, "; ")
}
