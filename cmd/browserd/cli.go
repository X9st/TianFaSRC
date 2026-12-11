package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/browser"
)

// playwrightCLI drives a page that browserd already launched. The browser keeps
// its proxy flag, profile directory and CDP endpoint; only the agent's
// interactions move to Playwright, where a snapshot costs lines instead of a
// 245 KB OuterHTML dump.
//
// Why not let Playwright launch: the launch flags are what route every request
// through the recording proxy. Handing that over would silently cut the task out
// of Scope enforcement and traffic capture.
type playwrightCLI struct {
	binary   string
	session  string
	cdpURL   string
	attached bool
}

var cliBinary = env("TIANFA_PLAYWRIGHT_CLI", "playwright-cli")

// browserDriver selects how agent actions reach the page. chromedp stays the
// default so switching drivers is an environment variable, never a rebuild.
func browserDriver() string {
	if strings.EqualFold(os.Getenv("TIANFA_BROWSER_DRIVER"), "playwright") {
		return "playwright"
	}
	return "chromedp"
}

func newPlaywrightCLI(sessionName, cdpURL string) *playwrightCLI {
	return &playwrightCLI{binary: cliBinary, session: sessionName, cdpURL: cdpURL}
}

func (c *playwrightCLI) args(extra ...string) []string {
	return append([]string{"-s=" + c.session}, extra...)
}

// exec runs one CLI command. Every command gets its own timeout: a wedged CLI
// must not hold the session's execution lock for the whole run.
func (c *playwrightCLI) exec(ctx context.Context, extra ...string) (string, error) {
	runCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(runCtx, c.binary, c.args(extra...)...)
	cmd.Env = append(os.Environ(), "PLAYWRIGHT_SKIP_BROWSER_DOWNLOAD=1")
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			detail := strings.TrimSpace(string(exit.Stderr))
			if detail == "" {
				// The CLI sometimes reports failures on stdout only.
				detail = strings.TrimSpace(string(out))
			}
			if detail == "" {
				detail = exit.Error()
			}
			return string(out), fmt.Errorf("playwright-cli %s: %s", extra[0], detail)
		}
		return string(out), fmt.Errorf("playwright-cli %s: %w", extra[0], err)
	}
	return string(out), nil
}

// attach binds the CLI session to the browser browserd launched. It is
// idempotent: the CLI reports an existing session and we carry on.
func (c *playwrightCLI) attach(ctx context.Context) error {
	if c.cdpURL == "" {
		return errors.New("浏览器没有暴露调试端口，无法交给 Playwright 驱动")
	}
	if c.attached {
		return nil
	}
	if _, err := c.exec(ctx, "attach", "--cdp="+c.cdpURL); err != nil {
		return err
	}
	c.attached = true
	return nil
}

// Snapshot returns the accessibility tree exactly as the CLI prints it, plus the
// nodes that carry a ref. Callers store the text; the model reads the text.
func (c *playwrightCLI) Snapshot(ctx context.Context) (string, []browser.SnapshotItem, error) {
	if err := c.attach(ctx); err != nil {
		return "", nil, err
	}
	out, err := c.exec(ctx, "snapshot")
	if err != nil {
		return "", nil, err
	}
	return out, parseSnapshotRefs(out), nil
}

func (c *playwrightCLI) Click(ctx context.Context, ref string) error {
	if err := c.attach(ctx); err != nil {
		return err
	}
	_, err := c.exec(ctx, "click", ref)
	return err
}

func (c *playwrightCLI) Fill(ctx context.Context, ref, value string) error {
	if err := c.attach(ctx); err != nil {
		return err
	}
	// No --submit: pressing Enter after every fill submits a multi-field form
	// before the second field is written. The caller clicks the submit control.
	_, err := c.exec(ctx, "fill", ref, value)
	return err
}

func (c *playwrightCLI) Type(ctx context.Context, text string) error {
	if err := c.attach(ctx); err != nil {
		return err
	}
	_, err := c.exec(ctx, "type", text)
	return err
}

func (c *playwrightCLI) Press(ctx context.Context, key string) error {
	if err := c.attach(ctx); err != nil {
		return err
	}
	_, err := c.exec(ctx, "press", key)
	return err
}

func (c *playwrightCLI) Back(ctx context.Context) error {
	if err := c.attach(ctx); err != nil {
		return err
	}
	_, err := c.exec(ctx, "go-back")
	return err
}

func (c *playwrightCLI) Goto(ctx context.Context, url string) error {
	if err := c.attach(ctx); err != nil {
		return err
	}
	_, err := c.exec(ctx, "goto", url)
	return err
}

// close ends the CLI session. Best effort: the browser outlives it.
func (c *playwrightCLI) close() {
	if !c.attached {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _ = c.exec(ctx, "close")
	c.attached = false
}

// refLine matches a snapshot line that carries a ref, e.g.
//
//   - button "Sign in" [ref=e12] [cursor=pointer]:
var refLine = regexp.MustCompile(`^-\s+(\S+)(?:\s+"([^"]*)")?.*?\[ref=([a-z0-9]+)\]`)

// parseSnapshotRefs keeps only the nodes the model can act on. Returning the raw
// YAML as well would double the payload for no gain.
func parseSnapshotRefs(snapshot string) []browser.SnapshotItem {
	var items []browser.SnapshotItem
	for _, line := range strings.Split(snapshot, "\n") {
		match := refLine.FindStringSubmatch(strings.TrimSpace(line))
		if match == nil {
			continue
		}
		items = append(items, browser.SnapshotItem{Ref: match[3], Role: match[1], Name: match[2]})
		if len(items) >= 400 {
			break
		}
	}
	return items
}

// freePort reserves an ephemeral port and hands the number back. Chromium cannot
// publish its own port to us in a way Playwright can discover, so we own the
// choice and pass it as a launch flag.
func freePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

// readDevToolsPort reads the port Chromium wrote to its profile directory. Used
// only as a fallback when the explicit port flag did not take.
func readDevToolsPort(profile string) string {
	raw, err := os.ReadFile(filepath.Join(profile, "DevToolsActivePort"))
	if err != nil {
		return ""
	}
	line := strings.SplitN(strings.TrimSpace(string(raw)), "\n", 2)[0]
	if line == "" {
		return ""
	}
	return "http://127.0.0.1:" + strings.TrimSpace(line)
}
