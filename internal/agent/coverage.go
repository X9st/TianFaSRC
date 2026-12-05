package agent

import (
	"context"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// coverageGaps turns recorded traffic into a short list of endpoints that have
// only a successful baseline and no probe, error or parameter variation. It is
// injected into the Planner context so planning starts from what is still
// untested instead of relying on the model to remember every route it read.
//
// This is a bounded hint, not a full coverage index: it looks at the most
// recent 1000 requests of one task and returns at most 20 rows.

const coverageGapLimit = 20

type coverageGap struct {
	Host       string   `json:"host"`
	Path       string   `json:"path"`
	Methods    []string `json:"methods"`
	Requests   int      `json:"requests"`
	Parameters []string `json:"parameters,omitempty"`
	Note       string   `json:"note"`
}

var (
	gapNumberSegment = regexp.MustCompile(`/\d+`)
	gapUUID          = regexp.MustCompile(`(?i)/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	gapStaticSuffix  = []string{".js", ".mjs", ".css", ".map", ".png", ".jpg", ".jpeg", ".gif", ".svg", ".ico", ".woff", ".woff2", ".ttf", ".eot", ".webp"}
)

func normalizeGapPath(raw string) string {
	cleaned := gapUUID.ReplaceAllString(raw, "/{id}")
	cleaned = gapNumberSegment.ReplaceAllString(cleaned, "/{id}")
	if cleaned == "" {
		return "/"
	}
	return path.Clean(cleaned)
}

func staticAsset(raw string) bool {
	lower := strings.ToLower(raw)
	for _, suffix := range gapStaticSuffix {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	return false
}

// queryKeys returns distinct parameter names only. Values never leave the
// database, matching the coverage tool's rule.
func queryKeys(raw string) []string {
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil
	}
	keys := []string{}
	for key := range parsed.Query() {
		if key != "" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}

func coverageGaps(ctx context.Context, pool *pgxpool.Pool, orgID, taskID string) ([]coverageGap, error) {
	rows, err := pool.Query(ctx, `SELECT host,path,method,status_code,url FROM traffic WHERE organization_id=$1 AND task_id=$2 ORDER BY requested_at DESC LIMIT 1000`, orgID, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type aggregate struct {
		methods map[string]bool
		params  map[string]bool
		count   int
		errors  int
	}
	groups := map[string]*aggregate{}
	hosts := map[string]string{}
	for rows.Next() {
		var host, rawPath, method, rawURL string
		var status int
		if err := rows.Scan(&host, &rawPath, &method, &status, &rawURL); err != nil {
			return nil, err
		}
		if staticAsset(rawPath) {
			continue
		}
		key := host + " " + normalizeGapPath(rawPath)
		item := groups[key]
		if item == nil {
			item = &aggregate{methods: map[string]bool{}, params: map[string]bool{}}
			groups[key] = item
			hosts[key] = normalizeGapPath(rawPath)
		}
		item.count++
		item.methods[method] = true
		if status >= 400 {
			item.errors++
		}
		for _, param := range queryKeys(rawURL) {
			item.params[param] = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := []coverageGap{}
	for key, item := range groups {
		if item.count > 3 || item.errors > 0 {
			continue
		}
		parts := strings.SplitN(key, " ", 2)
		methods := make([]string, 0, len(item.methods))
		for method := range item.methods {
			methods = append(methods, method)
		}
		sort.Strings(methods)
		params := make([]string, 0, len(item.params))
		for param := range item.params {
			params = append(params, param)
		}
		sort.Strings(params)
		note := "只观察到成功基线，尚未测试错误路径或参数变体"
		if len(params) > 0 {
			note = "参数已出现但只有单一取值，尚未做最小探针与负对照"
		}
		out = append(out, coverageGap{Host: parts[0], Path: hosts[key], Methods: methods, Requests: item.count, Parameters: params, Note: note})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Requests != out[j].Requests {
			return out[i].Requests < out[j].Requests
		}
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Host < out[j].Host
	})
	if len(out) > coverageGapLimit {
		out = out[:coverageGapLimit]
	}
	return out, nil
}

// coverageHint is the sentence next to the gap list. It tells the Planner what
// to do with the data without changing the stored prompt template. The second
// sentence exists because the first P1 run obeyed the gap list and stopped
// exploring: it spent 311k tokens on the three navigation endpoints already
// observed and never fetched the JS bundle.
func coverageHint(gaps []coverageGap) string {
	if len(gaps) == 0 {
		return ""
	}
	return "coverage_gaps 只列本任务已观察、尚无错误或参数变体的端点，不代表完整攻击面。规划时同时保留至少一个“扩展新端点”的方向（提示 Worker 用 crawl.frontier / js.endpoints 从已记录页面与脚本提取候选），再为缺口派发最小探针；不要因为缺口列表已满就停止发现。"
}
