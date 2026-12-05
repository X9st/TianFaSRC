package tool

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/X9st/TianFaSRC/internal/traffic"
	"golang.org/x/net/html"
)

// The discovery front half: turn already-recorded pages and scripts into a
// list of same-origin endpoints. These tools never send a request. The Worker
// still has to call http.exchange for each candidate, which re-checks Scope,
// identity and budget, so extraction cannot widen the authorized surface.

const (
	maxCrawlLimit     = 200
	maxJSPathLength   = 200
	maxCrawlBodyBytes = 2 << 20
)

type crawlFrontierInput struct {
	TrafficID string `json:"traffic_id"`
	Limit     int    `json:"limit,omitempty"`
}

type jsEndpointsInput struct {
	TrafficID string `json:"traffic_id"`
	Limit     int    `json:"limit,omitempty"`
}

type crawlLink struct {
	URL    string `json:"url"`
	Path   string `json:"path"`
	Source string `json:"source"`
}

type jsEndpoint struct {
	Path string `json:"path"`
}

func validateCrawlFrontier(raw json.RawMessage) (crawlFrontierInput, error) {
	var input crawlFrontierInput
	if err := decodeStrict(raw, &input); err != nil || !uuidLike(input.TrafficID) || input.Limit < 0 || input.Limit > maxCrawlLimit {
		return input, task.ErrInvalid
	}
	if input.Limit == 0 {
		input.Limit = 50
	}
	return input, nil
}

func validateJSEndpoints(raw json.RawMessage) (jsEndpointsInput, error) {
	var input jsEndpointsInput
	if err := decodeStrict(raw, &input); err != nil || !uuidLike(input.TrafficID) || input.Limit < 0 || input.Limit > maxCrawlLimit {
		return input, task.ErrInvalid
	}
	if input.Limit == 0 {
		input.Limit = 100
	}
	return input, nil
}

func (d Dispatcher) taskResponseBody(ctx context.Context, call Call, trafficID string, max int) (traffic.Entry, []byte, bool, error) {
	store := traffic.Store{Pool: d.Pool, Blobs: blob.Store{Root: d.DataDir}}
	entry, err := store.Get(ctx, call.OrganizationID, trafficID, false)
	if err != nil {
		if errors.Is(err, task.ErrNotFound) {
			return traffic.Entry{}, nil, false, fmt.Errorf("%w：流量 %s 不存在或不属于本任务", task.ErrNotFound, trafficID)
		}
		return traffic.Entry{}, nil, false, err
	}
	if entry.TaskID != call.TaskID {
		return traffic.Entry{}, nil, false, fmt.Errorf("%w：流量 %s 属于其他任务", task.ErrNotFound, trafficID)
	}
	raw, err := store.ReadBody(ctx, call.OrganizationID, trafficID, "response")
	if err != nil {
		return traffic.Entry{}, nil, false, err
	}
	response, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(raw)), nil)
	if err != nil {
		return traffic.Entry{}, nil, false, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, int64(max)+1))
	if err != nil && !errors.Is(err, io.EOF) {
		return traffic.Entry{}, nil, false, err
	}
	truncated := len(body) > max
	if truncated {
		body = body[:max]
	}
	return entry, body, truncated, nil
}

var (
	jsStringLiteral = regexp.MustCompile("[\"'`]([^\"'`\\s]{1,200})[\"'`]")
	jsSkipSuffix    = []string{".js", ".mjs", ".css", ".map", ".png", ".jpg", ".jpeg", ".gif", ".svg", ".ico", ".woff", ".woff2", ".ttf", ".eot", ".webp", ".mp4", ".pdf"}
)

// extractLinks returns same-origin navigation targets found in an HTML body.
// Relative URLs are resolved against base; fragments and non-http schemes are
// dropped. The output is deterministic so a Worker can reason about it.
func extractLinks(base *url.URL, body []byte, limit int) ([]crawlLink, bool) {
	if base == nil || limit < 1 {
		return nil, false
	}
	seen := map[string]bool{}
	out := []crawlLink{}
	truncated := false
	tokenizer := html.NewTokenizer(bytes.NewReader(body))
	for {
		kind := tokenizer.Next()
		if kind == html.ErrorToken {
			break
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		token := tokenizer.Token()
		attrs := map[string]string{}
		for _, attr := range token.Attr {
			attrs[strings.ToLower(attr.Key)] = attr.Val
		}
		var raw, source string
		switch strings.ToLower(token.Data) {
		case "a", "area":
			raw, source = attrs["href"], "link"
		case "form":
			raw, source = attrs["action"], "form"
		case "script", "iframe":
			raw, source = attrs["src"], "script"
		case "link":
			raw, source = attrs["href"], "resource"
		default:
			continue
		}
		raw = strings.TrimSpace(raw)
		if raw == "" || strings.HasPrefix(raw, "#") {
			continue
		}
		ref, err := url.Parse(raw)
		if err != nil || (ref.Scheme != "" && ref.Scheme != "http" && ref.Scheme != "https") {
			continue
		}
		resolved := base.ResolveReference(ref)
		resolved.Fragment = ""
		if resolved.Scheme != base.Scheme || resolved.Host != base.Host {
			continue
		}
		key := resolved.String()
		if seen[key] {
			continue
		}
		seen[key] = true
		if len(out) >= limit {
			truncated = true
			continue
		}
		out = append(out, crawlLink{URL: key, Path: resolved.EscapedPath(), Source: source})
	}
	return out, truncated
}

// extractJSPaths returns quoted path literals from a script body. It is a
// literal extractor, not a parser: concatenated or escaped paths are missed on
// purpose, and the caller must still verify every candidate.
func extractJSPaths(body []byte, limit int) ([]string, bool) {
	if limit < 1 {
		return nil, false
	}
	seen := map[string]bool{}
	out := []string{}
	truncated := false
	for _, match := range jsStringLiteral.FindAllSubmatch(body, -1) {
		value := string(match[1])
		if len(value) < 2 || len(value) > maxJSPathLength || !strings.HasPrefix(value, "/") || strings.HasPrefix(value, "//") {
			continue
		}
		if idx := strings.IndexAny(value, "?#"); idx >= 0 {
			value = value[:idx]
		}
		value = strings.TrimSuffix(value, "/")
		lower := strings.ToLower(value)
		skip := false
		for _, suffix := range jsSkipSuffix {
			if strings.HasSuffix(lower, suffix) {
				skip = true
				break
			}
		}
		if skip || len(value) < 2 || strings.ContainsAny(value, "<>\\") {
			continue
		}
		cleaned := path.Clean(value)
		if cleaned == "/" || cleaned == "." || seen[cleaned] {
			continue
		}
		seen[cleaned] = true
		if len(out) >= limit {
			truncated = true
			continue
		}
		out = append(out, cleaned)
	}
	sort.Strings(out)
	return out, truncated
}

func summarizeCrawl(source string, links []crawlLink) string {
	parts := make([]string, 0, 8)
	for index, link := range links {
		if index == 8 {
			parts = append(parts, "…")
			break
		}
		parts = append(parts, link.Path)
	}
	return fmt.Sprintf("从 %s 提取 %d 条同源链接：%s", source, len(links), strings.Join(parts, ", "))
}

func summarizeJS(source string, paths []string) string {
	parts := make([]string, 0, 8)
	for index, item := range paths {
		if index == 8 {
			parts = append(parts, "…")
			break
		}
		parts = append(parts, item)
	}
	return fmt.Sprintf("从 %s 提取 %d 条路径字面量：%s", source, len(paths), strings.Join(parts, ", "))
}

func (d Dispatcher) crawlFrontier(ctx context.Context, call Call) (Result, error) {
	input, err := validateCrawlFrontier(call.Input)
	if err != nil {
		return Result{}, err
	}
	entry, body, truncated, err := d.taskResponseBody(ctx, call, input.TrafficID, maxCrawlBodyBytes)
	if err != nil {
		return Result{}, err
	}
	base, err := url.Parse(entry.URL)
	if err != nil {
		return Result{}, task.ErrInvalid
	}
	links, more := extractLinks(base, body, input.Limit)
	truncated = truncated || more
	data, _ := json.Marshal(map[string]any{
		"source_traffic_id": entry.ID,
		"source_url":        entry.URL,
		"links":             links,
		"count":             len(links),
		"truncated":         truncated,
		"note":              "同源链接只来自已记录响应；每条候选仍须用 http.exchange 单独请求并重新通过 Scope。",
	})
	return Result{Summary: summarizeCrawl(entry.Path, links), Output: data, ContentType: "application/json", Truncated: truncated}, nil
}

func (d Dispatcher) jsEndpoints(ctx context.Context, call Call) (Result, error) {
	input, err := validateJSEndpoints(call.Input)
	if err != nil {
		return Result{}, err
	}
	entry, body, truncated, err := d.taskResponseBody(ctx, call, input.TrafficID, maxCrawlBodyBytes)
	if err != nil {
		return Result{}, err
	}
	paths, more := extractJSPaths(body, input.Limit)
	truncated = truncated || more
	endpoints := make([]jsEndpoint, 0, len(paths))
	for _, item := range paths {
		endpoints = append(endpoints, jsEndpoint{Path: item})
	}
	data, _ := json.Marshal(map[string]any{
		"source_traffic_id": entry.ID,
		"source_url":        entry.URL,
		"endpoints":         endpoints,
		"count":             len(endpoints),
		"truncated":         truncated,
		"note":              "字面量提取，不解析拼接与转义；候选路径仍须逐个请求验证。",
	})
	return Result{Summary: summarizeJS(entry.Path, paths), Output: data, ContentType: "application/json", Truncated: truncated}, nil
}
