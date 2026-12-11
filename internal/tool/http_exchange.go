package tool

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httputil"
	"net/textproto"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/policy"
)

// ExchangeInput is a single, bounded HTTP action. Credentials are deliberately
// excluded from model supplied headers; task identities are added by the server.
type ExchangeInput struct {
	URL           string            `json:"url"`
	Method        string            `json:"method"`
	Headers       map[string]string `json:"headers,omitempty"`
	BodyText      string            `json:"body_text,omitempty"`
	BodyBase64    string            `json:"body_base64,omitempty"`
	Multipart     *MultipartInput   `json:"multipart,omitempty"`
	AuthProfileID string            `json:"auth_profile_id,omitempty"`
}

// MultipartInput lets a Worker build a form upload without hand-encoding the
// boundary. The server writes the boundary and Content-Type; the model only
// supplies field names and bounded file bytes.
type MultipartInput struct {
	Fields map[string]string `json:"fields,omitempty"`
	Files  []MultipartFile   `json:"files"`
}

type MultipartFile struct {
	FieldName     string `json:"field_name,omitempty"`
	FileName      string `json:"file_name"`
	ContentType   string `json:"content_type,omitempty"`
	ContentBase64 string `json:"content_base64"`
}

type HTTPExchange struct {
	Enforcer        policy.Enforcer
	Scopes          ScopeReader
	IdentityHeaders func(context.Context, string, string) (map[string]string, error)
	Egress          EgressLimits
}

func decodeExchangeInput(raw json.RawMessage) (ExchangeInput, []byte, string, error) {
	var input ExchangeInput
	if err := decodeStrict(raw, &input); err != nil {
		return input, nil, "", err
	}
	if input.Method == "" {
		input.Method = http.MethodGet
	}
	switch input.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return input, nil, "", errors.New("不支持的 HTTP 方法")
	}
	if input.URL == "" || len(input.URL) > 4096 || len(input.Headers) > 32 || len(input.BodyBase64) > 2<<20 || len(input.BodyText) > 1<<20 || (input.BodyText != "" && input.BodyBase64 != "") {
		return input, nil, "", errors.New("HTTP 请求超过限制")
	}
	if input.AuthProfileID != "" && !uuidLike(input.AuthProfileID) {
		return input, nil, "", errors.New("无效的认证身份 ID")
	}
	for name, value := range input.Headers {
		if !validExchangeHeader(name, value) {
			// The Worker retries productively when the message names the fix:
			// credentials belong to a registered identity, not to a raw header.
			return input, nil, "", errors.New("headers 不能包含 Authorization/Cookie/Host/Transfer-Encoding/Proxy-Authorization；登录态请改用 auth_profile_id 参数（取值见上下文 http_identities）")
		}
	}
	if input.Multipart != nil {
		if input.BodyText != "" || input.BodyBase64 != "" {
			return input, nil, "", errors.New("multipart 不能与 body_text/body_base64 同时使用")
		}
		switch input.Method {
		case http.MethodPost, http.MethodPut, http.MethodPatch:
		default:
			return input, nil, "", errors.New("multipart 只支持 POST/PUT/PATCH")
		}
		body, contentType, err := buildMultipart(input.Multipart)
		if err != nil {
			return input, nil, "", err
		}
		return input, body, contentType, nil
	}
	if (input.Method == http.MethodGet || input.Method == http.MethodHead) && (input.BodyBase64 != "" || input.BodyText != "") {
		return input, nil, "", errors.New("GET/HEAD 请求不能携带正文")
	}
	body, err := base64.StdEncoding.DecodeString(input.BodyBase64)
	if err != nil || len(body) > 1<<20 {
		return input, nil, "", errors.New("HTTP 正文不是有效的 1 MiB 内 base64 数据")
	}
	if input.BodyText != "" {
		body = []byte(input.BodyText)
	}
	return input, body, "", nil
}

const (
	multipartMaxFiles     = 5
	multipartMaxFields    = 20
	multipartMaxFileBytes = 512 << 10
	multipartMaxTotal     = 768 << 10
)

func validMultipartName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for _, c := range name {
		if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.ContainsRune("_-.[]", c)) {
			return false
		}
	}
	return true
}

// buildMultipart writes a bounded form body. The tool input itself is capped at
// 1 MiB, so file bytes are limited to 512 KiB each and 768 KiB in total; that
// is enough for a harmless proof file and prevents the tool call from being
// rejected after encoding.
func buildMultipart(input *MultipartInput) ([]byte, string, error) {
	if input == nil || len(input.Files) == 0 || len(input.Files) > multipartMaxFiles || len(input.Fields) > multipartMaxFields {
		return nil, "", errors.New("multipart 字段或文件数量超过限制")
	}
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	names := make([]string, 0, len(input.Fields))
	for name := range input.Fields {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		value := input.Fields[name]
		if !validMultipartName(name) || len(value) > 8192 || strings.ContainsAny(value, "\r\n\x00") {
			return nil, "", errors.New("multipart 字段名或值不合法")
		}
		if err := writer.WriteField(name, value); err != nil {
			return nil, "", err
		}
	}
	total := 0
	for _, file := range input.Files {
		field := file.FieldName
		if field == "" {
			field = "file"
		}
		if !validMultipartName(field) {
			return nil, "", errors.New("multipart 文件字段名不合法")
		}
		name := file.FileName
		if name == "" || len(name) > 200 || strings.ContainsAny(name, "/\\\"\r\n\x00") {
			return nil, "", errors.New("multipart 文件名不合法")
		}
		blob, err := base64.StdEncoding.DecodeString(file.ContentBase64)
		if err != nil || len(blob) == 0 || len(blob) > multipartMaxFileBytes {
			return nil, "", errors.New("multipart 文件不是有效的 512 KiB 内 base64 数据")
		}
		total += len(blob)
		if total > multipartMaxTotal {
			return nil, "", errors.New("multipart 文件总量超过 768 KiB")
		}
		contentType := file.ContentType
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		if _, _, err := mime.ParseMediaType(contentType); err != nil {
			return nil, "", errors.New("multipart 文件 Content-Type 不合法")
		}
		part, err := writer.CreatePart(textproto.MIMEHeader{
			"Content-Disposition": {fmt.Sprintf(`form-data; name="%s"; filename="%s"`, field, name)},
			"Content-Type":        {contentType},
		})
		if err != nil {
			return nil, "", err
		}
		if _, err := part.Write(blob); err != nil {
			return nil, "", err
		}
	}
	if err := writer.Close(); err != nil {
		return nil, "", err
	}
	return buffer.Bytes(), writer.FormDataContentType(), nil
}

func validExchangeHeader(name, value string) bool {
	if name == "" || len(name) > 80 || len(value) > 8192 || strings.ContainsAny(value, "\r\n\x00") {
		return false
	}
	for _, c := range name {
		if !('a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.ContainsRune("!#$%&'*+-.^_`|~", c)) {
			return false
		}
	}
	switch strings.ToLower(name) {
	case "host", "connection", "content-length", "transfer-encoding", "upgrade", "proxy-authorization", "proxy-connection", "authorization", "cookie", "set-cookie", "x-api-key", "api-key", "x-auth-token", "x-csrf-token", "te", "trailer":
		return false
	}
	return !strings.HasPrefix(strings.ToLower(name), "proxy-")
}

func (h HTTPExchange) Execute(ctx context.Context, raw json.RawMessage) (Result, int64, error) {
	input, body, multipartContentType, err := decodeExchangeInput(raw)
	if err != nil {
		return Result{}, 0, err
	}
	if h.Scopes == nil {
		return Result{}, 0, errors.New("缺少授权范围读取器")
	}
	entries, originalVersion, err := h.Scopes(ctx)
	if err != nil {
		return Result{}, 0, err
	}
	method := input.Method
	target, err := h.Enforcer.Authorize(ctx, input.URL, entries, originalVersion)
	if err != nil {
		return Result{}, originalVersion, err
	}
	if err := h.Egress.Guard(ctx, target.Host); err != nil {
		return Result{}, originalVersion, err
	}
	address := target.Addresses[0]
	transport := &http.Transport{DisableKeepAlives: true, Proxy: nil, DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 8 * time.Second}).DialContext(ctx, "tcp", net.JoinHostPort(address.String(), strconv.Itoa(target.Port)))
	}}
	client := &http.Client{Transport: transport, Timeout: 25 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	request, err := http.NewRequestWithContext(ctx, method, target.URL.String(), bytes.NewReader(body))
	if err != nil {
		transport.CloseIdleConnections()
		return Result{}, originalVersion, err
	}
	request.Header.Set("User-Agent", "TianFa/1.0 authorized-validation")
	for name, value := range input.Headers {
		request.Header.Set(name, value)
	}
	if multipartContentType != "" {
		request.Header.Set("Content-Type", multipartContentType)
	}
	if input.AuthProfileID != "" {
		if h.IdentityHeaders == nil {
			transport.CloseIdleConnections()
			return Result{}, originalVersion, errors.New("未配置认证身份读取器")
		}
		secretHeaders, err := h.IdentityHeaders(ctx, input.AuthProfileID, target.URL.String())
		if err != nil {
			transport.CloseIdleConnections()
			return Result{}, originalVersion, err
		}
		for name, value := range secretHeaders {
			request.Header.Set(name, value)
		}
	}
	requestRaw, err := httputil.DumpRequestOut(request, true)
	if err != nil {
		transport.CloseIdleConnections()
		return Result{}, originalVersion, err
	}
	requestedAt := time.Now()
	response, err := client.Do(request)
	if err != nil {
		transport.CloseIdleConnections()
		return Result{}, originalVersion, err
	}
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, (16<<20)+1))
	response.Body.Close()
	transport.CloseIdleConnections()
	if err != nil {
		return Result{}, originalVersion, err
	}
	if len(responseBody) > 16<<20 {
		return Result{}, originalVersion, errors.New("响应超过 16 MiB 记录上限")
	}
	respondedAt := time.Now()
	response.Body = io.NopCloser(bytes.NewReader(responseBody))
	responseRaw, err := httputil.DumpResponse(response, true)
	if err != nil {
		return Result{}, originalVersion, err
	}
	_, latest, err := h.Scopes(ctx)
	if err != nil || latest != originalVersion {
		return Result{}, originalVersion, fmt.Errorf("%w: 授权范围已更新", policy.ErrOutOfScope)
	}
	tlsInfo := map[string]any{}
	if response.TLS != nil {
		tlsInfo = map[string]any{"version": response.TLS.Version, "cipher_suite": response.TLS.CipherSuite, "server_name": response.TLS.ServerName, "negotiated_protocol": response.TLS.NegotiatedProtocol}
	}
	preview := responseBody
	if len(preview) > 4<<20 {
		preview = preview[:4<<20]
	}
	return Result{Summary: fmt.Sprintf("%s %s → HTTP %d (%d 字节)", method, target.URL.Redacted(), response.StatusCode, len(responseBody)), Output: preview, ExitCode: response.StatusCode, ContentType: response.Header.Get("Content-Type"), RemoteIP: address.String(), Truncated: len(preview) != len(responseBody), Exchange: &Exchange{Method: method, URL: target.URL.String(), RemoteIP: address.String(), StatusCode: response.StatusCode, TLS: tlsInfo, RequestHeaders: request.Header, ResponseHeaders: response.Header, RequestRaw: requestRaw, ResponseRaw: responseRaw, RequestedAt: requestedAt, RespondedAt: respondedAt}}, originalVersion, nil
}
