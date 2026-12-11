package llm

import (
	"context"

	"github.com/X9st/TianFaSRC/internal/identity"
)

// DefaultPrompt is the shipped body and hash for a role. Version is the lineage
// number from prompt_defaults, which advances only when the shipped body changes.
type DefaultPrompt struct {
	Role    string `json:"role"`
	Version int    `json:"version"`
	Body    string `json:"body"`
	Hash    string `json:"content_hash"`
}

// PromptState is what the admin screen needs to show drift: the active body plus
// the shipped default it was compared against.
type PromptState struct {
	Prompt
	DefaultVersion int    `json:"default_version"`
	DefaultBody    string `json:"default_body"`
	DefaultHash    string `json:"default_hash"`
	Drifted        bool   `json:"drifted"`
}

// SyncReport summarizes one boot-time pass.
type SyncReport struct {
	DefaultsRegistered int
	OrgsScanned        int
	Upgraded           int
	Drifted            int
}

var promptRoles = []string{"decomposer", "planner", "worker", "counter_planner", "business_logic"}

// RegisterDefaults records the current shipped bodies and returns their lineage
// versions. A new body gets version max+1; an unchanged body keeps its version,
// so "version 3 of the planner" always means the same text.
func (s Store) RegisterDefaults(ctx context.Context) (map[string]DefaultPrompt, error) {
	out := map[string]DefaultPrompt{}
	for _, role := range promptRoles {
		body := defaultBodies[role]
		hash := hashPrompt(role, body)
		var version int
		err := s.Pool.QueryRow(ctx, `SELECT version FROM prompt_defaults WHERE role=$1 AND content_hash=$2`, role, hash).Scan(&version)
		if err == nil {
			out[role] = DefaultPrompt{Role: role, Version: version, Body: body, Hash: hash}
			continue
		}
		if err := s.Pool.QueryRow(ctx, `SELECT coalesce(max(version),0)+1 FROM prompt_defaults WHERE role=$1`, role).Scan(&version); err != nil {
			return nil, err
		}
		if _, err := s.Pool.Exec(ctx, `INSERT INTO prompt_defaults(role,version,body,content_hash) VALUES($1,$2,$3,$4) ON CONFLICT (role,content_hash) DO UPDATE SET body=EXCLUDED.body`, role, version, body, hash); err != nil {
			return nil, err
		}
		out[role] = DefaultPrompt{Role: role, Version: version, Body: body, Hash: hash}
	}
	return out, nil
}

// SyncPromptDefaults is the boot pass: upgrade prompts that provably still equal
// a shipped default, and only flag the ones a human has customized.
func (s Store) SyncPromptDefaults(ctx context.Context) (SyncReport, error) {
	report := SyncReport{}
	defaults, err := s.RegisterDefaults(ctx)
	if err != nil {
		return report, err
	}
	report.DefaultsRegistered = len(defaults)

	rows, err := s.Pool.Query(ctx, `SELECT a.organization_id,t.role,t.version,a.version,t.body,t.content_hash,t.default_version,t.created_by
FROM active_prompt_templates a JOIN prompt_templates t
  ON t.organization_id=a.organization_id AND t.role=a.role AND t.version=a.version
ORDER BY a.organization_id,t.role`)
	if err != nil {
		return report, err
	}
	type activeRow struct {
		orgID          string
		role           string
		templateVer    int
		activeVer      int
		body           string
		hash           string
		defaultVersion int
		createdBy      string
	}
	items := []activeRow{}
	for rows.Next() {
		var x activeRow
		if err := rows.Scan(&x.orgID, &x.role, &x.templateVer, &x.activeVer, &x.body, &x.hash, &x.defaultVersion, &x.createdBy); err != nil {
			rows.Close()
			return report, err
		}
		items = append(items, x)
	}
	rows.Close()
	orgs := map[string]bool{}
	for _, x := range items {
		orgs[x.orgID] = true
		// Compare against the newest shipped body (the registry can move ahead of
		// the code constant when a hotfix ships without a rebuild).
		def, err := s.currentDefault(ctx, x.role)
		if err != nil {
			continue
		}
		switch {
		case x.hash == def.Hash:
			// Up to date; make sure the lineage marker exists.
			if x.defaultVersion != def.Version {
				if _, err := s.Pool.Exec(ctx, `UPDATE prompt_templates SET default_version=$3 WHERE organization_id=$1 AND role=$2 AND version=$4`, x.orgID, x.role, def.Version, x.activeVer); err != nil {
					return report, err
				}
			}
		case x.defaultVersion > 0 && x.defaultVersion < def.Version:
			// Untouched since a shipped version: follow the new default.
			if _, err := s.ApplyDefaultPrompt(ctx, x.orgID, x.createdBy, x.role); err != nil {
				return report, err
			}
			report.Upgraded++
		default:
			// Customized (or a legacy default we cannot prove): never overwrite,
			// raise the drift event once per shipped version.
			tag, err := s.Pool.Exec(ctx, `INSERT INTO prompt_drifts(organization_id,role,default_version,active_version) VALUES($1,$2,$3,$4) ON CONFLICT DO NOTHING`, x.orgID, x.role, def.Version, x.activeVer)
			if err != nil {
				return report, err
			}
			if tag.RowsAffected() == 0 {
				continue
			}
			payload := map[string]any{
				"role": x.role, "active_version": x.activeVer, "default_version": def.Version,
				"active_hash": x.hash, "default_hash": def.Hash,
				"reason": "上游默认提示词已更新，组织内正文已自定义，未自动覆盖",
			}
			// Best effort: surface it on a task timeline when the org has one.
			if _, err := s.Pool.Exec(ctx, `INSERT INTO domain_events(id,organization_id,task_id,event_type,payload)
SELECT $1,$2,t.id,'prompt.drifted',$3 FROM tasks t WHERE t.organization_id=$2 ORDER BY t.created_at DESC LIMIT 1`, identity.NewID(), x.orgID, payload); err != nil {
				return report, err
			}
			report.Drifted++
		}
	}
	report.OrgsScanned = len(orgs)
	return report, nil
}

// ApplyDefaultPrompt activates the current shipped body as a new version. It is
// the operator's explicit choice for a customized prompt (and the migration path
// for legacy defaults we cannot classify).
func (s Store) ApplyDefaultPrompt(ctx context.Context, orgID, actorID, role string) (Prompt, error) {
	def, err := s.currentDefault(ctx, role)
	if err != nil {
		return Prompt{}, err
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Prompt{}, err
	}
	defer tx.Rollback(ctx)
	var current int
	var currentHash string
	if err := tx.QueryRow(ctx, `SELECT a.version,t.content_hash FROM active_prompt_templates a JOIN prompt_templates t ON t.organization_id=a.organization_id AND t.role=a.role AND t.version=a.version WHERE a.organization_id=$1 AND a.role=$2 FOR UPDATE OF a`, orgID, role).Scan(&current, &currentHash); err != nil {
		return Prompt{}, err
	}
	// Already on the shipped body: do not create a duplicate version.
	if currentHash == def.Hash {
		return Prompt{Role: role, Version: current, Body: def.Body, ContentHash: def.Hash}, tx.Commit(ctx)
	}
	next := current + 1
	var maxVersion int
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(version),0) FROM prompt_templates WHERE organization_id=$1 AND role=$2`, orgID, role).Scan(&maxVersion); err != nil {
		return Prompt{}, err
	}
	if next <= maxVersion {
		next = maxVersion + 1
	}
	if _, err := tx.Exec(ctx, `INSERT INTO prompt_templates(id,organization_id,role,version,body,content_hash,created_by,default_version) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`, identity.NewID(), orgID, role, next, def.Body, def.Hash, actorID, def.Version); err != nil {
		return Prompt{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE active_prompt_templates SET version=$3 WHERE organization_id=$1 AND role=$2`, orgID, role, next); err != nil {
		return Prompt{}, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id,detail)
SELECT $1,$2,$3,'prompt.default_applied','prompt',NULL,$4`, identity.NewID(), orgID, actorID, map[string]any{"role": role, "version": next, "default_version": def.Version}); err != nil {
		return Prompt{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Prompt{}, err
	}
	return Prompt{Role: role, Version: next, Body: def.Body, ContentHash: def.Hash}, nil
}

// PromptState returns the active prompt together with the shipped default so the
// UI can show "upstream updated" without silently changing behaviour.
func (s Store) PromptState(ctx context.Context, orgID, actorID, role string) (PromptState, error) {
	active, err := s.ActivePrompt(ctx, orgID, actorID, role)
	if err != nil {
		return PromptState{}, err
	}
	def, err := s.currentDefault(ctx, role)
	if err != nil {
		return PromptState{}, err
	}
	return PromptState{
		Prompt:         active,
		DefaultVersion: def.Version,
		DefaultBody:    def.Body,
		DefaultHash:    def.Hash,
		Drifted:        active.ContentHash != def.Hash,
	}, nil
}

// ensureDefault registers the shipped body for a role when the registry is empty
// (fresh install, or a test that resolves a prompt before the boot sync ran).
func (s Store) ensureDefault(ctx context.Context, role string) (DefaultPrompt, error) {
	body := defaultBodies[role]
	hash := hashPrompt(role, body)
	var version int
	err := s.Pool.QueryRow(ctx, `SELECT version FROM prompt_defaults WHERE role=$1 AND content_hash=$2`, role, hash).Scan(&version)
	if err == nil {
		return DefaultPrompt{Role: role, Version: version, Body: body, Hash: hash}, nil
	}
	if _, err := s.Pool.Exec(ctx, `INSERT INTO prompt_defaults(role,version,body,content_hash)
SELECT $1, coalesce((SELECT max(version) FROM prompt_defaults WHERE role=$1),0)+1, $2, $3
WHERE NOT EXISTS (SELECT 1 FROM prompt_defaults WHERE role=$1 AND content_hash=$3)`, role, body, hash); err != nil {
		return DefaultPrompt{}, err
	}
	if err := s.Pool.QueryRow(ctx, `SELECT version FROM prompt_defaults WHERE role=$1 AND content_hash=$2`, role, hash).Scan(&version); err != nil {
		return DefaultPrompt{}, err
	}
	return DefaultPrompt{Role: role, Version: version, Body: body, Hash: hash}, nil
}

// currentDefault is the newest shipped body for a role. RegisterDefaults keeps
// this equal to the code constant in production; tests (and future hotfixes) can
// append a version to simulate a shipped change without rebuilding.
func (s Store) currentDefault(ctx context.Context, role string) (DefaultPrompt, error) {
	if !validRole(role) {
		return DefaultPrompt{}, ErrInvalid
	}
	if _, err := s.ensureDefault(ctx, role); err != nil {
		return DefaultPrompt{}, err
	}
	var def DefaultPrompt
	err := s.Pool.QueryRow(ctx, `SELECT role,version,body,content_hash FROM prompt_defaults WHERE role=$1 ORDER BY version DESC LIMIT 1`, role).Scan(&def.Role, &def.Version, &def.Body, &def.Hash)
	return def, err
}
