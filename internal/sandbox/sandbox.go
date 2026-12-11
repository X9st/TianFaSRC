package sandbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/X9st/TianFaSRC/internal/metrics"
)

var proxyTokens sync.Map // runID -> proxy URL currently baked into the container

// Manager owns one disposable container per Worker run. The container is the
// Worker's shell: it can install nothing, but it has the authorized toolchain
// and exactly one route out (the egress proxy).
type Manager struct {
	DockerBin string
	Image     string
	Network   string
	DataDir   string
	EgressURL string
	CACert    string
	// EgressContainer + PerRunNetwork switch every Run to its own internal
	// network with the proxy as the only peer, so sandboxes cannot see each
	// other on the shared egress network.
	EgressContainer string
	PerRunNetwork   bool
	TTL             time.Duration
	// MaxOutput caps captured stdout/stderr per command. Zero uses 64 MiB.
	MaxOutput int
}

type Output struct {
	Stdout    string
	Stderr    string
	ExitCode  int
	Truncated bool
	Duration  time.Duration
}

func (m Manager) enabled() bool {
	return strings.TrimSpace(m.Image) != ""
}

func (m Manager) docker() string {
	if strings.TrimSpace(m.DockerBin) != "" {
		return m.DockerBin
	}
	return "docker"
}

func (m Manager) name(runID string) string { return "tianfa-run-" + runID }

// ProxyURL injects a run-scoped proxy credential into the configured egress
// address.
func (m Manager) ProxyURL(token string) string {
	base := strings.TrimSpace(m.EgressURL)
	if base == "" {
		return ""
	}
	parsed, err := url.Parse(base)
	if err != nil {
		return base
	}
	parsed.User = url.UserPassword("tianfa", token)
	return parsed.String()
}

// Ensure starts the run container if it is not already running with the same
// proxy credential. A stale credential forces a recreate; the run's workdir is
// preserved on the host.
func (m Manager) Ensure(ctx context.Context, runID, proxyURL string) (err error) {
	start := time.Now()
	defer func() {
		status := "ok"
		if err != nil {
			status = "error"
			metrics.Default.Inc("sandbox_ensure_failures_total", nil)
		}
		metrics.Default.Inc("sandbox_ensure_total", map[string]string{"status": status})
		metrics.Default.ObserveSeconds("sandbox_ensure_seconds", time.Since(start).Seconds(), nil)
	}()
	if !m.enabled() {
		return errors.New("sandbox image is not configured")
	}
	if strings.TrimSpace(runID) == "" {
		return errors.New("run id is required")
	}
	if m.running(ctx, runID) {
		if current, ok := proxyTokens.Load(runID); ok && current == proxyURL {
			return nil
		}
		_ = m.Stop(ctx, runID)
	}
	network, proxyURL, err := m.runNetwork(ctx, runID, proxyURL)
	if err != nil {
		return err
	}
	args := m.runArgs(runID, "", proxyURL, network)
	command := exec.CommandContext(ctx, m.docker(), args...)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("start sandbox: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if ca := strings.TrimSpace(m.CACert); ca != "" {
		// docker cp refuses to write into a read-only rootfs even when the
		// destination is a tmpfs. Write through exec instead.
		file, err := os.Open(ca)
		if err != nil {
			_ = m.Stop(ctx, runID)
			return fmt.Errorf("open sandbox CA: %w", err)
		}
		defer file.Close()
		copy := exec.CommandContext(ctx, m.docker(), "exec", "-i", m.name(runID), "sh", "-c", "cat > /etc/tianfa/ca.crt")
		copy.Stdin = file
		var copyErr bytes.Buffer
		copy.Stderr = &copyErr
		if err := copy.Run(); err != nil {
			_ = m.Stop(ctx, runID)
			return fmt.Errorf("copy sandbox CA: %w: %s", err, strings.TrimSpace(copyErr.String()))
		}
	}
	proxyTokens.Store(runID, proxyURL)
	return nil
}

func (m Manager) running(ctx context.Context, runID string) bool {
	command := exec.CommandContext(ctx, m.docker(), "inspect", "-f", "{{.State.Running}}", m.name(runID))
	var out bytes.Buffer
	command.Stdout = &out
	command.Stderr = nil
	if err := command.Run(); err != nil {
		return false
	}
	return strings.TrimSpace(out.String()) == "true"
}

func (m Manager) runArgs(runID, workDir, proxy, network string) []string {
	name := m.name(runID)
	proxy = strings.TrimSpace(proxy)
	ca := strings.TrimSpace(m.CACert)
	args := []string{
		"run", "-d", "--rm",
		"--name", name,
		"--label", "tianfa.run_id=" + runID,
		"--network", network,
		"--dns", "127.0.0.1",
		"--read-only",
		"--cap-drop", "ALL",
		"--security-opt", "no-new-privileges",
		"--pids-limit", "512",
		"--cpus", "2",
		"--memory", "2g",
		"--tmpfs", "/tmp:rw,exec,nosuid,size=512m",
		"--tmpfs", "/work:rw,exec,nosuid,size=1g,mode=1777",
		"--workdir", "/work",
	}
	if runtime.GOOS != "windows" {
		args = append(args, "--user", strconv.Itoa(os.Getuid())+":"+strconv.Itoa(os.Getgid()))
	}
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		if proxy != "" {
			args = append(args, "-e", key+"="+proxy)
		}
	}
	args = append(args, "-e", "NO_PROXY=127.0.0.1,localhost")
	if ca != "" {
		// The app runs in a container, so a host-bind of its CA path would
		// resolve on the host and mount an empty directory. Use a tmpfs and
		// docker cp instead; this also keeps the read-only root intact.
		args = append(args,
			"--tmpfs", "/etc/tianfa:rw,noexec,nosuid,size=1m,mode=1777",
			"-e", "SSL_CERT_FILE=/etc/tianfa/ca.crt",
			"-e", "CURL_CA_BUNDLE=/etc/tianfa/ca.crt",
			"-e", "REQUESTS_CA_BUNDLE=/etc/tianfa/ca.crt",
			"-e", "GIT_SSL_CAINFO=/etc/tianfa/ca.crt",
			"-e", "NODE_EXTRA_CA_CERTS=/etc/tianfa/ca.crt",
		)
	}
	args = append(args, m.Image, "sleep", "infinity")
	return args
}

func (m Manager) perRunNetwork() bool {
	return m.PerRunNetwork && strings.TrimSpace(m.EgressContainer) != ""
}

func (m Manager) runNetworkName(runID string) string { return "tianfa-run-" + runID }

// runNetwork picks the sandbox network. In per-run mode it creates an internal
// network holding only this sandbox and the egress container, then rewrites the
// proxy URL to the address the proxy has inside that network.
func (m Manager) runNetwork(ctx context.Context, runID, proxyURL string) (string, string, error) {
	if !m.perRunNetwork() {
		return m.network(), proxyURL, nil
	}
	name := m.runNetworkName(runID)
	if out, err := exec.CommandContext(ctx, m.docker(), "network", "create", "--internal", "--label", "tianfa.run_id="+runID, name).CombinedOutput(); err != nil {
		if !strings.Contains(strings.ToLower(string(out)), "already exists") {
			return "", "", fmt.Errorf("create run network: %w: %s", err, strings.TrimSpace(string(out)))
		}
	}
	if out, err := exec.CommandContext(ctx, m.docker(), "network", "connect", name, m.EgressContainer).CombinedOutput(); err != nil {
		if !strings.Contains(strings.ToLower(string(out)), "already exists") {
			return "", "", fmt.Errorf("attach egress to run network: %w: %s", err, strings.TrimSpace(string(out)))
		}
	}
	ip, err := m.peerIP(ctx, name, m.EgressContainer)
	if err != nil {
		return "", "", err
	}
	parsed, err := url.Parse(proxyURL)
	if err != nil {
		return "", "", err
	}
	port := "8081"
	if base, err := url.Parse(strings.TrimSpace(m.EgressURL)); err == nil && base.Port() != "" {
		port = base.Port()
	}
	parsed.Host = net.JoinHostPort(ip, port)
	return name, parsed.String(), nil
}

// peerIP reads the address a container has inside one network.
func (m Manager) peerIP(ctx context.Context, network, container string) (string, error) {
	out, err := exec.CommandContext(ctx, m.docker(), "network", "inspect", "-f", `{{json .Containers}}`, network).Output()
	if err != nil {
		return "", fmt.Errorf("inspect run network: %w", err)
	}
	var peers map[string]struct {
		Name        string `json:"Name"`
		IPv4Address string `json:"IPv4Address"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(out), &peers); err != nil {
		return "", fmt.Errorf("parse run network: %w", err)
	}
	for _, peer := range peers {
		if strings.Contains(peer.Name, container) || strings.Contains(container, peer.Name) {
			ip := strings.Split(peer.IPv4Address, "/")[0]
			if net.ParseIP(ip) != nil {
				return ip, nil
			}
		}
	}
	return "", errors.New("egress container has no address in the run network")
}

func (m Manager) removeRunNetwork(ctx context.Context, runID string) {
	name := m.runNetworkName(runID)
	_, _ = exec.CommandContext(ctx, m.docker(), "network", "disconnect", "-f", name, m.EgressContainer).CombinedOutput()
	_, _ = exec.CommandContext(ctx, m.docker(), "network", "rm", name).CombinedOutput()
}

func (m Manager) network() string {
	if strings.TrimSpace(m.Network) != "" {
		return m.Network
	}
	return "tianfa-egress"
}

func (m Manager) maxOutput() int {
	if m.MaxOutput > 0 {
		return m.MaxOutput
	}
	return 64 << 20
}

// Exec runs one shell command in the run container.
func (m Manager) Exec(ctx context.Context, runID, command string, timeout time.Duration) (Output, error) {
	if !m.enabled() {
		return Output{}, errors.New("sandbox image is not configured")
	}
	if strings.TrimSpace(command) == "" {
		return Output{}, errors.New("command is required")
	}
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	commandCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	started := time.Now()
	cmd := exec.CommandContext(commandCtx, m.docker(), "exec", "-i", m.name(runID), "sh", "-lc", command)
	var stdout, stderr limitedBuffer
	stdout.limit, stderr.limit = m.maxOutput(), m.maxOutput()
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	out := Output{Stdout: stdout.String(), Stderr: stderr.String(), Duration: time.Since(started), Truncated: stdout.Truncated() || stderr.Truncated()}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			out.ExitCode = exit.ExitCode()
			return out, nil
		}
		return out, err
	}
	return out, nil
}

// Stop removes the run container; a missing container is not an error.

// Reap stops containers whose run is no longer active. Every terminal path
// tries to stop its own sandbox, but some only update the database (operator
// stop, task pause, process restart); this sweep is the backstop that keeps a
// stopped run from holding a container until its TTL.
func (m Manager) Reap(ctx context.Context, active map[string]bool) (int, error) {
	if !m.enabled() {
		return 0, nil
	}
	output, err := exec.CommandContext(ctx, m.docker(), "ps", "-a", "--filter", "label=tianfa.run_id", "--format", `{{.Label "tianfa.run_id"}}`).Output()
	if err != nil {
		return 0, err
	}
	stopped := 0
	for _, runID := range runIDsFromLabels(string(output)) {
		if active[runID] {
			continue
		}
		if err := m.Stop(ctx, runID); err == nil {
			stopped++
		}
	}
	// Per-run networks outlive a crashed app just like containers do: the
	// container rm never reaches Stop, so sweep labelled networks with no
	// members as well.
	if m.perRunNetwork() {
		networks, err := exec.CommandContext(ctx, m.docker(), "network", "ls", "--filter", "label=tianfa.run_id", "--format", `{{.Label "tianfa.run_id"}}`).Output()
		if err != nil {
			return stopped, nil
		}
		for _, runID := range runIDsFromLabels(string(networks)) {
			if !active[runID] {
				m.removeRunNetwork(ctx, runID)
			}
		}
	}
	return stopped, nil
}

// runIDsFromLabels turns `docker ps --format "{{.Label ...}}"` output into a
// deduplicated list; blank lines and repeats are ignored.
func runIDsFromLabels(output string) []string {
	seen := map[string]bool{}
	ids := []string{}
	for _, line := range strings.Split(output, "\n") {
		runID := strings.TrimSpace(line)
		if runID == "" || seen[runID] {
			continue
		}
		seen[runID] = true
		ids = append(ids, runID)
	}
	return ids
}

func (m Manager) Stop(ctx context.Context, runID string) error {
	if !m.enabled() || strings.TrimSpace(runID) == "" {
		return nil
	}
	defer proxyTokens.Delete(runID)
	if m.perRunNetwork() {
		defer m.removeRunNetwork(context.Background(), runID)
	}
	command := exec.CommandContext(ctx, m.docker(), "rm", "-f", m.name(runID))
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		text := strings.ToLower(stderr.String())
		if strings.Contains(text, "no such container") || strings.Contains(text, "not found") {
			return nil
		}
		return fmt.Errorf("stop sandbox: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// Cleanup is a no-op for tmpfs-backed work directories: removing the container
// discards everything under /work. It remains for callers that tear a run down.
func (m Manager) Cleanup(runID string) error {
	return nil
}

type limitedBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	truncated bool
	limit     int
}

func (b *limitedBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	limit := b.limit
	if limit == 0 {
		limit = 64 << 10
	}
	remaining := limit - b.buf.Len()
	if remaining < len(data) {
		b.truncated = true
		if remaining < 0 {
			remaining = 0
		}
	}
	_, _ = b.buf.Write(data[:min(len(data), remaining)])
	return len(data), nil
}

func (b *limitedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *limitedBuffer) Truncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}
