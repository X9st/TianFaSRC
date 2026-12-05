package tool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

type pauseInput struct {
	Reason string `json:"reason"`
	Needs  string `json:"needs"`
}

func decodeTaskPause(raw json.RawMessage) (pauseInput, error) {
	var value pauseInput
	if err := decodeStrict(raw, &value); err != nil {
		return value, task.ErrInvalid
	}
	value.Reason = strings.TrimSpace(value.Reason)
	value.Needs = strings.TrimSpace(value.Needs)
	if len(value.Reason) < 10 {
		return value, task.ErrInvalid
	}
	return value, nil
}

// pauseForLogin lets a worker stop the task instead of burning its budget on a
// step that cannot succeed without a credential only a human can supply. The
// task stays paused with a readable reason; adding the identity and resuming
// reopens the same intent.
func (d Dispatcher) pauseForLogin(ctx context.Context, call Call) (Result, error) {
	input, err := decodeTaskPause(call.Input)
	if err != nil {
		return Result{}, err
	}
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE tasks SET status='paused',version=version+1,updated_at=now() WHERE id=$1 AND organization_id=$2 AND status='running'`, call.TaskID, call.OrganizationID)
	if err != nil {
		return Result{}, err
	}
	if tag.RowsAffected() != 1 {
		return Result{}, task.ErrConflict
	}
	if _, err := tx.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload) VALUES($1,$2,$3,'task.pause_requested',$4)`,
		identity.NewID(), call.OrganizationID, call.TaskID, map[string]any{"reason": input.Reason, "needs": input.Needs, "intent_id": call.IntentID}); err != nil {
		return Result{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Result{}, err
	}
	out, _ := json.Marshal(map[string]any{"paused": true, "needs": input.Needs})
	return Result{Summary: "任务已暂停等待人工补充：" + input.Needs, Output: out, ContentType: "application/json"}, nil
}

var _ = errors.New
