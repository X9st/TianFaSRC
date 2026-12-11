package agent

import (
	"context"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/X9st/TianFaSRC/internal/llm"
	"github.com/X9st/TianFaSRC/internal/task"
)

// maxDerivedGoals bounds how fine-grained a brief can become. More goals than
// this turns the coverage view into noise and lets one paragraph fragment into a
// dozen one-line directions, which is the behaviour this replaces.
const maxDerivedGoals = 6

// deriveGoals turns the task brief into verifiable goals. A task created from a
// pasted paragraph has no goals yet; without this the decomposer would have
// nothing to bind directions to, and the old UI worked around it by asking the
// operator to split the paragraph by hand.
func (e Engine) deriveGoals(ctx context.Context, orgID, actorID, taskID string, detail task.Detail) ([]task.Goal, error) {
	contextValue, _ := json.Marshal(map[string]any{
		"task": detail.Task, "scope": detail.Scope, "constraints": detail.Constraints,
		"goal_mode": true,
		"goal_rule": "本次只输出 {\"goals\":[{\"text\":\"...\"}]}，不要输出 directions。" +
			"把 task.description 当作一段完整简报，提炼 2-6 个互不重叠、能被真实观察证实或推翻的验证目标。" +
			"每个目标一句话，写清验证对象与判定标准；不要罗列步骤、工具、方法论或漏洞类型清单。" +
			"简报本身已经写明目标时按原文收敛，不要臆造简报没有覆盖的资产。",
	})
	raw, err := e.runRole(ctx, orgID, actorID, taskID, "", "decomposer", string(contextValue), "")
	if err != nil {
		return nil, err
	}
	texts := goalTextsFromOutput(raw)
	if len(texts) == 0 {
		// The model ignored both shapes. One goal from the title still lets the
		// task run; the decomposer can split it into directions afterwards.
		title := strings.TrimSpace(detail.Task.Title)
		if title == "" {
			return nil, llm.ErrInvalid
		}
		texts = []string{title}
	}
	return (task.Store{Pool: e.Pool}).AddGoals(ctx, orgID, taskID, texts)
}

// goalTextsFromOutput accepts the goal-mode shape and falls back to the
// decomposer's normal directions, so a model that ignores the mode still yields
// usable goals instead of failing the whole cold start.
func goalTextsFromOutput(raw string) []string {
	var output struct {
		Goals []struct {
			Text string `json:"text"`
		} `json:"goals"`
		Directions []struct {
			Objective string `json:"objective"`
		} `json:"directions"`
	}
	if err := parseObject(raw, &output); err != nil {
		return nil
	}
	candidates := make([]string, 0, len(output.Goals)+len(output.Directions))
	for _, goal := range output.Goals {
		candidates = append(candidates, goal.Text)
	}
	if len(candidates) == 0 {
		for _, direction := range output.Directions {
			candidates = append(candidates, direction.Objective)
		}
	}
	seen := map[string]bool{}
	texts := make([]string, 0, len(candidates))
	for _, text := range candidates {
		text = strings.TrimSpace(text)
		if text == "" {
			continue
		}
		if utf8.RuneCountInString(text) > 400 {
			text = string([]rune(text)[:400])
		}
		key := strings.ToLower(text)
		if seen[key] {
			continue
		}
		seen[key] = true
		texts = append(texts, text)
		if len(texts) == maxDerivedGoals {
			break
		}
	}
	return texts
}
