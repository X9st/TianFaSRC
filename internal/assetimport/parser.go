package assetimport

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"net/netip"
	"net/url"
	"strings"
)

var ErrInvalid = errors.New("资产导入格式无效")

type Input struct {
	Source  string `json:"source"` // generic or scope_sentry
	Format  string `json:"format"` // json, csv, lines
	Content string `json:"content"`
	DryRun  bool   `json:"dry_run"`
}
type Asset struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
}

func Parse(input Input) ([]Asset, error) {
	if (input.Source != "generic" && input.Source != "scope_sentry") || len(input.Content) == 0 || len(input.Content) > 512<<10 {
		return nil, ErrInvalid
	}
	rows := []map[string]string{}
	switch input.Format {
	case "json":
		var raw any
		if json.Unmarshal([]byte(input.Content), &raw) != nil {
			return nil, ErrInvalid
		}
		if object, ok := raw.(map[string]any); ok {
			if items, exists := object["data"]; exists {
				raw = items
			} else if items, exists := object["items"]; exists {
				raw = items
			} else {
				raw = []any{object}
			}
		}
		items, ok := raw.([]any)
		if !ok || len(items) > 500 {
			return nil, ErrInvalid
		}
		for _, item := range items {
			object, ok := item.(map[string]any)
			if !ok {
				return nil, ErrInvalid
			}
			row := map[string]string{}
			for key, value := range object {
				if text, ok := value.(string); ok {
					row[strings.TrimPrefix(strings.ToLower(strings.TrimSpace(key)), "\ufeff")] = text
				}
			}
			rows = append(rows, row)
		}
	case "csv":
		reader := csv.NewReader(strings.NewReader(input.Content))
		reader.FieldsPerRecord = -1
		header, err := reader.Read()
		if err != nil || len(header) > 50 {
			return nil, ErrInvalid
		}
		for {
			values, err := reader.Read()
			if err == io.EOF {
				break
			}
			if err != nil || len(rows) >= 500 {
				return nil, ErrInvalid
			}
			row := map[string]string{}
			for i, key := range header {
				if i < len(values) {
					row[strings.TrimPrefix(strings.ToLower(strings.TrimSpace(key)), "\ufeff")] = values[i]
				}
			}
			rows = append(rows, row)
		}
	case "lines":
		for _, line := range strings.Split(input.Content, "\n") {
			line = strings.TrimSpace(line)
			if line == "" {
				continue
			}
			if len(rows) >= 500 {
				return nil, ErrInvalid
			}
			rows = append(rows, map[string]string{"value": line})
		}
	default:
		return nil, ErrInvalid
	}
	result, seen := []Asset{}, map[string]bool{}
	for _, row := range rows {
		candidates := []Asset{}
		if input.Source == "generic" {
			kind, value := strings.TrimSpace(row["kind"]), strings.TrimSpace(row["value"])
			if input.Format == "lines" {
				kind = inferKind(value)
			}
			candidates = append(candidates, Asset{kind, value})
		} else {
			for _, field := range []struct{ name, kind string }{{"root_domain", "root_domain"}, {"domain", "root_domain"}, {"subdomain", "subdomain"}, {"host", "subdomain"}, {"ip", "ip"}, {"service", "service"}, {"url", "endpoint"}, {"value", ""}} {
				value := strings.TrimSpace(row[field.name])
				if value == "" {
					continue
				}
				kind := field.kind
				if kind == "" {
					kind = strings.TrimSpace(row["kind"])
					if kind == "" {
						kind = inferKind(value)
					}
				}
				candidates = append(candidates, Asset{kind, value})
			}
			if len(candidates) == 0 && row["kind"] != "" && row["value"] != "" {
				candidates = append(candidates, Asset{strings.TrimSpace(row["kind"]), strings.TrimSpace(row["value"])})
			}
		}
		if len(candidates) == 0 {
			return nil, ErrInvalid
		}
		for _, item := range candidates {
			if !allowedKind(item.Kind) || item.Value == "" || len(item.Value) > 4096 || strings.ContainsAny(item.Value, "\r\n\x00") {
				return nil, ErrInvalid
			}
			if item.Kind == "application" || item.Kind == "endpoint" {
				u, err := url.Parse(item.Value)
				if err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") {
					return nil, ErrInvalid
				}
				u.RawQuery, u.ForceQuery, u.Fragment = "", false, ""
				item.Value = u.String()
			}
			key := item.Kind + "\x00" + strings.ToLower(item.Value)
			if !seen[key] {
				seen[key] = true
				result = append(result, item)
			}
			if len(result) > 500 {
				return nil, ErrInvalid
			}
		}
	}
	if len(result) == 0 {
		return nil, ErrInvalid
	}
	return result, nil
}

func allowedKind(kind string) bool {
	switch kind {
	case "root_domain", "subdomain", "ip", "service", "application", "endpoint":
		return true
	}
	return false
}

func inferKind(value string) string {
	if strings.HasPrefix(value, "http://") || strings.HasPrefix(value, "https://") {
		return "endpoint"
	}
	if _, err := netip.ParseAddr(value); err == nil {
		return "ip"
	}
	if strings.Contains(value, ":") {
		return "service"
	}
	return "subdomain"
}
