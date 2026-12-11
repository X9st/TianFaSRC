package tool

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/X9st/TianFaSRC/internal/review"
	"github.com/X9st/TianFaSRC/internal/task"
)

type reviewVerifyInput struct {
	FindingID string `json:"finding_id"`
	Verdict   string `json:"verdict"`
	Baseline  string `json:"baseline_fact_id"`
	Proof     string `json:"proof_fact_id"`
	Control   string `json:"control_fact_id"`
	Note      string `json:"note"`
}

// UnmarshalJSON accepts the *_id spellings too: models routinely drop the "_fact"
// segment, and a rejected call costs a whole review round.
func (v *reviewVerifyInput) UnmarshalJSON(data []byte) error {
	var raw struct {
		FindingID string `json:"finding_id"`
		Verdict   string `json:"verdict"`
		Baseline  string `json:"baseline_fact_id"`
		Proof     string `json:"proof_fact_id"`
		Control   string `json:"control_fact_id"`
		Baseline2 string `json:"baseline_id"`
		Proof2    string `json:"proof_id"`
		Control2  string `json:"control_id"`
		Note      string `json:"note"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	v.FindingID, v.Verdict, v.Note = raw.FindingID, raw.Verdict, raw.Note
	v.Baseline = firstNonEmpty(raw.Baseline, raw.Baseline2)
	v.Proof = firstNonEmpty(raw.Proof, raw.Proof2)
	v.Control = firstNonEmpty(raw.Control, raw.Control2)
	return nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

func decodeReviewVerify(raw json.RawMessage) (reviewVerifyInput, error) {
	var value reviewVerifyInput
	if err := decodeStrict(raw, &value); err != nil {
		return value, err
	}
	value.FindingID = strings.TrimSpace(value.FindingID)
	value.Verdict = strings.TrimSpace(value.Verdict)
	value.Note = strings.TrimSpace(value.Note)
	if value.FindingID == "" || len(value.Note) < 10 {
		return value, task.ErrInvalid
	}
	// A non-UUID id reaches Postgres as invalid input and comes back as a driver
	// error; reject it here so the worker gets a usable message instead.
	for _, id := range []string{value.Baseline, value.Proof, value.Control} {
		if id != "" && !uuidLike(id) {
			return value, task.ErrInvalid
		}
	}
	switch value.Verdict {
	case "verified", "not_reproduced", "needs_evidence":
	default:
		return value, task.ErrInvalid
	}
	return value, nil
}

// submitReview closes the review loop. Without this tool a review worker could
// re-run the requests but had no way to record a verdict, so every review ran to
// exhaustion and the finding stayed pending forever.
func (d Dispatcher) submitReview(ctx context.Context, call Call) (Result, error) {
	input, err := decodeReviewVerify(call.Input)
	if err != nil {
		return Result{}, err
	}
	item, err := (review.Store{Pool: d.Pool}).Submit(ctx, call.OrganizationID, call.TaskID, call.IntentID, input.FindingID, input.Verdict, input.Baseline, input.Proof, input.Control, input.Note)
	if err != nil {
		return Result{}, err
	}
	out, _ := json.Marshal(map[string]any{"review_id": item.ID, "state": item.State, "verdict": item.Verdict})
	return Result{Summary: "复核结论已提交：" + item.Verdict, Output: out, ContentType: "application/json"}, nil
}
