package oast

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type webhookProvider struct {
	base   string
	apiKey string
	ttl    time.Duration
	client *http.Client
}

func (p *webhookProvider) Name() string { return "webhook" }

func (p *webhookProvider) Create(ctx context.Context, label string) (Canary, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, p.base+"/token", bytes.NewReader([]byte(`{}`)))
	if err != nil {
		return Canary{}, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		request.Header.Set("Api-Key", p.apiKey)
	}
	response, err := p.client.Do(request)
	if err != nil {
		return Canary{}, fmt.Errorf("%w: %v", ErrProvider, err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if response.StatusCode == http.StatusTooManyRequests {
		return Canary{}, fmt.Errorf("%w: %s", ErrRateLimited, truncate(string(body), 300))
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return Canary{}, fmt.Errorf("%w: webhook create returned %d: %s", ErrProvider, response.StatusCode, truncate(string(body), 300))
	}
	var payload struct {
		UUID string `json:"uuid"`
	}
	if err := json.Unmarshal(body, &payload); err != nil || payload.UUID == "" {
		return Canary{}, fmt.Errorf("%w: webhook create returned no uuid", ErrProvider)
	}
	return Canary{Provider: "webhook", Label: label, PublicURL: p.base + "/" + url.PathEscape(payload.UUID), PollRef: payload.UUID, ExpiresAt: time.Now().Add(p.ttl)}, nil
}

func (p *webhookProvider) Poll(ctx context.Context, canary Canary) ([]Hit, error) {
	endpoint := p.base + "/token/" + url.PathEscape(canary.PollRef) + "/requests?sorting=newest"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	if p.apiKey != "" {
		request.Header.Set("Api-Key", p.apiKey)
	}
	response, err := p.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrProvider, err)
	}
	defer response.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(response.Body, 4<<20))
	if response.StatusCode == http.StatusTooManyRequests {
		return nil, fmt.Errorf("%w: %s", ErrRateLimited, truncate(string(body), 300))
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("%w: webhook poll returned %d: %s", ErrProvider, response.StatusCode, truncate(string(body), 300))
	}
	var payload struct {
		Data []struct {
			UUID      string              `json:"uuid"`
			Method    string              `json:"method"`
			URL       string              `json:"url"`
			IP        string              `json:"ip"`
			CreatedAt string              `json:"created_at"`
			Query     map[string]string   `json:"query"`
			Headers   map[string][]string `json:"headers"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("%w: webhook poll returned invalid JSON", ErrProvider)
	}
	hits := make([]Hit, 0, len(payload.Data))
	for _, item := range payload.Data {
		if len(hits) >= 50 {
			break
		}
		id := item.UUID
		if id == "" {
			sum := sha256.Sum256([]byte(item.Method + "\x00" + item.URL + "\x00" + item.CreatedAt))
			id = hex.EncodeToString(sum[:16])
		}
		hits = append(hits, Hit{
			ID:         id,
			Method:     item.Method,
			URL:        item.URL,
			RemoteIP:   item.IP,
			Query:      item.Query,
			Headers:    safeHeaders(item.Headers),
			ReceivedAt: parseTime(item.CreatedAt),
		})
	}
	return hits, nil
}

func parseTime(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed
		}
	}
	return time.Now()
}
