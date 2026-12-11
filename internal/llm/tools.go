package llm

import (
	"encoding/json"
	"sort"
	"strings"
)

// ToolSpec is the provider-neutral description of one callable tool. Schema is
// a JSON Schema object; providers that expect input_schema/parameters get it
// under their own key.
type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Schema      json.RawMessage `json:"schema"`
}

// ToolCall is one model-requested invocation. Arguments stays raw so the
// dispatcher can validate it against the tool's own schema/decoder.
type ToolCall struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

// encodeMessages renders the normalized conversation into the wire shape of a
// provider. Tool calls/results are provider-specific; plain messages are not.
func encodeMessages(format string, messages []Message) any {
	switch format {
	case "anthropic":
		return encodeAnthropicMessages(messages)
	case "openai-responses":
		return encodeResponsesInput(messages)
	default:
		return encodeChatMessages(messages)
	}
}

func encodeChatMessages(messages []Message) []map[string]any {
	out := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		if m.Role == "tool" {
			out = append(out, map[string]any{"role": "tool", "tool_call_id": m.ToolCallID, "content": m.Content})
			continue
		}
		item := map[string]any{"role": m.Role}
		switch {
		case m.Content != "":
			item["content"] = m.Content
		case len(m.ToolCalls) > 0:
			item["content"] = nil
		default:
			item["content"] = ""
		}
		if len(m.ToolCalls) > 0 {
			calls := make([]map[string]any, 0, len(m.ToolCalls))
			for _, call := range m.ToolCalls {
				calls = append(calls, map[string]any{
					"id": call.ID, "type": "function",
					"function": map[string]any{"name": WireToolName(call.Name), "arguments": string(call.Arguments)},
				})
			}
			item["tool_calls"] = calls
		}
		out = append(out, item)
	}
	return out
}

func encodeResponsesInput(messages []Message) []map[string]any {
	out := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		switch m.Role {
		case "tool":
			out = append(out, map[string]any{"type": "function_call_output", "call_id": m.ToolCallID, "output": m.Content})
		case "assistant":
			if m.Content != "" {
				out = append(out, map[string]any{"role": "assistant", "content": m.Content})
			}
			for _, call := range m.ToolCalls {
				out = append(out, map[string]any{"type": "function_call", "call_id": call.ID, "name": WireToolName(call.Name), "arguments": string(call.Arguments)})
			}
		default:
			out = append(out, map[string]any{"role": m.Role, "content": m.Content})
		}
	}
	return out
}

// encodeAnthropicMessages merges adjacent same-role turns into content-block
// arrays, because Anthropic rejects consecutive same-role messages and expects
// tool_result blocks inside a user turn.
func encodeAnthropicMessages(messages []Message) []map[string]any {
	out := make([]map[string]any, 0, len(messages))
	appendTurn := func(role string, blocks []map[string]any) {
		if len(blocks) == 0 {
			return
		}
		if len(out) > 0 && out[len(out)-1]["role"] == role {
			existing, _ := out[len(out)-1]["content"].([]map[string]any)
			out[len(out)-1]["content"] = append(existing, blocks...)
			return
		}
		out = append(out, map[string]any{"role": role, "content": blocks})
	}
	for _, m := range messages {
		if m.Role == "system" {
			continue
		}
		if m.Role == "tool" {
			appendTurn("user", []map[string]any{{"type": "tool_result", "tool_use_id": m.ToolCallID, "content": m.Content}})
			continue
		}
		blocks := make([]map[string]any, 0, 1+len(m.ToolCalls))
		if m.Content != "" {
			blocks = append(blocks, map[string]any{"type": "text", "text": m.Content})
		}
		for _, call := range m.ToolCalls {
			var input any
			if len(call.Arguments) > 0 {
				_ = json.Unmarshal(call.Arguments, &input)
			}
			if input == nil {
				input = map[string]any{}
			}
			blocks = append(blocks, map[string]any{"type": "tool_use", "id": call.ID, "name": WireToolName(call.Name), "input": input})
		}
		if len(blocks) == 0 {
			blocks = append(blocks, map[string]any{"type": "text", "text": ""})
		}
		role := m.Role
		if role != "assistant" {
			role = "user"
		}
		appendTurn(role, blocks)
	}
	return out
}

// WireToolName maps an internal tool name to the restricted alphabet that
// OpenAI-compatible (and Anthropic) endpoints accept: ^[a-zA-Z0-9_-]+$.
// Internal names use dots (graph.overview); MCP names already use "__", so any
// other rune collapses to "__" and the mapping stays readable in transcripts.
func WireToolName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteString("__")
		}
	}
	if b.Len() == 0 {
		return "tool"
	}
	return b.String()
}

// DecodeToolNames rewrites provider-returned wire names back to the internal
// names of the current tool set. Unknown names are left untouched so the
// dispatcher can reject them explicitly instead of silently remapping.
func DecodeToolNames(calls []ToolCall, tools []ToolSpec) {
	if len(calls) == 0 || len(tools) == 0 {
		return
	}
	reverse := make(map[string]string, len(tools))
	for _, spec := range tools {
		reverse[WireToolName(spec.Name)] = spec.Name
	}
	for i := range calls {
		if original, ok := reverse[calls[i].Name]; ok {
			calls[i].Name = original
		}
	}
}

// WireToolNames returns the encoded names in spec order. It is used by tests
// and by callers that need to reason about wire-level uniqueness.
func WireToolNames(tools []ToolSpec) []string {
	out := make([]string, 0, len(tools))
	for _, spec := range tools {
		out = append(out, WireToolName(spec.Name))
	}
	return out
}

func encodeTools(format string, tools []ToolSpec) []map[string]any {
	if len(tools) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(tools))
	for _, spec := range tools {
		var schema any
		if len(spec.Schema) > 0 {
			_ = json.Unmarshal(spec.Schema, &schema)
		}
		if schema == nil {
			schema = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		name := WireToolName(spec.Name)
		switch format {
		case "anthropic":
			out = append(out, map[string]any{"name": name, "description": spec.Description, "input_schema": schema})
		case "openai-responses":
			out = append(out, map[string]any{"type": "function", "name": name, "description": spec.Description, "parameters": schema})
		default:
			out = append(out, map[string]any{"type": "function", "function": map[string]any{"name": name, "description": spec.Description, "parameters": schema}})
		}
	}
	return out
}

func parseToolArguments(raw string) json.RawMessage {
	text := strings.TrimSpace(raw)
	if text == "" || !json.Valid([]byte(text)) {
		return json.RawMessage(`{}`)
	}
	// Some providers serialize arguments as a JSON string rather than an object.
	if strings.HasPrefix(text, `"`) {
		var inner string
		if json.Unmarshal([]byte(text), &inner) == nil && json.Valid([]byte(inner)) {
			return json.RawMessage(inner)
		}
	}
	return json.RawMessage(text)
}

func parseChatToolCalls(raw json.RawMessage) []ToolCall {
	var items []struct {
		ID       string `json:"id"`
		Function struct {
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
		} `json:"function"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &items) != nil {
		return nil
	}
	calls := make([]ToolCall, 0, len(items))
	for i, item := range items {
		if strings.TrimSpace(item.Function.Name) == "" {
			continue
		}
		id := item.ID
		if id == "" {
			id = "call_" + itoa(i)
		}
		calls = append(calls, ToolCall{ID: id, Name: item.Function.Name, Arguments: parseToolArguments(item.Function.Arguments)})
	}
	return calls
}

func parseAnthropicToolCalls(raw json.RawMessage) []ToolCall {
	var blocks []struct {
		Type  string          `json:"type"`
		ID    string          `json:"id"`
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &blocks) != nil {
		return nil
	}
	calls := make([]ToolCall, 0)
	for _, block := range blocks {
		if block.Type != "tool_use" || strings.TrimSpace(block.Name) == "" {
			continue
		}
		args := block.Input
		if len(args) == 0 || !json.Valid(args) {
			args = json.RawMessage(`{}`)
		}
		calls = append(calls, ToolCall{ID: block.ID, Name: block.Name, Arguments: args})
	}
	return calls
}

func parseResponsesToolCalls(raw json.RawMessage) []ToolCall {
	var items []struct {
		Type      string `json:"type"`
		ID        string `json:"id"`
		CallID    string `json:"call_id"`
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	}
	if len(raw) == 0 || json.Unmarshal(raw, &items) != nil {
		return nil
	}
	calls := make([]ToolCall, 0)
	for i, item := range items {
		if item.Type != "function_call" || strings.TrimSpace(item.Name) == "" {
			continue
		}
		id := item.CallID
		if id == "" {
			id = item.ID
		}
		if id == "" {
			id = "call_" + itoa(i)
		}
		calls = append(calls, ToolCall{ID: id, Name: item.Name, Arguments: parseToolArguments(item.Arguments)})
	}
	return calls
}

// streamCall accumulates partial tool-call fragments from SSE deltas.
type streamCall struct {
	ID   string
	Name string
	Args strings.Builder
}

func (s *streamCall) add(id, name, args string) {
	if id != "" {
		s.ID = id
	}
	if name != "" {
		s.Name = name
	}
	if args != "" {
		s.Args.WriteString(args)
	}
}

func buildStreamCalls(calls map[int]*streamCall) []ToolCall {
	indexes := make([]int, 0, len(calls))
	for index := range calls {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	out := make([]ToolCall, 0, len(indexes))
	for _, index := range indexes {
		call := calls[index]
		if call == nil || strings.TrimSpace(call.Name) == "" {
			continue
		}
		id := call.ID
		if id == "" {
			id = "call_" + itoa(index)
		}
		out = append(out, ToolCall{ID: id, Name: call.Name, Arguments: parseToolArguments(call.Args.String())})
	}
	return out
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var buf [12]byte
	pos := len(buf)
	for value > 0 {
		pos--
		buf[pos] = byte('0' + value%10)
		value /= 10
	}
	return string(buf[pos:])
}
