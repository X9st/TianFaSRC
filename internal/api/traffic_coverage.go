package api

import "net/http"

func (api phase4API) taskTrafficCoverage(w http.ResponseWriter, r *http.Request) {
	user, _, ok := api.principal(w, r)
	if !ok {
		return
	}
	if _, err := api.tasks.Get(r.Context(), user.OrganizationID, r.PathValue("id")); err != nil {
		apiError(w, r, err)
		return
	}
	report, err := api.dispatcher().TrafficCoverage(r.Context(), user.OrganizationID, r.PathValue("id"))
	if err != nil {
		apiError(w, r, err)
		return
	}
	writeData(w, r, http.StatusOK, report)
}
