package notify

import (
	"context"
	"fmt"
	"time"

	"example.com/order-inventory-saas/internal/platform"
)

// PostgresStore は Store の Postgres 実装。
// テナントをまたいで対象を集めるので、テナントに紐づかない接続プールを直接使う。
// テナントのデータを読む SQL には必ず tenant_id の条件を書く。
type PostgresStore struct {
	db *platform.DB
}

// NewPostgresStore は DB を使う PostgresStore を作る。
func NewPostgresStore(db *platform.DB) *PostgresStore {
	return &PostgresStore{db: db}
}

// ListTenants は通知の対象にするテナントの ID を返す。
func (s *PostgresStore) ListTenants(ctx context.Context) ([]string, error) {
	rows, err := s.db.Pool().Query(ctx, `SELECT id::text FROM tenants ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("テナントを取得できない: %w", err)
	}
	defer rows.Close()

	ids := make([]string, 0)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("テナントを読み取れない: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("テナントを読み取れない: %w", err)
	}
	return ids, nil
}

// ListAdminEmails はテナントの有効な管理者のメールをメールアドレス順で返す。
func (s *PostgresStore) ListAdminEmails(ctx context.Context, tenantID string) ([]string, error) {
	rows, err := s.db.Pool().Query(ctx,
		`SELECT email FROM users
		 WHERE tenant_id = $1 AND role = 'admin' AND status = 'active'
		 ORDER BY email ASC`, tenantID,
	)
	if err != nil {
		return nil, fmt.Errorf("管理者のメールを取得できない: %w", err)
	}
	defer rows.Close()

	emails := make([]string, 0)
	for rows.Next() {
		var email string
		if err := rows.Scan(&email); err != nil {
			return nil, fmt.Errorf("管理者のメールを読み取れない: %w", err)
		}
		emails = append(emails, email)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("管理者のメールを読み取れない: %w", err)
	}
	return emails, nil
}

// ListDelayedShipments は、出荷希望日が今日より前で、まだ出荷されていない明細が残る
// confirmed / partially_shipped の受注を返す。
func (s *PostgresStore) ListDelayedShipments(ctx context.Context, tenantID, today string) ([]DelayedShipment, error) {
	rows, err := s.db.Pool().Query(ctx,
		`SELECT o.id::text, o.order_no, c.name, o.requested_ship_on, SUM(l.quantity - l.shipped_quantity)
		 FROM sales_orders o
		 JOIN customers c ON c.tenant_id = o.tenant_id AND c.id = o.customer_id
		 JOIN sales_order_lines l ON l.tenant_id = o.tenant_id AND l.sales_order_id = o.id
		 WHERE o.tenant_id = $1
		   AND o.status IN ('confirmed', 'partially_shipped')
		   AND o.requested_ship_on IS NOT NULL
		   AND o.requested_ship_on < $2::text::date
		   AND l.quantity > l.shipped_quantity
		 GROUP BY o.id, o.order_no, c.name, o.requested_ship_on
		 ORDER BY o.requested_ship_on ASC, o.order_no ASC`, tenantID, today,
	)
	if err != nil {
		return nil, fmt.Errorf("出荷遅延の受注を取得できない: %w", err)
	}
	defer rows.Close()

	delayed := make([]DelayedShipment, 0)
	for rows.Next() {
		var d DelayedShipment
		var requestedOn time.Time
		if err := rows.Scan(&d.OrderID, &d.OrderNo, &d.CustomerName, &requestedOn, &d.Remaining); err != nil {
			return nil, fmt.Errorf("出荷遅延の受注を読み取れない: %w", err)
		}
		d.RequestedShipOn = requestedOn.Format("2006-01-02")
		delayed = append(delayed, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("出荷遅延の受注を読み取れない: %w", err)
	}
	return delayed, nil
}

// ListCreditExceededCustomers は、未回収残高(issued の請求の total の合計)が
// 与信限度額を超える取引先を返す。
func (s *PostgresStore) ListCreditExceededCustomers(ctx context.Context, tenantID string) ([]CreditExceededCustomer, error) {
	rows, err := s.db.Pool().Query(ctx,
		`SELECT c.id::text, c.code, c.name, c.credit_limit, COALESCE(SUM(i.total), 0)
		 FROM customers c
		 LEFT JOIN invoices i
		   ON i.tenant_id = c.tenant_id AND i.customer_id = c.id AND i.status = 'issued'
		 WHERE c.tenant_id = $1
		 GROUP BY c.id, c.code, c.name, c.credit_limit
		 HAVING COALESCE(SUM(i.total), 0) > c.credit_limit
		 ORDER BY c.code ASC`, tenantID,
	)
	if err != nil {
		return nil, fmt.Errorf("与信超過の取引先を取得できない: %w", err)
	}
	defer rows.Close()

	customers := make([]CreditExceededCustomer, 0)
	for rows.Next() {
		var c CreditExceededCustomer
		if err := rows.Scan(&c.CustomerID, &c.Code, &c.Name, &c.CreditLimit, &c.Outstanding); err != nil {
			return nil, fmt.Errorf("与信超過の取引先を読み取れない: %w", err)
		}
		customers = append(customers, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("与信超過の取引先を読み取れない: %w", err)
	}
	return customers, nil
}
