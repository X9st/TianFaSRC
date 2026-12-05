package tool

import (
	"encoding/json"
	"testing"
)

func TestBrowserSpecsValidateInput(t *testing.T) {
	specs := map[string]Spec{}
	for _, spec := range browserSpecs() {
		specs[spec.Name] = spec
	}
	if err := validateSchema(specs["browser.navigate"].Schema, json.RawMessage(`{"url":"http://lab-juice:3000/"}`)); err != nil {
		t.Fatalf("navigate rejected: %v", err)
	}
	if err := validateSchema(specs["browser.navigate"].Schema, json.RawMessage(`{}`)); err == nil {
		t.Fatal("navigate without url accepted")
	}
	if err := validateSchema(specs["browser.snapshot"].Schema, json.RawMessage(`{}`)); err != nil {
		t.Fatalf("snapshot rejected: %v", err)
	}
	if err := validateSchema(specs["browser.click"].Schema, json.RawMessage(`{"target":"e12"}`)); err != nil {
		t.Fatalf("click rejected: %v", err)
	}
	names := map[string]bool{}
	for _, name := range browserNames() {
		if names[name] {
			t.Fatalf("duplicate browser tool %q", name)
		}
		names[name] = true
		if _, ok := specs[name]; !ok {
			t.Fatalf("tool %q has no spec", name)
		}
	}
}
