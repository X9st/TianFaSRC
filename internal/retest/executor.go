// Package retest replays a finding's pinned proof request against the current
// target. It is deliberately separate from internal/finding: the executor needs
// the HTTP tool stack, and the tool package already imports finding.
package retest

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/egress"
	"github.com/X9st/TianFaSRC/internal/finding"
	"github.com/X9st/TianFaSRC/internal/policy"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/X9st/TianFaSRC/internal/tool"
	"github.com/X9st/TianFaSRC/internal/traffic"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Executor struct {
	Pool     *pgxpool.Pool
	DataDir  string
	Enforcer policy.Enforcer
	// Throttle keeps a replay from hammering a host the workers already tripped.
	Throttle *egress.Throttle
}

// Run executes one pending automatic retest. A retest that is already running
// or finished is returned as-is: scheduling the same evidence version twice must
// never send the request twice.
func (e Executor) Run(ctx context.Context, orgID, actorID, retestID string) (finding.Retest, error) {
	store := finding.Store{Pool: e.Pool, Blobs: blob.Store{Root: e.DataDir}}
	claimed, err := store.ClaimRetest(ctx, orgID, retestID)
	if err != nil {
		return finding.Retest{}, err
	}
	if !claimed {
		return store.GetRetest(ctx, orgID, retestID)
	}
	item, err := store.GetRetest(ctx, orgID, retestID)
	if err != nil {
		return finding.Retest{}, err
	}
	fail := func(reason string) (finding.Retest, error) {
		_ = store.FailRetest(ctx, orgID, retestID, reason)
		return store.GetRetest(ctx, orgID, retestID)
	}

	evidence, err := store.Evidence(ctx, orgID, item.FindingID)
	if err != nil {
		return fail("读取证据失败：" + err.Error())
	}
	var baseline, proof *finding.Evidence
	for i := range evidence {
		switch evidence[i].Role {
		case "baseline":
			baseline = &evidence[i]
		case "proof":
			proof = &evidence[i]
		}
	}
	if proof == nil || proof.SourceTrafficID == nil {
		return fail("没有可重放的 proof 证据")
	}

	trafficStore := traffic.Store{Pool: e.Pool, Blobs: blob.Store{Root: e.DataDir}}
	original, err := trafficStore.Get(ctx, orgID, *proof.SourceTrafficID, false)
	if err != nil {
		return fail("读取原始流量失败：" + err.Error())
	}
	if original.RequestSHA256 == nil {
		return fail("原始流量缺少请求字节")
	}
	raw, err := trafficStore.Blobs.Read(ctx, *original.RequestSHA256)
	if err != nil {
		return fail("读取原始请求失败：" + err.Error())
	}
	exchange, err := tool.BuildReplayExchange(raw, original.URL, tool.ReplayInput{SourceTrafficID: original.ID})
	if err != nil {
		return fail("构造重放请求失败：" + err.Error())
	}
	payload, err := json.Marshal(exchange)
	if err != nil {
		return fail(err.Error())
	}

	executor := tool.HTTPExchange{
		Enforcer: e.Enforcer,
		Egress:   tool.EgressLimits{Throttle: e.Throttle, OrganizationID: orgID, TaskID: item.TaskID},
		Scopes: func(ctx context.Context) ([]task.ScopeEntry, int64, error) {
			current, err := (task.Store{Pool: e.Pool}).Get(ctx, orgID, item.TaskID)
			return current.Scope, current.Task.ScopeVersion, err
		},
		IdentityHeaders: func(ctx context.Context, id, url string) (map[string]string, error) {
			return (tool.HTTPIdentityStore{Pool: e.Pool, DataDir: e.DataDir}).Headers(ctx, orgID, item.TaskID, id, url)
		},
	}
	result, _, err := executor.Execute(ctx, payload)
	if err != nil {
		return fail("重放失败：" + err.Error())
	}
	if result.Exchange == nil {
		return fail("重放没有返回响应")
	}

	exchangeResult := result.Exchange
	recorded, err := trafficStore.Record(ctx, traffic.RecordInput{
		OrganizationID:  orgID,
		TaskID:          item.TaskID,
		Method:          exchangeResult.Method,
		URL:             exchangeResult.URL,
		RemoteIP:        exchangeResult.RemoteIP,
		StatusCode:      exchangeResult.StatusCode,
		TLS:             exchangeResult.TLS,
		RequestHeaders:  exchangeResult.RequestHeaders,
		ResponseHeaders: exchangeResult.ResponseHeaders,
		RequestRaw:      exchangeResult.RequestRaw,
		ResponseRaw:     exchangeResult.ResponseRaw,
		RequestedAt:     exchangeResult.RequestedAt,
		RespondedAt:     exchangeResult.RespondedAt,
	})
	if err != nil {
		return fail("记录复测流量失败：" + err.Error())
	}

	var baselineBody string
	var baselineRaw []byte
	if baseline != nil && baseline.SourceTrafficID != nil {
		if entry, err := trafficStore.Get(ctx, orgID, *baseline.SourceTrafficID, false); err == nil {
			baselineBody = entry.ResponseBodySHA256
		}
		if raw, err := trafficStore.ReadBody(ctx, orgID, *baseline.SourceTrafficID, "response"); err == nil {
			baselineRaw = raw
		}
	}
	var proofRaw []byte
	if raw, err := trafficStore.ReadBody(ctx, orgID, *proof.SourceTrafficID, "response"); err == nil {
		proofRaw = raw
	}
	conclusion, rule := verdictWithNormalizedBodies(original.ResponseBodySHA256, baselineBody, recorded.ResponseBodySHA256, proofRaw, baselineRaw, exchangeResult.ResponseRaw)
	observations, _ := json.Marshal(map[string]any{
		"previous": map[string]any{
			"snapshot_id":     proof.SnapshotID,
			"traffic_id":      *proof.SourceTrafficID,
			"status_code":     original.StatusCode,
			"response_sha256": proof.ResponseSHA256,
		},
		"current": map[string]any{
			"traffic_id":      recorded.ID,
			"status_code":     recorded.StatusCode,
			"response_sha256": recorded.ResponseSHA256,
		},
		"rule":          rule,
		"scope_version": item.ScopeVersion,
		"checked_at":    time.Now().UTC().Format(time.RFC3339),
	})
	if _, err := store.BindTraffic(ctx, orgID, actorID, item.FindingID, recorded.ID, "verification", "自动复测 "+item.ID); err != nil {
		// The verdict still stands; the missing verification binding is visible
		// in the finding's evidence list and must not be silently reported as if
		// the evidence had been attached.
		conclusion = "inconclusive"
		observations, _ = json.Marshal(map[string]any{
			"previous": map[string]any{"snapshot_id": proof.SnapshotID, "traffic_id": *proof.SourceTrafficID},
			"current":  map[string]any{"traffic_id": recorded.ID, "status_code": recorded.StatusCode},
			"rule":     "verification binding failed: " + err.Error(),
		})
	}
	if err := store.FinishRetest(ctx, orgID, retestID, conclusion, observations); err != nil {
		return finding.Retest{}, err
	}
	return store.GetRetest(ctx, orgID, retestID)
}

// verdict compares the new response with the two observations the finding was
// built on. Matching the proof means the behaviour is unchanged; matching the
// baseline means the differential disappeared. Anything else is inconclusive,
// because a byte-level change can be a timestamp rather than a fix.
func verdictWithNormalizedBodies(proofHash, baselineHash, currentHash string, proofRaw, baselineRaw, currentRaw []byte) (string, string) {
	if c, r := verdict(proofHash, baselineHash, currentHash); c != "inconclusive" {
		return c, r
	}
	if len(currentRaw) > 0 {
		curNorm := tool.NormalizeHTTPBody(currentRaw)
		if len(proofRaw) > 0 {
			proofNorm := tool.NormalizeHTTPBody(proofRaw)
			if curNorm.NormalizedSHA256 == proofNorm.NormalizedSHA256 {
				return "still_vulnerable", "current body matches proof observation after stripping dynamic timestamps/nonces"
			}
		}
		if len(baselineRaw) > 0 {
			baseNorm := tool.NormalizeHTTPBody(baselineRaw)
			if curNorm.NormalizedSHA256 == baseNorm.NormalizedSHA256 {
				return "fixed", "current body matches baseline observation after stripping dynamic timestamps/nonces"
			}
		}
	}
	return verdict(proofHash, baselineHash, currentHash)
}

func verdict(proofBody, baselineBody, currentBody string) (string, string) {
	// Compare bodies, not raw responses: Date and hop-by-hop headers change on
	// every request even when the target behaves identically.
	if proofBody != "" && currentBody != "" && currentBody == proofBody {
		return "still_vulnerable", "current body matches proof observation"
	}
	if baselineBody != "" && currentBody != "" && currentBody == baselineBody {
		return "fixed", "current body matches baseline observation"
	}
	if currentBody == "" {
		return "inconclusive", "response body hash unavailable"
	}
	return "inconclusive", fmt.Sprintf("current body %s differs from both bound observations", shortHash(currentBody))
}

func shortHash(value string) string {
	if len(value) > 12 {
		return value[:12]
	}
	return value
}
