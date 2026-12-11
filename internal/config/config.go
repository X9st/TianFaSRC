package config

import (
	"fmt"
	"log/slog"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	defaultHTTPAddr  = ":8080"
	defaultProxyAddr = "127.0.0.1:8081"
	defaultDataDir   = "./data"
)

type Config struct {
	HTTPAddr       string
	ProxyAddr      string
	DatabaseURL    string
	DataDir        string
	LogLevel       slog.Level
	ShutdownPeriod time.Duration
	// AllowPrivateTargets is an explicit lab switch. It disables the
	// private/loopback protection so an authorized range inside the Compose
	// network can be reached. Never enable it for a deployment that can reach
	// untrusted networks.
	AllowPrivateTargets bool
	// Cost rates are estimates in minor currency units (cents) per one million
	// tokens. Zero keeps cost accounting disabled.
	InputCostPerMillion  float64
	OutputCostPerMillion float64
	// TaskTokenAlert is a warning line, not a cap: crossing it emits one
	// task.token_alert event and nothing else. Token spend varies by an order of
	// magnitude with model, page size and retries, so it cannot be a ceiling.
	// Zero disables the alert. The real ceilings are DefaultTaskHours (time) and
	// tasks.max_intents (direction count).
	TaskTokenAlert int64
	// DefaultTaskHours bounds a task created without an explicit deadline. Every
	// task gets a wall-clock ceiling; zero falls back to 24 hours.
	DefaultTaskHours int
	// NotifyWebhook receives finding status pushes. Empty disables delivery; rows
	// stay in the outbox so a later configuration can drain them.
	NotifyWebhook string
	// MaxConcurrentRuns caps planner and worker runs across all tasks. Queueing
	// at the source keeps a burst of tasks from tripping the model rate limiter.
	MaxConcurrentRuns int
	// OAST is the public out-of-band callback channel used by SSRF checks.
	// "none" keeps it disabled; "webhook" uses webhook.site-compatible APIs;
	// "dnslog" uses dnslog.cn.
	OASTProvider      string
	OASTWebhookBase   string
	OASTWebhookAPIKey string
	OASTDNSLogBase    string
	OASTTTL           time.Duration
	OASTMaxPerRun     int
	// ToolProtocol selects how Workers talk to tools: "auto" (native function
	// calling with JSON fallback), "native", or "json".
	ToolProtocol string
	// Sandbox is the disposable shell container each Worker run gets. Empty
	// image disables bash.run.
	SandboxImage     string
	SandboxNetwork   string
	SandboxEgressURL string
	// SandboxEgressContainer is connected to each per-run network so a sandbox
	// has exactly one peer (the proxy) and cannot see other runs.
	SandboxEgressContainer string
	// SandboxPerRunNetwork switches sandboxes from one shared network to one
	// internal network per Run.
	SandboxPerRunNetwork bool
	SandboxTTL           time.Duration
	// WorkerRunSeconds / WorkerMaxTurns mirror ARTEX run_seconds / max_turns:
	// a fixed server budget per direction instead of the Planner's estimate.
	WorkerRunSeconds int
	WorkerMaxTurns   int
	// Transcript retention: 0 disables pruning. Facts, findings and evidence are
	// never touched by this.
	MetricsToken         string
	MessageRetentionDays int
	AttemptRetentionDays int
	BashMaxOutput        int
	// BrowserMCPImage runs one Playwright MCP sidecar per Worker run. Empty
	// disables the browser.* tool surface and keeps browser.run only.
	BrowserMCPImage   string
	BrowserMCPNetwork string
	// AssetEnrich enables best-effort DNS/HTTP/TLS enrichment after
	// asset.upsert. Failures never block the creating tool call.
	AssetEnrich bool
	// WorkerRefuel grants up to two 50% budget extensions when a run produces
	// new traffic, endpoints or findings.
	WorkerRefuel bool
}

func Load() (Config, error) {
	level, err := parseLogLevel(value("TIANFA_LOG_LEVEL", "info"))
	if err != nil {
		return Config{}, err
	}
	allowPrivate, err := parseBool("TIANFA_LAB_ALLOW_PRIVATE")
	if err != nil {
		return Config{}, err
	}
	inputCost, err := parseCost("TIANFA_COST_INPUT_MINOR_PER_MILLION")
	if err != nil {
		return Config{}, err
	}
	outputCost, err := parseCost("TIANFA_COST_OUTPUT_MINOR_PER_MILLION")
	if err != nil {
		return Config{}, err
	}
	oastProvider := strings.ToLower(value("TIANFA_OAST_PROVIDER", "none"))
	switch oastProvider {
	case "none", "webhook", "dnslog":
	default:
		return Config{}, fmt.Errorf("TIANFA_OAST_PROVIDER: must be none, webhook or dnslog")
	}
	oastTTL, err := parseInt("TIANFA_OAST_TTL_SECONDS", 3600, 60, 86400)
	if err != nil {
		return Config{}, err
	}
	oastMax, err := parseInt("TIANFA_OAST_MAX_PER_RUN", 5, 1, 20)
	if err != nil {
		return Config{}, err
	}
	// TIANFA_TASK_MAX_TOKENS used to pretend to cap a task but never blocked
	// anything (it only wrote a prompt hint), so it is now read as the alert
	// line and the old name is kept working to avoid a silent behaviour change.
	taskTokenAlert, err := parseInt("TIANFA_TASK_TOKEN_ALERT", 0, 0, 100000000)
	if err != nil {
		return Config{}, err
	}
	if legacy := strings.TrimSpace(os.Getenv("TIANFA_TASK_MAX_TOKENS")); legacy != "" && taskTokenAlert == 0 {
		parsed, parseErr := strconv.ParseInt(legacy, 10, 64)
		if parseErr != nil {
			return Config{}, fmt.Errorf("TIANFA_TASK_MAX_TOKENS: %w", parseErr)
		}
		if parsed < 0 || parsed > 100000000 {
			return Config{}, fmt.Errorf("TIANFA_TASK_MAX_TOKENS: out of range")
		}
		taskTokenAlert = int(parsed)
		slog.Warn("TIANFA_TASK_MAX_TOKENS is deprecated and now only raises an alert; use TIANFA_TASK_TOKEN_ALERT, and bound the task with TIANFA_DEFAULT_TASK_HOURS and max_intents")
	}
	defaultTaskHours, err := parseInt("TIANFA_DEFAULT_TASK_HOURS", 24, 1, 720)
	if err != nil {
		return Config{}, err
	}
	maxConcurrentRuns, err := parseInt("TIANFA_MAX_CONCURRENT_RUNS", 2, 1, 64)
	if err != nil {
		return Config{}, err
	}
	toolProtocol := strings.ToLower(value("TIANFA_TOOL_PROTOCOL", "auto"))
	switch toolProtocol {
	case "auto", "native", "json":
	default:
		return Config{}, fmt.Errorf("TIANFA_TOOL_PROTOCOL: must be auto, native or json")
	}
	sandboxTTL, err := parseInt("TIANFA_SANDBOX_TTL", 3600, 60, 86400)
	if err != nil {
		return Config{}, err
	}
	bashMaxOutput, err := parseInt("TIANFA_BASH_MAX_OUTPUT", 64<<20, 1<<20, 1<<30)
	if err != nil {
		return Config{}, err
	}
	assetEnrich := true
	if raw := strings.TrimSpace(os.Getenv("TIANFA_ASSET_ENRICH")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("TIANFA_ASSET_ENRICH: %w", err)
		}
		assetEnrich = parsed
	}
	workerRefuel := true
	if raw := strings.TrimSpace(os.Getenv("TIANFA_WORKER_REFUEL")); raw != "" {
		parsed, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("TIANFA_WORKER_REFUEL: %w", err)
		}
		workerRefuel = parsed
	}

	return Config{
		HTTPAddr:               value("TIANFA_HTTP_ADDR", defaultHTTPAddr),
		ProxyAddr:              value("TIANFA_PROXY_ADDR", defaultProxyAddr),
		DatabaseURL:            strings.TrimSpace(os.Getenv("TIANFA_DATABASE_URL")),
		DataDir:                value("TIANFA_DATA_DIR", defaultDataDir),
		LogLevel:               level,
		ShutdownPeriod:         15 * time.Second,
		AllowPrivateTargets:    allowPrivate,
		InputCostPerMillion:    inputCost,
		OutputCostPerMillion:   outputCost,
		TaskTokenAlert:         int64(taskTokenAlert),
		DefaultTaskHours:       defaultTaskHours,
		MaxConcurrentRuns:      maxConcurrentRuns,
		NotifyWebhook:          value("TIANFA_NOTIFY_WEBHOOK", ""),
		OASTProvider:           oastProvider,
		OASTWebhookBase:        value("TIANFA_OAST_WEBHOOK_BASE", "https://webhook.site"),
		OASTWebhookAPIKey:      strings.TrimSpace(os.Getenv("TIANFA_OAST_WEBHOOK_API_KEY")),
		OASTDNSLogBase:         value("TIANFA_OAST_DNSLOG_BASE", "https://dnslog.cn"),
		OASTTTL:                time.Duration(oastTTL) * time.Second,
		OASTMaxPerRun:          oastMax,
		ToolProtocol:           toolProtocol,
		SandboxImage:           value("TIANFA_SANDBOX_IMAGE", ""),
		SandboxNetwork:         value("TIANFA_SANDBOX_NETWORK", "tianfa-egress"),
		SandboxEgressURL:       value("TIANFA_SANDBOX_EGRESS_URL", ""),
		SandboxEgressContainer: value("TIANFA_EGRESS_CONTAINER", ""),
		SandboxPerRunNetwork:   value("TIANFA_SANDBOX_RUN_NETWORK", "") == "1",
		SandboxTTL:             time.Duration(sandboxTTL) * time.Second,
		BashMaxOutput:          bashMaxOutput,
		BrowserMCPImage:        value("TIANFA_BROWSER_MCP_IMAGE", ""),
		BrowserMCPNetwork:      value("TIANFA_BROWSER_MCP_NETWORK", "tianfa-egress"),
		AssetEnrich:            assetEnrich,
		WorkerRefuel:           workerRefuel,
	}, nil
}

func value(key, fallback string) string {
	if got := strings.TrimSpace(os.Getenv(key)); got != "" {
		return got
	}
	return fallback
}

func parseLogLevel(raw string) (slog.Level, error) {
	var level slog.Level
	if err := level.UnmarshalText([]byte(raw)); err != nil {
		return 0, fmt.Errorf("TIANFA_LOG_LEVEL: %w", err)
	}
	return level, nil
}

func parseBool(key string) (bool, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return false, nil
	}
	parsed, err := strconv.ParseBool(raw)
	if err != nil {
		return false, fmt.Errorf("%s: %w", key, err)
	}
	return parsed, nil
}

func parseCost(key string) (float64, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return 0, nil
	}
	parsed, err := strconv.ParseFloat(raw, 64)
	if err != nil || parsed < 0 || math.IsNaN(parsed) || math.IsInf(parsed, 0) {
		return 0, fmt.Errorf("%s: must be a non-negative number", key)
	}
	return parsed, nil
}

func parseInt(key string, fallback, minimum, maximum int) (int, error) {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(raw)
	if err != nil || parsed < minimum || parsed > maximum {
		return 0, fmt.Errorf("%s: must be an integer between %d and %d", key, minimum, maximum)
	}
	return parsed, nil
}
