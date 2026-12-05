package agent

import "testing"

func TestParseObjectToleratesProviderProse(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{name: "plain", raw: `{"summary":"ok"}`, want: "ok"},
		{name: "fenced", raw: "```json\n{\"summary\":\"ok\"}\n```", want: "ok"},
		{name: "trailing rationale", raw: "{\"summary\":\"ok\"}\n<rationale>先取基线</rationale>", want: "ok"},
		{name: "leading prose", raw: "结果如下：\n{\"summary\":\"ok\"}\n请继续。", want: "ok"},
		{name: "braces in string", raw: `{"summary":"a } b { c"} trailing`, want: "a } b { c"},
		{name: "escaped quote", raw: `{"summary":"say \"hi\""}`, want: `say "hi"`},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			var got struct {
				Summary string `json:"summary"`
			}
			if err := parseObject(item.raw, &got); err != nil {
				t.Fatalf("parseObject: %v", err)
			}
			if got.Summary != item.want {
				t.Fatalf("summary = %q, want %q", got.Summary, item.want)
			}
		})
	}
}

func TestParseObjectRejectsMissingJSON(t *testing.T) {
	var got map[string]any
	if err := parseObject("no json here", &got); err == nil {
		t.Fatal("expected an error")
	}
}

func TestParseObjectTakesFirstCompleteObject(t *testing.T) {
	var got struct {
		ToolCalls []struct {
			Name string `json:"name"`
		} `json:"tool_calls"`
	}
	raw := `{"tool_calls":[{"name":"http.read"}]}{"tool_calls":[{"name":"http.exchange"}]}`
	if err := parseObject(raw, &got); err != nil {
		t.Fatal(err)
	}
	if len(got.ToolCalls) != 1 || got.ToolCalls[0].Name != "http.read" {
		t.Fatalf("unexpected parsed object: %+v", got)
	}
}

func TestParseObjectNormalizesEscapedApostrophe(t *testing.T) {
	var got struct {
		ToolCalls []struct {
			Name string `json:"name"`
		} `json:"tool_calls"`
	}
	raw := `{"tool_calls":[{"name":"finding.report","input":{"observed":"apple\'"}}]}`
	if err := parseObject(raw, &got); err != nil {
		t.Fatalf("parseObject: %v", err)
	}
	if len(got.ToolCalls) != 1 || got.ToolCalls[0].Name != "finding.report" {
		t.Fatalf("unexpected parsed object: %+v", got)
	}
}

func TestParseObjectDoesNotExtractNestedObject(t *testing.T) {
	var got map[string]any
	raw := `{"tool_calls":[{"name":"x","input":{"bad":"\q"}}],"note":"{\"a\":1}"}`
	if err := parseObject(raw, &got); err == nil {
		t.Fatal("must not treat a nested object inside a string as the decision")
	}
}
