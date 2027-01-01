package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/customer"
	"example.com/order-inventory-saas/internal/inventory"
	"example.com/order-inventory-saas/internal/order"
	"example.com/order-inventory-saas/internal/platform"
	"example.com/order-inventory-saas/internal/product"
	"example.com/order-inventory-saas/internal/shipping"
	"example.com/order-inventory-saas/internal/user"
)

// fakeUserService は UserService のテスト用の実装。
// 業務層の実装に依存せず、返す値とエラー、受け取った引数を記録する。
type fakeUserService struct {
	users map[string]user.User

	listItems []user.User
	listNext  string
	listErr   error

	inviteResult user.User
	inviteErr    error

	updateResult user.User
	updateErr    error

	// 受け取った引数
	listCalled   bool
	listActor    user.Actor
	listParams   user.ListParams
	inviteCalled bool
	inviteActor  user.Actor
	inviteInput  user.InviteInput
	updateCalled bool
	updateActor  user.Actor
	updateID     string
	updateInput  user.UpdateInput
}

func (f *fakeUserService) FindByEmail(_ context.Context, email string) (user.User, error) {
	u, ok := f.users[user.NormalizeEmail(email)]
	if !ok {
		return user.User{}, user.ErrNotFound
	}
	return u, nil
}

func (f *fakeUserService) List(_ context.Context, actor user.Actor, p user.ListParams) ([]user.User, string, error) {
	f.listCalled = true
	f.listActor = actor
	f.listParams = p
	if f.listErr != nil {
		return nil, "", f.listErr
	}
	return f.listItems, f.listNext, nil
}

func (f *fakeUserService) Invite(_ context.Context, actor user.Actor, in user.InviteInput) (user.User, error) {
	f.inviteCalled = true
	f.inviteActor = actor
	f.inviteInput = in
	if f.inviteErr != nil {
		return user.User{}, f.inviteErr
	}
	return f.inviteResult, nil
}

func (f *fakeUserService) Update(_ context.Context, actor user.Actor, id string, in user.UpdateInput) (user.User, error) {
	f.updateCalled = true
	f.updateActor = actor
	f.updateID = id
	f.updateInput = in
	if f.updateErr != nil {
		return user.User{}, f.updateErr
	}
	return f.updateResult, nil
}

// fakeAuditStore は audit.Store のテスト用の実装。
type fakeAuditStore struct {
	items []audit.Entry
	next  string
	err   error

	called       bool
	lastTenantID string
	lastFilter   audit.Filter
}

func (f *fakeAuditStore) List(_ context.Context, tenantID string, filter audit.Filter) ([]audit.Entry, string, error) {
	f.called = true
	f.lastTenantID = tenantID
	f.lastFilter = filter
	if f.err != nil {
		return nil, "", f.err
	}
	return f.items, f.next, nil
}

// oidcHeader は、ALB が付ける x-amzn-oidc-data と同じ形の JWT を作る。
// 署名は検証しないので、中身は適当でよい。
func oidcHeader(email string) string {
	payload, _ := json.Marshal(map[string]string{"email": email})
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	return header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".signature"
}

// testUser はテスト用の有効なユーザーを作る。
func testUser(email string, role user.Role) user.User {
	return user.User{
		ID:          "id-" + email,
		TenantID:    "tenant-1",
		Email:       user.NormalizeEmail(email),
		DisplayName: "表示名",
		Role:        role,
		Status:      user.StatusActive,
	}
}

// newTestHandler は、指定したユーザーを入れたフェイクでハンドラを作る。
func newTestHandler(t *testing.T, svc *fakeUserService, auditStore *fakeAuditStore, devEmail string) http.Handler {
	t.Helper()
	if auditStore == nil {
		auditStore = &fakeAuditStore{}
	}
	return NewHandler(Deps{Users: svc, Audit: auditStore, DevEmail: devEmail})
}

// do はリクエストを送り、レスポンスの記録を返す。email が空なら OIDC ヘッダを付けない。
func do(t *testing.T, h http.Handler, method, path, email, body string) *httptest.ResponseRecorder {
	t.Helper()
	var req *http.Request
	if body == "" {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
	}
	if email != "" {
		req.Header.Set("x-amzn-oidc-data", oidcHeader(email))
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// errorBodyResp はエラー応答の形。
type errorBodyResp struct {
	Error struct {
		Code    string                     `json:"code"`
		Message string                     `json:"message"`
		Details []platform.ValidationError `json:"details"`
	} `json:"error"`
}

// decodeError はエラー応答の JSON を読む。
func decodeError(t *testing.T, rec *httptest.ResponseRecorder) errorBodyResp {
	t.Helper()
	var body errorBodyResp
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("エラーの JSON を解釈できない: %v (%s)", err, rec.Body.String())
	}
	return body
}

// fakeCustomerService は CustomerService のテスト用の実装。
type fakeCustomerService struct {
	listItems    []customer.Customer
	listNext     string
	listErr      error
	getResult    customer.Customer
	getErr       error
	createResult customer.Customer
	createErr    error
	updateResult customer.Customer
	updateErr    error
	pricesResult []customer.CustomerPrice
	pricesErr    error

	called       bool
	lastActor    platform.Actor
	lastList     customer.ListParams
	lastID       string
	lastCreate   customer.CreateInput
	lastUpdate   customer.UpdateInput
	lastPrices   []customer.PriceInput
	pricesCallID string
}

func (f *fakeCustomerService) List(_ context.Context, actor platform.Actor, p customer.ListParams) ([]customer.Customer, string, error) {
	f.called, f.lastActor, f.lastList = true, actor, p
	if f.listErr != nil {
		return nil, "", f.listErr
	}
	return f.listItems, f.listNext, nil
}

func (f *fakeCustomerService) Get(_ context.Context, actor platform.Actor, id string) (customer.Customer, error) {
	f.called, f.lastActor, f.lastID = true, actor, id
	if f.getErr != nil {
		return customer.Customer{}, f.getErr
	}
	return f.getResult, nil
}

func (f *fakeCustomerService) Create(_ context.Context, actor platform.Actor, in customer.CreateInput) (customer.Customer, error) {
	f.called, f.lastActor, f.lastCreate = true, actor, in
	if f.createErr != nil {
		return customer.Customer{}, f.createErr
	}
	return f.createResult, nil
}

func (f *fakeCustomerService) Update(_ context.Context, actor platform.Actor, id string, in customer.UpdateInput) (customer.Customer, error) {
	f.called, f.lastActor, f.lastID, f.lastUpdate = true, actor, id, in
	if f.updateErr != nil {
		return customer.Customer{}, f.updateErr
	}
	return f.updateResult, nil
}

func (f *fakeCustomerService) PutPrices(_ context.Context, actor platform.Actor, customerID string, items []customer.PriceInput) ([]customer.CustomerPrice, error) {
	f.called, f.lastActor, f.pricesCallID, f.lastPrices = true, actor, customerID, items
	if f.pricesErr != nil {
		return nil, f.pricesErr
	}
	return f.pricesResult, nil
}

// fakeProductService は ProductService のテスト用の実装。
type fakeProductService struct {
	listItems    []product.Product
	listNext     string
	listErr      error
	getResult    product.Product
	getErr       error
	createResult product.Product
	createErr    error
	updateResult product.Product
	updateErr    error

	called     bool
	lastActor  platform.Actor
	lastList   product.ListParams
	lastID     string
	lastCreate product.CreateInput
	lastUpdate product.UpdateInput
}

func (f *fakeProductService) List(_ context.Context, actor platform.Actor, p product.ListParams) ([]product.Product, string, error) {
	f.called, f.lastActor, f.lastList = true, actor, p
	if f.listErr != nil {
		return nil, "", f.listErr
	}
	return f.listItems, f.listNext, nil
}

func (f *fakeProductService) Get(_ context.Context, actor platform.Actor, id string) (product.Product, error) {
	f.called, f.lastActor, f.lastID = true, actor, id
	if f.getErr != nil {
		return product.Product{}, f.getErr
	}
	return f.getResult, nil
}

func (f *fakeProductService) Create(_ context.Context, actor platform.Actor, in product.CreateInput) (product.Product, error) {
	f.called, f.lastActor, f.lastCreate = true, actor, in
	if f.createErr != nil {
		return product.Product{}, f.createErr
	}
	return f.createResult, nil
}

func (f *fakeProductService) Update(_ context.Context, actor platform.Actor, id string, in product.UpdateInput) (product.Product, error) {
	f.called, f.lastActor, f.lastID, f.lastUpdate = true, actor, id, in
	if f.updateErr != nil {
		return product.Product{}, f.updateErr
	}
	return f.updateResult, nil
}

// fakeInventoryService は InventoryService のテスト用の実装。
type fakeInventoryService struct {
	warehouses     []inventory.Warehouse
	warehousesNext string
	listErr        error
	warehouse      inventory.Warehouse
	warehouseErr   error
	createWH       inventory.Warehouse
	createWHErr    error
	updateWH       inventory.Warehouse
	updateWHErr    error
	stocks         []inventory.Stock
	stocksNext     string
	stocksErr      error
	stockDetail    inventory.StockDetail
	stockErr       error
	receipts       []inventory.GoodsReceipt
	receiptsNext   string
	receiptsErr    error
	receiveResult  inventory.GoodsReceipt
	receiveErr     error
	adjustments    []inventory.StockAdjustment
	adjustNext     string
	adjustListErr  error
	adjustResult   inventory.StockAdjustment
	adjustErr      error

	called        bool
	lastActor     platform.Actor
	lastList      inventory.ListParams
	lastID        string
	lastWHCreate  inventory.CreateWarehouseInput
	lastWHUpdate  inventory.UpdateWarehouseInput
	lastStockF    inventory.StockFilter
	lastWHID      string
	lastProductID string
	lastReceiptF  inventory.ReceiptFilter
	lastReceive   inventory.ReceiveInput
	lastAdjust    inventory.AdjustInput
}

func (f *fakeInventoryService) ListWarehouses(_ context.Context, actor platform.Actor, p inventory.ListParams) ([]inventory.Warehouse, string, error) {
	f.called, f.lastActor, f.lastList = true, actor, p
	if f.listErr != nil {
		return nil, "", f.listErr
	}
	return f.warehouses, f.warehousesNext, nil
}

func (f *fakeInventoryService) GetWarehouse(_ context.Context, actor platform.Actor, id string) (inventory.Warehouse, error) {
	f.called, f.lastActor, f.lastID = true, actor, id
	if f.warehouseErr != nil {
		return inventory.Warehouse{}, f.warehouseErr
	}
	return f.warehouse, nil
}

func (f *fakeInventoryService) CreateWarehouse(_ context.Context, actor platform.Actor, in inventory.CreateWarehouseInput) (inventory.Warehouse, error) {
	f.called, f.lastActor, f.lastWHCreate = true, actor, in
	if f.createWHErr != nil {
		return inventory.Warehouse{}, f.createWHErr
	}
	return f.createWH, nil
}

func (f *fakeInventoryService) UpdateWarehouse(_ context.Context, actor platform.Actor, id string, in inventory.UpdateWarehouseInput) (inventory.Warehouse, error) {
	f.called, f.lastActor, f.lastID, f.lastWHUpdate = true, actor, id, in
	if f.updateWHErr != nil {
		return inventory.Warehouse{}, f.updateWHErr
	}
	return f.updateWH, nil
}

func (f *fakeInventoryService) ListStocks(_ context.Context, actor platform.Actor, filter inventory.StockFilter) ([]inventory.Stock, string, error) {
	f.called, f.lastActor, f.lastStockF = true, actor, filter
	if f.stocksErr != nil {
		return nil, "", f.stocksErr
	}
	return f.stocks, f.stocksNext, nil
}

func (f *fakeInventoryService) GetStock(_ context.Context, actor platform.Actor, warehouseID, productID string) (inventory.StockDetail, error) {
	f.called, f.lastActor, f.lastWHID, f.lastProductID = true, actor, warehouseID, productID
	if f.stockErr != nil {
		return inventory.StockDetail{}, f.stockErr
	}
	return f.stockDetail, nil
}

func (f *fakeInventoryService) ListGoodsReceipts(_ context.Context, actor platform.Actor, filter inventory.ReceiptFilter) ([]inventory.GoodsReceipt, string, error) {
	f.called, f.lastActor, f.lastReceiptF = true, actor, filter
	if f.receiptsErr != nil {
		return nil, "", f.receiptsErr
	}
	return f.receipts, f.receiptsNext, nil
}

func (f *fakeInventoryService) ReceiveGoods(_ context.Context, actor platform.Actor, in inventory.ReceiveInput) (inventory.GoodsReceipt, error) {
	f.called, f.lastActor, f.lastReceive = true, actor, in
	if f.receiveErr != nil {
		return inventory.GoodsReceipt{}, f.receiveErr
	}
	return f.receiveResult, nil
}

func (f *fakeInventoryService) ListStockAdjustments(_ context.Context, actor platform.Actor, filter inventory.ReceiptFilter) ([]inventory.StockAdjustment, string, error) {
	f.called, f.lastActor, f.lastReceiptF = true, actor, filter
	if f.adjustListErr != nil {
		return nil, "", f.adjustListErr
	}
	return f.adjustments, f.adjustNext, nil
}

func (f *fakeInventoryService) AdjustStock(_ context.Context, actor platform.Actor, in inventory.AdjustInput) (inventory.StockAdjustment, error) {
	f.called, f.lastActor, f.lastAdjust = true, actor, in
	if f.adjustErr != nil {
		return inventory.StockAdjustment{}, f.adjustErr
	}
	return f.adjustResult, nil
}

// fakeOrderService は OrderService のテスト用の実装。
type fakeOrderService struct {
	listItems    []order.SalesOrder
	listNext     string
	listErr      error
	getResult    order.SalesOrder
	getErr       error
	createResult order.SalesOrder
	createErr    error
	updateResult order.SalesOrder
	updateErr    error
	confirmRes   order.SalesOrder
	confirmErr   error
	cancelRes    order.SalesOrder
	cancelErr    error

	called     bool
	lastActor  platform.Actor
	lastFilter order.ListFilter
	lastID     string
	lastCreate order.CreateInput
	lastUpdate order.UpdateInput
}

func (f *fakeOrderService) List(_ context.Context, actor platform.Actor, filter order.ListFilter) ([]order.SalesOrder, string, error) {
	f.called, f.lastActor, f.lastFilter = true, actor, filter
	if f.listErr != nil {
		return nil, "", f.listErr
	}
	return f.listItems, f.listNext, nil
}

func (f *fakeOrderService) Get(_ context.Context, actor platform.Actor, id string) (order.SalesOrder, error) {
	f.called, f.lastActor, f.lastID = true, actor, id
	if f.getErr != nil {
		return order.SalesOrder{}, f.getErr
	}
	return f.getResult, nil
}

func (f *fakeOrderService) Create(_ context.Context, actor platform.Actor, in order.CreateInput) (order.SalesOrder, error) {
	f.called, f.lastActor, f.lastCreate = true, actor, in
	if f.createErr != nil {
		return order.SalesOrder{}, f.createErr
	}
	return f.createResult, nil
}

func (f *fakeOrderService) Update(_ context.Context, actor platform.Actor, id string, in order.UpdateInput) (order.SalesOrder, error) {
	f.called, f.lastActor, f.lastID, f.lastUpdate = true, actor, id, in
	if f.updateErr != nil {
		return order.SalesOrder{}, f.updateErr
	}
	return f.updateResult, nil
}

func (f *fakeOrderService) Confirm(_ context.Context, actor platform.Actor, id string) (order.SalesOrder, error) {
	f.called, f.lastActor, f.lastID = true, actor, id
	if f.confirmErr != nil {
		return order.SalesOrder{}, f.confirmErr
	}
	return f.confirmRes, nil
}

func (f *fakeOrderService) Cancel(_ context.Context, actor platform.Actor, id string) (order.SalesOrder, error) {
	f.called, f.lastActor, f.lastID = true, actor, id
	if f.cancelErr != nil {
		return order.SalesOrder{}, f.cancelErr
	}
	return f.cancelRes, nil
}

// fakeShippingService は ShippingService のテスト用の実装。
type fakeShippingService struct {
	listItems    []shipping.Shipment
	listNext     string
	listErr      error
	getResult    shipping.Shipment
	getErr       error
	createResult shipping.Shipment
	createErr    error
	updateResult shipping.Shipment
	updateErr    error
	shipResult   shipping.Shipment
	shipErr      error

	called     bool
	lastActor  platform.Actor
	lastFilter shipping.ListFilter
	lastID     string
	lastCreate shipping.CreateInput
	lastUpdate shipping.UpdateInput
}

func (f *fakeShippingService) List(_ context.Context, actor platform.Actor, filter shipping.ListFilter) ([]shipping.Shipment, string, error) {
	f.called, f.lastActor, f.lastFilter = true, actor, filter
	if f.listErr != nil {
		return nil, "", f.listErr
	}
	return f.listItems, f.listNext, nil
}

func (f *fakeShippingService) Get(_ context.Context, actor platform.Actor, id string) (shipping.Shipment, error) {
	f.called, f.lastActor, f.lastID = true, actor, id
	if f.getErr != nil {
		return shipping.Shipment{}, f.getErr
	}
	return f.getResult, nil
}

func (f *fakeShippingService) Create(_ context.Context, actor platform.Actor, in shipping.CreateInput) (shipping.Shipment, error) {
	f.called, f.lastActor, f.lastCreate = true, actor, in
	if f.createErr != nil {
		return shipping.Shipment{}, f.createErr
	}
	return f.createResult, nil
}

func (f *fakeShippingService) Update(_ context.Context, actor platform.Actor, id string, in shipping.UpdateInput) (shipping.Shipment, error) {
	f.called, f.lastActor, f.lastID, f.lastUpdate = true, actor, id, in
	if f.updateErr != nil {
		return shipping.Shipment{}, f.updateErr
	}
	return f.updateResult, nil
}

func (f *fakeShippingService) Ship(_ context.Context, actor platform.Actor, id string) (shipping.Shipment, error) {
	f.called, f.lastActor, f.lastID = true, actor, id
	if f.shipErr != nil {
		return shipping.Shipment{}, f.shipErr
	}
	return f.shipResult, nil
}

// allRolesUsers は admin・sales・warehouse の 3 人を入れたユーザーの表を返す。
func allRolesUsers() map[string]user.User {
	return map[string]user.User{
		"admin@example.com":     testUser("admin@example.com", user.RoleAdmin),
		"sales@example.com":     testUser("sales@example.com", user.RoleSales),
		"warehouse@example.com": testUser("warehouse@example.com", user.RoleWarehouse),
	}
}

// stage1Deps は段階 1 のハンドラのテストで使う依存のまとまり。
type stage1Deps struct {
	customers *fakeCustomerService
	products  *fakeProductService
	inventory *fakeInventoryService
	orders    *fakeOrderService
	shipments *fakeShippingService
}

// newStage1Handler は、3 ロールのユーザーと段階 1 のフェイクを入れたハンドラを作る。
// nil の依存は空のフェイクに置き換える。
func newStage1Handler(t *testing.T, d stage1Deps) http.Handler {
	t.Helper()
	if d.customers == nil {
		d.customers = &fakeCustomerService{}
	}
	if d.products == nil {
		d.products = &fakeProductService{}
	}
	if d.inventory == nil {
		d.inventory = &fakeInventoryService{}
	}
	if d.orders == nil {
		d.orders = &fakeOrderService{}
	}
	if d.shipments == nil {
		d.shipments = &fakeShippingService{}
	}
	return NewHandler(Deps{
		Users:     &fakeUserService{users: allRolesUsers()},
		Customers: d.customers,
		Products:  d.products,
		Inventory: d.inventory,
		Orders:    d.orders,
		Shipments: d.shipments,
		Audit:     &fakeAuditStore{},
	})
}

// decodeJSONBody はレスポンスの JSON を dst に読み取る。
func decodeJSONBody(t *testing.T, rec *httptest.ResponseRecorder, dst any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), dst); err != nil {
		t.Fatalf("JSON を解釈できない: %v (%s)", err, rec.Body.String())
	}
}

// assertEmptyList は一覧の応答が空配列と null の next_cursor であることを確かめる。
func assertEmptyList(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	var body map[string]json.RawMessage
	decodeJSONBody(t, rec, &body)
	if string(body["items"]) != "[]" {
		t.Fatalf("items は空配列のはず: %s", body["items"])
	}
	if string(body["next_cursor"]) != "null" {
		t.Fatalf("next_cursor は null のはず: %s", body["next_cursor"])
	}
}
