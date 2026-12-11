package tool

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/X9st/TianFaSRC/internal/traffic"
)

// ReplayInput replaces selected fields of a captured request. A missing body
// keeps the captured bytes; an empty body_base64 deliberately clears them.
type ReplayInput struct {
	SourceTrafficID string            `json:"source_traffic_id"`
	URL             string            `json:"url,omitempty"`
	Method          string            `json:"method,omitempty"`
	Headers         map[string]string `json:"headers,omitempty"`
	BodyBase64      *string           `json:"body_base64,omitempty"`
	AuthProfileID   string            `json:"auth_profile_id,omitempty"`
}

func decodeReplayInput(raw json.RawMessage) (ReplayInput, error) {
	var input ReplayInput
	if err := decodeStrict(raw, &input); err != nil {
		return input, err
	}
	if !uuidLike(input.SourceTrafficID) || len(input.URL) > 4096 || len(input.Headers) > 32 || (input.AuthProfileID != "" && !uuidLike(input.AuthProfileID)) {
		return input, task.ErrInvalid
	}
	for name, value := range input.Headers {
		if !validExchangeHeader(name, value) {
			return input, task.ErrInvalid
		}
	}
	return input, nil
}

func replayFromRaw(raw []byte, originalURL string, input ReplayInput) (ExchangeInput, error) {
	request, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(raw)))
	if err != nil {
		return ExchangeInput{}, err
	}
	defer request.Body.Close()
	body, err := io.ReadAll(io.LimitReader(request.Body, (1<<20)+1))
	if err != nil || len(body) > 1<<20 {
		return ExchangeInput{}, errors.New("原请求正文超过重放限制")
	}
	if input.BodyBase64 != nil {
		body, err = base64.StdEncoding.DecodeString(*input.BodyBase64)
		if err != nil {
			return ExchangeInput{}, err
		}
	}
	urlText, method := originalURL, request.Method
	if input.URL != "" {
		original, originalErr := url.Parse(originalURL)
		replacement, replacementErr := url.Parse(input.URL)
		if originalErr != nil || replacementErr != nil {
			return ExchangeInput{}, errors.New("重放目标 URL 无效")
		}
		originalOrigin, originalErr := normalizeIdentityOrigin(original.Scheme + "://" + original.Host)
		replacementOrigin, replacementErr := normalizeIdentityOrigin(replacement.Scheme + "://" + replacement.Host)
		if originalErr != nil || replacementErr != nil || originalOrigin != replacementOrigin {
			return ExchangeInput{}, errors.New("重放只允许修改原请求同源路径和参数")
		}
		urlText = input.URL
	}
	if input.Method != "" {
		method = input.Method
	}
	headers := make(map[string]string)
	for name, values := range request.Header {
		if len(values) > 0 && validExchangeHeader(name, values[0]) {
			headers[name] = values[0]
		}
	}
	for name, value := range input.Headers {
		headers[name] = value
	}
	exchange := ExchangeInput{URL: urlText, Method: method, Headers: headers, BodyBase64: base64.StdEncoding.EncodeToString(body), AuthProfileID: input.AuthProfileID}
	encoded, _ := json.Marshal(exchange)
	if _, _, _, err := decodeExchangeInput(encoded); err != nil {
		return ExchangeInput{}, err
	}
	return exchange, nil
}

func (d Dispatcher) replayRequest(ctx context.Context, call Call) (json.RawMessage, error) {
	input, err := decodeReplayInput(call.Input)
	if err != nil {
		return nil, err
	}
	store := traffic.Store{Pool: d.Pool, Blobs: blob.Store{Root: d.DataDir}}
	entry, err := store.Get(ctx, call.OrganizationID, input.SourceTrafficID, false)
	if err != nil {
		return nil, err
	}
	if entry.TaskID != call.TaskID || entry.RequestSHA256 == nil {
		return nil, task.ErrNotFound
	}
	raw, err := store.Blobs.Read(ctx, *entry.RequestSHA256)
	if err != nil {
		return nil, err
	}
	exchange, err := replayFromRaw(raw, entry.URL, input)
	if err != nil {
		return nil, err
	}
	if strings.EqualFold(exchange.Method, http.MethodGet) || strings.EqualFold(exchange.Method, http.MethodHead) {
		exchange.BodyBase64 = ""
	}
	return json.Marshal(exchange)
}

// BuildReplayExchange exposes the captured-request replay builder. It keeps the
// same-origin rule, header validation and body limits used by http.replay so a
// retest cannot replay a mutated request the tool would have rejected.
func BuildReplayExchange(raw []byte, originalURL string, input ReplayInput) (ExchangeInput, error) {
	return replayFromRaw(raw, originalURL, input)
}
