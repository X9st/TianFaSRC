// Package browsermcp runs one Playwright MCP process per Worker run.
//
// The browser is a long-lived sidecar: the container stays up with a sleep
// entrypoint, the MCP server runs inside it over `docker exec -i`, and every
// request leaves through the run-scoped egress token so traffic rows keep their
// run_id. A run that never calls a browser tool never starts a container.
package browsermcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/recordproxy"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// snapshotFile matches the response Playwright MCP gives when a page snapshot
// is too large to inline; the content still exists inside the container.
var snapshotFile = regexp.MustCompile(`\([^)]*playwright-mcp/([^)/\s]+\.ya?ml)\)`)
var screenshotFile = regexp.MustCompile(`\([^)]*playwright-mcp/([^)/\s]+\.png)\)`)

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"input_schema"`
}

type Manager struct {
	Pool      *pgxpool.Pool
	Image     string
	Network   string
	EgressURL string
	DataDir   string
	TTL       time.Duration

	mu       sync.Mutex
	sessions map[string]*runSession
}

type runSession struct {
	name    string
	runID   string
	token   string
	session *mcp.ClientSession
	tools   []Tool
}

type CallResult struct {
	Text      string   `json:"text"`
	Artifacts []string `json:"artifacts,omitempty"`
}

func (m *Manager) Enabled() bool { return m != nil && strings.TrimSpace(m.Image) != "" }

func (m *Manager) network() string {
	if strings.TrimSpace(m.Network) == "" {
		return "tianfa-egress"
	}
	return m.Network
}

// Ensure starts the sidecar once per run and returns its tool catalogue.
func (m *Manager) Ensure(ctx context.Context, orgID, runID string) ([]Tool, error) {
	if !m.Enabled() {
		return nil, nil
	}
	if m.Pool == nil || strings.TrimSpace(m.EgressURL) == "" {
		return nil, errors.New("browser MCP 缺少数据库或 egress 地址")
	}
	m.mu.Lock()
	if m.sessions == nil {
		m.sessions = map[string]*runSession{}
	}
	if existing, ok := m.sessions[runID]; ok {
		m.mu.Unlock()
		return existing.tools, nil
	}
	m.mu.Unlock()
	var taskID, actorID, intentID string
	if err := m.Pool.QueryRow(ctx, `SELECT r.task_id, t.created_by, coalesce(r.intent_id::text,'') FROM agent_runs r JOIN tasks t ON t.id=r.task_id WHERE r.id=$1 AND r.organization_id=$2`, runID, orgID).Scan(&taskID, &actorID, &intentID); err != nil {
		return nil, err
	}
	token, err := (recordproxy.TokenStore{Pool: m.Pool}).IssueRun(ctx, orgID, actorID, taskID, runID, intentID, m.ttl())
	if err != nil {
		return nil, err
	}
	session, err := m.start(ctx, runID, token.Value)
	if err != nil {
		_ = (recordproxy.TokenStore{Pool: m.Pool}).Revoke(context.WithoutCancel(ctx), token.Value)
		return nil, err
	}
	m.mu.Lock()
	if m.sessions == nil {
		m.sessions = map[string]*runSession{}
	}
	m.sessions[runID] = session
	m.mu.Unlock()
	return session.tools, nil
}

func (m *Manager) ttl() time.Duration {
	if m.TTL > 0 {
		return m.TTL
	}
	return 30 * time.Minute
}

func (m *Manager) start(ctx context.Context, runID, token string) (*runSession, error) {
	name := "tianfa-browser-" + strings.ReplaceAll(runID, "-", "")[:16]
	_, _ = exec.CommandContext(ctx, "docker", "rm", "-f", name).CombinedOutput()
	proxyURL, err := withProxyToken(m.EgressURL, token)
	if err != nil {
		return nil, err
	}
	args := []string{
		"run", "-d", "--name", name,
		"--label", "tianfa.run_id=" + runID,
		"--label", "tianfa.browser_mcp=1",
		"--network", m.network(),
		"--read-only", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--pids-limit", "512", "--cpus", "2", "--memory", "2g",
		"--tmpfs", "/tmp:rw,exec,nosuid,size=1g",
		"--tmpfs", "/home/tianfa:rw,exec,nosuid,size=512m,uid=100,gid=101",
		"--user", "100:101",
		"--entrypoint", "sleep",
		m.Image, "infinity",
	}
	if output, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("start browser mcp: %w: %s", err, strings.TrimSpace(string(output)))
	}
	cleanup := func() { _ = exec.Command("docker", "rm", "-f", name).Run() }
	command := []string{
		"playwright-mcp", "--headless", "--isolated", "--no-sandbox",
		"--executable-path", "/usr/bin/chromium-browser",
		"--output-dir", "/tmp/playwright-mcp",
		"--proxy-server", proxyURL,
	}
	execArgs := append([]string{"exec", "-i", name, "sh", "-c", `exec "$@"`, "sh"}, command...)
	cmd := exec.CommandContext(ctx, "docker", execArgs...)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
	client := mcp.NewClient(&mcp.Implementation{Name: "tianfa-worker", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, &mcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		cleanup()
		return nil, err
	}
	tools, err := listTools(ctx, session)
	if err != nil {
		_ = session.Close()
		cleanup()
		return nil, err
	}
	return &runSession{name: name, runID: runID, token: token, session: session, tools: tools}, nil
}

// allowlist keeps the Worker's tool surface small and reviewable. Playwright
// MCP exposes tabs, PDF and network internals we do not want in a scan loop.
var allowlist = map[string]string{
	"browser_navigate":        "navigate",
	"browser_snapshot":        "snapshot",
	"browser_click":           "click",
	"browser_type":            "type",
	"browser_press_key":       "press",
	"browser_wait_for":        "wait",
	"browser_take_screenshot": "screenshot",
	"browser_evaluate":        "evaluate",
	"browser_handle_dialog":   "dialog",
	"browser_navigate_back":   "back",
}

func listTools(ctx context.Context, session *mcp.ClientSession) ([]Tool, error) {
	result, err := session.ListTools(ctx, nil)
	if err != nil {
		return nil, err
	}
	tools := []Tool{}
	for _, item := range result.Tools {
		short, ok := allowlist[item.Name]
		if !ok {
			continue
		}
		schema, err := json.Marshal(item.InputSchema)
		if err != nil {
			continue
		}
		tools = append(tools, Tool{Name: "browser." + short, Description: item.Description, Schema: schema})
	}
	if len(tools) == 0 {
		return nil, errors.New("Playwright MCP 没有可用工具")
	}
	return tools, nil
}

// BindToolCall makes the browser token writable and attributes its traffic to
// the browser.* call that is currently executing.
func (m *Manager) BindToolCall(ctx context.Context, runID, toolCallID string) error {
	m.mu.Lock()
	session := m.sessions[runID]
	m.mu.Unlock()
	if session == nil {
		return task.ErrInvalid
	}
	return (recordproxy.TokenStore{Pool: m.Pool}).RebindValue(ctx, session.token, toolCallID)
}

func (m *Manager) Call(ctx context.Context, runID, name string, input json.RawMessage) (json.RawMessage, error) {
	m.mu.Lock()
	session := m.sessions[runID]
	m.mu.Unlock()
	if session == nil {
		return nil, task.ErrInvalid
	}
	mcpName := ""
	for full, short := range allowlist {
		if name == "browser."+short {
			mcpName = full
			break
		}
	}
	if mcpName == "" {
		return nil, task.ErrInvalid
	}
	arguments := map[string]any{}
	if len(input) > 0 {
		if err := json.Unmarshal(input, &arguments); err != nil {
			return nil, task.ErrInvalid
		}
	}
	result, err := session.session.CallTool(ctx, &mcp.CallToolParams{Name: mcpName, Arguments: arguments})
	if err != nil {
		return nil, err
	}
	call := CallResult{}
	var texts []string
	for _, content := range result.Content {
		switch value := content.(type) {
		case *mcp.TextContent:
			texts = append(texts, value.Text)
		case *mcp.ImageContent:
			path, err := m.saveImage(runID, value)
			if err != nil {
				return nil, err
			}
			call.Artifacts = append(call.Artifacts, path)
		}
	}
	text := strings.Join(texts, "\n")
	// A large snapshot is written to a file inside the sidecar; read it back so
	// the model actually sees the DOM instead of a dangling link.
	if match := snapshotFile.FindStringSubmatch(text); match != nil {
		if body, readErr := m.readContainerFile(ctx, session.name, match[1]); readErr == nil {
			text = strings.ReplaceAll(text, match[0], "\n```yaml\n"+body+"\n```\n")
		}
	}
	if match := screenshotFile.FindStringSubmatch(text); match != nil {
		if path, saveErr := m.saveContainerImage(ctx, session.name, runID, match[1]); saveErr == nil {
			call.Artifacts = append(call.Artifacts, path)
			text = strings.ReplaceAll(text, match[0], "（已保存到 artifact："+strings.Split(path, "#")[0]+"）")
		}
	}
	if len(text) > 64<<10 {
		text = text[:64<<10] + "\n[truncated]"
	}
	call.Text = text
	encoded, err := json.Marshal(call)
	if err != nil {
		return nil, err
	}
	return encoded, nil
}

func (m *Manager) saveContainerImage(ctx context.Context, container, runID, name string) (string, error) {
	if name == "" || strings.ContainsAny(name, "/\\") || !strings.HasSuffix(name, ".png") {
		return "", errors.New("unexpected screenshot path")
	}
	raw, err := exec.CommandContext(ctx, "docker", "exec", container, "cat", "/tmp/playwright-mcp/"+name).Output()
	if err != nil {
		return "", err
	}
	if len(raw) == 0 || len(raw) > 8<<20 {
		return "", errors.New("screenshot size out of range")
	}
	dir := filepath.Join(m.DataDir, "browser", runID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return path + "#sha256=" + hex.EncodeToString(sum[:]), nil
}

func (m *Manager) readContainerFile(ctx context.Context, container, name string) (string, error) {
	if name == "" || strings.ContainsAny(name, "/\\") || !strings.HasSuffix(name, ".yml") && !strings.HasSuffix(name, ".yaml") {
		return "", errors.New("unexpected snapshot path")
	}
	output, err := exec.CommandContext(ctx, "docker", "exec", container, "cat", "/tmp/playwright-mcp/"+name).CombinedOutput()
	if err != nil {
		return "", err
	}
	return string(output), nil
}

func (m *Manager) saveImage(runID string, image *mcp.ImageContent) (string, error) {
	raw := image.Data
	if len(raw) > 8<<20 {
		return "", errors.New("browser screenshot exceeds 8MiB")
	}
	dir := filepath.Join(m.DataDir, "browser", runID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := identity.NewID() + ".png"
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return path + "#sha256=" + hex.EncodeToString(sum[:]), nil
}

// Reap removes browser sidecars whose run is no longer running. A crashed app
// leaves them behind; Reconcile calls this on every pass.
func (m *Manager) Reap(ctx context.Context) int {
	if !m.Enabled() || m.Pool == nil {
		return 0
	}
	output, err := exec.CommandContext(ctx, "docker", "ps", "-q", "--filter", "label=tianfa.browser_mcp=1").Output()
	if err != nil {
		return 0
	}
	removed := 0
	for _, id := range strings.Fields(string(output)) {
		inspect, err := exec.CommandContext(ctx, "docker", "inspect", "-f", "{{index .Config.Labels \"tianfa.run_id\"}}", id).Output()
		if err != nil {
			continue
		}
		runID := strings.TrimSpace(string(inspect))
		var running bool
		if runID == "" || m.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM agent_runs WHERE id=$1 AND status='running')`, runID).Scan(&running) != nil || running {
			continue
		}
		if exec.CommandContext(ctx, "docker", "rm", "-f", id).Run() == nil {
			removed++
		}
	}
	return removed
}

func (m *Manager) CloseRun(ctx context.Context, runID string) {
	m.mu.Lock()
	session := m.sessions[runID]
	delete(m.sessions, runID)
	m.mu.Unlock()
	if session == nil {
		return
	}
	_ = session.session.Close()
	_ = exec.CommandContext(context.WithoutCancel(ctx), "docker", "rm", "-f", session.name).Run()
	_ = (recordproxy.TokenStore{Pool: m.Pool}).Revoke(context.WithoutCancel(ctx), session.token)
}

func withProxyToken(base, token string) (string, error) {
	trimmed := strings.TrimSpace(base)
	if trimmed == "" || token == "" {
		return "", errors.New("browser MCP 需要 egress 地址与 run token")
	}
	index := strings.Index(trimmed, "://")
	if index < 0 {
		return "", errors.New("egress 地址格式错误")
	}
	return trimmed[:index+3] + "tianfa:" + token + "@" + trimmed[index+3:], nil
}
