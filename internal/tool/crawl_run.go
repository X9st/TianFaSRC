package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/enrich"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/X9st/TianFaSRC/internal/traffic"
)

type crawlRunInput struct {
	SeedURL       string `json:"seed_url"`
	MaxDepth      int    `json:"max_depth,omitempty"`
	MaxRequests   int    `json:"max_requests,omitempty"`
	AuthProfileID string `json:"auth_profile_id,omitempty"`
}

type crawledEndpoint struct {
	URL          string   `json:"url"`
	Path         string   `json:"path"`
	StatusCode   int      `json:"status_code"`
	Bytes        int      `json:"bytes"`
	ContentType  string   `json:"content_type,omitempty"`
	TrafficID    string   `json:"traffic_id,omitempty"`
	Technologies []string `json:"technologies,omitempty"`
	Depth        int      `json:"depth"`
}

func decodeCrawlRun(raw json.RawMessage) (crawlRunInput, error) {
	var input crawlRunInput
	if err := decodeStrict(raw, &input); err != nil {
		return input, task.ErrInvalid
	}
	input.SeedURL = strings.TrimSpace(input.SeedURL)
	parsed, err := url.Parse(input.SeedURL)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.User != nil {
		return input, task.ErrInvalid
	}
	if input.MaxDepth == 0 {
		input.MaxDepth = 2
	}
	if input.MaxRequests == 0 {
		input.MaxRequests = 20
	}
	if input.MaxDepth < 1 || input.MaxDepth > 3 || input.MaxRequests < 1 || input.MaxRequests > 60 {
		return input, task.ErrInvalid
	}
	return input, nil
}

// crawlRun performs a bounded, Scope-enforced, Throttle-paced server-side BFS
// crawl so one Worker tool call can discover dozens of endpoints and JS API
// routes without burning one model round per HTTP request.
func (d Dispatcher) crawlRun(ctx context.Context, call Call, toolCallID string) (Result, error) {
	input, err := decodeCrawlRun(call.Input)
	if err != nil {
		return Result{}, err
	}
	seedParsed, _ := url.Parse(input.SeedURL)
	seedOrigin := strings.ToLower(seedParsed.Scheme + "://" + seedParsed.Host)

	scopesFn := func(ctx context.Context) ([]task.ScopeEntry, int64, error) {
		current, err := (task.Store{Pool: d.Pool}).Get(ctx, call.OrganizationID, call.TaskID)
		return current.Scope, current.Task.ScopeVersion, err
	}
	if scopes, version, err := scopesFn(ctx); err != nil {
		return Result{}, err
	} else if _, err := d.Enforcer.Authorize(ctx, input.SeedURL, scopes, version); err != nil {
		return Result{}, err
	}

	exchangeRunner := HTTPExchange{
		Enforcer: d.Enforcer,
		Egress:   EgressLimits{Throttle: d.Egress, OrganizationID: call.OrganizationID, TaskID: call.TaskID},
		Scopes:   scopesFn,
		IdentityHeaders: func(ctx context.Context, id, targetURL string) (map[string]string, error) {
			return (HTTPIdentityStore{Pool: d.Pool, DataDir: d.DataDir}).Headers(ctx, call.OrganizationID, call.TaskID, id, targetURL)
		},
	}
	trafficStore := traffic.Store{Pool: d.Pool, Blobs: blob.Store{Root: d.DataDir}}
	taskStore := task.Store{Pool: d.Pool}

	doFetch := func(targetURL string) (*Exchange, []byte, string, error) {
		reqPayload, _ := json.Marshal(map[string]any{
			"url":             targetURL,
			"method":          http.MethodGet,
			"auth_profile_id": input.AuthProfileID,
		})
		res, _, err := exchangeRunner.Execute(ctx, reqPayload)
		if err != nil || res.Exchange == nil {
			return nil, nil, "", err
		}
		ex := res.Exchange
		recorded, recErr := trafficStore.Record(ctx, traffic.RecordInput{
			OrganizationID:  call.OrganizationID,
			TaskID:          call.TaskID,
			RunID:           call.RunID,
			IntentID:        call.IntentID,
			ToolCallID:      toolCallID,
			Method:          ex.Method,
			URL:             ex.URL,
			RemoteIP:        ex.RemoteIP,
			StatusCode:      ex.StatusCode,
			TLS:             ex.TLS,
			RequestHeaders:  ex.RequestHeaders,
			ResponseHeaders: ex.ResponseHeaders,
			RequestRaw:      ex.RequestRaw,
			ResponseRaw:     ex.ResponseRaw,
			RequestedAt:     ex.RequestedAt,
			RespondedAt:     ex.RespondedAt,
		})
		trafficID := ""
		if recErr == nil {
			trafficID = recorded.ID
		}
		return ex, ExtractWireBody(ex.ResponseRaw), trafficID, nil
	}

	// Probe one random path under the seed directory to fingerprint SPA soft-404s.
	soft404Hash := ""
	soft404ProbeURL := seedOrigin + "/__tianfa_soft404_probe_7e2b91"
	if scopes, version, sErr := scopesFn(ctx); sErr == nil {
		if _, authErr := d.Enforcer.Authorize(ctx, soft404ProbeURL, scopes, version); authErr == nil {
			if ex, body, _, fErr := doFetch(soft404ProbeURL); fErr == nil && ex != nil && ex.StatusCode == http.StatusOK && len(body) > 0 {
				soft404Hash = NormalizeHTTPBody(body).NormalizedSHA256
			}
		}
	}

	type queueItem struct {
		url   string
		depth int
	}
	queue := []queueItem{{url: input.SeedURL, depth: 0}}
	visited := map[string]bool{input.SeedURL: true, soft404ProbeURL: true}
	discoveredEndpoints := []crawledEndpoint{}
	jsCandidates := map[string]bool{}
	techSet := map[string]bool{}
	soft404Skipped := 0
	requestsUsed := 0

	for len(queue) > 0 && requestsUsed < input.MaxRequests {
		if ctx.Err() != nil {
			break
		}
		item := queue[0]
		queue = queue[1:]

		scopes, version, sErr := scopesFn(ctx)
		if sErr != nil {
			break
		}
		if _, authErr := d.Enforcer.Authorize(ctx, item.url, scopes, version); authErr != nil {
			continue
		}

		ex, body, trafficID, fErr := doFetch(item.url)
		requestsUsed++
		if fErr != nil || ex == nil {
			continue
		}
		norm := NormalizeHTTPBody(body)
		if item.depth > 0 && soft404Hash != "" && ex.StatusCode == http.StatusOK && norm.NormalizedSHA256 == soft404Hash {
			soft404Skipped++
			continue
		}

		hdr := http.Header(ex.ResponseHeaders)
		ct := hdr.Get("Content-Type")
		techs := enrich.DetectTechnologies(body, hdr)
		for _, t := range techs {
			techSet[t] = true
		}

		parsedURL, _ := url.Parse(item.url)
		ep := crawledEndpoint{
			URL:          item.url,
			Path:         parsedURL.EscapedPath(),
			StatusCode:   ex.StatusCode,
			Bytes:        len(body),
			ContentType:  ct,
			TrafficID:    trafficID,
			Technologies: techs,
			Depth:        item.depth,
		}
		discoveredEndpoints = append(discoveredEndpoints, ep)

		if ex.StatusCode < 404 {
			if asset, aErr := taskStore.UpsertAsset(ctx, call.OrganizationID, call.ActorID, task.AssetInput{
				Kind:         "endpoint",
				Value:        parsedURL.Scheme + "://" + parsedURL.Host + parsedURL.EscapedPath(),
				SourceTaskID: &call.TaskID,
			}); aErr == nil {
				_, _ = d.Pool.Exec(ctx, `INSERT INTO exploration_anchors(node_id,asset_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, call.IntentID, asset.ID)
			}
		}

		lowerCT := strings.ToLower(ct)
		lowerPath := strings.ToLower(parsedURL.Path)
		if strings.Contains(lowerCT, "javascript") || strings.HasSuffix(lowerPath, ".js") || strings.HasSuffix(lowerPath, ".mjs") {
			paths, _ := extractJSPaths(body, 120)
			for _, p := range paths {
				jsCandidates[p] = true
			}
		} else if strings.Contains(lowerCT, "html") || bytes.Contains(body[:minInt(len(body), 512)], []byte("<html")) || bytes.Contains(body[:minInt(len(body), 512)], []byte("<!DOCTYPE")) {
			paths, _ := extractJSPaths(body, 60)
			for _, p := range paths {
				jsCandidates[p] = true
			}
			if item.depth < input.MaxDepth {
				links, _ := extractLinks(parsedURL, body, 80)
				for _, link := range links {
					if !visited[link.URL] && len(queue)+requestsUsed < input.MaxRequests*2 {
						visited[link.URL] = true
						queue = append(queue, queueItem{url: link.URL, depth: item.depth + 1})
					}
				}
				// Also enqueue same-origin <script src="..."> bundles to uncover SPA API paths.
				for _, scriptURL := range extractScriptSrcs(parsedURL, body, 20) {
					if !visited[scriptURL] {
						visited[scriptURL] = true
						queue = append(queue, queueItem{url: scriptURL, depth: item.depth + 1})
					}
				}
			}
		}
	}

	jsList := make([]string, 0, len(jsCandidates))
	for p := range jsCandidates {
		jsList = append(jsList, p)
	}
	sort.Strings(jsList)
	techList := make([]string, 0, len(techSet))
	for t := range techSet {
		techList = append(techList, t)
	}
	sort.Strings(techList)

	outPayload, _ := json.Marshal(map[string]any{
		"seed_url":          input.SeedURL,
		"requests_executed": requestsUsed,
		"soft_404_detected": soft404Hash != "",
		"soft_404_skipped":  soft404Skipped,
		"technologies":      techList,
		"endpoints":         discoveredEndpoints,
		"js_api_candidates": jsList,
		"note":              "所有已访问有效端点已写入 traffic 与资产图；js_api_candidates 为脚本提取候选路径，需挑高价值目标用 http.exchange 做三态对照验证。",
	})
	summary := fmt.Sprintf("受控 BFS 爬虫完成 %d 次请求，确认 %d 个有效端点（过滤软 404 %d 个），提取 %d 条 JS 接口候选", requestsUsed, len(discoveredEndpoints), soft404Skipped, len(jsList))
	return Result{Summary: summary, Output: outPayload, ContentType: "application/json"}, nil
}

func extractScriptSrcs(base *url.URL, body []byte, limit int) []string {
	reScript := regexp.MustCompile(`(?i)<script[^>]+src=["']([^"']+)["']`)
	matches := reScript.FindAllSubmatch(body, limit*2)
	out := []string{}
	seen := map[string]bool{}
	for _, m := range matches {
		if len(out) >= limit {
			break
		}
		ref, err := url.Parse(strings.TrimSpace(string(m[1])))
		if err != nil {
			continue
		}
		resolved := base.ResolveReference(ref)
		if !strings.EqualFold(resolved.Scheme+"://"+resolved.Host, base.Scheme+"://"+base.Host) {
			continue
		}
		resolved.Fragment = ""
		u := resolved.String()
		if !seen[u] {
			seen[u] = true
			out = append(out, u)
		}
	}
	return out
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
