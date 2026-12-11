package agent

import (
	"fmt"
	"regexp"
	"strings"
)

// The Planner tends to compress an explicit multi-step task into a single
// narrow Intent. In the P0/P2 runs a description with five numbered steps
// became "GET the root path", and the remaining steps only ran after a human
// queued a second direction. This hint makes the step count visible and asks
// for one Intent (or Todo) per step without changing the stored prompt.

var (
	planningInlineStep = regexp.MustCompile(`(?:^|[^0-9])([1-9](?:[.)]\s+|[、]\s*))\S`)
	planningBulletStep = regexp.MustCompile(`(?m)^\s*[-*]\s+\S`)
)

func planningStepCount(description string) int {
	return len(planningInlineStep.FindAllString(description, -1)) + len(planningBulletStep.FindAllString(description, -1))
}

// reconHint nudges a cheap, bounded first look. Gatyusha spends three requests
// inside twenty seconds on fingerprinting before any exploit attempt; without it
// the first direction tends to be a broad crawl that burns the budget before the
// task knows what it is looking at.
const reconHint = "如果还没有任何指纹事实（server、框架、语言、robots、登录入口），先派一个方向做不超过 3 个最小指纹请求并记录，再展开内容；不要第一步就全站爬取。"

func planningHint(description string) string {
	steps := planningStepCount(description)
	if steps < 2 {
		return reconHint
	}
	return fmt.Sprintf("任务描述包含 %d 个有序步骤。除非已有 Fact 覆盖，否则为每个步骤派发独立 Intent，或用 Todo 建立依赖链后逐步派发；不要把多步验证压缩成一条方向。每条 Intent 只做一步，并写明可判定的成功条件。%s", steps, reconHint)
}

// trimPlanningDescription keeps the hint stable when a user pastes a long
// description; only the first 4000 bytes matter for step counting.
func trimPlanningDescription(description string) string {
	if len(description) > 4000 {
		return description[:4000]
	}
	return strings.TrimSpace(description)
}
