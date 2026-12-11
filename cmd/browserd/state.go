package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/browser"
)

// sessionState is what the page knows about the identity it is logged in as.
// It is structured on purpose: a Cookie header parsed out of the text that
// `cookie-list` prints is one formatting change away from sending the wrong
// session, and the export feeds a stored credential.
type sessionState = browser.SessionState

// stateHandler exports the cookies and storage of the session that already
// exists for this task. It never opens a browser: exporting a session that is
// not there would produce an empty identity that still looks valid.
func stateHandler(w http.ResponseWriter, r *http.Request) {
	var input struct {
		TaskID        string `json:"task_id"`
		AuthProfileID string `json:"auth_profile_id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&input); err != nil {
		write(w, sessionState{Error: "请求格式错误"})
		return
	}
	session, err := liveSession(input.TaskID, input.AuthProfileID)
	if err != nil {
		write(w, sessionState{Error: err.Error()})
		return
	}
	state, err := session.exportState(r.Context())
	if err != nil {
		write(w, sessionState{Error: err.Error()})
		return
	}
	write(w, state)
}

// exportState asks the CLI to write Playwright's storage state and reads it
// back. state-save is the only way to see HttpOnly cookies, which is where a
// session token usually lives.
func (s *browserSession) exportState(ctx context.Context) (sessionState, error) {
	if s.pageCtx == nil {
		return sessionState{}, errors.New("会话还没有页面，先 browser.navigate")
	}
	if s.cli == nil {
		return sessionState{}, errors.New("当前驱动不支持导出会话（需要 Playwright）")
	}
	ctx, cancel := context.WithTimeout(s.pageCtx, 20*time.Second)
	defer cancel()
	if err := os.MkdirAll(fileRoot, 0o700); err != nil {
		return sessionState{}, err
	}
	name := "state-" + time.Now().Format("20060102-150405.000") + ".json"
	if _, err := s.cli.Exec(ctx, "state-save", []string{name}); err != nil {
		return sessionState{}, err
	}
	path := filepath.Join(fileRoot, name)
	defer os.Remove(path)
	raw, err := os.ReadFile(path)
	if err != nil {
		return sessionState{}, err
	}
	var saved struct {
		Cookies []struct {
			Name     string `json:"name"`
			Value    string `json:"value"`
			Domain   string `json:"domain"`
			Path     string `json:"path"`
			HTTPOnly bool   `json:"httpOnly"`
			Secure   bool   `json:"secure"`
		} `json:"cookies"`
		Origins []struct {
			Origin       string `json:"origin"`
			LocalStorage []struct {
				Name  string `json:"name"`
				Value string `json:"value"`
			} `json:"localStorage"`
		} `json:"origins"`
	}
	if err := json.Unmarshal(raw, &saved); err != nil {
		return sessionState{}, err
	}
	state := sessionState{LocalStore: map[string]string{}}
	for _, c := range saved.Cookies {
		state.Cookies = append(state.Cookies, browser.Cookie{
			Name: c.Name, Value: c.Value, Domain: c.Domain, Path: c.Path,
			HTTPOnly: c.HTTPOnly, Secure: c.Secure,
		})
	}
	for _, origin := range saved.Origins {
		if state.Origin == "" {
			state.Origin = origin.Origin
		}
		for _, kv := range origin.LocalStorage {
			state.LocalStore[kv.Name] = kv.Value
		}
	}
	state.URL = s.lastURL
	if state.URL != "" {
		if parsed, err := url.Parse(state.URL); err == nil && parsed.Host != "" {
			state.Origin = parsed.Scheme + "://" + parsed.Host
		}
	}
	if state.Origin == "" && len(state.Cookies) == 0 {
		return sessionState{}, errors.New("页面没有任何 Cookie 或存储，无法导出会话")
	}
	return state, nil
}

// cookieHeaderFor builds the Cookie header for one origin. Cookies for other
// hosts are left out: exporting them would send another site's session here.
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
