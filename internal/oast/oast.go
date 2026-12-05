package oast

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

var (
	ErrDisabled    = errors.New("OAST provider is disabled")
	ErrProvider    = errors.New("OAST provider error")
	ErrRateLimited = errors.New("OAST provider rate limited")
)

// Canary is a public callback address plus the private handle needed to poll
// it. PollSecret never contains a target credential.
type Canary struct {
	Provider   string
	Label      string
	PublicURL  string
	PollRef    string
	PollSecret string
	ExpiresAt  time.Time
}

type Hit struct {
	ID         string
	Method     string
	URL        string
	RemoteIP   string
	Query      map[string]string
	Headers    map[string]string
	ReceivedAt time.Time
}

type Provider interface {
	Name() string
	Create(ctx context.Context, label string) (Canary, error)
	Poll(ctx context.Context, canary Canary) ([]Hit, error)
}

type Options struct {
	Provider      string
	WebhookBase   string
	WebhookAPIKey string
	DNSLogBase    string
	TTL           time.Duration
}

func New(opts Options) (Provider, error) {
	provider := strings.ToLower(strings.TrimSpace(opts.Provider))
	if provider == "" || provider == "none" {
		return nil, nil
	}
	ttl := opts.TTL
	if ttl <= 0 {
		ttl = time.Hour
	}
	switch provider {
	case "webhook":
		base, err := normalizeBase(opts.WebhookBase, "https://webhook.site")
		if err != nil {
			return nil, fmt.Errorf("OAST webhook base: %w", err)
		}
		return &webhookProvider{base: base, apiKey: strings.TrimSpace(opts.WebhookAPIKey), ttl: ttl, client: &http.Client{Timeout: 15 * time.Second}}, nil
	case "dnslog":
		base, err := normalizeBase(opts.DNSLogBase, "https://dnslog.cn")
		if err != nil {
			return nil, fmt.Errorf("OAST dnslog base: %w", err)
		}
		return &dnslogProvider{base: base, ttl: ttl, client: &http.Client{Timeout: 15 * time.Second}}, nil
	default:
		return nil, fmt.Errorf("unknown OAST provider %q", provider)
	}
}

func normalizeBase(raw, fallback string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		raw = fallback
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errors.New("must be an http(s) base URL without credentials, query or fragment")
	}
	return strings.TrimRight(parsed.Scheme+"://"+parsed.Host+parsed.EscapedPath(), "/"), nil
}

func safeHeaders(headers map[string][]string) map[string]string {
	keep := map[string]bool{"user-agent": true, "accept": true, "content-type": true, "referer": true, "x-forwarded-for": true, "x-real-ip": true}
	out := map[string]string{}
	for name, values := range headers {
		lower := strings.ToLower(name)
		if keep[lower] && len(values) > 0 {
			out[lower] = truncate(values[0], 300)
		}
	}
	return out
}

func truncate(value string, maximum int) string {
	if len(value) <= maximum {
		return value
	}
	return value[:maximum]
}
