package agent

import (
	"regexp"
	"strings"
)

// The decomposer is asked to state a methodology, but models routinely drop the
// extra key when they are focused on directions. Inferring it from the direction
// text is deterministic and does not depend on the model obeying a format.
var (
	methodAPI      = regexp.MustCompile(`(?i)(/api/|/rest/|graphql|swagger|openapi|json|endpoint)`)
	methodMobile   = regexp.MustCompile(`(?i)(apk|ipa|小程序|android|ios|移动端)`)
	methodInternal = regexp.MustCompile(`(?i)(\b10\.\d+\.\d+\.\d+\b|\b172\.(1[6-9]|2\d|3[01])\.|\b192\.168\.|内网|intranet|局域网)`)
	methodWeb      = regexp.MustCompile(`(?i)(crawl|spider|页面|表单|登录页|frontier|js\.endpoint)`)
)

// inferMethodology returns web|api|internal|mobile|unknown for a set of
// direction objectives. Explicit JSON output wins when the model does provide it.
func inferMethodology(explicit string, objectives []string) string {
	switch strings.TrimSpace(strings.ToLower(explicit)) {
	case "web", "api", "internal", "mobile":
		return strings.TrimSpace(strings.ToLower(explicit))
	}
	text := strings.Join(objectives, "\n")
	switch {
	case methodInternal.MatchString(text):
		return "internal"
	case methodMobile.MatchString(text):
		return "mobile"
	case methodAPI.MatchString(text):
		return "api"
	case methodWeb.MatchString(text):
		return "web"
	}
	return "unknown"
}

// methodologyHint tells the planner what kind of surface it is working on, so it
// does not queue crawl directions against an API or vice versa.
func methodologyHint(method string) string {
	switch method {
	case "api":
		return "本次主攻面判定为 api：优先参数、越权、鉴权与批量接口，不要派发页面爬取方向。"
	case "web":
		return "本次主攻面判定为 web：优先页面、表单、JS 端点与跳转链，不要在没有入口证据时直接打接口。"
	case "internal":
		return "本次主攻面判定为 internal：优先服务识别、默认口令、暴露的管理端口与横向可达性。"
	case "mobile":
		return "本次主攻面判定为 mobile：优先接口抓包、证书校验、硬编码密钥与本地存储。"
	}
	return ""
}
