package tool

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/X9st/TianFaSRC/internal/policy"
	"github.com/X9st/TianFaSRC/internal/task"
)

func exchangeFixture(t *testing.T, server *httptest.Server) HTTPExchange {
	t.Helper()
	port := portOf(t, strings.TrimPrefix(server.URL, "http://"))
	entry, err := task.NormalizeScope(task.ScopeEntryInput{Effect: "allow", Kind: "ip", Value: "127.0.0.1", Ports: []int{port}})
	if err != nil {
		t.Fatal(err)
	}
	return HTTPExchange{Enforcer: policy.Enforcer{TestOnlyAllowPrivate: true}, Scopes: func(context.Context) ([]task.ScopeEntry, int64, error) { return []task.ScopeEntry{entry}, 1, nil }}
}

func TestHTTPExchangePostAndCapture(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("method=%s headers=%v", r.Method, r.Header)
		}
		body, _ := io.ReadAll(r.Body)
		_, _ = w.Write(body)
	}))
	defer server.Close()
	h := exchangeFixture(t, server)
	in, _ := json.Marshal(ExchangeInput{URL: server.URL + "/api", Method: "POST", Headers: map[string]string{"Content-Type": "application/json"}, BodyText: `{"ok":true}`})
	got, version, err := h.Execute(context.Background(), in)
	if err != nil || version != 1 || string(got.Output) != `{"ok":true}` || got.Exchange == nil || got.Exchange.Method != "POST" || !strings.Contains(string(got.Exchange.RequestRaw), `{"ok":true}`) {
		t.Fatalf("result=%+v version=%d err=%v", got, version, err)
	}
}

func TestHTTPExchangeRedirectIsRecordedWithoutFollowing(t *testing.T) {
	var escaped atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "http://127.0.0.2:"+strconv.Itoa(portOf(t, r.Host))+"/escape", http.StatusTemporaryRedirect)
			return
		}
		escaped.Add(1)
	}))
	defer server.Close()
	h := exchangeFixture(t, server)
	in, _ := json.Marshal(ExchangeInput{URL: server.URL + "/start", Method: "POST", BodyBase64: base64.StdEncoding.EncodeToString([]byte("test"))})
	result, _, err := h.Execute(context.Background(), in)
	if err != nil || result.Exchange == nil || result.Exchange.StatusCode != http.StatusTemporaryRedirect || http.Header(result.Exchange.ResponseHeaders).Get("Location") == "" || escaped.Load() != 0 {
		t.Fatalf("redirect result=%+v escaped=%d err=%v", result, escaped.Load(), err)
	}
}

func TestHTTPExchangeRejectsModelSuppliedCredentialsAndFraming(t *testing.T) {
	for _, name := range []string{"Authorization", "Cookie", "Host", "Transfer-Encoding", "Proxy-Authorization"} {
		in, _ := json.Marshal(ExchangeInput{URL: "https://example.test/", Headers: map[string]string{name: "secret"}})
		if _, _, _, err := decodeExchangeInput(in); err == nil {
			t.Fatalf("allowed %s", name)
		}
	}
	in, _ := json.Marshal(ExchangeInput{URL: "https://example.test/", Method: "POST", BodyText: "a", BodyBase64: base64.StdEncoding.EncodeToString([]byte("b"))})
	if _, _, _, err := decodeExchangeInput(in); err == nil {
		t.Fatal("accepted ambiguous dual body")
	}
}

func TestHTTPExchangeMultipartUpload(t *testing.T) {
	var gotNote, gotName, gotType string
	var gotBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || !strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data; boundary=") {
			t.Errorf("method=%s content-type=%q", r.Method, r.Header.Get("Content-Type"))
		}
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			t.Errorf("parse multipart: %v", err)
			return
		}
		gotNote = r.FormValue("note")
		file, header, err := r.FormFile("attachment")
		if err != nil {
			t.Errorf("form file: %v", err)
			return
		}
		defer file.Close()
		gotName, gotType = header.Filename, header.Header.Get("Content-Type")
		gotBody, _ = io.ReadAll(file)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("stored"))
	}))
	defer server.Close()
	h := exchangeFixture(t, server)
	payload := base64.StdEncoding.EncodeToString([]byte("<html>proof</html>"))
	input := ExchangeInput{URL: server.URL + "/upload", Method: "POST", Multipart: &MultipartInput{
		Fields: map[string]string{"note": "hello"},
		Files:  []MultipartFile{{FieldName: "attachment", FileName: "proof.html", ContentType: "text/html", ContentBase64: payload}},
	}}
	raw, _ := json.Marshal(input)
	result, _, err := h.Execute(context.Background(), raw)
	if err != nil || result.Exchange == nil || result.Exchange.StatusCode != http.StatusCreated {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	if gotNote != "hello" || gotName != "proof.html" || gotType != "text/html" || string(gotBody) != "<html>proof</html>" {
		t.Fatalf("note=%q name=%q type=%q body=%q", gotNote, gotName, gotType, gotBody)
	}
}

func TestMultipartValidationRejectsUnsafeInput(t *testing.T) {
	file := MultipartFile{FileName: "a.txt", ContentBase64: base64.StdEncoding.EncodeToString([]byte("x"))}
	cases := []ExchangeInput{
		{URL: "https://example.test/", Method: "POST", BodyText: "x", Multipart: &MultipartInput{Files: []MultipartFile{file}}},
		{URL: "https://example.test/", Method: "GET", Multipart: &MultipartInput{Files: []MultipartFile{file}}},
		{URL: "https://example.test/", Method: "POST", Multipart: &MultipartInput{Files: []MultipartFile{file, file, file, file, file, file}}},
		{URL: "https://example.test/", Method: "POST", Multipart: &MultipartInput{Files: []MultipartFile{{FileName: "../x", ContentBase64: base64.StdEncoding.EncodeToString([]byte("x"))}}}},
		{URL: "https://example.test/", Method: "POST", Multipart: &MultipartInput{Files: []MultipartFile{{FileName: "big.bin", ContentBase64: base64.StdEncoding.EncodeToString(make([]byte, (512<<10)+1))}}}},
	}
	for index, input := range cases {
		raw, _ := json.Marshal(input)
		if _, _, _, err := decodeExchangeInput(raw); err == nil {
			t.Fatalf("case %d accepted unsafe multipart", index)
		}
	}
}
