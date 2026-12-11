package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
	Name       string     `json:"name,omitempty"`
}
type Usage struct {
	InputTokens      int64 `json:"input_tokens"`
	OutputTokens     int64 `json:"output_tokens"`
	CacheReadTokens  int64 `json:"cache_read_tokens"`
	CacheWriteTokens int64 `json:"cache_write_tokens"`
	ReasoningTokens  int64 `json:"reasoning_tokens"`
	Estimated        bool  `json:"estimated"`
}
type Completion struct {
	Text       string        `json:"text"`
	Usage      Usage         `json:"usage"`
	FirstToken time.Duration `json:"-"`
	ToolState  bool          `json:"-"`
	ToolCalls  []ToolCall    `json:"tool_calls,omitempty"`
}
type ProviderError struct {
	Class      string
	Status     int
	RetryAfter time.Duration
	Partial    bool
	Cause      error
	// Detail keeps a short, whitespace-collapsed snippet of the provider's
	// error body. Without it a rejected request is indistinguishable from a
	// transient one, which hid a schema bug behind "tools unsupported".
	Detail string
}

func (e *ProviderError) Error() string { return e.Class }
func (e *ProviderError) Unwrap() error { return e.Cause }

type HTTPProvider struct{ Client *http.Client }

func (p HTTPProvider) client() *http.Client {
	if p.Client != nil {
		return p.Client
	}
	return &http.Client{Timeout: 90 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (p HTTPProvider) Complete(ctx context.Context, profile Profile, credential string, messages []Message) (Completion, error) {
	return p.CompleteTools(ctx, profile, credential, messages, nil)
}

// CompleteTools is Complete plus native function-calling schemas. Providers that
// reject the tools field return invalid_request; the caller may retry with nil.
func (p HTTPProvider) CompleteTools(ctx context.Context, profile Profile, credential string, messages []Message, tools []ToolSpec) (Completion, error) {
	if len(messages) == 0 {
		return Completion{}, ErrInvalid
	}
	endpoint, body, err := providerRequest(profile, messages, tools)
	if err != nil {
		return Completion{}, err
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		return Completion{}, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(encoded))
	if err != nil {
		return Completion{}, err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "text/event-stream, application/json")
	if profile.Format == "anthropic" {
		request.Header.Set("x-api-key", credential)
		request.Header.Set("anthropic-version", "2023-06-01")
	} else {
		request.Header.Set("Authorization", "Bearer "+credential)
	}
	if profile.SessionHeaderName != "" {
		request.Header.Set(profile.SessionHeaderName, "tianfa")
	}
	started := time.Now()
	response, err := p.client().Do(request)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return Completion{}, &ProviderError{Class: "cancelled", Cause: err}
		}
		return Completion{}, &ProviderError{Class: "transport", Cause: err}
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(response.Body, 2048))
		return Completion{}, &ProviderError{Class: classifyStatus(response.StatusCode), Status: response.StatusCode, RetryAfter: retryAfter(response.Header.Get("Retry-After")), Detail: providerDetail(body)}
	}
	reader := io.LimitReader(response.Body, 8<<20)
	if profile.Stream && strings.Contains(response.Header.Get("Content-Type"), "text/event-stream") {
		out, err := readSSE(reader, profile.Format, started)
		if err != nil {
			return out, &ProviderError{Class: "stream_interrupted", Partial: out.Text != "" || out.ToolState, Cause: err}
		}
		return out, nil
	}
	raw, err := io.ReadAll(reader)
	if err != nil {
		return Completion{}, &ProviderError{Class: "transport", Cause: err}
	}
	return parseResponse(profile.Format, raw)
}

func providerRequest(profile Profile, messages []Message, tools []ToolSpec) (string, map[string]any, error) {
	base := strings.TrimSuffix(profile.BaseURL, "/")
	if _, _, err := validateBaseURL(base); err != nil {
		return "", nil, err
	}
	switch profile.Format {
	case "openai-chat":
		body := map[string]any{"model": profile.Model, "messages": encodeMessages(profile.Format, messages), "max_completion_tokens": profile.MaxOutputTokens, "stream": profile.Stream}
		if profile.Stream {
			body["stream_options"] = map[string]any{"include_usage": true}
		}
		if profile.ReasoningEffort != "" {
			body["reasoning_effort"] = profile.ReasoningEffort
		}
		if encoded := encodeTools(profile.Format, tools); len(encoded) > 0 {
			body["tools"] = encoded
			body["tool_choice"] = "auto"
		}
		return base + "/chat/completions", body, nil
	case "openai-responses":
		body := map[string]any{"model": profile.Model, "input": encodeMessages(profile.Format, messages), "max_output_tokens": profile.MaxOutputTokens, "stream": profile.Stream}
		if profile.ReasoningEffort != "" {
			body["reasoning"] = map[string]any{"effort": profile.ReasoningEffort}
		}
		if encoded := encodeTools(profile.Format, tools); len(encoded) > 0 {
			body["tools"] = encoded
			body["tool_choice"] = "auto"
		}
		return base + "/responses", body, nil
	case "anthropic":
		var system []string
		for _, m := range messages {
			if m.Role == "system" {
				system = append(system, m.Content)
			}
		}
		turns := encodeAnthropicMessages(messages)
		if len(turns) == 0 {
			return "", nil, ErrInvalid
		}
		body := map[string]any{"model": profile.Model, "system": strings.Join(system, "\n\n"), "messages": turns, "max_tokens": profile.MaxOutputTokens, "stream": profile.Stream}
		if encoded := encodeTools(profile.Format, tools); len(encoded) > 0 {
			body["tools"] = encoded
			body["tool_choice"] = map[string]any{"type": "auto"}
		}
		return base + "/messages", body, nil
	}
	return "", nil, ErrInvalid
}

// providerDetail collapses a provider error body into one bounded line.
func providerDetail(body []byte) string {
	text := strings.Join(strings.Fields(string(body)), " ")
	if len(text) > 400 {
		text = text[:400] + "..."
	}
	return text
}

func classifyStatus(status int) string {
	switch status {
	case 400, 413, 422:
		return "invalid_request"
	case 401, 403:
		return "auth"
	case 402:
		return "quota"
	case 404:
		return "model_not_found"
	case 408, 429:
		return "rate_limit"
	}
	if status >= 500 {
		return "provider_unavailable"
	}
	return "provider_error"
}
func retryAfter(value string) time.Duration {
	if n, err := time.ParseDuration(value + "s"); err == nil && n > 0 && n <= 24*time.Hour {
		return n
	}
	if date, err := http.ParseTime(value); err == nil {
		d := time.Until(date)
		if d > 0 && d <= 24*time.Hour {
			return d
		}
	}
	return 0
}

func parseResponse(format string, raw []byte) (Completion, error) {
	var data map[string]json.RawMessage
	if json.Unmarshal(raw, &data) != nil {
		return Completion{}, &ProviderError{Class: "invalid_response"}
	}
	var out Completion
	out.Usage.Estimated = true
	switch format {
	case "openai-chat":
		var choices []struct {
			Message struct {
				Content   string          `json:"content"`
				ToolCalls json.RawMessage `json:"tool_calls"`
			} `json:"message"`
		}
		_ = json.Unmarshal(data["choices"], &choices)
		if len(choices) > 0 {
			out.Text = choices[0].Message.Content
			out.ToolCalls = parseChatToolCalls(choices[0].Message.ToolCalls)
			out.ToolState = len(out.ToolCalls) > 0
		}
	case "openai-responses":
		_ = json.Unmarshal(data["output_text"], &out.Text)
		if out.Text == "" {
			var output []struct {
				Type    string `json:"type"`
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			}
			_ = json.Unmarshal(data["output"], &output)
			for _, item := range output {
				for _, c := range item.Content {
					out.Text += c.Text
				}
			}
		}
		out.ToolCalls = parseResponsesToolCalls(data["output"])
		out.ToolState = len(out.ToolCalls) > 0
	case "anthropic":
		var content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		_ = json.Unmarshal(data["content"], &content)
		for _, part := range content {
			out.Text += part.Text
		}
		out.ToolCalls = parseAnthropicToolCalls(data["content"])
		out.ToolState = len(out.ToolCalls) > 0
	}
	out.Usage = parseUsage(format, data["usage"])
	if out.Text == "" && !out.ToolState {
		return out, &ProviderError{Class: "invalid_response"}
	}
	return out, nil
}
func parseUsage(format string, raw json.RawMessage) Usage {
	var values map[string]json.RawMessage
	_ = json.Unmarshal(raw, &values)
	read := func(key string) int64 { var n int64; _ = json.Unmarshal(values[key], &n); return n }
	var u Usage
	if format == "anthropic" {
		u.InputTokens = read("input_tokens")
		u.OutputTokens = read("output_tokens")
		u.CacheReadTokens = read("cache_read_input_tokens")
		u.CacheWriteTokens = read("cache_creation_input_tokens")
	} else {
		u.InputTokens = read("prompt_tokens")
		u.OutputTokens = read("completion_tokens")
		if format == "openai-responses" {
			u.InputTokens = read("input_tokens")
			u.OutputTokens = read("output_tokens")
		}
		var detail map[string]json.RawMessage
		_ = json.Unmarshal(values["prompt_tokens_details"], &detail)
		_ = json.Unmarshal(detail["cached_tokens"], &u.CacheReadTokens)
		// DeepSeek native reports the cache share at the top level instead of
		// inside prompt_tokens_details.
		if hit := read("prompt_cache_hit_tokens"); hit > 0 {
			u.CacheReadTokens = hit
		}
		_ = json.Unmarshal(values["input_tokens_details"], &detail)
		_ = json.Unmarshal(detail["cached_tokens"], &u.CacheReadTokens)
		_ = json.Unmarshal(values["output_tokens_details"], &detail)
		_ = json.Unmarshal(detail["reasoning_tokens"], &u.ReasoningTokens)
	}
	u.Estimated = len(raw) == 0 || string(raw) == "null"
	return u
}

func readSSE(reader io.Reader, format string, started time.Time) (Completion, error) {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 64*1024), 2<<20)
	var out Completion
	out.Usage.Estimated = true
	var dataLines []string
	streamCalls := map[int]*streamCall{}
	done := false
	consume := func() {
		if len(dataLines) == 0 {
			return
		}
		payload := strings.Join(dataLines, "\n")
		dataLines = nil
		if payload == "[DONE]" {
			done = true
			return
		}
		var event map[string]json.RawMessage
		if json.Unmarshal([]byte(payload), &event) != nil {
			return
		}
		var kind string
		_ = json.Unmarshal(event["type"], &kind)
		var delta string
		switch format {
		case "openai-chat":
			var choices []struct {
				Delta struct {
					Content   string `json:"content"`
					ToolCalls []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			}
			_ = json.Unmarshal(event["choices"], &choices)
			if len(choices) > 0 {
				delta = choices[0].Delta.Content
				for _, item := range choices[0].Delta.ToolCalls {
					call := streamCalls[item.Index]
					if call == nil {
						call = &streamCall{}
						streamCalls[item.Index] = call
					}
					call.add(item.ID, item.Function.Name, item.Function.Arguments)
					out.ToolState = true
				}
			}
			if len(event["usage"]) > 2 {
				out.Usage = parseUsage(format, event["usage"])
			}
		case "openai-responses":
			if kind == "response.output_text.delta" {
				_ = json.Unmarshal(event["delta"], &delta)
			}
			if kind == "response.completed" {
				var response map[string]json.RawMessage
				_ = json.Unmarshal(event["response"], &response)
				out.Usage = parseUsage(format, response["usage"])
				out.ToolCalls = parseResponsesToolCalls(response["output"])
				out.ToolState = len(out.ToolCalls) > 0
				done = true
			}
		case "anthropic":
			if kind == "message_start" {
				var message map[string]json.RawMessage
				_ = json.Unmarshal(event["message"], &message)
				out.Usage = parseUsage(format, message["usage"])
			}
			if kind == "content_block_start" {
				var block struct {
					Index        int `json:"index"`
					ContentBlock struct {
						Type string `json:"type"`
						ID   string `json:"id"`
						Name string `json:"name"`
					} `json:"content_block"`
				}
				_ = json.Unmarshal([]byte(payload), &block)
				if block.ContentBlock.Type == "tool_use" {
					call := streamCalls[block.Index]
					if call == nil {
						call = &streamCall{}
						streamCalls[block.Index] = call
					}
					call.add(block.ContentBlock.ID, block.ContentBlock.Name, "")
					out.ToolState = true
				}
			}
			if kind == "content_block_delta" {
				var block struct {
					Index int `json:"index"`
					Delta struct {
						Type        string `json:"type"`
						Text        string `json:"text"`
						PartialJSON string `json:"partial_json"`
					} `json:"delta"`
				}
				_ = json.Unmarshal([]byte(payload), &block)
				if block.Delta.Type == "input_json_delta" {
					if call := streamCalls[block.Index]; call != nil {
						call.Args.WriteString(block.Delta.PartialJSON)
					}
				} else {
					delta = block.Delta.Text
				}
			}
			if kind == "message_delta" {
				update := parseUsage(format, event["usage"])
				if update.OutputTokens > 0 {
					out.Usage.OutputTokens = update.OutputTokens
				}
				out.Usage.Estimated = false
			}
			if kind == "message_stop" {
				done = true
			}
		}
		if delta != "" {
			if out.FirstToken == 0 {
				out.FirstToken = time.Since(started)
			}
			out.Text += delta
		}
	}
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			consume()
			continue
		}
		if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimPrefix(strings.TrimPrefix(line, "data:"), " "))
		}
	}
	consume()
	if err := scanner.Err(); err != nil {
		return out, err
	}
	if format != "openai-responses" && len(streamCalls) > 0 {
		out.ToolCalls = buildStreamCalls(streamCalls)
		out.ToolState = len(out.ToolCalls) > 0
	}
	if !done {
		return out, fmt.Errorf("stream ended before completion")
	}
	if out.Text == "" && !out.ToolState {
		return out, fmt.Errorf("stream produced no content")
	}
	return out, nil
}
