package tool

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"

	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/X9st/TianFaSRC/internal/traffic"
)

var idLike = regexp.MustCompile(`(?i)(^|[_-])(id|uuid|key|account|user|order|owner)([_-]|$)`)
var numericPath = regexp.MustCompile(`/([0-9]+|[0-9a-f]{8}-[0-9a-f-]{27,})($|/)`)
var urlLike = regexp.MustCompile(`(?i)(url|uri|callback|redirect|target|webhook|fetch|image)`)

type discoveryPlanInput struct {
	SourceTrafficID string `json:"source_traffic_id"`
	Family          string `json:"family"`
}
type discoveryCompareInput struct {
	Family            string `json:"family"`
	BaselineTrafficID string `json:"baseline_traffic_id"`
	ProbeTrafficID    string `json:"probe_traffic_id"`
	ControlTrafficID  string `json:"control_traffic_id"`
}
type discoveryCandidate struct {
	Location  string `json:"location"`
	Parameter string `json:"parameter"`
	Variant   string `json:"variant"`
}
type discoveryPlanOutput struct {
	Family           string               `json:"family"`
	SourceTrafficID  string               `json:"source_traffic_id"`
	Endpoint         string               `json:"endpoint"`
	Candidates       []discoveryCandidate `json:"candidates"`
	Steps            []string             `json:"steps"`
	StopConditions   []string             `json:"stop_conditions"`
	MaxProbeRequests int                  `json:"max_probe_requests"`
}
type discoveryCompareOutput struct {
	Family           string   `json:"family"`
	State            string   `json:"state"` // review_required or inconclusive, never confirmed
	Reason           string   `json:"reason"`
	BaselineStatus   int      `json:"baseline_status"`
	ProbeStatus      int      `json:"probe_status"`
	ControlStatus    int      `json:"control_status"`
	NormalizedMatch  bool     `json:"normalized_match,omitempty"`
	ShapeMatch       bool     `json:"shape_match,omitempty"`
	OwnershipMatches []string `json:"ownership_matches,omitempty"`
	TrafficIDs       []string `json:"traffic_ids"`
}

func validDiscoveryFamily(family string) bool {
	switch family {
	case "authorization", "idor", "injection", "upload", "ssrf", "xss", "business_logic", "graphql":
		return true
	}
	return false
}
func decodeDiscoveryPlan(raw json.RawMessage) (discoveryPlanInput, error) {
	var input discoveryPlanInput
	if decodeStrict(raw, &input) != nil || !validDiscoveryFamily(input.Family) || !uuidLike(input.SourceTrafficID) {
		return input, task.ErrInvalid
	}
	return input, nil
}
func decodeDiscoveryCompare(raw json.RawMessage) (discoveryCompareInput, error) {
	var input discoveryCompareInput
	if decodeStrict(raw, &input) != nil || !validDiscoveryFamily(input.Family) || !uuidLike(input.BaselineTrafficID) || !uuidLike(input.ProbeTrafficID) || !uuidLike(input.ControlTrafficID) || input.BaselineTrafficID == input.ProbeTrafficID || input.BaselineTrafficID == input.ControlTrafficID || input.ProbeTrafficID == input.ControlTrafficID {
		return input, task.ErrInvalid
	}
	return input, nil
}

func discoveryCandidates(family, method, path string, parameters []coverageParameter, contentType string) ([]discoveryCandidate, error) {
	result := []discoveryCandidate{}
	appendCandidate := func(p coverageParameter, variant string) {
		if len(result) < 10 {
			result = append(result, discoveryCandidate{Location: p.location, Parameter: p.name, Variant: variant})
		}
	}
	switch family {
	case "authorization":
		appendCandidate(coverageParameter{location: "identity"}, "同一请求在匿名、低权限和原身份下对照")
	case "idor":
		if numericPath.MatchString(path) {
			appendCandidate(coverageParameter{location: "path"}, "仅使用已授权测试账号拥有的对象 ID 对照")
		}
		for _, p := range parameters {
			if idLike.MatchString(p.name) {
				appendCandidate(p, "原身份与另一已授权身份的对象 ID 对照")
			}
		}
	case "injection":
		for _, p := range parameters {
			if p.name != "" {
				appendCandidate(p, "先用无害控制值，再用最小语法差异验证")
			}
		}
	case "upload":
		if (method == "POST" || method == "PUT" || method == "PATCH") && (strings.Contains(strings.ToLower(contentType), "multipart/form-data") || strings.Contains(strings.ToLower(path), "upload")) {
			appendCandidate(coverageParameter{location: "body", name: "file"}, "仅上传小型无害文本，比较 MIME 与扩展名处理")
		}
	case "ssrf":
		for _, p := range parameters {
			if urlLike.MatchString(p.name) {
				appendCandidate(p, "仅使用已授权同源回连地址或 ssrf.canary 令牌，不使用未授权第三方目标")
			}
		}
	case "xss":
		for _, p := range parameters {
			if p.name != "" {
				appendCandidate(p, "使用纯字母数字+无害尖括号标记观察 Content-Type 与转义上下文差异")
			}
		}
	case "business_logic":
		appendCandidate(coverageParameter{location: "state", name: "workflow"}, "对照正常前置状态基线、跳过前置或非法状态转换探针、非法对象负对照")
	case "graphql":
		appendCandidate(coverageParameter{location: "body", name: "query"}, "核查嵌套关联对象字段在不同身份下的 Resolver 级权限校验差异")
	}
	if len(result) == 0 {
		return nil, task.ErrInvalid
	}
	return result, nil
}

func discoverySteps(family string) []string {
	switch family {
	case "authorization":
		return []string{"记录原身份基线", "用另一已授权身份或匿名身份重放同一请求", "记录无权限负对照并调用 discovery.compare"}
	case "idor":
		return []string{"记录对象拥有者基线", "仅用另一已授权账号和测试对象进行最小变体重放", "记录不存在对象负对照并调用 discovery.compare"}
	case "injection":
		return []string{"记录原值基线", "只改一个参数为无害语法探针", "记录转义后的负对照并调用 discovery.compare"}
	case "upload":
		return []string{"用小型无害文本建立基线", "只变更一个 MIME 或扩展名条件", "记录拒绝路径负对照并调用 discovery.compare"}
	default:
		return []string{"记录同源授权回连基线", "只变更一个 URL 参数为另一个已授权回连地址", "记录无效地址负对照并调用 discovery.compare"}
	}
}

func (d Dispatcher) discoveryPlan(ctx context.Context, call Call) (Result, error) {
	input, err := decodeDiscoveryPlan(call.Input)
	if err != nil {
		return Result{}, err
	}
	store := traffic.Store{Pool: d.Pool, Blobs: blob.Store{Root: d.DataDir}}
	entry, err := store.Get(ctx, call.OrganizationID, input.SourceTrafficID, false)
	if err != nil {
		return Result{}, err
	}
	if entry.TaskID != call.TaskID {
		return Result{}, task.ErrNotFound
	}
	u, err := url.Parse(entry.URL)
	if err != nil {
		return Result{}, task.ErrInvalid
	}
	parameters := []coverageParameter{}
	for name, values := range u.Query() {
		for _, value := range values {
			parameters = append(parameters, coverageParameter{"query", name, value})
		}
	}
	if entry.RequestSHA256 != nil && entry.RequestBodyBytes > 0 && entry.RequestBodyBytes <= 64<<10 {
		raw, err := store.Blobs.Read(ctx, *entry.RequestSHA256)
		if err != nil {
			return Result{}, err
		}
		parameters = append(parameters, requestParameters(raw)...)
	}
	candidates, err := discoveryCandidates(input.Family, entry.Method, u.EscapedPath(), parameters, strings.Join(entry.RequestHeaders["Content-Type"], ";"))
	if err != nil {
		return Result{}, err
	}
	output := discoveryPlanOutput{Family: input.Family, SourceTrafficID: input.SourceTrafficID, Endpoint: entry.Method + " " + u.Scheme + "://" + u.Host + u.EscapedPath(), Candidates: candidates, Steps: discoverySteps(input.Family), StopConditions: []string{"最多 3 次探针请求；重复响应、负对照相似或无可复核差异时停止", "任何 Scope、身份或 Worker 预算拒绝时立即停止", "每次主动请求必须单独调用 http.exchange 或 http.replay；不得直接联网或自动确认漏洞"}, MaxProbeRequests: 3}
	encoded, _ := json.Marshal(output)
	return Result{Summary: "专项候选与最小验证计划", Output: encoded, ContentType: "application/json"}, nil
}

func (d Dispatcher) discoveryCompare(ctx context.Context, call Call) (Result, error) {
	input, err := decodeDiscoveryCompare(call.Input)
	if err != nil {
		return Result{}, err
	}
	store := traffic.Store{Pool: d.Pool, Blobs: blob.Store{Root: d.DataDir}}
	ids := []string{input.BaselineTrafficID, input.ProbeTrafficID, input.ControlTrafficID}
	entries := make([]traffic.Entry, 3)
	for i, id := range ids {
		entries[i], err = store.Get(ctx, call.OrganizationID, id, false)
		if err != nil {
			return Result{}, err
		}
		if entries[i].TaskID != call.TaskID {
			return Result{}, task.ErrNotFound
		}
	}
	if !sameDiscoveryTarget(entries[0], entries[1], input.Family) || !sameDiscoveryTarget(entries[0], entries[2], input.Family) {
		return Result{}, task.ErrInvalid
	}
	identities := make([]string, 3)
	bodies := make([][]byte, 3)
	for i, entry := range entries {
		if raw, readErr := store.ReadBody(ctx, call.OrganizationID, entry.ID, "response"); readErr == nil {
			bodies[i] = raw
		}
		if entry.ToolCallID == nil {
			continue
		}
		if err := d.Pool.QueryRow(ctx, `SELECT coalesce(input->>'auth_profile_id','') FROM tool_calls WHERE id=$1 AND organization_id=$2 AND task_id=$3`, *entry.ToolCallID, call.OrganizationID, call.TaskID).Scan(&identities[i]); err != nil {
			return Result{}, err
		}
	}
	result := assessDiscoveryResponsesWithBodies(input.Family, entries, identities, bodies)
	result.TrafficIDs = ids
	encoded, _ := json.Marshal(result)
	return Result{Summary: "专项基线对照：" + result.State, Output: encoded, ContentType: "application/json"}, nil
}

func sameDiscoveryTarget(a, b traffic.Entry, family string) bool {
	u, errA := url.Parse(a.URL)
	v, errB := url.Parse(b.URL)
	if errA != nil || errB != nil || !strings.EqualFold(u.Scheme+"://"+u.Host, v.Scheme+"://"+v.Host) || a.Method != b.Method {
		return false
	}
	if family == "idor" {
		return numericPath.ReplaceAllString(u.EscapedPath(), "/{id}$2") == numericPath.ReplaceAllString(v.EscapedPath(), "/{id}$2")
	}
	return u.EscapedPath() == v.EscapedPath()
}

func assessDiscoveryResponses(family string, entries []traffic.Entry, identities []string) discoveryCompareOutput {
	return assessDiscoveryResponsesWithBodies(family, entries, identities, nil)
}

func assessDiscoveryResponsesWithBodies(family string, entries []traffic.Entry, identities []string, rawBodies [][]byte) discoveryCompareOutput {
	a, b, c := entries[0], entries[1], entries[2]
	result := discoveryCompareOutput{Family: family, State: "inconclusive", BaselineStatus: a.StatusCode, ProbeStatus: b.StatusCode, ControlStatus: c.StatusCode, Reason: "基线、探针和负对照不足以排除普通响应或动态噪声；不得确认漏洞"}
	if a.RequestSHA256 == nil || b.RequestSHA256 == nil || c.RequestSHA256 == nil || *a.RequestSHA256 == *b.RequestSHA256 || *b.RequestSHA256 == *c.RequestSHA256 || *a.RequestSHA256 == *c.RequestSHA256 {
		result.Reason = "三次请求缺少可区分的原始请求哈希；不能把重复请求或动态响应当作验证"
		return result
	}
	if a.ResponseBodySHA256 == "" || b.ResponseBodySHA256 == "" || c.ResponseBodySHA256 == "" {
		return result
	}

	var normA, normB, normC NormalizedBody
	hasNorm := len(rawBodies) == 3 && len(rawBodies[0]) > 0 && len(rawBodies[1]) > 0 && len(rawBodies[2]) > 0
	if hasNorm {
		normA = NormalizeHTTPBody(rawBodies[0])
		normB = NormalizeHTTPBody(rawBodies[1])
		normC = NormalizeHTTPBody(rawBodies[2])
	} else {
		normA = NormalizedBody{NormalizedSHA256: a.ResponseBodySHA256}
		normB = NormalizedBody{NormalizedSHA256: b.ResponseBodySHA256}
		normC = NormalizedBody{NormalizedSHA256: c.ResponseBodySHA256}
	}

	// Soft-404 / idempotent fake-success gate: probe indistinguishable from negative control.
	if b.StatusCode == c.StatusCode && (b.ResponseBodySHA256 == c.ResponseBodySHA256 || normB.NormalizedSHA256 == normC.NormalizedSHA256) {
		result.Reason = "探针与负对照在动态噪声剥离后响应一致（疑似软 404 兜底或幂等空成功），排除漏洞"
		return result
	}
	if hasNorm && normB.IsIdempotentAck && normC.IsIdempotentAck {
		result.Reason = "探针与负对照均返回无业务实体的幂等状态确认包，不能证明越权或状态变更生效"
		return result
	}

	if family == "authorization" || family == "idor" || family == "graphql" {
		if len(identities) != 3 || identities[0] == identities[1] {
			result.Reason = "基线与探针没有不同的认证身份；不能判断授权差异"
			return result
		}
		if a.StatusCode >= 200 && a.StatusCode < 300 && b.StatusCode >= 200 && b.StatusCode < 300 {
			exactOrNormMatch := a.ResponseBodySHA256 == b.ResponseBodySHA256 || normA.NormalizedSHA256 == normB.NormalizedSHA256
			sharedOwners := SharedOwnershipFields(normA, normB)
			shapeAndOwnerMatch := hasNorm && normA.ShapeSignature != "" && normA.ShapeSignature == normB.ShapeSignature && len(sharedOwners) > 0
			ctrlDiffers := c.StatusCode != a.StatusCode || normC.NormalizedSHA256 != normA.NormalizedSHA256
			if (exactOrNormMatch || shapeAndOwnerMatch) && ctrlDiffers {
				result.NormalizedMatch = exactOrNormMatch
				result.ShapeMatch = normA.ShapeSignature != "" && normA.ShapeSignature == normB.ShapeSignature
				result.OwnershipMatches = sharedOwners
				result.State = "review_required"
				if len(sharedOwners) > 0 {
					result.Reason = "跨身份探针与基线在去噪后结构一致且命中相同对象归属字段（" + strings.Join(sharedOwners, ", ") + "），负对照不同；请人工复核原始报文确认"
				} else {
					result.Reason = "基线与跨身份探针在动态噪声剥离后响应一致，负对照不同；仍需人工核对对象归属及 Proof 原始响应"
				}
			}
		}
	} else if b.StatusCode != a.StatusCode && b.StatusCode != c.StatusCode {
		result.State, result.Reason = "review_required", "探针状态码与基线、负对照均不同；差异可能是语法/状态触发，需人工核对原始流量"
	} else if hasNorm && b.StatusCode == a.StatusCode && normA.ShapeSignature != "" && normB.ShapeSignature != "" && normA.ShapeSignature != normB.ShapeSignature && normB.ShapeSignature != normC.ShapeSignature {
		result.State, result.Reason = "review_required", "探针响应 JSON 结构与基线、负对照均发生显著分化；需人工复核原始流量"
	}
	return result
}
