package dashboard

import (
	"context"
	"fmt"

	"example.com/order-inventory-saas/internal/platform"
)

// PostgresStore は Store の Postgres 実装。
type PostgresStore struct {
	db *platform.DB
}

// NewPostgresStore は DB を使う PostgresStore を作る。
func NewPostgresStore(db *platform.DB) *PostgresStore {
	return &PostgresStore{db: db}
}

// Summary はテナントの集計を返す。today は "YYYY-MM-DD"(UTC)。
func (s *PostgresStore) Summary(ctx context.Context, tenantID string, today string) (Summary, error) {
	var sum Summary
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		// 本日の出荷: 状態は問わず、shipped_on が今日のものを数える。
		if err := tx.QueryRow(ctx,
			`SELECT count(*) FROM shipments
			 WHERE tenant_id = $1 AND shipped_on = $2::text::date`, today,
		).Scan(&sum.TodaysShipments); err != nil {
			return fmt.Errorf("本日の出荷を数えられない: %w", err)
		}

		// 未引当の受注: confirmed で、明細に quantity > allocated_quantity の行がある受注を数える。
		if err := tx.QueryRow(ctx,
			`SELECT count(*) FROM sales_orders o
			 WHERE o.tenant_id = $1 AND o.status = 'confirmed'
			   AND EXISTS (
			     SELECT 1 FROM sales_order_lines l
			     WHERE l.tenant_id = o.tenant_id AND l.sales_order_id = o.id
			       AND l.quantity > l.allocated_quantity
			   )`,
		).Scan(&sum.UnallocatedOrders); err != nil {
			return fmt.Errorf("未引当の受注を数えられない: %w", err)
		}

		// 与信超過の取引先: 未回収残高(issued の請求の total の合計)が与信限度額を超える取引先を数える。
		// ちょうど限度額の取引先は含めない。
		if err := tx.QueryRow(ctx,
			`SELECT count(*) FROM customers c
			 WHERE c.tenant_id = $1
			   AND COALESCE((
			     SELECT SUM(i.total) FROM invoices i
			     WHERE i.tenant_id = c.tenant_id AND i.customer_id = c.id AND i.status = 'issued'
			   ), 0) > c.credit_limit`,
		).Scan(&sum.CreditExceededCustomers); err != nil {
			return fmt.Errorf("与信超過の取引先を数えられない: %w", err)
		}

		// 在庫不足の商品: 利用可能在庫(on_hand - allocated)が 0 以下の在庫行を持つ商品を、
		// 重複を除いて数える。商品・倉庫の状態は問わない。
		if err := tx.QueryRow(ctx,
			`SELECT count(DISTINCT product_id) FROM stocks
			 WHERE tenant_id = $1 AND on_hand - allocated <= 0`,
		).Scan(&sum.LowStockProducts); err != nil {
			return fmt.Errorf("在庫不足の商品を数えられない: %w", err)
		}
		return nil
	})
	if err != nil {
		return Summary{}, err
	}
	return sum, nil
}
