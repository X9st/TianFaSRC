package capability

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

// Capability is a verified precondition — an identity, role, tenant, decryption
// chain or reachable endpoint — that later intents depend on. Publishing one
// queues an incremental exploration intent; invalidating it blocks the intents
// that were built on the old revision.
type Capability struct {
	ID               string    `json:"id"`
	TaskID           string    `json:"task_id"`
	Kind             string    `json:"kind"`
	ContextKey       string    `json:"context_key"`
	ScopeURL         string    `json:"scope_url"`
	Principal        string    `json:"principal"`
	Description      string    `json:"description"`
	EvidenceID       string    `json:"evidence_id"`
	SourceIntentID   string    `json:"source_intent_id"`
	SessionRef       string    `json:"session_ref,omitempty"`
	Revision         int       `json:"revision"`
	State            string    `json:"state"`
	FollowupIntentID string    `json:"followup_intent_id,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

type Input struct {
	Kind        string `json:"kind"`
	ScopeURL    string `json:"scope_url"`
	Principal   string `json:"principal,omitempty"`
	Description string `json:"description,omitempty"`
	EvidenceID  string `json:"evidence_id"`
	SessionRef  string `json:"session_ref,omitempty"`
}

type Store struct {
	Pool *pgxpool.Pool
}

var kinds = map[string]bool{
	"identity": true, "role": true, "tenant": true, "decryption": true, "endpoint": true,
}

const (
	// An unlock direction maps the surface that appears after gaining a capability:
	// it has to log in again, enumerate menus, probe at least one new operation and
	// compare. Four rounds ended exhausted before the comparison.
	unlockBudgetRounds  = 6
	unlockBudgetTools   = 10
	unlockBudgetTokens  = 40000
	unlockBudgetSeconds = 200
)

func contextKey(kind, scopeURL, principal string) string {
	sum := sha256.Sum256([]byte(kind + "|" + scopeURL + "|" + principal))
	return hex.EncodeToString(sum[:])[:24]
}

func cleanScope(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" || len(value) > 500 {
		return "", fmt.Errorf("%w: scope_url required", task.ErrInvalid)
	}
	u, err := url.Parse(value)
	if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("%w: scope_url must be http(s) without credentials, query or fragment", task.ErrInvalid)
	}
	return u.Scheme + "://" + u.Host + strings.TrimSuffix(u.Path, "/"), nil
}

// Publish records a capability, validates that its evidence was produced by the
// calling intent, and queues an unlock intent for the newly reachable surface.
// Repeated publishes of the same evidence are idempotent.
func (s Store) Publish(ctx context.Context, orgID, taskID, intentID string, input Input) (Capability, error) {
	if !kinds[strings.TrimSpace(input.Kind)] {
		return Capability{}, fmt.Errorf("%w: kind must be identity/role/tenant/decryption/endpoint", task.ErrInvalid)
	}
	scope, err := cleanScope(input.ScopeURL)
	if err != nil {
		return Capability{}, err
	}
	if len(input.Principal) > 200 || len(input.Description) > 1000 || len(input.SessionRef) > 500 {
		return Capability{}, task.ErrInvalid
	}
	if strings.TrimSpace(input.EvidenceID) == "" {
		return Capability{}, fmt.Errorf("%w: evidence_id required", task.ErrInvalid)
	}

	var factState, factSource string
	err = s.Pool.QueryRow(ctx, `SELECT state,COALESCE(source_intent_id::text,'') FROM exploration_nodes
WHERE id=$1 AND task_id=$2 AND kind='fact'`, input.EvidenceID, taskID).Scan(&factState, &factSource)
	if errors.Is(err, pgx.ErrNoRows) {
		return Capability{}, fmt.Errorf("%w: evidence not found in task", task.ErrInvalid)
	}
	if err != nil {
		return Capability{}, err
	}
	if factState != "confirmed" || factSource != intentID {
		return Capability{}, fmt.Errorf("%w: evidence must be a confirmed fact produced by this intent", task.ErrInvalid)
	}

	key := contextKey(input.Kind, scope, strings.TrimSpace(input.Principal))

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Capability{}, err
	}
	defer tx.Rollback(ctx)

	var existing Capability
	err = scanOne(tx.QueryRow(ctx, capSelect+` WHERE task_id=$1 AND kind=$2 AND context_key=$3 FOR UPDATE`,
		taskID, input.Kind, key), &existing)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Capability{}, err
	}
	if err == nil && existing.State == "active" && existing.EvidenceID == input.EvidenceID {
		return existing, nil
	}

	capID := existing.ID
	revision := existing.Revision + 1
	if capID == "" {
		capID = identity.NewID()
		revision = 1
	}
	if _, err = tx.Exec(ctx, `INSERT INTO task_capabilities
(id,organization_id,task_id,kind,context_key,scope_url,principal,description,evidence_id,source_intent_id,session_ref,revision,state)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'active')
ON CONFLICT(task_id,kind,context_key) DO UPDATE SET
  scope_url=EXCLUDED.scope_url,principal=EXCLUDED.principal,description=EXCLUDED.description,
  evidence_id=EXCLUDED.evidence_id,source_intent_id=EXCLUDED.source_intent_id,
  session_ref=EXCLUDED.session_ref,revision=EXCLUDED.revision,state='active'`,
		capID, orgID, taskID, input.Kind, key, scope, strings.TrimSpace(input.Principal),
		strings.TrimSpace(input.Description), input.EvidenceID, intentID, strings.TrimSpace(input.SessionRef), revision); err != nil {
		return Capability{}, err
	}

	var goalID string
	if strings.TrimSpace(intentID) != "" {
		err = tx.QueryRow(ctx, `SELECT goal_id FROM task_intents WHERE id=$1`, intentID).Scan(&goalID)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return Capability{}, err
		}
	}
	if goalID == "" {
		err = tx.QueryRow(ctx, `SELECT id FROM task_goals WHERE task_id=$1 ORDER BY priority DESC, created_at LIMIT 1`, taskID).Scan(&goalID)
		if err != nil {
			return Capability{}, fmt.Errorf("%w: task has no goal to attach the unlock intent", task.ErrInvalid)
		}
	}

	intentNodeID := identity.NewID()
	label := strings.TrimSpace(input.Principal)
	if label == "" {
		label = input.Kind
	}
	objective := fmt.Sprintf("复用本任务已验证的%s「%s」：核对登录后新增的菜单、接口、角色、租户与业务对象，只验证相对匿名阶段新增的可达面，不重复报告身份发现", input.Kind, label)
	criteria := "对至少一个新增业务操作完成基线与对照；或证据化说明该能力实际不可用"
	dedupKey := fmt.Sprintf("unlock:%s:%d", capID, revision)

	if _, err = tx.Exec(ctx, `INSERT INTO exploration_nodes
(id,task_id,kind,state,summary,source_intent_id,authored_by,information_gain)
VALUES($1,$2,'intent','open',$3,$4,'system',2)`,
		intentNodeID, taskID, objective, nullUUID(intentID)); err != nil {
		return Capability{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO task_intents
(id,task_id,goal_id,objective,success_criteria,dedup_key,priority,budget_model_rounds,budget_tool_calls,budget_tokens,budget_seconds,budget_reason)
VALUES($1,$2,$3,$4,$5,$6,8,$7,$8,$9,$10,'能力解锁')`,
		intentNodeID, taskID, goalID, objective, criteria, dedupKey,
		unlockBudgetRounds, unlockBudgetTools, unlockBudgetTokens, unlockBudgetSeconds); err != nil {
		return Capability{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO intent_dependencies(task_id,intent_id,capability_id,capability_revision)
VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, taskID, intentNodeID, capID, revision); err != nil {
		return Capability{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE task_capabilities SET followup_intent_id=$2 WHERE id=$1`, capID, intentNodeID); err != nil {
		return Capability{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload)
VALUES($1,$2,$3,'capability.ready',$4)`,
		identity.NewID(), orgID, taskID, map[string]any{
			"capability_id": capID, "kind": input.Kind, "revision": revision,
			"evidence_id": input.EvidenceID, "unlock_intent_id": intentNodeID,
		}); err != nil {
		return Capability{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Capability{}, err
	}
	return Capability{
		ID: capID, TaskID: taskID, Kind: input.Kind, ContextKey: key, ScopeURL: scope,
		Principal: strings.TrimSpace(input.Principal), Description: strings.TrimSpace(input.Description),
		EvidenceID: input.EvidenceID, SourceIntentID: intentID,
		SessionRef: strings.TrimSpace(input.SessionRef), Revision: revision, State: "active",
		FollowupIntentID: intentNodeID, CreatedAt: time.Now().UTC(),
	}, nil
}

// Invalidate marks a capability stale and blocks every queued intent that was
// built on it. Evidence is preserved; the intents can be re-queued after the
// capability is verified again under a new revision.
func (s Store) Invalidate(ctx context.Context, orgID, taskID, capabilityID, reason string) (Capability, error) {
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Capability{}, err
	}
	defer tx.Rollback(ctx)

	var item Capability
	err = scanOne(tx.QueryRow(ctx, capSelect+` WHERE id=$1 AND task_id=$2 AND organization_id=$3 FOR UPDATE`,
		capabilityID, taskID, orgID), &item)
	if errors.Is(err, pgx.ErrNoRows) {
		return Capability{}, task.ErrNotFound
	}
	if err != nil {
		return Capability{}, err
	}
	if item.State == "stale" {
		return item, nil
	}
	if _, err = tx.Exec(ctx, `UPDATE task_capabilities SET state='stale' WHERE id=$1`, capabilityID); err != nil {
		return Capability{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE exploration_nodes n
SET state='blocked', blocked_reason='capability_stale', assessment_state='requires_review'
WHERE n.task_id=$1 AND n.kind='intent' AND n.state IN ('open','paused')
  AND EXISTS(SELECT 1 FROM intent_dependencies d WHERE d.intent_id=n.id AND d.capability_id=$2)`,
		taskID, capabilityID); err != nil {
		return Capability{}, err
	}
	if _, err = tx.Exec(ctx, `UPDATE task_intents i
SET status='blocked', blocking_reason='capability_stale'
WHERE i.task_id=$1 AND i.status IN ('open','paused')
  AND EXISTS(SELECT 1 FROM intent_dependencies d WHERE d.intent_id=i.id AND d.capability_id=$2)`,
		taskID, capabilityID); err != nil {
		return Capability{}, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload)
VALUES($1,$2,$3,'capability.invalidated',$4)`,
		identity.NewID(), orgID, taskID, map[string]any{
			"capability_id": capabilityID, "revision": item.Revision, "reason": strings.TrimSpace(reason),
		}); err != nil {
		return Capability{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Capability{}, err
	}
	item.State = "stale"
	return item, nil
}

func (s Store) ListByTask(ctx context.Context, orgID, taskID string) ([]Capability, error) {
	rows, err := s.Pool.Query(ctx, capSelect+` WHERE task_id=$1 AND organization_id=$2 ORDER BY created_at DESC LIMIT 200`, taskID, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Capability{}
	for rows.Next() {
		var item Capability
		if err := scanOne(rows, &item); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

const capSelect = `SELECT c.id,c.task_id,c.kind,c.context_key,c.scope_url,c.principal,c.description,
c.evidence_id,c.source_intent_id,COALESCE(c.session_ref,''),c.revision,c.state,
COALESCE(c.followup_intent_id::text,''),c.created_at
FROM task_capabilities c`

func scanOne(row interface {
	Scan(dest ...any) error
}, item *Capability) error {
	return row.Scan(
		&item.ID, &item.TaskID, &item.Kind, &item.ContextKey, &item.ScopeURL,
		&item.Principal, &item.Description, &item.EvidenceID, &item.SourceIntentID,
		&item.SessionRef, &item.Revision, &item.State, &item.FollowupIntentID, &item.CreatedAt,
	)
}

func nullUUID(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}
