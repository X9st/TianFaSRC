package api

import (
	"io"
	"net/http"

	"github.com/X9st/TianFaSRC/internal/source"
	"github.com/X9st/TianFaSRC/internal/task"
)

func (api phase4API) listSourceSnapshots(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator", "reviewer")
	if !ok {
		return
	}
	items, err := (source.Store{Pool: api.tasks.Pool}).List(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, items)
}
func (api phase4API) createSourceSnapshot(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator")
	if !ok {
		return
	}
	if r.Header.Get("Content-Type") != "application/zip" {
		writeProblem(w, r, 415, "invalid-content-type", "文件类型错误", "请上传 ZIP 格式源码快照")
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, source.MaxArchive+1))
	if err != nil || len(data) > source.MaxArchive {
		apiError(w, r, task.ErrInvalid)
		return
	}
	item, err := (source.Store{Pool: api.tasks.Pool}).InstallZIP(r.Context(), user.OrganizationID, r.PathValue("id"), user.ID, r.Header.Get("X-Source-Label"), data)
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 201, item)
}
func (api phase4API) listSourceFiles(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator", "reviewer")
	if !ok {
		return
	}
	files, err := (source.Store{Pool: api.tasks.Pool}).Files(r.Context(), user.OrganizationID, r.PathValue("id"), r.PathValue("snapshot_id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, files)
}
