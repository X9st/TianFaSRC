package tool

import (
	"context"
	"regexp"
	"strings"

	"github.com/X9st/TianFaSRC/internal/task"
)

// InterceptDecision is the outcome of evaluating the configured rules for one
// tool call. An empty Action means no rule matched and the call proceeds.
type InterceptDecision struct {
	Action  string
	Note    string
	RuleID  string
	Timeout int
	OnTime  string
}

// evaluateIntercept applies task-level rules before organization-level ones,
// highest priority first, first match wins. An "allow" rule stops evaluation —
// that is what makes a narrow permit able to carve an exception out of a broad
// deny without editing the deny itself.
func (d Dispatcher) evaluateIntercept(ctx context.Context, call Call) (InterceptDecision, error) {
	rows, err := d.Pool.Query(ctx, `SELECT id::text,tool_pattern,param_pattern,action,note,timeout_seconds,timeout_action
FROM tool_intercept_rules
WHERE organization_id=$1 AND enabled AND (task_id=$2 OR task_id IS NULL)
ORDER BY (task_id IS NOT NULL) DESC, priority DESC, created_at`, call.OrganizationID, call.TaskID)
	if err != nil {
		return InterceptDecision{}, err
	}
	defer rows.Close()
	param := string(call.Input)
	for rows.Next() {
		var id, toolPattern, paramPattern, action, note, timeoutAction string
		var timeout int
		if err := rows.Scan(&id, &toolPattern, &paramPattern, &action, &note, &timeout, &timeoutAction); err != nil {
			return InterceptDecision{}, err
		}
		toolRe, err := regexp.Compile(toolPattern)
		if err != nil || !toolRe.MatchString(call.Name) {
			continue
		}
		if strings.TrimSpace(paramPattern) != "" {
			paramRe, err := regexp.Compile(paramPattern)
			if err != nil || !paramRe.MatchString(param) {
				continue
			}
		}
		return InterceptDecision{Action: action, Note: note, RuleID: id, Timeout: timeout, OnTime: timeoutAction}, nil
	}
	return InterceptDecision{}, rows.Err()
}

const PlatformGovernancePrefix = "【天罚平台管控·非目标系统防御】"

// FramePlatformBlock prefixes a model-facing platform rejection so the agent
// recognizes it as a host policy boundary rather than a target-side WAF/403.
func FramePlatformBlock(reason string) string {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return PlatformGovernancePrefix + "此操作已被平台策略禁止。"
	}
	if strings.HasPrefix(reason, PlatformGovernancePrefix) {
		return reason
	}
	return PlatformGovernancePrefix + reason + "（平台安全边界，请勿尝试绕过，改换合规路径）"
}

// interceptOutcome turns a deny decision into the error the model sees. Ask is
// treated as deny until an approval channel exists for it: silently allowing an
// "ask" rule would be the opposite of what the operator configured.
func interceptOutcome(decision InterceptDecision, name string) error {
	if decision.Action == "deny" {
		note := strings.TrimSpace(decision.Note)
		if note == "" {
			note = "该工具调用被操作规则禁止"
		}
		return &blockedError{msg: FramePlatformBlock("工具 " + name + " 被拦截规则阻止：" + note)}
	}
	if decision.Action == "ask" {
		note := strings.TrimSpace(decision.Note)
		if note == "" {
			note = "该工具调用需要人工确认"
		}
		return &blockedError{msg: FramePlatformBlock("工具 " + name + " 需要人工确认：" + note + "（当前未配置审批通道，按拒绝处理）")}
	}
	return nil
}

type blockedError struct{ msg string }

func (e *blockedError) Error() string { return e.msg }

var _ = task.ErrInvalid
