package api

import (
	"crypto/subtle"
	"github.com/jackc/pgx/v5/pgxpool"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/agent"
	"github.com/X9st/TianFaSRC/internal/auth"
	"github.com/X9st/TianFaSRC/internal/llm"
	"github.com/X9st/TianFaSRC/internal/metrics"
	"github.com/X9st/TianFaSRC/internal/secret"
	"github.com/X9st/TianFaSRC/internal/system"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/X9st/TianFaSRC/internal/webui"
)

type Options struct {
	Logger        *slog.Logger
	Version       string
	Readiness     system.Readiness
	Pool          *pgxpool.Pool
	Secrets       *secret.Store
	Scheduler     *agent.Scheduler
	CACertificate []byte
	BrowserSocket string
	InputCost     float64
	OutputCost    float64
	// MetricsToken, when set, lets a scraper reach /metrics with
	// "Authorization: Bearer <token>" from any address. Without it the endpoint
	// only answers loopback calls, so a reverse proxy cannot leak it.
	MetricsToken string
}

const (
	LivePath  = "/health/live"
	ReadyPath = "/health/ready"
)

func NewHandler(opts Options) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET "+LivePath, func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, healthResponse{
			Status: "ok", Service: "tianfa-server", Version: opts.Version,
			Checks: map[string]system.Check{"process": {Status: "up"}},
		})
	})
	mux.HandleFunc("GET "+ReadyPath, func(w http.ResponseWriter, r *http.Request) {
		checks := opts.Readiness.Checks(r.Context())
		status, code := "ok", http.StatusOK
		if !system.AllUp(checks) {
			status, code = "not_ready", http.StatusServiceUnavailable
		}
		writeJSON(w, code, healthResponse{
			Status: status, Service: "tianfa-server", Version: opts.Version, Checks: checks,
		})
	})
	// Browser error reports need no database: the login page can crash before a
	// session exists, and that is exactly when the report matters.
	mux.HandleFunc("POST /api/v1/client-errors", phase1API{}.reportClientError)
	if opts.Pool != nil {
		base := phase1API{auth: auth.Store{Pool: opts.Pool}, tasks: task.Store{Pool: opts.Pool}, browserSocket: opts.BrowserSocket, takeover: newTakeoverRegistry()}
		if opts.Secrets != nil {
			profiles := llm.Store{Pool: opts.Pool, Secrets: *opts.Secrets}
			runtime := &agent.Engine{Pool: opts.Pool, Profiles: profiles, Router: llm.Router{Store: profiles, InputCost: opts.InputCost, OutputCost: opts.OutputCost}}
			base.engine = runtime
			base.scheduler = opts.Scheduler
			phase2API{phase1API: base, profiles: profiles}.routes(mux)
			if opts.Scheduler != nil {
				phase3API{phase1API: base}.routes(mux)
				if opts.Scheduler.Tools != nil {
					phase4API{phase1API: base}.routes(mux)
					phase5API{phase1API: base, caCertificate: opts.CACertificate}.routes(mux)
					phase6API{phase1API: base, dataDir: opts.Scheduler.Tools.DataDir}.routes(mux)
				}
			}
		}
		base.routes(mux)
	}
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, r *http.Request) {
		if !metricsAllowed(r, opts.MetricsToken) {
			writeProblem(w, r, http.StatusNotFound, "route-not-found", "接口不存在", "请求的 API 路由尚未定义")
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
		metrics.Default.WritePrometheus(w)
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeProblem(w, r, http.StatusNotFound, "route-not-found", "接口不存在", "请求的 API 路由尚未定义")
	})

	dist, err := fs.Sub(webui.Dist, "dist")
	if err != nil {
		panic(err)
	}
	fileServer := http.FileServer(http.FS(dist))
	mux.Handle("/", spaFileHandler(dist, fileServer))

	handler := recoverMiddleware(opts.Logger, mux)
	handler = metricsMiddleware(handler)
	handler = accessLogMiddleware(opts.Logger, handler)
	handler = requestIDMiddleware(handler)
	return securityHeaders(handler)
}

func spaFileHandler(dist fs.FS, fileServer http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeProblem(w, r, http.StatusMethodNotAllowed, "method-not-allowed", "方法不允许", "该资源只支持读取")
			return
		}
		path := strings.Trim(strings.TrimPrefix(r.URL.Path, "/"), "/")
		if path == "" {
			path = "index.html"
		}
		if _, err := fs.Stat(dist, path); err != nil {
			r.URL.Path = "/"
		}
		fileServer.ServeHTTP(w, r)
	})
}

// metricsAllowed keeps the scrape endpoint off the public listener: loopback and
// private (Docker/proxy) sources are accepted, and a bearer token can be required
// in deployments where the scrape network is not trusted.
func metricsAllowed(r *http.Request, token string) bool {
	if token != "" {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) == 1 {
			return true
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func metricsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		status := strconv.Itoa(rec.status)
		metrics.Default.Inc("http_requests_total", map[string]string{"status": status})
		metrics.Default.ObserveSeconds("http_request_seconds", time.Since(start).Seconds(), map[string]string{"status": status})
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

func accessLogMiddleware(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		next.ServeHTTP(w, r)
		logger.InfoContext(r.Context(), "request completed",
			"request_id", requestID(r.Context()),
			"method", r.Method,
			"path", r.URL.Path,
			"duration_ms", time.Since(started).Milliseconds(),
		)
	})
}

func recoverMiddleware(logger *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if value := recover(); value != nil {
				logger.ErrorContext(r.Context(), "request panic", "request_id", requestID(r.Context()), "error", value)
				writeProblem(w, r, http.StatusInternalServerError, "internal", "服务内部错误", "请求未能完成")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
