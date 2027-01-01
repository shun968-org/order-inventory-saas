package httpapi

import (
	"errors"
	"net/http"

	"example.com/order-inventory-saas/internal/order"
	"example.com/order-inventory-saas/internal/platform"
)

// maxImportSize は発注 CSV の取り込みで受け取る multipart 全体の上限(1 MiB)。
const maxImportSize = 1 << 20

// handleListSalesOrders は受注の一覧を返す。admin と sales だけ。
func (a *api) handleListSalesOrders(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()

	limit, ok := parseLimit(q.Get("limit"))
	if !ok {
		writeInvalidField(w, "limit")
		return
	}

	items, nextCursor, err := a.orders.List(ctx, platformActor(ctx), order.ListFilter{
		Status:        order.Status(q.Get("status")),
		CustomerID:    q.Get("customer_id"),
		OrderedOnFrom: q.Get("ordered_on_from"),
		OrderedOnTo:   q.Get("ordered_on_to"),
		Limit:         limit,
		Cursor:        q.Get("cursor"),
	})
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	if items == nil {
		items = []order.SalesOrder{}
	}
	writeJSON(w, http.StatusOK, newListResponse(items, nextCursor))
}

// handleGetSalesOrder は受注の詳細を返す。admin と sales だけ。
func (a *api) handleGetSalesOrder(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	o, err := a.orders.Get(ctx, platformActor(ctx), r.PathValue("id"))
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

// handleCreateSalesOrder は受注を下書きとして作る。admin と sales だけ。
func (a *api) handleCreateSalesOrder(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in order.CreateInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeBadJSON(w)
		return
	}

	o, err := a.orders.Create(ctx, platformActor(ctx), in)
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusCreated, o)
}

// handleUpdateSalesOrder は下書きの受注を更新する。admin と sales だけ。
func (a *api) handleUpdateSalesOrder(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in order.UpdateInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeBadJSON(w)
		return
	}

	o, err := a.orders.Update(ctx, platformActor(ctx), r.PathValue("id"), in)
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

// handleConfirmSalesOrder は受注を確認する。admin と sales だけ。ボディはない。
func (a *api) handleConfirmSalesOrder(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	o, err := a.orders.Confirm(ctx, platformActor(ctx), r.PathValue("id"))
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

// handleImportSalesOrders は発注 CSV を取り込む。admin と sales だけ。
// multipart/form-data のフィールド file を読む。全体の上限は 1 MiB。
func (a *api) handleImportSalesOrders(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	r.Body = http.MaxBytesReader(w, r.Body, maxImportSize)
	if err := r.ParseMultipartForm(maxImportSize); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeError(w, http.StatusBadRequest, "validation_failed", platform.ErrValidation.Error(),
				[]platform.ValidationError{{Field: "file", Reason: "too_large"}})
			return
		}
		writeError(w, http.StatusBadRequest, "validation_failed", platform.ErrValidation.Error(),
			[]platform.ValidationError{{Field: "file", Reason: "required"}})
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "validation_failed", platform.ErrValidation.Error(),
			[]platform.ValidationError{{Field: "file", Reason: "required"}})
		return
	}
	defer file.Close()

	res, err := a.orders.Import(ctx, platformActor(ctx), file)
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	if res.Errors == nil {
		res.Errors = []order.ImportError{}
	}
	writeJSON(w, http.StatusOK, res)
}

// handleCancelSalesOrder は受注を取り消す。admin と sales だけ。ボディはない。
func (a *api) handleCancelSalesOrder(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	o, err := a.orders.Cancel(ctx, platformActor(ctx), r.PathValue("id"))
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}
