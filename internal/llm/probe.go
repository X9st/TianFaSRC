package llm

import (
	"context"
	"errors"
	"time"
)

// ProbeResult is a single connection test. It is advisory: a failed probe marks
// the profile degraded, but it does not change the task chain.
type ProbeResult struct {
	OK         bool   `json:"ok"`
	StatusCode int    `json:"status_code,omitempty"`
	LatencyMS  int64  `json:"latency_ms"`
	ErrorClass string `json:"error_class,omitempty"`
	Message    string `json:"message"`
}

// Test sends the smallest possible completion to the profile's endpoint. It
// uses the same credential decryption and provider stack as a real round, so a
// passing probe means the URL, key, model and format all work together.
func (s Store) Test(ctx context.Context, orgID, profileID string) (ProbeResult, error) {
	profile, err := s.Get(ctx, orgID, profileID)
	if err != nil {
		return ProbeResult{}, err
	}
	credential, err := s.Credential(ctx, orgID, profileID)
	if err != nil {
		return ProbeResult{}, err
	}
	started := time.Now()
	router := Router{Store: s}
	_, callErr := router.Provider.Complete(ctx, profile, credential, []Message{{Role: "user", Content: "只回复 ok"}})
	result := ProbeResult{LatencyMS: time.Since(started).Milliseconds()}
	if callErr == nil {
		result.OK = true
		result.Message = "连接正常"
		if _, err := s.Pool.Exec(ctx, `UPDATE llm_profiles SET health_state='healthy',circuit_state='closed',soft_failures=0,cooldown_until=NULL,probe_lease_until=NULL,last_success_at=now(),updated_at=now() WHERE id=$1 AND organization_id=$2`, profileID, orgID); err != nil {
			return ProbeResult{}, err
		}
		return result, nil
	}
	var providerErr *ProviderError
	if errors.As(callErr, &providerErr) {
		result.StatusCode = providerErr.Status
		result.ErrorClass = providerErr.Class
		result.Message = providerErr.Error()
	} else {
		result.ErrorClass = "transport"
		result.Message = callErr.Error()
	}
	// Reuse the router's failure accounting so the probe and a real round agree
	// on cooldown and health transitions.
	_ = router.recordHealth(ctx, profileID, callErr)
	return result, nil
}
