package tool

import (
	"encoding/json"
	"testing"

	"github.com/X9st/TianFaSRC/internal/task"
)

func TestDangerousOperationDetectsIrreversibleCalls(t *testing.T) {
	cases := []struct {
		name  string
		tool  string
		input string
		want  bool
	}{
		{"delete endpoint", "http.exchange", `{"url":"https://app.test/api/users/9/delete","method":"POST"}`, true},
		{"encoded delete", "http.exchange", `{"url":"https://app.test/api/users/9%2fdelete","method":"POST"}`, true},
		{"logout", "http.exchange", `{"url":"https://app.test/account/logout","method":"GET"}`, true},
		{"drop in body", "http.exchange", `{"url":"https://app.test/api/query","method":"POST","body_text":"{\"q\":\"drop table users\"}"}`, true},
		{"rm -rf", "bash.run", `{"command":"rm -rf /tmp/target"}`, true},
		{"truncate table", "bash.run", `{"command":"sqlmap -u https://app.test --sql-query=\"truncate table logs\""}`, true},
		{"normal read", "http.exchange", `{"url":"https://app.test/api/users/9","method":"GET"}`, false},
		{"normal sqlmap", "bash.run", `{"command":"sqlmap -u https://app.test/item?id=1 --batch"}`, false},
		{"upload", "http.exchange", `{"url":"https://app.test/api/upload","method":"POST","body_text":"hello"}`, false},
		{"browser click", "browser.run", `{"url":"https://app.test/","actions":[{"kind":"click","value":"#submit"}]}`, false},
		{"non acting tool", "fact.write", `{"summary":"drop table users","detail":"observed"}`, false},
	}
	for _, item := range cases {
		if got := dangerousOperation(item.tool, json.RawMessage(item.input)); got != item.want {
			t.Errorf("%s: got %v want %v", item.name, got, item.want)
		}
	}
}

func TestDangerousOperationIgnoresUnparsableInput(t *testing.T) {
	if dangerousOperation("http.exchange", json.RawMessage(`"just a string"`)) {
		t.Fatal("unparsable payload must fall through to schema validation")
	}
}

func TestDecodeReviewVerifyRejectsNonUUIDEvidence(t *testing.T) {
	input := `{"finding_id":"0192f3c0-0000-7000-8000-000000000001","verdict":"verified","baseline_fact_id":"baseline","proof_fact_id":"0192f3c0-0000-7000-8000-000000000002","control_fact_id":"0192f3c0-0000-7000-8000-000000000003","note":"三次请求均已复核"}`
	if _, err := decodeReviewVerify(json.RawMessage(input)); err != task.ErrInvalid {
		t.Fatalf("err=%v, want ErrInvalid", err)
	}
	good := `{"finding_id":"0192f3c0-0000-7000-8000-000000000001","verdict":"verified","baseline_fact_id":"0192f3c0-0000-7000-8000-000000000004","proof_fact_id":"0192f3c0-0000-7000-8000-000000000002","control_fact_id":"0192f3c0-0000-7000-8000-000000000003","note":"三次请求均已复核"}`
	if _, err := decodeReviewVerify(json.RawMessage(good)); err != nil {
		t.Fatalf("valid ids rejected: %v", err)
	}
}
