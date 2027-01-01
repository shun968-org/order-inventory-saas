package httpapi

import (
	"errors"
	"net/http"
	"testing"

	"example.com/order-inventory-saas/internal/order"
	"example.com/order-inventory-saas/internal/platform"
	"example.com/order-inventory-saas/internal/user"
)

func TestListSalesOrders(t *testing.T) {
	// Arrange
	items := []order.SalesOrder{{ID: "o1", OrderNo: "SO-202701-0001", Status: order.StatusConfirmed, Total: 1100}}
	fake := &fakeOrderService{listItems: items, listNext: "o1"}
	h := newStage1Handler(t, stage1Deps{orders: fake})

	// Act
	rec := do(t, h, http.MethodGet,
		"/api/v1/sales-orders?status=confirmed&customer_id=c1&ordered_on_from=2027-01-01&ordered_on_to=2027-01-31&limit=10&cursor=o0",
		"sales@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	want := order.ListFilter{
		Status:        order.StatusConfirmed,
		CustomerID:    "c1",
		OrderedOnFrom: "2027-01-01",
		OrderedOnTo:   "2027-01-31",
		Limit:         10,
		Cursor:        "o0",
	}
	if fake.lastFilter != want {
		t.Fatalf("絞り込みが違う: got %+v want %+v", fake.lastFilter, want)
	}
	if fake.lastActor.Role != platform.RoleSales || fake.lastActor.UserID != "id-sales@example.com" {
		t.Fatalf("Actor が違う: %+v", fake.lastActor)
	}
	var body struct {
		Items      []order.SalesOrder `json:"items"`
		NextCursor *string            `json:"next_cursor"`
	}
	decodeJSONBody(t, rec, &body)
	if len(body.Items) != 1 || body.Items[0].OrderNo != "SO-202701-0001" || body.Items[0].Total != 1100 {
		t.Fatalf("items が違う: %+v", body.Items)
	}
	if body.NextCursor == nil || *body.NextCursor != "o1" {
		t.Fatalf("next_cursor が違う: %v", body.NextCursor)
	}
}

func TestListSalesOrdersEmpty(t *testing.T) {
	// Arrange
	h := newStage1Handler(t, stage1Deps{})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/sales-orders", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d", rec.Code)
	}
	assertEmptyList(t, rec)
}

func TestGetSalesOrder(t *testing.T) {
	// Arrange
	fake := &fakeOrderService{getResult: order.SalesOrder{ID: "o1", OrderNo: "SO-202701-0001", Status: order.StatusDraft}}
	h := newStage1Handler(t, stage1Deps{orders: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/sales-orders/o1", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastID != "o1" {
		t.Fatalf("ID が違う: got %q", fake.lastID)
	}
	var body order.SalesOrder
	decodeJSONBody(t, rec, &body)
	if body.ID != "o1" || body.OrderNo != "SO-202701-0001" {
		t.Fatalf("返した受注が違う: %+v", body)
	}
}

func TestCreateSalesOrder(t *testing.T) {
	// Arrange
	fake := &fakeOrderService{createResult: order.SalesOrder{ID: "o1", Status: order.StatusDraft}}
	h := newStage1Handler(t, stage1Deps{orders: fake})

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/sales-orders", "sales@example.com",
		`{"customer_id":"c1","ordered_on":"2027-01-05","requested_ship_on":"2027-01-10","lines":[{"product_id":"p1","quantity":10}]}`)

	// Assert
	if rec.Code != http.StatusCreated {
		t.Fatalf("201 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	in := fake.lastCreate
	if in.CustomerID != "c1" || in.OrderedOn != "2027-01-05" || in.RequestedShipOn == nil || *in.RequestedShipOn != "2027-01-10" {
		t.Fatalf("入力が違う: %+v", in)
	}
	if len(in.Lines) != 1 || in.Lines[0].ProductID != "p1" || in.Lines[0].Quantity != 10 || in.Lines[0].UnitPrice != nil {
		t.Fatalf("明細が違う: %+v", in.Lines)
	}
	var body order.SalesOrder
	decodeJSONBody(t, rec, &body)
	if body.ID != "o1" || body.Status != order.StatusDraft {
		t.Fatalf("返した受注が違う: %+v", body)
	}
}

func TestUpdateSalesOrder(t *testing.T) {
	// Arrange
	fake := &fakeOrderService{updateResult: order.SalesOrder{ID: "o1", Status: order.StatusDraft}}
	h := newStage1Handler(t, stage1Deps{orders: fake})

	// Act
	rec := do(t, h, http.MethodPatch, "/api/v1/sales-orders/o1", "admin@example.com",
		`{"customer_id":"c2","ordered_on":"2027-01-06","lines":[{"product_id":"p2","quantity":3}]}`)

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastID != "o1" || fake.lastUpdate.CustomerID != "c2" || len(fake.lastUpdate.Lines) != 1 {
		t.Fatalf("入力が違う: id=%q in=%+v", fake.lastID, fake.lastUpdate)
	}
	var body order.SalesOrder
	decodeJSONBody(t, rec, &body)
	if body.ID != "o1" {
		t.Fatalf("返した受注が違う: %+v", body)
	}
}

func TestConfirmSalesOrder(t *testing.T) {
	// Arrange
	fake := &fakeOrderService{confirmRes: order.SalesOrder{ID: "o1", Status: order.StatusConfirmed}}
	h := newStage1Handler(t, stage1Deps{orders: fake})

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/sales-orders/o1/confirm", "sales@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastID != "o1" || fake.lastActor.Role != platform.RoleSales {
		t.Fatalf("呼び出しが違う: id=%q actor=%+v", fake.lastID, fake.lastActor)
	}
	var body order.SalesOrder
	decodeJSONBody(t, rec, &body)
	if body.ID != "o1" || body.Status != order.StatusConfirmed {
		t.Fatalf("返した受注が違う: %+v", body)
	}
}

func TestCancelSalesOrder(t *testing.T) {
	// Arrange
	fake := &fakeOrderService{cancelRes: order.SalesOrder{ID: "o1", Status: order.StatusCancelled}}
	h := newStage1Handler(t, stage1Deps{orders: fake})

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/sales-orders/o1/cancel", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastID != "o1" {
		t.Fatalf("ID が違う: got %q", fake.lastID)
	}
	var body order.SalesOrder
	decodeJSONBody(t, rec, &body)
	if body.ID != "o1" || body.Status != order.StatusCancelled {
		t.Fatalf("返した受注が違う: %+v", body)
	}
}

func TestImportSalesOrders(t *testing.T) {
	// Arrange
	csv := "customer_code,ordered_on,requested_ship_on,product_code,quantity\nC-001,2027-01-05,2027-01-10,P-001,10\n"
	fake := &fakeOrderService{importRes: order.ImportResult{Imported: 1}}
	h := newStage1Handler(t, stage1Deps{orders: fake})

	// Act
	rec := doMultipart(t, h, "/api/v1/sales-orders/import", "sales@example.com", "file", "orders.csv", csv)

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if !fake.importCalled {
		t.Fatal("取り込みの業務層が呼ばれるはず")
	}
	if fake.lastImportActor.Role != platform.RoleSales {
		t.Fatalf("Actor が違う: %+v", fake.lastImportActor)
	}
	if string(fake.lastImportCSV) != csv {
		t.Fatalf("渡した CSV が違う: got %q", fake.lastImportCSV)
	}
	var body struct {
		Imported int                 `json:"imported"`
		Errors   []order.ImportError `json:"errors"`
	}
	decodeJSONBody(t, rec, &body)
	if body.Imported != 1 {
		t.Fatalf("imported が違う: %+v", body)
	}
	if body.Errors == nil || len(body.Errors) != 0 {
		t.Fatalf("errors は空配列のはず: %s", rec.Body.String())
	}
}

func TestImportSalesOrdersWithErrors(t *testing.T) {
	// Arrange
	fake := &fakeOrderService{importRes: order.ImportResult{
		Imported: 0,
		Errors: []order.ImportError{
			{Row: 3, Field: "product_code", Reason: "not_found"},
			{Row: 4, Field: "quantity", Reason: "out_of_range"},
		},
	}}
	h := newStage1Handler(t, stage1Deps{orders: fake})

	// Act
	rec := doMultipart(t, h, "/api/v1/sales-orders/import", "admin@example.com", "file", "orders.csv", "bad")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	var body order.ImportResult
	decodeJSONBody(t, rec, &body)
	if body.Imported != 0 || len(body.Errors) != 2 || body.Errors[0].Row != 3 || body.Errors[1].Field != "quantity" {
		t.Fatalf("取り込み結果が違う: %+v", body)
	}
}

func TestImportSalesOrdersWithoutFileIs400(t *testing.T) {
	// Arrange
	fake := &fakeOrderService{}
	h := newStage1Handler(t, stage1Deps{orders: fake})

	// Act
	rec := doMultipart(t, h, "/api/v1/sales-orders/import", "sales@example.com", "", "", "")

	// Assert
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("400 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	body := decodeError(t, rec)
	if body.Error.Code != "validation_failed" || len(body.Error.Details) != 1 ||
		body.Error.Details[0].Field != "file" || body.Error.Details[0].Reason != "required" {
		t.Fatalf("エラーが違う: %+v", body.Error)
	}
	if fake.importCalled {
		t.Fatal("file がなければ業務層を呼ばない")
	}
}

func TestImportSalesOrdersWarehouseIsForbidden(t *testing.T) {
	// Arrange
	fake := &fakeOrderService{}
	h := newStage1Handler(t, stage1Deps{orders: fake})

	// Act
	rec := doMultipart(t, h, "/api/v1/sales-orders/import", "warehouse@example.com", "file", "orders.csv", "csv")

	// Assert
	if rec.Code != http.StatusForbidden {
		t.Fatalf("403 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if body := decodeError(t, rec); body.Error.Code != "forbidden" {
		t.Fatalf("code は forbidden のはず: got %q", body.Error.Code)
	}
	if fake.importCalled {
		t.Fatal("権限のないロールでは業務層を呼ばない")
	}
}

func TestConfirmSalesOrderCreditLimitExceeded(t *testing.T) {
	// Arrange
	fake := &fakeOrderService{confirmErr: &order.CreditLimitExceededError{Limit: 1000000, Current: 900000, Requested: 250000}}
	h := newStage1Handler(t, stage1Deps{orders: fake})

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/sales-orders/o1/confirm", "sales@example.com", "")

	// Assert
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("422 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
			Details []struct {
				Field     string `json:"field"`
				Reason    string `json:"reason"`
				Limit     int64  `json:"limit"`
				Current   int64  `json:"current"`
				Requested int64  `json:"requested"`
			} `json:"details"`
		} `json:"error"`
	}
	decodeJSONBody(t, rec, &body)
	if body.Error.Code != "credit_limit_exceeded" {
		t.Fatalf("code は credit_limit_exceeded のはず: got %q", body.Error.Code)
	}
	if body.Error.Message != "与信限度額を超えるため確認できません" {
		t.Fatalf("message が違う: got %q", body.Error.Message)
	}
	if len(body.Error.Details) != 1 {
		t.Fatalf("details が 1 件のはず: %+v", body.Error.Details)
	}
	d := body.Error.Details[0]
	if d.Field != "total" || d.Reason != "credit_limit" || d.Limit != 1000000 || d.Current != 900000 || d.Requested != 250000 {
		t.Fatalf("details が違う: %+v", d)
	}
}

func TestOrdersRoleRestrictions(t *testing.T) {
	cases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"GET /sales-orders", http.MethodGet, "/api/v1/sales-orders", ""},
		{"POST /sales-orders", http.MethodPost, "/api/v1/sales-orders", `{"customer_id":"c1","ordered_on":"2027-01-05","lines":[]}`},
		{"GET /sales-orders/{id}", http.MethodGet, "/api/v1/sales-orders/o1", ""},
		{"PATCH /sales-orders/{id}", http.MethodPatch, "/api/v1/sales-orders/o1", `{"customer_id":"c1","ordered_on":"2027-01-05","lines":[]}`},
		{"POST /sales-orders/{id}/confirm", http.MethodPost, "/api/v1/sales-orders/o1/confirm", ""},
		{"POST /sales-orders/{id}/cancel", http.MethodPost, "/api/v1/sales-orders/o1/cancel", ""},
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
				fake := &fakeOrderService{}
				h := newStage1Handler(t, stage1Deps{orders: fake})

				// Act
				rec := do(t, h, tc.method, tc.path, email, tc.body)

				// Assert
				if role == user.RoleWarehouse {
					if rec.Code != http.StatusForbidden {
						t.Fatalf("403 のはず: got %d (%s)", rec.Code, rec.Body.String())
					}
					if body := decodeError(t, rec); body.Error.Code != "forbidden" {
						t.Fatalf("code は forbidden のはず: got %q", body.Error.Code)
					}
					if fake.called {
						t.Fatal("権限のないロールでは業務層を呼ばない")
					}
					return
				}
				if rec.Code == http.StatusForbidden {
					t.Fatalf("許可されるロールのはず: got 403 (%s)", rec.Body.String())
				}
				if !fake.called {
					t.Fatal("許可されるロールでは業務層が呼ばれるはず")
				}
			})
		}
	}
}

func TestOrdersServiceErrors(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantDetail *platform.ValidationError
	}{
		{"見つからない", order.ErrNotFound, http.StatusNotFound, "not_found", nil},
		{"項目の検証エラー", &platform.ValidationError{Field: "lines", Reason: "required"}, http.StatusBadRequest, "validation_failed", &platform.ValidationError{Field: "lines", Reason: "required"}},
		{"すでにある", platform.ErrConflict, http.StatusConflict, "already_exists", nil},
		{"状態の遷移不可", order.ErrInvalidTransition, http.StatusConflict, "invalid_transition", nil},
		{"引当不足", platform.ErrInsufficientAllocation, http.StatusUnprocessableEntity, "insufficient_allocation", nil},
		{"カーソルが不正", platform.ErrInvalidCursor, http.StatusBadRequest, "validation_failed", &platform.ValidationError{Field: "cursor", Reason: "invalid"}},
		{"想定外", errors.New("DB の中身に関わるエラー"), http.StatusInternalServerError, "internal", nil},
	}

	endpoints := []struct {
		name   string
		method string
		path   string
		body   string
		setErr func(f *fakeOrderService, err error)
	}{
		{"GET /sales-orders", http.MethodGet, "/api/v1/sales-orders", "", func(f *fakeOrderService, err error) { f.listErr = err }},
		{"GET /sales-orders/{id}", http.MethodGet, "/api/v1/sales-orders/o1", "", func(f *fakeOrderService, err error) { f.getErr = err }},
		{"POST /sales-orders", http.MethodPost, "/api/v1/sales-orders", `{"customer_id":"c1","ordered_on":"2027-01-05","lines":[]}`, func(f *fakeOrderService, err error) { f.createErr = err }},
		{"PATCH /sales-orders/{id}", http.MethodPatch, "/api/v1/sales-orders/o1", `{"customer_id":"c1","ordered_on":"2027-01-05","lines":[]}`, func(f *fakeOrderService, err error) { f.updateErr = err }},
		{"POST /sales-orders/{id}/confirm", http.MethodPost, "/api/v1/sales-orders/o1/confirm", "", func(f *fakeOrderService, err error) { f.confirmErr = err }},
		{"POST /sales-orders/{id}/cancel", http.MethodPost, "/api/v1/sales-orders/o1/cancel", "", func(f *fakeOrderService, err error) { f.cancelErr = err }},
	}

	for _, ep := range endpoints {
		for _, tc := range cases {
			t.Run(ep.name+"/"+tc.name, func(t *testing.T) {
				// Arrange
				fake := &fakeOrderService{}
				ep.setErr(fake, tc.err)
				h := newStage1Handler(t, stage1Deps{orders: fake})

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

func TestOrdersInvalidLimit(t *testing.T) {
	// Arrange
	fake := &fakeOrderService{}
	h := newStage1Handler(t, stage1Deps{orders: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/sales-orders?limit=-1", "admin@example.com", "")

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

func TestOrdersBadJSONIs400(t *testing.T) {
	// Arrange
	fake := &fakeOrderService{}
	h := newStage1Handler(t, stage1Deps{orders: fake})

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/sales-orders", "admin@example.com", `{"customer_id":"c1","extra":1}`)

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
}
