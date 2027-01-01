// Package httpapi は HTTP の入口。ルーティング、リクエストの解釈、応答の書き出しだけを行い、
// 業務のルールは業務パッケージの Service に任せる。
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/auth"
	"example.com/order-inventory-saas/internal/billing"
	"example.com/order-inventory-saas/internal/customer"
	"example.com/order-inventory-saas/internal/dashboard"
	"example.com/order-inventory-saas/internal/inventory"
	"example.com/order-inventory-saas/internal/order"
	"example.com/order-inventory-saas/internal/platform"
	"example.com/order-inventory-saas/internal/product"
	"example.com/order-inventory-saas/internal/shipping"
	"example.com/order-inventory-saas/internal/user"
)

// UserService は、ハンドラが使うユーザー管理の境界。
// *user.Service がこれを満たす。FindByEmail は認証のミドルウェアでも使う。
type UserService interface {
	List(ctx context.Context, actor user.Actor, p user.ListParams) ([]user.User, string, error)
	Invite(ctx context.Context, actor user.Actor, in user.InviteInput) (user.User, error)
	Update(ctx context.Context, actor user.Actor, id string, in user.UpdateInput) (user.User, error)
	FindByEmail(ctx context.Context, email string) (user.User, error)
}

// CustomerService は、ハンドラが使う取引先の境界。*customer.Service がこれを満たす。
type CustomerService interface {
	List(ctx context.Context, actor platform.Actor, p customer.ListParams) ([]customer.Customer, string, error)
	Get(ctx context.Context, actor platform.Actor, id string) (customer.Customer, error)
	Create(ctx context.Context, actor platform.Actor, in customer.CreateInput) (customer.Customer, error)
	Update(ctx context.Context, actor platform.Actor, id string, in customer.UpdateInput) (customer.Customer, error)
	PutPrices(ctx context.Context, actor platform.Actor, customerID string, items []customer.PriceInput) ([]customer.CustomerPrice, error)
}

// ProductService は、ハンドラが使う商品の境界。*product.Service がこれを満たす。
type ProductService interface {
	List(ctx context.Context, actor platform.Actor, p product.ListParams) ([]product.Product, string, error)
	Get(ctx context.Context, actor platform.Actor, id string) (product.Product, error)
	Create(ctx context.Context, actor platform.Actor, in product.CreateInput) (product.Product, error)
	Update(ctx context.Context, actor platform.Actor, id string, in product.UpdateInput) (product.Product, error)
}

// InventoryService は、ハンドラが使う倉庫・在庫・入荷・棚卸調整の境界。*inventory.Service がこれを満たす。
type InventoryService interface {
	ListWarehouses(ctx context.Context, actor platform.Actor, p inventory.ListParams) ([]inventory.Warehouse, string, error)
	GetWarehouse(ctx context.Context, actor platform.Actor, id string) (inventory.Warehouse, error)
	CreateWarehouse(ctx context.Context, actor platform.Actor, in inventory.CreateWarehouseInput) (inventory.Warehouse, error)
	UpdateWarehouse(ctx context.Context, actor platform.Actor, id string, in inventory.UpdateWarehouseInput) (inventory.Warehouse, error)
	ListStocks(ctx context.Context, actor platform.Actor, f inventory.StockFilter) ([]inventory.Stock, string, error)
	GetStock(ctx context.Context, actor platform.Actor, warehouseID, productID string) (inventory.StockDetail, error)
	ListGoodsReceipts(ctx context.Context, actor platform.Actor, f inventory.ReceiptFilter) ([]inventory.GoodsReceipt, string, error)
	ReceiveGoods(ctx context.Context, actor platform.Actor, in inventory.ReceiveInput) (inventory.GoodsReceipt, error)
	ListStockAdjustments(ctx context.Context, actor platform.Actor, f inventory.ReceiptFilter) ([]inventory.StockAdjustment, string, error)
	AdjustStock(ctx context.Context, actor platform.Actor, in inventory.AdjustInput) (inventory.StockAdjustment, error)
}

// OrderService は、ハンドラが使う受注の境界。*order.Service がこれを満たす。
type OrderService interface {
	List(ctx context.Context, actor platform.Actor, f order.ListFilter) ([]order.SalesOrder, string, error)
	Get(ctx context.Context, actor platform.Actor, id string) (order.SalesOrder, error)
	Create(ctx context.Context, actor platform.Actor, in order.CreateInput) (order.SalesOrder, error)
	Update(ctx context.Context, actor platform.Actor, id string, in order.UpdateInput) (order.SalesOrder, error)
	Confirm(ctx context.Context, actor platform.Actor, id string) (order.SalesOrder, error)
	Cancel(ctx context.Context, actor platform.Actor, id string) (order.SalesOrder, error)
	Import(ctx context.Context, actor platform.Actor, r io.Reader) (order.ImportResult, error)
}

// ShippingService は、ハンドラが使う出荷の境界。*shipping.Service がこれを満たす。
type ShippingService interface {
	List(ctx context.Context, actor platform.Actor, f shipping.ListFilter) ([]shipping.Shipment, string, error)
	Get(ctx context.Context, actor platform.Actor, id string) (shipping.Shipment, error)
	Create(ctx context.Context, actor platform.Actor, in shipping.CreateInput) (shipping.Shipment, error)
	Update(ctx context.Context, actor platform.Actor, id string, in shipping.UpdateInput) (shipping.Shipment, error)
	Ship(ctx context.Context, actor platform.Actor, id string) (shipping.Shipment, error)
}

// BillingService は、ハンドラが使う締めと請求の境界。*billing.Service がこれを満たす。
type BillingService interface {
	ListClosings(ctx context.Context, actor platform.Actor, p billing.ListParams) ([]billing.Closing, string, error)
	RunClosing(ctx context.Context, actor platform.Actor, in billing.RunClosingInput) (billing.Closing, error)
	ListInvoices(ctx context.Context, actor platform.Actor, f billing.InvoiceFilter) ([]billing.Invoice, string, error)
	GetInvoice(ctx context.Context, actor platform.Actor, id string) (billing.Invoice, error)
	InvoicePDF(ctx context.Context, actor platform.Actor, id string) ([]byte, string, error)
	ExportInvoicesCSV(ctx context.Context, actor platform.Actor, f billing.InvoiceFilter) ([]byte, error)
}

// DashboardService は、ハンドラが使うダッシュボードの境界。*dashboard.Service がこれを満たす。
type DashboardService interface {
	Summary(ctx context.Context, actor platform.Actor) (dashboard.Summary, error)
}

// Deps はハンドラが使う依存。
type Deps struct {
	Users     UserService
	Customers CustomerService
	Products  ProductService
	Inventory InventoryService
	Orders    OrderService
	Shipments ShippingService
	Billing   BillingService
	Dashboard DashboardService
	Audit     audit.Store
	DevEmail  string
}

// api はハンドラが共有する状態。
type api struct {
	users     UserService
	customers CustomerService
	products  ProductService
	inventory InventoryService
	orders    OrderService
	shipments ShippingService
	billing   BillingService
	dashboard DashboardService
	audit     audit.Store
}

// NewHandler はルートを登録し、認証・認可のミドルウェアで包んだハンドラを返す。
// devEmail はローカル開発専用の AUTH_DEV_EMAIL の値。ヘッダがないときだけ使う。
func NewHandler(deps Deps) http.Handler {
	a := &api{
		users:     deps.Users,
		customers: deps.Customers,
		products:  deps.Products,
		inventory: deps.Inventory,
		orders:    deps.Orders,
		shipments: deps.Shipments,
		billing:   deps.Billing,
		dashboard: deps.Dashboard,
		audit:     deps.Audit,
	}

	mux := http.NewServeMux()
	// ヘルスチェックは ALB がコンテナに直接 /healthz を叩くので、/api の外に置く。
	mux.HandleFunc("GET /healthz", a.handleHealthz)
	mux.HandleFunc("GET /api/v1/me", a.handleMe)
	mux.HandleFunc("GET /api/v1/users", a.handleListUsers)
	mux.HandleFunc("POST /api/v1/users", a.handleInviteUser)
	mux.HandleFunc("PATCH /api/v1/users/{id}", a.handleUpdateUser)
	mux.HandleFunc("GET /api/v1/audit-logs", a.handleListAuditLogs)

	// マスタ: 取引先
	mux.HandleFunc("GET /api/v1/customers", a.handleListCustomers)
	mux.HandleFunc("POST /api/v1/customers", a.handleCreateCustomer)
	mux.HandleFunc("GET /api/v1/customers/{id}", a.handleGetCustomer)
	mux.HandleFunc("PATCH /api/v1/customers/{id}", a.handleUpdateCustomer)
	mux.HandleFunc("PUT /api/v1/customers/{id}/prices", a.handlePutCustomerPrices)

	// マスタ: 商品
	mux.HandleFunc("GET /api/v1/products", a.handleListProducts)
	mux.HandleFunc("POST /api/v1/products", a.handleCreateProduct)
	mux.HandleFunc("GET /api/v1/products/{id}", a.handleGetProduct)
	mux.HandleFunc("PATCH /api/v1/products/{id}", a.handleUpdateProduct)

	// マスタ: 倉庫
	mux.HandleFunc("GET /api/v1/warehouses", a.handleListWarehouses)
	mux.HandleFunc("POST /api/v1/warehouses", a.handleCreateWarehouse)
	mux.HandleFunc("PATCH /api/v1/warehouses/{id}", a.handleUpdateWarehouse)

	// 在庫
	mux.HandleFunc("GET /api/v1/stocks", a.handleListStocks)
	mux.HandleFunc("GET /api/v1/stocks/{warehouse_id}/{product_id}", a.handleGetStock)
	mux.HandleFunc("GET /api/v1/goods-receipts", a.handleListGoodsReceipts)
	mux.HandleFunc("POST /api/v1/goods-receipts", a.handleReceiveGoods)
	mux.HandleFunc("GET /api/v1/stock-adjustments", a.handleListStockAdjustments)
	mux.HandleFunc("POST /api/v1/stock-adjustments", a.handleAdjustStock)

	// 受注
	mux.HandleFunc("GET /api/v1/sales-orders", a.handleListSalesOrders)
	mux.HandleFunc("POST /api/v1/sales-orders", a.handleCreateSalesOrder)
	mux.HandleFunc("GET /api/v1/sales-orders/{id}", a.handleGetSalesOrder)
	mux.HandleFunc("PATCH /api/v1/sales-orders/{id}", a.handleUpdateSalesOrder)
	mux.HandleFunc("POST /api/v1/sales-orders/{id}/confirm", a.handleConfirmSalesOrder)
	mux.HandleFunc("POST /api/v1/sales-orders/{id}/cancel", a.handleCancelSalesOrder)
	mux.HandleFunc("POST /api/v1/sales-orders/import", a.handleImportSalesOrders)

	// 出荷
	mux.HandleFunc("GET /api/v1/shipments", a.handleListShipments)
	mux.HandleFunc("POST /api/v1/shipments", a.handleCreateShipment)
	mux.HandleFunc("GET /api/v1/shipments/{id}", a.handleGetShipment)
	mux.HandleFunc("PATCH /api/v1/shipments/{id}", a.handleUpdateShipment)
	mux.HandleFunc("POST /api/v1/shipments/{id}/ship", a.handleShipShipment)

	// 締めと請求
	mux.HandleFunc("GET /api/v1/closings", a.handleListClosings)
	mux.HandleFunc("POST /api/v1/closings", a.handleRunClosing)
	mux.HandleFunc("GET /api/v1/invoices", a.handleListInvoices)
	// リテラルの export.csv は ServeMux が {id} より優先する。読みやすいよう先に登録する。
	mux.HandleFunc("GET /api/v1/invoices/export.csv", a.handleExportInvoicesCSV)
	mux.HandleFunc("GET /api/v1/invoices/{id}", a.handleGetInvoice)
	mux.HandleFunc("GET /api/v1/invoices/{id}/pdf", a.handleInvoicePDF)

	// その他
	mux.HandleFunc("GET /api/v1/dashboard/summary", a.handleDashboardSummary)

	return auth.Middleware(deps.Users, deps.DevEmail, mux)
}

// actor は、context の Identity を user パッケージの Actor に変える。
func actor(ctx context.Context) user.Actor {
	id, _ := auth.IdentityFromContext(ctx)
	return user.Actor{
		UserID:   id.UserID,
		TenantID: id.TenantID,
		Email:    id.Email,
		Role:     id.Role,
	}
}

// platformActor は、context の Identity を業務パッケージ共通の Actor に変える。
func platformActor(ctx context.Context) platform.Actor {
	id, _ := auth.IdentityFromContext(ctx)
	return platform.Actor{
		UserID:   id.UserID,
		TenantID: id.TenantID,
		Email:    id.Email,
		Role:     string(id.Role),
	}
}

// meResponse は GET /api/v1/me の応答。
type meResponse struct {
	ID       string    `json:"id"`
	TenantID string    `json:"tenant_id"`
	Email    string    `json:"email"`
	Role     user.Role `json:"role"`
}

// listResponse は一覧の応答。続きがなければ next_cursor は null になる。
type listResponse[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

// errorResponse は API のエラー形式。
type errorResponse struct {
	Error errorBody `json:"error"`
}

// errorBody はエラーの中身。details は必要なときだけ入れる。
type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

// writeJSON は JSON をレスポンスに書く。
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// writeError はエラーを API のエラー形式で返す。
func writeError(w http.ResponseWriter, status int, code, message string, details any) {
	writeJSON(w, status, errorResponse{Error: errorBody{Code: code, Message: message, Details: details}})
}

// writeServiceError は、業務パッケージや保存先のエラーを HTTP の応答に変える。
// どれにも当てはまらないエラーは、ログに残して 500 にする(中身は応答に出さない)。
func writeServiceError(ctx context.Context, w http.ResponseWriter, err error) {
	var verr *platform.ValidationError
	var cerr *order.CreditLimitExceededError
	switch {
	case errors.As(err, &verr):
		writeError(w, http.StatusBadRequest, "validation_failed", platform.ErrValidation.Error(),
			[]platform.ValidationError{{Field: verr.Field, Reason: verr.Reason}})
	case errors.Is(err, user.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden", user.ErrForbidden.Error(), nil)
	case errors.Is(err, user.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", user.ErrNotFound.Error(), nil)
	case errors.Is(err, user.ErrValidation):
		writeError(w, http.StatusBadRequest, "validation_failed", user.ErrValidation.Error(), nil)
	case errors.Is(err, user.ErrConflict):
		writeError(w, http.StatusConflict, "already_exists", user.ErrConflict.Error(), nil)
	case errors.Is(err, user.ErrSelfChange), errors.Is(err, user.ErrLastAdmin):
		writeError(w, http.StatusConflict, "invalid_transition", err.Error(), nil)
	// ここから下は業務パッケージ共通のエラー(platform)の対応。
	case errors.Is(err, platform.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden", platform.ErrForbidden.Error(), nil)
	case errors.Is(err, platform.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", platform.ErrNotFound.Error(), nil)
	case errors.Is(err, platform.ErrValidation):
		writeError(w, http.StatusBadRequest, "validation_failed", platform.ErrValidation.Error(), nil)
	case errors.Is(err, platform.ErrConflict):
		writeError(w, http.StatusConflict, "already_exists", platform.ErrConflict.Error(), nil)
	case errors.Is(err, platform.ErrInvalidTransition):
		writeError(w, http.StatusConflict, "invalid_transition", err.Error(), nil)
	case errors.Is(err, platform.ErrInsufficientAllocation):
		writeError(w, http.StatusUnprocessableEntity, "insufficient_allocation", err.Error(), nil)
	case errors.As(err, &cerr):
		writeError(w, http.StatusUnprocessableEntity, "credit_limit_exceeded", err.Error(),
			[]map[string]any{{
				"field":     "total",
				"reason":    "credit_limit",
				"limit":     cerr.Limit,
				"current":   cerr.Current,
				"requested": cerr.Requested,
			}})
	case errors.Is(err, platform.ErrInvalidCursor):
		writeError(w, http.StatusBadRequest, "validation_failed", platform.ErrInvalidCursor.Error(),
			[]platform.ValidationError{{Field: "cursor", Reason: "invalid"}})
	default:
		slog.ErrorContext(ctx, "リクエストの処理に失敗した", "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "サーバーエラー", nil)
	}
}

// parseLimit は一覧の limit を解釈する。空なら 20。1〜100 の整数でなければ ok が false。
func parseLimit(raw string) (limit int, ok bool) {
	if raw == "" {
		return 20, true
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 100 {
		return 0, false
	}
	return n, true
}

// decodeJSON はリクエストの JSON を 1 つ読み取る。上限 64 KiB、未知の項目は拒否する。
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	// 1 つの JSON の後に余分なデータがあれば解釈できないものとして扱う。
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("JSON の後に余分なデータがある")
	}
	return nil
}

// handleHealthz はヘルスチェックに応答する。認証なしで通る。
func (a *api) handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("ok"))
}

// handleMe は認証済みのユーザーの情報を返す。全ロールで呼べる。
func (a *api) handleMe(w http.ResponseWriter, r *http.Request) {
	id, _ := auth.IdentityFromContext(r.Context())
	writeJSON(w, http.StatusOK, meResponse{
		ID:       id.UserID,
		TenantID: id.TenantID,
		Email:    id.Email,
		Role:     id.Role,
	})
}

// handleListUsers はテナントのユーザー一覧を返す。admin のみ。
func (a *api) handleListUsers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()

	limit, ok := parseLimit(q.Get("limit"))
	if !ok {
		writeError(w, http.StatusBadRequest, "validation_failed", user.ErrValidation.Error(),
			[]user.ValidationError{{Field: "limit", Reason: "invalid"}})
		return
	}

	items, nextCursor, err := a.users.List(ctx, actor(ctx), user.ListParams{
		Limit:  limit,
		Cursor: q.Get("cursor"),
	})
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	if items == nil {
		items = []user.User{}
	}
	writeJSON(w, http.StatusOK, newListResponse(items, nextCursor))
}

// handleInviteUser はユーザーを招待する。admin のみ。
func (a *api) handleInviteUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in user.InviteInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "validation_failed", "リクエストの JSON を解釈できない", nil)
		return
	}

	u, err := a.users.Invite(ctx, actor(ctx), in)
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

// handleUpdateUser はユーザーの表示名・ロール・状態を変更する。admin のみ。
func (a *api) handleUpdateUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in user.UpdateInput
	if err := decodeJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "validation_failed", "リクエストの JSON を解釈できない", nil)
		return
	}

	u, err := a.users.Update(ctx, actor(ctx), r.PathValue("id"), in)
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// handleListAuditLogs はテナントの監査ログの一覧を返す。admin のみ。
func (a *api) handleListAuditLogs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id, _ := auth.IdentityFromContext(ctx)
	q := r.URL.Query()

	limit, ok := parseLimit(q.Get("limit"))
	if !ok {
		writeError(w, http.StatusBadRequest, "validation_failed", user.ErrValidation.Error(),
			[]user.ValidationError{{Field: "limit", Reason: "invalid"}})
		return
	}

	// from はその日の 0 時(UTC)以上、to は翌日の 0 時(UTC)未満で絞る。
	var from, to time.Time
	if raw := q.Get("from"); raw != "" {
		d, err := time.Parse("2006-01-02", raw)
		if err != nil {
			writeInvalidField(w, "from")
			return
		}
		from = d.UTC()
	}
	if raw := q.Get("to"); raw != "" {
		d, err := time.Parse("2006-01-02", raw)
		if err != nil {
			writeInvalidField(w, "to")
			return
		}
		to = d.UTC().AddDate(0, 0, 1)
	}

	items, nextCursor, err := a.audit.List(ctx, id.TenantID, audit.Filter{
		EntityType: q.Get("entity_type"),
		EntityID:   q.Get("entity_id"),
		From:       from,
		To:         to,
		Limit:      limit,
		Cursor:     q.Get("cursor"),
	})
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	if items == nil {
		items = []audit.Entry{}
	}
	writeJSON(w, http.StatusOK, newListResponse(items, nextCursor))
}

// newListResponse は一覧の応答を作る。nextCursor が空なら next_cursor は null になる。
func newListResponse[T any](items []T, nextCursor string) listResponse[T] {
	var next *string
	if nextCursor != "" {
		next = &nextCursor
	}
	return listResponse[T]{Items: items, NextCursor: next}
}
