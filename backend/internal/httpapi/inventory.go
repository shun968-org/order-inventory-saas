package httpapi

import (
	"net/http"

	"example.com/order-inventory-saas/internal/inventory"
)

// handleListWarehouses はテナントの倉庫の一覧を返す。全ロールで呼べる。
func (a *api) handleListWarehouses(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()

	limit, ok := parseLimit(q.Get("limit"))
	if !ok {
		writeInvalidField(w, "limit")
		return
	}

	items, nextCursor, err := a.inventory.ListWarehouses(ctx, platformActor(ctx), inventory.ListParams{
		Limit:  limit,
		Cursor: q.Get("cursor"),
	})
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	if items == nil {
		items = []inventory.Warehouse{}
	}
	writeJSON(w, http.StatusOK, newListResponse(items, nextCursor))
}

// handleCreateWarehouse は倉庫を登録する。admin だけ。
func (a *api) handleCreateWarehouse(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in inventory.CreateWarehouseInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeBadJSON(w)
		return
	}

	wh, err := a.inventory.CreateWarehouse(ctx, platformActor(ctx), in)
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusCreated, wh)
}

// handleUpdateWarehouse は倉庫を更新する。admin だけ。
func (a *api) handleUpdateWarehouse(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in inventory.UpdateWarehouseInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeBadJSON(w)
		return
	}

	wh, err := a.inventory.UpdateWarehouse(ctx, platformActor(ctx), r.PathValue("id"), in)
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusOK, wh)
}

// handleListStocks は在庫の一覧を返す。全ロールで呼べる。
func (a *api) handleListStocks(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()

	limit, ok := parseLimit(q.Get("limit"))
	if !ok {
		writeInvalidField(w, "limit")
		return
	}
	availableLt, ok := parseOptionalInt64(q.Get("available_lt"))
	if !ok {
		writeInvalidField(w, "available_lt")
		return
	}

	items, nextCursor, err := a.inventory.ListStocks(ctx, platformActor(ctx), inventory.StockFilter{
		WarehouseID: q.Get("warehouse_id"),
		ProductID:   q.Get("product_id"),
		AvailableLt: availableLt,
		Limit:       limit,
		Cursor:      q.Get("cursor"),
	})
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	if items == nil {
		items = []inventory.Stock{}
	}
	writeJSON(w, http.StatusOK, newListResponse(items, nextCursor))
}

// handleGetStock は倉庫と商品の組の在庫の詳細を返す。全ロールで呼べる。
func (a *api) handleGetStock(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	detail, err := a.inventory.GetStock(ctx, platformActor(ctx),
		r.PathValue("warehouse_id"), r.PathValue("product_id"))
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// handleListGoodsReceipts は入荷の一覧を返す。全ロールで呼べる。
func (a *api) handleListGoodsReceipts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()

	limit, ok := parseLimit(q.Get("limit"))
	if !ok {
		writeInvalidField(w, "limit")
		return
	}

	items, nextCursor, err := a.inventory.ListGoodsReceipts(ctx, platformActor(ctx), inventory.ReceiptFilter{
		WarehouseID: q.Get("warehouse_id"),
		ProductID:   q.Get("product_id"),
		Limit:       limit,
		Cursor:      q.Get("cursor"),
	})
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	if items == nil {
		items = []inventory.GoodsReceipt{}
	}
	writeJSON(w, http.StatusOK, newListResponse(items, nextCursor))
}

// handleReceiveGoods は入荷を登録する。admin と warehouse だけ。
func (a *api) handleReceiveGoods(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in inventory.ReceiveInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeBadJSON(w)
		return
	}

	gr, err := a.inventory.ReceiveGoods(ctx, platformActor(ctx), in)
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusCreated, gr)
}

// handleListStockAdjustments は棚卸調整の一覧を返す。全ロールで呼べる。
func (a *api) handleListStockAdjustments(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()

	limit, ok := parseLimit(q.Get("limit"))
	if !ok {
		writeInvalidField(w, "limit")
		return
	}

	items, nextCursor, err := a.inventory.ListStockAdjustments(ctx, platformActor(ctx), inventory.ReceiptFilter{
		WarehouseID: q.Get("warehouse_id"),
		ProductID:   q.Get("product_id"),
		Limit:       limit,
		Cursor:      q.Get("cursor"),
	})
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	if items == nil {
		items = []inventory.StockAdjustment{}
	}
	writeJSON(w, http.StatusOK, newListResponse(items, nextCursor))
}

// handleAdjustStock は棚卸調整を登録する。admin と warehouse だけ。
func (a *api) handleAdjustStock(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in inventory.AdjustInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeBadJSON(w)
		return
	}

	adj, err := a.inventory.AdjustStock(ctx, platformActor(ctx), in)
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusCreated, adj)
}
