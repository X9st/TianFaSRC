package api

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/X9st/TianFaSRC/internal/metrics"
)

// loginLimiter throttles repeated failed logins per client IP and per account.
// Argon2 makes each attempt expensive for us too, so the goal is to stop a slow
// credential-stuffing loop rather than to rate-limit normal use.
type loginLimiter struct {
	mu       sync.Mutex
	failures map[string]*failureWindow
	max      int
	window   time.Duration
	now      func() time.Time
}

type failureWindow struct {
	count int
	start time.Time
}

func newLoginLimiter() *loginLimiter {
	return &loginLimiter{failures: map[string]*failureWindow{}, max: 10, window: 15 * time.Minute, now: time.Now}
}

func (l *loginLimiter) key(email, remote string) string {
	host, _, err := net.SplitHostPort(remote)
	if err != nil {
		host = remote
	}
	return strings.ToLower(strings.TrimSpace(email)) + "|" + host
}

// Blocked reports whether this pair has exhausted its failure window.
func (l *loginLimiter) Blocked(email, remote string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneLocked()
	w, ok := l.failures[l.key(email, remote)]
	if !ok || w.count < l.max {
		return false, 0
	}
	return true, w.start.Add(l.window).Sub(l.now())
}

func (l *loginLimiter) Fail(email, remote string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	key := l.key(email, remote)
	w, ok := l.failures[key]
	if !ok || l.now().Sub(w.start) > l.window {
		l.failures[key] = &failureWindow{count: 1, start: l.now()}
		return
	}
	w.count++
}

func (l *loginLimiter) Success(email, remote string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.failures, l.key(email, remote))
}

func (l *loginLimiter) pruneLocked() {
	now := l.now()
	for key, w := range l.failures {
		if now.Sub(w.start) > l.window {
			delete(l.failures, key)
		}
	}
}

var limiter = newLoginLimiter()

// throttleLogin is called before password verification: a blocked pair gets a
// 429 with Retry-After instead of another argon2 comparison.
func throttleLogin(w http.ResponseWriter, r *http.Request, email string) bool {
	blocked, wait := limiter.Blocked(email, r.RemoteAddr)
	if !blocked {
		return false
	}
	metrics.Default.Inc("login_throttled_total", nil)
	seconds := int(wait.Seconds())
	if seconds < 1 {
		seconds = 1
	}
	w.Header().Set("Retry-After", strings.TrimSpace(time.Duration(seconds).String()))
	writeProblem(w, r, http.StatusTooManyRequests, "login-throttled", "登录尝试过于频繁", "请在稍后重试，或联系管理员重置密码")
	return true
}
