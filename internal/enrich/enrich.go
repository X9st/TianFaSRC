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
	"strings"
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
	if _, err := e.Enforcer.Authorize(ctx, target.String(), scopes, version); err != nil {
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
		if info := tlsInfo(ctx, target); info != nil {
			out["tls"] = info
		}
	}
	client := &http.Client{Timeout: timeout}
	if e.Client != nil {
		copied := *e.Client
		client = &copied
		client.Timeout = timeout
	}
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return http.ErrUseLastResponse
		}
		if _, err := e.Enforcer.Authorize(request.Context(), request.URL.String(), scopes, version); err != nil {
			return http.ErrUseLastResponse
		}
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

func tlsInfo(ctx context.Context, target *url.URL) map[string]any {
	port := target.Port()
	if port == "" {
		port = "443"
	}
	dialer := &net.Dialer{Timeout: 3 * time.Second}
	conn, err := tls.DialWithDialer(dialer, "tcp", net.JoinHostPort(target.Hostname(), port), &tls.Config{InsecureSkipVerify: true, ServerName: target.Hostname()}) // #nosec G402 -- metadata only, no data is trusted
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

func technologies(body []byte, headers http.Header) []string {
	seen := map[string]string{}
	add := func(name, value string) {
		if _, ok := seen[name]; !ok {
			seen[name] = value
		}
	}
	server := strings.ToLower(headers.Get("Server"))
	powered := strings.ToLower(headers.Get("X-Powered-By"))
	for name, value := range map[string]string{"nginx": server, "apache": server, "iis": server, "caddy": server, "express": powered, "php": powered, "asp.net": powered} {
		if strings.Contains(value, name) {
			add(name, value)
		}
	}
	text := strings.ToLower(string(body))
	for name, marker := range map[string]string{
		"wordpress": "wp-content", "drupal": "drupalsettings", "joomla": "joomla", "next.js": "__next_data__",
		"react": "react", "vue": "vue", "angular": "ng-version", "bootstrap": "bootstrap", "jquery": "jquery",
	} {
		if strings.Contains(text, marker) {
			add(name, marker)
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
