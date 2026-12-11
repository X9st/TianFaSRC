package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientErrorEndpointAcceptsAndValidates(t *testing.T) {
	handler := testHandler(t, nil)
	post := func(body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/client-errors", strings.NewReader(body))
		req.RemoteAddr = "198.51.100.7:5555"
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	if rec := post(`{"message":"boom","stack":"at x","route":"/tasks/"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("valid status=%d", rec.Code)
	}
	if rec := post(`{"message":"  "}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty message status=%d", rec.Code)
	}
	// The limiter caps a reload loop instead of letting it flood the log.
	clientErrors = newClientErrorLimiter()
	last := 0
	for i := 0; i < clientErrors.max+1; i++ {
		last = post(`{"message":"loop"}`).Code
	}
	if last != http.StatusNoContent {
		t.Fatalf("limited request status=%d", last)
	}
}
