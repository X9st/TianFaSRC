package agent

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/policy"
	"github.com/X9st/TianFaSRC/internal/recordproxy"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/X9st/TianFaSRC/internal/tool"
	"github.com/X9st/TianFaSRC/internal/traffic"
)

func TestBrowserWorkerProxyTokenBoundsMutationAndScope(t *testing.T) {
	s, orgID, taskID, intentID := schedulerFixture(t)
	ctx := context.Background()
	var actorID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT created_by FROM tasks WHERE id=$1`, taskID).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	var loginHits, externalHits, authHits, crossOriginAuthHits atomic.Int32
	external := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		externalHits.Add(1)
		_, _ = io.WriteString(w, "external")
	}))
	defer external.Close()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/auth" {
			if r.Header.Get("Authorization") == "Bearer test-secret" {
				authHits.Add(1)
			}
			_, _ = io.WriteString(w, "auth-check")
			return
		}
		if r.URL.Path == "/outside" {
			http.Redirect(w, r, external.URL+"/", http.StatusFound)
			return
		}
		if r.Method != http.MethodPost || r.URL.Path != "/login" {
			http.Error(w, "bad action", 400)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != "user=test" {
			http.Error(w, "bad body", 400)
			return
		}
		loginHits.Add(1)
		_, _ = io.WriteString(w, "ok")
	}))
	defer target.Close()
	secondary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			crossOriginAuthHits.Add(1)
		}
		_, _ = io.WriteString(w, "secondary")
	}))
	defer secondary.Close()
	parsed, _ := url.Parse(target.URL)
	port, _ := strconv.Atoi(parsed.Port())
	secondURL, _ := url.Parse(secondary.URL)
	secondPort, _ := strconv.Atoi(secondURL.Port())
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE task_scopes SET kind='ip',value='127.0.0.1',normalized_value='127.0.0.1',ports=ARRAY[$2,$3]::int[] WHERE task_id=$1`, taskID, port, secondPort); err != nil {
		t.Fatal(err)
	}
	claim, ok, err := s.ClaimWorker(ctx)
	if err != nil || !ok {
		t.Fatalf("claim: %v %v", ok, err)
	}
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE task_intents SET status='running' WHERE id=$1`, intentID); err != nil {
		t.Fatal(err)
	}
	toolCallID := identity.NewID()
	if _, err := s.Engine.Pool.Exec(ctx, `INSERT INTO tool_calls(id,organization_id,task_id,intent_id,run_id,agent_key,name,input,idempotency_key,scope_version,status) VALUES($1,$2,$3,$4,$5,'worker','browser.run','{}','phase8-browser-proxy-token-test',1,'running')`, toolCallID, orgID, taskID, intentID, claim.RunID); err != nil {
		t.Fatal(err)
	}
	store := recordproxy.TokenStore{Pool: s.Engine.Pool}
	readOnly, err := store.Issue(ctx, orgID, actorID, taskID)
	if err != nil {
		t.Fatal(err)
	}
	worker, err := store.IssueWorker(ctx, orgID, actorID, taskID, claim.RunID, intentID, toolCallID, "")
	if err != nil {
		t.Fatal(err)
	}
	identityStore := tool.HTTPIdentityStore{Pool: s.Engine.Pool, DataDir: t.TempDir()}
	profile, err := identityStore.Create(ctx, orgID, taskID, actorID, tool.HTTPIdentityInput{Name: "browser-test", Origin: target.URL, Headers: map[string]string{"Authorization": "Bearer test-secret"}})
	if err != nil {
		t.Fatal(err)
	}
	authenticated, err := store.IssueWorker(ctx, orgID, actorID, taskID, claim.RunID, intentID, toolCallID, profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	ca, err := recordproxy.OpenCA(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	proxy := httptest.NewServer(recordproxy.Proxy{CA: ca, Tokens: store, Tasks: task.Store{Pool: s.Engine.Pool}, Traffic: traffic.Store{Pool: s.Engine.Pool, Blobs: blob.Store{Root: t.TempDir()}}, Enforcer: policy.Enforcer{TestOnlyAllowPrivate: true}, IdentityHeaders: func(ctx context.Context, session recordproxy.Session, rawURL string) (map[string]string, error) {
		return identityStore.Headers(ctx, session.OrganizationID, session.TaskID, session.AuthProfileID, rawURL)
	}})
	defer proxy.Close()
	call := func(token, method, path, body string, follow bool) (*http.Response, error) {
		proxyURL, _ := url.Parse(proxy.URL)
		proxyURL.User = url.UserPassword("tianfa", token)
		client := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(proxyURL)}}
		if !follow {
			client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		}
		request, err := http.NewRequest(method, target.URL+path, strings.NewReader(body))
		if err != nil {
			return nil, err
		}
		return client.Do(request)
	}
	response, err := call(readOnly.Value, "POST", "/login", "user=test", false)
	if err != nil || response.StatusCode != 403 {
		t.Fatalf("read-only token POST: %v %v", response, err)
	}
	response.Body.Close()
	if loginHits.Load() != 0 {
		t.Fatal("read-only token reached target")
	}
	response, err = call(worker.Value, "POST", "/login", "user=test", false)
	if err != nil || response.StatusCode != 200 {
		t.Fatalf("worker POST: %v %v", response, err)
	}
	response.Body.Close()
	if loginHits.Load() != 1 {
		t.Fatalf("worker POST hits = %d", loginHits.Load())
	}
	var linked int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM traffic WHERE tool_call_id=$1 AND method='POST'`, toolCallID).Scan(&linked); err != nil || linked != 1 {
		t.Fatalf("linked POST traffic = %d: %v", linked, err)
	}
	_, _ = call(worker.Value, "GET", "/outside", "", true)
	if externalHits.Load() != 0 {
		t.Fatal("redirect escaped task scope")
	}
	response, err = call(authenticated.Value, "GET", "/auth", "", false)
	if err != nil || response.StatusCode != 200 || authHits.Load() != 1 {
		t.Fatalf("profile authorization not injected: %v %v hits=%d", response, err, authHits.Load())
	}
	response.Body.Close()
	secondaryProxyURL, _ := url.Parse(proxy.URL)
	secondaryProxyURL.User = url.UserPassword("tianfa", authenticated.Value)
	secondaryClient := &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(secondaryProxyURL)}}
	response, err = secondaryClient.Get(secondary.URL)
	if err != nil || response.StatusCode != 200 || crossOriginAuthHits.Load() != 0 {
		t.Fatalf("profile leaked to other origin: %v %v hits=%d", response, err, crossOriginAuthHits.Load())
	}
	response.Body.Close()
	if err := store.Revoke(ctx, worker.Value); err != nil {
		t.Fatal(err)
	}
	response, err = call(worker.Value, "POST", "/login", "user=test", false)
	if err != nil || response.StatusCode != 407 || loginHits.Load() != 1 {
		t.Fatalf("revoked worker token: %v %v hits=%d", response, err, loginHits.Load())
	}
	response.Body.Close()
}
