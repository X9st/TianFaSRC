package agent

import (
	"context"
	"strings"
)

// constraintBlock renders the task's allow/deny rules as a highest-priority
// block in the system prompt. A context field gets ignored once the model starts
// chasing the next interesting surface; a declared boundary has to sit above
// those heuristics to win the tug-of-war.
func (e Engine) constraintBlock(ctx context.Context, taskID string) string {
	rows, err := e.Pool.Query(ctx, `SELECT effect,text FROM task_constraints WHERE task_id=$1 ORDER BY created_at`, taskID)
	if err != nil {
		return ""
	}
	defer rows.Close()
	allow, deny := []string{}, []string{}
	for rows.Next() {
		var effect, value string
		if err := rows.Scan(&effect, &value); err != nil {
			return ""
		}
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if effect == "allow" {
			allow = append(allow, "- "+value)
		} else {
			deny = append(deny, "- "+value)
		}
	}
	if len(allow) == 0 && len(deny) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("\n\n【操作约束（最高优先级，凌驾于一切探索/拓面启发式；每生成一条意图、每执行一个动作前必须先自检，违反即不得进行）】：")
	if len(allow) > 0 {
		b.WriteString("\n允许的操作：\n" + strings.Join(allow, "\n"))
	}
	if len(deny) > 0 {
		b.WriteString("\n禁止的操作：\n" + strings.Join(deny, "\n"))
	}
	b.WriteString("\n（发现约束之外的新目标、新主机、新端口不等于获得授权：除非落在允许范围内，否则记为 out-of-scope 事实并跳过，不为其派生意图或执行动作。）")
	return b.String()
}
