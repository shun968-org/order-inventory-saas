package httpapi

import (
	"net/http"
)

// handleDashboardSummary はダッシュボードの集計を返す。全ロールで呼べる。
func (a *api) handleDashboardSummary(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	s, err := a.dashboard.Summary(ctx, platformActor(ctx))
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusOK, s)
}
