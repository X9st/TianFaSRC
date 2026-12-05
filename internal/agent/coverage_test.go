package agent

import "testing"

func TestNormalizeGapPathCollapsesObjectIDs(t *testing.T) {
	cases := map[string]string{
		"/gateway/parcels/1001":                           "/gateway/parcels/{id}",
		"/gateway/parcels/1002/items/7":                   "/gateway/parcels/{id}/items/{id}",
		"/api/users/01a22cdc-6428-7928-9d7a-28b58fdc6c7f": "/api/users/{id}",
		"/hub/overview":                                   "/hub/overview",
		"/":                                               "/",
	}
	for input, want := range cases {
		if got := normalizeGapPath(input); got != want {
			t.Fatalf("normalize(%q)=%q want %q", input, got, want)
		}
	}
}

func TestQueryKeysReturnNamesOnly(t *testing.T) {
	keys := queryKeys("http://lab-unknown:3000/gateway/parcels/search?ref=NF-2026-1001&page=2")
	if len(keys) != 2 || keys[0] != "page" || keys[1] != "ref" {
		t.Fatalf("keys=%v", keys)
	}
	for _, key := range keys {
		if key == "NF-2026-1001" {
			t.Fatalf("parameter value leaked: %v", keys)
		}
	}
}

func TestStaticAssetFilter(t *testing.T) {
	if !staticAsset("/static/vendor-9a1c7f.js") || !staticAsset("/img/logo.PNG") {
		t.Fatal("expected static assets to be filtered")
	}
	if staticAsset("/gateway/parcels/search") || staticAsset("/gateway/parcels") {
		t.Fatal("api paths must not be treated as static assets")
	}
}
