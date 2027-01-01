// Package dashboard は、ダッシュボードに出す集計を持つ。
// 集計の定義は docs/api.md にある。
package dashboard

import (
	"context"
	"time"

	"example.com/order-inventory-saas/internal/platform"
)

// Summary はダッシュボードの集計。
type Summary struct {
	// TodaysShipments は shipped_on が今日(UTC)の出荷の件数(状態は問わない)。
	TodaysShipments int `json:"today_shipments"`
	// UnallocatedOrders は confirmed で、明細に quantity > allocated_quantity の行がある受注の件数。
	UnallocatedOrders int `json:"unallocated_orders"`
	// CreditExceededCustomers は未回収残高(issued の請求の total の合計)が与信限度額を超える取引先の件数。
	CreditExceededCustomers int `json:"credit_exceeded_customers"`
	// LowStockProducts は利用可能在庫(on_hand - allocated)が 0 以下の在庫行を持つ商品の件数(重複を除く)。
	LowStockProducts int `json:"low_stock_products"`
}

// Store はダッシュボードの集計の保存先。
type Store interface {
	// Summary はテナントの集計を返す。today は "YYYY-MM-DD"(UTC)。
	Summary(ctx context.Context, tenantID string, today string) (Summary, error)
}

// Service はダッシュボードの集計のルールを持つ。
type Service struct {
	store Store
	now   func() time.Time
}

// NewService は Store を使う Service を作る。now が nil なら time.Now を使う。
func NewService(store Store, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: store, now: now}
}

// Summary はテナントの集計を返す。すべてのロールが呼べる。
func (s *Service) Summary(ctx context.Context, actor platform.Actor) (Summary, error) {
	today := s.now().UTC().Format("2006-01-02")
	return s.store.Summary(ctx, actor.TenantID, today)
}
