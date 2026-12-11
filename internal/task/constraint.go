package task

import "strings"

// constraintPronouns are the words a user writes when they mean "the target of
// this task". A constraint is injected into the worker's system prompt on its
// own, with no conversation around it, so a pronoun there resolves to nothing and
// the constraint silently stops constraining anything.
var constraintPronouns = []string{
	"当前目标", "目标站点", "当前站点", "本站", "该站", "这个站",
	"当前域名", "该域名", "这个域名", "当前端口", "目标端口", "该目标",
}

// ExpandConstraint replaces pronouns with the concrete value of the first
// allowed scope entry. It returns the expanded text and whether anything was
// replaced, so the caller can surface "constraint was rewritten" to the operator
// instead of changing their wording silently.
func ExpandConstraint(text string, scope []ConstraintScope) (string, bool) {
	expanded, changed := expandPronouns(text, scope)
	return expanded, changed
}

// ConstraintScope is the minimal scope view the expansion needs.
type ConstraintScope struct {
	Effect string
	Value  string
}

func expandPronouns(text string, scope []ConstraintScope) (string, bool) {
	target := ""
	for _, entry := range scope {
		if entry.Effect == "allow" && strings.TrimSpace(entry.Value) != "" {
			target = strings.TrimSpace(entry.Value)
			break
		}
	}
	if target == "" {
		return text, false
	}
	changed := false
	for _, pronoun := range constraintPronouns {
		if strings.Contains(text, pronoun) {
			text = strings.ReplaceAll(text, pronoun, target)
			changed = true
		}
	}
	return text, changed
}
