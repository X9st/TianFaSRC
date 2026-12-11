package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/X9st/TianFaSRC/internal/metrics"
	"github.com/X9st/TianFaSRC/internal/system"
)

type testDB struct{ err error }

func (d testDB) Ping(context.Context) error { return d.err }

func testHandler(t *testing.T, database system.Database) http.Handler {
	t.Helper()
	return NewHandler(Options{
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Version: "test",
		Readiness: system.Readiness{
			Database: database,
			DataDir:  t.TempDir(),
		},
	})
}

func TestLiveness(t *testing.T) {
	recorder := httptest.NewRecorder()
	testHandler(t, nil).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/health/live", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d", recorder.Code)
	}
	if recorder.Header().Get(requestIDHeader) == "" {
		t.Fatal("missing request ID")
	}
}

func TestReadinessUnavailableWithoutDatabase(t *testing.T) {
	recorder := httptest.NewRecorder()
	testHandler(t, nil).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", recorder.Code)
	}
	var response healthResponse
	if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
		t.Fatal(err)
	}
	if response.Status != "not_ready" {
		t.Fatalf("status body = %q", response.Status)
	}
}

func TestReadinessOK(t *testing.T) {
	recorder := httptest.NewRecorder()
	testHandler(t, testDB{}).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/health/ready", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", recorder.Code, recorder.Body.String())
	}
}

func TestUnknownAPIReturnsProblem(t *testing.T) {
	recorder := httptest.NewRecorder()
	testHandler(t, nil).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/unknown", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("status = %d", recorder.Code)
	}
	if got := recorder.Header().Get("Content-Type"); got != "application/problem+json" {
		t.Fatalf("Content-Type = %q", got)
	}
}

func TestStaticExportRoute(t *testing.T) {
	// Authenticated pages export the app shell (nav label 挖掘任务); the old
	// placeholder text "正在验证登录状态" no longer exists in the export.
	for path, heading := range map[string]string{"/login/": "登录工作台", "/tasks/": "挖掘任务", "/assets/": "挖掘任务", "/users/": "挖掘任务"} {
		recorder := httptest.NewRecorder()
		testHandler(t, nil).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), heading) || strings.Contains(recorder.Body.String(), "欢迎来到天罚控制台") {
			t.Fatalf("%s export status=%d", path, recorder.Code)
		}
	}
}

func TestMetricsEndpointOnlyServesPrivateClients(t *testing.T) {
	metrics.Default.Inc("tool_calls_total", map[string]string{"tool": "bash.run", "status": "succeeded"})
	public := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	public.RemoteAddr = "203.0.113.9:5555"
	rec := httptest.NewRecorder()
	testHandler(t, nil).ServeHTTP(rec, public)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("public status=%d", rec.Code)
	}
	private := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	private.RemoteAddr = "127.0.0.1:5555"
	rec = httptest.NewRecorder()
	testHandler(t, nil).ServeHTTP(rec, private)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "tool_calls_total") {
		t.Fatalf("private status=%d body=%s", rec.Code, rec.Body.String()[:min(200, rec.Body.Len())])
	}
}

func TestPhase3RouteRegistration(t *testing.T) {
	mux := http.NewServeMux()
	phase3API{}.routes(mux)
}
