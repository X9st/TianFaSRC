package tool_test

import (
	"regexp"
	"testing"

	"github.com/X9st/TianFaSRC/internal/llm"
	"github.com/X9st/TianFaSRC/internal/tool"
)

// TestBuiltinWireNamesAreProviderSafe guards the bug that kept native tool
// calling from ever working: OpenAI-compatible endpoints only accept
// ^[a-zA-Z0-9_-]+$, so every dotted internal name has to be encoded on the
// wire and encoded names must stay unique per tool set.
func TestBuiltinWireNamesAreProviderSafe(t *testing.T) {
	pattern := regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)
	seen := map[string]string{}
	specs := make([]llm.ToolSpec, 0)
	for _, name := range tool.Names() {
		specs = append(specs, llm.ToolSpec{Name: name})
		wire := llm.WireToolName(name)
		if !pattern.MatchString(wire) {
			t.Fatalf("%q encodes to unsafe %q", name, wire)
		}
		if previous, ok := seen[wire]; ok {
			t.Fatalf("%q and %q collide on %q", previous, name, wire)
		}
		seen[wire] = name
	}
	calls := []llm.ToolCall{{Name: llm.WireToolName("asset.upsert")}}
	llm.DecodeToolNames(calls, specs)
	if calls[0].Name != "asset.upsert" {
		t.Fatalf("round trip=%q", calls[0].Name)
	}
}
