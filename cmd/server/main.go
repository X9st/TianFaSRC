package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/term"

	"github.com/X9st/TianFaSRC/internal/agent"
	"github.com/X9st/TianFaSRC/internal/api"
	"github.com/X9st/TianFaSRC/internal/auth"
	"github.com/X9st/TianFaSRC/internal/backup"
	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/config"
	"github.com/X9st/TianFaSRC/internal/egress"
	"github.com/X9st/TianFaSRC/internal/finding"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/llm"
	"github.com/X9st/TianFaSRC/internal/oast"
	"github.com/X9st/TianFaSRC/internal/policy"
	"github.com/X9st/TianFaSRC/internal/recordproxy"
	"github.com/X9st/TianFaSRC/internal/sandbox"
	"github.com/X9st/TianFaSRC/internal/secret"
	"github.com/X9st/TianFaSRC/internal/skill"
	"github.com/X9st/TianFaSRC/internal/store/postgres"
	"github.com/X9st/TianFaSRC/internal/system"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/X9st/TianFaSRC/internal/tool"
	"github.com/X9st/TianFaSRC/internal/traffic"
)

var version = "dev"

func main() {
	cfg, err := config.Load()
	if err != nil {
		_, _ = os.Stderr.WriteString("invalid configuration: " + err.Error() + "\n")
		os.Exit(1)
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	slog.SetDefault(logger)

	rootCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	readinessOnly := len(os.Args) > 1 && os.Args[1] == "serve-readiness"
	if len(os.Args) > 1 && os.Args[1] == "verify-data" && cfg.DatabaseURL == "" {
		logger.Error("data verification requires TIANFA_DATABASE_URL")
		os.Exit(1)
	}
	if readinessOnly && (!strings.HasPrefix(cfg.HTTPAddr, "127.0.0.1:") && !strings.HasPrefix(cfg.HTTPAddr, "[::1]:")) {
		logger.Error("serve-readiness requires a loopback HTTP address")
		os.Exit(1)
	}

	var pool *pgxpool.Pool
	var secrets *secret.Store
	var scheduler *agent.Scheduler
	var recordingCA *recordproxy.CA
	var proxyServer *http.Server
	var browserProxyListener net.Listener
	if cfg.DatabaseURL != "" {
		pool, err = pgxpool.New(rootCtx, cfg.DatabaseURL)
		if err != nil {
			logger.Error("create database pool", "error", err)
			os.Exit(1)
		}
		defer pool.Close()
		if len(os.Args) > 1 && os.Args[1] == "verify-data" {
			report, verifyErr := backup.Verify(rootCtx, pool, cfg.DataDir)
			if verifyErr != nil {
				logger.Error("data verification failed", "error", verifyErr)
				os.Exit(1)
			}
			if err := json.NewEncoder(os.Stdout).Encode(report); err != nil {
				logger.Error("write verification report", "error", err)
				os.Exit(1)
			}
			return
		}
		if err := postgres.Migrate(rootCtx, pool); err != nil {
			logger.Error("run database migrations", "error", err)
			os.Exit(1)
		}
		logger.Info("database migrations complete")
		if err := (skill.Store{Pool: pool}).EnsureAllOrganizations(rootCtx); err != nil {
			logger.Warn("seed built-in skills", "error", err)
		}
		var storedSecrets int
		if err := pool.QueryRow(rootCtx, `SELECT count(*) FROM secret_values`).Scan(&storedSecrets); err != nil {
			logger.Error("check secret store", "error", err)
			os.Exit(1)
		}
		if storedSecrets > 0 && !secret.Exists(cfg.DataDir) {
			logger.Error("master key missing for existing encrypted credentials")
			os.Exit(1)
		}
		secured, err := secret.Open(cfg.DataDir)
		if err != nil {
			logger.Error("open secret store", "error", err)
			os.Exit(1)
		}
		secrets = &secured
		if cfg.AllowPrivateTargets {
			logger.Warn("LAB MODE: private and loopback targets are permitted; use only inside an isolated authorized range")
		}
		enforcer := policy.Enforcer{TestOnlyAllowPrivate: cfg.AllowPrivateTargets}
		oastProvider, oastErr := oast.New(oast.Options{Provider: cfg.OASTProvider, WebhookBase: cfg.OASTWebhookBase, WebhookAPIKey: cfg.OASTWebhookAPIKey, DNSLogBase: cfg.OASTDNSLogBase, TTL: cfg.OASTTTL})
		if oastErr != nil {
			logger.Error("configure OAST", "error", oastErr)
			os.Exit(1)
		}
		if oastProvider != nil {
			logger.Info("OAST callback provider enabled", "provider", oastProvider.Name())
		}
		profiles := llm.Store{Pool: pool, Secrets: secured}
		// One throttle shared by the proxy and the in-process HTTP tools: a host
		// that is being paced or paused must be paced on both paths.
		egressThrottle := egress.ThrottleFromEnv(pool)
		dispatcher := &tool.Dispatcher{
			Pool: pool, DataDir: cfg.DataDir, Enforcer: enforcer,
			CommandImage: os.Getenv("TIANFA_TOOL_IMAGE"), BrowserSocket: os.Getenv("TIANFA_BROWSER_SOCKET"),
			OAST: oastProvider, OASTMaxPerRun: cfg.OASTMaxPerRun,
			Enrich:  cfg.AssetEnrich,
			Secrets: &secured, MCPEgressURL: cfg.SandboxEgressURL, MCPNetwork: cfg.SandboxNetwork,
			CACert: filepath.Join(cfg.DataDir, "ca", "ca.crt"),
			Egress: egressThrottle,
			Sandbox: sandbox.Manager{
				Image: cfg.SandboxImage, Network: cfg.SandboxNetwork, DataDir: cfg.DataDir,
				EgressURL: cfg.SandboxEgressURL, CACert: filepath.Join(cfg.DataDir, "ca", "ca.crt"),
				EgressContainer: cfg.SandboxEgressContainer, PerRunNetwork: cfg.SandboxPerRunNetwork,
				TTL: cfg.SandboxTTL, MaxOutput: cfg.BashMaxOutput,
			},
		}
		// Every task needs a wall-clock ceiling; a task without a deadline has no
		// ceiling at all. Token usage is only an alert (see agent.Scheduler).
		task.DefaultTaskTTL = time.Duration(cfg.DefaultTaskHours) * time.Hour
		scheduler = &agent.Scheduler{Engine: agent.Engine{Pool: pool, Profiles: profiles, Router: llm.Router{Store: profiles, InputCost: cfg.InputCostPerMillion, OutputCost: cfg.OutputCostPerMillion}, ToolProtocol: cfg.ToolProtocol, WorkerRefuel: cfg.WorkerRefuel}, Tools: dispatcher, Logger: logger, TokenAlert: cfg.TaskTokenAlert, MaxConcurrentRuns: cfg.MaxConcurrentRuns, NotifyWebhook: cfg.NotifyWebhook, RunSeconds: cfg.WorkerRunSeconds, MaxTurns: cfg.WorkerMaxTurns}
		if len(os.Args) > 1 && os.Args[1] == "reset-admin" {
			if err := resetAdmin(rootCtx, pool); err != nil {
				logger.Error("reset admin password", "error", err)
				os.Exit(1)
			}
			return
		}
		if len(os.Args) > 1 && os.Args[1] == "init-admin" {
			if err := initAdmin(rootCtx, pool); err != nil {
				logger.Error("initialize admin", "error", err)
				os.Exit(1)
			}
			return
		}
		recordingCA, err = recordproxy.OpenCA(cfg.DataDir)
		if err != nil {
			logger.Error("open recording proxy CA", "error", err)
			os.Exit(1)
		}
		proxyServer = &http.Server{Addr: cfg.ProxyAddr, Handler: recordproxy.Proxy{CA: recordingCA, Enforcer: enforcer, Tokens: recordproxy.TokenStore{Pool: pool}, Tasks: task.Store{Pool: pool}, Traffic: traffic.Store{Pool: pool, Blobs: blob.Store{Root: cfg.DataDir}}, Throttle: egressThrottle, IdentityHeaders: func(ctx context.Context, session recordproxy.Session, rawURL string) (map[string]string, error) {
			return (tool.HTTPIdentityStore{Pool: pool, DataDir: cfg.DataDir}).HeadersForSession(ctx, session, rawURL)
		}}, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
		if socketPath := os.Getenv("TIANFA_BROWSER_PROXY_SOCKET"); socketPath != "" && !readinessOnly {
			if err := os.MkdirAll(filepath.Dir(socketPath), 0700); err != nil {
				logger.Error("create browser proxy socket directory", "error", err)
				os.Exit(1)
			}
			if info, statErr := os.Lstat(socketPath); statErr == nil {
				if info.Mode()&os.ModeSocket == 0 {
					logger.Error("browser proxy socket path is not a socket")
					os.Exit(1)
				}
				_ = os.Remove(socketPath)
			} else if !errors.Is(statErr, os.ErrNotExist) {
				logger.Error("inspect browser proxy socket", "error", statErr)
				os.Exit(1)
			}
			browserProxyListener, err = net.Listen("unix", socketPath)
			if err != nil {
				logger.Error("listen browser proxy socket", "error", err)
				os.Exit(1)
			}
			if err := os.Chmod(socketPath, 0600); err != nil {
				logger.Error("protect browser proxy socket", "error", err)
				os.Exit(1)
			}
			defer os.Remove(socketPath)
			defer browserProxyListener.Close()
		}
	} else {
		logger.Warn("database is not configured; readiness will remain unavailable")
	}
	cancelScheduler := func() {}
	if pool != nil && !readinessOnly {
		// Prompt bodies are copied into each organization; without this pass a
		// shipped contract change never reaches existing orgs (the planner kept
		// sending the retired 8-round/300-second budget).
		if report, err := (llm.Store{Pool: pool}).SyncPromptDefaults(rootCtx); err != nil {
			logger.Error("sync prompt defaults", "error", err)
		} else if report.Upgraded > 0 || report.Drifted > 0 {
			logger.Info("prompt defaults synced", "upgraded", report.Upgraded, "drifted", report.Drifted, "orgs", report.OrgsScanned)
		}
		go (task.Retention{Pool: pool, MessageDays: cfg.MessageRetentionDays, AttemptDays: cfg.AttemptRetentionDays}).RunLoop(rootCtx, 6*time.Hour, logger)
		// An interrupted retest cannot resume: its in-flight request is gone.
		// Mark it failed at boot so it never looks like it is still running.
		if recovered, err := (finding.Store{Pool: pool}).RecoverStaleRetests(rootCtx, 10*time.Minute); err != nil {
			logger.Error("recover interrupted retests", "error", err)
		} else if recovered > 0 {
			logger.Info("recovered interrupted retests", "count", recovered)
		}
		schedulerCtx, stopScheduler := context.WithCancel(context.Background())
		cancelScheduler = stopScheduler
		defer stopScheduler()
		if scheduler != nil {
			// Anything still "running" from before this boot belongs to a dead
			// process; a valid lease would otherwise hide it until the TTL.
			bootedAt := time.Now()
			if recovered, err := scheduler.RecoverBootRuns(context.Background(), bootedAt); err != nil {
				logger.Warn("recover boot runs failed", "error", err)
			} else if recovered > 0 {
				logger.Info("recovered interrupted runs", "count", recovered)
			}
			go scheduler.Run(schedulerCtx)
			// Reconcile is what turns an expired lease, a passed deadline or an
			// exhausted task budget into a state change. Without this loop those
			// rows stay "running" forever: tests call Reconcile directly, but
			// production had no caller.
			go func() {
				ticker := time.NewTicker(5 * time.Second)
				defer ticker.Stop()
				for {
					select {
					case <-rootCtx.Done():
						return
					case <-ticker.C:
						ctx, cancel := context.WithTimeout(rootCtx, 30*time.Second)
						count, err := scheduler.Reconcile(ctx)
						cancel()
						if err != nil && rootCtx.Err() == nil {
							logger.Error("reconcile expired work", "error", err)
						} else if count > 0 {
							logger.Info("reconciled expired work", "count", count)
						}
					}
				}
			}()
		}
		go func() {
			ticker := time.NewTicker(time.Hour)
			defer ticker.Stop()
			for {
				select {
				case <-rootCtx.Done():
					return
				case <-ticker.C:
					ctx, cancel := context.WithTimeout(rootCtx, 5*time.Minute)
					browserRemoved, browserErr := (finding.Store{Pool: pool}).CollectBrowserObservations(ctx, time.Now().Add(-30*24*time.Hour))
					removed, err := (traffic.Store{Pool: pool, Blobs: blob.Store{Root: cfg.DataDir}}).Collect(ctx, time.Now().Add(-24*time.Hour))
					cancel()
					if browserErr != nil && rootCtx.Err() == nil {
						logger.Error("collect expired browser observations", "error", browserErr)
					} else if browserRemoved > 0 {
						logger.Info("collected expired browser observations", "count", browserRemoved)
					}
					if err != nil && rootCtx.Err() == nil {
						logger.Error("collect unreferenced traffic blobs", "error", err)
					} else if removed > 0 {
						logger.Info("collected unreferenced traffic blobs", "count", removed)
					}
				}
			}
		}()
		go func() {
			ticker := time.NewTicker(time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-rootCtx.Done():
					return
				case <-ticker.C:
					ctx, cancel := context.WithTimeout(rootCtx, 5*time.Second)
					_, err := (task.Store{Pool: pool}).ProjectActivities(ctx, 100)
					cancel()
					if err != nil && rootCtx.Err() == nil {
						logger.Error("project activities", "error", err)
					}
				}
			}
		}()
	}

	handler := api.NewHandler(api.Options{
		Logger:        logger,
		Version:       version,
		Readiness:     system.Readiness{Database: readinessDatabase(pool), DataDir: cfg.DataDir},
		Pool:          pool,
		Secrets:       secrets,
		Scheduler:     scheduler,
		BrowserSocket: os.Getenv("TIANFA_BROWSER_SOCKET"),
		InputCost:     cfg.InputCostPerMillion,
		OutputCost:    cfg.OutputCostPerMillion,
		MetricsToken:  cfg.MetricsToken,
		CACertificate: func() []byte {
			if recordingCA != nil {
				return recordingCA.Certificate
			}
			return nil
		}(),
	})
	if readinessOnly {
		limited := http.NewServeMux()
		limited.Handle("GET "+api.LivePath, handler)
		limited.Handle("GET "+api.ReadyPath, handler)
		handler = limited
	}
	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 3)
	go func() {
		logger.Info("server listening", "http_addr", cfg.HTTPAddr, "proxy_addr", cfg.ProxyAddr, "readiness_only", readinessOnly, "version", version)
		errCh <- server.ListenAndServe()
	}()
	if proxyServer != nil && !readinessOnly {
		go func() { errCh <- proxyServer.ListenAndServe() }()
		if browserProxyListener != nil {
			go func() { errCh <- proxyServer.Serve(browserProxyListener) }()
		}
	}

	select {
	case <-rootCtx.Done():
		logger.Info("shutdown requested", "reason", rootCtx.Err())
		shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownPeriod)
		defer cancel()
		// Stop claiming, let in-flight workers finish, and put whatever is left
		// back to open without burning an attempt: a deploy is not a failed
		// exploration.
		if scheduler != nil {
			agent.BeginDrain()
			drainCtx, drainCancel := context.WithTimeout(context.Background(), 20*time.Second)
			if interrupted, err := scheduler.Drain(drainCtx, 15*time.Second); err != nil {
				logger.Warn("worker drain failed", "error", err)
			} else if interrupted > 0 {
				logger.Info("workers interrupted by shutdown", "count", interrupted)
			}
			drainCancel()
			cancelScheduler()
		}
		if err := server.Shutdown(shutdownCtx); err != nil {
			logger.Error("graceful shutdown failed", "error", err)
			os.Exit(1)
		}
		if proxyServer != nil {
			if err := proxyServer.Shutdown(shutdownCtx); err != nil {
				logger.Error("proxy shutdown failed", "error", err)
			}
		}
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			logger.Error("server stopped", "error", err)
			os.Exit(1)
		}
	}
	logger.Info("server stopped")
}

func readinessDatabase(pool *pgxpool.Pool) system.Database {
	if pool == nil {
		return nil
	}
	return pool
}

// resetAdmin rotates an existing admin password and revokes every session for
// that user. The handoff often starts with an unknown password but intact data;
// deleting the database to regain access is not an acceptable answer.
func resetAdmin(ctx context.Context, pool *pgxpool.Pool) error {
	email := strings.TrimSpace(os.Getenv("TIANFA_ADMIN_EMAIL"))
	password := os.Getenv("TIANFA_ADMIN_PASSWORD")
	if email == "" || password == "" {
		return errors.New("reset-admin requires TIANFA_ADMIN_EMAIL and TIANFA_ADMIN_PASSWORD")
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var userID string
	if err := tx.QueryRow(ctx, `SELECT id FROM users WHERE email=$1 AND role='admin' AND status='active' FOR UPDATE`, email).Scan(&userID); err != nil {
		return fmt.Errorf("admin %s not found: %w", email, err)
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET password_hash=$2,updated_at=now() WHERE id=$1`, userID, hash); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE sessions SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL`, userID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO audit_log(id,organization_id,action,resource_type,resource_id) SELECT $1,organization_id,'admin.password_reset','user',$2 FROM users WHERE id=$2`, identity.NewID(), userID); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, "Reset admin password:", email)
	return nil
}

func initAdmin(ctx context.Context, pool *pgxpool.Pool) error {
	email := strings.TrimSpace(os.Getenv("TIANFA_ADMIN_EMAIL"))
	password := os.Getenv("TIANFA_ADMIN_PASSWORD")
	if email == "" || password == "" {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			return errors.New("init-admin requires an interactive terminal, or TIANFA_ADMIN_EMAIL and TIANFA_ADMIN_PASSWORD")
		}
		reader := bufio.NewReader(os.Stdin)
		fmt.Fprint(os.Stderr, "Admin email: ")
		value, err := reader.ReadString('\n')
		if err != nil {
			return err
		}
		email = strings.TrimSpace(value)
		fmt.Fprint(os.Stderr, "Admin password: ")
		entered, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return err
		}
		password = string(entered)
	}
	user, err := (auth.Store{Pool: pool}).InitAdmin(ctx, email, password)
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, "Initialized admin:", user.Email)
	return nil
}
