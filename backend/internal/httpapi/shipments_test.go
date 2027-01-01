package httpapi

import (
	"errors"
	"net/http"
	"testing"

	"example.com/order-inventory-saas/internal/platform"
	"example.com/order-inventory-saas/internal/shipping"
	"example.com/order-inventory-saas/internal/user"
)

func TestListShipments(t *testing.T) {
	// Arrange
	items := []shipping.Shipment{{ID: "s1", ShipmentNo: "SH-202701-0001", Status: shipping.StatusDraft, ShippedOn: "2027-01-10"}}
	fake := &fakeShippingService{listItems: items, listNext: "s1"}
	h := newStage1Handler(t, stage1Deps{shipments: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/shipments?status=draft&limit=10&cursor=s0", "warehouse@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	want := shipping.ListFilter{Status: shipping.StatusDraft, Limit: 10, Cursor: "s0"}
	if fake.lastFilter != want {
		t.Fatalf("絞り込みが違う: got %+v want %+v", fake.lastFilter, want)
	}
	if fake.lastActor.Role != platform.RoleWarehouse || fake.lastActor.UserID != "id-warehouse@example.com" {
		t.Fatalf("Actor が違う: %+v", fake.lastActor)
	}
	var body struct {
		Items      []shipping.Shipment `json:"items"`
		NextCursor *string             `json:"next_cursor"`
	}
	decodeJSONBody(t, rec, &body)
	if len(body.Items) != 1 || body.Items[0].ShipmentNo != "SH-202701-0001" {
		t.Fatalf("items が違う: %+v", body.Items)
	}
	if body.NextCursor == nil || *body.NextCursor != "s1" {
		t.Fatalf("next_cursor が違う: %v", body.NextCursor)
	}
}

func TestListShipmentsEmpty(t *testing.T) {
	// Arrange
	h := newStage1Handler(t, stage1Deps{})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/shipments", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d", rec.Code)
	}
	assertEmptyList(t, rec)
}

func TestGetShipment(t *testing.T) {
	// Arrange
	fake := &fakeShippingService{getResult: shipping.Shipment{ID: "s1", ShipmentNo: "SH-202701-0001", Status: shipping.StatusDraft}}
	h := newStage1Handler(t, stage1Deps{shipments: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/shipments/s1", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastID != "s1" {
		t.Fatalf("ID が違う: got %q", fake.lastID)
	}
	var body shipping.Shipment
	decodeJSONBody(t, rec, &body)
	if body.ID != "s1" || body.ShipmentNo != "SH-202701-0001" {
		t.Fatalf("返した出荷が違う: %+v", body)
	}
}

func TestCreateShipment(t *testing.T) {
	// Arrange
	fake := &fakeShippingService{createResult: shipping.Shipment{ID: "s1", Status: shipping.StatusDraft}}
	h := newStage1Handler(t, stage1Deps{shipments: fake})

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/shipments", "warehouse@example.com",
		`{"sales_order_id":"o1","shipped_on":"2027-01-10","lines":[{"sales_order_line_id":"l1","warehouse_id":"w1","quantity":5}]}`)

	// Assert
	if rec.Code != http.StatusCreated {
		t.Fatalf("201 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	in := fake.lastCreate
	if in.SalesOrderID != "o1" || in.ShippedOn == nil || *in.ShippedOn != "2027-01-10" {
		t.Fatalf("入力が違う: %+v", in)
	}
	if len(in.Lines) != 1 || in.Lines[0].SalesOrderLineID != "l1" || in.Lines[0].WarehouseID != "w1" || in.Lines[0].Quantity != 5 {
		t.Fatalf("明細が違う: %+v", in.Lines)
	}
	var body shipping.Shipment
	decodeJSONBody(t, rec, &body)
	if body.ID != "s1" || body.Status != shipping.StatusDraft {
		t.Fatalf("返した出荷が違う: %+v", body)
	}
}

func TestUpdateShipment(t *testing.T) {
	// Arrange
	fake := &fakeShippingService{updateResult: shipping.Shipment{ID: "s1", Status: shipping.StatusDraft}}
	h := newStage1Handler(t, stage1Deps{shipments: fake})

	// Act
	rec := do(t, h, http.MethodPatch, "/api/v1/shipments/s1", "admin@example.com",
		`{"lines":[{"sales_order_line_id":"l1","warehouse_id":"w1","quantity":3}]}`)

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastID != "s1" || len(fake.lastUpdate.Lines) != 1 || fake.lastUpdate.Lines[0].Quantity != 3 {
		t.Fatalf("入力が違う: id=%q in=%+v", fake.lastID, fake.lastUpdate)
	}
	var body shipping.Shipment
	decodeJSONBody(t, rec, &body)
	if body.ID != "s1" {
		t.Fatalf("返した出荷が違う: %+v", body)
	}
}

func TestShipShipment(t *testing.T) {
	// Arrange
	fake := &fakeShippingService{shipResult: shipping.Shipment{ID: "s1", Status: shipping.StatusShipped}}
	h := newStage1Handler(t, stage1Deps{shipments: fake})

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/shipments/s1/ship", "warehouse@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastID != "s1" || fake.lastActor.Role != platform.RoleWarehouse {
		t.Fatalf("呼び出しが違う: id=%q actor=%+v", fake.lastID, fake.lastActor)
	}
	var body shipping.Shipment
	decodeJSONBody(t, rec, &body)
	if body.ID != "s1" || body.Status != shipping.StatusShipped {
		t.Fatalf("返した出荷が違う: %+v", body)
	}
}

func TestShipmentsRoleRestrictions(t *testing.T) {
	cases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"GET /shipments", http.MethodGet, "/api/v1/shipments", ""},
		{"POST /shipments", http.MethodPost, "/api/v1/shipments", `{"sales_order_id":"o1","lines":[]}`},
		{"GET /shipments/{id}", http.MethodGet, "/api/v1/shipments/s1", ""},
		{"PATCH /shipments/{id}", http.MethodPatch, "/api/v1/shipments/s1", `{"lines":[]}`},
		{"POST /shipments/{id}/ship", http.MethodPost, "/api/v1/shipments/s1/ship", ""},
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
				fake := &fakeShippingService{}
				h := newStage1Handler(t, stage1Deps{shipments: fake})

				// Act
				rec := do(t, h, tc.method, tc.path, email, tc.body)

				// Assert
				if role == user.RoleSales {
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

func TestShipmentsServiceErrors(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantDetail *platform.ValidationError
	}{
		{"見つからない", shipping.ErrNotFound, http.StatusNotFound, "not_found", nil},
		{"項目の検証エラー", &platform.ValidationError{Field: "quantity", Reason: "out_of_range"}, http.StatusBadRequest, "validation_failed", &platform.ValidationError{Field: "quantity", Reason: "out_of_range"}},
		{"すでにある", platform.ErrConflict, http.StatusConflict, "already_exists", nil},
		{"状態の遷移不可", shipping.ErrInvalidTransition, http.StatusConflict, "invalid_transition", nil},
		{"引当不足", platform.ErrInsufficientAllocation, http.StatusUnprocessableEntity, "insufficient_allocation", nil},
		{"カーソルが不正", platform.ErrInvalidCursor, http.StatusBadRequest, "validation_failed", &platform.ValidationError{Field: "cursor", Reason: "invalid"}},
		{"想定外", errors.New("DB の中身に関わるエラー"), http.StatusInternalServerError, "internal", nil},
	}

	endpoints := []struct {
		name   string
		method string
		path   string
		body   string
		setErr func(f *fakeShippingService, err error)
	}{
		{"GET /shipments", http.MethodGet, "/api/v1/shipments", "", func(f *fakeShippingService, err error) { f.listErr = err }},
		{"GET /shipments/{id}", http.MethodGet, "/api/v1/shipments/s1", "", func(f *fakeShippingService, err error) { f.getErr = err }},
		{"POST /shipments", http.MethodPost, "/api/v1/shipments", `{"sales_order_id":"o1","lines":[]}`, func(f *fakeShippingService, err error) { f.createErr = err }},
		{"PATCH /shipments/{id}", http.MethodPatch, "/api/v1/shipments/s1", `{"lines":[]}`, func(f *fakeShippingService, err error) { f.updateErr = err }},
		{"POST /shipments/{id}/ship", http.MethodPost, "/api/v1/shipments/s1/ship", "", func(f *fakeShippingService, err error) { f.shipErr = err }},
	}

	for _, ep := range endpoints {
		for _, tc := range cases {
			t.Run(ep.name+"/"+tc.name, func(t *testing.T) {
				// Arrange
				fake := &fakeShippingService{}
				ep.setErr(fake, tc.err)
				h := newStage1Handler(t, stage1Deps{shipments: fake})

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

func TestShipmentsInvalidLimit(t *testing.T) {
	// Arrange
	fake := &fakeShippingService{}
	h := newStage1Handler(t, stage1Deps{shipments: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/shipments?limit=101", "admin@example.com", "")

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

func TestShipmentsBadJSONIs400(t *testing.T) {
	// Arrange
	fake := &fakeShippingService{}
	h := newStage1Handler(t, stage1Deps{shipments: fake})

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/shipments", "admin@example.com", `{"sales_order_id":"o1","extra":1}`)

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

func TestListShipmentsPassesShippedOnRange(t *testing.T) {
	// Arrange
	fake := &fakeShippingService{}
	h := newStage1Handler(t, stage1Deps{shipments: fake})

	// Act
	rec := do(t, h, http.MethodGet,
		"/api/v1/shipments?shipped_on_from=2027-01-01&shipped_on_to=2027-01-31",
		"warehouse@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastFilter.ShippedOnFrom != "2027-01-01" || fake.lastFilter.ShippedOnTo != "2027-01-31" {
		t.Fatalf("出荷日の範囲が Service に渡るはず: got %+v", fake.lastFilter)
	}
}
