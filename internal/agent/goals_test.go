package agent

import "testing"

func TestGoalTextsFromOutput(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want []string
	}{
		{"goal mode", `{"goals":[{"text":"验证订单越权"},{"text":"验证上传绕过"}]}`, []string{"验证订单越权", "验证上传绕过"}},
		{"falls back to directions", `{"methodology":"web","directions":[{"objective":"验证登录越权"},{"objective":"验证上传"}]}`, []string{"验证登录越权", "验证上传"}},
		{"dedupes and trims", `{"goals":[{"text":" 验证 A "},{"text":"验证 A"}]}`, []string{"验证 A"}},
		{"drops empty", `{"goals":[{"text":" "},{"text":"验证 B"}]}`, []string{"验证 B"}},
		{"garbage", `not json`, nil},
	}
	for _, item := range cases {
		got := goalTextsFromOutput(item.raw)
		if len(got) != len(item.want) {
			t.Fatalf("%s: got %v want %v", item.name, got, item.want)
		}
		for i := range got {
			if got[i] != item.want[i] {
				t.Fatalf("%s: got %v want %v", item.name, got, item.want)
			}
		}
	}
}

func TestGoalTextsCapsAtSix(t *testing.T) {
	raw := `{"goals":[{"text":"1"},{"text":"2"},{"text":"3"},{"text":"4"},{"text":"5"},{"text":"6"},{"text":"7"},{"text":"8"}]}`
	if got := goalTextsFromOutput(raw); len(got) != maxDerivedGoals {
		t.Fatalf("got %d goals, want %d", len(got), maxDerivedGoals)
	}
}
