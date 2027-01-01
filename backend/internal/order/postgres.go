package order

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/platform"
)

// PostgresStore は Store の Postgres 実装。
// 受注の確認(引当)や取消のように複数のテーブルを更新する操作は、
// platform.DB.WithTenant の 1 つのトランザクションの中で行う。
type PostgresStore struct {
	db *platform.DB
}

// NewPostgresStore は DB を使う PostgresStore を作る。
func NewPostgresStore(db *platform.DB) *PostgresStore {
	return &PostgresStore{db: db}
}

// orderHeaderSelect は受注のヘッダの SELECT。scanOrderHeader の順番とそろえる。
const orderHeaderSelect = `SELECT o.id, o.order_no, o.customer_id, c.code, c.name,
	to_char(o.ordered_on, 'YYYY-MM-DD'), to_char(o.requested_ship_on, 'YYYY-MM-DD'),
	o.status, o.subtotal, o.tax, o.total, o.created_at, o.updated_at
	FROM sales_orders o
	JOIN customers c ON c.tenant_id = o.tenant_id AND c.id = o.customer_id`

// scanOrderHeader は 1 行を SalesOrder のヘッダ部分に読み取る。
func scanOrderHeader(row pgx.Row) (SalesOrder, error) {
	var o SalesOrder
	var status string
	if err := row.Scan(
		&o.ID, &o.OrderNo, &o.CustomerID, &o.CustomerCode, &o.CustomerName,
		&o.OrderedOn, &o.RequestedShipOn,
		&status, &o.Subtotal, &o.Tax, &o.Total, &o.CreatedAt, &o.UpdatedAt,
	); err != nil {
		return SalesOrder{}, err
	}
	o.Status = Status(status)
	return o, nil
}

// Get は受注の詳細(明細、引当、出荷の要約)を返す。なければ(他テナントの ID でも)ErrNotFound。
func (s *PostgresStore) Get(ctx context.Context, tenantID, id string) (SalesOrder, error) {
	if !platform.IsUUID(id) {
		return SalesOrder{}, ErrNotFound
	}
	var o SalesOrder
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		var err error
		o, err = scanOrderHeader(tx.QueryRow(ctx, orderHeaderSelect+` WHERE o.tenant_id = $1 AND o.id = $2`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("受注を取得できない: %w", err)
		}
		if o.Lines, err = loadLines(ctx, tx, o.ID); err != nil {
			return err
		}
		if o.Allocations, err = loadAllocations(ctx, tx, o.ID); err != nil {
			return err
		}
		if o.Shipments, err = loadShipments(ctx, tx, o.ID); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return SalesOrder{}, err
	}
	return o, nil
}

// loadLines は受注の明細を商品の情報つきで line_no 順に返す。
func loadLines(ctx context.Context, tx platform.TenantTx, orderID string) ([]Line, error) {
	rows, err := tx.Query(ctx, `SELECT l.id, l.line_no, l.product_id, p.code, p.name, p.unit,
			l.quantity, l.unit_price, l.tax_rate, l.amount, l.allocated_quantity, l.shipped_quantity
		FROM sales_order_lines l
		JOIN products p ON p.tenant_id = l.tenant_id AND p.id = l.product_id
		WHERE l.tenant_id = $1 AND l.sales_order_id = $2
		ORDER BY l.line_no ASC`, orderID)
	if err != nil {
		return nil, fmt.Errorf("受注明細を取得できない: %w", err)
	}
	defer rows.Close()

	lines := make([]Line, 0)
	for rows.Next() {
		var l Line
		if err := rows.Scan(
			&l.ID, &l.LineNo, &l.ProductID, &l.ProductCode, &l.ProductName, &l.Unit,
			&l.Quantity, &l.UnitPrice, &l.TaxRate, &l.Amount, &l.AllocatedQuantity, &l.ShippedQuantity,
		); err != nil {
			return nil, fmt.Errorf("受注明細を読み取れない: %w", err)
		}
		l.BackorderedQuantity = l.Quantity - l.AllocatedQuantity
		lines = append(lines, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("受注明細を読み取れない: %w", err)
	}
	return lines, nil
}

// loadAllocations は受注の引当を明細順・倉庫コード順に返す。
func loadAllocations(ctx context.Context, tx platform.TenantTx, orderID string) ([]Allocation, error) {
	rows, err := tx.Query(ctx, `SELECT a.id, a.sales_order_line_id, a.warehouse_id, w.code, w.name,
			a.product_id, a.quantity, a.status
		FROM stock_allocations a
		JOIN warehouses w ON w.tenant_id = a.tenant_id AND w.id = a.warehouse_id
		JOIN sales_order_lines l ON l.tenant_id = a.tenant_id AND l.id = a.sales_order_line_id
		WHERE a.tenant_id = $1 AND l.sales_order_id = $2
		ORDER BY l.line_no ASC, w.code ASC, a.id ASC`, orderID)
	if err != nil {
		return nil, fmt.Errorf("引当を取得できない: %w", err)
	}
	defer rows.Close()

	allocs := make([]Allocation, 0)
	for rows.Next() {
		var a Allocation
		if err := rows.Scan(
			&a.ID, &a.SalesOrderLineID, &a.WarehouseID, &a.WarehouseCode, &a.WarehouseName,
			&a.ProductID, &a.Quantity, &a.Status,
		); err != nil {
			return nil, fmt.Errorf("引当を読み取れない: %w", err)
		}
		allocs = append(allocs, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("引当を読み取れない: %w", err)
	}
	return allocs, nil
}

// loadShipments は受注の出荷の要約を作成順に返す。
func loadShipments(ctx context.Context, tx platform.TenantTx, orderID string) ([]ShipmentSummary, error) {
	rows, err := tx.Query(ctx, `SELECT id, shipment_no, status, to_char(shipped_on, 'YYYY-MM-DD')
		FROM shipments
		WHERE tenant_id = $1 AND sales_order_id = $2
		ORDER BY created_at ASC, id ASC`, orderID)
	if err != nil {
		return nil, fmt.Errorf("出荷を取得できない: %w", err)
	}
	defer rows.Close()

	shipments := make([]ShipmentSummary, 0)
	for rows.Next() {
		var sh ShipmentSummary
		if err := rows.Scan(&sh.ID, &sh.ShipmentNo, &sh.Status, &sh.ShippedOn); err != nil {
			return nil, fmt.Errorf("出荷を読み取れない: %w", err)
		}
		shipments = append(shipments, sh)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("出荷を読み取れない: %w", err)
	}
	return shipments, nil
}

// List はテナントの受注を created_at DESC, id DESC で返す。
// 一覧の要素には明細・引当・出荷を含めない。
// Limit は既定 20・最大 100、Cursor は直前のページの最後の ID。
func (s *PostgresStore) List(ctx context.Context, tenantID string, f ListFilter) ([]SalesOrder, string, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}

	var items []SalesOrder
	var nextCursor string
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		args := []any{}
		addArg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args)+1)
		}
		where := ""
		if f.Status != "" {
			where += " AND o.status = " + addArg(string(f.Status))
		}
		if f.CustomerID != "" {
			if !platform.IsUUID(f.CustomerID) {
				return &ValidationError{Field: "customer_id", Reason: "invalid"}
			}
			where += " AND o.customer_id = " + addArg(f.CustomerID)
		}
		if f.OrderedOnFrom != "" {
			where += " AND o.ordered_on >= " + addArg(f.OrderedOnFrom) + "::text::date"
		}
		if f.OrderedOnTo != "" {
			where += " AND o.ordered_on <= " + addArg(f.OrderedOnTo) + "::text::date"
		}
		if f.Cursor != "" {
			if !platform.IsUUID(f.Cursor) {
				return platform.ErrInvalidCursor
			}
			var cursorCreatedAt time.Time
			err := tx.QueryRow(ctx,
				`SELECT created_at FROM sales_orders WHERE tenant_id = $1 AND id = $2`, f.Cursor,
			).Scan(&cursorCreatedAt)
			if errors.Is(err, pgx.ErrNoRows) {
				return platform.ErrInvalidCursor
			}
			if err != nil {
				return fmt.Errorf("カーソルの受注を取得できない: %w", err)
			}
			where += " AND (o.created_at, o.id) < (" + addArg(cursorCreatedAt) + ", " + addArg(f.Cursor) + ")"
		}
		limitPlaceholder := addArg(limit + 1)
		rows, err := tx.Query(ctx, orderHeaderSelect+` WHERE o.tenant_id = $1`+where+`
			ORDER BY o.created_at DESC, o.id DESC
			LIMIT `+limitPlaceholder, args...)
		if err != nil {
			return fmt.Errorf("受注を取得できない: %w", err)
		}
		defer rows.Close()

		orders := make([]SalesOrder, 0, limit+1)
		for rows.Next() {
			o, err := scanOrderHeader(rows)
			if err != nil {
				return fmt.Errorf("受注を読み取れない: %w", err)
			}
			orders = append(orders, o)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("受注を読み取れない: %w", err)
		}
		if len(orders) > limit {
			items = orders[:limit]
			nextCursor = items[limit-1].ID
		} else {
			items = orders
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if items == nil {
		items = []SalesOrder{}
	}
	return items, nextCursor, nil
}

// LookupProduct は単価と税を決めるための商品の情報を返す(R1)。
// 取引先または商品が無ければ ValidationError(not_found)を返す。
// 無効な取引先・商品の判定は Service が CustomerStatus / ProductStatus を見て行う。
func (s *PostgresStore) LookupProduct(ctx context.Context, tenantID, customerID, productID string) (ProductInfo, error) {
	if !platform.IsUUID(customerID) {
		return ProductInfo{}, &ValidationError{Field: "customer_id", Reason: "invalid"}
	}
	if !platform.IsUUID(productID) {
		return ProductInfo{}, &ValidationError{Field: "product_id", Reason: "invalid"}
	}
	var info ProductInfo
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		err := tx.QueryRow(ctx,
			`SELECT code, name, status FROM customers WHERE tenant_id = $1 AND id = $2`, customerID,
		).Scan(&info.CustomerCode, &info.CustomerName, &info.CustomerStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return &ValidationError{Field: "customer_id", Reason: "not_found"}
		}
		if err != nil {
			return fmt.Errorf("取引先を取得できない: %w", err)
		}

		err = tx.QueryRow(ctx,
			`SELECT id, code, name, unit, list_price, tax_rate, status FROM products WHERE tenant_id = $1 AND id = $2`, productID,
		).Scan(&info.ProductID, &info.Code, &info.Name, &info.Unit, &info.ListPrice, &info.TaxRate, &info.ProductStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return &ValidationError{Field: "product_id", Reason: "not_found"}
		}
		if err != nil {
			return fmt.Errorf("商品を取得できない: %w", err)
		}

		var customerPrice int64
		err = tx.QueryRow(ctx,
			`SELECT unit_price FROM customer_prices WHERE tenant_id = $1 AND customer_id = $2 AND product_id = $3`,
			customerID, productID,
		).Scan(&customerPrice)
		if errors.Is(err, pgx.ErrNoRows) {
			info.CustomerPrice = nil
		} else if err != nil {
			return fmt.Errorf("取引先別単価を取得できない: %w", err)
		} else {
			info.CustomerPrice = &customerPrice
		}
		return nil
	})
	if err != nil {
		return ProductInfo{}, err
	}
	return info, nil
}

// LookupCustomerByCode は発注 CSV の取り込みのためにコードで取引先を引く。
// 無ければ ValidationError(customer_code, not_found)を返す。
func (s *PostgresStore) LookupCustomerByCode(ctx context.Context, tenantID, code string) (CustomerInfo, error) {
	var info CustomerInfo
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		err := tx.QueryRow(ctx,
			`SELECT id, code, name, status FROM customers WHERE tenant_id = $1 AND code = $2`, code,
		).Scan(&info.ID, &info.Code, &info.Name, &info.Status)
		if errors.Is(err, pgx.ErrNoRows) {
			return &ValidationError{Field: "customer_code", Reason: "not_found"}
		}
		if err != nil {
			return fmt.Errorf("取引先を取得できない: %w", err)
		}
		return nil
	})
	if err != nil {
		return CustomerInfo{}, err
	}
	return info, nil
}

// LookupProductByCode は発注 CSV の取り込みのためにコードで商品を引く(R1)。
// 取引先別単価も付ける(取引先 ID が空・UUID でなければ付けない)。
// 無ければ ValidationError(product_code, not_found)を返す。
func (s *PostgresStore) LookupProductByCode(ctx context.Context, tenantID, customerID, code string) (ProductInfo, error) {
	var info ProductInfo
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		err := tx.QueryRow(ctx,
			`SELECT id, code, name, unit, list_price, tax_rate, status FROM products WHERE tenant_id = $1 AND code = $2`, code,
		).Scan(&info.ProductID, &info.Code, &info.Name, &info.Unit, &info.ListPrice, &info.TaxRate, &info.ProductStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return &ValidationError{Field: "product_code", Reason: "not_found"}
		}
		if err != nil {
			return fmt.Errorf("商品を取得できない: %w", err)
		}
		if !platform.IsUUID(customerID) {
			return nil
		}

		err = tx.QueryRow(ctx,
			`SELECT code, name, status FROM customers WHERE tenant_id = $1 AND id = $2`, customerID,
		).Scan(&info.CustomerCode, &info.CustomerName, &info.CustomerStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return &ValidationError{Field: "customer_code", Reason: "not_found"}
		}
		if err != nil {
			return fmt.Errorf("取引先を取得できない: %w", err)
		}

		var customerPrice int64
		err = tx.QueryRow(ctx,
			`SELECT unit_price FROM customer_prices WHERE tenant_id = $1 AND customer_id = $2 AND product_id = $3`,
			customerID, info.ProductID,
		).Scan(&customerPrice)
		if errors.Is(err, pgx.ErrNoRows) {
			info.CustomerPrice = nil
		} else if err != nil {
			return fmt.Errorf("取引先別単価を取得できない: %w", err)
		} else {
			info.CustomerPrice = &customerPrice
		}
		return nil
	})
	if err != nil {
		return ProductInfo{}, err
	}
	return info, nil
}

// ensureNotClosed は、日付が締め済み(closed の締めの期間内)なら ErrInvalidTransition を返す(R8)。
// 同じトランザクションの中で closings を確かめる。
func ensureNotClosed(ctx context.Context, tx platform.TenantTx, date string) error {
	var closed bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM closings
		WHERE tenant_id = $1 AND status = 'closed'
		  AND period_start <= $2::text::date AND $2::text::date <= period_end)`, date).Scan(&closed); err != nil {
		return fmt.Errorf("締め済みの期間を確認できない: %w", err)
	}
	if closed {
		return fmt.Errorf("締め済みの期間の受注は変更できない: %w", platform.ErrInvalidTransition)
	}
	return nil
}

// nextOrderNo は受注番号 SO-YYYYMM-0001 を採番する。YYYYMM は受注日から取る。
// document_numbers の行を UPDATE ... RETURNING で増やすので、同時でも重複しない。
func nextOrderNo(ctx context.Context, tx platform.TenantTx, orderedOn string) (string, error) {
	t, ok := parseDate(orderedOn)
	if !ok {
		return "", fmt.Errorf("受注日を解釈できない: %q", orderedOn)
	}
	period := t.Format("200601")
	var seq int
	if err := tx.QueryRow(ctx, `INSERT INTO document_numbers (tenant_id, kind, period, last_seq)
		VALUES ($1, 'sales_order', $2, 1)
		ON CONFLICT (tenant_id, kind, period) DO UPDATE SET last_seq = document_numbers.last_seq + 1
		RETURNING last_seq`, period).Scan(&seq); err != nil {
		return "", fmt.Errorf("受注番号を採番できない: %w", err)
	}
	return fmt.Sprintf("SO-%s-%04d", period, seq), nil
}

// insertLines は受注明細を登録する。
func insertLines(ctx context.Context, tx platform.TenantTx, orderID string, lines []Line, createdAt, updatedAt time.Time) error {
	for _, l := range lines {
		_, err := tx.Exec(ctx, `INSERT INTO sales_order_lines
			(tenant_id, id, sales_order_id, line_no, product_id, quantity, unit_price, tax_rate, amount,
			 allocated_quantity, shipped_quantity, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
			l.ID, orderID, l.LineNo, l.ProductID, l.Quantity, l.UnitPrice, l.TaxRate, l.Amount,
			l.AllocatedQuantity, l.ShippedQuantity, createdAt, updatedAt,
		)
		if err != nil {
			return fmt.Errorf("受注明細を登録できない: %w", err)
		}
	}
	return nil
}

// orderSnapshot は監査ログの before / after に残す受注の内容を作る。
func orderSnapshot(o SalesOrder) map[string]any {
	lines := make([]map[string]any, 0, len(o.Lines))
	for _, l := range o.Lines {
		lines = append(lines, map[string]any{
			"line_id":    l.ID,
			"line_no":    l.LineNo,
			"product_id": l.ProductID,
			"quantity":   l.Quantity,
			"unit_price": l.UnitPrice,
			"tax_rate":   l.TaxRate,
			"amount":     l.Amount,
		})
	}
	return map[string]any{
		"order_no":          o.OrderNo,
		"customer_id":       o.CustomerID,
		"ordered_on":        o.OrderedOn,
		"requested_ship_on": o.RequestedShipOn,
		"status":            string(o.Status),
		"subtotal":          o.Subtotal,
		"tax":               o.Tax,
		"total":             o.Total,
		"lines":             lines,
	}
}

// insertAudit は受注の監査ログを同じトランザクションで記録する。
func insertAudit(ctx context.Context, tx platform.TenantTx, tenantID, actorID, action, entityID string, before, after any, at time.Time) error {
	entry := audit.Entry{
		ID:         uuid.NewString(),
		TenantID:   tenantID,
		ActorID:    actorID,
		Action:     action,
		EntityType: audit.EntitySalesOrder,
		EntityID:   entityID,
		CreatedAt:  at,
	}
	if before != nil {
		b, err := json.Marshal(before)
		if err != nil {
			return fmt.Errorf("監査ログの before を作れない: %w", err)
		}
		entry.Before = b
	}
	if after != nil {
		b, err := json.Marshal(after)
		if err != nil {
			return fmt.Errorf("監査ログの after を作れない: %w", err)
		}
		entry.After = b
	}
	if err := audit.InsertTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("監査ログを記録できない: %w", err)
	}
	return nil
}

// validateOrderRefs は受注の取引先と商品の ID が UUID かを確かめる。
func validateOrderRefs(o SalesOrder) error {
	if !platform.IsUUID(o.CustomerID) {
		return &ValidationError{Field: "customer_id", Reason: "invalid"}
	}
	for i, l := range o.Lines {
		if !platform.IsUUID(l.ProductID) {
			return &ValidationError{Field: lineField(i, "product_id"), Reason: "invalid"}
		}
	}
	return nil
}

// insertOrderTx は 1 つのトランザクションの中で、締め済みの確認、採番、受注と明細の登録、
// 監査ログ order.created の記録を行う。o.OrderNo に採番した番号を入れる。
func insertOrderTx(ctx context.Context, tx platform.TenantTx, tenantID string, o *SalesOrder, actorID string) error {
	if err := ensureNotClosed(ctx, tx, o.OrderedOn); err != nil {
		return err
	}
	orderNo, err := nextOrderNo(ctx, tx, o.OrderedOn)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO sales_orders
		(tenant_id, id, order_no, customer_id, ordered_on, requested_ship_on, status,
		 subtotal, tax, total, created_by, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5::text::date, $6::text::date, $7, $8, $9, $10, $11, $12, $13)`,
		o.ID, orderNo, o.CustomerID, o.OrderedOn, o.RequestedShipOn, string(o.Status),
		o.Subtotal, o.Tax, o.Total, actorID, o.CreatedAt, o.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("受注を登録できない: %w", err)
	}
	if err := insertLines(ctx, tx, o.ID, o.Lines, o.CreatedAt, o.UpdatedAt); err != nil {
		return err
	}
	o.OrderNo = orderNo
	return insertAudit(ctx, tx, tenantID, actorID, audit.ActionOrderCreated, o.ID, nil, orderSnapshot(*o), o.CreatedAt)
}

// Create は受注番号を採番し、受注と明細を登録し、監査ログ order.created を記録する。
// 受注日が締め済みの期間なら ErrInvalidTransition。
func (s *PostgresStore) Create(ctx context.Context, tenantID string, o SalesOrder, actorID string) error {
	if err := validateOrderRefs(o); err != nil {
		return err
	}
	return s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		return insertOrderTx(ctx, tx, tenantID, &o, actorID)
	})
}

// CreateMany は複数の受注を 1 つのトランザクションで作る(発注 CSV の取り込み)。
// 1 件でも締め済みの期間なら全体をロールバックして ErrInvalidTransition。
func (s *PostgresStore) CreateMany(ctx context.Context, tenantID string, orders []SalesOrder, actorID string) error {
	for _, o := range orders {
		if err := validateOrderRefs(o); err != nil {
			return err
		}
	}
	return s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		for i := range orders {
			if err := insertOrderTx(ctx, tx, tenantID, &orders[i], actorID); err != nil {
				return err
			}
		}
		return nil
	})
}

// Update は下書きの受注のヘッダと明細を入れ替え、監査ログ order.updated を記録する。
// 下書きでなければ ErrInvalidTransition、無ければ(他テナントの ID でも)ErrNotFound。
func (s *PostgresStore) Update(ctx context.Context, tenantID string, o SalesOrder, actorID string, before SalesOrder) error {
	if !platform.IsUUID(o.ID) {
		return ErrNotFound
	}
	if !platform.IsUUID(o.CustomerID) {
		return &ValidationError{Field: "customer_id", Reason: "invalid"}
	}
	for i, l := range o.Lines {
		if !platform.IsUUID(l.ProductID) {
			return &ValidationError{Field: lineField(i, "product_id"), Reason: "invalid"}
		}
	}
	return s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		// 行をロックし、状態と現在の受注日を確かめる。
		var status, currentOrderedOn string
		err := tx.QueryRow(ctx,
			`SELECT status, to_char(ordered_on, 'YYYY-MM-DD') FROM sales_orders WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, o.ID,
		).Scan(&status, &currentOrderedOn)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("受注の状態を取得できない: %w", err)
		}
		if Status(status) != StatusDraft {
			return ErrInvalidTransition
		}
		// 変更前と変更後の受注日が締め済みの期間なら変更できない(R8)。
		if err := ensureNotClosed(ctx, tx, currentOrderedOn); err != nil {
			return err
		}
		if o.OrderedOn != currentOrderedOn {
			if err := ensureNotClosed(ctx, tx, o.OrderedOn); err != nil {
				return err
			}
		}

		if _, err := tx.Exec(ctx, `UPDATE sales_orders
			SET customer_id = $2, ordered_on = $3::text::date, requested_ship_on = $4::text::date,
			    subtotal = $5, tax = $6, total = $7, updated_at = $8
			WHERE tenant_id = $1 AND id = $9`,
			o.CustomerID, o.OrderedOn, o.RequestedShipOn, o.Subtotal, o.Tax, o.Total, o.UpdatedAt, o.ID,
		); err != nil {
			return fmt.Errorf("受注を更新できない: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`DELETE FROM sales_order_lines WHERE tenant_id = $1 AND sales_order_id = $2`, o.ID,
		); err != nil {
			return fmt.Errorf("受注明細を入れ替えられない: %w", err)
		}
		if err := insertLines(ctx, tx, o.ID, o.Lines, o.UpdatedAt, o.UpdatedAt); err != nil {
			return err
		}
		return insertAudit(ctx, tx, tenantID, actorID, audit.ActionOrderUpdated, o.ID,
			orderSnapshot(before), orderSnapshot(o), o.UpdatedAt)
	})
}

// lineForAllocation は引当のために読む受注明細。
type lineForAllocation struct {
	ID                string
	ProductID         string
	Quantity          int64
	AllocatedQuantity int64
}

// checkCreditLimit は与信チェック(R3)を行う。
// 未回収残高は同じテナントのその取引先の issued の請求の total の合計。
// 未回収残高 + 今回の受注の税込合計が与信限度額を超えるなら *CreditLimitExceededError を返す。
func checkCreditLimit(ctx context.Context, tx platform.TenantTx, customerID string, requested, creditLimit int64) error {
	var current int64
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(total), 0) FROM invoices
		WHERE tenant_id = $1 AND customer_id = $2 AND status = 'issued'`, customerID,
	).Scan(&current); err != nil {
		return fmt.Errorf("未回収残高を取得できない: %w", err)
	}
	if current+requested > creditLimit {
		return &CreditLimitExceededError{Limit: creditLimit, Current: current, Requested: requested}
	}
	return nil
}

// Confirm は下書きの受注を確認する(R4 / R5)。
// 明細ごとに、有効な倉庫を倉庫コード昇順に見て、利用可能在庫(on_hand - allocated)の範囲で引当てる。
// 在庫行は SELECT ... FOR UPDATE でロックし、複数の在庫行は商品 ID 昇順・倉庫コード昇順でロックしてデッドロックを避ける。
// 引当てきれない数量はバックオーダーとして残し、受注は confirmed にする。
func (s *PostgresStore) Confirm(ctx context.Context, tenantID, id, actorID string) error {
	if !platform.IsUUID(id) {
		return ErrNotFound
	}
	return s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		// 同じ受注の確認が同時に来ても二重に引当てないよう、受注の行を先にロックする。
		var status, customerID, orderedOn string
		var total, creditLimit int64
		err := tx.QueryRow(ctx,
			`SELECT status FROM sales_orders WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, id,
		).Scan(&status)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("受注を取得できない: %w", err)
		}
		// 判定の順番: draft か → 締め済みの期間か → 与信チェック(R3) → 引当。
		if Status(status) != StatusDraft {
			return ErrInvalidTransition
		}
		err = tx.QueryRow(ctx, `SELECT o.customer_id, to_char(o.ordered_on, 'YYYY-MM-DD'), o.total, c.credit_limit
			FROM sales_orders o
			JOIN customers c ON c.tenant_id = o.tenant_id AND c.id = o.customer_id
			WHERE o.tenant_id = $1 AND o.id = $2`, id,
		).Scan(&customerID, &orderedOn, &total, &creditLimit)
		if err != nil {
			return fmt.Errorf("受注と与信限度額を取得できない: %w", err)
		}
		if err := ensureNotClosed(ctx, tx, orderedOn); err != nil {
			return err
		}
		if err := checkCreditLimit(ctx, tx, customerID, total, creditLimit); err != nil {
			return err
		}

		lines, err := loadLinesForAllocation(ctx, tx, id)
		if err != nil {
			return err
		}

		// 対象商品の在庫行の候補を、商品 ID 昇順・倉庫コード昇順で集める(ロックの順番を固定する)。
		productSet := map[string]bool{}
		productIDs := make([]string, 0, len(lines))
		for _, l := range lines {
			if !productSet[l.ProductID] {
				productSet[l.ProductID] = true
				productIDs = append(productIDs, l.ProductID)
			}
		}
		sort.Strings(productIDs)

		type stockRef struct {
			id          string
			warehouseID string
			productID   string
		}
		refs := make([]stockRef, 0)
		if len(productIDs) > 0 {
			placeholders := make([]string, len(productIDs))
			args := make([]any, len(productIDs))
			for i, p := range productIDs {
				placeholders[i] = fmt.Sprintf("$%d", i+2)
				args[i] = p
			}
			rows, err := tx.Query(ctx, `SELECT s.id, s.warehouse_id, s.product_id
				FROM stocks s
				JOIN warehouses w ON w.tenant_id = s.tenant_id AND w.id = s.warehouse_id
				WHERE s.tenant_id = $1 AND w.status = 'active'
				  AND s.product_id IN (`+strings.Join(placeholders, ", ")+`)
				ORDER BY s.product_id ASC, w.code ASC, s.warehouse_id ASC`, args...)
			if err != nil {
				return fmt.Errorf("在庫行の候補を取得できない: %w", err)
			}
			for rows.Next() {
				var r stockRef
				if err := rows.Scan(&r.id, &r.warehouseID, &r.productID); err != nil {
					rows.Close()
					return fmt.Errorf("在庫行の候補を読み取れない: %w", err)
				}
				refs = append(refs, r)
			}
			if err := rows.Err(); err != nil {
				rows.Close()
				return fmt.Errorf("在庫行の候補を読み取れない: %w", err)
			}
			rows.Close()
		}

		// 候補の順番のまま 1 行ずつロックし、ロックを取ったあとの値を読む(R5)。
		type stockState struct {
			id          string
			warehouseID string
			onHand      int64
			allocated   int64
		}
		stocksByProduct := make(map[string][]stockState, len(productIDs))
		for _, r := range refs {
			st := stockState{id: r.id, warehouseID: r.warehouseID}
			if err := tx.QueryRow(ctx,
				`SELECT on_hand, allocated FROM stocks WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, r.id,
			).Scan(&st.onHand, &st.allocated); err != nil {
				return fmt.Errorf("在庫行をロックできない: %w", err)
			}
			stocksByProduct[r.productID] = append(stocksByProduct[r.productID], st)
		}

		now := time.Now().UTC()
		type lineResult struct {
			lineID    string
			allocated int64
		}
		results := make([]lineResult, 0, len(lines))
		for _, l := range lines {
			remaining := l.Quantity - l.AllocatedQuantity
			states := stocksByProduct[l.ProductID]
			for i := range states {
				if remaining <= 0 {
					break
				}
				st := &states[i]
				available := st.onHand - st.allocated
				if available <= 0 {
					continue
				}
				take := remaining
				if available < take {
					take = available
				}
				if _, err := tx.Exec(ctx, `INSERT INTO stock_allocations
					(tenant_id, id, sales_order_line_id, warehouse_id, product_id, quantity, status, created_at, updated_at)
					VALUES ($1, $2, $3, $4, $5, $6, 'active', $7, $8)`,
					uuid.NewString(), l.ID, st.warehouseID, l.ProductID, take, now, now,
				); err != nil {
					return fmt.Errorf("引当を登録できない: %w", err)
				}
				if _, err := tx.Exec(ctx,
					`UPDATE stocks SET allocated = allocated + $2, updated_at = $3 WHERE tenant_id = $1 AND id = $4`,
					take, now, st.id,
				); err != nil {
					return fmt.Errorf("在庫の引当済を増やせない: %w", err)
				}
				st.allocated += take
				remaining -= take
			}
			allocated := l.Quantity - remaining
			if allocated != l.AllocatedQuantity {
				if _, err := tx.Exec(ctx,
					`UPDATE sales_order_lines SET allocated_quantity = $2, updated_at = $3 WHERE tenant_id = $1 AND id = $4`,
					allocated, now, l.ID,
				); err != nil {
					return fmt.Errorf("明細の引当済数量を更新できない: %w", err)
				}
			}
			results = append(results, lineResult{lineID: l.ID, allocated: allocated})
		}

		if _, err := tx.Exec(ctx,
			`UPDATE sales_orders SET status = 'confirmed', updated_at = $2 WHERE tenant_id = $1 AND id = $3`,
			now, id,
		); err != nil {
			return fmt.Errorf("受注を確認済みにできない: %w", err)
		}

		lineAudits := make([]map[string]any, 0, len(results))
		for _, r := range results {
			lineAudits = append(lineAudits, map[string]any{
				"line_id":            r.lineID,
				"allocated_quantity": r.allocated,
			})
		}
		return insertAudit(ctx, tx, tenantID, actorID, audit.ActionOrderConfirmed, id,
			map[string]any{"status": string(StatusDraft)},
			map[string]any{"status": string(StatusConfirmed), "lines": lineAudits},
			now)
	})
}

// loadLinesForAllocation は引当のために受注明細を line_no 順に返す。
func loadLinesForAllocation(ctx context.Context, tx platform.TenantTx, orderID string) ([]lineForAllocation, error) {
	rows, err := tx.Query(ctx, `SELECT id, product_id, quantity, allocated_quantity
		FROM sales_order_lines
		WHERE tenant_id = $1 AND sales_order_id = $2
		ORDER BY line_no ASC`, orderID)
	if err != nil {
		return nil, fmt.Errorf("受注明細を取得できない: %w", err)
	}
	defer rows.Close()

	lines := make([]lineForAllocation, 0)
	for rows.Next() {
		var l lineForAllocation
		if err := rows.Scan(&l.ID, &l.ProductID, &l.Quantity, &l.AllocatedQuantity); err != nil {
			return nil, fmt.Errorf("受注明細を読み取れない: %w", err)
		}
		lines = append(lines, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("受注明細を読み取れない: %w", err)
	}
	return lines, nil
}

// Cancel は出荷前(draft と confirmed)の受注を取り消す(R7)。
// 出荷が 1 件でもあれば ErrInvalidTransition。
// confirmed なら有効な引当をすべて解除し、stocks.allocated を減らす。
func (s *PostgresStore) Cancel(ctx context.Context, tenantID, id, actorID string) error {
	if !platform.IsUUID(id) {
		return ErrNotFound
	}
	return s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		var status, orderedOn string
		err := tx.QueryRow(ctx,
			`SELECT status, to_char(ordered_on, 'YYYY-MM-DD') FROM sales_orders WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, id,
		).Scan(&status, &orderedOn)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("受注を取得できない: %w", err)
		}
		st := Status(status)
		if st != StatusDraft && st != StatusConfirmed {
			return ErrInvalidTransition
		}
		if err := ensureNotClosed(ctx, tx, orderedOn); err != nil {
			return err
		}

		var shipmentCount int
		if err := tx.QueryRow(ctx,
			`SELECT count(*) FROM shipments WHERE tenant_id = $1 AND sales_order_id = $2`, id,
		).Scan(&shipmentCount); err != nil {
			return fmt.Errorf("出荷を数えられない: %w", err)
		}
		if shipmentCount > 0 {
			return ErrInvalidTransition
		}

		now := time.Now().UTC()
		if st == StatusConfirmed {
			if err := releaseAllocations(ctx, tx, id, now); err != nil {
				return err
			}
		}

		if _, err := tx.Exec(ctx,
			`UPDATE sales_orders SET status = 'cancelled', updated_at = $2 WHERE tenant_id = $1 AND id = $3`,
			now, id,
		); err != nil {
			return fmt.Errorf("受注を取り消しにできない: %w", err)
		}
		return insertAudit(ctx, tx, tenantID, actorID, audit.ActionOrderCancelled, id,
			map[string]any{"status": status},
			map[string]any{"status": string(StatusCancelled)},
			now)
	})
}

// releaseAllocations は受注の有効な引当をすべて解除し、在庫の引当済を戻す。
// 在庫行は商品 ID 昇順・倉庫コード昇順でロックし、確認の引当と同じ順番にしてデッドロックを避ける。
func releaseAllocations(ctx context.Context, tx platform.TenantTx, orderID string, now time.Time) error {
	type allocRow struct {
		id          string
		warehouseID string
		productID   string
		quantity    int64
	}
	rows, err := tx.Query(ctx, `SELECT a.id, a.warehouse_id, a.product_id, a.quantity
		FROM stock_allocations a
		JOIN sales_order_lines l ON l.tenant_id = a.tenant_id AND l.id = a.sales_order_line_id
		JOIN warehouses w ON w.tenant_id = a.tenant_id AND w.id = a.warehouse_id
		WHERE a.tenant_id = $1 AND l.sales_order_id = $2 AND a.status = 'active'
		ORDER BY a.product_id ASC, w.code ASC, a.warehouse_id ASC, a.id ASC`, orderID)
	if err != nil {
		return fmt.Errorf("有効な引当を取得できない: %w", err)
	}
	allocs := make([]allocRow, 0)
	for rows.Next() {
		var a allocRow
		if err := rows.Scan(&a.id, &a.warehouseID, &a.productID, &a.quantity); err != nil {
			rows.Close()
			return fmt.Errorf("有効な引当を読み取れない: %w", err)
		}
		allocs = append(allocs, a)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("有効な引当を読み取れない: %w", err)
	}
	rows.Close()

	// 在庫行ごとの解除数量を、取得した順番(商品 ID 昇順・倉庫コード昇順)でまとめる。
	type stockKey struct {
		warehouseID string
		productID   string
	}
	order := make([]stockKey, 0, len(allocs))
	totals := make(map[stockKey]int64, len(allocs))
	for _, a := range allocs {
		k := stockKey{warehouseID: a.warehouseID, productID: a.productID}
		if _, ok := totals[k]; !ok {
			order = append(order, k)
		}
		totals[k] += a.quantity
	}
	for _, k := range order {
		var stockID string
		if err := tx.QueryRow(ctx,
			`SELECT id FROM stocks WHERE tenant_id = $1 AND warehouse_id = $2 AND product_id = $3 FOR UPDATE`,
			k.warehouseID, k.productID,
		).Scan(&stockID); err != nil {
			return fmt.Errorf("引当の在庫行をロックできない: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`UPDATE stocks SET allocated = allocated - $2, updated_at = $3 WHERE tenant_id = $1 AND id = $4`,
			totals[k], now, stockID,
		); err != nil {
			return fmt.Errorf("在庫の引当済を戻せない: %w", err)
		}
	}
	for _, a := range allocs {
		if _, err := tx.Exec(ctx,
			`UPDATE stock_allocations SET status = 'released', updated_at = $2 WHERE tenant_id = $1 AND id = $3`,
			now, a.id,
		); err != nil {
			return fmt.Errorf("引当を解除できない: %w", err)
		}
	}
	if _, err := tx.Exec(ctx,
		`UPDATE sales_order_lines SET allocated_quantity = 0, updated_at = $2 WHERE tenant_id = $1 AND sales_order_id = $3`,
		now, orderID,
	); err != nil {
		return fmt.Errorf("明細の引当済数量を戻せない: %w", err)
	}
	return nil
}
