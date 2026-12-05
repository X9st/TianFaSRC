package tool

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/X9st/TianFaSRC/internal/browsermcp"
)

func TestFactWriteRequiresEvidence(t *testing.T) {
	d := Dispatcher{}
	_, err := d.writeFact(context.Background(), Call{Input: json.RawMessage(`{"summary":"nope"}`)})
	if err == nil {
		t.Fatal("fact without evidence accepted")
	}
	_, err = d.writeFact(context.Background(), Call{Input: json.RawMessage(`{"summary":"x","evidence_ids":[]}`)})
	if err == nil {
		t.Fatal("empty evidence accepted")
	}
}

func TestFactWriteSchemaRejectsMissingEvidence(t *testing.T) {
	d := Dispatcher{}
	if err := d.validateCall(context.Background(), Call{Name: "fact.write", Input: json.RawMessage(`{"summary":"x"}`)}); err == nil {
		t.Fatal("schema accepted missing evidence")
	}
	if err := d.validateCall(context.Background(), Call{Name: "fact.write", Input: json.RawMessage(`{"summary":"x","evidence_ids":["a"]}`)}); err != nil {
		t.Fatalf("valid input rejected: %v", err)
	}
}

func TestLegacyBrowserRunRejectedWhenMCPEnabled(t *testing.T) {
	d := Dispatcher{Browser: &browsermcp.Manager{Image: "tianfa-browser-mcp:latest"}}
	_, err := d.Execute(context.Background(), Call{Name: "browser.run", Input: json.RawMessage(`{"url":"http://x"}`), IdempotencyKey: "browser-run-guard"})
	if err == nil {
		t.Fatal("browser.run accepted while MCP browser is enabled")
	}
}
