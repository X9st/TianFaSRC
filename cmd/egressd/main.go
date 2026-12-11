// Command egressd is the single egress choke point for Worker sandboxes.
//
// It runs the recording/authorizing proxy on a private network that only
// sandboxes join. The sandbox has no other route, so a tool that ignores
// HTTP_PROXY fails closed instead of silently bypassing scope recording.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/egress"
	"github.com/X9st/TianFaSRC/internal/policy"
	"github.com/X9st/TianFaSRC/internal/recordproxy"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/X9st/TianFaSRC/internal/tool"
	"github.com/X9st/TianFaSRC/internal/traffic"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	dsn := strings.TrimSpace(os.Getenv("TIANFA_DATABASE_URL"))
	if dsn == "" {
		logger.Error("TIANFA_DATABASE_URL is required")
		os.Exit(1)
	}
	dataDir := env("TIANFA_DATA_DIR", "./data")
	addr := env("TIANFA_EGRESS_ADDR", ":8081")
	socketPath := strings.TrimSpace(os.Getenv("TIANFA_EGRESS_SOCKET"))

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		logger.Error("open database", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	ca, err := recordproxy.OpenCA(dataDir)
	if err != nil {
		logger.Error("open recording CA", "error", err)
		os.Exit(1)
	}
	enforcer := policy.Enforcer{TestOnlyAllowPrivate: os.Getenv("TIANFA_LAB_ALLOW_PRIVATE") != ""}
	handler := recordproxy.Proxy{
		CA:       ca,
		Tokens:   recordproxy.TokenStore{Pool: pool},
		Tasks:    task.Store{Pool: pool},
		Traffic:  traffic.Store{Pool: pool, Blobs: blob.Store{Root: dataDir}},
		Enforcer: enforcer,
		Throttle: egress.ThrottleFromEnv(pool),
		IdentityHeaders: func(ctx context.Context, session recordproxy.Session, rawURL string) (map[string]string, error) {
			return (tool.HTTPIdentityStore{Pool: pool, DataDir: dataDir}).HeadersForSession(ctx, session, rawURL)
		},
	}
	server := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}

	errs := make(chan error, 2)
	go func() {
		logger.Info("egress proxy listening", "addr", addr)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errs <- err
		}
	}()
	if socketPath != "" {
		if err := os.MkdirAll(filepath.Dir(socketPath), 0700); err != nil {
			logger.Error("create socket dir", "error", err)
			os.Exit(1)
		}
		_ = os.Remove(socketPath)
		listener, err := net.Listen("unix", socketPath)
		if err != nil {
			logger.Error("listen unix socket", "error", err)
			os.Exit(1)
		}
		_ = os.Chmod(socketPath, 0600)
		socketServer := &http.Server{Handler: handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: 60 * time.Second}
		go func() {
			logger.Info("egress proxy listening", "socket", socketPath)
			if err := socketServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
				errs <- err
			}
		}()
		defer socketServer.Close()
	}

	select {
	case <-ctx.Done():
	case err := <-errs:
		logger.Error("egress proxy failed", "error", err)
		os.Exit(1)
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = server.Shutdown(shutdown)
}

func env(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}
