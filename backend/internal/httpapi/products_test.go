package httpapi

import (
	"errors"
	"net/http"
	"testing"

	"example.com/order-inventory-saas/internal/platform"
	"example.com/order-inventory-saas/internal/product"
	"example.com/order-inventory-saas/internal/user"
)

func TestListProducts(t *testing.T) {
	// Arrange
	items := []product.Product{{ID: "p1", Code: "P001", Name: "商品 1", Unit: "個", ListPrice: 1000, TaxRate: 10}}
	fake := &fakeProductService{listItems: items, listNext: "p1"}
	h := newStage1Handler(t, stage1Deps{products: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/products?limit=5&cursor=p0", "sales@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastList.Limit != 5 || fake.lastList.Cursor != "p0" {
		t.Fatalf("ページ指定が違う: %+v", fake.lastList)
	}
	if fake.lastActor.Role != platform.RoleSales {
		t.Fatalf("Actor が違う: %+v", fake.lastActor)
	}
	var body struct {
		Items      []product.Product `json:"items"`
		NextCursor *string           `json:"next_cursor"`
	}
	decodeJSONBody(t, rec, &body)
	if len(body.Items) != 1 || body.Items[0].Code != "P001" || body.Items[0].ListPrice != 1000 {
		t.Fatalf("items が違う: %+v", body.Items)
	}
	if body.NextCursor == nil || *body.NextCursor != "p1" {
		t.Fatalf("next_cursor が違う: %v", body.NextCursor)
	}
}

func TestListProductsEmpty(t *testing.T) {
	// Arrange
	h := newStage1Handler(t, stage1Deps{})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/products", "warehouse@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d", rec.Code)
	}
	assertEmptyList(t, rec)
}

func TestGetProduct(t *testing.T) {
	// Arrange
	fake := &fakeProductService{getResult: product.Product{ID: "p1", Code: "P001"}}
	h := newStage1Handler(t, stage1Deps{products: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/products/p1", "warehouse@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastID != "p1" {
		t.Fatalf("ID が違う: got %q", fake.lastID)
	}
	var body product.Product
	decodeJSONBody(t, rec, &body)
	if body.ID != "p1" || body.Code != "P001" {
		t.Fatalf("返した商品が違う: %+v", body)
	}
}

func TestCreateProduct(t *testing.T) {
	// Arrange
	fake := &fakeProductService{createResult: product.Product{ID: "p1", Code: "P001", Name: "商品 1"}}
	h := newStage1Handler(t, stage1Deps{products: fake})

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/products", "admin@example.com",
		`{"code":"P001","name":"商品 1","unit":"個","list_price":1000,"tax_rate":10}`)

	// Assert
	if rec.Code != http.StatusCreated {
		t.Fatalf("201 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	want := product.CreateInput{Code: "P001", Name: "商品 1", Unit: "個", ListPrice: 1000, TaxRate: 10}
	if fake.lastCreate != want {
		t.Fatalf("入力が違う: got %+v want %+v", fake.lastCreate, want)
	}
	var body product.Product
	decodeJSONBody(t, rec, &body)
	if body.ID != "p1" || body.Code != "P001" {
		t.Fatalf("返した商品が違う: %+v", body)
	}
}

func TestUpdateProduct(t *testing.T) {
	// Arrange
	fake := &fakeProductService{updateResult: product.Product{ID: "p1", Name: "新しい名前"}}
	h := newStage1Handler(t, stage1Deps{products: fake})

	// Act
	rec := do(t, h, http.MethodPatch, "/api/v1/products/p1", "admin@example.com", `{"name":"新しい名前"}`)

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastID != "p1" || fake.lastUpdate.Name == nil || *fake.lastUpdate.Name != "新しい名前" {
		t.Fatalf("入力が違う: id=%q in=%+v", fake.lastID, fake.lastUpdate)
	}
	var body product.Product
	decodeJSONBody(t, rec, &body)
	if body.Name != "新しい名前" {
		t.Fatalf("返した商品が違う: %+v", body)
	}
}

func TestProductsRoleRestrictions(t *testing.T) {
	cases := []struct {
		name    string
		method  string
		path    string
		body    string
		allowed []user.Role
	}{
		{"GET /products", http.MethodGet, "/api/v1/products", "", []user.Role{user.RoleAdmin, user.RoleSales, user.RoleWarehouse}},
		{"POST /products", http.MethodPost, "/api/v1/products", `{"code":"P1","name":"n"}`, []user.Role{user.RoleAdmin}},
		{"GET /products/{id}", http.MethodGet, "/api/v1/products/p1", "", []user.Role{user.RoleAdmin, user.RoleSales, user.RoleWarehouse}},
		{"PATCH /products/{id}", http.MethodPatch, "/api/v1/products/p1", `{"name":"n"}`, []user.Role{user.RoleAdmin}},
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
				fake := &fakeProductService{}
				h := newStage1Handler(t, stage1Deps{products: fake})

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

func TestProductsServiceErrors(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantDetail *platform.ValidationError
	}{
		{"見つからない", product.ErrNotFound, http.StatusNotFound, "not_found", nil},
		{"項目の検証エラー", &platform.ValidationError{Field: "tax_rate", Reason: "invalid"}, http.StatusBadRequest, "validation_failed", &platform.ValidationError{Field: "tax_rate", Reason: "invalid"}},
		{"すでにある", product.ErrConflict, http.StatusConflict, "already_exists", nil},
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
		setErr func(f *fakeProductService, err error)
	}{
		{"GET /products", http.MethodGet, "/api/v1/products", "", func(f *fakeProductService, err error) { f.listErr = err }},
		{"GET /products/{id}", http.MethodGet, "/api/v1/products/p1", "", func(f *fakeProductService, err error) { f.getErr = err }},
		{"POST /products", http.MethodPost, "/api/v1/products", `{"code":"P1","name":"n"}`, func(f *fakeProductService, err error) { f.createErr = err }},
		{"PATCH /products/{id}", http.MethodPatch, "/api/v1/products/p1", `{"name":"n"}`, func(f *fakeProductService, err error) { f.updateErr = err }},
	}

	for _, ep := range endpoints {
		for _, tc := range cases {
			t.Run(ep.name+"/"+tc.name, func(t *testing.T) {
				// Arrange
				fake := &fakeProductService{}
				ep.setErr(fake, tc.err)
				h := newStage1Handler(t, stage1Deps{products: fake})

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

func TestProductsInvalidLimit(t *testing.T) {
	// Arrange
	fake := &fakeProductService{}
	h := newStage1Handler(t, stage1Deps{products: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/products?limit=101", "admin@example.com", "")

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

func TestProductsBadJSONIs400(t *testing.T) {
	// Arrange
	fake := &fakeProductService{}
	h := newStage1Handler(t, stage1Deps{products: fake})

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/products", "admin@example.com", `{"code":"P1","extra":1}`)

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
