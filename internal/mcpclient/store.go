package mcpclient

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/policy"
	"github.com/X9st/TianFaSRC/internal/recordproxy"
	"github.com/X9st/TianFaSRC/internal/secret"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,79}$`)
var imagePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/@:-]{0,239}$`)
var hostPattern = regexp.MustCompile(`^(\*\.)?[A-Za-z0-9](?:[A-Za-z0-9.-]{0,252})$`)
var envPattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)

type Server struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Transport    string            `json:"transport"`
	Endpoint     string            `json:"endpoint,omitempty"`
	Command      string            `json:"command,omitempty"`
	Args         []string          `json:"args,omitempty"`
	Enabled      bool              `json:"enabled"`
	NetworkMode  string            `json:"network_mode,omitempty"`
	AllowedHosts []string          `json:"allowed_hosts,omitempty"`
	EnvSecrets   map[string]string `json:"env_secrets,omitempty"`
}

type DiscoveredTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
	SchemaHash  string          `json:"schema_hash"`
	Enabled     bool            `json:"enabled"`
}

type Store struct {
	Pool                 *pgxpool.Pool
	Enforcer             policy.Enforcer
	TestOnlyAllowHTTPURL bool
	Secrets              *secret.Store
	// EgressURL and Network describe the single outbound route for egress-mode
	// stdio servers. CACert is the recording CA the server must trust.
	EgressURL string
	Network   string
	CACert    string
}

func (s Store) Create(ctx context.Context, orgID, actorID string, input Server) (Server, error) {
	if !namePattern.MatchString(input.Name) || (input.Transport != "stdio" && input.Transport != "streamable_http") {
		return Server{}, task.ErrInvalid
	}
	if input.Transport == "streamable_http" {
		u, err := url.Parse(input.Endpoint)
		if err != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(s.TestOnlyAllowHTTPURL && u.Scheme == "http")) || u.Host == "" || input.Command != "" {
			return Server{}, task.ErrInvalid
		}
		entry, err := task.NormalizeScope(task.ScopeEntryInput{Effect: "allow", Kind: "url_prefix", Value: input.Endpoint})
		if err != nil {
			return Server{}, task.ErrInvalid
		}
		if _, err := s.Enforcer.Authorize(ctx, input.Endpoint, []task.ScopeEntry{entry}, 1); err != nil {
			return Server{}, err
		}
	} else if !imagePattern.MatchString(input.Command) || len(input.Args) > 32 || input.Endpoint != "" {
		return Server{}, task.ErrInvalid
	}
	input.NetworkMode = strings.ToLower(strings.TrimSpace(input.NetworkMode))
	if input.NetworkMode == "" {
		input.NetworkMode = "none"
	}
	if input.NetworkMode != "none" && input.NetworkMode != "egress" || input.NetworkMode == "egress" && input.Transport != "stdio" {
		return Server{}, task.ErrInvalid
	}
	if len(input.AllowedHosts) > 16 || len(input.EnvSecrets) > 16 || (input.NetworkMode == "egress" && len(input.AllowedHosts) == 0) {
		return Server{}, task.ErrInvalid
	}
	for _, host := range input.AllowedHosts {
		if !hostPattern.MatchString(host) || strings.Contains(host, "..") {
			return Server{}, task.ErrInvalid
		}
	}
	for name, secretID := range input.EnvSecrets {
		if !envPattern.MatchString(name) || len(secretID) != 36 || strings.Count(secretID, "-") != 4 {
			return Server{}, task.ErrInvalid
		}
	}
	input.ID = identity.NewID()
	input.Enabled = false
	if input.Args == nil {
		input.Args = []string{}
	}
	if input.EnvSecrets == nil {
		input.EnvSecrets = map[string]string{}
	}
	if input.AllowedHosts == nil {
		input.AllowedHosts = []string{}
	}
	args, _ := json.Marshal(input.Args)
	envSecrets, _ := json.Marshal(input.EnvSecrets)
	err := s.Pool.QueryRow(ctx, `INSERT INTO mcp_servers(id,organization_id,name,transport,endpoint,command,args,enabled,created_by,network_mode,allowed_hosts,env_secrets) VALUES($1,$2,$3,$4,NULLIF($5,''),NULLIF($6,''),$7,false,$8,$9,$10,$11) RETURNING id`, input.ID, orgID, input.Name, input.Transport, input.Endpoint, input.Command, args, actorID, input.NetworkMode, input.AllowedHosts, envSecrets).Scan(&input.ID)
	if err != nil {
		return Server{}, err
	}
	return input, nil
}

func (s Store) List(ctx context.Context, orgID string) ([]Server, error) {
	rows, err := s.Pool.Query(ctx, `SELECT id,name,transport,coalesce(endpoint,''),coalesce(command,''),args,enabled,network_mode,allowed_hosts,env_secrets FROM mcp_servers WHERE organization_id=$1 ORDER BY name`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Server{}
	for rows.Next() {
		var item Server
		var args, envSecrets []byte
		if err := rows.Scan(&item.ID, &item.Name, &item.Transport, &item.Endpoint, &item.Command, &args, &item.Enabled, &item.NetworkMode, &item.AllowedHosts, &envSecrets); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(args, &item.Args)
		_ = json.Unmarshal(envSecrets, &item.EnvSecrets)
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s Store) get(ctx context.Context, orgID, name string) (Server, error) {
	var item Server
	var args, envSecrets []byte
	err := s.Pool.QueryRow(ctx, `SELECT id,name,transport,coalesce(endpoint,''),coalesce(command,''),args,enabled,network_mode,allowed_hosts,env_secrets FROM mcp_servers WHERE organization_id=$1 AND name=$2`, orgID, name).Scan(&item.ID, &item.Name, &item.Transport, &item.Endpoint, &item.Command, &args, &item.Enabled, &item.NetworkMode, &item.AllowedHosts, &envSecrets)
	if errors.Is(err, pgx.ErrNoRows) {
		return Server{}, task.ErrNotFound
	}
	if err != nil {
		return Server{}, err
	}
	_ = json.Unmarshal(args, &item.Args)
	_ = json.Unmarshal(envSecrets, &item.EnvSecrets)
	return item, nil
}

func (s Store) session(ctx context.Context, orgID string, server Server) (*mcp.ClientSession, func(), error) {
	client := mcp.NewClient(&mcp.Implementation{Name: "tianfa", Version: "0.1.0"}, nil)
	if server.Transport == "stdio" {
		if os.Getuid() == 0 {
			return nil, nil, errors.New("MCP stdio 不能以 root 身份启动")
		}
		mode := server.NetworkMode
		if mode == "" {
			mode = "none"
		}
		proxyURL, tokenValue := "", ""
		if mode == "egress" {
			if strings.TrimSpace(s.EgressURL) == "" || len(server.AllowedHosts) == 0 {
				return nil, nil, errors.New("MCP egress 需要 EgressURL 与 allowed_hosts")
			}
			token, err := (recordproxy.TokenStore{Pool: s.Pool}).IssueMCP(ctx, orgID, server.ID, server.AllowedHosts, 5*time.Minute)
			if err != nil {
				return nil, nil, err
			}
			proxyURL, err = withProxyToken(s.EgressURL, token.Value)
			if err != nil {
				return nil, nil, err
			}
			tokenValue = token.Value
		}
		envFile, err := s.envFile(ctx, orgID, server, proxyURL)
		if err != nil {
			return nil, nil, err
		}
		name := "tianfa-mcp-" + identity.NewID()
		cleanup := func() {
			_ = s.removeContainer(context.WithoutCancel(ctx), name)
			if tokenValue != "" {
				_ = (recordproxy.TokenStore{Pool: s.Pool}).RevokeMCP(context.WithoutCancel(ctx), tokenValue)
			}
		}
		if err := s.startContainer(ctx, name, mode, server.Command); err != nil {
			return nil, nil, err
		}
		if err := s.writeStdin(ctx, name, "/run/tianfa/env", "umask 077; cat > /run/tianfa/env", strings.NewReader(envFile)); err != nil {
			cleanup()
			return nil, nil, err
		}
		if strings.TrimSpace(s.CACert) != "" {
			file, err := os.Open(s.CACert)
			if err != nil {
				cleanup()
				return nil, nil, err
			}
			defer file.Close()
			if err := s.writeStdin(ctx, name, "/etc/tianfa/ca.crt", "cat > /etc/tianfa/ca.crt", file); err != nil {
				cleanup()
				return nil, nil, err
			}
		}
		command := append([]string{}, server.Args...)
		if len(command) == 0 {
			command, err = s.imageCommand(ctx, server.Command)
			if err != nil {
				cleanup()
				return nil, nil, err
			}
		}
		if len(command) == 0 {
			cleanup()
			return nil, nil, errors.New("MCP 镜像没有可执行命令")
		}
		execArgs := []string{"exec", "-i", name, "sh", "-c", `set -a; . /run/tianfa/env; exec "$@"`, "sh", command[0]}
		execArgs = append(execArgs, command[1:]...)
		cmd := exec.CommandContext(ctx, "docker", execArgs...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
		session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
		if err != nil {
			cleanup()
			return nil, nil, err
		}
		return session, cleanup, nil
	}
	if server.Transport != "streamable_http" {
		return nil, nil, task.ErrInvalid
	}
	entry, err := task.NormalizeScope(task.ScopeEntryInput{Effect: "allow", Kind: "url_prefix", Value: server.Endpoint})
	if err != nil {
		return nil, nil, err
	}
	transport := &endpointTransport{enforcer: s.Enforcer, entry: entry}
	httpClient := &http.Client{Transport: transport, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: server.Endpoint, HTTPClient: httpClient, DisableStandaloneSSE: true, MaxRetries: -1}, nil)
	if err != nil {
		return nil, nil, err
	}
	return session, func() {}, nil
}

func withProxyToken(base, token string) (string, error) {
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" {
		return "", errors.New("MCP EgressURL 无效")
	}
	parsed.User = url.UserPassword("tianfa", token)
	return parsed.String(), nil
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func (s Store) envFile(ctx context.Context, orgID string, server Server, proxyURL string) (string, error) {
	values := map[string]string{}
	if proxyURL != "" {
		for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
			values[key] = proxyURL
		}
		values["NO_PROXY"] = "127.0.0.1,localhost"
	}
	if strings.TrimSpace(s.CACert) != "" {
		values["SSL_CERT_FILE"] = "/etc/tianfa/ca.crt"
		values["CURL_CA_BUNDLE"] = "/etc/tianfa/ca.crt"
		values["REQUESTS_CA_BUNDLE"] = "/etc/tianfa/ca.crt"
		values["GIT_SSL_CAINFO"] = "/etc/tianfa/ca.crt"
		values["NODE_EXTRA_CA_CERTS"] = "/etc/tianfa/ca.crt"
	}
	if len(server.EnvSecrets) > 0 {
		if s.Secrets == nil {
			return "", errors.New("MCP 密钥存储未配置")
		}
		for name, secretID := range server.EnvSecrets {
			var kind string
			var cipherText, nonce []byte
			if err := s.Pool.QueryRow(ctx, `SELECT kind,ciphertext,nonce FROM secret_values WHERE id=$1 AND organization_id=$2`, secretID, orgID).Scan(&kind, &cipherText, &nonce); err != nil {
				return "", err
			}
			if kind != "mcp_env" {
				return "", errors.New("MCP 密钥类型必须为 mcp_env")
			}
			value, err := s.Secrets.OpenValue(orgID, secretID, "mcp_env", cipherText, nonce)
			if err != nil {
				return "", err
			}
			values[name] = value
		}
	}
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	var builder strings.Builder
	for _, name := range names {
		builder.WriteString("export " + name + "=" + shellQuote(values[name]) + "\n")
	}
	return builder.String(), nil
}

func (s Store) startContainer(ctx context.Context, name, mode, image string) error {
	args := s.containerArgs(name, mode, image)
	command := exec.CommandContext(ctx, "docker", args...)
	var stderr strings.Builder
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("start MCP container: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func (s Store) containerArgs(name, mode, image string) []string {
	network := "none"
	if mode == "egress" {
		network = strings.TrimSpace(s.Network)
		if network == "" {
			network = "tianfa-egress"
		}
	}
	args := []string{"run", "-d", "--rm", "--name", name, "--network", network, "--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "--pids-limit", "64", "--cpus", "1", "--memory", "256m"}
	if mode == "egress" {
		args = append(args, "--dns", "127.0.0.1")
	}
	if uid := os.Getuid(); uid >= 0 {
		args = append(args, "--user", strconv.Itoa(uid)+":"+strconv.Itoa(os.Getgid()))
	}
	args = append(args, "--tmpfs", "/tmp:rw,noexec,nosuid,size=16m", "--tmpfs", "/run/tianfa:rw,noexec,nosuid,size=64k,mode=1777")
	if strings.TrimSpace(s.CACert) != "" {
		args = append(args, "--tmpfs", "/etc/tianfa:rw,noexec,nosuid,size=1m,mode=1777")
	}
	args = append(args, image, "sleep", "infinity")
	return args
}

// imageCommand returns the image's default Entrypoint + Cmd. It is used when a
// stdio server has no explicit args, so the container still runs the MCP
// process rather than the image name (a mistake the first live run caught).
func (s Store) imageCommand(ctx context.Context, image string) ([]string, error) {
	out, err := exec.CommandContext(ctx, "docker", "image", "inspect", "-f", "{{json .Config.Entrypoint}}|{{json .Config.Cmd}}", image).Output()
	if err != nil {
		return nil, fmt.Errorf("inspect MCP image: %w", err)
	}
	parts := strings.SplitN(strings.TrimSpace(string(out)), "|", 2)
	if len(parts) != 2 {
		return nil, errors.New("MCP 镜像配置无效")
	}
	command := []string{}
	for _, raw := range parts {
		raw = strings.TrimSpace(raw)
		if raw == "" || raw == "null" {
			continue
		}
		var items []string
		if err := json.Unmarshal([]byte(raw), &items); err != nil {
			return nil, err
		}
		command = append(command, items...)
	}
	return command, nil
}

func (s Store) writeStdin(ctx context.Context, container, path, script string, reader io.Reader) error {
	command := exec.CommandContext(ctx, "docker", "exec", "-i", container, "sh", "-c", script)
	command.Stdin = reader
	var stderr strings.Builder
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("write MCP %s: %w: %s", path, err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func (s Store) removeContainer(ctx context.Context, name string) error {
	command := exec.CommandContext(ctx, "docker", "rm", "-f", name)
	var stderr strings.Builder
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		text := strings.ToLower(stderr.String())
		if strings.Contains(text, "no such container") || strings.Contains(text, "not found") {
			return nil
		}
		return err
	}
	return nil
}

type endpointTransport struct {
	enforcer policy.Enforcer
	entry    task.ScopeEntry
}

func (t *endpointTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	target, err := t.enforcer.Authorize(request.Context(), request.URL.String(), []task.ScopeEntry{t.entry}, 1)
	if err != nil {
		return nil, err
	}
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialer.DialContext(ctx, "tcp", net.JoinHostPort(target.Addresses[0].String(), strconv.Itoa(target.Port)))
	}}
	defer transport.CloseIdleConnections()
	return transport.RoundTrip(request)
}

func (s Store) Discover(ctx context.Context, orgID, serverName string) ([]DiscoveredTool, error) {
	server, err := s.get(ctx, orgID, serverName)
	if err != nil {
		return nil, err
	}
	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	session, cleanup, err := s.session(callCtx, orgID, server)
	if err != nil {
		slog.Error("mcp session failed", "server", serverName, "error", err)
		return nil, err
	}
	defer cleanup()
	defer session.Close()
	items := []DiscoveredTool{}
	cursor := ""
	for page := 0; page < 10; page++ {
		listed, err := session.ListTools(callCtx, &mcp.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, err
		}
		for _, item := range listed.Tools {
			if item == nil || item.Name == "" || len(items) >= 200 {
				return nil, task.ErrInvalid
			}
			schema, err := json.Marshal(item.InputSchema)
			if err != nil || len(schema) > 64<<10 {
				return nil, task.ErrInvalid
			}
			sum := sha256.Sum256(schema)
			items = append(items, DiscoveredTool{Name: item.Name, Description: item.Description, InputSchema: schema, SchemaHash: hex.EncodeToString(sum[:])})
		}
		cursor = listed.NextCursor
		if cursor == "" {
			break
		}
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	for i := range items {
		item := &items[i]
		if err := tx.QueryRow(ctx, `INSERT INTO mcp_tools(server_id,name,description,input_schema,schema_hash,enabled) VALUES($1,$2,$3,$4,$5,false) ON CONFLICT(server_id,name) DO UPDATE SET description=excluded.description,input_schema=excluded.input_schema,schema_hash=excluded.schema_hash,enabled=CASE WHEN mcp_tools.schema_hash=excluded.schema_hash THEN mcp_tools.enabled ELSE false END RETURNING enabled`, server.ID, item.Name, item.Description, item.InputSchema, item.SchemaHash).Scan(&item.Enabled); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return items, nil
}

func (s Store) SetEnabled(ctx context.Context, orgID, actorID, name string, enabled bool) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE mcp_servers SET enabled=$3,updated_at=now() WHERE organization_id=$1 AND name=$2`, orgID, name, enabled)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return task.ErrNotFound
	}
	_, err = s.Pool.Exec(ctx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,detail) VALUES($1,$2,$3,'mcp.server_changed','mcp_server',$4)`, identity.NewID(), orgID, actorID, map[string]any{"name": name, "enabled": enabled})
	return err
}

// SetEnvSecret seals a value as an mcp_env secret and points one env name at
// it. Neither the plaintext nor a reversible form is stored in mcp_servers.
func (s Store) SetEnvSecret(ctx context.Context, orgID, actorID, serverName, envName, value string) error {
	if s.Secrets == nil || !envPattern.MatchString(envName) || len(value) < 1 || len(value) > 4096 {
		return task.ErrInvalid
	}
	var serverID string
	if err := s.Pool.QueryRow(ctx, `SELECT id FROM mcp_servers WHERE organization_id=$1 AND name=$2`, orgID, serverName).Scan(&serverID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return task.ErrNotFound
		}
		return err
	}
	secretID := identity.NewID()
	cipherText, nonce, hint, err := s.Secrets.Seal(orgID, secretID, "mcp_env", value)
	if err != nil {
		return err
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO secret_values(id,organization_id,kind,ciphertext,nonce,hint) VALUES($1,$2,'mcp_env',$3,$4,$5)`, secretID, orgID, cipherText, nonce, hint); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE mcp_servers SET env_secrets=env_secrets||jsonb_build_object($3::text,$4::text),updated_at=now() WHERE id=$1 AND organization_id=$2`, serverID, orgID, envName, secretID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id,detail) VALUES($1,$2,$3,'mcp.env_secret_set','mcp_server',$4,$5)`, identity.NewID(), orgID, actorID, serverID, map[string]any{"env": envName}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s Store) SetToolEnabled(ctx context.Context, orgID, actorID, serverName, toolName string, enabled bool) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE mcp_tools mt SET enabled=$4 FROM mcp_servers ms WHERE mt.server_id=ms.id AND ms.organization_id=$1 AND ms.name=$2 AND mt.name=$3`, orgID, serverName, toolName, enabled)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return task.ErrNotFound
	}
	_, err = s.Pool.Exec(ctx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,detail) VALUES($1,$2,$3,'mcp.tool_changed','mcp_tool',$4)`, identity.NewID(), orgID, actorID, map[string]any{"server": serverName, "tool": toolName, "enabled": enabled})
	return err
}

func (s Store) ListTools(ctx context.Context, orgID string) (map[string][]DiscoveredTool, error) {
	rows, err := s.Pool.Query(ctx, `SELECT ms.name,mt.name,mt.description,mt.input_schema,mt.schema_hash,mt.enabled FROM mcp_tools mt JOIN mcp_servers ms ON ms.id=mt.server_id WHERE ms.organization_id=$1 ORDER BY ms.name,mt.name`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := map[string][]DiscoveredTool{}
	for rows.Next() {
		var server string
		var item DiscoveredTool
		if err := rows.Scan(&server, &item.Name, &item.Description, &item.InputSchema, &item.SchemaHash, &item.Enabled); err != nil {
			return nil, err
		}
		items[server] = append(items[server], item)
	}
	return items, rows.Err()
}

func (s Store) Call(ctx context.Context, orgID, runID, serverName, toolName string, input json.RawMessage) ([]byte, error) {
	server, err := s.get(ctx, orgID, serverName)
	if err != nil || !server.Enabled {
		return nil, task.ErrInvalid
	}
	var schema json.RawMessage
	var enabled bool
	err = s.Pool.QueryRow(ctx, `SELECT mt.input_schema,mt.enabled AND EXISTS(SELECT 1 FROM run_loaded_skills rls JOIN agent_runs ar ON ar.id=rls.run_id JOIN skills sk ON sk.id=rls.skill_id WHERE rls.run_id=$4 AND sk.enabled AND $2=ANY(sk.mcps) AND (NOT EXISTS(SELECT 1 FROM task_skills ts WHERE ts.task_id=ar.task_id) OR EXISTS(SELECT 1 FROM task_skills ts WHERE ts.task_id=ar.task_id AND ts.skill_id=sk.id))) FROM mcp_tools mt JOIN mcp_servers ms ON ms.id=mt.server_id WHERE ms.organization_id=$1 AND ms.name=$2 AND mt.name=$3`, orgID, serverName, toolName, runID).Scan(&schema, &enabled)
	if err != nil || !enabled {
		return nil, task.ErrInvalid
	}
	// Inputs are validated by the shared Tool dispatcher before this method.
	callCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	session, cleanup, err := s.session(callCtx, orgID, server)
	if err != nil {
		slog.Error("mcp call session failed", "server", serverName, "tool", toolName, "error", err)
		return nil, err
	}
	defer cleanup()
	defer session.Close()
	var arguments map[string]any
	if err := json.Unmarshal(input, &arguments); err != nil {
		return nil, err
	}
	result, err := session.CallTool(callCtx, &mcp.CallToolParams{Name: toolName, Arguments: arguments})
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(result)
	if err != nil || len(encoded) > 4<<20 {
		return nil, fmt.Errorf("MCP 输出超过上限: %w", task.ErrInvalid)
	}
	if result.IsError {
		return encoded, errors.New("MCP 工具报告失败")
	}
	return encoded, nil
}
