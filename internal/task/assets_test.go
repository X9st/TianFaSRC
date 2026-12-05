package task

import "testing"

// Port is derived from the canonical key, so it is known before any probe runs.
func TestAssetPortFromCanonicalKey(t *testing.T) {
	cases := []struct {
		kind, key string
		want      int
		ok        bool
	}{
		{"endpoint", "https://example.com:443/gateway/parcels", 443, true},
		{"endpoint", "http://example.com:8080/admin", 8080, true},
		{"application", "https://example.com:8443/", 8443, true},
		{"service", "example.com:3306", 3306, true},
		{"subdomain", "example.com", 0, false},
		{"ip", "10.0.0.1", 0, false},
		{"company", "示例公司", 0, false},
	}
	for _, item := range cases {
		got, ok := assetPort(item.kind, item.key)
		if ok != item.ok || (ok && got != item.want) {
			t.Fatalf("assetPort(%s,%s)=%d,%v want %d,%v", item.kind, item.key, got, ok, item.want, item.ok)
		}
	}
}
