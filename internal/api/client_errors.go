package api

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/X9st/TianFaSRC/internal/metrics"
)

// clientErrorLimiter keeps a crashed page from turning a reload loop into a log
// flood. It is deliberately coarse: a handful per minute per IP is plenty.
type clientErrorLimiter struct {
	mu      sync.Mutex
	seen    map[string][]time.Time
	window  time.Duration
	max     int
	nowFunc func() time.Time
}

func newClientErrorLimiter() *clientErrorLimiter {
	return &clientErrorLimiter{seen: map[string][]time.Time{}, window: time.Minute, max: 20, nowFunc: time.Now}
}

func (l *clientErrorLimiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.nowFunc()
	kept := l.seen[key][:0]
	for _, at := range l.seen[key] {
		if now.Sub(at) < l.window {
			kept = append(kept, at)
		}
	}
	if len(kept) >= l.max {
		l.seen[key] = kept
		return false
	}
	l.seen[key] = append(kept, now)
	return true
}

var clientErrors = newClientErrorLimiter()

// reportClientError records a browser-side exception. It is unauthenticated on
// purpose: the login page can crash before a session exists, and that is exactly
// the failure an operator needs to see.
func (api phase1API) reportClientError(w http.ResponseWriter, r *http.Request) {
	host := r.RemoteAddr
	if !clientErrors.allow(host) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	var input struct {
		Message string `json:"message"`
		Stack   string `json:"stack"`
		Route   string `json:"route"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil || strings.TrimSpace(input.Message) == "" {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", "message 不能为空")
		return
	}
	message := truncate(input.Message, 500)
	stack := truncate(input.Stack, 4000)
	route := truncate(input.Route, 500)
	metrics.Default.Inc("client_errors_total", nil)
	slog.Warn("client error", "message", message, "route", route, "remote", r.RemoteAddr, "stack", stack)
	w.WriteHeader(http.StatusNoContent)
}

func truncate(value string, limit int) string {
	value = strings.TrimSpace(value)
	if len(value) <= limit {
		return value
	}
	return value[:limit]
}
