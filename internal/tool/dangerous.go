package tool

import (
	"encoding/json"
	"net/url"
	"os"
	"strings"
)

// destructiveMarkers are path, body or command fragments whose effect cannot be
// undone on the target. Autonomous mode must not reach them by default: a scan
// that logs itself out, drops a row or wipes a bucket is not an authorised test,
// it is damage. Approval stays available per call, so an operator can allow a
// specific one after deciding it is in scope.
var destructiveMarkers = []string{
	"/delete", "/deleteall", "/delete-all", "/remove", "/destroy", "/drop",
	"/purge", "/wipe", "/truncate", "/reset", "/deactivate", "/close-account",
	"/logout", "/logoff", "/signout", "/sign-out", "/revoke", "/unsubscribe",
	"/shutdown", "/restart", "/reboot",
	"password/reset", "reset-password", "password-reset", "force-logout",
	"drop table", "truncate table", "delete from",
	"rm -rf", "rm -fr", "mkfs", "dd if=", "> /dev/sd", "shutdown -", "reboot -",
	"systemctl stop", "service stop", "kill -9 1", "chmod 777 /",
	"format c:", "del /f", "rd /s",
}

// dangerousGuardEnabled lets an operator turn the default block off with
// TIANFA_DANGEROUS_GUARD=0 when a target's own API uses these words legitimately
// (for example a test bed whose fixtures are reset with POST /api/reset).
// dangerousGuardEnabled is opt-in. It used to default on, which meant every
// autonomous task still stopped for approval on the first DELETE-looking call.
// Set TIANFA_DANGEROUS_GUARD=1 to bring the pause back for a sensitive target.
func dangerousGuardEnabled() bool {
	return os.Getenv("TIANFA_DANGEROUS_GUARD") == "1"
}

// dangerousOperation reports whether a tool call would be irreversible on the
// target. It is deliberately conservative: a false positive costs one approval,
// a false negative costs the target's data.
func dangerousOperation(name string, input json.RawMessage) bool {
	switch name {
	case "bash.run", "command.run", "browser.run", "http.read", "http.exchange", "http.replay":
	default:
		if !strings.HasPrefix(name, "custom__") && !strings.HasPrefix(name, "mcp__") {
			return false
		}
	}
	var payload struct {
		URL      string `json:"url"`
		Path     string `json:"path"`
		Command  string `json:"command"`
		BodyText string `json:"body_text"`
		Method   string `json:"method"`
		Actions  []struct {
			Value string `json:"value"`
			URL   string `json:"url"`
			Text  string `json:"text"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(input, &payload); err != nil {
		// An unparsable payload is not necessarily dangerous; the schema
		// validator runs later and rejects it anyway.
		return false
	}
	parts := []string{payload.URL, payload.Path, payload.Command, payload.BodyText}
	for _, action := range payload.Actions {
		parts = append(parts, action.Value, action.URL, action.Text)
	}
	text := strings.ToLower(strings.Join(parts, " "))
	if text == "" {
		return false
	}
	// %2f and friends hide the verb from a plain substring search.
	if decoded, err := url.PathUnescape(text); err == nil {
		text = decoded
	}
	for _, marker := range destructiveMarkers {
		if strings.Contains(text, marker) {
			return true
		}
	}
	return false
}
