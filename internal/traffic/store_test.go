package traffic

import (
	"strings"
	"testing"
)

func TestSearchTextIndexesReadableBody(t *testing.T) {
	response := []byte("HTTP/1.1 200 OK\r\nContent-Type: text/html\r\n\r\n<HTML>Password Reset</HTML>")
	request := []byte("GET / HTTP/1.1\r\n\r\n")
	got := searchText(response, request)
	if !strings.Contains(got, "password reset") {
		t.Fatalf("search text=%q", got)
	}
}

func TestSearchTextFallsBackToRequest(t *testing.T) {
	response := []byte("HTTP/1.1 204 No Content\r\n\r\n")
	request := []byte("POST /login HTTP/1.1\r\n\r\nusername=alice")
	got := searchText(response, request)
	if !strings.Contains(got, "username=alice") {
		t.Fatalf("search text=%q", got)
	}
}

func TestRawBody(t *testing.T) {
	if got := string(rawBody([]byte("HTTP/1.1 200 OK\r\n\r\nbody"))); got != "body" {
		t.Fatalf("body=%q", got)
	}
	if rawBody([]byte("no separator")) != nil {
		t.Fatal("missing separator must yield nil")
	}
}

func TestSearchTextDropsNulBytes(t *testing.T) {
	raw := []byte("HTTP/1.1 200 OK\r\n\r\n<html>\x00\x00binary\x00</html>")
	text := searchText(raw, nil)
	if strings.ContainsRune(text, 0) {
		t.Fatal("search text still contains NUL")
	}
	if !strings.Contains(text, "binary") || !strings.Contains(text, "<html>") {
		t.Fatalf("content lost: %q", text)
	}
}
