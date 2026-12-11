package tool

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/oast"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
)

type ssrfCanaryInput struct {
	Label    string `json:"label,omitempty"`
	Provider string `json:"provider,omitempty"`
}

type ssrfPollInput struct {
	CanaryID string `json:"canary_id"`
}

func decodeSSRFCanary(raw json.RawMessage) (ssrfCanaryInput, error) {
	var value ssrfCanaryInput
	if err := decodeStrict(raw, &value); err != nil {
		return value, task.ErrInvalid
	}
	value.Label = strings.TrimSpace(value.Label)
	value.Provider = strings.ToLower(strings.TrimSpace(value.Provider))
	if len(value.Label) > 120 {
		return value, task.ErrInvalid
	}
	switch value.Provider {
	case "", "webhook", "dnslog":
	default:
		return value, task.ErrInvalid
	}
	return value, nil
}

func decodeSSRFPoll(raw json.RawMessage) (ssrfPollInput, error) {
	var value ssrfPollInput
	if err := decodeStrict(raw, &value); err != nil || !uuidLike(value.CanaryID) {
		return value, task.ErrInvalid
	}
	return value, nil
}

func (d Dispatcher) ssrfCanary(ctx context.Context, call Call, toolCallID string) (Result, error) {
	if d.OAST == nil {
		return Result{}, errors.New("SSRF 回调通道未配置")
	}
	input, err := decodeSSRFCanary(call.Input)
	if err != nil {
		return Result{}, err
	}
	if input.Provider != "" && input.Provider != d.OAST.Name() {
		return Result{}, fmt.Errorf("%w: 当前回调通道为 %s", task.ErrInvalid, d.OAST.Name())
	}
	maximum := d.OASTMaxPerRun
	if maximum <= 0 {
		maximum = 5
	}
	var used int
	if err := d.Pool.QueryRow(ctx, `SELECT count(*) FROM ssrf_canaries WHERE run_id=$1`, call.RunID).Scan(&used); err != nil {
		return Result{}, err
	}
	if used >= maximum {
		return Result{}, fmt.Errorf("%w: 本次 Run 的回调地址数量已达上限 %d", task.ErrInvalid, maximum)
	}
	label := input.Label
	if label == "" {
		label = "ssrf"
	}
	canary, err := d.OAST.Create(ctx, label)
	if err != nil {
		if errors.Is(err, oast.ErrRateLimited) {
			var existing oast.Canary
			var existingID string
			var existingExpires time.Time
			scanErr := d.Pool.QueryRow(ctx, `SELECT id,provider,label,public_url,poll_ref,poll_secret,expires_at FROM ssrf_canaries WHERE task_id=$1 AND organization_id=$2 AND provider=$3 AND status<>'expired' AND expires_at>now() ORDER BY created_at DESC LIMIT 1`, call.TaskID, call.OrganizationID, d.OAST.Name()).Scan(&existingID, &existing.Provider, &existing.Label, &existing.PublicURL, &existing.PollRef, &existing.PollSecret, &existingExpires)
			if scanErr == nil {
				payload, _ := json.Marshal(map[string]any{"canary_id": existingID, "url": existing.PublicURL, "provider": existing.Provider, "label": existing.Label, "expires_at": existingExpires, "reused": true})
				return Result{Summary: "回调服务限流，复用本任务已有的回调地址：" + existing.PublicURL, Output: payload, ContentType: "application/json"}, nil
			}
		}
		return Result{}, err
	}
	expires := canary.ExpiresAt
	if expires.IsZero() {
		expires = time.Now().Add(time.Hour)
	}
	id := identity.NewID()
	if _, err := d.Pool.Exec(ctx, `INSERT INTO ssrf_canaries(id,organization_id,task_id,run_id,tool_call_id,provider,label,public_url,poll_ref,poll_secret,expires_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`, id, call.OrganizationID, call.TaskID, call.RunID, toolCallID, canary.Provider, label, canary.PublicURL, canary.PollRef, canary.PollSecret, expires); err != nil {
		return Result{}, err
	}
	payload, _ := json.Marshal(map[string]any{"canary_id": id, "url": canary.PublicURL, "provider": canary.Provider, "label": label, "expires_at": expires})
	return Result{
		Summary:     "已创建 " + canary.Provider + " 回调地址：" + canary.PublicURL + "；只把它作为目标参数，不要直接请求",
		Output:      payload,
		ContentType: "application/json",
	}, nil
}

func (d Dispatcher) ssrfPoll(ctx context.Context, call Call) (Result, error) {
	if d.OAST == nil {
		return Result{}, errors.New("SSRF 回调通道未配置")
	}
	input, err := decodeSSRFPoll(call.Input)
	if err != nil {
		return Result{}, err
	}
	var canary oast.Canary
	var status string
	var hitCount int
	var expires time.Time
	err = d.Pool.QueryRow(ctx, `SELECT provider,label,public_url,poll_ref,poll_secret,status,hit_count,expires_at FROM ssrf_canaries WHERE id=$1 AND task_id=$2 AND organization_id=$3`, input.CanaryID, call.TaskID, call.OrganizationID).Scan(&canary.Provider, &canary.Label, &canary.PublicURL, &canary.PollRef, &canary.PollSecret, &status, &hitCount, &expires)
	if errors.Is(err, pgx.ErrNoRows) {
		return Result{}, task.ErrNotFound
	}
	if err != nil {
		return Result{}, err
	}
	if canary.Provider != d.OAST.Name() {
		return Result{}, fmt.Errorf("%w: 回调通道已变更", task.ErrInvalid)
	}
	if status == "expired" || time.Now().After(expires) {
		_, _ = d.Pool.Exec(ctx, `UPDATE ssrf_canaries SET status='expired',last_polled_at=now() WHERE id=$1`, input.CanaryID)
		payload, _ := json.Marshal(map[string]any{"canary_id": input.CanaryID, "status": "expired", "hit_count": hitCount, "expires_at": expires})
		return Result{Summary: "回调地址已过期，未再轮询", Output: payload, ContentType: "application/json"}, nil
	}
	hits, err := d.OAST.Poll(ctx, canary)
	if err != nil {
		return Result{}, err
	}
	newHits := 0
	items := make([]map[string]any, 0, len(hits))
	for _, hit := range hits {
		received := hit.ReceivedAt
		if received.IsZero() {
			received = time.Now()
		}
		summary, _ := json.Marshal(map[string]any{"query": hit.Query, "headers": hit.Headers, "provider_hit_id": hit.ID})
		sum := sha256.Sum256(summary)
		tag, insertErr := d.Pool.Exec(ctx, `INSERT INTO ssrf_canary_hits(id,canary_id,provider_hit_id,method,url,remote_ip,received_at,summary,raw_sha256) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9) ON CONFLICT(canary_id,provider_hit_id) DO NOTHING`, identity.NewID(), input.CanaryID, hit.ID, hit.Method, hit.URL, hit.RemoteIP, received, summary, hex.EncodeToString(sum[:]))
		if insertErr != nil {
			return Result{}, insertErr
		}
		if tag.RowsAffected() == 1 {
			newHits++
		}
		items = append(items, map[string]any{"id": hit.ID, "method": hit.Method, "url": hit.URL, "remote_ip": hit.RemoteIP, "received_at": received, "query": hit.Query, "headers": hit.Headers})
	}
	if _, err := d.Pool.Exec(ctx, `UPDATE ssrf_canaries SET hit_count=(SELECT count(*) FROM ssrf_canary_hits WHERE canary_id=$1),first_hit_at=COALESCE(first_hit_at,(SELECT min(received_at) FROM ssrf_canary_hits WHERE canary_id=$1)),status=CASE WHEN EXISTS(SELECT 1 FROM ssrf_canary_hits WHERE canary_id=$1) THEN 'hit' ELSE status END,last_polled_at=now() WHERE id=$1`, input.CanaryID); err != nil {
		return Result{}, err
	}
	if newHits > 0 {
		_, _ = d.Pool.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload) VALUES($1,$2,$3,'ssrf.callback_received',$4)`, identity.NewID(), call.OrganizationID, call.TaskID, map[string]any{"canary_id": input.CanaryID, "new_hits": newHits})
	}
	payload, _ := json.Marshal(map[string]any{"canary_id": input.CanaryID, "status": "active", "new_hits": newHits, "total_hits": hitCount + newHits, "hits": items, "expires_at": expires})
	summary := "暂无回调"
	if newHits > 0 {
		summary = fmt.Sprintf("收到 %d 条新回调，共 %d 条", newHits, hitCount+newHits)
	}
	return Result{Summary: summary, Output: payload, ContentType: "application/json"}, nil
}
