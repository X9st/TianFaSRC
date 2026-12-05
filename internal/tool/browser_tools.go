package tool

import (
	"context"
	"encoding/json"
	"os"
	"strings"

	"github.com/X9st/TianFaSRC/internal/blob"
	"github.com/X9st/TianFaSRC/internal/browsermcp"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

// browserNames is the native surface exposed when a browser MCP image is
// configured. Schemas are deliberately minimal: Playwright MCP validates the
// real arguments, and a short schema keeps the model's tool prompt small.
func browserNames() []string {
	return []string{"browser.navigate", "browser.snapshot", "browser.click", "browser.type", "browser.press", "browser.wait", "browser.screenshot", "browser.back"}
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
	}
}

func (d Dispatcher) browserCall(ctx context.Context, call Call, toolCallID string) (Result, error) {
	if d.Browser == nil || !d.Browser.Enabled() {
		return Result{}, task.ErrInvalid
	}
	if _, err := d.Browser.Ensure(ctx, call.OrganizationID, call.RunID); err != nil {
		return Result{}, err
	}
	if err := d.Browser.BindToolCall(ctx, call.RunID, toolCallID); err != nil {
		return Result{}, err
	}
	output, err := d.Browser.Call(ctx, call.RunID, call.Name, call.Input)
	if err != nil {
		return Result{}, err
	}
	var parsed struct {
		Text        string   `json:"text"`
		Artifacts   []string `json:"artifacts"`
		ArtifactIDs []string `json:"artifact_ids,omitempty"`
	}
	_ = json.Unmarshal(output, &parsed)
	for _, item := range parsed.Artifacts {
		id, err := d.recordBrowserArtifact(ctx, call, toolCallID, item)
		if err != nil {
			return Result{}, err
		}
		if id != "" {
			parsed.ArtifactIDs = append(parsed.ArtifactIDs, id)
		}
	}
	if len(parsed.ArtifactIDs) > 0 {
		if encoded, err := json.Marshal(parsed); err == nil {
			output = encoded
		}
	}
	summary := strings.TrimSpace(parsed.Text)
	if len(summary) > 300 {
		summary = summary[:300] + "…"
	}
	if summary == "" {
		summary = "浏览器工具 " + call.Name + " 已返回"
	}
	if len(parsed.Artifacts) > 0 {
		summary += "；artifact " + strings.Join(parsed.Artifacts, ", ")
	}
	return Result{Summary: summary, Output: output, ContentType: "application/json"}, nil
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

var _ = browsermcp.Tool{}
