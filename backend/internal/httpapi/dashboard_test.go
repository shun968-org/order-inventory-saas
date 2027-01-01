package httpapi

import (
	"net/http"
	"testing"

	"example.com/order-inventory-saas/internal/dashboard"
	"example.com/order-inventory-saas/internal/user"
)

func TestDashboardSummary(t *testing.T) {
	// Arrange
	fake := &fakeDashboardService{result: dashboard.Summary{
		TodaysShipments: 2, UnallocatedOrders: 1, CreditExceededCustomers: 0, LowStockProducts: 3,
	}}
	h := newStage1Handler(t, stage1Deps{dashboard: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/dashboard/summary", "warehouse@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if !fake.called {
		t.Fatal("ダッシュボードの業務層が呼ばれるはず")
	}
	if fake.lastActor.Role != "warehouse" || fake.lastActor.TenantID != "tenant-1" {
		t.Fatalf("Actor が違う: %+v", fake.lastActor)
	}
	var body map[string]int
	decodeJSONBody(t, rec, &body)
	if body["today_shipments"] != 2 || body["unallocated_orders"] != 1 ||
		body["credit_exceeded_customers"] != 0 || body["low_stock_products"] != 3 {
		t.Fatalf("集計が違う: %+v", body)
	}
}

func TestDashboardSummaryAllRoles(t *testing.T) {
	emails := map[user.Role]string{
		user.RoleAdmin:     "admin@example.com",
		user.RoleSales:     "sales@example.com",
		user.RoleWarehouse: "warehouse@example.com",
	}
	for role, email := range emails {
		t.Run(string(role), func(t *testing.T) {
			// Arrange
			fake := &fakeDashboardService{}
			h := newStage1Handler(t, stage1Deps{dashboard: fake})

			// Act
			rec := do(t, h, http.MethodGet, "/api/v1/dashboard/summary", email, "")

			// Assert
			if rec.Code != http.StatusOK {
				t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
			}
			if !fake.called {
				t.Fatal("全ロールで業務層が呼ばれるはず")
			}
		})
	}
}
