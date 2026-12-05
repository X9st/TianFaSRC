package tool

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestDecodeBashInputAliases(t *testing.T) {
	for _, raw := range []string{
		`{"command":"curl http://target/"}`,
		`{"cmd":"curl http://target/"}`,
		`{"script":"curl http://target/"}`,
		`{"command":"curl http://target/","timeout_seconds":30,"cwd":"/work"}`,
	} {
		input, err := decodeBashInput(json.RawMessage(raw))
		if err != nil || !strings.Contains(input.Command, "curl") {
			t.Fatalf("%s: input=%+v err=%v", raw, input, err)
		}
	}
	for _, raw := range []string{`{}`, `{"argv":["sh","-c","id"]}`, `{"command":"` + strings.Repeat("x", 33<<10) + `"}`} {
		if _, err := decodeBashInput(json.RawMessage(raw)); err == nil {
			t.Fatalf("%s: expected rejection", raw)
		}
	}
}
