package recordproxy

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"time"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type TokenStore struct{ Pool *pgxpool.Pool }
type Token struct {
	Value     string    `json:"token"`
	TaskID    string    `json:"task_id"`
	ExpiresAt time.Time `json:"expires_at"`
}

func (s TokenStore) Issue(ctx context.Context, orgID, actorID, taskID string) (Token, error) {
	var valid bool
	if err := s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tasks WHERE id=$1 AND organization_id=$2 AND status IN ('draft','queued','running','paused') AND deleted_at IS NULL)`, taskID, orgID).Scan(&valid); err != nil {
		return Token{}, err
	}
	if !valid {
		return Token{}, task.ErrNotFound
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return Token{}, err
	}
	value := base64.RawURLEncoding.EncodeToString(secret)
	hash := sha256.Sum256([]byte(value))
	expiry := time.Now().Add(time.Hour)
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Token{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO proxy_tokens(id,organization_id,task_id,created_by,token_hash,expires_at) VALUES($1,$2,$3,$4,$5,$6)`, identity.NewID(), orgID, taskID, actorID, hash[:], expiry); err != nil {
		return Token{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id,detail) VALUES($1,$2,$3,'proxy.token_issued','task',$4,$5)`, identity.NewID(), orgID, actorID, taskID, map[string]any{"expires_at": expiry}); err != nil {
		return Token{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Token{}, err
	}
	return Token{Value: value, TaskID: taskID, ExpiresAt: expiry}, nil
}

// IssueTakeover issues a task-scoped token for an operator driving the browser
// by hand. It allows mutation — a human logging in has to POST — and carries no
// run or tool call, so the traffic is attributed to the takeover rather than to
// a worker that is not running.
func (s TokenStore) IssueTakeover(ctx context.Context, orgID, actorID, taskID, authProfileID string, ttl time.Duration) (Token, error) {
	var valid bool
	if err := s.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tasks WHERE id=$1 AND organization_id=$2 AND status IN ('draft','queued','running','paused') AND deleted_at IS NULL)`, taskID, orgID).Scan(&valid); err != nil {
		return Token{}, err
	}
	if !valid {
		return Token{}, task.ErrConflict
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return Token{}, err
	}
	value := base64.RawURLEncoding.EncodeToString(secret)
	hash := sha256.Sum256([]byte(value))
	expiry := time.Now().Add(ttl)
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Token{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO proxy_tokens(id,organization_id,task_id,created_by,token_hash,expires_at,auth_profile_id,allows_mutation)
VALUES($1,$2,$3,$4,$5,$6,NULLIF($7,'')::uuid,TRUE)`, identity.NewID(), orgID, taskID, actorID, hash[:], expiry, authProfileID); err != nil {
		return Token{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id,detail) VALUES($1,$2,$3,'proxy.token_issued','task',$4,$5)`, identity.NewID(), orgID, actorID, taskID, map[string]any{"expires_at": expiry, "kind": "takeover"}); err != nil {
		return Token{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Token{}, err
	}
	return Token{Value: value, TaskID: taskID, ExpiresAt: expiry}, nil
}

// Session carries the Worker call that owns browser traffic. Ordinary API
// proxy tokens have empty call IDs and remain read-only.
type Session struct {
	OrganizationID, TaskID, ActorID string
	RunID, IntentID, ToolCallID     string
	AuthProfileID, AuthOrigin       string
	AllowsMutation                  bool
	// Operator marks a takeover token: it may mutate, but it has no tool call to
	// attribute the request to because a human, not a worker, is driving.
	Operator bool
	// Scope is "task" for ordinary proxy tokens and "mcp" for org/server
	// scoped MCP egress tokens. MCP tokens carry their own host allowlist and
	// never load a task.
	Scope        string
	MCPServerID  string
	AllowedHosts []string
}

func (s TokenStore) IssueWorker(ctx context.Context, orgID, actorID, taskID, runID, intentID, callID, authProfileID string) (Token, error) {
	return s.IssueWorkerTTL(ctx, orgID, actorID, taskID, runID, intentID, callID, authProfileID, 5*time.Minute)
}

// IssueWorkerTTL is IssueWorker with an explicit lifetime. bash.run issues a
// command-scoped token with the command timeout plus a small grace period.
func (s TokenStore) IssueWorkerTTL(ctx context.Context, orgID, actorID, taskID, runID, intentID, callID, authProfileID string, ttl time.Duration) (Token, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return Token{}, err
	}
	value := base64.RawURLEncoding.EncodeToString(secret)
	hash := sha256.Sum256([]byte(value))
	expiry := time.Now().Add(ttl)
	tag, err := s.Pool.Exec(ctx, `INSERT INTO proxy_tokens(id,organization_id,task_id,created_by,token_hash,expires_at,run_id,intent_id,tool_call_id,auth_profile_id,allows_mutation)
		SELECT $1,$2,$3,$4,$5,$6,$7,$8,$9,NULLIF($10,'')::uuid,TRUE FROM tool_calls c JOIN agent_runs r ON r.id=c.run_id
		JOIN tasks t ON t.id=c.task_id WHERE c.id=$9 AND c.organization_id=$2 AND c.task_id=$3 AND c.intent_id=$8
		AND c.run_id=$7 AND c.status='running' AND r.status='running' AND r.role='worker'
		AND t.status='running' AND t.deleted_at IS NULL AND ($10='' OR EXISTS(SELECT 1 FROM task_http_identities i WHERE i.id=NULLIF($10,'')::uuid AND i.organization_id=$2 AND i.task_id=$3))`, identity.NewID(), orgID, taskID, actorID, hash[:], expiry, runID, intentID, callID, authProfileID)
	if err != nil {
		return Token{}, err
	}
	if tag.RowsAffected() != 1 {
		return Token{}, task.ErrConflict
	}
	return Token{Value: value, TaskID: taskID, ExpiresAt: expiry}, nil
}

func (s TokenStore) Revoke(ctx context.Context, value string) error {
	hash := sha256.Sum256([]byte(value))
	_, err := s.Pool.Exec(ctx, `UPDATE proxy_tokens SET revoked_at=now() WHERE token_hash=$1 AND revoked_at IS NULL`, hash[:])
	return err
}

func (s TokenStore) Authenticate(ctx context.Context, value string) (Session, error) {
	if len(value) != 43 {
		return Session{}, errors.New("代理令牌无效")
	}
	hash := sha256.Sum256([]byte(value))
	var session Session
	err := s.Pool.QueryRow(ctx, `SELECT p.organization_id,p.task_id,p.created_by,coalesce(p.run_id::text,''),coalesce(p.intent_id::text,''),coalesce(p.tool_call_id::text,''),coalesce(p.auth_profile_id::text,''),coalesce(i.origin,''),p.allows_mutation
		FROM proxy_tokens p JOIN tasks t ON t.id=p.task_id LEFT JOIN tool_calls c ON c.id=p.tool_call_id
		LEFT JOIN agent_runs r ON r.id=p.run_id LEFT JOIN task_http_identities i ON i.id=p.auth_profile_id AND i.task_id=p.task_id AND i.organization_id=p.organization_id
		WHERE p.token_hash=$1 AND p.expires_at>now() AND p.revoked_at IS NULL AND t.deleted_at IS NULL
		AND (p.auth_profile_id IS NULL OR i.id IS NOT NULL)
		AND ((p.tool_call_id IS NULL AND p.run_id IS NULL AND t.status IN ('draft','queued','running','paused'))
		OR (p.tool_call_id IS NULL AND p.run_id IS NOT NULL AND t.status='running' AND r.status='running')
		OR (p.tool_call_id IS NOT NULL AND t.status='running' AND c.status='running' AND r.status='running'))`, hash[:]).Scan(&session.OrganizationID, &session.TaskID, &session.ActorID, &session.RunID, &session.IntentID, &session.ToolCallID, &session.AuthProfileID, &session.AuthOrigin, &session.AllowsMutation)
	if errors.Is(err, pgx.ErrNoRows) {
		var mcp Session
		err = s.Pool.QueryRow(ctx, `SELECT organization_id,server_id,allowed_hosts FROM mcp_proxy_tokens WHERE token_hash=$1 AND expires_at>now() AND revoked_at IS NULL`, hash[:]).Scan(&mcp.OrganizationID, &mcp.MCPServerID, &mcp.AllowedHosts)
		if err == nil {
			mcp.Scope, mcp.AllowsMutation = "mcp", true
			return mcp, nil
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return Session{}, errors.New("代理令牌无效或已过期")
		}
		return Session{}, err
	}
	session.Operator = session.AllowsMutation && session.RunID == "" && session.ToolCallID == ""
	return session, err
}

// IssueRun issues a run-scoped token whose tool_call_id is rebound before each
// bash command. This keeps one sandbox alive across commands while still
// attributing each command's traffic to the right tool call.
func (s TokenStore) IssueRun(ctx context.Context, orgID, actorID, taskID, runID, intentID string, ttl time.Duration) (Token, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return Token{}, err
	}
	value := base64.RawURLEncoding.EncodeToString(secret)
	hash := sha256.Sum256([]byte(value))
	expiry := time.Now().Add(ttl)
	tag, err := s.Pool.Exec(ctx, `INSERT INTO proxy_tokens(id,organization_id,task_id,created_by,token_hash,expires_at,run_id,intent_id,tool_call_id,allows_mutation)
		SELECT $1,$2,$3,$4,$5,$6,$7,$8,NULL,TRUE FROM agent_runs r JOIN tasks t ON t.id=r.task_id
		WHERE r.id=$7 AND r.organization_id=$2 AND r.task_id=$3 AND r.intent_id=$8 AND r.role='worker'
		AND r.status='running' AND t.status='running' AND t.deleted_at IS NULL`, identity.NewID(), orgID, taskID, actorID, hash[:], expiry, runID, intentID)
	if err != nil {
		return Token{}, err
	}
	if tag.RowsAffected() != 1 {
		return Token{}, task.ErrConflict
	}
	return Token{Value: value, TaskID: taskID, ExpiresAt: expiry}, nil
}

// RebindValue points a specific token at the tool call that is about to run.
// Unlike RebindToolCall it also moves a token that already carries an older
// call, so a long-lived browser token follows the current browser.* call.
func (s TokenStore) RebindValue(ctx context.Context, value, toolCallID string) error {
	if value == "" || toolCallID == "" {
		return task.ErrInvalid
	}
	hash := sha256.Sum256([]byte(value))
	tag, err := s.Pool.Exec(ctx, `UPDATE proxy_tokens SET tool_call_id=$2 WHERE token_hash=$1 AND revoked_at IS NULL AND expires_at>now()`, hash[:], toolCallID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return task.ErrConflict
	}
	return nil
}

// RebindToolCall points a run-scoped token at the command that is about to
// execute, so the proxy records its traffic under that tool call.
func (s TokenStore) RebindToolCall(ctx context.Context, runID, toolCallID string) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE proxy_tokens SET tool_call_id=$2 WHERE run_id=$1 AND tool_call_id IS NULL AND revoked_at IS NULL AND expires_at>now()`, runID, toolCallID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return task.ErrConflict
	}
	return nil
}

// IssueMCP creates an org/server-scoped egress token. It has no task or run,
// so it works for discovery as well as Worker calls; allowed_hosts is the only
// destination policy attached to it.
func (s TokenStore) IssueMCP(ctx context.Context, orgID, serverID string, allowedHosts []string, ttl time.Duration) (Token, error) {
	if len(allowedHosts) == 0 {
		return Token{}, errors.New("MCP egress requires allowed_hosts")
	}
	if ttl <= 0 || ttl > 30*time.Minute {
		ttl = 5 * time.Minute
	}
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return Token{}, err
	}
	value := base64.RawURLEncoding.EncodeToString(secret)
	hash := sha256.Sum256([]byte(value))
	expiry := time.Now().Add(ttl)
	tag, err := s.Pool.Exec(ctx, `INSERT INTO mcp_proxy_tokens(id,organization_id,server_id,token_hash,allowed_hosts,expires_at)
		SELECT $1,$2,$3,$4,$5,$6 FROM mcp_servers WHERE id=$3 AND organization_id=$2`, identity.NewID(), orgID, serverID, hash[:], allowedHosts, expiry)
	if err != nil {
		return Token{}, err
	}
	if tag.RowsAffected() != 1 {
		return Token{}, task.ErrNotFound
	}
	return Token{Value: value, ExpiresAt: expiry}, nil
}

// RevokeMCP invalidates a token when its MCP session ends.
func (s TokenStore) RevokeMCP(ctx context.Context, value string) error {
	hash := sha256.Sum256([]byte(value))
	_, err := s.Pool.Exec(ctx, `UPDATE mcp_proxy_tokens SET revoked_at=now() WHERE token_hash=$1 AND revoked_at IS NULL`, hash[:])
	return err
}
