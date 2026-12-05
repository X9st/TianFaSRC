package tool

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/task"
	"github.com/X9st/TianFaSRC/internal/traffic"
)

type trafficSearchInput struct {
	Host         string `json:"host,omitempty"`
	Path         string `json:"path,omitempty"`
	StatusCode   int    `json:"status_code,omitempty"`
	BodyContains string `json:"body_contains,omitempty"`
	Limit        int    `json:"limit,omitempty"`
}

type trafficGetInput struct {
	ID string `json:"id"`
}

type trafficBlobInput struct {
	ID     string `json:"id"`
	Part   string `json:"part,omitempty"`
	Offset int64  `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

func validateTrafficSearch(raw json.RawMessage) (trafficSearchInput, error) {
	var input trafficSearchInput
	if err := decodeStrict(raw, &input); err != nil || len(input.Host) > 253 || len(input.Path) > 512 || len(input.BodyContains) > 200 || input.StatusCode < 0 || input.StatusCode > 599 || input.Limit < 0 || input.Limit > 20 {
		return input, task.ErrInvalid
	}
	return input, nil
}

func validateTrafficGet(raw json.RawMessage) (trafficGetInput, error) {
	var input trafficGetInput
	if err := decodeStrict(raw, &input); err != nil || !uuidLike(input.ID) {
		return input, task.ErrInvalid
	}
	return input, nil
}

func validateTrafficBlob(raw json.RawMessage) (trafficBlobInput, error) {
	var input trafficBlobInput
	if err := decodeStrict(raw, &input); err != nil || !uuidLike(input.ID) {
		return input, task.ErrInvalid
	}
	input.Part = strings.ToLower(strings.TrimSpace(input.Part))
	if input.Part == "" {
		input.Part = "response"
	}
	if input.Part != "request" && input.Part != "response" || input.Offset < 0 || input.Offset > 1<<30 || input.Limit < 0 || input.Limit > 64<<10 {
		return input, task.ErrInvalid
	}
	return input, nil
}

func (d Dispatcher) searchTraffic(ctx context.Context, call Call) (Result, error) {
	input, err := validateTrafficSearch(call.Input)
	if err != nil {
		return Result{}, err
	}
	limit := input.Limit
	if limit == 0 {
		limit = 10
	}
	store := traffic.Store{Pool: d.Pool, Blobs: blob.Store{Root: d.DataDir}}
	items, err := store.List(ctx, call.OrganizationID, traffic.Filter{TaskID: call.TaskID, Host: input.Host, Path: input.Path, StatusCode: input.StatusCode, BodyKeyword: input.BodyContains, Limit: limit})
	if err != nil {
		return Result{}, err
	}
	type hit struct {
		ID         string `json:"id"`
		Method     string `json:"method"`
		URL        string `json:"url"`
		StatusCode int    `json:"status_code"`
		Bytes      int64  `json:"response_bytes"`
	}
	out := make([]hit, 0, len(items))
	for _, item := range items {
		out = append(out, hit{ID: item.ID, Method: item.Method, URL: item.URL, StatusCode: item.StatusCode, Bytes: item.ResponseBytes})
	}
	data, _ := json.Marshal(out)
	summary := fmt.Sprintf("找到 %d 条本任务流量", len(out))
	if input.BodyContains != "" {
		summary += "（正文包含 " + input.BodyContains + "）"
	}
	return Result{Summary: summary, Output: data, ContentType: "application/json"}, nil
}

func (d Dispatcher) getTraffic(ctx context.Context, call Call) (Result, error) {
	input, err := validateTrafficGet(call.Input)
	if err != nil {
		return Result{}, err
	}
	store := traffic.Store{Pool: d.Pool, Blobs: blob.Store{Root: d.DataDir}}
	entry, err := store.Get(ctx, call.OrganizationID, input.ID, false)
	if err != nil {
		return Result{}, err
	}
	if entry.TaskID != call.TaskID {
		return Result{}, task.ErrNotFound
	}
	raw, err := store.ReadBody(ctx, call.OrganizationID, input.ID, "response")
	if err != nil {
		return Result{}, err
	}
	response, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(raw)), nil)
	if err != nil {
		return Result{}, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, (32<<10)+1))
	if err != nil && !errors.Is(err, io.EOF) {
		return Result{}, err
	}
	truncated := len(body) > 32<<10
	if truncated {
		body = body[:32<<10]
	}
	data, _ := json.Marshal(map[string]any{"id": entry.ID, "method": entry.Method, "url": entry.URL, "status_code": entry.StatusCode, "request_headers": entry.RequestHeaders, "response_headers": entry.ResponseHeaders, "response_body_preview": string(bytes.ToValidUTF8(body, []byte("�"))), "response_body_truncated": truncated, "response_body_bytes": entry.ResponseBodyBytes, "response_body_sha256": entry.ResponseBodySHA256, "request_body_bytes": entry.RequestBodyBytes, "blob_hint": "如需完整正文，调用 traffic.blob（id、part=response、offset、limit≤65536）"})
	return Result{Summary: fmt.Sprintf("已核对流量 %s：HTTP %d", entry.ID, entry.StatusCode), Output: data, ContentType: "application/json", Truncated: truncated}, nil
}

func payloadBody(raw []byte) []byte {
	if index := bytes.Index(raw, []byte("\r\n\r\n")); index >= 0 {
		return raw[index+4:]
	}
	return nil
}

func (d Dispatcher) trafficBlob(ctx context.Context, call Call) (Result, error) {
	input, err := validateTrafficBlob(call.Input)
	if err != nil {
		return Result{}, err
	}
	store := traffic.Store{Pool: d.Pool, Blobs: blob.Store{Root: d.DataDir}}
	entry, err := store.Get(ctx, call.OrganizationID, input.ID, false)
	if err != nil {
		return Result{}, err
	}
	if entry.TaskID != call.TaskID {
		return Result{}, task.ErrNotFound
	}
	raw, err := store.ReadBody(ctx, call.OrganizationID, input.ID, input.Part)
	if err != nil {
		return Result{}, err
	}
	body := payloadBody(raw)
	total := int64(len(body))
	offset := input.Offset
	if offset > total {
		offset = total
	}
	limit := input.Limit
	if limit <= 0 {
		limit = 32 << 10
	}
	end := offset + int64(limit)
	if end > total {
		end = total
	}
	chunk := body[offset:end]
	encoding := "utf-8"
	text := string(bytes.ToValidUTF8(chunk, []byte("�")))
	if !utf8.Valid(chunk) {
		encoding = "base64"
		text = base64.StdEncoding.EncodeToString(chunk)
	}
	sha := entry.ResponseBodySHA256
	if input.Part == "request" {
		sha = entry.RequestBodySHA256
	}
	data, _ := json.Marshal(map[string]any{
		"id": entry.ID, "part": input.Part, "offset": offset, "next_offset": end,
		"total_bytes": total, "sha256": sha, "encoding": encoding, "data": text,
		"done": end >= total,
	})
	return Result{Summary: fmt.Sprintf("读取 %s 正文 %d-%d/%d 字节", input.Part, offset, end, total), Output: data, ContentType: "application/json"}, nil
}
