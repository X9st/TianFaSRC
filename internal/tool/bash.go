package tool

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/recordproxy"
	"github.com/X9st/TianFaSRC/internal/sandbox"
	"github.com/X9st/TianFaSRC/internal/task"
)

var runProxyTokens sync.Map // runID -> cachedRunToken

type cachedRunToken struct {
	value   string
	expires time.Time
}

const (
	defaultBashTimeout = 120
	maxBashTimeout     = 600
	bashHeadBytes      = 64 << 10
)

type bashInput struct {
	Command        string `json:"command"`
	Cmd            string `json:"cmd,omitempty"`
	Script         string `json:"script,omitempty"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
	Cwd            string `json:"cwd,omitempty"`
	Background     bool   `json:"background,omitempty"`
}

type bashOutput struct {
	ExitCode   int    `json:"exit_code"`
	DurationMS int64  `json:"duration_ms"`
	StdoutHead string `json:"stdout_head"`
	StderrHead string `json:"stderr_head"`
	Truncated  bool   `json:"truncated"`
	ArtifactID string `json:"artifact_id,omitempty"`
	SHA256     string `json:"sha256,omitempty"`
}

func decodeBashInput(raw json.RawMessage) (bashInput, error) {
	var input bashInput
	if err := decodeStrict(raw, &input); err != nil {
		return input, task.ErrInvalid
	}
	// JSON fallback models occasionally drift to cmd/script; accept the two
	// unambiguous aliases but keep argv rejected (it would bypass shell quoting).
	if input.Command == "" {
		input.Command = input.Cmd
	}
	if input.Command == "" {
		input.Command = input.Script
	}
	input.Cmd, input.Script = "", ""
	input.Command = strings.TrimSpace(input.Command)
	if input.Command == "" || len(input.Command) > 32<<10 {
		return input, task.ErrInvalid
	}
	if input.TimeoutSeconds == 0 {
		input.TimeoutSeconds = defaultBashTimeout
	}
	if input.TimeoutSeconds < 1 || input.TimeoutSeconds > maxBashTimeout {
		return input, task.ErrInvalid
	}
	if input.Cwd == "" {
		input.Cwd = "/work"
	}
	cleaned := path.Clean(input.Cwd)
	if !strings.HasPrefix(cleaned, "/work") || strings.Contains(cleaned, "..") {
		return input, task.ErrInvalid
	}
	input.Cwd = cleaned
	return input, nil
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

func (d Dispatcher) runBash(ctx context.Context, call Call, toolCallID string) (Result, error) {
	input, err := decodeBashInput(call.Input)
	if err != nil {
		return Result{}, err
	}
	if input.Background {
		return Result{}, errors.New("bash.run 暂不支持 background；请用前台命令或 bash.run 的 & + nohup 自行管理")
	}
	if strings.TrimSpace(d.Sandbox.EgressURL) == "" {
		return Result{}, errors.New("沙箱出网代理未启用：需要访问目标时改用 http.exchange（登录态用 auth_profile_id）")
	}
	token, err := d.sandboxProxyToken(ctx, call, toolCallID)
	if err != nil {
		return Result{}, err
	}
	proxyURL := d.Sandbox.ProxyURL(token)
	if err := d.Sandbox.Ensure(ctx, call.RunID, proxyURL); err != nil {
		return Result{}, err
	}
	command := input.Command
	if input.Cwd != "/work" {
		command = "cd -- " + shellQuote(input.Cwd) + " && " + command
	}
	out, err := d.Sandbox.Exec(ctx, call.RunID, command, time.Duration(input.TimeoutSeconds)*time.Second)
	if err != nil {
		return Result{}, err
	}
	full := out.Stdout
	if out.Stderr != "" {
		if full != "" && !strings.HasSuffix(full, "\n") {
			full += "\n"
		}
		full += "--- stderr ---\n" + out.Stderr
	}
	artifactID, hash, artifactErr := d.recordCommandArtifact(ctx, call, toolCallID, input, out, full)
	payload, _ := json.Marshal(bashOutput{
		ExitCode:   out.ExitCode,
		DurationMS: out.Duration.Milliseconds(),
		StdoutHead: head(out.Stdout, bashHeadBytes),
		StderrHead: head(out.Stderr, bashHeadBytes),
		Truncated:  out.Truncated,
		ArtifactID: artifactID,
		SHA256:     hash,
	})
	summary := fmt.Sprintf("bash 退出码 %d（%d 字节，%s）", out.ExitCode, len(full), out.Duration.Round(time.Millisecond))
	if artifactErr != nil {
		summary += "；命令输出未登记为证据：" + artifactErr.Error()
	}
	return Result{Summary: summary, Output: payload, ExitCode: out.ExitCode, ContentType: "application/json", Truncated: out.Truncated}, nil
}

func head(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "\n…（已截断，完整输出见 artifact）"
}

func (d Dispatcher) recordCommandArtifact(ctx context.Context, call Call, toolCallID string, input bashInput, out sandbox.Output, full string) (string, string, error) {
	if strings.TrimSpace(full) == "" {
		return "", "", nil
	}
	store := blob.Store{Root: d.DataDir}
	hash, err := store.Put(ctx, []byte(full))
	if err != nil {
		return "", "", err
	}
	id := identity.NewID()
	metadata, _ := json.Marshal(map[string]any{"command": input.Command, "cwd": input.Cwd, "exit_code": out.ExitCode, "duration_ms": out.Duration.Milliseconds()})
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return "", hash, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `INSERT INTO blobs(sha256,size_bytes,evidence_refs) VALUES($1,$2,1) ON CONFLICT(sha256) DO UPDATE SET evidence_refs=blobs.evidence_refs+1,orphaned_at=NULL`, hash, len(full)); err != nil {
		return "", hash, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO evidence_artifacts(id,organization_id,task_id,tool_call_id,kind,media_type,size_bytes,sha256,metadata,captured_at,created_by) VALUES($1,$2,$3,$4,'command_output','text/plain',$5,$6,$7,now(),$8)`,
		id, call.OrganizationID, call.TaskID, toolCallID, len(full), hash, metadata, call.ActorID); err != nil {
		return "", hash, err
	}
	if err = tx.Commit(ctx); err != nil {
		return "", hash, err
	}
	return id, hash, nil
}

// WarmSandbox starts the run container before the first bash.run, so container
// start overlaps the first model round instead of blocking the tool call. The
// proxy token is cached exactly like sandboxProxyToken caches it.
func (d Dispatcher) WarmSandbox(ctx context.Context, orgID, actorID, taskID, intentID, runID string) error {
	if strings.TrimSpace(d.Sandbox.Image) == "" {
		return errors.New("sandbox image is not configured")
	}
	ttl := d.Sandbox.TTL
	if ttl <= 0 || ttl > 30*time.Minute {
		ttl = 30 * time.Minute
	}
	token, err := (recordproxy.TokenStore{Pool: d.Pool}).IssueRun(ctx, orgID, actorID, taskID, runID, intentID, ttl)
	if err != nil {
		return err
	}
	if err := d.Sandbox.Ensure(ctx, runID, d.Sandbox.ProxyURL(token.Value)); err != nil {
		return err
	}
	runProxyTokens.Store(runID, cachedRunToken{value: token.Value, expires: token.ExpiresAt})
	return nil
}

// sandboxProxyToken returns a run-scoped proxy credential and rebinds it to the
// command that is about to run. The plaintext stays in memory; the database
// only stores its hash. Run tokens live at most 30 minutes, matching the plan's
// leak window for a stolen credential.
func (d Dispatcher) sandboxProxyToken(ctx context.Context, call Call, toolCallID string) (string, error) {
	now := time.Now()
	if cached, ok := runProxyTokens.Load(call.RunID); ok {
		item := cached.(cachedRunToken)
		if item.expires.After(now.Add(2 * time.Minute)) {
			if err := (recordproxy.TokenStore{Pool: d.Pool}).RebindToolCall(ctx, call.RunID, toolCallID); err == nil {
				return item.value, nil
			}
		}
	}
	ttl := d.Sandbox.TTL
	if ttl <= 0 || ttl > 30*time.Minute {
		ttl = 30 * time.Minute
	}
	token, err := (recordproxy.TokenStore{Pool: d.Pool}).IssueRun(ctx, call.OrganizationID, call.ActorID, call.TaskID, call.RunID, call.IntentID, ttl)
	if err != nil {
		return "", err
	}
	if err := (recordproxy.TokenStore{Pool: d.Pool}).RebindToolCall(ctx, call.RunID, toolCallID); err != nil {
		return "", err
	}
	runProxyTokens.Store(call.RunID, cachedRunToken{value: token.Value, expires: token.ExpiresAt})
	return token.Value, nil
}
