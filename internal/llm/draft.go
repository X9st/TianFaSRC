package llm

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/X9st/TianFaSRC/internal/identity"
)

// DraftScopeEntry is one authorization row the model extracted from the pasted
// text. It is validated by the API layer with the same normalizer the form uses,
// so the model cannot widen a scope with a malformed value.
type DraftScopeEntry struct {
	Effect string `json:"effect"`
	Kind   string `json:"kind"`
	Value  string `json:"value"`
	Ports  []int  `json:"ports,omitempty"`
}

// TaskDraft is the structured prefill returned to the new-task form.
type TaskDraft struct {
	Title       string            `json:"title"`
	Description string            `json:"description"`
	Scope       []DraftScopeEntry `json:"scope"`
	Constraints []string          `json:"constraints"`
	PolicyMode  string            `json:"policy_mode"`
	WorkerLimit int               `json:"worker_limit"`
	Notes       []string          `json:"notes"`
}

const draftPrompt = `你是授权渗透测试平台的任务录入助手。用户会粘贴一段文本：可能是 URL、curl 命令、原始 HTTP 报文、一段需求描述，或它们混在一起。

只输出一个 JSON 对象，不要 markdown 代码块，不要解释：
{"title":"不超过40字的任务标题","description":"整理后的任务简报","scope":[{"effect":"allow","kind":"domain","value":"example.com","ports":[443]}],"constraints":["禁止压测"],"policy_mode":"autonomous","worker_limit":3,"notes":["需要用户确认的点"]}

规则：
- scope 只写文本里明确出现、或从 URL / Host 头可以直接得出的目标（域名、IP、CIDR、url_prefix、service）。拿不准的写进 notes，绝不编造域名，绝不把邮箱、示例域名、文档里的占位地址当目标。
- 文本是 curl 或 HTTP 报文时：从 URL 或 Host 头取目标；Cookie、Authorization、Token 等认证信息写进 description（原文保留），不要放进 scope。
- 用户明确要求的禁止行为（不要压测、不要删数据、不要调用登出接口等）逐条写进 constraints；用户没提就不要发明。
- policy_mode：要求每步确认填 approval；只对高风险动作确认填 graded；其余填 autonomous。
- worker_limit 默认 3，只有用户明确要求并发数时才改，范围 1-10。
- description 保留用户给出的入口、账号、重点业务与怀疑面，按可读的短段落整理，不要写步骤清单，不要输出 goals。
- 用户对测试方法与强度的要求（例如要求发散思维、尝试所有 payload、打组合拳、多挖 0day、深入每个细节）必须原意保留在 description 里，可以润色但不得删减或改弱。
- notes 写给操作员看的补充提醒（例如"文本未给出端口，已按 443 处理"），最多 3 条；没有就留空数组。`

// DraftTask turns free-form intake text into a task prefill.
//
// It deliberately does not open an agent run: the task does not exist yet, and
// agent_runs.task_id is NOT NULL. The call is bounded to one completion and its
// token estimate is recorded as an audit event instead of run usage.
func (s Store) DraftTask(ctx context.Context, orgID, actorID, raw string) (TaskDraft, error) {
	raw = strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(raw); n < 4 || n > 8000 {
		return TaskDraft{}, ErrInvalid
	}
	// A task chain cannot be resolved without a task id (the column is a uuid),
	// and this call happens before the task exists: use the organization chain.
	ids, err := s.GetDefaultChain(ctx, orgID)
	if err != nil {
		return TaskDraft{}, err
	}
	profiles := make([]Profile, 0, len(ids))
	for _, id := range ids {
		profile, err := s.Get(ctx, orgID, id)
		if err != nil {
			return TaskDraft{}, err
		}
		profiles = append(profiles, profile)
	}
	if len(profiles) == 0 {
		return TaskDraft{}, &BlockedError{Reason: "没有可用的模型 Profile；请先在模型页配置默认主备链"}
	}
	if len(profiles) > 3 {
		profiles = profiles[:3]
	}
	messages := []Message{
		{Role: "system", Content: draftPrompt},
		{Role: "user", Content: raw},
	}
	var lastErr error
	for _, profile := range profiles {
		credential, err := s.Credential(ctx, orgID, profile.ID)
		if err != nil {
			lastErr = err
			continue
		}
		completion, err := (HTTPProvider{}).Complete(ctx, profile, credential, messages)
		if err != nil {
			lastErr = err
			slog.Warn("draft: provider failed", "profile", profile.ID, "error", err)
			continue
		}
		draft, err := parseDraft(completion.Text)
		if err != nil {
			// One nudge is cheaper than failing the operator's click: models that
			// wrap the object in prose often comply when told to emit JSON only.
			slog.Warn("draft: unparsable output, retrying", "profile", profile.ID, "chars", len(completion.Text))
			completion, err = (HTTPProvider{}).Complete(ctx, profile, credential, append(append([]Message{}, messages...),
				Message{Role: "assistant", Content: clip(completion.Text, 2000)},
				Message{Role: "user", Content: "上一次输出不是合法 JSON。只输出一个 JSON 对象，不要解释、不要代码块、不要多余文字。"}))
			if err != nil {
				lastErr = err
				continue
			}
			if draft, err = parseDraft(completion.Text); err != nil {
				lastErr = err
				slog.Warn("draft: unparsable output after retry", "profile", profile.ID, "chars", len(completion.Text))
				continue
			}
		}
		s.recordDraft(ctx, orgID, actorID, raw, completion.Text, profile.ID)
		return draft, nil
	}
	if lastErr == nil {
		lastErr = &BlockedError{Reason: "模型没有返回可用的任务草稿"}
	}
	return TaskDraft{}, lastErr
}

// recordDraft keeps an audit trail without storing the operator's raw text.
func (s Store) recordDraft(ctx context.Context, orgID, actorID, raw, completion, profileID string) {
	if s.Pool == nil {
		return
	}
	_, _ = s.Pool.Exec(ctx, `INSERT INTO domain_events(id,organization_id,event_type,payload)
VALUES($1,$2,'task.draft_parsed',$3)`,
		identity.NewID(), orgID, map[string]any{
			"schema_version": 1,
			"data": map[string]any{
				"actor_id": actorID, "profile_id": profileID,
				"input_chars": utf8.RuneCountInString(raw), "output_chars": len(completion),
				"estimated_input_tokens": EstimateTokens(raw),
			},
		})
}

func parseDraft(raw string) (TaskDraft, error) {
	text := strings.TrimSpace(raw)
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimPrefix(text, "```")
	text = strings.TrimSuffix(text, "```")
	text = strings.TrimSpace(text)
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end <= start {
		return TaskDraft{}, ErrInvalid
	}
	var draft TaskDraft
	if err := json.Unmarshal([]byte(text[start:end+1]), &draft); err != nil {
		return TaskDraft{}, ErrInvalid
	}
	if strings.TrimSpace(draft.Description) == "" && len(draft.Scope) == 0 {
		return TaskDraft{}, ErrInvalid
	}
	return sanitizeDraft(draft), nil
}

func sanitizeDraft(draft TaskDraft) TaskDraft {
	draft.Title = clip(strings.TrimSpace(draft.Title), 120)
	draft.Description = clip(strings.TrimSpace(draft.Description), 20000)
	if draft.Title == "" {
		draft.Title = "未命名授权任务"
	}
	switch draft.PolicyMode {
	case "autonomous", "graded", "approval":
	default:
		draft.PolicyMode = "autonomous"
	}
	if draft.WorkerLimit < 1 || draft.WorkerLimit > 10 {
		draft.WorkerLimit = 3
	}
	constraints := make([]string, 0, len(draft.Constraints))
	for _, item := range draft.Constraints {
		if item = clip(strings.TrimSpace(item), 200); item != "" {
			constraints = append(constraints, item)
		}
		if len(constraints) == 10 {
			break
		}
	}
	draft.Constraints = constraints
	notes := make([]string, 0, len(draft.Notes))
	for _, item := range draft.Notes {
		if item = clip(strings.TrimSpace(item), 200); item != "" {
			notes = append(notes, item)
		}
		if len(notes) == 3 {
			break
		}
	}
	draft.Notes = notes
	entries := make([]DraftScopeEntry, 0, len(draft.Scope))
	for _, entry := range draft.Scope {
		entry.Effect = strings.ToLower(strings.TrimSpace(entry.Effect))
		if entry.Effect != "allow" && entry.Effect != "deny" {
			entry.Effect = "allow"
		}
		entry.Kind = strings.ToLower(strings.TrimSpace(entry.Kind))
		entry.Value = strings.TrimSpace(entry.Value)
		if entry.Value == "" {
			continue
		}
		ports := make([]int, 0, len(entry.Ports))
		for _, port := range entry.Ports {
			if port >= 1 && port <= 65535 && len(ports) < 10 {
				ports = append(ports, port)
			}
		}
		entry.Ports = ports
		entries = append(entries, entry)
		if len(entries) == 20 {
			break
		}
	}
	draft.Scope = entries
	return draft
}

func clip(value string, limit int) string {
	if utf8.RuneCountInString(value) <= limit {
		return value
	}
	return string([]rune(value)[:limit])
}
