package oast

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"time"
)

// dnslogProvider talks to the public dnslog.cn endpoints. Some networks block
// it; the provider is optional and only selected explicitly.
type dnslogProvider struct {
	base   string
	ttl    time.Duration
	client *http.Client
}

func (p *dnslogProvider) Name() string { return "dnslog" }

func (p *dnslogProvider) Create(ctx context.Context, label string) (Canary, error) {
	jar, err := cookiejar.New(nil)
	if err != nil {
		return Canary{}, err
	}
	client := *p.client
	client.Jar = jar
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/getdomain.php", nil)
	if err != nil {
		return Canary{}, err
	}
	response, err := client.Do(request)
	if err != nil {
		return Canary{}, fmt.Errorf("%w: %v", ErrProvider, err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 64<<10))
	domain := strings.TrimSpace(string(body))
	if response.StatusCode < 200 || response.StatusCode >= 300 || domain == "" || strings.ContainsAny(domain, "<> \r\n") {
		return Canary{}, fmt.Errorf("%w: dnslog create returned %d", ErrProvider, response.StatusCode)
	}
	baseURL, _ := url.Parse(p.base)
	parts := []string{}
	for _, cookie := range jar.Cookies(baseURL) {
		parts = append(parts, cookie.Name+"="+cookie.Value)
	}
	return Canary{Provider: "dnslog", Label: label, PublicURL: "http://" + domain + "/", PollRef: domain, PollSecret: strings.Join(parts, "; "), ExpiresAt: time.Now().Add(p.ttl)}, nil
}

func (p *dnslogProvider) Poll(ctx context.Context, canary Canary) ([]Hit, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, p.base+"/getrecords.php", nil)
	if err != nil {
		return nil, err
	}
	for _, item := range strings.Split(canary.PollSecret, ";") {
		name, value, ok := strings.Cut(strings.TrimSpace(item), "=")
		if ok && name != "" {
			request.AddCookie(&http.Cookie{Name: name, Value: value})
		}
	}
	response, err := p.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProvider, err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("%w: dnslog poll returned %d", ErrProvider, response.StatusCode)
	}
	var raw any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("%w: dnslog poll returned invalid JSON", ErrProvider)
	}
	items := dnslogItems(raw)
	hits := make([]Hit, 0, len(items))
	for _, item := range items {
		if len(hits) >= 50 {
			break
		}
		name := firstString(item, "name", "domain", "subdomain")
		if name == "" {
			continue
		}
		ip := firstString(item, "ip", "remote_ip")
		received := parseTime(firstString(item, "time", "created_at", "received_at"))
		sum := sha256.Sum256([]byte(name + "\x00" + ip + "\x00" + received.Format(time.RFC3339Nano)))
		hits = append(hits, Hit{ID: hex.EncodeToString(sum[:16]), Method: "DNS", URL: "dns://" + name, RemoteIP: ip, Query: map[string]string{}, Headers: map[string]string{}, ReceivedAt: received})
	}
	return hits, nil
}

func dnslogItems(raw any) []map[string]any {
	items := []map[string]any{}
	switch value := raw.(type) {
	case []any:
		for _, entry := range value {
			if mapped := dnslogEntry(entry); mapped != nil {
				items = append(items, mapped)
			}
		}
	case map[string]any:
		for _, key := range []string{"data", "records"} {
			if nested, ok := value[key].([]any); ok {
				for _, entry := range nested {
					if mapped := dnslogEntry(entry); mapped != nil {
						items = append(items, mapped)
					}
				}
			}
		}
	}
	return items
}

func dnslogEntry(entry any) map[string]any {
	switch value := entry.(type) {
	case []any:
		item := map[string]any{}
		if len(value) > 0 {
			item["name"] = value[0]
		}
		if len(value) > 1 {
			item["ip"] = value[1]
		}
		if len(value) > 2 {
			item["time"] = value[2]
		}
		return item
	case map[string]any:
		return value
	}
	return nil
}

func firstString(item map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := item[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}
