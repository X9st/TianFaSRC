package experience

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

// Entry is a transferable method learned from a finished finding. It stores
// conditions and steps only — never targets, credentials or session bodies.
type Entry struct {
	ID               string    `json:"id"`
	Revision         int       `json:"revision"`
	Title            string    `json:"title"`
	Tags             []string  `json:"tags"`
	Prerequisites    string    `json:"prerequisites"`
	Steps            []string  `json:"steps"`
	SuccessCondition string    `json:"success_condition"`
	FailureCondition string    `json:"failure_condition"`
	AuthContext      string    `json:"auth_context"`
	Scope            string    `json:"scope"`
	SourceTaskID     string    `json:"source_task_id"`
	SourceFindingID  string    `json:"source_finding_id,omitempty"`
	SourceVersion    int64     `json:"source_version,omitempty"`
	SourceKind       string    `json:"source_kind"`
	MethodKey        string    `json:"method_key"`
	EvidenceIDs      []string  `json:"evidence_ids"`
	State            string    `json:"state"`
	ValidationNote   string    `json:"validation_note"`
	ExpiresAt        time.Time `json:"expires_at"`
	CreatedAt        time.Time `json:"created_at"`
	UpdatedAt        time.Time `json:"updated_at"`
	Helpful          int       `json:"helpful"`
	Contradicted     int       `json:"contradicted"`
}

type Use struct {
	ID                string     `json:"id"`
	TaskID            string     `json:"task_id"`
	IntentID          string     `json:"intent_id"`
	EntryID           string     `json:"entry_id"`
	EntryRevision     int        `json:"entry_revision"`
	ApplicabilityFact string     `json:"applicability_fact_id"`
	Plan              string     `json:"plan"`
	Outcome           string     `json:"outcome"`
	ResultEvidenceIDs []string   `json:"result_evidence_ids"`
	ResultRoles       string     `json:"result_roles"`
	Feedback          string     `json:"feedback"`
	AdoptedAt         time.Time  `json:"adopted_at"`
	FinishedAt        *time.Time `json:"finished_at,omitempty"`
}

type Store struct {
	Pool *pgxpool.Pool
}

var secretPattern = regexp.MustCompile(`(?i)(https?://|\b\d{1,3}(?:\.\d{1,3}){3}\b|\b(?:bearer|basic)\s+[\w+/=-]{8,}|["']?(?:password|passwd|cookie|authorization|access[_-]?key|api[_-]?key|token|口令|密码)["']?\s*[:=：]\s*["']?[^\s"'<{$]|-----BEGIN|\b[A-Za-z0-9+/=_-]{40,}\b)`)

// clipRunes cuts on rune boundaries: slicing bytes would split a multi-byte
// Chinese character and Postgres rejects the resulting invalid UTF-8.
func clipRunes(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "…"
}

func safeText(value string, max int, label string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" || len(value) > max {
		return "", fmt.Errorf("%w: %s 长度无效", task.ErrInvalid, label)
	}
	if secretPattern.MatchString(value) {
		return "", fmt.Errorf("%w: %s 只能保存可迁移方法，用占位符替代地址、凭据和会话正文", task.ErrInvalid, label)
	}
	return value, nil
}

// termPattern keeps one compiled expression; Go's regexp does not accept \u
// escapes, Han characters must be written as a Unicode class.
var termPattern = regexp.MustCompile(`[a-z][a-z0-9_.-]{2,30}|[\p{Han}]{2,8}`)

func terms(text string) []string {
	stop := map[string]bool{"http": true, "https": true, "www": true, "任务": true, "测试": true, "验证": true, "安全": true}
	seen := map[string]bool{}
	out := []string{}
	for _, word := range termPattern.FindAllString(strings.ToLower(text), -1) {
		if stop[word] || seen[word] {
			continue
		}
		seen[word] = true
		out = append(out, word)
		if len(out) >= 64 {
			break
		}
	}
	return out
}

// Propose records a candidate experience from a confirmed finding. It is
// idempotent per (task, method_key) and refuses text that leaks targets or
// credentials.
func (s Store) Propose(ctx context.Context, orgID, taskID, findingID string) (Entry, error) {
	var title, vulnType, preconditions, observed, status, sourceIntent, reviewState string
	var steps []byte
	var evidenceVersion int64
	err := s.Pool.QueryRow(ctx, `SELECT title,vulnerability_type,preconditions,observed_result,status,
COALESCE(source_intent_id::text,''),evidence_version,reproduction_steps,review_state
FROM findings WHERE id=$1 AND task_id=$2 AND organization_id=$3`,
		findingID, taskID, orgID).Scan(&title, &vulnType, &preconditions, &observed, &status, &sourceIntent, &evidenceVersion, &steps, &reviewState)
	if errors.Is(err, pgx.ErrNoRows) {
		return Entry{}, task.ErrNotFound
	}
	if err != nil {
		return Entry{}, err
	}
	if status != "confirmed" {
		return Entry{}, fmt.Errorf("%w: 只有已确认漏洞才能沉淀经验", task.ErrConflict)
	}
	var stepList []string
	_ = json.Unmarshal(steps, &stepList)
	cleanTitle, err := safeText(title, 120, "标题")
	if err != nil {
		return Entry{}, err
	}
	cleanSteps := []string{}
	for _, step := range stepList {
		value, err := safeText(step, 500, "步骤")
		if err != nil {
			continue
		}
		cleanSteps = append(cleanSteps, value)
		if len(cleanSteps) >= 8 {
			break
		}
	}
	if len(cleanSteps) < 2 {
		return Entry{}, fmt.Errorf("%w: 经验至少需要两步可迁移方法", task.ErrInvalid)
	}
	pre, _ := safeText(preconditions, 600, "前提")
	if pre == "" {
		pre = "目标具备与来源任务相同的业务前提"
	}
	success, _ := safeText(observed, 600, "成功条件")
	if success == "" {
		success = "取得与来源任务一致的观察差异"
	}

	authContext := "any"
	var caps int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM task_capabilities WHERE task_id=$1 AND kind='identity' AND state='active'`, taskID).Scan(&caps); err == nil && caps > 0 {
		authContext = "authenticated"
	}

	entryID := identity.NewID()
	methodKey := fmt.Sprintf("worker:%s:%d", findingID, evidenceVersion)
	initialState := "candidate"
	if reviewState == "verified" {
		initialState = "ready"
	}
	var item Entry
	err = s.Pool.QueryRow(ctx, `INSERT INTO experience_entries
(id,organization_id,title,tags,prerequisites,steps,success_condition,failure_condition,auth_context,scope,
 source_task_id,source_intent_id,source_finding_id,source_version,source_kind,method_key,evidence_ids,state)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,'application',$10,$11,$12,$13,'worker',$14,$15,$16)
ON CONFLICT(organization_id,source_task_id,method_key) DO NOTHING
RETURNING id,revision,title,tags,prerequisites,steps,success_condition,failure_condition,auth_context,scope,
 source_task_id,COALESCE(source_finding_id::text,''),COALESCE(source_version,0),source_kind,method_key,evidence_ids,state,expires_at,created_at,updated_at`,
		entryID, orgID, cleanTitle, terms(vulnType+" "+title), pre, cleanSteps, success,
		"同一观察不再成立，或前置条件无法满足", authContext, taskID, nullUUID(sourceIntent), findingID,
		evidenceVersion, methodKey, []string{findingID}, initialState).Scan(
		&item.ID, &item.Revision, &item.Title, &item.Tags, &item.Prerequisites, &item.Steps,
		&item.SuccessCondition, &item.FailureCondition, &item.AuthContext, &item.Scope,
		&item.SourceTaskID, &item.SourceFindingID, &item.SourceVersion, &item.SourceKind,
		&item.MethodKey, &item.EvidenceIDs, &item.State, &item.ExpiresAt, &item.CreatedAt, &item.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Entry{}, task.ErrConflict
	}
	if err != nil {
		return Entry{}, err
	}
	return item, nil
}

// Deliver matches ready experiences against the task context and records the
// delivery. It returns advisory entries only; the Worker still has to adopt one
// with a local applicability fact before using it.
func (s Store) Deliver(ctx context.Context, orgID, taskID, intentID, stage string) ([]Entry, error) {
	var taskTitle, taskDesc, goalText, intentObjective string
	_ = s.Pool.QueryRow(ctx, `SELECT title,description FROM tasks WHERE id=$1`, taskID).Scan(&taskTitle, &taskDesc)
	_ = s.Pool.QueryRow(ctx, `SELECT string_agg(text,' ') FROM task_goals WHERE task_id=$1`, taskID).Scan(&goalText)
	if intentID != "" {
		_ = s.Pool.QueryRow(ctx, `SELECT objective FROM task_intents WHERE id=$1`, intentID).Scan(&intentObjective)
	}
	contextTerms := map[string]bool{}
	for _, word := range terms(taskTitle + " " + taskDesc + " " + goalText + " " + intentObjective) {
		contextTerms[word] = true
	}
	var hasIdentity bool
	_ = s.Pool.QueryRow(ctx, `SELECT count(*)>0 FROM task_capabilities WHERE task_id=$1 AND kind='identity' AND state='active'`, taskID).Scan(&hasIdentity)

	rows, err := s.Pool.Query(ctx, `SELECT e.id,e.revision,e.title,e.tags,e.prerequisites,e.steps,e.success_condition,
e.failure_condition,e.auth_context,e.scope,e.source_task_id,COALESCE(e.source_finding_id::text,''),
COALESCE(e.source_version,0),e.source_kind,e.method_key,e.evidence_ids,e.state,e.validation_note,
e.expires_at,e.created_at,e.updated_at,
(SELECT count(*) FROM experience_uses u WHERE u.entry_id=e.id AND u.outcome='helpful'),
(SELECT count(*) FROM experience_uses u WHERE u.entry_id=e.id AND u.outcome='contradicted')
FROM experience_entries e
WHERE e.organization_id=$1 AND e.state='ready' AND e.expires_at>now() AND e.source_task_id<>$2
ORDER BY e.updated_at DESC LIMIT 80`, orgID, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type scored struct {
		entry Entry
		score int
		tags  []string
	}
	matches := []scored{}
	for rows.Next() {
		var item Entry
		if err := rows.Scan(&item.ID, &item.Revision, &item.Title, &item.Tags, &item.Prerequisites, &item.Steps,
			&item.SuccessCondition, &item.FailureCondition, &item.AuthContext, &item.Scope,
			&item.SourceTaskID, &item.SourceFindingID, &item.SourceVersion, &item.SourceKind,
			&item.MethodKey, &item.EvidenceIDs, &item.State, &item.ValidationNote,
			&item.ExpiresAt, &item.CreatedAt, &item.UpdatedAt, &item.Helpful, &item.Contradicted); err != nil {
			return nil, err
		}
		hit := []string{}
		// Match against the title as well as the tags: findings are titled in the
		// operator's language while tags often stay English (idor, basket), so a
		// Chinese task description shares no term with the tag list and the entry
		// is silently never delivered.
		candidates := append([]string{}, item.Tags...)
		candidates = append(candidates, terms(item.Title)...)
		for _, tag := range candidates {
			if contextTerms[strings.ToLower(tag)] {
				hit = append(hit, tag)
			}
		}
		if len(hit) == 0 {
			// Semantic alias bridge: map common Chinese/English vulnerability concepts
			// without dumping arbitrary recent unrelated experiences into every task.
			for _, tag := range candidates {
				for _, syn := range semanticAliases(strings.ToLower(tag)) {
					if contextTerms[syn] {
						hit = append(hit, syn)
						break
					}
				}
			}
		}
		if len(hit) == 0 {
			continue
		}
		if item.AuthContext == "authenticated" && !hasIdentity {
			continue
		}
		score := len(hit)*3 + min(2, item.Helpful) - min(6, item.Contradicted*2)
		if item.Scope == "application" {
			score += 2
		}
		if score <= 0 {
			continue
		}
		matches = append(matches, scored{entry: item, score: score, tags: hit})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].entry.UpdatedAt.After(matches[j].entry.UpdatedAt)
	})

	out := []Entry{}
	for index, match := range matches {
		if index >= 3 {
			break
		}
		reasons, _ := json.Marshal(map[string]any{"tags": match.tags, "score": match.score, "stage": stage})
		if _, err := s.Pool.Exec(ctx, `INSERT INTO experience_deliveries(id,task_id,intent_id,stage,entry_id,entry_revision,match_reasons)
VALUES($1,$2,$3,$4,$5,$6,$7) ON CONFLICT DO NOTHING`,
			identity.NewID(), taskID, nullUUID(intentID), stage, match.entry.ID, match.entry.Revision, reasons); err != nil {
			return nil, err
		}
		out = append(out, match.entry)
	}
	return out, nil
}

// Adopt records that an intent intends to reuse an entry. A local applicability
// fact is mandatory: the entry is a method, not a claim about this target.
func (s Store) Adopt(ctx context.Context, orgID, taskID, intentID, entryID string, revision int, applicabilityFactID, plan string) (Use, error) {
	var entryState string
	var entryRevision int
	err := s.Pool.QueryRow(ctx, `SELECT state,revision FROM experience_entries WHERE id=$1 AND organization_id=$2`, entryID, orgID).Scan(&entryState, &entryRevision)
	if errors.Is(err, pgx.ErrNoRows) {
		return Use{}, task.ErrNotFound
	}
	if err != nil {
		return Use{}, err
	}
	if entryState != "ready" || entryRevision != revision {
		return Use{}, fmt.Errorf("%w: 经验已变更或不可用", task.ErrConflict)
	}
	var delivered int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM experience_deliveries WHERE task_id=$1 AND entry_id=$2 AND entry_revision=$3`, taskID, entryID, revision).Scan(&delivered); err != nil {
		return Use{}, err
	}
	if delivered == 0 {
		return Use{}, fmt.Errorf("%w: 必须先检索到该经验才能采用", task.ErrInvalid)
	}
	var factState, factSource string
	err = s.Pool.QueryRow(ctx, `SELECT state,COALESCE(source_intent_id::text,'') FROM exploration_nodes
WHERE id=$1 AND task_id=$2 AND kind='fact'`, applicabilityFactID, taskID).Scan(&factState, &factSource)
	if err != nil || factState != "confirmed" || factSource != intentID {
		return Use{}, fmt.Errorf("%w: 适用性证明必须是本意图产出的 confirmed fact", task.ErrInvalid)
	}
	plan = strings.TrimSpace(plan)
	if len(plan) > 1200 {
		return Use{}, task.ErrInvalid
	}
	useID := identity.NewID()
	var item Use
	err = s.Pool.QueryRow(ctx, `INSERT INTO experience_uses(id,organization_id,task_id,intent_id,entry_id,entry_revision,applicability_fact_id,plan)
VALUES($1,$2,$3,$4,$5,$6,$7,$8)
ON CONFLICT(task_id,intent_id,entry_id,entry_revision) DO UPDATE SET plan=experience_uses.plan
RETURNING id,task_id,intent_id,entry_id,entry_revision,applicability_fact_id,plan,outcome,result_evidence_ids,result_roles::text,feedback,adopted_at,finished_at`,
		useID, orgID, taskID, intentID, entryID, revision, applicabilityFactID, plan).Scan(
		&item.ID, &item.TaskID, &item.IntentID, &item.EntryID, &item.EntryRevision, &item.ApplicabilityFact,
		&item.Plan, &item.Outcome, &item.ResultEvidenceIDs, &item.ResultRoles, &item.Feedback,
		&item.AdoptedAt, &item.FinishedAt)
	if err != nil {
		return Use{}, err
	}
	return item, nil
}

// Feedback closes an adoption. helpful requires three distinct facts produced by
// the intent after adoption; three contradicted outcomes across tasks retire the
// entry to needs_review.
func (s Store) Feedback(ctx context.Context, orgID, taskID, intentID, entryID, outcome string, evidenceIDs []string, roles map[string]string, feedback string) (Use, error) {
	switch outcome {
	case "helpful", "not_applicable", "inconclusive", "contradicted":
	default:
		return Use{}, fmt.Errorf("%w: outcome 必须是 helpful/not_applicable/inconclusive/contradicted", task.ErrInvalid)
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Use{}, err
	}
	defer tx.Rollback(ctx)
	var item Use
	var adoptedAt time.Time
	err = tx.QueryRow(ctx, `SELECT id,task_id,intent_id,entry_id,entry_revision,applicability_fact_id,plan,outcome,adopted_at
FROM experience_uses WHERE task_id=$1 AND intent_id=$2 AND entry_id=$3 FOR UPDATE`,
		taskID, intentID, entryID).Scan(&item.ID, &item.TaskID, &item.IntentID, &item.EntryID, &item.EntryRevision,
		&item.ApplicabilityFact, &item.Plan, &item.Outcome, &adoptedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Use{}, task.ErrNotFound
	}
	if err != nil {
		return Use{}, err
	}
	if item.Outcome != "unassessed" {
		return Use{}, fmt.Errorf("%w: 该经验已反馈过", task.ErrConflict)
	}
	ids := []string{}
	seen := map[string]bool{}
	for _, id := range evidenceIDs {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		ids = append(ids, id)
		if len(ids) >= 10 {
			break
		}
	}
	roleIDs := []string{}
	for _, key := range []string{"baseline_id", "proof_id", "control_id"} {
		if value := strings.TrimSpace(roles[key]); value != "" {
			roleIDs = append(roleIDs, value)
			if !seen[value] {
				return Use{}, fmt.Errorf("%w: roles 必须包含在 evidence_ids 中", task.ErrInvalid)
			}
		}
	}
	if outcome == "helpful" {
		if len(ids) < 3 || len(roleIDs) != 3 || roleIDs[0] == roleIDs[1] || roleIDs[1] == roleIDs[2] || roleIDs[0] == roleIDs[2] {
			return Use{}, fmt.Errorf("%w: helpful 需要 baseline/proof/control 三条互不相同的证据", task.ErrInvalid)
		}
	}
	for _, id := range ids {
		var factState, factSource string
		var createdAt time.Time
		err := tx.QueryRow(ctx, `SELECT state,COALESCE(source_intent_id::text,''),created_at FROM exploration_nodes
WHERE id=$1 AND task_id=$2 AND kind='fact'`, id, taskID).Scan(&factState, &factSource, &createdAt)
		if err != nil || factState != "confirmed" || factSource != intentID {
			return Use{}, fmt.Errorf("%w: 反馈证据必须是本意图产出的 confirmed fact", task.ErrInvalid)
		}
		if createdAt.Before(adoptedAt) {
			return Use{}, fmt.Errorf("%w: 反馈需采用之后新取得的证据", task.ErrInvalid)
		}
	}
	roleJSON, _ := json.Marshal(roles)
	if _, err = tx.Exec(ctx, `UPDATE experience_uses SET outcome=$2,result_evidence_ids=$3,result_roles=$4,feedback=$5,finished_at=now() WHERE id=$1`,
		item.ID, outcome, ids, roleJSON, strings.TrimSpace(feedback)); err != nil {
		return Use{}, err
	}
	// A contradiction is only useful to the next reader if it says what went
	// wrong. Keep the reason on the entry so it shows up in the delivery payload
	// instead of living only in this task's use row.
	if outcome == "contradicted" {
		note := strings.TrimSpace(feedback)
		if note == "" {
			note = "本任务在当前条件下未复现该经验"
		}
		if _, err = tx.Exec(ctx, `UPDATE experience_entries
SET validation_note=left(COALESCE(NULLIF(validation_note,'')||E'\n','')||$2,1200),updated_at=now()
WHERE id=$1`, entryID, "反证："+clipRunes(note, 280)); err != nil {
			return Use{}, err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE experience_entries e SET state='needs_review',updated_at=now()
WHERE e.id=$1 AND (SELECT count(DISTINCT u.task_id) FROM experience_uses u
  WHERE u.entry_id=e.id AND u.outcome='contradicted') >= 3`, entryID); err != nil {
		return Use{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Use{}, err
	}
	item.Outcome = outcome
	return item, nil
}

func (s Store) List(ctx context.Context, orgID, query, state string) ([]Entry, error) {
	rows, err := s.Pool.Query(ctx, `SELECT e.id,e.revision,e.title,e.tags,e.prerequisites,e.steps,e.success_condition,
e.failure_condition,e.auth_context,e.scope,e.source_task_id,COALESCE(e.source_finding_id::text,''),
COALESCE(e.source_version,0),e.source_kind,e.method_key,e.evidence_ids,e.state,e.validation_note,
e.expires_at,e.created_at,e.updated_at,
(SELECT count(*) FROM experience_uses u WHERE u.entry_id=e.id AND u.outcome='helpful'),
(SELECT count(*) FROM experience_uses u WHERE u.entry_id=e.id AND u.outcome='contradicted')
FROM experience_entries e
WHERE e.organization_id=$1
  AND ($2='' OR e.title ILIKE '%'||$2||'%' OR array_to_string(e.tags,' ') ILIKE '%'||$2||'%')
  AND ($3='' OR e.state=$3)
ORDER BY e.updated_at DESC LIMIT 200`, orgID, strings.TrimSpace(query), strings.TrimSpace(state))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var item Entry
		if err := rows.Scan(&item.ID, &item.Revision, &item.Title, &item.Tags, &item.Prerequisites, &item.Steps,
			&item.SuccessCondition, &item.FailureCondition, &item.AuthContext, &item.Scope,
			&item.SourceTaskID, &item.SourceFindingID, &item.SourceVersion, &item.SourceKind,
			&item.MethodKey, &item.EvidenceIDs, &item.State, &item.ValidationNote,
			&item.ExpiresAt, &item.CreatedAt, &item.UpdatedAt, &item.Helpful, &item.Contradicted); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func (s Store) SetEnabled(ctx context.Context, orgID, entryID string, enabled bool) error {
	state := "disabled"
	if enabled {
		state = "ready"
	}
	tag, err := s.Pool.Exec(ctx, `UPDATE experience_entries SET state=$3,revision=revision+1,updated_at=now()
WHERE id=$1 AND organization_id=$2`, entryID, orgID, state)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return task.ErrNotFound
	}
	return nil
}

func semanticAliases(term string) []string {
	switch term {
	case "idor", "bola", "bfla":
		return []string{"越权", "授权", "归属", "权限", "身份"}
	case "越权", "对象归属", "权限":
		return []string{"idor", "authorization", "bola", "authz"}
	case "authorization", "authz":
		return []string{"授权", "越权", "鉴权", "权限"}
	case "injection", "sqli", "ssti":
		return []string{"注入", "查询", "模板"}
	case "注入":
		return []string{"injection", "sqli", "ssti"}
	case "ssrf":
		return []string{"回连", "请求伪造", "回调", "内网"}
	case "upload":
		return []string{"上传", "文件", "附件"}
	case "上传":
		return []string{"upload", "multipart"}
	}
	return nil
}

func nullUUID(value string) any {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return value
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
