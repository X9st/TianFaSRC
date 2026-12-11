package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/X9st/TianFaSRC/internal/assetimport"
	"github.com/X9st/TianFaSRC/internal/identity"
	"github.com/X9st/TianFaSRC/internal/task"
)

func (api phase4API) importTaskAssets(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator")
	if !ok {
		return
	}
	taskID := r.PathValue("id")
	detail, err := api.tasks.Get(r.Context(), user.OrganizationID, taskID)
	if err != nil {
		apiError(w, r, err)
		return
	}
	var input assetimport.Input
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	assets, err := assetimport.Parse(input)
	if err != nil {
		writeProblem(w, r, 422, "invalid-import", "导入内容无效", "请检查格式、字段和 500 项上限")
		return
	}
	digest := sha256.Sum256([]byte(input.Content))
	baseAudit := map[string]any{"task_id": taskID, "source": input.Source, "format": input.Format, "sha256": hex.EncodeToString(digest[:]), "count": len(assets), "dry_run": input.DryRun}
	for index, item := range assets {
		if err := api.authorizeImportedAsset(r.Context(), detail.Scope, detail.Task.ScopeVersion, item); err != nil {
			metadata := map[string]any{"task_id": taskID, "source": input.Source, "index": index, "kind": item.Kind, "sha256": baseAudit["sha256"]}
			_ = api.auditAssetImport(r.Context(), user.OrganizationID, user.ID, taskID, "asset_import.blocked", metadata)
			writeProblem(w, r, 422, "import-out-of-scope", "资产不在授权范围", "第 "+strconv.Itoa(index+1)+" 项未通过当前任务的 Scope 与地址检查")
			return
		}
	}
	processed := 0
	if !input.DryRun {
		for _, item := range assets {
			if _, err := api.tasks.UpsertAsset(r.Context(), user.OrganizationID, user.ID, task.AssetInput{Kind: item.Kind, Value: item.Value, SourceTaskID: &taskID}); err != nil {
				baseAudit["processed"] = processed
				_ = api.auditAssetImport(r.Context(), user.OrganizationID, user.ID, taskID, "asset_import.failed", baseAudit)
				apiError(w, r, err)
				return
			}
			processed++
		}
	}
	baseAudit["processed"] = processed
	action := "asset_import.previewed"
	if !input.DryRun {
		action = "asset_import.completed"
	}
	if err := api.auditAssetImport(r.Context(), user.OrganizationID, user.ID, taskID, action, baseAudit); err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, map[string]any{"count": len(assets), "processed": processed, "dry_run": input.DryRun, "assets": assets})
}

func (api phase4API) authorizeImportedAsset(ctx context.Context, scope []task.ScopeEntry, version int64, item assetimport.Asset) error {
	targets := []string{}
	switch item.Kind {
	case "endpoint", "application":
		targets = []string{item.Value}
	case "service":
		targets = []string{"https://" + item.Value + "/", "http://" + item.Value + "/"}
	case "root_domain", "subdomain", "ip":
		ports := map[int]bool{80: true, 443: true}
		for _, entry := range scope {
			if entry.Effect == "allow" {
				for _, port := range entry.Ports {
					ports[port] = true
				}
			}
		}
		for port := range ports {
			host := net.JoinHostPort(strings.Trim(item.Value, "[]"), strconv.Itoa(port))
			targets = append(targets, "https://"+host+"/", "http://"+host+"/")
		}
	default:
		return task.ErrInvalid
	}
	var last error
	for _, target := range targets {
		_, last = api.dispatcher().Enforcer.Authorize(ctx, target, scope, version)
		if last == nil {
			return nil
		}
	}
	return last
}

func (api phase4API) auditAssetImport(ctx context.Context, orgID, actorID, taskID, action string, detail map[string]any) error {
	_, err := api.dispatcher().Pool.Exec(ctx, `INSERT INTO audit_log(id,organization_id,actor_user_id,action,resource_type,resource_id,detail) VALUES($1,$2,$3,$4,'task',$5,$6)`, identity.NewID(), orgID, actorID, action, taskID, detail)
	return err
}
