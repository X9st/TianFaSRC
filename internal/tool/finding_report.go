package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"

	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/finding"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/review"
	"github.com/X9st/TianFaSRC/internal/task"
)

// findingReportInput is the Worker-facing report shape. AssetIDs may be empty:
// the server derives the endpoint from a real observation of the same Run.
// EvidenceIDs are tool_call ids from the same Run; they are bound in order:
// baseline, proof, then supporting.
type findingReportInput struct {
	finding.Input
	EvidenceIDs []string `json:"evidence_ids,omitempty"`
	TrafficIDs  []string `json:"traffic_ids,omitempty"`
	ArtifactIDs []string `json:"artifact_ids,omitempty"`
	// Hypothesis records an explicit guess. A normal report must carry the tool
	// calls that produced the observation; otherwise "found a vulnerability"
	// and "guessed a vulnerability" look identical downstream.
	Hypothesis bool `json:"hypothesis,omitempty"`
}

func decodeFindingReport(raw json.RawMessage) (findingReportInput, error) {
	var value findingReportInput
	if err := decodeStrict(normalizeFindingReport(raw), &value); err != nil {
		return value, task.ErrInvalid
	}
	if value.TaskID != "" || value.SourceIntentID != "" || value.SourceRunID != "" {
		return value, task.ErrInvalid
	}
	if len(value.AssetIDs) > 50 || len(value.EvidenceIDs) > 20 || len(value.TrafficIDs) > 20 || len(value.ArtifactIDs) > 20 {
		return value, task.ErrInvalid
	}
	for _, ids := range [][]string{value.EvidenceIDs, value.TrafficIDs, value.ArtifactIDs} {
		for _, id := range ids {
			if !uuidLike(id) {
				return value, task.ErrInvalid
			}
		}
	}
	return value, nil
}

func validateReportEvidence(hypothesis bool, evidenceIDs, trafficIDs, artifactIDs []string) error {
	if hypothesis {
		if len(evidenceIDs)+len(trafficIDs)+len(artifactIDs) > 0 {
			return errors.New("hypothesis=true 时不能同时提交 evidence_ids/traffic_ids/artifact_ids")
		}
		return nil
	}
	if len(evidenceIDs)+len(trafficIDs)+len(artifactIDs) == 0 {
		return errors.New("上报漏洞必须带 evidence_ids、traffic_ids 或 artifact_ids（均须属于本 Run）；只记录未验证假设请设 hypothesis=true")
	}
	return nil
}

// normalizeFindingReport accepts a single reproduction string from providers
// that ignore the array shape. Step order and content are preserved.
func normalizeFindingReport(raw json.RawMessage) json.RawMessage {
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil {
		return raw
	}
	steps, ok := fields["reproduction_steps"]
	if !ok {
		return raw
	}
	var single string
	if json.Unmarshal(steps, &single) != nil {
		return raw
	}
	encoded, err := json.Marshal([]string{single})
	if err != nil {
		return raw
	}
	fields["reproduction_steps"] = encoded
	normalized, err := json.Marshal(fields)
	if err != nil {
		return raw
	}
	return normalized
}

// autoEndpointAsset derives an endpoint asset from the latest successful HTTP
// observation of this Run. It never invents a URL from model text.
func (d Dispatcher) autoEndpointAsset(ctx context.Context, call Call) (string, error) {
	var rawURL string
	err := d.Pool.QueryRow(ctx, `SELECT url FROM traffic WHERE run_id=$1 AND task_id=$2 AND intent_id=$3 AND organization_id=$4 ORDER BY requested_at DESC LIMIT 1`, call.RunID, call.TaskID, call.IntentID, call.OrganizationID).Scan(&rawURL)
	if err != nil {
		err = d.Pool.QueryRow(ctx, `SELECT input->>'url' FROM tool_calls WHERE run_id=$1 AND task_id=$2 AND intent_id=$3 AND organization_id=$4 AND name IN ('http.read','http.exchange','http.replay') AND status='succeeded' AND coalesce(input->>'url','')<>'' ORDER BY completed_at DESC NULLS LAST, created_at DESC LIMIT 1`, call.RunID, call.TaskID, call.IntentID, call.OrganizationID).Scan(&rawURL)
	}
	if err != nil {
		return "", errors.New("本方向还没有真实 HTTP 观察：请先用 http.exchange（登录态用 auth_profile_id）在本方向重新请求目标，再调用 finding.report；只读历史流量不算")
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Hostname() == "" {
		return "", task.ErrInvalid
	}
	item, err := (task.Store{Pool: d.Pool}).UpsertAsset(ctx, call.OrganizationID, call.ActorID, task.AssetInput{Kind: "endpoint", Value: rawURL, SourceTaskID: &call.TaskID})
	if err != nil {
		return "", err
	}
	return item.ID, nil
}

// bindReportedEvidence binds traffic recorded by this Run. Missing traffic is
// reported back instead of failing the already-created draft.
func (d Dispatcher) bindReportedEvidence(ctx context.Context, store finding.Store, call Call, findingID string, toolCallIDs []string) (int, []string) {
	unique := make([]string, 0, len(toolCallIDs))
	seen := map[string]bool{}
	for _, id := range toolCallIDs {
		if id != "" && !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	bound := 0
	problems := []string{}
	for i, toolCallID := range unique {
		role := "supporting"
		switch {
		case len(unique) == 1:
			role = "proof"
		case i == 0:
			role = "baseline"
		case i == 1:
			role = "proof"
		}
		var trafficID string
		err := d.Pool.QueryRow(ctx, `SELECT id FROM traffic WHERE tool_call_id=$1 AND run_id=$2 AND task_id=$3 AND organization_id=$4 ORDER BY requested_at DESC LIMIT 1`, toolCallID, call.RunID, call.TaskID, call.OrganizationID).Scan(&trafficID)
		if err != nil {
			problems = append(problems, toolCallID+": 缺少同 Run 流量")
			continue
		}
		if _, err := store.BindTraffic(ctx, call.OrganizationID, call.ActorID, findingID, trafficID, role, "Worker 自动绑定"); err != nil {
			problems = append(problems, fmt.Sprintf("%s: %v", toolCallID, err))
			continue
		}
		bound++
	}
	return bound, problems
}

// Evidence binding is explicit: only tool_call ids supplied by the model are
// bound. A Run may observe unrelated endpoints, and final proof selection stays
// a human-reviewed action.

func (d Dispatcher) reportFinding(ctx context.Context, call Call) (Result, error) {
	input, err := decodeFindingReport(call.Input)
	if err != nil {
		return Result{}, err
	}
	if err := validateReportEvidence(input.Hypothesis, input.EvidenceIDs, input.TrafficIDs, input.ArtifactIDs); err != nil {
		return Result{}, err
	}
	input.TaskID, input.SourceIntentID, input.SourceRunID = call.TaskID, call.IntentID, call.RunID
	if len(input.AssetIDs) == 0 {
		assetID, assetErr := d.autoEndpointAsset(ctx, call)
		if assetErr != nil {
			return Result{}, assetErr
		}
		input.AssetIDs = []string{assetID}
	}
	store := finding.Store{Pool: d.Pool, Blobs: blob.Store{Root: d.DataDir}}
	item, err := store.Create(ctx, call.OrganizationID, call.ActorID, input.Input)
	if err != nil {
		return Result{}, err
	}
	bound, problems := d.bindReportedEvidence(ctx, store, call, item.ID, input.EvidenceIDs)
	directTraffic, trafficProblems := d.bindTrafficIDs(ctx, store, call, item.ID, input.TrafficIDs)
	directArtifacts, artifactProblems := d.bindArtifactIDs(ctx, call, item.ID, input.ArtifactIDs)
	bound += directTraffic + directArtifacts
	problems = append(problems, trafficProblems...)
	problems = append(problems, artifactProblems...)
	if fresh, getErr := store.Get(ctx, call.OrganizationID, item.ID); getErr == nil {
		item = fresh
	}
	reviewID := ""
	if !input.Hypothesis {
		if created, reviewErr := (review.Store{Pool: d.Pool}).CreateForFinding(ctx, call.OrganizationID, item.ID); reviewErr == nil {
			reviewID = created.ID
		}
	}
	payload, _ := json.Marshal(map[string]any{"finding": item, "evidence_bound": bound, "evidence_problems": problems, "hypothesis": input.Hypothesis, "review_id": reviewID})
	summary := fmt.Sprintf("已创建或合并 Finding 草稿：%s；绑定证据 %d 条", item.Title, bound)
	if input.Hypothesis {
		if _, err := d.Pool.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload) VALUES($1,$2,$3,'finding.hypothesis',$4)`, identity.NewID(), call.OrganizationID, call.TaskID, map[string]any{"finding_id": item.ID, "run_id": call.RunID}); err != nil {
			return Result{}, err
		}
		summary = fmt.Sprintf("已记录未验证假设：%s（没有绑定证据，不能作为确认漏洞）", item.Title)
	} else if len(problems) > 0 {
		summary += fmt.Sprintf("，%d 条未绑定", len(problems))
	}
	return Result{Summary: summary, Output: payload, ContentType: "application/json"}, nil
}

// bindTrafficIDs binds traffic ids the Worker named directly (for example a
// request made by sqlmap through bash, which has no structured tool_call input).
func (d Dispatcher) bindTrafficIDs(ctx context.Context, store finding.Store, call Call, findingID string, ids []string) (int, []string) {
	bound := 0
	problems := []string{}
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		role := "supporting"
		if len(ids) == 1 || bound == 0 {
			role = "proof"
		}
		if _, err := store.BindTraffic(ctx, call.OrganizationID, call.ActorID, findingID, id, role, "Worker 直接绑定"); err != nil {
			problems = append(problems, id+": "+err.Error())
			continue
		}
		bound++
	}
	return bound, problems
}

// bindArtifactIDs binds command/file artifacts already recorded for this task.
func (d Dispatcher) bindArtifactIDs(ctx context.Context, call Call, findingID string, ids []string) (int, []string) {
	bound := 0
	problems := []string{}
	seen := map[string]bool{}
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		var position int
		if err := d.Pool.QueryRow(ctx, `SELECT COALESCE(MAX(position),-1)+1 FROM artifact_bindings WHERE finding_id=$1`, findingID).Scan(&position); err != nil {
			problems = append(problems, id+": "+err.Error())
			continue
		}
		tag, err := d.Pool.Exec(ctx, `INSERT INTO artifact_bindings(id,finding_id,artifact_id,role,note,position)
SELECT $1,$2,a.id,'supporting','Worker 直接绑定',$3 FROM evidence_artifacts a
WHERE a.id=$4 AND a.task_id=$5 AND a.organization_id=$6
ON CONFLICT (finding_id,artifact_id) DO NOTHING`, identity.NewID(), findingID, position, id, call.TaskID, call.OrganizationID)
		if err != nil {
			problems = append(problems, id+": "+err.Error())
			continue
		}
		if tag.RowsAffected() == 0 {
			problems = append(problems, id+": 不属于本任务或已绑定")
			continue
		}
		bound++
	}
	return bound, problems
}
