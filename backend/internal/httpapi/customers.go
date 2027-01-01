package httpapi

import (
	"net/http"

	"example.com/order-inventory-saas/internal/customer"
)

// handleListCustomers はテナントの取引先の一覧を返す。全ロールで呼べる。
func (a *api) handleListCustomers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()

	limit, ok := parseLimit(q.Get("limit"))
	if !ok {
		writeInvalidField(w, "limit")
		return
	}

	items, nextCursor, err := a.customers.List(ctx, platformActor(ctx), customer.ListParams{
		Limit:  limit,
		Cursor: q.Get("cursor"),
	})
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	if items == nil {
		items = []customer.Customer{}
	}
	writeJSON(w, http.StatusOK, newListResponse(items, nextCursor))
}

// handleGetCustomer は取引先の詳細を返す。全ロールで呼べる。
func (a *api) handleGetCustomer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	c, err := a.customers.Get(ctx, platformActor(ctx), r.PathValue("id"))
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// handleCreateCustomer は取引先を登録する。admin と sales だけ。
func (a *api) handleCreateCustomer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in customer.CreateInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeBadJSON(w)
		return
	}

	c, err := a.customers.Create(ctx, platformActor(ctx), in)
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

// handleUpdateCustomer は取引先を更新する。admin と sales だけ。
func (a *api) handleUpdateCustomer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in customer.UpdateInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeBadJSON(w)
		return
	}

	c, err := a.customers.Update(ctx, platformActor(ctx), r.PathValue("id"), in)
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// putPricesRequest は PUT /api/v1/customers/{id}/prices のリクエスト。
type putPricesRequest struct {
	Items []customer.PriceInput `json:"items"`
}

// putPricesResponse は PUT /api/v1/customers/{id}/prices の応答。
type putPricesResponse struct {
	Items []customer.CustomerPrice `json:"items"`
}

// handlePutCustomerPrices は取引先別単価を一括で置き換える。admin と sales だけ。
func (a *api) handlePutCustomerPrices(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req putPricesRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeBadJSON(w)
		return
	}

	prices, err := a.customers.PutPrices(ctx, platformActor(ctx), r.PathValue("id"), req.Items)
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	if prices == nil {
		prices = []customer.CustomerPrice{}
	}
	writeJSON(w, http.StatusOK, putPricesResponse{Items: prices})
}
