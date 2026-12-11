package recordproxy

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/egress"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/policy"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/X9st/TianFaSRC/internal/traffic"
)

type Proxy struct {
	CA                 *CA
	Tokens             TokenStore
	Tasks              task.Store
	Traffic            traffic.Store
	Enforcer           policy.Enforcer
	TestOnlyTLSRootCAs *x509.CertPool
	IdentityHeaders    func(context.Context, Session, string) (map[string]string, error)
	// Throttle paces egress per host and pauses targets that keep returning
	// 429/503. Nil disables it (tests, and labs with TIANFA_EGRESS_QPS=0).
	Throttle *egress.Throttle
}

func proxyPassword(r *http.Request) string {
	value := r.Header.Get("Proxy-Authorization")
	if !strings.HasPrefix(value, "Basic ") {
		return ""
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value, "Basic "))
	if err != nil {
		return ""
	}
	name, password, ok := strings.Cut(string(decoded), ":")
	if !ok || name != "tianfa" {
		return ""
	}
	return password
}

func (p Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if p.CA == nil || p.Tokens.Pool == nil {
		http.Error(w, "proxy unavailable", http.StatusServiceUnavailable)
		return
	}
	session, err := p.Tokens.Authenticate(r.Context(), proxyPassword(r))
	if err != nil {
		w.Header().Set("Proxy-Authenticate", `Basic realm="TianFa task proxy"`)
		http.Error(w, "proxy authentication required", http.StatusProxyAuthRequired)
		return
	}
	if r.Method == http.MethodConnect {
		p.connect(w, r, session)
		return
	}
	if !r.URL.IsAbs() || r.URL.Scheme != "http" {
		http.Error(w, "absolute HTTP URL required", http.StatusBadRequest)
		return
	}
	result, err := p.forward(r.Context(), session, r, r.URL.String())
	if err != nil {
		slog.Warn("proxy request denied", "url", r.URL.String(), "run_id", session.RunID, "task_id", session.TaskID, "reason", err.Error())
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	for key, values := range result.Header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.Header().Set("Via", "1.1 TianFa")
	w.WriteHeader(result.StatusCode)
	_, _ = w.Write(result.Body)
}

func (p Proxy) connect(w http.ResponseWriter, r *http.Request, session Session) {
	host, port, err := net.SplitHostPort(r.Host)
	if err != nil || host == "" || port == "" {
		http.Error(w, "invalid CONNECT target", 400)
		return
	}
	if session.Scope == "mcp" {
		if !mcpHostAllowed(host, session.AllowedHosts) {
			p.auditMCPDenied(r.Context(), session, "https://"+net.JoinHostPort(host, port)+"/", errors.New("MCP 目标不在 allowed_hosts"))
			http.Error(w, "MCP 目标不在 allowed_hosts", 403)
			return
		}
	} else {
		detail, err := p.Tasks.Get(r.Context(), session.OrganizationID, session.TaskID)
		if err != nil {
			http.Error(w, "task unavailable", 403)
			return
		}
		if _, err := p.Enforcer.Authorize(r.Context(), "https://"+net.JoinHostPort(host, port)+"/", detail.Scope, detail.Task.ScopeVersion); err != nil {
			p.auditDenied(r.Context(), session, "https://"+net.JoinHostPort(host, port)+"/", err)
			http.Error(w, err.Error(), 403)
			return
		}
	}
	certificate, err := p.CA.HostCertificate(host)
	if err != nil {
		http.Error(w, "certificate failure", 503)
		return
	}
	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "CONNECT unsupported", 503)
		return
	}
	connection, buffer, err := hijacker.Hijack()
	if err != nil {
		return
	}
	defer connection.Close()
	_, _ = buffer.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
	if err := buffer.Flush(); err != nil {
		return
	}
	_ = connection.SetReadDeadline(time.Now().Add(8 * time.Second))
	first, err := buffer.Reader.Peek(1)
	if err != nil {
		return
	}
	if first[0] != 0x16 {
		p.auditDenied(r.Context(), session, "https://"+r.Host+"/", errors.New("CONNECT 仅允许 TLS，不支持明文协议升级"))
		return
	}
	tlsConn := tls.Server(bufferedConn{Conn: connection, reader: buffer.Reader}, &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12})
	if err := tlsConn.HandshakeContext(r.Context()); err != nil {
		return
	}
	defer tlsConn.Close()
	reader := bufio.NewReader(tlsConn)
	writer := bufio.NewWriter(tlsConn)
	for {
		_ = tlsConn.SetReadDeadline(time.Now().Add(60 * time.Second))
		request, err := http.ReadRequest(reader)
		if err != nil {
			return
		}
		if request.URL.IsAbs() || !sameHost(request.Host, r.Host) {
			_ = writeTunnelError(writer, 403, "tunnel host mismatch")
			return
		}
		urlText := "https://" + r.Host + request.URL.RequestURI()
		requestCtx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
		currentSession, authErr := p.Tokens.Authenticate(requestCtx, proxyPassword(r))
		if authErr != nil {
			cancel()
			_ = writeTunnelError(writer, 407, "proxy token expired or revoked")
			return
		}
		result, callErr := p.forward(requestCtx, currentSession, request, urlText)
		cancel()
		_ = request.Body.Close()
		if callErr != nil {
			_ = writeTunnelError(writer, 403, callErr.Error())
			return
		}
		response := &http.Response{StatusCode: result.StatusCode, Status: fmt.Sprintf("%d %s", result.StatusCode, http.StatusText(result.StatusCode)), Header: result.Header, Body: io.NopCloser(bytes.NewReader(result.Body)), ContentLength: int64(len(result.Body)), ProtoMajor: 1, ProtoMinor: 1}
		response.Header.Set("Via", "1.1 TianFa")
		if err := response.Write(writer); err != nil {
			return
		}
		if err := writer.Flush(); err != nil {
			return
		}
		if request.Close {
			return
		}
	}
}

type bufferedConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c bufferedConn) Read(p []byte) (int, error) { return c.reader.Read(p) }

func sameHost(left, right string) bool {
	a, ap, ae := net.SplitHostPort(left)
	b, bp, be := net.SplitHostPort(right)
	if ae != nil {
		a = left
		ap = "443"
	}
	if be != nil {
		b = right
		bp = "443"
	}
	return strings.EqualFold(strings.TrimSuffix(a, "."), strings.TrimSuffix(b, ".")) && ap == bp
}
func writeTunnelError(writer *bufio.Writer, status int, message string) error {
	response := &http.Response{StatusCode: status, Status: fmt.Sprintf("%d %s", status, http.StatusText(status)), Header: http.Header{"Content-Type": {"text/plain; charset=utf-8"}}, Body: io.NopCloser(strings.NewReader(message)), ContentLength: int64(len(message)), ProtoMajor: 1, ProtoMinor: 1, Close: true}
	if err := response.Write(writer); err != nil {
		return err
	}
	return writer.Flush()
}

type forwarded struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

func protocolUpgrade(request *http.Request) bool {
	for header, values := range request.Header {
		if strings.EqualFold(header, "Upgrade") || strings.EqualFold(header, "Sec-WebSocket-Key") {
			return true
		}
		if strings.EqualFold(header, "Connection") || strings.EqualFold(header, "Proxy-Connection") {
			for _, value := range values {
				for _, token := range strings.Split(value, ",") {
					if strings.EqualFold(strings.TrimSpace(token), "upgrade") {
						return true
					}
				}
			}
		}
	}
	return false
}

func (p Proxy) forward(ctx context.Context, session Session, request *http.Request, rawURL string) (forwarded, error) {
	if session.Scope == "mcp" {
		return p.forwardMCP(ctx, session, request, rawURL)
	}
	switch request.Method {
	case http.MethodGet, http.MethodHead:
	case http.MethodOptions, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		// Worker mutations must name the tool call that caused them. A takeover
		// token has no call by design; requiring one made the operator's login
		// POST look read-only, which silently defeated the whole feature.
		if !session.AllowsMutation || (session.ToolCallID == "" && !session.Operator) {
			err := errors.New("记录代理只读令牌仅允许 GET/HEAD")
			p.auditDenied(ctx, session, rawURL, err)
			return forwarded{}, err
		}
	default:
		err := errors.New("记录代理不支持此 HTTP 方法")
		p.auditDenied(ctx, session, rawURL, err)
		return forwarded{}, err
	}
	if protocolUpgrade(request) {
		err := errors.New("记录代理不支持协议升级")
		p.auditDenied(ctx, session, rawURL, err)
		return forwarded{}, err
	}
	detail, err := p.Tasks.Get(ctx, session.OrganizationID, session.TaskID)
	if err != nil {
		return forwarded{}, err
	}
	target, err := p.Enforcer.Authorize(ctx, rawURL, detail.Scope, detail.Task.ScopeVersion)
	if err != nil {
		p.auditDenied(ctx, session, rawURL, err)
		return forwarded{}, err
	}
	// Pause first, then pace. The breaker is shared state derived from traffic,
	// so one worker hitting a WAF wall slows every worker on that host.
	if p.Throttle != nil {
		if wait, open := p.Throttle.Breaker(ctx, session.TaskID, target.Host); open {
			p.Throttle.RecordCircuitOpen(ctx, session.OrganizationID, session.TaskID, target.Host, wait)
			err := fmt.Errorf("%w：%s 连续返回 429/503，%s 后重试", egress.ErrCircuitOpen, target.Host, wait.Round(time.Second))
			p.auditDenied(ctx, session, rawURL, err)
			return forwarded{}, err
		}
		if err := p.Throttle.Wait(ctx, target.Host); err != nil {
			p.auditDenied(ctx, session, rawURL, err)
			return forwarded{}, err
		}
	}
	var body []byte
	if request.Body != nil {
		body, err = io.ReadAll(io.LimitReader(request.Body, (1<<20)+1))
		if err != nil || len(body) > 1<<20 {
			return forwarded{}, errors.New("记录代理请求正文超过 1 MiB")
		}
	}
	if (request.Method == http.MethodGet || request.Method == http.MethodHead) && len(body) != 0 {
		return forwarded{}, errors.New("GET/HEAD 请求不能携带正文")
	}
	outbound, err := http.NewRequestWithContext(ctx, request.Method, target.URL.String(), bytes.NewReader(body))
	if err != nil {
		return forwarded{}, err
	}
	outbound.Header = request.Header.Clone()
	outbound.Header.Del("Proxy-Authorization")
	outbound.Header.Del("Connection")
	outbound.Header.Del("Proxy-Connection")
	outbound.Header.Del("Keep-Alive")
	outbound.Header.Del("Transfer-Encoding")
	if session.AuthProfileID != "" && browserIdentityOrigin(rawURL) == session.AuthOrigin {
		if p.IdentityHeaders == nil {
			return forwarded{}, errors.New("记录代理未配置认证身份读取器")
		}
		identityHeaders, err := p.IdentityHeaders(ctx, session, rawURL)
		if err != nil {
			return forwarded{}, err
		}
		for name, value := range identityHeaders {
			outbound.Header.Set(name, value)
		}
	}
	requestRaw, err := httputil.DumpRequestOut(outbound, true)
	if err != nil {
		return forwarded{}, err
	}
	address := target.Addresses[0]
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, TLSClientConfig: &tls.Config{RootCAs: p.TestOnlyTLSRootCAs, MinVersion: tls.VersionTLS12}, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialer.DialContext(ctx, "tcp", net.JoinHostPort(address.String(), strconv.Itoa(target.Port)))
	}}
	defer transport.CloseIdleConnections()
	requestedAt := time.Now()
	response, err := transport.RoundTrip(outbound)
	if err != nil {
		return forwarded{}, err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusSwitchingProtocols {
		return forwarded{}, errors.New("记录代理不支持协议升级响应")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, (16<<20)+1))
	if err != nil {
		return forwarded{}, err
	}
	if len(data) > 16<<20 {
		return forwarded{}, errors.New("响应超过 16 MiB 上限")
	}
	respondedAt := time.Now()
	response.Body = io.NopCloser(bytes.NewReader(data))
	responseRaw, err := httputil.DumpResponse(response, true)
	if err != nil {
		return forwarded{}, err
	}
	latest, err := p.Tasks.Get(ctx, session.OrganizationID, session.TaskID)
	if err != nil || latest.Task.ScopeVersion != detail.Task.ScopeVersion {
		return forwarded{}, policy.ErrOutOfScope
	}
	tlsInfo := map[string]any{}
	if response.TLS != nil {
		tlsInfo = map[string]any{"version": response.TLS.Version, "cipher_suite": response.TLS.CipherSuite, "server_name": response.TLS.ServerName, "negotiated_protocol": response.TLS.NegotiatedProtocol}
	}
	_, err = p.Traffic.Record(ctx, traffic.RecordInput{OrganizationID: session.OrganizationID, TaskID: session.TaskID, RunID: session.RunID, IntentID: session.IntentID, ToolCallID: session.ToolCallID, Method: outbound.Method, URL: target.URL.String(), RemoteIP: address.String(), StatusCode: response.StatusCode, TLS: tlsInfo, RequestHeaders: outbound.Header, ResponseHeaders: response.Header, RequestRaw: requestRaw, ResponseRaw: responseRaw, RequestedAt: requestedAt, RespondedAt: respondedAt})
	if err != nil {
		return forwarded{}, err
	}
	return forwarded{StatusCode: response.StatusCode, Header: response.Header.Clone(), Body: data}, nil
}

func mcpHostAllowed(host string, allowed []string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if host == "" {
		return false
	}
	for _, raw := range allowed {
		item := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
		if item == "" {
			continue
		}
		if strings.HasPrefix(item, "*.") {
			suffix := item[1:]
			if strings.HasSuffix(host, suffix) && host != strings.TrimPrefix(suffix, ".") {
				return true
			}
			continue
		}
		if host == item {
			return true
		}
	}
	return false
}

// forwardMCP proxies a request for an MCP server. It has no task and no scope
// version; the only destination policy is the token's allowed_hosts. Redirects
// are not followed, so a 302 cannot hop to an unlisted host.
func (p Proxy) forwardMCP(ctx context.Context, session Session, request *http.Request, rawURL string) (forwarded, error) {
	target, err := url.Parse(rawURL)
	if err != nil || target.Hostname() == "" || (target.Scheme != "http" && target.Scheme != "https") {
		return forwarded{}, errors.New("MCP 代理目标无效")
	}
	if !mcpHostAllowed(target.Hostname(), session.AllowedHosts) {
		err := errors.New("MCP 目标不在 allowed_hosts")
		p.auditMCPDenied(ctx, session, rawURL, err)
		return forwarded{}, err
	}
	// allowed_hosts is a string list, which cannot stop a name that resolves to
	// the metadata service or a private address. Resolve once, refuse internal
	// addresses, and dial the address that was checked. An operator who runs MCP
	// servers on a private network opts in with TIANFA_MCP_ALLOW_PRIVATE.
	destination := p.Enforcer
	if os.Getenv("TIANFA_MCP_ALLOW_PRIVATE") != "" {
		destination.TestOnlyAllowPrivate = true
	}
	addresses, err := destination.CheckDestination(ctx, target.Hostname())
	if err != nil {
		p.auditMCPDenied(ctx, session, rawURL, err)
		return forwarded{}, err
	}
	port := 80
	if target.Scheme == "https" {
		port = 443
	}
	if value := target.Port(); value != "" {
		parsed, parseErr := strconv.Atoi(value)
		if parseErr != nil || parsed < 1 || parsed > 65535 {
			return forwarded{}, errors.New("MCP 代理端口无效")
		}
		port = parsed
	}
	switch request.Method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions:
	default:
		return forwarded{}, errors.New("MCP 代理不支持此 HTTP 方法")
	}
	if protocolUpgrade(request) {
		return forwarded{}, errors.New("MCP 代理不支持协议升级")
	}
	var body []byte
	if request.Body != nil {
		body, err = io.ReadAll(io.LimitReader(request.Body, (1<<20)+1))
		if err != nil || len(body) > 1<<20 {
			return forwarded{}, errors.New("MCP 请求正文超过 1 MiB")
		}
	}
	outbound, err := http.NewRequestWithContext(ctx, request.Method, target.String(), bytes.NewReader(body))
	if err != nil {
		return forwarded{}, err
	}
	outbound.Header = request.Header.Clone()
	outbound.Header.Del("Proxy-Authorization")
	outbound.Header.Del("Proxy-Connection")
	outbound.Header.Del("Connection")
	outbound.Header.Del("Keep-Alive")
	transport := &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
		TLSClientConfig:   &tls.Config{RootCAs: p.TestOnlyTLSRootCAs, MinVersion: tls.VersionTLS12},
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			dialer := &net.Dialer{Timeout: 8 * time.Second}
			return dialer.DialContext(ctx, "tcp", net.JoinHostPort(addresses[0].String(), strconv.Itoa(port)))
		},
	}
	defer transport.CloseIdleConnections()
	response, err := transport.RoundTrip(outbound)
	if err != nil {
		return forwarded{}, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(io.LimitReader(response.Body, (16<<20)+1))
	if err != nil {
		return forwarded{}, err
	}
	if len(data) > 16<<20 {
		return forwarded{}, errors.New("MCP 响应超过 16 MiB 上限")
	}
	return forwarded{StatusCode: response.StatusCode, Header: response.Header.Clone(), Body: data}, nil
}

func (p Proxy) auditMCPDenied(ctx context.Context, session Session, rawURL string, reason error) {
	if p.Tokens.Pool == nil || session.MCPServerID == "" {
		return
	}
	target := rawURL
	if parsed, err := url.Parse(rawURL); err == nil {
		parsed.User, parsed.RawQuery, parsed.Fragment = nil, "", ""
		target = parsed.String()
	}
	auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, _ = p.Tokens.Pool.Exec(auditCtx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id,detail) VALUES($1,$2,NULL,'mcp.egress_blocked','mcp_server',$3,$4)`, identity.NewID(), session.OrganizationID, session.MCPServerID, map[string]any{"target": target, "reason": reason.Error()})
}

func browserIdentityOrigin(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil || u.Hostname() == "" {
		return ""
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	return strings.ToLower(u.Scheme + "://" + net.JoinHostPort(u.Hostname(), port))
}

func (p Proxy) auditDenied(ctx context.Context, session Session, rawURL string, reason error) {
	if p.Tokens.Pool == nil || session.ActorID == "" {
		return
	}
	// Avoid retaining query parameters and credentials in policy audit entries.
	target := rawURL
	if parsed, err := url.Parse(rawURL); err == nil {
		parsed.User, parsed.RawQuery, parsed.Fragment = nil, "", ""
		target = parsed.String()
	}
	auditCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_, _ = p.Tokens.Pool.Exec(auditCtx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id,detail) VALUES($1,$2,$3,'proxy.policy_blocked','task',$4,$5)`, identity.NewID(), session.OrganizationID, session.ActorID, session.TaskID, map[string]any{"target": target, "reason": reason.Error(), "tool_call_id": session.ToolCallID})
}
