package shipping

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"example.com/order-inventory-saas/internal/audit"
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

// shipmentSelect は出荷一覧・詳細の SELECT の共通部分。scanShipment の順番とそろえる。
const shipmentSelect = `SELECT s.id, s.shipment_no, s.sales_order_id, o.order_no, o.customer_id,
       c.code, c.name, s.shipped_on, s.status, s.created_by, s.shipped_by, s.shipped_at,
       s.created_at, s.updated_at
FROM shipments s
JOIN sales_orders o ON o.tenant_id = s.tenant_id AND o.id = s.sales_order_id
JOIN customers c ON c.tenant_id = o.tenant_id AND c.id = o.customer_id`

// scanShipment は 1 行を Shipment に読み取る。
func scanShipment(row pgx.Row) (Shipment, error) {
	var sh Shipment
	var shippedOn time.Time
	var status string
	if err := row.Scan(
		&sh.ID, &sh.ShipmentNo, &sh.SalesOrderID, &sh.OrderNo, &sh.CustomerID,
		&sh.CustomerCode, &sh.CustomerName, &shippedOn, &status, &sh.CreatedBy, &sh.ShippedBy, &sh.ShippedAt,
		&sh.CreatedAt, &sh.UpdatedAt,
	); err != nil {
		return Shipment{}, err
	}
	sh.ShippedOn = shippedOn.Format("2006-01-02")
	sh.Status = Status(status)
	return sh, nil
}

// List はテナントの出荷を created_at DESC, id DESC で返す。要素の Lines は空。
// Limit は既定 20・最大 100、Cursor は直前のページの最後の ID。
func (s *PostgresStore) List(ctx context.Context, tenantID string, f ListFilter) ([]Shipment, string, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	var items []Shipment
	var nextCursor string
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		args := []any{}
		addArg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args)+1)
		}

		cond := ""
		if f.Status != "" {
			cond += " AND s.status = " + addArg(string(f.Status))
		}
		if f.ShippedOnFrom != "" {
			cond += " AND s.shipped_on >= " + addArg(f.ShippedOnFrom) + "::text::date"
		}
		if f.ShippedOnTo != "" {
			cond += " AND s.shipped_on <= " + addArg(f.ShippedOnTo) + "::text::date"
		}
		if f.Cursor != "" {
			if !platform.IsUUID(f.Cursor) {
				return platform.ErrInvalidCursor
			}
			var cursorCreatedAt time.Time
			err := tx.QueryRow(ctx,
				`SELECT created_at FROM shipments WHERE tenant_id = $1 AND id = $2`, f.Cursor,
			).Scan(&cursorCreatedAt)
			if errors.Is(err, pgx.ErrNoRows) {
				return platform.ErrInvalidCursor
			}
			if err != nil {
				return fmt.Errorf("カーソルの出荷を取得できない: %w", err)
			}
			cond += fmt.Sprintf(" AND (s.created_at, s.id) < (%s, %s)", addArg(cursorCreatedAt), addArg(f.Cursor))
		}
		limitPlaceholder := addArg(limit + 1)
		rows, err := tx.Query(ctx,
			shipmentSelect+`
			 WHERE s.tenant_id = $1`+cond+`
			 ORDER BY s.created_at DESC, s.id DESC
			 LIMIT `+limitPlaceholder,
			args...,
		)
		if err != nil {
			return fmt.Errorf("出荷を取得できない: %w", err)
		}
		defer rows.Close()

		shipments := make([]Shipment, 0, limit+1)
		for rows.Next() {
			sh, err := scanShipment(rows)
			if err != nil {
				return fmt.Errorf("出荷を読み取れない: %w", err)
			}
			shipments = append(shipments, sh)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("出荷を読み取れない: %w", err)
		}
		if len(shipments) > limit {
			items = shipments[:limit]
			nextCursor = items[limit-1].ID
		} else {
			items = shipments
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if items == nil {
		items = []Shipment{}
	}
	return items, nextCursor, nil
}

// Get はテナントの出荷を明細つきで返す。なければ(他テナントの ID でも)ErrNotFound。
func (s *PostgresStore) Get(ctx context.Context, tenantID, id string) (Shipment, error) {
	if !platform.IsUUID(id) {
		return Shipment{}, ErrNotFound
	}
	var sh Shipment
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		var err error
		sh, err = scanShipment(tx.QueryRow(ctx,
			shipmentSelect+` WHERE s.tenant_id = $1 AND s.id = $2`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("出荷を取得できない: %w", err)
		}
		lines, err := loadLinesTx(ctx, tx, id)
		if err != nil {
			return err
		}
		sh.Lines = lines
		return nil
	})
	if err != nil {
		return Shipment{}, err
	}
	return sh, nil
}

// loadLinesTx は出荷の明細を倉庫・商品の名前つきで返す。
func loadLinesTx(ctx context.Context, tx platform.TenantTx, shipmentID string) ([]Line, error) {
	rows, err := tx.Query(ctx,
		`SELECT sl.id, sl.sales_order_line_id, sl.warehouse_id, w.code, w.name,
		        sl.product_id, p.code, p.name, p.unit, sl.quantity
		 FROM shipment_lines sl
		 JOIN sales_order_lines sol ON sol.tenant_id = sl.tenant_id AND sol.id = sl.sales_order_line_id
		 JOIN warehouses w ON w.tenant_id = sl.tenant_id AND w.id = sl.warehouse_id
		 JOIN products p ON p.tenant_id = sl.tenant_id AND p.id = sl.product_id
		 WHERE sl.tenant_id = $1 AND sl.shipment_id = $2
		 ORDER BY sol.line_no ASC, sl.id ASC`,
		shipmentID,
	)
	if err != nil {
		return nil, fmt.Errorf("出荷明細を取得できない: %w", err)
	}
	defer rows.Close()

	lines := make([]Line, 0)
	for rows.Next() {
		var l Line
		if err := rows.Scan(
			&l.ID, &l.SalesOrderLineID, &l.WarehouseID, &l.WarehouseCode, &l.WarehouseName,
			&l.ProductID, &l.ProductCode, &l.ProductName, &l.Unit, &l.Quantity,
		); err != nil {
			return nil, fmt.Errorf("出荷明細を読み取れない: %w", err)
		}
		lines = append(lines, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("出荷明細を読み取れない: %w", err)
	}
	return lines, nil
}

// Create は出荷を採番して登録し、同じトランザクションで監査ログ shipment.created を記録する。
func (s *PostgresStore) Create(ctx context.Context, tenantID string, sh Shipment, actorID string) error {
	if !platform.IsUUID(sh.SalesOrderID) {
		return &platform.ValidationError{Field: "sales_order_id", Reason: "invalid"}
	}
	return s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		shippedOn, err := time.Parse("2006-01-02", sh.ShippedOn)
		if err != nil {
			return &platform.ValidationError{Field: "shipped_on", Reason: "invalid"}
		}

		// 締め済みの期間に出荷日が入る出荷は作れない。
		if err := ensureOpenPeriodTx(ctx, tx, sh.ShippedOn); err != nil {
			return err
		}

		// 受注は confirmed か partially_shipped のときだけ出荷できる。
		var orderStatus string
		err = tx.QueryRow(ctx,
			`SELECT status FROM sales_orders WHERE tenant_id = $1 AND id = $2`, sh.SalesOrderID,
		).Scan(&orderStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("受注を取得できない: %w", err)
		}
		if orderStatus != "confirmed" && orderStatus != "partially_shipped" {
			return ErrInvalidTransition
		}

		// 明細が有効な引当の範囲に収まることを確かめ、商品 ID を埋める。
		if err := validateLinesTx(ctx, tx, sh.SalesOrderID, sh.Lines, ""); err != nil {
			return err
		}

		period := shippedOn.Format("200601")
		seq, err := nextDocumentSeqTx(ctx, tx, "shipment", period)
		if err != nil {
			return err
		}
		shipmentNo := fmt.Sprintf("SH-%s-%04d", period, seq)

		now := sh.CreatedAt
		if now.IsZero() {
			now = time.Now().UTC()
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO shipments
			 (tenant_id, id, shipment_no, sales_order_id, shipped_on, status, created_by, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			sh.ID, shipmentNo, sh.SalesOrderID, shippedOn, string(StatusDraft), sh.CreatedBy, now, now,
		); err != nil {
			return fmt.Errorf("出荷を登録できない: %w", err)
		}
		if err := insertLinesTx(ctx, tx, sh.ID, sh.Lines, now); err != nil {
			return err
		}

		after, err := json.Marshal(map[string]any{
			"shipment_no":    shipmentNo,
			"sales_order_id": sh.SalesOrderID,
			"shipped_on":     sh.ShippedOn,
			"lines":          auditLines(sh.Lines),
		})
		if err != nil {
			return err
		}
		entry := audit.Entry{
			ID:         uuid.NewString(),
			ActorID:    actorID,
			TenantID:   tenantID,
			Action:     audit.ActionShipmentCreated,
			EntityType: audit.EntityShipment,
			EntityID:   sh.ID,
			After:      after,
			CreatedAt:  now,
		}
		if err := audit.InsertTx(ctx, tx, entry); err != nil {
			return fmt.Errorf("監査ログを記録できない: %w", err)
		}
		return nil
	})
}

// Update は下書きの出荷の明細を入れ替え、監査ログ shipment.updated を記録する。
func (s *PostgresStore) Update(ctx context.Context, tenantID string, sh Shipment, actorID string, before Shipment) error {
	if !platform.IsUUID(sh.ID) {
		return ErrNotFound
	}
	return s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		var salesOrderID, status string
		var currentShippedOn time.Time
		err := tx.QueryRow(ctx,
			`SELECT sales_order_id, status, shipped_on FROM shipments WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, sh.ID,
		).Scan(&salesOrderID, &status, &currentShippedOn)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("出荷を取得できない: %w", err)
		}
		if status != string(StatusDraft) {
			return ErrInvalidTransition
		}

		// 現在の出荷日と変更後の出荷日が、どちらも締め済みの期間に入っていないことを確かめる。
		if err := ensureOpenPeriodTx(ctx, tx, currentShippedOn.Format("2006-01-02")); err != nil {
			return err
		}
		if err := ensureOpenPeriodTx(ctx, tx, sh.ShippedOn); err != nil {
			return err
		}

		var orderStatus string
		err = tx.QueryRow(ctx,
			`SELECT status FROM sales_orders WHERE tenant_id = $1 AND id = $2`, salesOrderID,
		).Scan(&orderStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("受注を取得できない: %w", err)
		}
		if orderStatus != "confirmed" && orderStatus != "partially_shipped" {
			return ErrInvalidTransition
		}

		// 自分の出荷の既存分は入れ替わるので、上限の計算から除く。
		if err := validateLinesTx(ctx, tx, salesOrderID, sh.Lines, sh.ID); err != nil {
			return err
		}

		now := sh.UpdatedAt
		if now.IsZero() {
			now = time.Now().UTC()
		}
		if _, err := tx.Exec(ctx,
			`DELETE FROM shipment_lines WHERE tenant_id = $1 AND shipment_id = $2`, sh.ID,
		); err != nil {
			return fmt.Errorf("出荷明細を消せない: %w", err)
		}
		if err := insertLinesTx(ctx, tx, sh.ID, sh.Lines, now); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE shipments SET updated_at = $2 WHERE tenant_id = $1 AND id = $3`, now, sh.ID,
		); err != nil {
			return fmt.Errorf("出荷を更新できない: %w", err)
		}

		beforeJSON, err := json.Marshal(map[string]any{
			"shipment_no":    before.ShipmentNo,
			"sales_order_id": salesOrderID,
			"shipped_on":     before.ShippedOn,
			"lines":          auditLines(before.Lines),
		})
		if err != nil {
			return err
		}
		afterJSON, err := json.Marshal(map[string]any{
			"shipment_no":    before.ShipmentNo,
			"sales_order_id": salesOrderID,
			"shipped_on":     before.ShippedOn,
			"lines":          auditLines(sh.Lines),
		})
		if err != nil {
			return err
		}
		entry := audit.Entry{
			ID:         uuid.NewString(),
			ActorID:    actorID,
			TenantID:   tenantID,
			Action:     audit.ActionShipmentUpdated,
			EntityType: audit.EntityShipment,
			EntityID:   sh.ID,
			Before:     beforeJSON,
			After:      afterJSON,
			CreatedAt:  now,
		}
		if err := audit.InsertTx(ctx, tx, entry); err != nil {
			return fmt.Errorf("監査ログを記録できない: %w", err)
		}
		return nil
	})
}

// shipLine は Ship の処理で使う出荷明細の写し。
type shipLine struct {
	salesOrderLineID string
	warehouseID      string
	productID        string
	quantity         int64
}

// Ship は下書きの出荷を確定する。
// 1 つのトランザクションで在庫をロックして減らし、引当を消費し、受注明細の出荷済数量と
// 受注の状態を更新し、監査ログ shipment.shipped を記録する。
func (s *PostgresStore) Ship(ctx context.Context, tenantID, id, actorID string) error {
	if !platform.IsUUID(id) {
		return ErrNotFound
	}
	return s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		// 出荷をロックして状態を確かめる。
		var salesOrderID, status string
		var shippedOn time.Time
		err := tx.QueryRow(ctx,
			`SELECT sales_order_id, status, shipped_on FROM shipments WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, id,
		).Scan(&salesOrderID, &status, &shippedOn)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("出荷を取得できない: %w", err)
		}
		if status != string(StatusDraft) {
			return ErrInvalidTransition
		}
		// 締め済みの期間に出荷日がある出荷は確定できない。
		if err := ensureOpenPeriodTx(ctx, tx, shippedOn.Format("2006-01-02")); err != nil {
			return err
		}

		// 受注をロックして、同じ受注の出荷確定を直列にする。
		var orderStatus string
		err = tx.QueryRow(ctx,
			`SELECT status FROM sales_orders WHERE tenant_id = $1 AND id = $2 FOR UPDATE`, salesOrderID,
		).Scan(&orderStatus)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("受注を取得できない: %w", err)
		}
		if orderStatus != "confirmed" && orderStatus != "partially_shipped" {
			return ErrInvalidTransition
		}

		// 出荷明細を読み取る(後で別のクエリを流すので先に閉じる)。
		lines, err := loadShipLinesTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if len(lines) == 0 {
			return fmt.Errorf("出荷明細がない: %w", platform.ErrInsufficientAllocation)
		}

		// 在庫は商品 ID 昇順、倉庫 ID 昇順でロックしてデッドロックを避ける。
		type stockKey struct{ productID, warehouseID string }
		need := make(map[stockKey]int64)
		keys := make([]stockKey, 0)
		for _, l := range lines {
			k := stockKey{productID: l.productID, warehouseID: l.warehouseID}
			if _, ok := need[k]; !ok {
				keys = append(keys, k)
			}
			need[k] += l.quantity
		}
		sort.Slice(keys, func(i, j int) bool {
			if keys[i].productID != keys[j].productID {
				return keys[i].productID < keys[j].productID
			}
			return keys[i].warehouseID < keys[j].warehouseID
		})

		now := time.Now().UTC()
		for _, k := range keys {
			qty := need[k]
			var onHand, allocated int64
			err := tx.QueryRow(ctx,
				`SELECT on_hand, allocated FROM stocks
				 WHERE tenant_id = $1 AND warehouse_id = $2 AND product_id = $3 FOR UPDATE`,
				k.warehouseID, k.productID,
			).Scan(&onHand, &allocated)
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("在庫がない: %w", platform.ErrInsufficientAllocation)
			}
			if err != nil {
				return fmt.Errorf("在庫を取得できない: %w", err)
			}
			if onHand < qty || allocated < qty {
				return fmt.Errorf("在庫か引当が足りない: %w", platform.ErrInsufficientAllocation)
			}
			if _, err := tx.Exec(ctx,
				`UPDATE stocks
				 SET on_hand = on_hand - $2, allocated = allocated - $2, updated_at = $3
				 WHERE tenant_id = $1 AND warehouse_id = $4 AND product_id = $5`,
				qty, now, k.warehouseID, k.productID,
			); err != nil {
				return fmt.Errorf("在庫を減らせない: %w", err)
			}
		}

		// 引当を消費し、受注明細の出荷済数量を増やす。
		for _, l := range lines {
			if err := consumeAllocationsTx(ctx, tx, l, now); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx,
				`UPDATE sales_order_lines
				 SET shipped_quantity = shipped_quantity + $2, updated_at = $3
				 WHERE tenant_id = $1 AND id = $4`,
				l.quantity, now, l.salesOrderLineID,
			)
			if err != nil {
				return fmt.Errorf("受注明細を更新できない: %w", err)
			}
			if tag.RowsAffected() == 0 {
				return ErrNotFound
			}
		}

		// 受注の全明細が出荷済みなら shipped、そうでなければ partially_shipped にする。
		var remaining, total int64
		if err := tx.QueryRow(ctx,
			`SELECT count(*) FILTER (WHERE shipped_quantity < quantity), count(*)
			 FROM sales_order_lines WHERE tenant_id = $1 AND sales_order_id = $2`,
			salesOrderID,
		).Scan(&remaining, &total); err != nil {
			return fmt.Errorf("受注明細を数えられない: %w", err)
		}
		newOrderStatus := "partially_shipped"
		if total > 0 && remaining == 0 {
			newOrderStatus = "shipped"
		}
		if _, err := tx.Exec(ctx,
			`UPDATE sales_orders SET status = $2, updated_at = $3 WHERE tenant_id = $1 AND id = $4`,
			newOrderStatus, now, salesOrderID,
		); err != nil {
			return fmt.Errorf("受注を更新できない: %w", err)
		}

		if _, err := tx.Exec(ctx,
			`UPDATE shipments
			 SET status = $2, shipped_by = $3, shipped_at = $4, updated_at = $4
			 WHERE tenant_id = $1 AND id = $5`,
			string(StatusShipped), actorID, now, id,
		); err != nil {
			return fmt.Errorf("出荷を確定できない: %w", err)
		}

		before, err := json.Marshal(map[string]any{"status": string(StatusDraft)})
		if err != nil {
			return err
		}
		after, err := json.Marshal(map[string]any{
			"status":         string(StatusShipped),
			"sales_order_id": salesOrderID,
			"order_status":   newOrderStatus,
		})
		if err != nil {
			return err
		}
		entry := audit.Entry{
			ID:         uuid.NewString(),
			ActorID:    actorID,
			TenantID:   tenantID,
			Action:     audit.ActionShipmentShipped,
			EntityType: audit.EntityShipment,
			EntityID:   id,
			Before:     before,
			After:      after,
			CreatedAt:  now,
		}
		if err := audit.InsertTx(ctx, tx, entry); err != nil {
			return fmt.Errorf("監査ログを記録できない: %w", err)
		}
		return nil
	})
}

// ensureOpenPeriodTx は、出荷日が締め済み(closed)の期間に入っていないことを確かめる。
// 締め済みの期間に出荷日が入っていれば platform.ErrInvalidTransition を包むエラーを返す。
func ensureOpenPeriodTx(ctx context.Context, tx platform.TenantTx, shippedOn string) error {
	if shippedOn == "" {
		return nil
	}
	var closed bool
	if err := tx.QueryRow(ctx,
		`SELECT EXISTS (
		   SELECT 1 FROM closings
		   WHERE tenant_id = $1 AND status = 'closed'
		     AND period_start <= $2::text::date AND period_end >= $2::text::date
		 )`, shippedOn,
	).Scan(&closed); err != nil {
		return fmt.Errorf("締め済みの期間を確認できない: %w", err)
	}
	if closed {
		return fmt.Errorf("締め済みの期間の出荷は変更できない: %w", platform.ErrInvalidTransition)
	}
	return nil
}

// loadShipLinesTx は出荷明細を Ship で使う形で読み取る。
func loadShipLinesTx(ctx context.Context, tx platform.TenantTx, shipmentID string) ([]shipLine, error) {
	rows, err := tx.Query(ctx,
		`SELECT sales_order_line_id, warehouse_id, product_id, quantity
		 FROM shipment_lines WHERE tenant_id = $1 AND shipment_id = $2
		 ORDER BY sales_order_line_id ASC, warehouse_id ASC`,
		shipmentID,
	)
	if err != nil {
		return nil, fmt.Errorf("出荷明細を取得できない: %w", err)
	}
	defer rows.Close()

	lines := make([]shipLine, 0)
	for rows.Next() {
		var l shipLine
		if err := rows.Scan(&l.salesOrderLineID, &l.warehouseID, &l.productID, &l.quantity); err != nil {
			return nil, fmt.Errorf("出荷明細を読み取れない: %w", err)
		}
		lines = append(lines, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("出荷明細を読み取れない: %w", err)
	}
	return lines, nil
}

// consumeAllocationsTx は受注明細・倉庫の有効な引当をロックして、出荷数量の分だけ消費する。
// 引当の数量がちょうど出荷数量なら shipped にし、多ければ数量を減らして active のまま残す。
func consumeAllocationsTx(ctx context.Context, tx platform.TenantTx, l shipLine, now time.Time) error {
	type allocation struct {
		id       string
		quantity int64
	}
	rows, err := tx.Query(ctx,
		`SELECT id, quantity FROM stock_allocations
		 WHERE tenant_id = $1 AND sales_order_line_id = $2 AND warehouse_id = $3 AND status = 'active'
		 ORDER BY id ASC FOR UPDATE`,
		l.salesOrderLineID, l.warehouseID,
	)
	if err != nil {
		return fmt.Errorf("引当を取得できない: %w", err)
	}
	allocs := make([]allocation, 0)
	for rows.Next() {
		var a allocation
		if err := rows.Scan(&a.id, &a.quantity); err != nil {
			rows.Close()
			return fmt.Errorf("引当を読み取れない: %w", err)
		}
		allocs = append(allocs, a)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return fmt.Errorf("引当を読み取れない: %w", err)
	}
	rows.Close()

	remaining := l.quantity
	for _, a := range allocs {
		if remaining == 0 {
			break
		}
		if a.quantity <= remaining {
			if _, err := tx.Exec(ctx,
				`UPDATE stock_allocations SET status = 'shipped', updated_at = $2
				 WHERE tenant_id = $1 AND id = $3`,
				now, a.id,
			); err != nil {
				return fmt.Errorf("引当を更新できない: %w", err)
			}
			remaining -= a.quantity
			continue
		}
		if _, err := tx.Exec(ctx,
			`UPDATE stock_allocations SET quantity = quantity - $2, updated_at = $3
			 WHERE tenant_id = $1 AND id = $4`,
			remaining, now, a.id,
		); err != nil {
			return fmt.Errorf("引当を更新できない: %w", err)
		}
		remaining = 0
	}
	if remaining > 0 {
		return fmt.Errorf("引当が足りない: %w", platform.ErrInsufficientAllocation)
	}
	return nil
}

// lineField は明細の項目名を返す(例: lines[0].warehouse_id)。
func lineField(index int, name string) string {
	return fmt.Sprintf("lines[%d].%s", index, name)
}

// validateLinesTx は出荷明細が受注の有効な引当の範囲に収まることを確かめ、商品 ID を埋める。
// 上限は「有効な引当の数量 - 同じ受注明細・倉庫に対する既存の下書き出荷の合計」で、
// 出荷確定で減らした引当の数量にはすでに出荷済の分が反映されている。
// excludeShipmentID は入れ替え中の自分の出荷の ID(新規作成なら空)。
func validateLinesTx(ctx context.Context, tx platform.TenantTx, salesOrderID string, lines []Line, excludeShipmentID string) error {
	for i := range lines {
		l := &lines[i]
		if !platform.IsUUID(l.SalesOrderLineID) {
			return &platform.ValidationError{Field: lineField(i, "sales_order_line_id"), Reason: "invalid"}
		}
		if !platform.IsUUID(l.WarehouseID) {
			return &platform.ValidationError{Field: lineField(i, "warehouse_id"), Reason: "invalid"}
		}

		// 受注明細がその受注のものかを確かめ、商品 ID を取る。
		var productID string
		err := tx.QueryRow(ctx,
			`SELECT product_id FROM sales_order_lines
			 WHERE tenant_id = $1 AND id = $2 AND sales_order_id = $3`,
			l.SalesOrderLineID, salesOrderID,
		).Scan(&productID)
		if errors.Is(err, pgx.ErrNoRows) {
			return &platform.ValidationError{Field: "lines", Reason: "invalid"}
		}
		if err != nil {
			return fmt.Errorf("受注明細を取得できない: %w", err)
		}
		l.ProductID = productID

		var allocated int64
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(SUM(quantity), 0) FROM stock_allocations
			 WHERE tenant_id = $1 AND sales_order_line_id = $2 AND warehouse_id = $3 AND status = 'active'`,
			l.SalesOrderLineID, l.WarehouseID,
		).Scan(&allocated); err != nil {
			return fmt.Errorf("引当を取得できない: %w", err)
		}

		var draftUsed int64
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(SUM(sl.quantity), 0)
			 FROM shipment_lines sl
			 JOIN shipments s ON s.tenant_id = sl.tenant_id AND s.id = sl.shipment_id
			 WHERE sl.tenant_id = $1 AND sl.sales_order_line_id = $2 AND sl.warehouse_id = $3
			   AND s.status = 'draft' AND s.id::text <> $4`,
			l.SalesOrderLineID, l.WarehouseID, excludeShipmentID,
		).Scan(&draftUsed); err != nil {
			return fmt.Errorf("既存の出荷明細を取得できない: %w", err)
		}

		if l.Quantity > allocated-draftUsed {
			return &platform.ValidationError{Field: "lines", Reason: "insufficient"}
		}
	}
	return nil
}

// insertLinesTx は出荷明細を登録する。
func insertLinesTx(ctx context.Context, tx platform.TenantTx, shipmentID string, lines []Line, createdAt time.Time) error {
	for _, l := range lines {
		lineID := l.ID
		if lineID == "" {
			lineID = uuid.NewString()
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO shipment_lines
			 (tenant_id, id, shipment_id, sales_order_line_id, warehouse_id, product_id, quantity, created_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			lineID, shipmentID, l.SalesOrderLineID, l.WarehouseID, l.ProductID, l.Quantity, createdAt,
		); err != nil {
			return fmt.Errorf("出荷明細を登録できない: %w", err)
		}
	}
	return nil
}

// nextDocumentSeqTx は、種類と年月の採番を 1 つ進めて連番を返す。
func nextDocumentSeqTx(ctx context.Context, tx platform.TenantTx, kind, period string) (int, error) {
	var seq int
	err := tx.QueryRow(ctx,
		`INSERT INTO document_numbers (tenant_id, kind, period, last_seq)
		 VALUES ($1, $2, $3, 1)
		 ON CONFLICT (tenant_id, kind, period)
		 DO UPDATE SET last_seq = document_numbers.last_seq + 1
		 RETURNING last_seq`,
		kind, period,
	).Scan(&seq)
	if err != nil {
		return 0, fmt.Errorf("出荷番号を採番できない: %w", err)
	}
	return seq, nil
}

// auditLines は監査ログに残す明細の一覧を作る。
func auditLines(lines []Line) []map[string]any {
	out := make([]map[string]any, 0, len(lines))
	for _, l := range lines {
		out = append(out, map[string]any{
			"sales_order_line_id": l.SalesOrderLineID,
			"warehouse_id":        l.WarehouseID,
			"product_id":          l.ProductID,
			"quantity":            l.Quantity,
		})
	}
	return out
}
