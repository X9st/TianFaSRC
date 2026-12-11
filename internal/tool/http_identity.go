package tool

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/X9st/TianFaSRC/internal/recordproxy"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/secret"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type HTTPIdentityInput struct {
	Name    string            `json:"name"`
	Origin  string            `json:"origin"`
	Headers map[string]string `json:"headers"`
}

type HTTPIdentity struct {
	ID        string    `json:"id"`
	TaskID    string    `json:"task_id"`
	Name      string    `json:"name"`
	Origin    string    `json:"origin"`
	CreatedAt time.Time `json:"created_at"`
}

type HTTPIdentityStore struct {
	Pool    *pgxpool.Pool
	DataDir string
}

func normalizeIdentityOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
		return "", task.ErrInvalid
	}
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 {
		return "", task.ErrInvalid
	}
	return strings.ToLower(u.Scheme + "://" + net.JoinHostPort(u.Hostname(), strconv.Itoa(portNumber))), nil
}

func validateIdentityHeaders(headers map[string]string) error {
	if len(headers) == 0 || len(headers) > 16 {
		return task.ErrInvalid
	}
	for name, value := range headers {
		lower := strings.ToLower(name)
		if lower != "authorization" && lower != "cookie" && lower != "x-api-key" && lower != "api-key" && lower != "x-auth-token" && lower != "x-csrf-token" {
			return task.ErrInvalid
		}
		if value == "" || len(value) > 8192 || strings.ContainsAny(value, "\r\n\x00") {
			return task.ErrInvalid
		}
	}
	return nil
}

func (s HTTPIdentityStore) Create(ctx context.Context, orgID, taskID, actorID string, input HTTPIdentityInput) (HTTPIdentity, error) {
	name := strings.TrimSpace(input.Name)
	origin, err := normalizeIdentityOrigin(input.Origin)
	if err != nil || name == "" || len(name) > 120 || validateIdentityHeaders(input.Headers) != nil {
		return HTTPIdentity{}, task.ErrInvalid
	}
	if _, err := (task.Store{Pool: s.Pool}).Get(ctx, orgID, taskID); err != nil {
		return HTTPIdentity{}, err
	}
	value, err := json.Marshal(input.Headers)
	if err != nil {
		return HTTPIdentity{}, err
	}
	key, err := secret.Open(s.DataDir)
	if err != nil {
		return HTTPIdentity{}, err
	}
	secretID := identity.NewID()
	cipherText, nonce, _, err := key.Seal(orgID, secretID, "http_identity", string(value))
	if err != nil {
		return HTTPIdentity{}, err
	}
	item := HTTPIdentity{ID: identity.NewID(), TaskID: taskID, Name: name, Origin: origin}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return HTTPIdentity{}, err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO secret_values(id,organization_id,kind,ciphertext,nonce,hint) VALUES($1,$2,'http_identity',$3,$4,'••••')`, secretID, orgID, cipherText, nonce); err != nil {
		return HTTPIdentity{}, err
	}
	if err := tx.QueryRow(ctx, `INSERT INTO task_http_identities(id,organization_id,task_id,name,origin,secret_ref,created_by) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING created_at`, item.ID, orgID, taskID, name, origin, secretID, actorID).Scan(&item.CreatedAt); err != nil {
		return HTTPIdentity{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id,detail) VALUES($1,$2,$3,'http_identity.created','http_identity',$4,$5)`, identity.NewID(), orgID, actorID, item.ID, map[string]any{"task_id": taskID, "name": name, "origin": origin}); err != nil {
		return HTTPIdentity{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return HTTPIdentity{}, err
	}
	return item, nil
}

func (s HTTPIdentityStore) List(ctx context.Context, orgID, taskID string) ([]HTTPIdentity, error) {
	if _, err := (task.Store{Pool: s.Pool}).Get(ctx, orgID, taskID); err != nil {
		return nil, err
	}
	rows, err := s.Pool.Query(ctx, `SELECT id,task_id,name,origin,created_at FROM task_http_identities WHERE organization_id=$1 AND task_id=$2 ORDER BY created_at,id`, orgID, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []HTTPIdentity{}
	for rows.Next() {
		var item HTTPIdentity
		if err := rows.Scan(&item.ID, &item.TaskID, &item.Name, &item.Origin, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

// Headers decrypts credentials only after binding the identity to this task and
// the exact request origin. The plaintext never enters a model tool result.
// HeadersForSession injects the operator-provisioned identity that matches the
// request origin. Browser sidecars have no per-call auth field, so their token
// carries only a tool call; the tool call name decides whether an identity may
// be applied. Credentials never reach the model.
func (s HTTPIdentityStore) HeadersForSession(ctx context.Context, session recordproxy.Session, rawURL string) (map[string]string, error) {
	if session.AuthProfileID != "" {
		return s.Headers(ctx, session.OrganizationID, session.TaskID, session.AuthProfileID, rawURL)
	}
	if session.ToolCallID == "" {
		return nil, nil
	}
	var name string
	if err := s.Pool.QueryRow(ctx, `SELECT name FROM tool_calls WHERE id=$1`, session.ToolCallID).Scan(&name); err != nil || !strings.HasPrefix(name, "browser.") {
		return nil, nil
	}
	id, err := s.IDForOrigin(ctx, session.OrganizationID, session.TaskID, rawURL)
	if err != nil || id == "" {
		return nil, err
	}
	return s.Headers(ctx, session.OrganizationID, session.TaskID, id, rawURL)
}

// IDForOrigin returns the identity whose origin exactly matches the URL, or ""
// when the operator configured none.
func (s HTTPIdentityStore) IDForOrigin(ctx context.Context, orgID, taskID, rawURL string) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Hostname() == "" {
		return "", task.ErrInvalid
	}
	origin, err := normalizeIdentityOrigin(parsed.Scheme + "://" + parsed.Host)
	if err != nil {
		return "", task.ErrInvalid
	}
	var id string
	err = s.Pool.QueryRow(ctx, `SELECT id FROM task_http_identities WHERE organization_id=$1 AND task_id=$2 AND origin=$3 ORDER BY id LIMIT 1`, orgID, taskID, origin).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return id, err
}

func (s HTTPIdentityStore) Headers(ctx context.Context, orgID, taskID, id, rawURL string) (map[string]string, error) {
	if !uuidLike(id) {
		return nil, task.ErrInvalid
	}
	var origin, secretID string
	var cipherText, nonce []byte
	err := s.Pool.QueryRow(ctx, `SELECT i.origin,v.id,v.ciphertext,v.nonce FROM task_http_identities i JOIN secret_values v ON v.id=i.secret_ref AND v.organization_id=i.organization_id WHERE i.id=$1 AND i.organization_id=$2 AND i.task_id=$3 AND v.kind='http_identity'`, id, orgID, taskID).Scan(&origin, &secretID, &cipherText, &nonce)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, task.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, task.ErrInvalid
	}
	requestOrigin, err := normalizeIdentityOrigin(u.Scheme + "://" + u.Host)
	if err != nil || requestOrigin != origin {
		return nil, task.ErrInvalid
	}
	key, err := secret.Open(s.DataDir)
	if err != nil {
		return nil, err
	}
	value, err := key.OpenValue(orgID, secretID, "http_identity", cipherText, nonce)
	if err != nil {
		return nil, err
	}
	var headers map[string]string
	if err := json.Unmarshal([]byte(value), &headers); err != nil || validateIdentityHeaders(headers) != nil {
		return nil, task.ErrInvalid
	}
	return headers, nil
}

func (s HTTPIdentityStore) Delete(ctx context.Context, orgID, taskID, id, actorID string) error {
	if !uuidLike(id) {
		return task.ErrInvalid
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var secretID string
	if err := tx.QueryRow(ctx, `DELETE FROM task_http_identities WHERE id=$1 AND organization_id=$2 AND task_id=$3 RETURNING secret_ref`, id, orgID, taskID).Scan(&secretID); errors.Is(err, pgx.ErrNoRows) {
		return task.ErrNotFound
	} else if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM secret_values WHERE id=$1 AND organization_id=$2`, secretID, orgID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id,detail) VALUES($1,$2,$3,'http_identity.deleted','http_identity',$4,$5)`, identity.NewID(), orgID, actorID, id, map[string]any{"task_id": taskID}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
