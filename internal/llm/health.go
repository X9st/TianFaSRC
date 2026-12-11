package llm

import (
	"sync"
	"sync/atomic"
	"time"
)

type profileHealth struct {
	failures  int
	openUntil time.Time
	lastErr   string
}

// HealthRegistry tracks transient/hard provider failures and load-spreads across
// equal-endpoint keys so concurrent workers do not repeatedly stall on a dead
// or rate-limited profile before failing over.
type HealthRegistry struct {
	mu    sync.Mutex
	items map[string]*profileHealth
	rr    atomic.Uint64
}

var DefaultHealth = NewHealthRegistry()

func NewHealthRegistry() *HealthRegistry {
	return &HealthRegistry{items: make(map[string]*profileHealth)}
}

func (h *HealthRegistry) Pass(profileID string) {
	if h == nil || profileID == "" {
		return
	}
	h.mu.Lock()
	delete(h.items, profileID)
	h.mu.Unlock()
}

func (h *HealthRegistry) Trip(profileID, errClass string, hard bool) {
	if h == nil || profileID == "" {
		return
	}
	now := time.Now()
	h.mu.Lock()
	defer h.mu.Unlock()
	entry, ok := h.items[profileID]
	if !ok {
		entry = &profileHealth{}
		h.items[profileID] = entry
	}
	entry.failures++
	entry.lastErr = errClass
	cooldown := 15 * time.Second
	if hard {
		cooldown = 2 * time.Minute
	} else if entry.failures >= 3 {
		cooldown = 45 * time.Second
	}
	until := now.Add(cooldown)
	if until.After(entry.openUntil) {
		entry.openUntil = until
	}
}

func (h *HealthRegistry) IsHealthy(profileID string, now time.Time) bool {
	if h == nil || profileID == "" {
		return true
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry, ok := h.items[profileID]
	return !ok || !now.Before(entry.openUntil)
}

// Order sorts healthy profiles ahead of tripped ones while preserving chain
// order, and rotates duplicate base_url+model sibling keys via round-robin.
func (h *HealthRegistry) Order(profiles []Profile) []Profile {
	if len(profiles) <= 1 {
		return profiles
	}
	out := append([]Profile{}, profiles...)
	// Rotate contiguous runs of profiles sharing identical BaseURL+Model (multi-key pool).
	for start := 0; start < len(out); {
		end := start + 1
		for end < len(out) && out[end].BaseURL == out[start].BaseURL && out[end].Model == out[start].Model {
			end++
		}
		if count := end - start; count > 1 {
			shift := int(h.rr.Add(1) % uint64(count))
			if shift > 0 {
				group := append([]Profile{}, out[start:end]...)
				for i := 0; i < count; i++ {
					out[start+i] = group[(i+shift)%count]
				}
			}
		}
		start = end
	}

	now := time.Now()
	healthy := make([]Profile, 0, len(out))
	tripped := make([]Profile, 0)
	for _, p := range out {
		if h.IsHealthy(p.ID, now) {
			healthy = append(healthy, p)
		} else {
			tripped = append(tripped, p)
		}
	}
	// Never return an empty slice: tripped profiles stay at the tail as last-resort fallback.
	return append(healthy, tripped...)
}
