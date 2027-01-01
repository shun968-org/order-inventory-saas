package httpapi

import (
	"errors"
	"net/http"
	"testing"

	"example.com/order-inventory-saas/internal/inventory"
	"example.com/order-inventory-saas/internal/platform"
	"example.com/order-inventory-saas/internal/user"
)

func TestListWarehouses(t *testing.T) {
	// Arrange
	items := []inventory.Warehouse{{ID: "w1", Code: "W001", Name: "東京倉庫"}}
	fake := &fakeInventoryService{warehouses: items, warehousesNext: "w1"}
	h := newStage1Handler(t, stage1Deps{inventory: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/warehouses?limit=10&cursor=w0", "sales@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastList.Limit != 10 || fake.lastList.Cursor != "w0" {
		t.Fatalf("ページ指定が違う: %+v", fake.lastList)
	}
	if fake.lastActor.Role != platform.RoleSales {
		t.Fatalf("Actor が違う: %+v", fake.lastActor)
	}
	var body struct {
		Items      []inventory.Warehouse `json:"items"`
		NextCursor *string               `json:"next_cursor"`
	}
	decodeJSONBody(t, rec, &body)
	if len(body.Items) != 1 || body.Items[0].Code != "W001" {
		t.Fatalf("items が違う: %+v", body.Items)
	}
	if body.NextCursor == nil || *body.NextCursor != "w1" {
		t.Fatalf("next_cursor が違う: %v", body.NextCursor)
	}
}

func TestListWarehousesEmpty(t *testing.T) {
	// Arrange
	h := newStage1Handler(t, stage1Deps{})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/warehouses", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d", rec.Code)
	}
	assertEmptyList(t, rec)
}

func TestCreateWarehouse(t *testing.T) {
	// Arrange
	fake := &fakeInventoryService{createWH: inventory.Warehouse{ID: "w1", Code: "W001", Name: "東京倉庫"}}
	h := newStage1Handler(t, stage1Deps{inventory: fake})

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/warehouses", "admin@example.com", `{"code":"W001","name":"東京倉庫"}`)

	// Assert
	if rec.Code != http.StatusCreated {
		t.Fatalf("201 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	want := inventory.CreateWarehouseInput{Code: "W001", Name: "東京倉庫"}
	if fake.lastWHCreate != want {
		t.Fatalf("入力が違う: got %+v want %+v", fake.lastWHCreate, want)
	}
	var body inventory.Warehouse
	decodeJSONBody(t, rec, &body)
	if body.ID != "w1" || body.Code != "W001" {
		t.Fatalf("返した倉庫が違う: %+v", body)
	}
}

func TestUpdateWarehouse(t *testing.T) {
	// Arrange
	fake := &fakeInventoryService{updateWH: inventory.Warehouse{ID: "w1", Name: "新しい名前"}}
	h := newStage1Handler(t, stage1Deps{inventory: fake})

	// Act
	rec := do(t, h, http.MethodPatch, "/api/v1/warehouses/w1", "admin@example.com", `{"name":"新しい名前"}`)

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastID != "w1" || fake.lastWHUpdate.Name == nil || *fake.lastWHUpdate.Name != "新しい名前" {
		t.Fatalf("入力が違う: id=%q in=%+v", fake.lastID, fake.lastWHUpdate)
	}
	var body inventory.Warehouse
	decodeJSONBody(t, rec, &body)
	if body.Name != "新しい名前" {
		t.Fatalf("返した倉庫が違う: %+v", body)
	}
}

func TestListStocks(t *testing.T) {
	// Arrange
	items := []inventory.Stock{{WarehouseID: "w1", ProductID: "p1", OnHand: 10, Allocated: 2, Available: 8}}
	fake := &fakeInventoryService{stocks: items, stocksNext: "s1"}
	h := newStage1Handler(t, stage1Deps{inventory: fake})

	// Act
	rec := do(t, h, http.MethodGet,
		"/api/v1/stocks?warehouse_id=w1&product_id=p1&available_lt=10&limit=30&cursor=s0",
		"warehouse@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	f := fake.lastStockF
	if f.WarehouseID != "w1" || f.ProductID != "p1" || f.Limit != 30 || f.Cursor != "s0" {
		t.Fatalf("絞り込みが違う: %+v", f)
	}
	if f.AvailableLt == nil || *f.AvailableLt != 10 {
		t.Fatalf("available_lt が違う: %v", f.AvailableLt)
	}
	var body struct {
		Items      []inventory.Stock `json:"items"`
		NextCursor *string           `json:"next_cursor"`
	}
	decodeJSONBody(t, rec, &body)
	if len(body.Items) != 1 || body.Items[0].Available != 8 {
		t.Fatalf("items が違う: %+v", body.Items)
	}
	if body.NextCursor == nil || *body.NextCursor != "s1" {
		t.Fatalf("next_cursor が違う: %v", body.NextCursor)
	}
}

func TestListStocksEmpty(t *testing.T) {
	// Arrange
	h := newStage1Handler(t, stage1Deps{})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/stocks", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d", rec.Code)
	}
	assertEmptyList(t, rec)
}

func TestListStocksInvalidAvailableLt(t *testing.T) {
	cases := []string{"abc", "1.5", "x10"}
	for _, raw := range cases {
		t.Run(raw, func(t *testing.T) {
			// Arrange
			fake := &fakeInventoryService{}
			h := newStage1Handler(t, stage1Deps{inventory: fake})

			// Act
			rec := do(t, h, http.MethodGet, "/api/v1/stocks?available_lt="+raw, "admin@example.com", "")

			// Assert
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("400 のはず: got %d (%s)", rec.Code, rec.Body.String())
			}
			body := decodeError(t, rec)
			if body.Error.Code != "validation_failed" || len(body.Error.Details) != 1 ||
				body.Error.Details[0].Field != "available_lt" || body.Error.Details[0].Reason != "invalid" {
				t.Fatalf("エラーが違う: %+v", body.Error)
			}
			if fake.called {
				t.Fatal("available_lt が不正なら業務層を呼ばない")
			}
		})
	}
}

func TestListStocksInvalidLimit(t *testing.T) {
	// Arrange
	fake := &fakeInventoryService{}
	h := newStage1Handler(t, stage1Deps{inventory: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/stocks?limit=abc", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("400 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	body := decodeError(t, rec)
	if body.Error.Code != "validation_failed" || len(body.Error.Details) != 1 ||
		body.Error.Details[0].Field != "limit" || body.Error.Details[0].Reason != "invalid" {
		t.Fatalf("エラーが違う: %+v", body.Error)
	}
	if fake.called {
		t.Fatal("limit が不正なら業務層を呼ばない")
	}
}

func TestGetStock(t *testing.T) {
	// Arrange
	detail := inventory.StockDetail{
		Stock:       inventory.Stock{WarehouseID: "w1", ProductID: "p1", OnHand: 10, Allocated: 3, Available: 7},
		Allocations: []inventory.AllocationView{{ID: "a1", SalesOrderID: "o1", OrderNo: "SO-202701-0001", Quantity: 3}},
	}
	fake := &fakeInventoryService{stockDetail: detail}
	h := newStage1Handler(t, stage1Deps{inventory: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/stocks/w1/p1", "sales@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastWHID != "w1" || fake.lastProductID != "p1" {
		t.Fatalf("ID が違う: w=%q p=%q", fake.lastWHID, fake.lastProductID)
	}
	var body inventory.StockDetail
	decodeJSONBody(t, rec, &body)
	if body.WarehouseID != "w1" || body.Available != 7 || len(body.Allocations) != 1 || body.Allocations[0].ID != "a1" {
		t.Fatalf("返した在庫の詳細が違う: %+v", body)
	}
}

func TestListGoodsReceipts(t *testing.T) {
	// Arrange
	items := []inventory.GoodsReceipt{{ID: "g1", WarehouseID: "w1", ProductID: "p1", Quantity: 5, ReceivedOn: "2027-01-05"}}
	fake := &fakeInventoryService{receipts: items, receiptsNext: "g1"}
	h := newStage1Handler(t, stage1Deps{inventory: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/goods-receipts?warehouse_id=w1&product_id=p1&limit=15&cursor=g0",
		"warehouse@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	f := fake.lastReceiptF
	if f.WarehouseID != "w1" || f.ProductID != "p1" || f.Limit != 15 || f.Cursor != "g0" {
		t.Fatalf("絞り込みが違う: %+v", f)
	}
	var body struct {
		Items      []inventory.GoodsReceipt `json:"items"`
		NextCursor *string                  `json:"next_cursor"`
	}
	decodeJSONBody(t, rec, &body)
	if len(body.Items) != 1 || body.Items[0].ID != "g1" || body.Items[0].Quantity != 5 {
		t.Fatalf("items が違う: %+v", body.Items)
	}
	if body.NextCursor == nil || *body.NextCursor != "g1" {
		t.Fatalf("next_cursor が違う: %v", body.NextCursor)
	}
}

func TestListGoodsReceiptsEmpty(t *testing.T) {
	// Arrange
	h := newStage1Handler(t, stage1Deps{})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/goods-receipts", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d", rec.Code)
	}
	assertEmptyList(t, rec)
}

func TestReceiveGoods(t *testing.T) {
	// Arrange
	fake := &fakeInventoryService{receiveResult: inventory.GoodsReceipt{ID: "g1", WarehouseID: "w1", ProductID: "p1", Quantity: 5}}
	h := newStage1Handler(t, stage1Deps{inventory: fake})

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/goods-receipts", "warehouse@example.com",
		`{"warehouse_id":"w1","product_id":"p1","quantity":5,"received_on":"2027-01-05","note":"入荷"}`)

	// Assert
	if rec.Code != http.StatusCreated {
		t.Fatalf("201 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	want := inventory.ReceiveInput{WarehouseID: "w1", ProductID: "p1", Quantity: 5, ReceivedOn: "2027-01-05", Note: "入荷"}
	if fake.lastReceive != want {
		t.Fatalf("入力が違う: got %+v want %+v", fake.lastReceive, want)
	}
	var body inventory.GoodsReceipt
	decodeJSONBody(t, rec, &body)
	if body.ID != "g1" || body.Quantity != 5 {
		t.Fatalf("返した入荷が違う: %+v", body)
	}
}

func TestListStockAdjustments(t *testing.T) {
	// Arrange
	items := []inventory.StockAdjustment{{ID: "a1", WarehouseID: "w1", ProductID: "p1", OnHandBefore: 5, OnHandAfter: 4}}
	fake := &fakeInventoryService{adjustments: items, adjustNext: "a1"}
	h := newStage1Handler(t, stage1Deps{inventory: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/stock-adjustments?warehouse_id=w1&product_id=p1&limit=15&cursor=a0",
		"sales@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	f := fake.lastReceiptF
	if f.WarehouseID != "w1" || f.ProductID != "p1" || f.Limit != 15 || f.Cursor != "a0" {
		t.Fatalf("絞り込みが違う: %+v", f)
	}
	var body struct {
		Items      []inventory.StockAdjustment `json:"items"`
		NextCursor *string                     `json:"next_cursor"`
	}
	decodeJSONBody(t, rec, &body)
	if len(body.Items) != 1 || body.Items[0].ID != "a1" || body.Items[0].OnHandAfter != 4 {
		t.Fatalf("items が違う: %+v", body.Items)
	}
	if body.NextCursor == nil || *body.NextCursor != "a1" {
		t.Fatalf("next_cursor が違う: %v", body.NextCursor)
	}
}

func TestListStockAdjustmentsEmpty(t *testing.T) {
	// Arrange
	h := newStage1Handler(t, stage1Deps{})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/stock-adjustments", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d", rec.Code)
	}
	assertEmptyList(t, rec)
}

func TestAdjustStock(t *testing.T) {
	// Arrange
	fake := &fakeInventoryService{adjustResult: inventory.StockAdjustment{ID: "a1", WarehouseID: "w1", ProductID: "p1", OnHandAfter: 4}}
	h := newStage1Handler(t, stage1Deps{inventory: fake})

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/stock-adjustments", "admin@example.com",
		`{"warehouse_id":"w1","product_id":"p1","on_hand_after":4,"reason":"棚卸"}`)

	// Assert
	if rec.Code != http.StatusCreated {
		t.Fatalf("201 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	want := inventory.AdjustInput{WarehouseID: "w1", ProductID: "p1", OnHandAfter: 4, Reason: "棚卸"}
	if fake.lastAdjust != want {
		t.Fatalf("入力が違う: got %+v want %+v", fake.lastAdjust, want)
	}
	var body inventory.StockAdjustment
	decodeJSONBody(t, rec, &body)
	if body.ID != "a1" || body.OnHandAfter != 4 {
		t.Fatalf("返した棚卸調整が違う: %+v", body)
	}
}

func TestInventoryRoleRestrictions(t *testing.T) {
	cases := []struct {
		name    string
		method  string
		path    string
		body    string
		allowed []user.Role
	}{
		{"GET /warehouses", http.MethodGet, "/api/v1/warehouses", "", []user.Role{user.RoleAdmin, user.RoleSales, user.RoleWarehouse}},
		{"POST /warehouses", http.MethodPost, "/api/v1/warehouses", `{"code":"W1","name":"n"}`, []user.Role{user.RoleAdmin}},
		{"PATCH /warehouses/{id}", http.MethodPatch, "/api/v1/warehouses/w1", `{"name":"n"}`, []user.Role{user.RoleAdmin}},
		{"GET /stocks", http.MethodGet, "/api/v1/stocks", "", []user.Role{user.RoleAdmin, user.RoleSales, user.RoleWarehouse}},
		{"GET /stocks/{warehouse_id}/{product_id}", http.MethodGet, "/api/v1/stocks/w1/p1", "", []user.Role{user.RoleAdmin, user.RoleSales, user.RoleWarehouse}},
		{"GET /goods-receipts", http.MethodGet, "/api/v1/goods-receipts", "", []user.Role{user.RoleAdmin, user.RoleSales, user.RoleWarehouse}},
		{"POST /goods-receipts", http.MethodPost, "/api/v1/goods-receipts", `{"warehouse_id":"w1","product_id":"p1","quantity":1,"received_on":"2027-01-05"}`, []user.Role{user.RoleAdmin, user.RoleWarehouse}},
		{"GET /stock-adjustments", http.MethodGet, "/api/v1/stock-adjustments", "", []user.Role{user.RoleAdmin, user.RoleSales, user.RoleWarehouse}},
		{"POST /stock-adjustments", http.MethodPost, "/api/v1/stock-adjustments", `{"warehouse_id":"w1","product_id":"p1","on_hand_after":1,"reason":"r"}`, []user.Role{user.RoleAdmin, user.RoleWarehouse}},
	}
	emails := map[user.Role]string{
		user.RoleAdmin:     "admin@example.com",
		user.RoleSales:     "sales@example.com",
		user.RoleWarehouse: "warehouse@example.com",
	}
	for _, tc := range cases {
		for role, email := range emails {
			t.Run(tc.name+"/"+string(role), func(t *testing.T) {
				// Arrange
				fake := &fakeInventoryService{}
				h := newStage1Handler(t, stage1Deps{inventory: fake})

				// Act
				rec := do(t, h, tc.method, tc.path, email, tc.body)

				// Assert
				allowed := false
				for _, r := range tc.allowed {
					if r == role {
						allowed = true
					}
				}
				if allowed {
					if rec.Code == http.StatusForbidden {
						t.Fatalf("許可されるロールのはず: got 403 (%s)", rec.Body.String())
					}
					if !fake.called {
						t.Fatal("許可されるロールでは業務層が呼ばれるはず")
					}
					return
				}
				if rec.Code != http.StatusForbidden {
					t.Fatalf("403 のはず: got %d (%s)", rec.Code, rec.Body.String())
				}
				if fake.called {
					t.Fatal("権限のないロールでは業務層を呼ばない")
				}
			})
		}
	}
}

func TestInventoryServiceErrors(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantDetail *platform.ValidationError
	}{
		{"見つからない", inventory.ErrNotFound, http.StatusNotFound, "not_found", nil},
		{"項目の検証エラー", &platform.ValidationError{Field: "quantity", Reason: "out_of_range"}, http.StatusBadRequest, "validation_failed", &platform.ValidationError{Field: "quantity", Reason: "out_of_range"}},
		{"すでにある", inventory.ErrConflict, http.StatusConflict, "already_exists", nil},
		{"状態の遷移不可", platform.ErrInvalidTransition, http.StatusConflict, "invalid_transition", nil},
		{"引当不足", platform.ErrInsufficientAllocation, http.StatusUnprocessableEntity, "insufficient_allocation", nil},
		{"カーソルが不正", platform.ErrInvalidCursor, http.StatusBadRequest, "validation_failed", &platform.ValidationError{Field: "cursor", Reason: "invalid"}},
		{"想定外", errors.New("DB の中身に関わるエラー"), http.StatusInternalServerError, "internal", nil},
	}

	endpoints := []struct {
		name   string
		method string
		path   string
		body   string
		setErr func(f *fakeInventoryService, err error)
	}{
		{"GET /warehouses", http.MethodGet, "/api/v1/warehouses", "", func(f *fakeInventoryService, err error) { f.listErr = err }},
		{"POST /warehouses", http.MethodPost, "/api/v1/warehouses", `{"code":"W1","name":"n"}`, func(f *fakeInventoryService, err error) { f.createWHErr = err }},
		{"PATCH /warehouses/{id}", http.MethodPatch, "/api/v1/warehouses/w1", `{"name":"n"}`, func(f *fakeInventoryService, err error) { f.updateWHErr = err }},
		{"GET /stocks", http.MethodGet, "/api/v1/stocks", "", func(f *fakeInventoryService, err error) { f.stocksErr = err }},
		{"GET /stocks/{warehouse_id}/{product_id}", http.MethodGet, "/api/v1/stocks/w1/p1", "", func(f *fakeInventoryService, err error) { f.stockErr = err }},
		{"GET /goods-receipts", http.MethodGet, "/api/v1/goods-receipts", "", func(f *fakeInventoryService, err error) { f.receiptsErr = err }},
		{"POST /goods-receipts", http.MethodPost, "/api/v1/goods-receipts", `{"warehouse_id":"w1","product_id":"p1","quantity":1,"received_on":"2027-01-05"}`, func(f *fakeInventoryService, err error) { f.receiveErr = err }},
		{"GET /stock-adjustments", http.MethodGet, "/api/v1/stock-adjustments", "", func(f *fakeInventoryService, err error) { f.adjustListErr = err }},
		{"POST /stock-adjustments", http.MethodPost, "/api/v1/stock-adjustments", `{"warehouse_id":"w1","product_id":"p1","on_hand_after":1,"reason":"r"}`, func(f *fakeInventoryService, err error) { f.adjustErr = err }},
	}

	for _, ep := range endpoints {
		for _, tc := range cases {
			t.Run(ep.name+"/"+tc.name, func(t *testing.T) {
				// Arrange
				fake := &fakeInventoryService{}
				ep.setErr(fake, tc.err)
				h := newStage1Handler(t, stage1Deps{inventory: fake})

				// Act
				rec := do(t, h, ep.method, ep.path, "admin@example.com", ep.body)

				// Assert
				if rec.Code != tc.wantStatus {
					t.Fatalf("%d のはず: got %d (%s)", tc.wantStatus, rec.Code, rec.Body.String())
				}
				body := decodeError(t, rec)
				if body.Error.Code != tc.wantCode {
					t.Fatalf("code は %q のはず: got %q", tc.wantCode, body.Error.Code)
				}
				if tc.wantDetail != nil {
					if len(body.Error.Details) != 1 || body.Error.Details[0] != *tc.wantDetail {
						t.Fatalf("details が違う: %+v", body.Error.Details)
					}
				}
				if tc.wantCode == "invalid_transition" || tc.wantCode == "insufficient_allocation" {
					if body.Error.Message != tc.err.Error() {
						t.Fatalf("message はエラー文言のはず: got %q want %q", body.Error.Message, tc.err.Error())
					}
				}
			})
		}
	}
}

func TestInventoryBadJSONIs400(t *testing.T) {
	cases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"POST warehouses 未知の項目", http.MethodPost, "/api/v1/warehouses", `{"code":"W1","name":"n","extra":1}`},
		{"PATCH warehouses 壊れた JSON", http.MethodPatch, "/api/v1/warehouses/w1", `{"name":`},
		{"POST goods-receipts 未知の項目", http.MethodPost, "/api/v1/goods-receipts", `{"warehouse_id":"w1","extra":1}`},
		{"POST stock-adjustments 未知の項目", http.MethodPost, "/api/v1/stock-adjustments", `{"warehouse_id":"w1","extra":1}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			fake := &fakeInventoryService{}
			h := newStage1Handler(t, stage1Deps{inventory: fake})

			// Act
			rec := do(t, h, tc.method, tc.path, "admin@example.com", tc.body)

			// Assert
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("400 のはず: got %d (%s)", rec.Code, rec.Body.String())
			}
			if body := decodeError(t, rec); body.Error.Code != "validation_failed" {
				t.Fatalf("code は validation_failed のはず: got %q", body.Error.Code)
			}
			if fake.called {
				t.Fatal("JSON が不正なら業務層を呼ばない")
			}
		})
	}
}
