package finding

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

// Findings are deduplicated by (asset, vulnerability family, location). The
// raw model strings are a poor key: the same IDOR arrives as "IDOR",
// "Broken Object Level Authorization (IDOR)" and "对象级越权", and the same
// location arrives as /gateway/parcels/1002, /gateway/parcels/1003 or
// "GET /gateway/parcels/{id}". Without normalization one root cause became
// three drafts in the P0 run.
//
// This is deliberately coarse: two different problems on the same path and
// family merge into one draft and a reviewer splits them. Losing a duplicate
// is cheaper than forcing a human to merge three identical drafts.

var (
	locationMethodPrefix = regexp.MustCompile(`(?i)^(get|post|put|patch|delete|head|options)\s+`)
	locationUUID         = regexp.MustCompile(`(?i)/[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	locationNumber       = regexp.MustCompile(`/\d+`)
)

// Family exposes vulnerabilityFamily so evaluation tooling groups findings the
// same way the fingerprint does. Two different normalizations would make the
// benchmark disagree with the dedup that produced the findings.
func Family(raw string) string { return vulnerabilityFamily(raw) }

func vulnerabilityFamily(raw string) string {
	value := strings.ToLower(strings.TrimSpace(raw))
	switch {
	case strings.Contains(value, "idor"), strings.Contains(value, "bola"),
		strings.Contains(value, "object level"), strings.Contains(value, "越权"):
		return "idor"
	case strings.Contains(value, "sql"), strings.Contains(value, "注入"):
		return "sqli"
	case strings.Contains(value, "ssrf"), strings.Contains(value, "请求伪造"):
		return "ssrf"
	case strings.Contains(value, "xss"), strings.Contains(value, "跨站脚本"):
		return "xss"
	case strings.Contains(value, "upload"), strings.Contains(value, "上传"):
		return "upload"
	}
	return value
}

// locationURL extracts the address part when the model writes a location with
// commentary attached, e.g. "http://x/y（本次验证 id=30 与 id=31）". Without this,
// three reports of one IDOR produce three fingerprints and three findings.
var locationURL = regexp.MustCompile(`https?://[^\s（(]+`)

func normalizeFindingLocation(raw string) string {
	value := strings.TrimSpace(raw)
	if match := locationURL.FindString(value); match != "" {
		value = match
	} else if idx := strings.IndexAny(value, "（("); idx > 0 {
		value = value[:idx]
	}
	value = locationMethodPrefix.ReplaceAllString(value, "")
	if index := strings.IndexAny(value, "?#"); index >= 0 {
		value = value[:index]
	}
	value = locationUUID.ReplaceAllString(value, "/{id}")
	value = locationNumber.ReplaceAllString(value, "/{id}")
	value = strings.TrimRight(value, "/")
	if value == "" {
		return "/"
	}
	return value
}

func findingFingerprint(orgID, assetKey, vulnerabilityType, location string) string {
	material := orgID + "\x00" + assetKey + "\x00" + vulnerabilityFamily(vulnerabilityType) + "\x00" + normalizeFindingLocation(location)
	sum := sha256.Sum256([]byte(material))
	return "sha256:" + hex.EncodeToString(sum[:])
}
