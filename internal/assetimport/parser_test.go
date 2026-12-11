package assetimport

import "testing"

func TestScopeSentryJSONAndGenericCSV(t *testing.T) {
	items, err := Parse(Input{Source: "scope_sentry", Format: "json", Content: `[{"subdomain":"APP.example.test","url":"https://app.example.test/orders?id=secret","ip":"203.0.113.10"},{"url":"https://app.example.test/orders?id=other"}]`})
	if err != nil || len(items) != 3 {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	for _, item := range items {
		if item.Kind == "endpoint" && item.Value != "https://app.example.test/orders" {
			t.Fatalf("query leaked: %+v", item)
		}
	}
	csv, err := Parse(Input{Source: "generic", Format: "csv", Content: "kind,value\nendpoint,https://example.test/a\nendpoint,https://example.test/a\n"})
	if err != nil || len(csv) != 1 {
		t.Fatalf("csv=%+v err=%v", csv, err)
	}
	fromBOM, err := Parse(Input{Source: "scope_sentry", Format: "csv", Content: "\ufeffkind,value\nroot_domain,example.test\n"})
	if err != nil || len(fromBOM) != 1 || fromBOM[0].Kind != "root_domain" {
		t.Fatalf("ScopeSentry explicit kind: %+v err=%v", fromBOM, err)
	}
}

func TestImportRejectsAmbiguousAndCredentialURLs(t *testing.T) {
	for _, input := range []Input{
		{Source: "generic", Format: "json", Content: `[{"kind":"company","value":"Acme"}]`},
		{Source: "generic", Format: "lines", Content: "https://user:pass@example.test/"},
		{Source: "scope_sentry", Format: "json", Content: `[{"unknown":"value"}]`},
		{Source: "generic", Format: "lines", Content: "example.test\n\ninvalid\n" + string(make([]byte, 512<<10))},
	} {
		if _, err := Parse(input); err == nil {
			t.Fatalf("accepted %+v", input.Source)
		}
	}
}
