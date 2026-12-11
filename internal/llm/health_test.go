package llm

import (
	"testing"
	"time"
)

func TestHealthRegistryRotatesSiblingKeysAndDemotesTrippedProfiles(t *testing.T) {
	reg := NewHealthRegistry()
	chain := []Profile{
		{ID: "k1", BaseURL: "https://api.example/v1", Model: "m-pro"},
		{ID: "k2", BaseURL: "https://api.example/v1", Model: "m-pro"},
		{ID: "fallback", BaseURL: "https://backup.example/v1", Model: "m-backup"},
	}
	first := reg.Order(chain)
	second := reg.Order(chain)
	if first[0].ID == second[0].ID {
		t.Fatalf("expected round-robin rotation across duplicate keys, got %s then %s", first[0].ID, second[0].ID)
	}

	reg.Trip("k1", "rate_limit", false)
	reg.Trip("k2", "authentication", true)
	ordered := reg.Order(chain)
	if ordered[0].ID != "fallback" {
		t.Fatalf("expected healthy fallback first when k1/k2 tripped, got %s", ordered[0].ID)
	}
	if len(ordered) != 3 {
		t.Fatalf("tripped profiles must remain at tail as last resort, got %d", len(ordered))
	}

	reg.Pass("k1")
	if !reg.IsHealthy("k1", time.Now()) {
		t.Fatal("Pass should restore profile health immediately")
	}
}
