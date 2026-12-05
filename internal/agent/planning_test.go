package agent

import (
	"strings"
	"testing"
)

func TestPlanningHintCountsInlineSteps(t *testing.T) {
	description := "按顺序执行：1) 读取根路径；2) 读取脚本并提取路径；3) 对候选做基线；4) 做单参数探针；5) 上报草稿。"
	if got := planningStepCount(description); got != 5 {
		t.Fatalf("steps=%d", got)
	}
	if planningHint(description) == "" {
		t.Fatal("expected a planning hint for a five-step task")
	}
}

func TestPlanningHintCountsChineseEnumeration(t *testing.T) {
	description := "步骤：1、建立基线；2、发送探针；3、记录负对照。"
	if got := planningStepCount(description); got != 3 {
		t.Fatalf("steps=%d", got)
	}
}

func TestPlanningHintCountsBullets(t *testing.T) {
	description := "计划：\n- 建立基线\n- 发送探针\n"
	if got := planningStepCount(description); got != 2 {
		t.Fatalf("steps=%d", got)
	}
}

func TestPlanningHintIgnoresPlainTextAndVersions(t *testing.T) {
	// A plain description still gets the fingerprint hint (reconHint is always
	// appended); what it must NOT get is the multi-step hint.
	for _, description := range []string{
		"请从根路径开始探索这个站点，找出一个可复现的漏洞。",
		"目标版本 1.2，使用 HTTP/1.1。",
	} {
		got := planningHint(description)
		if strings.Contains(got, "个有序步骤") {
			t.Fatalf("unexpected step hint for %q: %s", description, got)
		}
	}
}
