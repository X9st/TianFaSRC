package tool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/X9st/TianFaSRC/internal/task"
)

type contextSearchInput struct {
	Query string `json:"query"`
	Limit int    `json:"limit"`
}

func decodeContextSearch(raw json.RawMessage) (contextSearchInput, error) {
	var value contextSearchInput
	if err := decodeStrict(raw, &value); err != nil {
		return value, task.ErrInvalid
	}
	value.Query = strings.TrimSpace(value.Query)
	if len(value.Query) < 2 || len(value.Query) > 200 {
		return value, task.ErrInvalid
	}
	if value.Limit <= 0 || value.Limit > 20 {
		value.Limit = 5
	}
	return value, nil
}

// searchContext answers the question a folded transcript cannot: "what did I
// actually see earlier". Compaction replaces old tool results with a placeholder,
// so a worker that needs a header value from ten rounds ago has no way back
// without this search.
func (d Dispatcher) searchContext(ctx context.Context, call Call) (Result, error) {
	input, err := decodeContextSearch(call.Input)
	if err != nil {
		return Result{}, err
	}
	rows, err := d.Pool.Query(ctx, `SELECT ordinal,role,content FROM agent_messages
WHERE run_id=$1 AND content ILIKE '%' || $2 || '%'
ORDER BY ordinal DESC LIMIT $3`, call.RunID, input.Query, input.Limit)
	if err != nil {
		return Result{}, err
	}
	defer rows.Close()
	type hit struct {
		Ordinal int    `json:"ordinal"`
		Role    string `json:"role"`
		Excerpt string `json:"excerpt"`
	}
	hits := []hit{}
	for rows.Next() {
		var ordinal int
		var role, content string
		if err := rows.Scan(&ordinal, &role, &content); err != nil {
			return Result{}, err
		}
		if idx := strings.Index(strings.ToLower(content), strings.ToLower(input.Query)); idx >= 0 {
			start := idx - 120
			if start < 0 {
				start = 0
			}
			end := idx + 320
			if end > len(content) {
				end = len(content)
			}
			// Cut on rune boundaries so the excerpt stays valid UTF-8.
			snippet := content[start:end]
			snippet = strings.ToValidUTF8(snippet, "")
			hits = append(hits, hit{Ordinal: ordinal, Role: role, Excerpt: snippet})
		}
	}
	if err := rows.Err(); err != nil {
		return Result{}, err
	}
	if len(hits) == 0 {
		return Result{Summary: "没有找到匹配的上下文片段", Output: []byte("[]"), ContentType: "application/json"}, nil
	}
	out, _ := json.Marshal(hits)
	return Result{Summary: "找到 " + itoa(len(hits)) + " 条上下文片段", Output: out, ContentType: "application/json"}, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	digits := []byte{}
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

var _ = errors.New
