package auth

import (
	"net/http"
	"strings"

	"example.com/order-inventory-saas/internal/user"
)

// rule は、1 つのルートで許可するロールの集合。
// ロールに強さの順はない(操作ごとに許可するロールを並べる。docs/domain-model.md のロールと権限の表)。
type rule struct {
	method  string
	pattern string
	roles   []user.Role
}

// rules は、ルートごとに許可するロールの表。ここにないルートは 403 にする(デフォルト拒否)。
// 自分とユーザー、監査ログのルートに加え、段階 1 のマスタ・在庫・受注・出荷、段階 2 の締め・請求・ダッシュボードのルートを登録する。
var rules = []rule{
	{http.MethodGet, "/api/v1/me", allRoles},
	{http.MethodGet, "/api/v1/users", adminOnly},
	{http.MethodPost, "/api/v1/users", adminOnly},
	{http.MethodPatch, "/api/v1/users/{id}", adminOnly},
	{http.MethodGet, "/api/v1/audit-logs", adminOnly},

	// マスタ: 取引先
	{http.MethodGet, "/api/v1/customers", allRoles},
	{http.MethodPost, "/api/v1/customers", adminAndSales},
	{http.MethodGet, "/api/v1/customers/{id}", allRoles},
	{http.MethodPatch, "/api/v1/customers/{id}", adminAndSales},
	{http.MethodPut, "/api/v1/customers/{id}/prices", adminAndSales},

	// マスタ: 商品
	{http.MethodGet, "/api/v1/products", allRoles},
	{http.MethodPost, "/api/v1/products", adminOnly},
	{http.MethodGet, "/api/v1/products/{id}", allRoles},
	{http.MethodPatch, "/api/v1/products/{id}", adminOnly},

	// マスタ: 倉庫
	{http.MethodGet, "/api/v1/warehouses", allRoles},
	{http.MethodPost, "/api/v1/warehouses", adminOnly},
	{http.MethodPatch, "/api/v1/warehouses/{id}", adminOnly},

	// 在庫
	{http.MethodGet, "/api/v1/stocks", allRoles},
	{http.MethodGet, "/api/v1/stocks/{warehouse_id}/{product_id}", allRoles},
	{http.MethodGet, "/api/v1/goods-receipts", allRoles},
	{http.MethodPost, "/api/v1/goods-receipts", adminAndWarehouse},
	{http.MethodGet, "/api/v1/stock-adjustments", allRoles},
	{http.MethodPost, "/api/v1/stock-adjustments", adminAndWarehouse},

	// 受注
	{http.MethodGet, "/api/v1/sales-orders", adminAndSales},
	{http.MethodPost, "/api/v1/sales-orders", adminAndSales},
	{http.MethodGet, "/api/v1/sales-orders/{id}", adminAndSales},
	{http.MethodPatch, "/api/v1/sales-orders/{id}", adminAndSales},
	{http.MethodPost, "/api/v1/sales-orders/{id}/confirm", adminAndSales},
	{http.MethodPost, "/api/v1/sales-orders/{id}/cancel", adminAndSales},
	{http.MethodPost, "/api/v1/sales-orders/import", adminAndSales},

	// 出荷
	{http.MethodGet, "/api/v1/shipments", adminAndWarehouse},
	{http.MethodPost, "/api/v1/shipments", adminAndWarehouse},
	{http.MethodGet, "/api/v1/shipments/{id}", adminAndWarehouse},
	{http.MethodPatch, "/api/v1/shipments/{id}", adminAndWarehouse},
	{http.MethodPost, "/api/v1/shipments/{id}/ship", adminAndWarehouse},

	// 締めと請求
	{http.MethodGet, "/api/v1/closings", adminOnly},
	{http.MethodPost, "/api/v1/closings", adminOnly},
	{http.MethodGet, "/api/v1/invoices", adminAndSales},
	// export.csv は /invoices/{id} と同じ 3 セグメントなので、先に引けるよう前に置く。
	{http.MethodGet, "/api/v1/invoices/export.csv", adminAndSales},
	{http.MethodGet, "/api/v1/invoices/{id}", adminAndSales},
	{http.MethodGet, "/api/v1/invoices/{id}/pdf", adminAndSales},

	// その他
	{http.MethodGet, "/api/v1/dashboard/summary", allRoles},
}

// ルートごとに使うロールの組み合わせ。
var (
	allRoles          = []user.Role{user.RoleAdmin, user.RoleSales, user.RoleWarehouse}
	adminOnly         = []user.Role{user.RoleAdmin}
	adminAndSales     = []user.Role{user.RoleAdmin, user.RoleSales}
	adminAndWarehouse = []user.Role{user.RoleAdmin, user.RoleWarehouse}
)

// isPublic は、認証も認可もせずに通すルートかどうかを返す。
// ヘルスチェックは ALB がコンテナに直接叩くので、認証なしで通す。
func isPublic(method, path string) bool {
	return method == http.MethodGet && path == "/healthz"
}

// allowedRoles は、メソッドとパスに許可されるロールの集合を表から引く。見つからなければ ok が false。
func allowedRoles(method, path string) (roles []user.Role, ok bool) {
	for _, r := range rules {
		if r.method == method && matchPath(r.pattern, path) {
			return r.roles, true
		}
	}
	return nil, false
}

// isAllowed は、そのロールがそのルートを呼べるかを返す。
// 表にないルートは、どのロールでも許可しない。
func isAllowed(method, path string, role user.Role) bool {
	roles, ok := allowedRoles(method, path)
	if !ok {
		return false
	}
	for _, r := range roles {
		if r == role {
			return true
		}
	}
	return false
}

// matchPath は、"/api/v1/users/{id}" のようなパターンにパスが合うかを返す。
// "{...}" の 1 セグメントは空でない任意の文字列に合う。
func matchPath(pattern, path string) bool {
	ps := strings.Split(strings.Trim(pattern, "/"), "/")
	xs := strings.Split(strings.Trim(path, "/"), "/")
	if len(ps) != len(xs) {
		return false
	}
	for i := range ps {
		if strings.HasPrefix(ps[i], "{") && strings.HasSuffix(ps[i], "}") {
			if xs[i] == "" {
				return false
			}
			continue
		}
		if ps[i] != xs[i] {
			return false
		}
	}
	return true
}
