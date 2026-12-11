package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// The browser is ours: we launch it with the recording proxy, keep the profile on
// a volume and hand the page to the operator during takeover. A verb that opens,
// attaches, closes or detaches a browser would step outside all of that — the new
// browser would bypass the proxy and the takeover lock — so those four are not
// exposed. Everything else the CLI can do is a page action and passes through.
var deniedVerbs = map[string]string{
	"open":   "浏览器由运行时拉起（代理与接管依赖它），不能自行 open",
	"attach": "不能改接到别的浏览器",
	"close":  "关闭会中断任务与接管，由运行时收尾",
	"detach": "断开会让后续动作落到无人驱动的新页面",
}

// cliVerbs is the allow-list. It is explicit rather than "anything not denied":
// a future CLI release must not silently widen what a model can do to a page.
var cliVerbs = map[string]bool{
	// navigation
	"goto": true, "go-back": true, "go-forward": true, "reload": true,
	// elements
	"click": true, "dblclick": true, "type": true, "fill": true, "drag": true,
	"drop": true, "hover": true, "select": true, "check": true, "uncheck": true,
	// waiting / reading the tree
	"snapshot": true, "find": true,
	// javascript and dialogs
	"eval": true, "dialog-accept": true, "dialog-dismiss": true,
	// keyboard and mouse
	"press": true, "keydown": true, "keyup": true,
	"mousemove": true, "mousedown": true, "mouseup": true, "mousewheel": true,
	// viewport and capture
	"resize": true, "screenshot": true, "pdf": true,
	// tabs
	"tab-list": true, "tab-new": true, "tab-close": true, "tab-select": true,
	// cookies and storage
	"cookie-list": true, "cookie-get": true, "cookie-set": true,
	"cookie-delete": true, "cookie-clear": true, "delete-data": true,
	"localstorage-list": true, "localstorage-get": true, "localstorage-set": true,
	"localstorage-delete": true, "localstorage-clear": true,
	"sessionstorage-list": true, "sessionstorage-get": true,
	"sessionstorage-set": true, "sessionstorage-delete": true,
	"sessionstorage-clear": true,
	"state-save":           true, "state-load": true,
	// emulation
	"set-color-scheme": true, "clear-color-scheme": true,
	"set-reduced-motion": true, "clear-reduced-motion": true,
	"set-forced-colors": true, "clear-forced-colors": true,
	"set-contrast": true, "clear-contrast": true,
	"set-media": true, "clear-media": true,
	// network inspection (the recorded proxy still owns the evidence copy)
	"requests": true, "request": true, "request-headers": true,
	"request-body": true, "response-headers": true, "response-body": true,
	// file transfer
	"upload": true,
}

// fileRoot is the only place a verb may read from or write to. Anything outside
// it is refused: the browser container has no business touching other paths.
var fileRoot = env("TIANFA_BROWSER_FILES_DIR", "/tmp/tianfa-browser/files")

func validateExec(verb string, args []string) error {
	if reason, bad := deniedVerbs[verb]; bad {
		return errors.New(reason)
	}
	if !cliVerbs[verb] {
		return fmt.Errorf("不支持的浏览器命令：%s", verb)
	}
	if len(args) > 8 {
		return errors.New("参数过多（≤8 个）")
	}
	total := 0
	for _, arg := range args {
		total += len(arg)
		if len(arg) > 2048 {
			return errors.New("单个参数过长（≤2048 字节）")
		}
	}
	if total > 8192 {
		return errors.New("参数总长超限（≤8192 字节）")
	}
	return validateFileArgs(verb, args)
}

// validateFileArgs keeps every path argument inside fileRoot. upload may carry
// several files; state-save/state-load take exactly one.
func validateFileArgs(verb string, args []string) error {
	if verb != "upload" && verb != "state-save" && verb != "state-load" {
		return nil
	}
	if len(args) == 0 {
		return nil
	}
	root := filepath.Clean(fileRoot)
	for _, arg := range args {
		// A "." prefix makes a bare name absolute, so Join yields a clean path in
		// the same shape as root on every platform (Windows would otherwise
		// compare "/tmp/x" against "\\tmp\\x").
		path := arg
		if !isAbsPath(path) {
			path = filepath.Join(root, "."+string(os.PathSeparator)+arg)
		}
		clean := filepath.Clean(path)
		if clean != root && !strings.HasPrefix(clean, root+string(os.PathSeparator)) {
			return fmt.Errorf("文件必须在 %s 内：%s", fileRoot, arg)
		}
	}
	return nil
}

// resolveFileArgs rewrites relative paths under fileRoot so the CLI sees a real
// path, and makes sure the root exists.
func resolveFileArgs(verb string, args []string) []string {
	if verb != "upload" && verb != "state-save" && verb != "state-load" {
		return args
	}
	_ = os.MkdirAll(fileRoot, 0o700)
	out := make([]string, len(args))
	for i, arg := range args {
		if !isAbsPath(arg) {
			out[i] = filepath.Join(fileRoot, arg)
			continue
		}
		out[i] = arg
	}
	return out
}

// Exec runs a white-listed verb and returns whatever it printed. Read verbs
// (cookie-list, requests, eval) are where most of the value is: the model gets
// the page's own answer instead of a screenshot it has to interpret.
func (c *playwrightCLI) Exec(ctx context.Context, verb string, args []string) (string, error) {
	if err := c.attach(ctx); err != nil {
		return "", err
	}
	return c.exec(ctx, append([]string{verb}, resolveFileArgs(verb, args)...)...)
}

// isAbsPath treats a leading slash as absolute on every platform: the daemon
// runs on Linux, so "/etc/passwd" is absolute there even when the tests execute
// on Windows, where filepath.IsAbs would call it relative.
func isAbsPath(path string) bool {
	return filepath.IsAbs(path) || strings.HasPrefix(path, "/")
}
