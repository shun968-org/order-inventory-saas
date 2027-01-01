package httpapi

import (
	"errors"
	"net/http"
	"testing"

	"example.com/order-inventory-saas/internal/customer"
	"example.com/order-inventory-saas/internal/platform"
	"example.com/order-inventory-saas/internal/user"
)

func TestListCustomers(t *testing.T) {
	// Arrange
	items := []customer.Customer{{ID: "c1", Code: "C001", Name: "取引先 1"}}
	fake := &fakeCustomerService{listItems: items, listNext: "c1"}
	h := newStage1Handler(t, stage1Deps{customers: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/customers?limit=10&cursor=c0", "warehouse@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if !fake.called {
		t.Fatal("業務層が呼ばれるはず")
	}
	if fake.lastActor.UserID != "id-warehouse@example.com" || fake.lastActor.TenantID != "tenant-1" ||
		fake.lastActor.Email != "warehouse@example.com" || fake.lastActor.Role != platform.RoleWarehouse {
		t.Fatalf("Actor が違う: %+v", fake.lastActor)
	}
	if fake.lastList.Limit != 10 || fake.lastList.Cursor != "c0" {
		t.Fatalf("ページ指定が違う: %+v", fake.lastList)
	}
	var body struct {
		Items      []customer.Customer `json:"items"`
		NextCursor *string             `json:"next_cursor"`
	}
	decodeJSONBody(t, rec, &body)
	if len(body.Items) != 1 || body.Items[0].ID != "c1" || body.Items[0].Name != "取引先 1" {
		t.Fatalf("items が違う: %+v", body.Items)
	}
	if body.NextCursor == nil || *body.NextCursor != "c1" {
		t.Fatalf("next_cursor が違う: %v", body.NextCursor)
	}
}

func TestListCustomersEmpty(t *testing.T) {
	// Arrange
	h := newStage1Handler(t, stage1Deps{})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/customers", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d", rec.Code)
	}
	assertEmptyList(t, rec)
}

func TestGetCustomer(t *testing.T) {
	// Arrange
	fake := &fakeCustomerService{getResult: customer.Customer{ID: "c1", Code: "C001", Name: "取引先 1"}}
	h := newStage1Handler(t, stage1Deps{customers: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/customers/c1", "sales@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastID != "c1" {
		t.Fatalf("ID が違う: got %q", fake.lastID)
	}
	var body customer.Customer
	decodeJSONBody(t, rec, &body)
	if body.ID != "c1" || body.Code != "C001" {
		t.Fatalf("返した取引先が違う: %+v", body)
	}
}

func TestCreateCustomer(t *testing.T) {
	// Arrange
	fake := &fakeCustomerService{createResult: customer.Customer{ID: "c1", Code: "C001", Name: "取引先 1"}}
	h := newStage1Handler(t, stage1Deps{customers: fake})

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/customers", "sales@example.com",
		`{"code":"C001","name":"取引先 1","billing_address":"東京都","closing_day":31,"payment_terms_days":30,"credit_limit":1000000}`)

	// Assert
	if rec.Code != http.StatusCreated {
		t.Fatalf("201 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	want := customer.CreateInput{Code: "C001", Name: "取引先 1", BillingAddress: "東京都", ClosingDay: 31, PaymentTermsDays: 30, CreditLimit: 1000000}
	if fake.lastCreate != want {
		t.Fatalf("入力が違う: got %+v want %+v", fake.lastCreate, want)
	}
	var body customer.Customer
	decodeJSONBody(t, rec, &body)
	if body.ID != "c1" || body.Code != "C001" {
		t.Fatalf("返した取引先が違う: %+v", body)
	}
}

func TestUpdateCustomer(t *testing.T) {
	// Arrange
	fake := &fakeCustomerService{updateResult: customer.Customer{ID: "c1", Name: "新しい名前"}}
	h := newStage1Handler(t, stage1Deps{customers: fake})

	// Act
	rec := do(t, h, http.MethodPatch, "/api/v1/customers/c1", "admin@example.com", `{"name":"新しい名前"}`)

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastID != "c1" || fake.lastUpdate.Name == nil || *fake.lastUpdate.Name != "新しい名前" {
		t.Fatalf("入力が違う: id=%q in=%+v", fake.lastID, fake.lastUpdate)
	}
	if fake.lastUpdate.Code != nil {
		t.Fatalf("指定しなかった項目は nil のはず: %+v", fake.lastUpdate)
	}
	var body customer.Customer
	decodeJSONBody(t, rec, &body)
	if body.Name != "新しい名前" {
		t.Fatalf("返した取引先が違う: %+v", body)
	}
}

func TestPutCustomerPrices(t *testing.T) {
	// Arrange
	fake := &fakeCustomerService{pricesResult: []customer.CustomerPrice{{ProductID: "p1", UnitPrice: 900}}}
	h := newStage1Handler(t, stage1Deps{customers: fake})

	// Act
	rec := do(t, h, http.MethodPut, "/api/v1/customers/c1/prices", "sales@example.com",
		`{"items":[{"product_id":"p1","unit_price":900}]}`)

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.pricesCallID != "c1" || len(fake.lastPrices) != 1 || fake.lastPrices[0].ProductID != "p1" || fake.lastPrices[0].UnitPrice != 900 {
		t.Fatalf("入力が違う: id=%q items=%+v", fake.pricesCallID, fake.lastPrices)
	}
	var body struct {
		Items []customer.CustomerPrice `json:"items"`
	}
	decodeJSONBody(t, rec, &body)
	if len(body.Items) != 1 || body.Items[0].UnitPrice != 900 {
		t.Fatalf("items が違う: %+v", body.Items)
	}
}

func TestCustomersRoleRestrictions(t *testing.T) {
	cases := []struct {
		name    string
		method  string
		path    string
		body    string
		allowed []user.Role
	}{
		{"GET /customers", http.MethodGet, "/api/v1/customers", "", []user.Role{user.RoleAdmin, user.RoleSales, user.RoleWarehouse}},
		{"POST /customers", http.MethodPost, "/api/v1/customers", `{"code":"C1","name":"n"}`, []user.Role{user.RoleAdmin, user.RoleSales}},
		{"GET /customers/{id}", http.MethodGet, "/api/v1/customers/c1", "", []user.Role{user.RoleAdmin, user.RoleSales, user.RoleWarehouse}},
		{"PATCH /customers/{id}", http.MethodPatch, "/api/v1/customers/c1", `{"name":"n"}`, []user.Role{user.RoleAdmin, user.RoleSales}},
		{"PUT /customers/{id}/prices", http.MethodPut, "/api/v1/customers/c1/prices", `{"items":[]}`, []user.Role{user.RoleAdmin, user.RoleSales}},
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
				fake := &fakeCustomerService{}
				h := newStage1Handler(t, stage1Deps{customers: fake})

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
				if body := decodeError(t, rec); body.Error.Code != "forbidden" {
					t.Fatalf("code は forbidden のはず: got %q", body.Error.Code)
				}
				if fake.called {
					t.Fatal("権限のないロールでは業務層を呼ばない")
				}
			})
		}
	}
}

func TestCustomersServiceErrors(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantDetail *platform.ValidationError
	}{
		{"見つからない", customer.ErrNotFound, http.StatusNotFound, "not_found", nil},
		{"項目の検証エラー", &platform.ValidationError{Field: "code", Reason: "required"}, http.StatusBadRequest, "validation_failed", &platform.ValidationError{Field: "code", Reason: "required"}},
		{"入力が正しくない", platform.ErrValidation, http.StatusBadRequest, "validation_failed", nil},
		{"すでにある", customer.ErrConflict, http.StatusConflict, "already_exists", nil},
		{"状態の遷移不可", platform.ErrInvalidTransition, http.StatusConflict, "invalid_transition", nil},
		{"引当不足", platform.ErrInsufficientAllocation, http.StatusUnprocessableEntity, "insufficient_allocation", nil},
		{"権限がない", platform.ErrForbidden, http.StatusForbidden, "forbidden", nil},
		{"カーソルが不正", platform.ErrInvalidCursor, http.StatusBadRequest, "validation_failed", &platform.ValidationError{Field: "cursor", Reason: "invalid"}},
		{"想定外", errors.New("DB の中身に関わるエラー"), http.StatusInternalServerError, "internal", nil},
	}

	endpoints := []struct {
		name       string
		method     string
		path       string
		body       string
		setErr     func(f *fakeCustomerService, err error)
		wantCalled bool
	}{
		{"GET /customers", http.MethodGet, "/api/v1/customers", "", func(f *fakeCustomerService, err error) { f.listErr = err }, false},
		{"GET /customers/{id}", http.MethodGet, "/api/v1/customers/c1", "", func(f *fakeCustomerService, err error) { f.getErr = err }, true},
		{"POST /customers", http.MethodPost, "/api/v1/customers", `{"code":"C1","name":"n"}`, func(f *fakeCustomerService, err error) { f.createErr = err }, true},
		{"PATCH /customers/{id}", http.MethodPatch, "/api/v1/customers/c1", `{"name":"n"}`, func(f *fakeCustomerService, err error) { f.updateErr = err }, true},
		{"PUT /customers/{id}/prices", http.MethodPut, "/api/v1/customers/c1/prices", `{"items":[]}`, func(f *fakeCustomerService, err error) { f.pricesErr = err }, true},
	}

	for _, ep := range endpoints {
		for _, tc := range cases {
			t.Run(ep.name+"/"+tc.name, func(t *testing.T) {
				// Arrange
				fake := &fakeCustomerService{}
				ep.setErr(fake, tc.err)
				h := newStage1Handler(t, stage1Deps{customers: fake})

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
				if body.Error.Message == "" {
					t.Fatal("message は空にしない")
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
				if tc.wantStatus == http.StatusInternalServerError && body.Error.Message == tc.err.Error() {
					t.Fatal("内部のエラー文言を応答に出さない")
				}
			})
		}
	}
}

func TestCustomersInvalidLimit(t *testing.T) {
	// Arrange
	fake := &fakeCustomerService{}
	h := newStage1Handler(t, stage1Deps{customers: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/customers?limit=0", "admin@example.com", "")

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

func TestCustomersBadJSONIs400(t *testing.T) {
	cases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"POST 未知の項目", http.MethodPost, "/api/v1/customers", `{"code":"C1","name":"n","extra":1}`},
		{"PATCH 壊れた JSON", http.MethodPatch, "/api/v1/customers/c1", `{"name":`},
		{"PUT prices 未知の項目", http.MethodPut, "/api/v1/customers/c1/prices", `{"items":[],"extra":1}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			fake := &fakeCustomerService{}
			h := newStage1Handler(t, stage1Deps{customers: fake})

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
