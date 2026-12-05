package api

import (
	"net/http"

	"github.com/X9st/TianFaSRC/internal/tool"
)

func (api phase4API) httpIdentityStore() tool.HTTPIdentityStore {
	return tool.HTTPIdentityStore{Pool: api.tasks.Pool, DataDir: api.scheduler.Tools.DataDir}
}

func (api phase4API) listHTTPIdentities(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator", "reviewer")
	if !ok {
		return
	}
	items, err := api.httpIdentityStore().List(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, http.StatusOK, items)
}

func (api phase4API) createHTTPIdentity(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator")
	if !ok {
		return
	}
	var input tool.HTTPIdentityInput
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, http.StatusBadRequest, "invalid-json", "请求格式错误", err.Error())
		return
	}
	item, err := api.httpIdentityStore().Create(r.Context(), user.OrganizationID, r.PathValue("id"), user.ID, input)
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, http.StatusCreated, item)
}

func (api phase4API) deleteHTTPIdentity(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator")
	if !ok {
		return
	}
	if err := api.httpIdentityStore().Delete(r.Context(), user.OrganizationID, r.PathValue("id"), r.PathValue("identity_id"), user.ID); err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, http.StatusOK, map[string]any{"deleted": true})
}
