package api

import (
	"net/http"

	"github.com/X9st/TianFaSRC/internal/finding"
)

func (api phase5API) listSourceQuotes(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator", "reviewer")
	if !ok {
		return
	}
	items, err := api.findingStore().SourceQuotes(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 200, items)
}
func (api phase5API) bindSourceQuote(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r, "admin", "operator", "reviewer")
	if !ok {
		return
	}
	var input finding.SourceQuoteInput
	if err := decodeJSON(r, &input); err != nil {
		writeProblem(w, r, 400, "invalid-json", "请求格式错误", err.Error())
		return
	}
	item, err := api.findingStore().BindSourceQuote(r.Context(), user.OrganizationID, user.ID, r.PathValue("id"), input)
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, 201, item)
}
