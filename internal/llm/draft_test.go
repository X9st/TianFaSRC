package llm

import "testing"

func TestParseDraftExtractsFields(t *testing.T) {
	raw := "```json\n{\"title\":\"教务系统授权审计\",\"description\":\"对 zp.example.edu.cn 做授权审计，重点越权与上传。\",\"scope\":[{\"effect\":\"allow\",\"kind\":\"domain\",\"value\":\"zp.example.edu.cn\",\"ports\":[443]},{\"effect\":\"deny\",\"kind\":\"domain\",\"value\":\"admin.example.edu.cn\"}],\"constraints\":[\"禁止压测\",\"禁止删除数据\"],\"policy_mode\":\"graded\",\"worker_limit\":4,\"notes\":[\"未给出测试账号\"]}\n```"
	draft, err := parseDraft(raw)
	if err != nil {
		t.Fatal(err)
	}
	if draft.Title != "教务系统授权审计" || draft.PolicyMode != "graded" || draft.WorkerLimit != 4 {
		t.Fatalf("draft=%+v", draft)
	}
	if len(draft.Scope) != 2 || draft.Scope[0].Value != "zp.example.edu.cn" || draft.Scope[1].Effect != "deny" {
		t.Fatalf("scope=%+v", draft.Scope)
	}
	if len(draft.Constraints) != 2 || len(draft.Notes) != 1 {
		t.Fatalf("constraints=%v notes=%v", draft.Constraints, draft.Notes)
	}
}

func TestParseDraftRejectsUnusableOutput(t *testing.T) {
	for _, raw := range []string{"", "抱歉，我无法完成", "{}", `{"title":"只有标题"}`} {
		if _, err := parseDraft(raw); err == nil {
			t.Fatalf("%q should be rejected", raw)
		}
	}
}

func TestSanitizeDraftClampsValues(t *testing.T) {
	draft := sanitizeDraft(TaskDraft{
		Title:       "",
		Description: "brief",
		PolicyMode:  "whatever",
		WorkerLimit: 99,
		Scope: []DraftScopeEntry{
			{Effect: "allow", Kind: "domain", Value: " ok.example "},
			{Effect: "bogus", Kind: "domain", Value: "b.example"},
			{Effect: "allow", Kind: "domain", Value: "   "},
			{Effect: "allow", Kind: "ip", Value: "1.1.1.1", Ports: []int{0, 443, 70000}},
		},
		Constraints: []string{"  ", "禁止压测"},
		Notes:       nil,
	})
	if draft.Title != "未命名授权任务" {
		t.Fatalf("title=%q", draft.Title)
	}
	if draft.PolicyMode != "autonomous" || draft.WorkerLimit != 3 {
		t.Fatalf("policy=%s workers=%d", draft.PolicyMode, draft.WorkerLimit)
	}
	if len(draft.Scope) != 3 || draft.Scope[0].Value != "ok.example" || draft.Scope[1].Effect != "allow" {
		t.Fatalf("scope=%+v", draft.Scope)
	}
	if ports := draft.Scope[2].Ports; len(ports) != 1 || ports[0] != 443 {
		t.Fatalf("ports=%v", ports)
	}
	if len(draft.Constraints) != 1 {
		t.Fatalf("constraints=%v", draft.Constraints)
	}
}
