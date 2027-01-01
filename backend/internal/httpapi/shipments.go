package httpapi

import (
	"net/http"

	"example.com/order-inventory-saas/internal/shipping"
)

// handleListShipments は出荷の一覧を返す。admin と warehouse だけ。
func (a *api) handleListShipments(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()

	limit, ok := parseLimit(q.Get("limit"))
	if !ok {
		writeInvalidField(w, "limit")
		return
	}

	items, nextCursor, err := a.shipments.List(ctx, platformActor(ctx), shipping.ListFilter{
		Status:        shipping.Status(q.Get("status")),
		ShippedOnFrom: q.Get("shipped_on_from"),
		ShippedOnTo:   q.Get("shipped_on_to"),
		Limit:         limit,
		Cursor:        q.Get("cursor"),
	})
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	if items == nil {
		items = []shipping.Shipment{}
	}
	writeJSON(w, http.StatusOK, newListResponse(items, nextCursor))
}

// handleGetShipment は出荷の詳細を返す。admin と warehouse だけ。
func (a *api) handleGetShipment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sh, err := a.shipments.Get(ctx, platformActor(ctx), r.PathValue("id"))
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusOK, sh)
}

// handleCreateShipment は受注から出荷の下書きを作る。admin と warehouse だけ。
func (a *api) handleCreateShipment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in shipping.CreateInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeBadJSON(w)
		return
	}

	sh, err := a.shipments.Create(ctx, platformActor(ctx), in)
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sh)
}

// handleUpdateShipment は下書きの出荷の明細を入れ替える。admin と warehouse だけ。
func (a *api) handleUpdateShipment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in shipping.UpdateInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeBadJSON(w)
		return
	}

	sh, err := a.shipments.Update(ctx, platformActor(ctx), r.PathValue("id"), in)
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusOK, sh)
}

// handleShipShipment は出荷を確定する。admin と warehouse だけ。ボディはない。
func (a *api) handleShipShipment(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sh, err := a.shipments.Ship(ctx, platformActor(ctx), r.PathValue("id"))
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusOK, sh)
}
