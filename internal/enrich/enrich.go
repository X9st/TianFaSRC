// Package enrich adds DNS, HTTP, TLS and fingerprint attributes to an asset.
// Enrichment is best-effort: a failed probe records an error instead of
// blocking the tool call that created the asset.
package enrich

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/X9st/TianFaSRC/internal/policy"
	"github.com/X9st/TianFaSRC/internal/task"
)

type Enricher struct {
	Enforcer policy.Enforcer
	Timeout  time.Duration
	// Client is optional; tests use it to trust an httptest TLS certificate.
	// Production leaves it nil so normal certificate verification applies.
	Client *http.Client
}

var titlePattern = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
var generatorPattern = regexp.MustCompile(`(?is)<meta[^>]+name=["']generator["'][^>]+content=["']([^"']+)`)

func (e Enricher) Enrich(ctx context.Context, raw string, scopes []task.ScopeEntry, version int64) map[string]any {
	timeout := e.Timeout
	if timeout <= 0 {
		timeout = 6 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out := map[string]any{"checked_at": time.Now().UTC().Format(time.RFC3339)}
	target, err := normalize(raw)
	if err != nil {
		out["error"] = "invalid_url"
		return out
	}
	// Scope is enforced before any DNS or HTTP work: an asset outside the
	// authorized range must not become a probe target.
	authorized, err := e.Enforcer.Authorize(ctx, target.String(), scopes, version)
	if err != nil {
		out["error"] = "out_of_scope"
		return out
	}
	if ips, err := net.DefaultResolver.LookupHost(ctx, target.Hostname()); err == nil {
		sort.Strings(ips)
		if len(ips) > 8 {
			ips = ips[:8]
		}
		out["resolved_ips"] = ips
	}
	if target.Scheme == "https" {
		if info := tlsInfo(ctx, authorized); info != nil {
			out["tls"] = info
		}
	}
	// Authorize resolved the name once; the HTTP client must dial that address
	// rather than resolving again, or a DNS rebind between the check and the
	// request reaches the internal network. Redirects are re-authorized per hop
	// and pinned the same way.
	pinned := sync.Map{}
	pinTarget := func(item policy.Target) {
		pinned.Store(strings.ToLower(net.JoinHostPort(item.Host, strconv.Itoa(item.Port))), item.Addresses[0].String())
	}
	pinTarget(authorized)
	dialPinned := func(ctx context.Context, network, addr string) (net.Conn, error) {
		dialer := &net.Dialer{Timeout: timeout}
		if value, ok := pinned.Load(strings.ToLower(addr)); ok {
			return dialer.DialContext(ctx, network, net.JoinHostPort(value.(string), portOf(addr)))
		}
		return dialer.DialContext(ctx, network, addr)
	}
	// Proxy is kept from the environment: a deployment that reaches the internet
	// through an egress proxy must keep working. Pinning only applies when the
	// dial is direct; through a proxy the egress proxy resolves the name.
	transport := &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: dialPinned}
	if e.Client != nil {
		if base, ok := e.Client.Transport.(*http.Transport); ok && base != nil {
			transport = base.Clone()
			transport.DialContext = dialPinned
			transport.DialTLSContext = nil
		}
	}
	client := &http.Client{Timeout: timeout, Transport: transport}
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return http.ErrUseLastResponse
		}
		next, err := e.Enforcer.Authorize(request.Context(), request.URL.String(), scopes, version)
		if err != nil {
			return http.ErrUseLastResponse
		}
		pinTarget(next)
		return nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		out["error"] = "request_failed"
		return out
	}
	request.Header.Set("User-Agent", "TianFa-Enrich/1.0")
	request.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.5")
	response, err := client.Do(request)
	if err != nil {
		out["error"] = "http_failed"
		return out
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	out["http_status"] = response.StatusCode
	if value := response.Header.Get("Server"); value != "" {
		out["server"] = value
	}
	if value := response.Header.Get("X-Powered-By"); value != "" {
		out["powered_by"] = value
	}
	if value := response.Header.Get("Content-Type"); value != "" {
		out["content_type"] = value
	}
	if match := titlePattern.FindSubmatch(body); len(match) == 2 {
		out["title"] = strings.TrimSpace(htmlText(string(match[1])))
	}
	if match := generatorPattern.FindSubmatch(body); len(match) == 2 {
		out["generator"] = strings.TrimSpace(string(match[1]))
	}
	if tech := technologies(body, response.Header); len(tech) > 0 {
		out["tech"] = tech
	}
	return out
}

func normalize(raw string) (*url.URL, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.ContainsAny(raw, " \r\n\t") {
		return nil, fmt.Errorf("empty or invalid")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return nil, fmt.Errorf("invalid")
	}
	if parsed.Path == "" {
		parsed.Path = "/"
	}
	return parsed, nil
}

// tlsInfo reads the certificate of the address Authorize resolved, not of a
// fresh DNS lookup: the same rebinding window applies to TLS as to HTTP.
func tlsInfo(ctx context.Context, target policy.Target) map[string]any {
	port := strconv.Itoa(target.Port)
	if port == "0" {
		port = "443"
	}
	dialer := &net.Dialer{Timeout: 3 * time.Second}
	address := target.Host
	if len(target.Addresses) > 0 {
		address = target.Addresses[0].String()
	}
	conn, err := tls.DialWithDialer(dialer, "tcp", net.JoinHostPort(address, port), &tls.Config{InsecureSkipVerify: true, ServerName: target.Host}) // #nosec G402 -- metadata only, no data is trusted
	if err != nil {
		return nil
	}
	defer conn.Close()
	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return nil
	}
	cert := certs[0]
	return map[string]any{
		"subject":     cert.Subject.CommonName,
		"issuer":      cert.Issuer.CommonName,
		"not_after":   cert.NotAfter.UTC().Format(time.RFC3339),
		"dns_names":   len(cert.DNSNames),
		"self_signed": cert.Issuer.CommonName == cert.Subject.CommonName,
	}
}

// DetectTechnologies performs offline passive fingerprinting across HTTP
// response headers, cookies, error envelopes and HTML/JS body markers.
func DetectTechnologies(body []byte, headers http.Header) []string {
	return technologies(body, headers)
}

func technologies(body []byte, headers http.Header) []string {
	seen := map[string]bool{}
	add := func(name string) {
		if name != "" {
			seen[name] = true
		}
	}
	server := strings.ToLower(headers.Get("Server"))
	powered := strings.ToLower(headers.Get("X-Powered-By"))
	via := strings.ToLower(headers.Get("Via"))
	cookies := strings.ToLower(strings.Join(headers.Values("Set-Cookie"), "; "))

	for name, hay := range map[string]string{
		"nginx": server, "openresty": server, "apache": server, "iis": server, "caddy": server,
		"envoy": server + " " + via, "kong": server + " " + strings.ToLower(headers.Get("X-Kong-Proxy-Latency")),
		"apisix": server, "cloudflare": server + " " + strings.ToLower(headers.Get("CF-RAY")),
		"express": powered, "php": powered, "asp.net": powered, "next.js": powered, "nuxt": powered,
	} {
		if strings.Contains(hay, name) || (name == "cloudflare" && headers.Get("CF-RAY") != "") || (name == "kong" && headers.Get("X-Kong-Proxy-Latency") != "") {
			add(name)
		}
	}

	cookieRules := []struct{ tech, marker string }{
		{"shiro", "rememberme="},
		{"spring-session", "session="},
		{"java-servlet", "jsessionid="},
		{"php", "phpsessid="},
		{"laravel", "laravel_session="},
		{"django", "csrftoken="},
		{"asp.net", "asp.net_sessionid="},
		{"sa-token", "satoken="},
	}
	for _, r := range cookieRules {
		if strings.Contains(cookies, r.marker) {
			add(r.tech)
		}
	}

	text := strings.ToLower(string(body))
	bodyRules := []struct{ tech, marker string }{
		{"wordpress", "wp-content"}, {"drupal", "drupalsettings"}, {"joomla", "joomla"},
		{"next.js", "__next_data__"}, {"next.js", "/_next/static/"}, {"nuxt", "__nuxt__"},
		{"react", "react"}, {"vue", "vue"}, {"angular", "ng-version"}, {"angular", "ng-app"},
		{"bootstrap", "bootstrap"}, {"jquery", "jquery"}, {"element-plus", "el-button"},
		{"spring-boot", "whitelabel error page"}, {"spring-boot", "\"timestamp\":"},
		{"swagger-openapi", "swagger-ui"}, {"swagger-openapi", "\"openapi\":"},
		{"graphql", "\"__schema\""}, {"graphql", "\"errors\":[{\"message\""},
		{"thinkphp", "thinkphp"}, {"fastadmin", "fastadmin"}, {"druid", "/druid/"},
		{"cas-sso", "/cas/login"}, {"keycloak", "/realms/"}, {"minio", "minio"},
	}
	for _, r := range bodyRules {
		if strings.Contains(text, r.marker) {
			add(r.tech)
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func htmlText(value string) string {
	replacer := strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'")
	return replacer.Replace(value)
}

// portOf returns the port from a "host:port" dial address.
func portOf(addr string) string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil || port == "" {
		return "80"
	}
	return port
}
