package capability

import "testing"

func TestContextKeyIsStableAndScoped(t *testing.T) {
	base := contextKey("identity", "https://app.example", "user-a")
	if base != contextKey("identity", "https://app.example", "user-a") {
		t.Fatal("context key must be deterministic")
	}
	if base == contextKey("identity", "https://app.example", "user-b") {
		t.Fatal("different principals must not share a context key")
	}
	if base == contextKey("role", "https://app.example", "user-a") {
		t.Fatal("different kinds must not share a context key")
	}
}

func TestCleanScopeRejectsSecretsAndNoise(t *testing.T) {
	cases := []string{
		"https://user:pass@app.example/path",
		"https://app.example/path?token=abc",
		"https://app.example/path#frag",
		"ftp://app.example/path",
		"app.example/path",
		"",
	}
	for _, raw := range cases {
		if _, err := cleanScope(raw); err == nil {
			t.Fatalf("cleanScope(%q) should be rejected", raw)
		}
	}
	got, err := cleanScope("https://app.example/api/v1/")
	if err != nil || got != "https://app.example/api/v1" {
		t.Fatalf("cleanScope normalized = %q, err = %v", got, err)
	}
}
