package httpapi

import (
	"net/http"

	"example.com/order-inventory-saas/internal/product"
)

// handleListProducts はテナントの商品の一覧を返す。全ロールで呼べる。
func (a *api) handleListProducts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()

	limit, ok := parseLimit(q.Get("limit"))
	if !ok {
		writeInvalidField(w, "limit")
		return
	}

	items, nextCursor, err := a.products.List(ctx, platformActor(ctx), product.ListParams{
		Limit:  limit,
		Cursor: q.Get("cursor"),
	})
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	if items == nil {
		items = []product.Product{}
	}
	writeJSON(w, http.StatusOK, newListResponse(items, nextCursor))
}

// handleGetProduct は商品の詳細を返す。全ロールで呼べる。
func (a *api) handleGetProduct(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, err := a.products.Get(ctx, platformActor(ctx), r.PathValue("id"))
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// handleCreateProduct は商品を登録する。admin だけ。
func (a *api) handleCreateProduct(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in product.CreateInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeBadJSON(w)
		return
	}

	p, err := a.products.Create(ctx, platformActor(ctx), in)
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

// handleUpdateProduct は商品を更新する。admin だけ。
func (a *api) handleUpdateProduct(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in product.UpdateInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeBadJSON(w)
		return
	}

	p, err := a.products.Update(ctx, platformActor(ctx), r.PathValue("id"), in)
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}
