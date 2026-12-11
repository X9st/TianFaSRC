package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/X9st/TianFaSRC/internal/browser"
	cdbrowser "github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"
)

var socketDir = env("TIANFA_BROWSER_IPC_DIR", "/run/tianfa-browser")
var profileDir = env("TIANFA_BROWSER_PROFILE_DIR", "/tmp/tianfa-browser")
var chromiumPath = env("TIANFA_CHROMIUM_PATH", "/usr/bin/chromium-browser")

var uuid = regexp.MustCompile(`^[0-9a-fA-F-]{36}$`)
var executionMu sync.Mutex // Serialize operations and cap browser resource use.
var sessions = map[string]*browserSession{}

type browserSession struct {
	key                     string
	pageCtx                 context.Context
	stopPage, stopAllocator context.CancelFunc
	proxy                   net.Listener
	state                   *proxyState
	eventsMu                sync.Mutex
	events                  []browser.NetworkEvent
	lastUsed                time.Time
	// cdpURL is what Playwright attaches to. Empty when Chromium did not
	// publish a debugging port.
	cdpURL  string
	lastURL string
	// revision advances whenever a human touches the page. A worker ref read
	// before that point no longer addresses the same node, so using it would
	// click something else — or nothing.
	revision         int
	snapshotRevision int
	// profile is the directory this session owns; identities share one across
	// tasks, so a second task must be told instead of colliding on the lock.
	profile string
	// seeded marks that the stored identity has been applied; applying it again
	// on every call would overwrite cookies the page has since set.
	seeded bool
	cli    *playwrightCLI
	// Operator takeover. A non-zero takeoverUntil means a human holds the page:
	// workers are refused instead of queued, so a run does not sit blocked on a
	// browser it cannot use.
	takeoverUntil time.Time
	takeover      bool
}

// holding reports whether an operator currently holds the session. Expiry is
// evaluated on read, so a forgotten takeover self-heals without a timer.
func (s *browserSession) holding() bool {
	return s.takeover && time.Now().Before(s.takeoverUntil)
}

type proxyState struct {
	mu          sync.Mutex
	token       string
	connections map[net.Conn]struct{}
}

func (p *proxyState) begin(token string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.token = token
}

func (p *proxyState) end() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.token = ""
	for connection := range p.connections {
		_ = connection.Close()
	}
}

func (p *proxyState) add(connection net.Conn) (string, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token == "" {
		return "", false
	}
	p.connections[connection] = struct{}{}
	return p.token, true
}

func (p *proxyState) remove(connection net.Conn) {
	p.mu.Lock()
	delete(p.connections, connection)
	p.mu.Unlock()
}

func (s *browserSession) close() {
	if s.cli != nil {
		s.cli.close()
	}
	s.state.end()
	_ = s.proxy.Close()
	s.stopPage()
	s.stopAllocator()
}

func closeIdleSessions() {
	for key, session := range sessions {
		// A session under takeover can sit idle for minutes while the operator
		// reads a page; closing it would drop the login they are performing.
		if session.holding() {
			continue
		}
		if time.Since(session.lastUsed) > 5*time.Minute {
			session.close()
			delete(sessions, key)
		}
	}
}

func env(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}

func main() {
	rootCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	path := filepath.Join(socketDir, "control.sock")
	_ = os.Remove(path)
	listener, err := net.Listen("unix", path)
	if err != nil {
		panic(err)
	}
	if err := os.Chmod(path, 0600); err != nil {
		panic(err)
	}
	mux := http.NewServeMux()
	go func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for range ticker.C {
			executionMu.Lock()
			closeIdleSessions()
			executionMu.Unlock()
		}
	}()
	mux.HandleFunc("POST /files", fileHandler)
	mux.HandleFunc("POST /state", stateHandler)
	mux.HandleFunc("POST /run", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var input browser.Request
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			write(w, browser.Response{Error: "invalid browser request"})
			return
		}
		if !uuid.MatchString(input.TaskID) || input.AuthProfileID != "" && !uuid.MatchString(input.AuthProfileID) || len(input.ProxyToken) != 43 || len(input.URL) > 4096 || len(input.Actions) > 12 {
			write(w, browser.Response{Error: "invalid browser limits"})
			return
		}
		executionMu.Lock()
		defer executionMu.Unlock()
		result, err := run(r.Context(), input)
		if err != nil {
			result.Error = err.Error()
		}
		write(w, result)
	})
	// Operator takeover: a human drives the same page the worker uses. Every
	// handler takes executionMu so a frame cannot interleave with a chromedp
	// action on the same target.
	mux.HandleFunc("POST /frame", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
		var input browser.FrameRequest
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || !uuid.MatchString(input.TaskID) {
			write(w, browser.Frame{Error: "invalid frame request"})
			return
		}
		executionMu.Lock()
		defer executionMu.Unlock()
		var result browser.Frame
		err := safeBrowserCall(func() error {
			var frameErr error
			result, frameErr = captureFrame(r.Context(), input)
			return frameErr
		})
		if err != nil {
			result.Error = err.Error()
		}
		write(w, result)
	})
	mux.HandleFunc("POST /input", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var input browser.InputRequest
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || !uuid.MatchString(input.TaskID) || validateInputEvents(input.Events) != nil {
			write(w, browser.TakeoverState{Error: "invalid input request"})
			return
		}
		executionMu.Lock()
		defer executionMu.Unlock()
		err := safeBrowserCall(func() error { return applyInputs(r.Context(), input) })
		state := browser.TakeoverState{OK: err == nil}
		if err != nil {
			state.Error = err.Error()
		}
		write(w, state)
	})
	mux.HandleFunc("POST /takeover", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
		var input browser.TakeoverRequest
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || !uuid.MatchString(input.TaskID) || len(input.ProxyToken) != 43 {
			write(w, browser.TakeoverState{Error: "invalid takeover request"})
			return
		}
		executionMu.Lock()
		defer executionMu.Unlock()
		state, err := beginTakeover(r.Context(), input)
		if err != nil {
			state.Error = err.Error()
		}
		write(w, state)
	})
	mux.HandleFunc("POST /release", func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
		var input browser.FrameRequest
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil || !uuid.MatchString(input.TaskID) {
			write(w, browser.TakeoverState{Error: "invalid release request"})
			return
		}
		executionMu.Lock()
		defer executionMu.Unlock()
		state := endTakeover(input)
		write(w, state)
	})
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-rootCtx.Done()
		_ = server.Close()
		executionMu.Lock()
		for key, session := range sessions {
			session.close()
			delete(sessions, key)
		}
		executionMu.Unlock()
		_ = listener.Close()
		_ = os.Remove(path)
	}()
	err = server.Serve(listener)
	stop()
	<-shutdownDone
	if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
		panic(err)
	}
}

func write(w http.ResponseWriter, response any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

func run(ctx context.Context, input browser.Request) (browser.Response, error) {
	// An empty URL means "act on the page as it is". The fine-grained browser
	// tools (click / type / press / back) need that: they are sent after a
	// navigate, and re-navigating on every call would drop the page state and
	// invalidate the refs the model just read.
	if input.URL != "" && !strings.HasPrefix(input.URL, "http://") && !strings.HasPrefix(input.URL, "https://") {
		return browser.Response{}, errors.New("only HTTP(S) navigation is allowed")
	}
	closeIdleSessions()
	key := input.TaskID + ":" + input.AuthProfileID
	session := sessions[key]
	if session == nil {
		if profileInUse(key, profileFor(input.TaskID, input.AuthProfileID)) {
			return browser.Response{}, errors.New("该身份正被另一个任务使用；等它结束，或换一个身份再登录")
		}
		if len(sessions) >= maxSessions() {
			var oldest *browserSession
			for _, existing := range sessions {
				if oldest == nil || existing.lastUsed.Before(oldest.lastUsed) {
					oldest = existing
				}
			}
			oldest.close()
			delete(sessions, oldest.key)
		}
		var err error
		session, err = newSession(key, input.TaskID, input.AuthProfileID)
		if err != nil {
			return browser.Response{}, err
		}
		sessions[key] = session
	}
	// A worker must not drive a page the operator is holding: fail fast so the
	// direction can be re-planned instead of blocking for the takeover's length.
	if session.holding() {
		return browser.Response{}, errors.New("浏览器正被人工接管中，请先交还")
	}
	session.state.begin(input.ProxyToken)
	session.eventsMu.Lock()
	session.events = nil
	session.eventsMu.Unlock()
	defer func() {
		session.state.end()
		session.lastUsed = time.Now()
	}()
	opCtx, stop := context.WithTimeout(session.pageCtx, 45*time.Second)
	stopRequest := context.AfterFunc(ctx, stop)
	defer stopRequest()
	defer stop()
	result := browser.Response{}
	// A seeded identity is applied before the first navigation: cookies for the
	// target origin and any token header the stored identity carries. Without it
	// a task would have to log in again even though the identity exists.
	if input.Seed != nil && !session.seeded {
		// Cookies go through the CLI's own state-load: Playwright drives the page
		// from its own context, and cookies written with CDP into the default
		// context never reach it. Headers stay best-effort on top.
		if err := session.loadSeed(opCtx, input.Seed, input.URL); err != nil {
			return result, err
		}
		session.seeded = true
	}
	navigateCtx, stopNavigate := context.WithTimeout(opCtx, 20*time.Second)
	var err error
	switch {
	case input.URL == "":
	case session.cli != nil && session.lastURL == input.URL:
		// Snapshot refs belong to the page that produced them. Re-navigating the
		// same URL on every call would invalidate every ref the worker just read.
	case session.cli != nil:
		err = session.cli.Goto(navigateCtx, input.URL)
	default:
		err = chromedp.Do(navigateCtx, chromedp.Navigate(input.URL))
	}
	stopNavigate()
	if err != nil {
		return result, fmt.Errorf("navigate: %w", err)
	}
	session.lastURL = input.URL
	if kind := detectChallenge(opCtx); kind != "" {
		result.Blocked = kind
	}
	for _, action := range input.Actions {
		if len(action.Selector) > 512 || len(action.Value) > 8192 {
			return result, errors.New("browser action exceeds limits")
		}
		stepCtx, stopStep := context.WithTimeout(opCtx, 10*time.Second)
		var err error
		if (action.Type == "click" || action.Type == "fill") && action.Ref == "" && action.Selector == "" {
			// An empty target used to fall through to chromedp.CSS("") and surface
			// as "DOM Error while querying", which reads like a page problem.
			stopStep()
			return result, errors.New("action 需要 selector 或 ref")
		}
		if action.Ref != "" && session.snapshotRevision != session.revision {
			stopStep()
			return result, errors.New("页面在快照之后被操作过（人工接管或页面跳转），请重新 snapshot 再使用 ref")
		}
		switch action.Type {
		case "click":
			if session.cli != nil && action.Ref != "" {
				err = session.cli.Click(stepCtx, action.Ref)
			} else {
				err = chromedp.Do(stepCtx, chromedp.Click(chromedp.CSS(action.Selector)))
			}
		case "fill":
			if session.cli != nil && action.Ref != "" {
				err = session.cli.Fill(stepCtx, action.Ref, action.Value)
			} else {
				err = chromedp.Do(stepCtx, chromedp.SetValue(chromedp.CSS(action.Selector), action.Value))
			}
		case "type":
			if session.cli == nil {
				stopStep()
				return result, errors.New("type 需要 Playwright 驱动")
			}
			err = session.cli.Type(stepCtx, action.Value)
		case "press":
			if action.Value == "" {
				stopStep()
				return result, errors.New("press 需要按键名")
			}
			if session.cli != nil {
				err = session.cli.Press(stepCtx, action.Value)
			} else {
				err = chromedp.Do(stepCtx, chromedp.KeyEvent(action.Value))
			}
		case "exec":
			if session.cli == nil {
				stopStep()
				return result, errors.New("exec 需要 Playwright 驱动")
			}
			if err := validateExec(action.Exec, action.Args); err != nil {
				stopStep()
				return result, err
			}
			result.Output, err = session.cli.Exec(stepCtx, action.Exec, action.Args)
		case "back":
			if session.cli != nil {
				err = session.cli.Back(stepCtx)
			} else {
				err = chromedp.Do(stepCtx, chromedp.NavigateBack())
			}
			session.lastURL = ""
		case "wait":
			if action.Selector != "" {
				err = chromedp.Do(stepCtx, chromedp.WaitVisible(chromedp.CSS(action.Selector)))
			} else if action.Value != "" {
				// Text waits poll the rendered text; there is no DOM predicate for
				// "this sentence appeared" that survives a re-render.
				err = waitForText(stepCtx, action.Value)
			}
		case "snapshot":
			if session.cli != nil {
				result.Snapshot, result.Items, err = session.cli.Snapshot(stepCtx)
				if err == nil {
					session.snapshotRevision = session.revision
				}
			} else {
				result.HTML, err = chromedp.Run(stepCtx, chromedp.OuterHTML(chromedp.CSS("html")))
			}
		case "html":
			// Explicit full DOM, for the rare case a worker needs raw markup.
			result.HTML, err = chromedp.Run(stepCtx, chromedp.OuterHTML(chromedp.CSS("html")))
		case "screenshot":
			result.Screenshot, err = chromedp.Run(stepCtx, chromedp.CaptureScreenshot())
			result.CapturedAt = time.Now().UTC()
		default:
			stopStep()
			return result, errors.New("unsupported browser action")
		}
		stopStep()
		if err != nil {
			return result, fmt.Errorf("action %s: %w", action.Type, err)
		}
		if action.Type == "click" {
			select {
			case <-time.After(300 * time.Millisecond):
			case <-opCtx.Done():
				return result, opCtx.Err()
			}
		}
	}
	result.URL, err = chromedp.Run(opCtx, chromedp.Location())
	if err != nil {
		return result, err
	}
	result.Title, err = chromedp.Run(opCtx, chromedp.Title())
	if err != nil {
		return result, err
	}
	if len(result.HTML) > 64<<10 {
		result.HTML = result.HTML[:64<<10]
	}
	if len(result.Screenshot) > 4<<20 {
		return result, errors.New("screenshot exceeds 4 MiB")
	}
	session.eventsMu.Lock()
	result.Events = append([]browser.NetworkEvent(nil), session.events...)
	session.eventsMu.Unlock()
	return result, nil
}

func newSession(key, taskID, authProfileID string) (*browserSession, error) {
	proxy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	if authProfileID == "" {
		authProfileID = "default"
	}
	profile := profileFor(taskID, authProfileID)
	if err := os.MkdirAll(profile, 0700); err != nil {
		_ = proxy.Close()
		return nil, err
	}
	// The profile now outlives the container. Chromium's singleton lock records
	// the hostname and pid of the last owner, so after a rebuild it always looks
	// "in use by another computer" and refuses to start. One browser per profile
	// directory is enforced by the session key, so the stale lock is safe to drop.
	clearStaleProfileLock(profile)
	downloadDir := filepath.Join(profile, "downloads")
	if err := os.MkdirAll(downloadDir, 0700); err != nil {
		_ = proxy.Close()
		return nil, err
	}
	// Pin the debugging port: Playwright attaches over it, so it cannot be left
	// to Chromium's own choice.
	cdpPort, portErr := freePort()
	options := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(chromiumPath), chromedp.UserDataDir(profile),
		chromedp.Flag("download.default_directory", downloadDir),
		chromedp.ProxyServer("http://"+proxy.Addr().String()),
		chromedp.Flag("proxy-bypass-list", "<-loopback>"),
		chromedp.Flag("disable-quic", true), chromedp.Flag("disable-background-networking", true),
		chromedp.Flag("disable-extensions", true),
		// Origin TLS is verified by the task proxy. The browser only sees its
		// short-lived interception certificate inside a network-none container.
		chromedp.Flag("ignore-certificate-errors", true), chromedp.NoSandbox,
	)
	if portErr == nil {
		// A fixed port makes chromedp dial the websocket itself, which needs the
		// dialer that lives in the separate remote package.
		options = append(options, chromedp.Flag("remote-debugging-port", strconv.Itoa(cdpPort)), remote.WebSocket)
	}
	allocator, stopAllocator := chromedp.NewExecAllocator(context.Background(), options...)
	session := &browserSession{key: key, stopAllocator: stopAllocator, proxy: proxy, state: &proxyState{connections: map[net.Conn]struct{}{}}, lastUsed: time.Now(), snapshotRevision: -1, profile: profile}
	go serveProxy(proxy, session.state)
	pageCtx, stopPage := chromedp.NewContext(allocator, chromedp.WithListener(func(event any) {
		session.eventsMu.Lock()
		defer session.eventsMu.Unlock()
		if len(session.events) >= 200 {
			return
		}
		switch e := event.(type) {
		case *network.EventRequestWillBeSent:
			session.events = append(session.events, browser.NetworkEvent{RequestID: string(e.RequestID), URL: e.Request.URL, Method: e.Request.Method})
		case *network.EventResponseReceived:
			session.events = append(session.events, browser.NetworkEvent{RequestID: string(e.RequestID), URL: e.Response.URL, Status: e.Response.Status})
		}
	}))
	session.pageCtx, session.stopPage = pageCtx, stopPage
	if _, err := chromedp.Run(pageCtx, chromedp.Title()); err != nil {
		session.close()
		return nil, err
	}
	if portErr == nil {
		session.cdpURL = fmt.Sprintf("http://127.0.0.1:%d", cdpPort)
	} else {
		session.cdpURL = readDevToolsPort(profile)
	}
	if browserDriver() == "playwright" {
		session.cli = newPlaywrightCLI(safeSessionName(taskID, authProfileID), session.cdpURL)
	}
	if _, err := chromedp.CallBrowser(pageCtx, cdbrowser.SetDownloadBehavior, cdbrowser.SetDownloadBehaviorParams{Behavior: cdbrowser.SetDownloadBehaviorBehaviorDeny}); err != nil {
		session.close()
		return nil, err
	}
	return session, nil
}

func serveProxy(listener net.Listener, state *proxyState) {
	for {
		client, err := listener.Accept()
		if err != nil {
			return
		}
		token, active := state.add(client)
		if !active {
			_, _ = io.WriteString(client, "HTTP/1.1 407 Proxy Authentication Required\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
			_ = client.Close()
			continue
		}
		go func() {
			defer state.remove(client)
			defer client.Close()
			if err := relay(client, token); err != nil {
				_, _ = io.WriteString(client, "HTTP/1.1 502 Bad Gateway\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
			}
		}()
	}
}

func relay(client net.Conn, token string) error {
	_ = client.SetDeadline(time.Now().Add(75 * time.Second))
	reader := bufio.NewReader(client)
	first, err := reader.ReadString('\n')
	if err != nil || len(first) > 8192 || !strings.HasSuffix(first, "\r\n") {
		return errors.New("invalid proxy request")
	}
	connect := strings.HasPrefix(first, "CONNECT ")
	var headers strings.Builder
	headers.WriteString(first)
	for headers.Len() < 64<<10 {
		line, err := reader.ReadString('\n')
		if err != nil || !strings.HasSuffix(line, "\r\n") {
			return errors.New("invalid proxy header")
		}
		if line == "\r\n" {
			break
		}
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") || !strings.Contains(line, ":") {
			return errors.New("invalid proxy header")
		}
		name := strings.ToLower(strings.SplitN(line, ":", 2)[0])
		if name != "proxy-authorization" && name != "proxy-connection" && name != "connection" {
			headers.WriteString(line)
		}
	}
	if headers.Len() >= 64<<10 {
		return errors.New("proxy headers exceed limit")
	}
	upstream, err := net.DialTimeout("unix", filepath.Join(socketDir, "proxy.sock"), 5*time.Second)
	if err != nil {
		return err
	}
	defer upstream.Close()
	_ = upstream.SetDeadline(time.Now().Add(75 * time.Second))
	headers.WriteString("Proxy-Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte("tianfa:"+token)) + "\r\n")
	if !connect {
		headers.WriteString("Connection: close\r\n")
	}
	headers.WriteString("\r\n")
	if _, err := io.WriteString(upstream, headers.String()); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(upstream, reader)
		if c, ok := upstream.(*net.UnixConn); ok {
			_ = c.CloseWrite()
		}
		close(done)
	}()
	_, err = io.Copy(client, upstream)
	_ = client.Close()
	<-done
	return err
}

// --- operator takeover ---

func sessionKey(taskID, authProfileID string) string {
	return taskID + ":" + authProfileID
}

func liveSession(taskID, authProfileID string) (*browserSession, error) {
	session := sessions[sessionKey(taskID, authProfileID)]
	if session == nil {
		return nil, errors.New("该任务没有正在运行的浏览器会话；先让 Worker 打开一次页面，或从任务页重新发起浏览器动作")
	}
	return session, nil
}

// validateInputEvents bounds the takeover channel. Coordinates are clipped
// rather than rejected: a click one pixel outside the viewport is harmless, but
// an unbounded batch is not.
func validateInputEvents(events []browser.InputEvent) error {
	if len(events) == 0 || len(events) > 32 {
		return errors.New("input batch must be 1-32 events")
	}
	for _, event := range events {
		switch event.Type {
		case "click", "move", "scroll":
			if event.X < 0 || event.Y < 0 || event.X > 20000 || event.Y > 20000 {
				return errors.New("input coordinate out of range")
			}
		case "text":
			if len(event.Text) == 0 || len(event.Text) > 4096 {
				return errors.New("text input out of range")
			}
		case "key":
			if len(event.Key) == 0 || len(event.Key) > 32 {
				return errors.New("key out of range")
			}
		default:
			return errors.New("unsupported input event")
		}
	}
	return nil
}

func captureFrame(ctx context.Context, input browser.FrameRequest) (browser.Frame, error) {
	session, err := liveSession(input.TaskID, input.AuthProfileID)
	if err != nil {
		return browser.Frame{}, err
	}
	opCtx, stop := context.WithTimeout(session.pageCtx, 10*time.Second)
	defer stop()
	var width, height int
	metrics, err := chromedp.Call(opCtx, page.GetLayoutMetrics, cdp.Empty{})
	if err == nil && metrics.CSSLayoutViewport != nil {
		width = int(metrics.CSSLayoutViewport.ClientWidth)
		height = int(metrics.CSSLayoutViewport.ClientHeight)
	}
	quality := int64(60)
	shot, err := chromedp.Call(opCtx, page.CaptureScreenshot, page.CaptureScreenshotParams{
		Format:  page.CaptureScreenshotFormatJpeg,
		Quality: &quality,
	})
	if err != nil {
		return browser.Frame{}, err
	}
	location, _ := chromedp.Run(opCtx, chromedp.Location())
	title, _ := chromedp.Run(opCtx, chromedp.Title())
	session.lastUsed = time.Now()
	return browser.Frame{Image: shot.Data, Width: width, Height: height, URL: location, Title: title, TakenOver: session.holding(), At: time.Now().UTC()}, nil
}

func applyInputs(ctx context.Context, req browser.InputRequest) error {
	session, err := liveSession(req.TaskID, req.AuthProfileID)
	if err != nil {
		return err
	}
	if !session.holding() {
		return errors.New("该会话未处于接管状态，输入已拒绝")
	}
	// The page moves under the worker's feet: every ref it read earlier may now
	// point at something else.
	session.revision++
	opCtx, stop := context.WithTimeout(session.pageCtx, 15*time.Second)
	defer stop()
	for _, event := range req.Events {
		var err error
		switch event.Type {
		case "click":
			err = clickAt(opCtx, event.X, event.Y)
		case "move":
			_, err = chromedp.Call(opCtx, input.DispatchMouseEvent, input.DispatchMouseEventParams{
				Type: input.DispatchMouseEventTypeMouseMoved, X: event.X, Y: event.Y,
			})
		case "scroll":
			// CDP rejects a wheel event unless both deltas are present, and the
			// params struct drops zero values, so a pure vertical scroll cannot be
			// expressed there. Scrolling the window is what a person does on these
			// pages anyway.
			delta := event.DeltaY
			if delta == 0 {
				delta = 240
			}
			_, err = chromedp.Run(opCtx, chromedp.Evaluate[any](fmt.Sprintf("window.scrollBy(0, %d)", int(delta))))
		case "text":
			_, err = chromedp.Call(opCtx, input.InsertText, input.InsertTextParams{Text: event.Text})
		case "key":
			_, err = chromedp.Run(opCtx, chromedp.KeyEvent(event.Key))
		}
		if err != nil {
			return err
		}
	}
	session.lastUsed = time.Now()
	return nil
}

// beginTakeover installs the operator's proxy token on the session. The token is
// what makes the human's requests recorded and scope-checked; without it the
// per-session listener would refuse every connection.
func beginTakeover(ctx context.Context, input browser.TakeoverRequest) (browser.TakeoverState, error) {
	session, err := liveSession(input.TaskID, input.AuthProfileID)
	if err != nil {
		return browser.TakeoverState{}, err
	}
	seconds := input.Seconds
	if seconds <= 0 || seconds > 1800 {
		seconds = 900
	}
	session.state.begin(input.ProxyToken)
	session.takeover = true
	session.takeoverUntil = time.Now().Add(time.Duration(seconds) * time.Second)
	session.lastUsed = time.Now()
	opCtx, stop := context.WithTimeout(session.pageCtx, 5*time.Second)
	defer stop()
	location, _ := chromedp.Run(opCtx, chromedp.Location())
	return browser.TakeoverState{OK: true, TakenOver: true, ReleaseAt: session.takeoverUntil.UTC().Format(time.RFC3339), URL: location}, nil
}

func endTakeover(input browser.FrameRequest) browser.TakeoverState {
	session := sessions[sessionKey(input.TaskID, input.AuthProfileID)]
	if session == nil {
		return browser.TakeoverState{OK: true}
	}
	session.state.end()
	session.takeover = false
	session.takeoverUntil = time.Time{}
	session.lastUsed = time.Now()
	return browser.TakeoverState{OK: true}
}

// clickAt sends the full press/release pair: a bare press leaves the page
// thinking the button is still down, and the next navigation behaves oddly.
func clickAt(ctx context.Context, x, y float64) error {
	if _, err := chromedp.Call(ctx, input.DispatchMouseEvent, input.DispatchMouseEventParams{
		Type: input.DispatchMouseEventTypeMouseMoved, X: x, Y: y,
	}); err != nil {
		return err
	}
	if _, err := chromedp.Call(ctx, input.DispatchMouseEvent, input.DispatchMouseEventParams{
		Type: input.DispatchMouseEventTypeMousePressed, X: x, Y: y,
		Button: input.MouseButtonLeft, ClickCount: 1,
	}); err != nil {
		return err
	}
	_, err := chromedp.Call(ctx, input.DispatchMouseEvent, input.DispatchMouseEventParams{
		Type: input.DispatchMouseEventTypeMouseReleased, X: x, Y: y,
		Button: input.MouseButtonLeft, ClickCount: 1,
	})
	return err
}

// safeBrowserCall keeps a chromedp panic from taking down the daemon: the
// session is shared with every other run of the task, and losing it would drop
// an operator's half-finished login.
func safeBrowserCall(fn func() error) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			err = fmt.Errorf("浏览器动作异常: %v", recovered)
		}
	}()
	return fn()
}

// safeSessionName builds a Playwright session id that survives a shell: task and
// profile are UUIDs and local names, but the CLI argument must never carry a
// space or a slash.
func safeSessionName(taskID, authProfileID string) string {
	name := taskID + "-" + authProfileID
	name = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			return r
		default:
			return '-'
		}
	}, name)
	if len(name) > 64 {
		name = name[:64]
	}
	return name
}

func clearStaleProfileLock(profile string) {
	for _, name := range []string{"SingletonLock", "SingletonSocket", "SingletonCookie"} {
		_ = os.Remove(filepath.Join(profile, name))
	}
}

// challengeScript looks for the widgets that only a human can operate. It is a
// heuristic: a false negative costs one wasted retry, a false positive parks a
// healthy direction for the operator, so the patterns are vendor-specific.
const challengeScript = `(() => {
  const hit = (sel, kind) => document.querySelector(sel) ? kind : "";
  const text = (document.body?.innerText || "").slice(0, 20000);
  return hit('iframe[src*="recaptcha"]', "recaptcha")
    || hit('iframe[src*="hcaptcha"]', "hcaptcha")
    || hit('iframe[src*="turnstile"]', "turnstile")
    || hit('.geetest_panel, .geetest_widget, #nc_1_wrapper, .nc-container', "slider")
    || hit('[class*="captcha"], [id*="captcha"]', "captcha")
    || (/验证码|请输入.{0,6}码|滑动.{0,4}验证|拖动.{0,4}滑块/.test(text) ? "captcha-text" : "");
})()`

func detectChallenge(ctx context.Context) string {
	if ctx.Err() != nil {
		return ""
	}
	kind, err := chromedp.Run(ctx, chromedp.Evaluate[string](challengeScript))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(kind)
}

const textWaitScript = `(() => document.body ? document.body.innerText : "")()`

func waitForText(ctx context.Context, text string) error {
	deadline := time.Now().Add(8 * time.Second)
	for {
		body, err := chromedp.Run(ctx, chromedp.Evaluate[string](textWaitScript))
		if err == nil && strings.Contains(body, text) {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("等待文本超时：" + text)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
}

// maxSessions bounds how many browsers may live at once. Two was a guess that
// made parallel tasks evict each other; the operator can raise it.
func maxSessions() int {
	raw := strings.TrimSpace(os.Getenv("TIANFA_BROWSER_MAX_SESSIONS"))
	if raw == "" {
		return 4
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 32 {
		return 4
	}
	return n
}

// profileFor decides where a browser keeps its profile. A named identity gets a
// directory of its own, so a login survives into the next task that uses the
// same identity; an anonymous session stays scoped to its task.
func profileFor(taskID, authProfileID string) string {
	if strings.TrimSpace(authProfileID) != "" {
		return filepath.Join(profileDir, "identities", authProfileID)
	}
	return filepath.Join(profileDir, "tasks", taskID)
}

// profileInUse reports whether another live session already owns this profile
// directory. Chromium keeps a singleton lock per profile, so two browsers on one
// directory would fight; the caller is told instead of silently sharing.
func profileInUse(key, profile string) bool {
	clean := filepath.Clean(profile)
	for existingKey, session := range sessions {
		if existingKey == key || session == nil {
			continue
		}
		if filepath.Clean(session.profile) == clean {
			return true
		}
	}
	return false
}

// applySeed writes the stored identity into the page's browser context.
func applySeed(ctx context.Context, seed *browser.Seed, pageURL string) error {
	if seed == nil {
		return nil
	}
	_, err := chromedp.Run(ctx, chromedp.Action[chromedp.Void](func(ctx context.Context, t *chromedp.Target) (chromedp.Void, error) {
		for _, c := range seed.Cookies {
			params := network.SetCookieParams{Name: c.Name, Value: c.Value}
			if c.Domain != "" {
				params.Domain = c.Domain
			}
			// A cookie without a path is only sent to "/" on some paths; pin it so
			// the export of a session under /#/route still applies to API calls.
			params.Path = "/"
			if c.Path != "" && c.Path != "/" {
				params.Path = c.Path
			}
			if params.Domain == "" && pageURL != "" {
				params.URL = pageURL
			}
			httpOnly, secure := c.HTTPOnly, c.Secure
			params.HTTPOnly = &httpOnly
			params.Secure = &secure
			if _, err := cdp.Call(ctx, t, network.SetCookie, params); err != nil {
				return chromedp.Void{}, err
			}
		}
		if len(seed.Headers) > 0 {
			headers := network.Headers{}
			for name, value := range seed.Headers {
				headers[name] = value
			}
			params := network.SetExtraHTTPHeadersParams{Headers: headers}
			if _, err := cdp.Call(ctx, t, network.SetExtraHTTPHeaders, params); err != nil {
				return chromedp.Void{}, err
			}
		}
		return chromedp.Void{}, nil
	}))
	return err
}

// loadSeed applies a stored identity to the page the CLI will drive.
func (s *browserSession) loadSeed(ctx context.Context, seed *browser.Seed, pageURL string) error {
	if seed == nil {
		return nil
	}
	if s.cli != nil && len(seed.Cookies) > 0 {
		state := map[string]any{"cookies": []map[string]any{}, "origins": []any{}}
		cookies := []map[string]any{}
		for _, c := range seed.Cookies {
			item := map[string]any{"name": c.Name, "value": c.Value, "path": "/"}
			if c.Domain != "" {
				item["domain"] = c.Domain
			}
			if c.Path != "" {
				item["path"] = c.Path
			}
			item["httpOnly"] = c.HTTPOnly
			item["secure"] = c.Secure
			// Playwright validates the storage-state schema strictly: a cookie
			// without expires/sameSite is rejected and the whole load is a no-op.
			item["expires"] = -1
			item["sameSite"] = "Lax"
			cookies = append(cookies, item)
		}
		state["cookies"] = cookies
		raw, err := json.Marshal(state)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(fileRoot, 0o700); err != nil {
			return err
		}
		name := "seed-" + strconv.FormatInt(time.Now().UnixNano(), 10) + ".json"
		path := filepath.Join(fileRoot, name)
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			return err
		}
		defer os.Remove(path)
		if _, err := s.cli.Exec(ctx, "state-load", []string{name}); err != nil {
			return err
		}
	}
	if len(seed.Headers) > 0 {
		return applySeed(ctx, seed, pageURL)
	}
	return nil
}
