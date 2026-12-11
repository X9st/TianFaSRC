package skill

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"sort"
	"strings"
	"sync"

	"github.com/X9st/TianFaSRC/internal/identity"
	builtinskills "github.com/X9st/TianFaSRC/skills"
	"github.com/jackc/pgx/v5"
	"gopkg.in/yaml.v3"
)

// BuiltinPackage represents an official built-in skill compiled into the binary.
type BuiltinPackage struct {
	Manifest    Manifest
	Body        string
	ContentHash string
}

var (
	builtinOnce sync.Once
	builtinPkgs []BuiltinPackage
	builtinErr  error
)

// Builtins parses and validates all embedded built-in skills once.
func Builtins() ([]BuiltinPackage, error) {
	builtinOnce.Do(func() {
		entries, err := fs.Glob(builtinskills.FS, "*/SKILL.md")
		if err != nil {
			builtinErr = err
			return
		}
		sort.Strings(entries)
		pkgs := make([]BuiltinPackage, 0, len(entries))
		for _, path := range entries {
			raw, err := fs.ReadFile(builtinskills.FS, path)
			if err != nil {
				builtinErr = err
				return
			}
			text := strings.ReplaceAll(string(raw), "\r\n", "\n")
			manifest, err := parseManifestText(text)
			if err != nil {
				builtinErr = err
				return
			}
			sum := sha256.Sum256([]byte(text))
			pkgs = append(pkgs, BuiltinPackage{
				Manifest:    manifest,
				Body:        text,
				ContentHash: hex.EncodeToString(sum[:]),
			})
		}
		builtinPkgs = pkgs
	})
	return builtinPkgs, builtinErr
}

func parseManifestText(text string) (Manifest, error) {
	parts := strings.SplitN(text, "---\n", 3)
	if len(parts) != 3 || parts[0] != "" {
		return Manifest{}, errors.New("SKILL.md 必须以 YAML frontmatter 开头")
	}
	var manifest Manifest
	decoder := yaml.NewDecoder(strings.NewReader(parts[1]))
	decoder.KnownFields(true)
	if err := decoder.Decode(&manifest); err != nil {
		return Manifest{}, err
	}
	if manifest.Agents == nil {
		manifest.Agents = []string{}
	}
	if manifest.MCPs == nil {
		manifest.MCPs = []string{}
	}
	if manifest.Capabilities == nil {
		manifest.Capabilities = []string{}
	}
	return manifest, nil
}

// EnsureBuiltins idempotently seeds or updates all built-in skills for an
// organization without overwriting operator enabled/disabled toggles, and
// retires any obsolete source='builtin' records no longer embedded in the binary.
func (s Store) EnsureBuiltins(ctx context.Context, orgID string) error {
	if s.Pool == nil || strings.TrimSpace(orgID) == "" {
		return nil
	}
	pkgs, err := Builtins()
	if err != nil || len(pkgs) == 0 {
		return err
	}
	var actorID string
	err = s.Pool.QueryRow(ctx, `SELECT id FROM users WHERE organization_id=$1 ORDER BY (role='admin') DESC, created_at ASC LIMIT 1`, orgID).Scan(&actorID)
	if errors.Is(err, pgx.ErrNoRows) || actorID == "" {
		return nil
	}
	if err != nil {
		return err
	}
	activeNames := make([]string, 0, len(pkgs))
	for _, pkg := range pkgs {
		activeNames = append(activeNames, pkg.Manifest.Name)
		_, err := s.Pool.Exec(ctx, `INSERT INTO skills(id,organization_id,name,version,description,body,content_hash,source,agents,capabilities,mcps,installed_by)
VALUES($1,$2,$3,$4,$5,$6,$7,'builtin',$8,$9,$10,$11)
ON CONFLICT(organization_id,name,version) DO UPDATE
SET description=EXCLUDED.description,
    body=EXCLUDED.body,
    content_hash=EXCLUDED.content_hash,
    agents=EXCLUDED.agents,
    capabilities=EXCLUDED.capabilities
WHERE skills.source='builtin' AND skills.content_hash<>EXCLUDED.content_hash`,
			identity.NewID(), orgID, pkg.Manifest.Name, pkg.Manifest.Version,
			pkg.Manifest.Description, pkg.Body, pkg.ContentHash,
			pkg.Manifest.Agents, pkg.Manifest.Capabilities, pkg.Manifest.MCPs, actorID)
		if err != nil {
			return err
		}
	}
	// Clean up retired built-in entries that are not referenced by historical runs or pinned tasks;
	// disable any retired built-in entry that is still referenced by historical records.
	_, _ = s.Pool.Exec(ctx, `DELETE FROM skills
WHERE organization_id=$1
  AND source='builtin'
  AND NOT (name = ANY($2))
  AND NOT EXISTS (SELECT 1 FROM run_loaded_skills rls WHERE rls.skill_id = skills.id)
  AND NOT EXISTS (SELECT 1 FROM task_skills ts WHERE ts.skill_id = skills.id)`, orgID, activeNames)
	_, _ = s.Pool.Exec(ctx, `UPDATE skills SET enabled=false WHERE organization_id=$1 AND source='builtin' AND NOT (name = ANY($2))`, orgID, activeNames)
	return nil
}

// EnsureAllOrganizations seeds built-in skills across every organization that
// already has at least one user.
func (s Store) EnsureAllOrganizations(ctx context.Context) error {
	if s.Pool == nil {
		return nil
	}
	rows, err := s.Pool.Query(ctx, `SELECT DISTINCT organization_id FROM users`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var orgs []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		orgs = append(orgs, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, orgID := range orgs {
		if err := s.EnsureBuiltins(ctx, orgID); err != nil {
			return err
		}
	}
	return nil
}

// RecommendForContext returns the active built-in master skill name.
func RecommendForContext(_ string, _ bool) []string {
	return []string{"src-hunt"}
}

// RecommendKBQueries suggests starter skill.kb_search queries tailored to the
// current task/intent context so the Worker searches the full embedded
// src-hunt knowledge base instead of relying on static summary stubs.
func RecommendKBQueries(text string, hasSourceSnapshots bool) []string {
	lower := strings.ToLower(text)
	seen := map[string]bool{}
	out := []string{}
	add := func(q string) {
		if !seen[q] {
			seen[q] = true
			out = append(out, q)
		}
	}
	if hasSourceSnapshots || containsAny(lower, "白盒", "源码", "审计", "source", "ast", "controller", "servlet", "mybatis") {
		add("白盒 鉴权地图 未授权入口")
	}
	if containsAny(lower, "越权", "权限", "归属", "身份", "认证", "登录", "租户", "401", "403", "idor", "bola", "bfla", "jwt", "oauth", "token", "重置") {
		add("越权 IDOR 401 403 权限绕过")
	}
	if containsAny(lower, "订单", "支付", "金额", "优惠券", "积分", "状态", "工作流", "并发", "竞态", "幂等", "审批", "导出", "logic", "race", "order", "coupon") {
		add("业务逻辑 订单 支付 并发竞态")
	}
	if containsAny(lower, "测绘", "接口", "网关", "路由", "前端", "chunk", "webpack", "vite", "graphql", "websocket", "api", "swagger", "actuator") {
		add("API 网关 路由 前端 JS 测绘")
	}
	add("七问门 覆盖率闸 反证门")
	if len(out) > 4 {
		return out[:4]
	}
	return out
}

func containsAny(haystack string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(haystack, n) {
			return true
		}
	}
	return false
}
