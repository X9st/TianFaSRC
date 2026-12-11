package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/browser"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

// browserNames is the native surface exposed when a browser MCP image is
// configured. Schemas are deliberately minimal: Playwright MCP validates the
// real arguments, and a short schema keeps the model's tool prompt small.
func browserNames() []string {
	return []string{"browser.navigate", "browser.snapshot", "browser.click", "browser.type", "browser.press", "browser.wait", "browser.screenshot", "browser.back", "browser.exec", "browser.upload", "browser.session-export"}
}

func browserSpecs() []Spec {
	str := func(description string) map[string]any {
		return map[string]any{"type": "string", "description": description}
	}
	return []Spec{
		{Name: "browser.navigate", Description: "在受控 Chromium 中打开一个已授权 URL；流量经任务代理录制。", Schema: objectSchema([]string{"url"}, map[string]any{"url": str("完整 URL")})},
		{Name: "browser.snapshot", Description: "返回当前页面的可访问性树（JS 渲染后的 DOM 文本）。", Schema: objectSchema(nil, map[string]any{})},
		{Name: "browser.click", Description: "点击快照中的元素；target 用快照里的 ref（如 e12）。", Schema: objectSchema([]string{"target"}, map[string]any{"target": str("快照 ref 或 CSS 选择器"), "element": str("元素的人类可读描述")})},
		{Name: "browser.type", Description: "向输入框填入文本；target 用快照里的 ref。", Schema: objectSchema([]string{"target", "text"}, map[string]any{"target": str("快照 ref 或 CSS 选择器"), "text": str("要填入的文本"), "element": str("元素的人类可读描述")})},
		{Name: "browser.press", Description: "按下键盘按键，例如 Enter。", Schema: objectSchema([]string{"key"}, map[string]any{"key": str("按键名")})},
		{Name: "browser.wait", Description: "等待文本出现或固定时间。", Schema: objectSchema(nil, map[string]any{"time": map[string]any{"type": "number", "description": "秒"}, "text": str("等待出现的文本")})},
		{Name: "browser.screenshot", Description: "截图并保存为 artifact，返回路径与 SHA-256。", Schema: objectSchema(nil, map[string]any{"target": str("元素 ref，可选")})},
		{Name: "browser.back", Description: "返回上一页。", Schema: objectSchema(nil, map[string]any{})},
		{Name: "browser.session-export", Description: "把当前页面的 Cookie（含 HttpOnly）与 localStorage 令牌存成本任务的 HTTP 身份，之后 http.exchange 用 auth_profile_id 复用登录态。", Schema: objectSchema([]string{"name"}, map[string]any{
			"name":            str("身份名称，如 admin"),
			"auth_profile_id": str("可选：从哪个已存在的浏览器会话导出"),
			"token_key":       str("可选：localStorage 里存 Bearer 令牌的键名，如 token"),
			"header_name":     str("可选：令牌放哪个头，默认 Authorization"),
		})},
		{Name: "browser.upload", Description: "把文件传进浏览器容器（≤2MiB），随后 browser.exec 的 upload 命令可引用该文件名。", Schema: objectSchema([]string{"name", "content_base64"}, map[string]any{
			"name":           str("文件名，只允许字母数字和 . _ -"),
			"content_base64": str("文件内容的 base64"),
		})},
		{Name: "browser.exec", Description: "执行任意 Playwright CLI 命令：select/check/upload/hover/dblclick/eval/cookie-*/localstorage-*/requests/pdf/tabs 等。查 browser.snapshot 之外的页面能力都走它。", Schema: objectSchema([]string{"verb", "args"}, map[string]any{
			"verb": str("CLI 命令名，如 select、check、upload、eval、requests"),
			"args": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "按 CLI 顺序传参，如 [\"e12\",\"北京\"]"},
		})},
	}
}

func (d Dispatcher) browserCall(ctx context.Context, call Call, toolCallID string) (Result, error) {
	// One browser. These tools used to go to a per-run Playwright MCP container,
	// which meant the task had two browsers with different proxy, recorder and
	// takeover behaviour. Routing them through browserd makes the tool name a
	// naming choice, not a second implementation.
	if call.Name == "browser.session-export" {
		return d.exportBrowserSession(ctx, call, toolCallID)
	}
	if call.Name == "browser.upload" {
		return d.uploadBrowserFile(ctx, call, toolCallID)
	}
	input, err := translateBrowserTool(call)
	if err != nil {
		return Result{}, err
	}
	return d.runBrowserRequest(ctx, call, toolCallID, input)
}

// translateBrowserTool maps a fine-grained tool call onto the browser request
// shape. An empty URL means "act on the page as it is": re-navigating on every
// click would throw away the page state and the refs the model just read.
func translateBrowserTool(call Call) (browserInput, error) {
	var args struct {
		URL    string `json:"url"`
		Target string `json:"target"`
		// Element is the model's own description of the target. It is metadata
		// for the operator, not something the browser needs, but strict decoding
		// rejects unknown fields, so it has to be declared.
		Element string   `json:"element"`
		Text    string   `json:"text"`
		Key     string   `json:"key"`
		Time    int      `json:"time"`
		Verb    string   `json:"verb"`
		Args    []string `json:"args"`
	}
	if err := decodeStrict(call.Input, &args); err != nil {
		return browserInput{}, err
	}
	target := func() (browser.Action, error) {
		if strings.TrimSpace(args.Target) == "" {
			return browser.Action{}, task.ErrInvalid
		}
		if refPattern.MatchString(args.Target) {
			return browser.Action{Ref: args.Target}, nil
		}
		return browser.Action{Selector: args.Target}, nil
	}

	switch call.Name {
	case "browser.navigate":
		if args.URL == "" {
			return browserInput{}, task.ErrInvalid
		}
		return browserInput{URL: args.URL}, nil
	case "browser.snapshot":
		return browserInput{Actions: []browser.Action{{Type: "snapshot"}}}, nil
	case "browser.screenshot":
		return browserInput{Actions: []browser.Action{{Type: "screenshot"}}}, nil
	case "browser.back":
		return browserInput{Actions: []browser.Action{{Type: "back"}}}, nil
	case "browser.exec":
		if strings.TrimSpace(args.Verb) == "" {
			return browserInput{}, task.ErrInvalid
		}
		return browserInput{Actions: []browser.Action{{Type: "exec", Exec: args.Verb, Args: args.Args}}}, nil
	case "browser.click":
		action, err := target()
		if err != nil {
			return browserInput{}, err
		}
		action.Type = "click"
		return browserInput{Actions: []browser.Action{action, {Type: "snapshot"}}}, nil
	case "browser.type":
		action, err := target()
		if err != nil {
			return browserInput{}, err
		}
		action.Type = "fill"
		action.Value = args.Text
		return browserInput{Actions: []browser.Action{action}}, nil
	case "browser.press":
		if args.Key == "" {
			return browserInput{}, task.ErrInvalid
		}
		return browserInput{Actions: []browser.Action{{Type: "press", Value: args.Key}}}, nil
	case "browser.wait":
		// A bare sleep has nothing to wait on; a selector waits for the element,
		// plain text waits for it to appear in the page.
		selector := strings.TrimSpace(args.Target)
		text := strings.TrimSpace(args.Text)
		if selector == "" && text == "" {
			return browserInput{}, nil
		}
		return browserInput{Actions: []browser.Action{{Type: "wait", Selector: selector, Value: text}}}, nil
	}
	return browserInput{}, task.ErrInvalid
}

// recordBrowserArtifact stores a screenshot in the blob store and records it as
// evidence, so finding.report can bind it by artifact_ids.
func (d Dispatcher) recordBrowserArtifact(ctx context.Context, call Call, toolCallID, item string) (string, error) {
	path := item
	if index := strings.Index(path, "#sha256="); index >= 0 {
		path = path[:index]
	}
	if !strings.HasPrefix(path, d.DataDir) {
		return "", task.ErrInvalid
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	store := blob.Store{Root: d.DataDir}
	sum, err := store.Put(ctx, raw)
	if err != nil {
		return "", err
	}
	id := identity.NewID()
	meta, _ := json.Marshal(map[string]any{"path": path, "source": "browser.screenshot"})
	tx, err := d.Pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `INSERT INTO blobs(sha256,size_bytes,evidence_refs) VALUES($1,$2,1) ON CONFLICT(sha256) DO UPDATE SET evidence_refs=blobs.evidence_refs+1,orphaned_at=NULL`, sum, len(raw)); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO evidence_artifacts(id,organization_id,task_id,tool_call_id,kind,media_type,size_bytes,sha256,metadata,captured_at,created_by) VALUES($1,$2,$3,$4,'file','image/png',$5,$6,$7,now(),$8)`, id, call.OrganizationID, call.TaskID, toolCallID, len(raw), sum, meta, call.ActorID); err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return id, nil
}

// uploadBrowserFile hands the bytes to the browser daemon, which owns the only
// writable directory the page can read from. The file name is returned so the
// next call can say browser.exec{verb:"upload", args:["<name>"]}.
func (d Dispatcher) uploadBrowserFile(ctx context.Context, call Call, toolCallID string) (Result, error) {
	var input struct {
		Name          string `json:"name"`
		ContentBase64 string `json:"content_base64"`
	}
	if err := decodeStrict(call.Input, &input); err != nil {
		return Result{}, err
	}
	if d.BrowserSocket == "" {
		return Result{}, task.ErrInvalid
	}
	body, _ := json.Marshal(browser.UploadRequest{Name: input.Name, ContentBase64: input.ContentBase64})
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "unix", d.BrowserSocket)
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 60 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://browserd/files", bytes.NewReader(body))
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	var result browser.UploadResult
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return Result{}, err
	}
	if result.Error != "" {
		return Result{}, errors.New(result.Error)
	}
	return Result{
		Summary:     "文件已放进浏览器容器：" + result.Name + "（" + strconv.Itoa(result.Bytes) + " 字节）",
		Output:      mustJSON(map[string]any{"name": result.Name, "bytes": result.Bytes, "next": "browser.exec upload " + result.Name}),
		ContentType: "application/json",
	}, nil
}
