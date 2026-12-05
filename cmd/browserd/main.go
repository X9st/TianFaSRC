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
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/X9st/TianFaSRC/internal/browser"
	cdbrowser "github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/chromedp"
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
	s.state.end()
	_ = s.proxy.Close()
	s.stopPage()
	s.stopAllocator()
}

func closeIdleSessions() {
	for key, session := range sessions {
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

func write(w http.ResponseWriter, response browser.Response) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

func run(ctx context.Context, input browser.Request) (browser.Response, error) {
	if !strings.HasPrefix(input.URL, "http://") && !strings.HasPrefix(input.URL, "https://") {
		return browser.Response{}, errors.New("only HTTP(S) navigation is allowed")
	}
	closeIdleSessions()
	key := input.TaskID + ":" + input.AuthProfileID
	session := sessions[key]
	if session == nil {
		if len(sessions) >= 2 {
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
	navigateCtx, stopNavigate := context.WithTimeout(opCtx, 20*time.Second)
	err := chromedp.Do(navigateCtx, chromedp.Navigate(input.URL))
	stopNavigate()
	if err != nil {
		return result, fmt.Errorf("navigate: %w", err)
	}
	for _, action := range input.Actions {
		if len(action.Selector) > 512 || len(action.Value) > 8192 {
			return result, errors.New("browser action exceeds limits")
		}
		stepCtx, stopStep := context.WithTimeout(opCtx, 10*time.Second)
		var err error
		switch action.Type {
		case "click":
			err = chromedp.Do(stepCtx, chromedp.Click(chromedp.CSS(action.Selector)))
		case "fill":
			err = chromedp.Do(stepCtx, chromedp.SetValue(chromedp.CSS(action.Selector), action.Value))
		case "wait":
			err = chromedp.Do(stepCtx, chromedp.WaitVisible(chromedp.CSS(action.Selector)))
		case "snapshot":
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
	profile := filepath.Join(profileDir, taskID, authProfileID)
	if err := os.MkdirAll(profile, 0700); err != nil {
		_ = proxy.Close()
		return nil, err
	}
	downloadDir := filepath.Join(profile, "downloads")
	if err := os.MkdirAll(downloadDir, 0700); err != nil {
		_ = proxy.Close()
		return nil, err
	}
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
	allocator, stopAllocator := chromedp.NewExecAllocator(context.Background(), options...)
	session := &browserSession{key: key, stopAllocator: stopAllocator, proxy: proxy, state: &proxyState{connections: map[net.Conn]struct{}{}}, lastUsed: time.Now()}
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
