package tool

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
)

var (
	reISO8601   = regexp.MustCompile(`\b20[0-9]{2}-[01][0-9]-[0-3][0-9][T ][0-2][0-9]:[0-5][0-9]:[0-5][0-9](?:\.[0-9]+)?(?:Z|[+-][0-2][0-9]:?[0-5][0-9])?\b`)
	reUUIDVal   = regexp.MustCompile(`(?i)\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b`)
	reEpochMS   = regexp.MustCompile(`\b1[6-9][0-9]{8}(?:[0-9]{3})?\b`)
	reNonceAttr = regexp.MustCompile(`(?i)(nonce|csrf[_-]?token|authenticity_token|__requestverificationtoken)(["'\s:=]+)([A-Za-z0-9+/=_-]{8,128})`)
	reSpaces    = regexp.MustCompile(`\s+`)

	volatileJSONKeys = map[string]bool{
		"timestamp": true, "ts": true, "time": true, "server_time": true, "servertime": true,
		"created_at": true, "updated_at": true, "responded_at": true, "date": true,
		"request_id": true, "requestid": true, "req_id": true, "trace_id": true, "traceid": true, "span_id": true,
		"nonce": true, "csrf": true, "csrf_token": true, "xsrf_token": true,
		"elapsed": true, "elapsed_ms": true, "cost_ms": true, "took": true, "latency": true,
	}

	ownershipKeys = map[string]bool{
		"id": true, "uid": true, "user_id": true, "userid": true, "owner": true, "owner_id": true, "ownerid": true,
		"account": true, "account_id": true, "accountid": true, "member_id": true, "customer_id": true,
		"tenant_id": true, "tenantid": true, "org_id": true, "orgid": true, "shop_id": true,
		"order_id": true, "orderid": true, "order_no": true, "orderno": true,
		"username": true, "email": true, "phone": true, "mobile": true,
	}
)

// NormalizedBody holds the noise-stripped representation of an HTTP response body.
type NormalizedBody struct {
	IsJSON           bool              `json:"is_json"`
	NormalizedSHA256 string            `json:"normalized_sha256"`
	ShapeSignature   string            `json:"shape_signature,omitempty"`
	OwnershipFields  map[string]string `json:"ownership_fields,omitempty"`
	IsIdempotentAck  bool              `json:"is_idempotent_ack"`
	ByteLength       int               `json:"byte_length"`
}

// ExtractWireBody strips HTTP status/headers if raw is a wire-level HTTP response;
// otherwise returns raw directly.
func ExtractWireBody(raw []byte) []byte {
	if bytes.HasPrefix(raw, []byte("HTTP/1.")) || bytes.HasPrefix(raw, []byte("HTTP/2")) {
		resp, err := http.ReadResponse(bufio.NewReader(bytes.NewReader(raw)), nil)
		if err == nil {
			defer resp.Body.Close()
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
			if readErr == nil {
				return body
			}
		}
	}
	return raw
}

// NormalizeHTTPBody removes volatile timestamps, nonces, request IDs and CSRF
// tokens while extracting structural shape and entity ownership fields.
func NormalizeHTTPBody(raw []byte) NormalizedBody {
	body := bytes.TrimSpace(ExtractWireBody(raw))
	out := NormalizedBody{
		ByteLength:      len(body),
		OwnershipFields: map[string]string{},
	}
	if len(body) == 0 {
		sum := sha256.Sum256(nil)
		out.NormalizedSHA256 = hex.EncodeToString(sum[:])
		return out
	}

	var parsed any
	if (body[0] == '{' || body[0] == '[') && json.Unmarshal(body, &parsed) == nil {
		out.IsJSON = true
		shapes := []string{}
		cleaned := scrubJSONValue("", parsed, &shapes, out.OwnershipFields)
		sort.Strings(shapes)
		shapeSum := sha256.Sum256([]byte(strings.Join(shapes, "|")))
		out.ShapeSignature = hex.EncodeToString(shapeSum[:16])
		canonical, _ := json.Marshal(cleaned)
		normSum := sha256.Sum256(canonical)
		out.NormalizedSHA256 = hex.EncodeToString(normSum[:])
		out.IsIdempotentAck = detectIdempotentAck(parsed, len(out.OwnershipFields))
		return out
	}

	text := string(body)
	text = reNonceAttr.ReplaceAllString(text, "${1}${2}<NONCE>")
	text = reISO8601.ReplaceAllString(text, "<TS>")
	text = reUUIDVal.ReplaceAllString(text, "<UUID>")
	text = reEpochMS.ReplaceAllString(text, "<EPOCH>")
	text = strings.TrimSpace(reSpaces.ReplaceAllString(text, " "))
	sum := sha256.Sum256([]byte(text))
	out.NormalizedSHA256 = hex.EncodeToString(sum[:])
	return out
}

func scrubJSONValue(path string, v any, shapes *[]string, owners map[string]string) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		keys := make([]string, 0, len(val))
		for k := range val {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			lowerKey := strings.ToLower(k)
			nextPath := k
			if path != "" {
				nextPath = path + "." + k
			}
			*shapes = append(*shapes, nextPath)
			if volatileJSONKeys[lowerKey] {
				out[k] = "<VOLATILE>"
				continue
			}
			child := val[k]
			if ownershipKeys[lowerKey] {
				if scalar := scalarString(child); scalar != "" && len(owners) < 24 {
					owners[nextPath] = scalar
				}
			}
			out[k] = scrubJSONValue(nextPath, child, shapes, owners)
		}
		return out
	case []any:
		*shapes = append(*shapes, path+"[]")
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = scrubJSONValue(path+"[]", item, shapes, owners)
		}
		return out
	case string:
		s := reISO8601.ReplaceAllString(val, "<TS>")
		if !strings.HasSuffix(strings.ToLower(path), "id") && !strings.HasSuffix(strings.ToLower(path), "uid") {
			s = reUUIDVal.ReplaceAllString(s, "<UUID>")
		}
		s = reEpochMS.ReplaceAllString(s, "<EPOCH>")
		return s
	default:
		return val
	}
}

func scalarString(v any) string {
	switch val := v.(type) {
	case string:
		return strings.TrimSpace(val)
	case float64:
		b, _ := json.Marshal(val)
		return string(b)
	case bool:
		if val {
			return "true"
		}
		return "false"
	}
	return ""
}

func detectIdempotentAck(parsed any, ownerCount int) bool {
	if ownerCount > 0 {
		return false
	}
	obj, ok := parsed.(map[string]any)
	if !ok || len(obj) == 0 || len(obj) > 5 {
		return false
	}
	for k, v := range obj {
		lk := strings.ToLower(k)
		if lk == "data" || lk == "result" || lk == "body" {
			switch dv := v.(type) {
			case nil, bool:
			case string:
				if dv != "" && dv != "ok" && dv != "success" {
					return false
				}
			case map[string]any:
				if len(dv) > 0 {
					return false
				}
			case []any:
				if len(dv) > 0 {
					return false
				}
			default:
				return false
			}
		}
	}
	_, hasCode := obj["code"]
	_, hasStatus := obj["status"]
	_, hasSuccess := obj["success"]
	return hasCode || hasStatus || hasSuccess
}

// SharedOwnershipFields returns field paths whose non-empty scalar ownership
// values in baseline also appear identically in probe.
func SharedOwnershipFields(baseline, probe NormalizedBody) []string {
	if len(baseline.OwnershipFields) == 0 || len(probe.OwnershipFields) == 0 {
		return nil
	}
	matched := []string{}
	for k, baseVal := range baseline.OwnershipFields {
		if baseVal == "" || baseVal == "0" || baseVal == "false" || baseVal == "null" {
			continue
		}
		if probeVal, ok := probe.OwnershipFields[k]; ok && probeVal == baseVal {
			matched = append(matched, k)
		}
	}
	sort.Strings(matched)
	return matched
}
