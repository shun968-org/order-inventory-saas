package auth

import (
	"net/http"
	"testing"

	"example.com/order-inventory-saas/internal/user"
)

func TestMatchPath(t *testing.T) {
	cases := []struct {
		name          string
		pattern, path string
		want          bool
	}{
		{"ID つきのユーザー", "/api/v1/users/{id}", "/api/v1/users/abc-123", true},
		{"ID が空", "/api/v1/users/{id}", "/api/v1/users/", false},
		{"セグメントが足りない", "/api/v1/users/{id}", "/api/v1/users", false},
		{"セグメントが多い", "/api/v1/users/{id}", "/api/v1/users/a/b", false},
		{"固定パスが一致", "/api/v1/users", "/api/v1/users", true},
		{"固定パスに ID が付く", "/api/v1/users", "/api/v1/users/1", false},
		{"me が一致", "/api/v1/me", "/api/v1/me", true},
		{"me に続きがある", "/api/v1/me", "/api/v1/me/1", false},
		{"audit-logs が一致", "/api/v1/audit-logs", "/api/v1/audit-logs", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			got := matchPath(tc.pattern, tc.path)

			// Assert
			if got != tc.want {
				t.Fatalf("matchPath(%q, %q) = %v, want %v", tc.pattern, tc.path, got, tc.want)
			}
		})
	}
}

func TestRoutePermissions(t *testing.T) {
	allRoles := []user.Role{user.RoleAdmin, user.RoleSales, user.RoleWarehouse}

	cases := []struct {
		name   string
		method string
		path   string
		roles  []user.Role // 許可されるロール
	}{
		{"GET /me は全員", http.MethodGet, "/api/v1/me", allRoles},
		{"GET /users は admin だけ", http.MethodGet, "/api/v1/users", []user.Role{user.RoleAdmin}},
		{"POST /users は admin だけ", http.MethodPost, "/api/v1/users", []user.Role{user.RoleAdmin}},
		{"PATCH /users/{id} は admin だけ", http.MethodPatch, "/api/v1/users/abc", []user.Role{user.RoleAdmin}},
		{"GET /audit-logs は admin だけ", http.MethodGet, "/api/v1/audit-logs", []user.Role{user.RoleAdmin}},

		// マスタ: 取引先
		{"GET /customers は全員", http.MethodGet, "/api/v1/customers", allRoles},
		{"POST /customers は admin・sales", http.MethodPost, "/api/v1/customers", []user.Role{user.RoleAdmin, user.RoleSales}},
		{"GET /customers/{id} は全員", http.MethodGet, "/api/v1/customers/abc", allRoles},
		{"PATCH /customers/{id} は admin・sales", http.MethodPatch, "/api/v1/customers/abc", []user.Role{user.RoleAdmin, user.RoleSales}},
		{"PUT /customers/{id}/prices は admin・sales", http.MethodPut, "/api/v1/customers/abc/prices", []user.Role{user.RoleAdmin, user.RoleSales}},

		// マスタ: 商品
		{"GET /products は全員", http.MethodGet, "/api/v1/products", allRoles},
		{"POST /products は admin だけ", http.MethodPost, "/api/v1/products", []user.Role{user.RoleAdmin}},
		{"GET /products/{id} は全員", http.MethodGet, "/api/v1/products/abc", allRoles},
		{"PATCH /products/{id} は admin だけ", http.MethodPatch, "/api/v1/products/abc", []user.Role{user.RoleAdmin}},

		// マスタ: 倉庫
		{"GET /warehouses は全員", http.MethodGet, "/api/v1/warehouses", allRoles},
		{"POST /warehouses は admin だけ", http.MethodPost, "/api/v1/warehouses", []user.Role{user.RoleAdmin}},
		{"PATCH /warehouses/{id} は admin だけ", http.MethodPatch, "/api/v1/warehouses/abc", []user.Role{user.RoleAdmin}},

		// 在庫
		{"GET /stocks は全員", http.MethodGet, "/api/v1/stocks", allRoles},
		{"GET /stocks/{warehouse_id}/{product_id} は全員", http.MethodGet, "/api/v1/stocks/w1/p1", allRoles},
		{"GET /goods-receipts は全員", http.MethodGet, "/api/v1/goods-receipts", allRoles},
		{"POST /goods-receipts は admin・warehouse", http.MethodPost, "/api/v1/goods-receipts", []user.Role{user.RoleAdmin, user.RoleWarehouse}},
		{"GET /stock-adjustments は全員", http.MethodGet, "/api/v1/stock-adjustments", allRoles},
		{"POST /stock-adjustments は admin・warehouse", http.MethodPost, "/api/v1/stock-adjustments", []user.Role{user.RoleAdmin, user.RoleWarehouse}},

		// 受注
		{"GET /sales-orders は admin・sales", http.MethodGet, "/api/v1/sales-orders", []user.Role{user.RoleAdmin, user.RoleSales}},
		{"POST /sales-orders は admin・sales", http.MethodPost, "/api/v1/sales-orders", []user.Role{user.RoleAdmin, user.RoleSales}},
		{"GET /sales-orders/{id} は admin・sales", http.MethodGet, "/api/v1/sales-orders/abc", []user.Role{user.RoleAdmin, user.RoleSales}},
		{"PATCH /sales-orders/{id} は admin・sales", http.MethodPatch, "/api/v1/sales-orders/abc", []user.Role{user.RoleAdmin, user.RoleSales}},
		{"POST /sales-orders/{id}/confirm は admin・sales", http.MethodPost, "/api/v1/sales-orders/abc/confirm", []user.Role{user.RoleAdmin, user.RoleSales}},
		{"POST /sales-orders/{id}/cancel は admin・sales", http.MethodPost, "/api/v1/sales-orders/abc/cancel", []user.Role{user.RoleAdmin, user.RoleSales}},
		{"POST /sales-orders/import は admin・sales", http.MethodPost, "/api/v1/sales-orders/import", []user.Role{user.RoleAdmin, user.RoleSales}},

		// 出荷
		{"GET /shipments は admin・warehouse", http.MethodGet, "/api/v1/shipments", []user.Role{user.RoleAdmin, user.RoleWarehouse}},
		{"POST /shipments は admin・warehouse", http.MethodPost, "/api/v1/shipments", []user.Role{user.RoleAdmin, user.RoleWarehouse}},
		{"GET /shipments/{id} は admin・warehouse", http.MethodGet, "/api/v1/shipments/abc", []user.Role{user.RoleAdmin, user.RoleWarehouse}},
		{"PATCH /shipments/{id} は admin・warehouse", http.MethodPatch, "/api/v1/shipments/abc", []user.Role{user.RoleAdmin, user.RoleWarehouse}},
		{"POST /shipments/{id}/ship は admin・warehouse", http.MethodPost, "/api/v1/shipments/abc/ship", []user.Role{user.RoleAdmin, user.RoleWarehouse}},

		// 締めと請求
		{"GET /closings は admin だけ", http.MethodGet, "/api/v1/closings", []user.Role{user.RoleAdmin}},
		{"POST /closings は admin だけ", http.MethodPost, "/api/v1/closings", []user.Role{user.RoleAdmin}},
		{"GET /invoices は admin・sales", http.MethodGet, "/api/v1/invoices", []user.Role{user.RoleAdmin, user.RoleSales}},
		{"GET /invoices/export.csv は admin・sales", http.MethodGet, "/api/v1/invoices/export.csv", []user.Role{user.RoleAdmin, user.RoleSales}},
		{"GET /invoices/{id} は admin・sales", http.MethodGet, "/api/v1/invoices/abc", []user.Role{user.RoleAdmin, user.RoleSales}},
		{"GET /invoices/{id}/pdf は admin・sales", http.MethodGet, "/api/v1/invoices/abc/pdf", []user.Role{user.RoleAdmin, user.RoleSales}},

		// その他
		{"GET /dashboard/summary は全員", http.MethodGet, "/api/v1/dashboard/summary", allRoles},
	}

	for _, tc := range cases {
		for _, role := range allRoles {
			allowed := false
			for _, r := range tc.roles {
				if r == role {
					allowed = true
				}
			}
			t.Run(tc.name+"/"+string(role), func(t *testing.T) {
				// Act
				got := isAllowed(tc.method, tc.path, role)

				// Assert
				if got != allowed {
					t.Fatalf("%s %s の %s は allowed=%v のはず: got %v", tc.method, tc.path, role, allowed, got)
				}
			})
		}
	}
}

func TestUnknownRoutesAreDenied(t *testing.T) {
	cases := []struct {
		name   string
		method string
		path   string
	}{
		{"表にないパス", http.MethodGet, "/api/v1/unknown"},
		{"API の外のパス", http.MethodGet, "/unknown"},
		{"表にないメソッド", http.MethodDelete, "/api/v1/users"},
		{"POST /me は表にない", http.MethodPost, "/api/v1/me"},
		{"PUT /users/{id} は表にない", http.MethodPut, "/api/v1/users/abc"},
		{"PATCH /users は表にない", http.MethodPatch, "/api/v1/users"},
		{"POST /audit-logs は表にない", http.MethodPost, "/api/v1/audit-logs"},
		{"別バージョンのパス", http.MethodGet, "/api/v2/me"},
		{"DELETE /customers/{id} は表にない", http.MethodDelete, "/api/v1/customers/abc"},
		{"POST /customers/{id} は表にない", http.MethodPost, "/api/v1/customers/abc"},
		{"GET /customers/{id}/prices は表にない", http.MethodGet, "/api/v1/customers/abc/prices"},
		{"DELETE /products/{id} は表にない", http.MethodDelete, "/api/v1/products/abc"},
		{"PUT /warehouses/{id} は表にない", http.MethodPut, "/api/v1/warehouses/abc"},
		{"POST /stocks は表にない", http.MethodPost, "/api/v1/stocks"},
		{"GET /stocks/{warehouse_id} は表にない", http.MethodGet, "/api/v1/stocks/w1"},
		{"PATCH /goods-receipts/{id} は表にない", http.MethodPatch, "/api/v1/goods-receipts/abc"},
		{"DELETE /stock-adjustments/{id} は表にない", http.MethodDelete, "/api/v1/stock-adjustments/abc"},
		{"DELETE /sales-orders/{id} は表にない", http.MethodDelete, "/api/v1/sales-orders/abc"},
		{"GET /sales-orders/{id}/confirm は表にない", http.MethodGet, "/api/v1/sales-orders/abc/confirm"},
		{"DELETE /shipments/{id} は表にない", http.MethodDelete, "/api/v1/shipments/abc"},
		{"GET /shipments/{id}/ship は表にない", http.MethodGet, "/api/v1/shipments/abc/ship"},
		{"DELETE /closings は表にない", http.MethodDelete, "/api/v1/closings"},
		{"POST /invoices は表にない", http.MethodPost, "/api/v1/invoices"},
		{"PATCH /invoices/{id} は表にない", http.MethodPatch, "/api/v1/invoices/abc"},
		{"POST /dashboard/summary は表にない", http.MethodPost, "/api/v1/dashboard/summary"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, role := range []user.Role{user.RoleAdmin, user.RoleSales, user.RoleWarehouse} {
				// Act
				got := isAllowed(tc.method, tc.path, role)

				// Assert
				if got {
					t.Fatalf("%s %s は %s でも許可されないはず", tc.method, tc.path, role)
				}
			}
		})
	}
}

func TestHealthzIsPublic(t *testing.T) {
	if !isPublic(http.MethodGet, "/healthz") {
		t.Fatal("GET /healthz は認証なしで通すはず")
	}
	if isPublic(http.MethodPost, "/healthz") {
		t.Fatal("POST /healthz は公開しない")
	}
	if isPublic(http.MethodGet, "/api/v1/me") {
		t.Fatal("/api/v1/me は公開しない")
	}
}
