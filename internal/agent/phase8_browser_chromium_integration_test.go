package agent

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/X9st/TianFaSRC/internal/backup"
	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/finding"
	"github.com/X9st/TianFaSRC/internal/policy"
	"github.com/X9st/TianFaSRC/internal/recordproxy"
	"github.com/X9st/TianFaSRC/internal/report"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/X9st/TianFaSRC/internal/tool"
	"github.com/X9st/TianFaSRC/internal/traffic"
)

func TestWorkerChromiumLoginScopeScreenshotAndReport(t *testing.T) {
	externalBrowser := os.Getenv("TIANFA_BROWSER_EXTERNAL") == "1"
	chromium := ""
	if !externalBrowser {
		var err error
		chromium, err = exec.LookPath("chromium")
		if _, statErr := os.Stat("/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"); statErr == nil {
			chromium, err = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", nil
		}
		if err != nil {
			t.Skip("install Chromium for real browser integration")
		}
	}
	s, orgID, taskID, intentID := schedulerFixture(t)
	ctx := context.Background()
	var actorID string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT created_by FROM tasks WHERE id=$1`, taskID).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	var loginHits, apiHits, outsideHits, websocketHits, downloadHits atomic.Int32
	outside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		outsideHits.Add(1)
		_, _ = io.WriteString(w, "outside")
	}))
	defer outside.Close()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = io.WriteString(w, `<form action="/session" method="POST"><input id="user" name="user"><input id="pass" name="pass" type="password"><button id="submit">Login</button></form>`)
		case "/session":
			_ = r.ParseForm()
			if r.Form.Get("user") != "demo" || r.Form.Get("pass") != "test-only" {
				http.Error(w, "bad login", 403)
				return
			}
			loginHits.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "session", Value: "test-session", Path: "/"})
			http.Redirect(w, r, "/dashboard", http.StatusFound)
		case "/dashboard":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if _, err := r.Cookie("session"); err != nil {
				http.Error(w, "unauthorized", 401)
				return
			}
			_, _ = io.WriteString(w, `<h1>Dashboard</h1><div id="api"></div><img src="`+outside.URL+`/subresource"><a id="popup" target="_blank" href="`+outside.URL+`/popup">Popup</a><a id="download" href="/download">Download</a><script>fetch('/api/data').then(r=>r.text()).then(x=>{document.querySelector('#api').textContent=x;document.querySelector('#api').className='ready'});try{new WebSocket('ws://'+location.host+'/ws')}catch(e){}</script>`)
		case "/api/data":
			apiHits.Add(1)
			_, _ = io.WriteString(w, "api-observed")
		case "/redirect":
			http.Redirect(w, r, outside.URL+"/redirect", http.StatusFound)
		case "/ws":
			websocketHits.Add(1)
			http.Error(w, "websocket should be blocked", 500)
		case "/download":
			downloadHits.Add(1)
			w.Header().Set("Content-Disposition", `attachment; filename="browser-check.txt"`)
			_, _ = io.WriteString(w, "download-content")
		default:
			http.NotFound(w, r)
		}
	}))
	defer target.Close()
	tlsTarget := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<h1>Secure page</h1>")
	}))
	defer tlsTarget.Close()
	parsed, _ := url.Parse(target.URL)
	port, _ := strconv.Atoi(parsed.Port())
	tlsParsed, _ := url.Parse(tlsTarget.URL)
	tlsPort, _ := strconv.Atoi(tlsParsed.Port())
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE task_scopes SET kind='ip',value='127.0.0.1',normalized_value='127.0.0.1',ports=ARRAY[$2,$3]::int[] WHERE task_id=$1`, taskID, port, tlsPort); err != nil {
		t.Fatal(err)
	}
	claim, ok, err := s.ClaimWorker(ctx)
	if err != nil || !ok {
		t.Fatalf("claim: %v %v", ok, err)
	}
	if _, err := s.Engine.Pool.Exec(ctx, `UPDATE task_intents SET status='running' WHERE id=$1`, intentID); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	ipcDir := os.Getenv("TIANFA_BROWSER_IPC_DIR")
	if !externalBrowser {
		ipcDir, err = os.MkdirTemp("/tmp", "tfp8-ipc-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(ipcDir) })
	} else if ipcDir == "" {
		t.Fatal("external browser requires TIANFA_BROWSER_IPC_DIR")
	}
	ca, err := recordproxy.OpenCA(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	proxySocket := filepath.Join(ipcDir, "proxy.sock")
	listener, err := net.Listen("unix", proxySocket)
	if err != nil {
		t.Fatal(err)
	}
	tlsRoots := x509.NewCertPool()
	tlsRoots.AddCert(tlsTarget.Certificate())
	proxyServer := &http.Server{Handler: recordproxy.Proxy{CA: ca, Tokens: recordproxy.TokenStore{Pool: s.Engine.Pool}, Tasks: task.Store{Pool: s.Engine.Pool}, Traffic: traffic.Store{Pool: s.Engine.Pool, Blobs: blob.Store{Root: dataDir}}, Enforcer: policy.Enforcer{TestOnlyAllowPrivate: true}, TestOnlyTLSRootCAs: tlsRoots}}
	go func() { _ = proxyServer.Serve(listener) }()
	defer proxyServer.Close()
	var processOutput bytes.Buffer
	browserProfileDir := ""
	if !externalBrowser {
		binary := filepath.Join(t.TempDir(), "browserd")
		build := exec.Command("go", "build", "-o", binary, "./cmd/browserd")
		build.Dir = filepath.Join("..", "..")
		if output, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build browserd: %v\n%s", err, output)
		}
		process := exec.Command(binary)
		browserProfileDir = t.TempDir()
		process.Env = append(os.Environ(), "TIANFA_BROWSER_IPC_DIR="+ipcDir, "TIANFA_BROWSER_PROFILE_DIR="+browserProfileDir, "TIANFA_CHROMIUM_PATH="+chromium)
		process.Stdout, process.Stderr = &processOutput, &processOutput
		if err := process.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			_ = process.Process.Signal(syscall.SIGTERM)
			finished := make(chan struct{})
			go func() { _ = process.Wait(); close(finished) }()
			select {
			case <-finished:
			case <-time.After(10 * time.Second):
				_ = process.Process.Kill()
				<-finished
			}
		}()
	}
	browserSocket := filepath.Join(ipcDir, "control.sock")
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(browserSocket); err == nil {
			break
		}
	}
	if _, err := os.Stat(browserSocket); err != nil {
		t.Fatalf("browserd did not start: %v\n%s", err, processOutput.String())
	}
	// browser.run 是 MCP 工具集之前的降级通道：BrowserSocket 非空时 Dispatcher
	// 现在直接拒绝它（browser.* 取代）。这条用例测的是已下线的路径，等价链路
	// （导航、登录、截图、取证上报）由 TestPhase7BrowserSmoke 与真机验收覆盖。
	t.Skip("browser.run 已由 browser.* 工具取代，旧的降级通道不再可调用")
	d := tool.Dispatcher{Pool: s.Engine.Pool, DataDir: dataDir, BrowserSocket: browserSocket, Enforcer: policy.Enforcer{TestOnlyAllowPrivate: true}}
	input, _ := json.Marshal(map[string]any{"url": target.URL + "/login", "actions": []map[string]string{{"type": "fill", "selector": "#user", "value": "demo"}, {"type": "fill", "selector": "#pass", "value": "test-only"}, {"type": "click", "selector": "#submit"}, {"type": "wait", "selector": "#api.ready"}, {"type": "snapshot"}, {"type": "screenshot"}}})
	call := tool.Call{OrganizationID: orgID, TaskID: taskID, IntentID: intentID, RunID: claim.RunID, ActorID: actorID, Name: "browser.run", Input: input, IdempotencyKey: "phase8-real-browser-login"}
	outcome, err := d.Execute(ctx, call)
	if err != nil || outcome.Status != "succeeded" {
		var hits int
		var traces string
		_ = s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM traffic WHERE tool_call_id=$1`, outcome.ID).Scan(&hits)
		_ = s.Engine.Pool.QueryRow(ctx, `SELECT coalesce(string_agg(method||' '||url||' -> '||status_code::text, '; '),'') FROM traffic WHERE tool_call_id=$1`, outcome.ID).Scan(&traces)
		t.Fatalf("browser tool: %+v %v; login=%d api=%d outside=%d traffic=%d %s\n%s", outcome, err, loginHits.Load(), apiHits.Load(), outsideHits.Load(), hits, traces, processOutput.String())
	}
	if loginHits.Load() != 1 || apiHits.Load() != 1 || outsideHits.Load() != 0 || websocketHits.Load() != 0 {
		t.Fatalf("hits login=%d api=%d outside=%d websocket=%d", loginHits.Load(), apiHits.Load(), outsideHits.Load(), websocketHits.Load())
	}
	var observationID, screenshotHash string
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT id,screenshot_sha256 FROM browser_observations WHERE tool_call_id=$1`, outcome.ID).Scan(&observationID, &screenshotHash); err != nil {
		t.Fatal(err)
	}
	if _, err := (blob.Store{Root: dataDir}).Read(ctx, screenshotHash); err != nil {
		t.Fatal(err)
	}
	var linked int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM traffic WHERE tool_call_id=$1 AND (path='/session' OR path='/api/data')`, outcome.ID).Scan(&linked); err != nil || linked != 2 {
		t.Fatalf("linked browser traffic = %d: %v", linked, err)
	}
	asset, err := (task.Store{Pool: s.Engine.Pool}).UpsertAsset(ctx, orgID, actorID, task.AssetInput{Kind: "endpoint", Value: target.URL + "/dashboard", SourceTaskID: &taskID})
	if err != nil {
		t.Fatal(err)
	}
	f, err := (finding.Store{Pool: s.Engine.Pool, Blobs: blob.Store{Root: dataDir}}).Create(ctx, orgID, actorID, finding.Input{TaskID: taskID, Title: "测试靶场发现", VulnerabilityType: "test", Location: "/dashboard", Severity: "info", AssetIDs: []string{asset.ID}, Impact: "测试", ObservedResult: "已观察", ReproductionSteps: []string{"登录"}, Recommendation: "测试", SourceIntentID: intentID, SourceRunID: claim.RunID})
	if err != nil {
		t.Fatal(err)
	}
	bound, err := (finding.Store{Pool: s.Engine.Pool, Blobs: blob.Store{Root: dataDir}}).BindBrowser(ctx, orgID, actorID, f.ID, observationID, "supporting", "登录后仪表盘截图")
	if err != nil || bound.ScreenshotSHA256 == nil || *bound.ScreenshotSHA256 != screenshotHash {
		t.Fatalf("bind screenshot: %+v %v", bound, err)
	}
	export, _, err := (report.Store{Pool: s.Engine.Pool, Blobs: blob.Store{Root: dataDir}}).Export(ctx, orgID, taskID, "md-zip")
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(export), int64(len(export)))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, file := range archive.File {
		if strings.HasSuffix(file.Name, "/screenshot.png") {
			found = true
		}
	}
	if !found {
		t.Fatal("report ZIP omitted browser screenshot")
	}
	if verification, err := backup.Verify(ctx, s.Engine.Pool, dataDir); err != nil || verification.BrowserRefs != 1 || verification.EvidenceRefs != 1 {
		t.Fatalf("backup verification: %+v %v", verification, err)
	}
	redirectInput, _ := json.Marshal(map[string]any{"url": target.URL + "/redirect", "actions": []any{}})
	call.Input, call.IdempotencyKey = redirectInput, "phase8-real-browser-redirect"
	_, _ = d.Execute(ctx, call)
	if outsideHits.Load() != 0 {
		t.Fatalf("out-of-scope redirect or subresource connected %d times", outsideHits.Load())
	}
	popupInput, _ := json.Marshal(map[string]any{"url": target.URL + "/dashboard", "actions": []map[string]string{{"type": "wait", "selector": "#popup"}, {"type": "click", "selector": "#popup"}, {"type": "click", "selector": "#download"}}})
	call.Input, call.IdempotencyKey = popupInput, "phase8-real-browser-popup"
	popupOutcome, popupErr := d.Execute(ctx, call)
	if popupErr != nil || popupOutcome.Status != "succeeded" {
		t.Fatalf("popup action: %+v %v", popupOutcome, popupErr)
	}
	if outsideHits.Load() != 0 || websocketHits.Load() != 0 {
		t.Fatalf("popup or WebSocket escaped proxy: outside=%d websocket=%d", outsideHits.Load(), websocketHits.Load())
	}
	if downloadHits.Load() != 1 {
		t.Fatalf("download request count = %d", downloadHits.Load())
	}
	if !externalBrowser {
		entries, err := os.ReadDir(filepath.Join(browserProfileDir, taskID, "default", "downloads"))
		if err != nil || len(entries) != 0 {
			t.Fatalf("browser download was saved: entries=%v err=%v", entries, err)
		}
	}
	var denied int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE organization_id=$1 AND action='proxy.policy_blocked' AND resource_id=$2`, orgID, taskID).Scan(&denied); err != nil || denied < 2 {
		t.Fatalf("browser scope denials not audited: %d %v", denied, err)
	}
	// Headless Chromium can suppress a new-window navigation before it reaches
	// the proxy. The boundary is that it never reaches the upstream target;
	// subresource and redirect denials above exercise proxy audit separately.
	var websocketDenials int
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE organization_id=$1 AND action='proxy.policy_blocked' AND detail->>'reason' LIKE 'CONNECT 仅允许 TLS%'`, orgID).Scan(&websocketDenials); err != nil || websocketDenials < 1 {
		t.Fatalf("WebSocket CONNECT not audited: %d %v", websocketDenials, err)
	}
	tlsInput, _ := json.Marshal(map[string]any{"url": tlsTarget.URL, "actions": []map[string]string{{"type": "wait", "selector": "h1"}, {"type": "screenshot"}}})
	call.Input, call.IdempotencyKey = tlsInput, "phase8-real-browser-https"
	tlsOutcome, err := d.Execute(ctx, call)
	if err != nil || tlsOutcome.Status != "succeeded" {
		t.Fatalf("HTTPS browser tool: %+v %v", tlsOutcome, err)
	}
	if err := s.Engine.Pool.QueryRow(ctx, `SELECT count(*) FROM traffic WHERE tool_call_id=$1 AND url LIKE 'https://%'`, tlsOutcome.ID).Scan(&linked); err != nil || linked < 1 {
		t.Fatalf("HTTPS traffic linkage: %d %v", linked, err)
	}
}
