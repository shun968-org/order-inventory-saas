package inventory

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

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

// isUniqueViolation は、Postgres の一意制約違反(23505)かを返す。
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// warehouseColumns は warehouses の SELECT の列。scanWarehouse の順番とそろえる。
const warehouseColumns = `id, tenant_id, code, name, status, created_at, updated_at`

// scanWarehouse は 1 行を Warehouse に読み取る。
func scanWarehouse(row pgx.Row) (Warehouse, error) {
	var w Warehouse
	var status string
	if err := row.Scan(&w.ID, &w.TenantID, &w.Code, &w.Name, &status, &w.CreatedAt, &w.UpdatedAt); err != nil {
		return Warehouse{}, err
	}
	w.Status = Status(status)
	return w, nil
}

// ListWarehouses はテナントの倉庫を created_at ASC, id ASC で返す。
func (s *PostgresStore) ListWarehouses(ctx context.Context, tenantID string, p ListParams) ([]Warehouse, string, error) {
	limit := normalizeLimit(p.Limit)

	var items []Warehouse
	var nextCursor string
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		// WithTenant が tenant_id を $1 に入れるので、こちらで足す引数は $2 から数える。
		args := []any{}
		addArg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args)+1)
		}

		pageCond := ""
		if p.Cursor != "" {
			if !platform.IsUUID(p.Cursor) {
				return platform.ErrInvalidCursor
			}
			var cursorCreatedAt time.Time
			err := tx.QueryRow(ctx,
				`SELECT created_at FROM warehouses WHERE tenant_id = $1 AND id = $2`, p.Cursor,
			).Scan(&cursorCreatedAt)
			if errors.Is(err, pgx.ErrNoRows) {
				return platform.ErrInvalidCursor
			}
			if err != nil {
				return fmt.Errorf("カーソルの倉庫を取得できない: %w", err)
			}
			pageCond = fmt.Sprintf(" AND (created_at, id) > (%s, %s)", addArg(cursorCreatedAt), addArg(p.Cursor))
		}

		limitPlaceholder := addArg(limit + 1)
		rows, err := tx.Query(ctx,
			`SELECT `+warehouseColumns+` FROM warehouses
			 WHERE tenant_id = $1`+pageCond+`
			 ORDER BY created_at ASC, id ASC
			 LIMIT `+limitPlaceholder,
			args...,
		)
		if err != nil {
			return fmt.Errorf("倉庫を取得できない: %w", err)
		}
		defer rows.Close()

		warehouses := make([]Warehouse, 0, limit+1)
		for rows.Next() {
			w, err := scanWarehouse(rows)
			if err != nil {
				return fmt.Errorf("倉庫を読み取れない: %w", err)
			}
			warehouses = append(warehouses, w)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("倉庫を読み取れない: %w", err)
		}
		if len(warehouses) > limit {
			items = warehouses[:limit]
			nextCursor = items[limit-1].ID
		} else {
			items = warehouses
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if items == nil {
		items = []Warehouse{}
	}
	return items, nextCursor, nil
}

// GetWarehouse はテナントの倉庫を返す。なければ(他テナントの ID でも)ErrNotFound。
func (s *PostgresStore) GetWarehouse(ctx context.Context, tenantID, id string) (Warehouse, error) {
	if !platform.IsUUID(id) {
		return Warehouse{}, ErrNotFound
	}
	var w Warehouse
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		var err error
		w, err = scanWarehouse(tx.QueryRow(ctx,
			`SELECT `+warehouseColumns+` FROM warehouses WHERE tenant_id = $1 AND id = $2`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	if err != nil {
		return Warehouse{}, err
	}
	return w, nil
}

// CreateWarehouse は倉庫を作り、同じトランザクションで監査ログを記録する。
// 同じコードの倉庫がいれば ErrConflict。
func (s *PostgresStore) CreateWarehouse(ctx context.Context, w Warehouse, entry audit.Entry) error {
	return s.db.WithTenant(ctx, w.TenantID, func(ctx context.Context, tx platform.TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO warehouses (tenant_id, id, code, name, status, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			w.ID, w.Code, w.Name, string(w.Status), w.CreatedAt, w.UpdatedAt,
		)
		if err != nil {
			if isUniqueViolation(err) {
				return ErrConflict
			}
			return fmt.Errorf("倉庫を登録できない: %w", err)
		}
		if err := audit.InsertTx(ctx, tx, entry); err != nil {
			return fmt.Errorf("監査ログを記録できない: %w", err)
		}
		return nil
	})
}

// UpdateWarehouse は倉庫を更新し、同じトランザクションで監査ログを記録する。
// テナントに倉庫がいなければ(他テナントの ID でも)ErrNotFound。
func (s *PostgresStore) UpdateWarehouse(ctx context.Context, w Warehouse, entry audit.Entry) error {
	return s.db.WithTenant(ctx, w.TenantID, func(ctx context.Context, tx platform.TenantTx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE warehouses
			 SET code = $2, name = $3, status = $4, updated_at = $5
			 WHERE tenant_id = $1 AND id = $6`,
			w.Code, w.Name, string(w.Status), w.UpdatedAt, w.ID,
		)
		if err != nil {
			if isUniqueViolation(err) {
				return ErrConflict
			}
			return fmt.Errorf("倉庫を更新できない: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if err := audit.InsertTx(ctx, tx, entry); err != nil {
			return fmt.Errorf("監査ログを記録できない: %w", err)
		}
		return nil
	})
}

// ListStocks は在庫を倉庫コード ASC、商品コード ASC、在庫行の id ASC で返す。
func (s *PostgresStore) ListStocks(ctx context.Context, tenantID string, f StockFilter) ([]Stock, string, error) {
	if f.WarehouseID != "" && !platform.IsUUID(f.WarehouseID) {
		return nil, "", &ValidationError{Field: "warehouse_id", Reason: "invalid"}
	}
	if f.ProductID != "" && !platform.IsUUID(f.ProductID) {
		return nil, "", &ValidationError{Field: "product_id", Reason: "invalid"}
	}
	limit := normalizeLimit(f.Limit)

	var items []Stock
	var nextCursor string
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		args := []any{}
		addArg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args)+1)
		}

		cond := ""
		if f.WarehouseID != "" {
			cond += " AND s.warehouse_id = " + addArg(f.WarehouseID)
		}
		if f.ProductID != "" {
			cond += " AND s.product_id = " + addArg(f.ProductID)
		}
		if f.AvailableLt != nil {
			cond += " AND (s.on_hand - s.allocated) < " + addArg(*f.AvailableLt)
		}

		pageCond := ""
		if f.Cursor != "" {
			if !platform.IsUUID(f.Cursor) {
				return platform.ErrInvalidCursor
			}
			var cursorWarehouseCode, cursorProductCode string
			err := tx.QueryRow(ctx,
				`SELECT w.code, p.code FROM stocks s
				 JOIN warehouses w ON w.id = s.warehouse_id AND w.tenant_id = s.tenant_id
				 JOIN products p ON p.id = s.product_id AND p.tenant_id = s.tenant_id
				 WHERE s.tenant_id = $1 AND s.id = $2`,
				f.Cursor,
			).Scan(&cursorWarehouseCode, &cursorProductCode)
			if errors.Is(err, pgx.ErrNoRows) {
				return platform.ErrInvalidCursor
			}
			if err != nil {
				return fmt.Errorf("カーソルの在庫を取得できない: %w", err)
			}
			pageCond = fmt.Sprintf(" AND (w.code, p.code, s.id) > (%s, %s, %s)",
				addArg(cursorWarehouseCode), addArg(cursorProductCode), addArg(f.Cursor))
		}

		limitPlaceholder := addArg(limit + 1)
		rows, err := tx.Query(ctx,
			`SELECT s.id, s.warehouse_id, w.code, w.name, s.product_id, p.code, p.name, p.unit, s.on_hand, s.allocated
			 FROM stocks s
			 JOIN warehouses w ON w.id = s.warehouse_id AND w.tenant_id = s.tenant_id
			 JOIN products p ON p.id = s.product_id AND p.tenant_id = s.tenant_id
			 WHERE s.tenant_id = $1`+cond+pageCond+`
			 ORDER BY w.code ASC, p.code ASC, s.id ASC
			 LIMIT `+limitPlaceholder,
			args...,
		)
		if err != nil {
			return fmt.Errorf("在庫を取得できない: %w", err)
		}
		defer rows.Close()

		stocks := make([]Stock, 0, limit+1)
		ids := make([]string, 0, limit+1)
		for rows.Next() {
			var st Stock
			var id string
			if err := rows.Scan(
				&id, &st.WarehouseID, &st.WarehouseCode, &st.WarehouseName,
				&st.ProductID, &st.ProductCode, &st.ProductName, &st.Unit,
				&st.OnHand, &st.Allocated,
			); err != nil {
				return fmt.Errorf("在庫を読み取れない: %w", err)
			}
			st.Available = st.OnHand - st.Allocated
			stocks = append(stocks, st)
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("在庫を読み取れない: %w", err)
		}
		if len(stocks) > limit {
			items = stocks[:limit]
			nextCursor = ids[limit-1]
		} else {
			items = stocks
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if items == nil {
		items = []Stock{}
	}
	return items, nextCursor, nil
}

// GetStock は倉庫と商品の組の在庫を、有効な引当の内訳つきで返す。なければ ErrNotFound。
func (s *PostgresStore) GetStock(ctx context.Context, tenantID, warehouseID, productID string) (StockDetail, error) {
	if !platform.IsUUID(warehouseID) || !platform.IsUUID(productID) {
		return StockDetail{}, ErrNotFound
	}
	var detail StockDetail
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		err := tx.QueryRow(ctx,
			`SELECT s.warehouse_id, w.code, w.name, s.product_id, p.code, p.name, p.unit, s.on_hand, s.allocated
			 FROM stocks s
			 JOIN warehouses w ON w.id = s.warehouse_id AND w.tenant_id = s.tenant_id
			 JOIN products p ON p.id = s.product_id AND p.tenant_id = s.tenant_id
			 WHERE s.tenant_id = $1 AND s.warehouse_id = $2 AND s.product_id = $3`,
			warehouseID, productID,
		).Scan(
			&detail.WarehouseID, &detail.WarehouseCode, &detail.WarehouseName,
			&detail.ProductID, &detail.ProductCode, &detail.ProductName, &detail.Unit,
			&detail.OnHand, &detail.Allocated,
		)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("在庫を取得できない: %w", err)
		}
		detail.Available = detail.OnHand - detail.Allocated

		rows, err := tx.Query(ctx,
			`SELECT sa.id, so.id, so.order_no, sa.quantity, sa.created_at
			 FROM stock_allocations sa
			 JOIN sales_order_lines sol ON sol.id = sa.sales_order_line_id AND sol.tenant_id = sa.tenant_id
			 JOIN sales_orders so ON so.id = sol.sales_order_id AND so.tenant_id = sa.tenant_id
			 WHERE sa.tenant_id = $1 AND sa.warehouse_id = $2 AND sa.product_id = $3 AND sa.status = 'active'
			 ORDER BY sa.created_at ASC, sa.id ASC`,
			warehouseID, productID,
		)
		if err != nil {
			return fmt.Errorf("引当を取得できない: %w", err)
		}
		defer rows.Close()

		allocs := make([]AllocationView, 0)
		for rows.Next() {
			var a AllocationView
			if err := rows.Scan(&a.ID, &a.SalesOrderID, &a.OrderNo, &a.Quantity, &a.CreatedAt); err != nil {
				return fmt.Errorf("引当を読み取れない: %w", err)
			}
			allocs = append(allocs, a)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("引当を読み取れない: %w", err)
		}
		detail.Allocations = allocs
		return nil
	})
	if err != nil {
		return StockDetail{}, err
	}
	return detail, nil
}

// receiptColumns は goods_receipts の SELECT の列。scanGoodsReceipt の順番とそろえる。
const receiptColumns = `id, tenant_id, warehouse_id, product_id, quantity, received_on, note, created_by, created_at`

// scanGoodsReceipt は 1 行を GoodsReceipt に読み取る。
func scanGoodsReceipt(row pgx.Row) (GoodsReceipt, error) {
	var r GoodsReceipt
	var receivedOn time.Time
	if err := row.Scan(&r.ID, &r.TenantID, &r.WarehouseID, &r.ProductID, &r.Quantity, &receivedOn, &r.Note, &r.CreatedBy, &r.CreatedAt); err != nil {
		return GoodsReceipt{}, err
	}
	r.ReceivedOn = receivedOn.Format("2006-01-02")
	return r, nil
}

// ListGoodsReceipts は入荷を created_at DESC, id DESC で返す。
func (s *PostgresStore) ListGoodsReceipts(ctx context.Context, tenantID string, f ReceiptFilter) ([]GoodsReceipt, string, error) {
	if f.WarehouseID != "" && !platform.IsUUID(f.WarehouseID) {
		return nil, "", &ValidationError{Field: "warehouse_id", Reason: "invalid"}
	}
	if f.ProductID != "" && !platform.IsUUID(f.ProductID) {
		return nil, "", &ValidationError{Field: "product_id", Reason: "invalid"}
	}
	limit := normalizeLimit(f.Limit)

	var items []GoodsReceipt
	var nextCursor string
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		args := []any{}
		addArg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args)+1)
		}

		cond := ""
		if f.WarehouseID != "" {
			cond += " AND warehouse_id = " + addArg(f.WarehouseID)
		}
		if f.ProductID != "" {
			cond += " AND product_id = " + addArg(f.ProductID)
		}

		pageCond := ""
		if f.Cursor != "" {
			if !platform.IsUUID(f.Cursor) {
				return platform.ErrInvalidCursor
			}
			var cursorCreatedAt time.Time
			err := tx.QueryRow(ctx,
				`SELECT created_at FROM goods_receipts WHERE tenant_id = $1 AND id = $2`, f.Cursor,
			).Scan(&cursorCreatedAt)
			if errors.Is(err, pgx.ErrNoRows) {
				return platform.ErrInvalidCursor
			}
			if err != nil {
				return fmt.Errorf("カーソルの入荷を取得できない: %w", err)
			}
			pageCond = fmt.Sprintf(" AND (created_at, id) < (%s, %s)", addArg(cursorCreatedAt), addArg(f.Cursor))
		}

		limitPlaceholder := addArg(limit + 1)
		rows, err := tx.Query(ctx,
			`SELECT `+receiptColumns+` FROM goods_receipts
			 WHERE tenant_id = $1`+cond+pageCond+`
			 ORDER BY created_at DESC, id DESC
			 LIMIT `+limitPlaceholder,
			args...,
		)
		if err != nil {
			return fmt.Errorf("入荷を取得できない: %w", err)
		}
		defer rows.Close()

		receipts := make([]GoodsReceipt, 0, limit+1)
		for rows.Next() {
			r, err := scanGoodsReceipt(rows)
			if err != nil {
				return fmt.Errorf("入荷を読み取れない: %w", err)
			}
			receipts = append(receipts, r)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("入荷を読み取れない: %w", err)
		}
		if len(receipts) > limit {
			items = receipts[:limit]
			nextCursor = items[limit-1].ID
		} else {
			items = receipts
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if items == nil {
		items = []GoodsReceipt{}
	}
	return items, nextCursor, nil
}

// ensureWarehouseActive は、テナントに有効な倉庫があることを確かめる。
// 無ければ ValidationError(warehouse_id, not_found)、無効なら ValidationError(warehouse_id, invalid)。
func ensureWarehouseActive(ctx context.Context, tx platform.TenantTx, id string) error {
	if !platform.IsUUID(id) {
		return &ValidationError{Field: "warehouse_id", Reason: "invalid"}
	}
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM warehouses WHERE tenant_id = $1 AND id = $2`, id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return &ValidationError{Field: "warehouse_id", Reason: "not_found"}
	}
	if err != nil {
		return fmt.Errorf("倉庫を取得できない: %w", err)
	}
	if status != string(StatusActive) {
		return &ValidationError{Field: "warehouse_id", Reason: "invalid"}
	}
	return nil
}

// ensureProductActive は、テナントに有効な商品があることを確かめる。
// 無ければ ValidationError(product_id, not_found)、無効なら ValidationError(product_id, invalid)。
func ensureProductActive(ctx context.Context, tx platform.TenantTx, id string) error {
	if !platform.IsUUID(id) {
		return &ValidationError{Field: "product_id", Reason: "invalid"}
	}
	var status string
	err := tx.QueryRow(ctx, `SELECT status FROM products WHERE tenant_id = $1 AND id = $2`, id).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return &ValidationError{Field: "product_id", Reason: "not_found"}
	}
	if err != nil {
		return fmt.Errorf("商品を取得できない: %w", err)
	}
	if status != string(StatusActive) {
		return &ValidationError{Field: "product_id", Reason: "invalid"}
	}
	return nil
}

// ReceiveGoods は、在庫行をロックして実在庫を増やし、入荷と監査ログを同じトランザクションで記録する。
func (s *PostgresStore) ReceiveGoods(ctx context.Context, tenantID, actorID string, r GoodsReceipt) (GoodsReceipt, error) {
	receivedOn, err := time.Parse("2006-01-02", r.ReceivedOn)
	if err != nil {
		return GoodsReceipt{}, &ValidationError{Field: "received_on", Reason: "invalid"}
	}
	now := r.CreatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}

	err = s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		if err := ensureWarehouseActive(ctx, tx, r.WarehouseID); err != nil {
			return err
		}
		if err := ensureProductActive(ctx, tx, r.ProductID); err != nil {
			return err
		}

		// 在庫行が無ければ作る。同時に入荷しても重複 INSERT にならないよう ON CONFLICT DO NOTHING にし、
		// そのあと FOR UPDATE で行をロックしてから数量を読む。
		if _, err := tx.Exec(ctx,
			`INSERT INTO stocks (tenant_id, id, warehouse_id, product_id, on_hand, allocated, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, 0, 0, $5, $5)
			 ON CONFLICT (tenant_id, warehouse_id, product_id) DO NOTHING`,
			uuid.NewString(), r.WarehouseID, r.ProductID, now,
		); err != nil {
			return fmt.Errorf("在庫行を作成できない: %w", err)
		}

		var stockID string
		var onHand, allocated int64
		if err := tx.QueryRow(ctx,
			`SELECT id, on_hand, allocated FROM stocks
			 WHERE tenant_id = $1 AND warehouse_id = $2 AND product_id = $3
			 FOR UPDATE`,
			r.WarehouseID, r.ProductID,
		).Scan(&stockID, &onHand, &allocated); err != nil {
			return fmt.Errorf("在庫行を取得できない: %w", err)
		}

		newOnHand := onHand + r.Quantity
		if _, err := tx.Exec(ctx,
			`UPDATE stocks SET on_hand = $2, updated_at = $3 WHERE tenant_id = $1 AND id = $4`,
			newOnHand, now, stockID,
		); err != nil {
			return fmt.Errorf("在庫を更新できない: %w", err)
		}

		if _, err := tx.Exec(ctx,
			`INSERT INTO goods_receipts (tenant_id, id, warehouse_id, product_id, quantity, received_on, note, created_by, created_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			r.ID, r.WarehouseID, r.ProductID, r.Quantity, receivedOn, r.Note, r.CreatedBy, now,
		); err != nil {
			return fmt.Errorf("入荷を登録できない: %w", err)
		}

		before, err := stockAuditJSON(r.WarehouseID, r.ProductID, onHand, allocated)
		if err != nil {
			return err
		}
		after, err := stockAuditJSON(r.WarehouseID, r.ProductID, newOnHand, allocated)
		if err != nil {
			return err
		}
		if err := audit.InsertTx(ctx, tx, audit.Entry{
			ID:         uuid.NewString(),
			TenantID:   tenantID,
			ActorID:    actorID,
			Action:     audit.ActionStockReceived,
			EntityType: audit.EntityStock,
			EntityID:   stockID,
			Before:     before,
			After:      after,
			CreatedAt:  now,
		}); err != nil {
			return fmt.Errorf("監査ログを記録できない: %w", err)
		}
		return nil
	})
	if err != nil {
		return GoodsReceipt{}, err
	}
	r.TenantID = tenantID
	r.CreatedAt = now
	return r, nil
}

// adjustmentColumns は stock_adjustments の SELECT の列。scanStockAdjustment の順番とそろえる。
const adjustmentColumns = `id, tenant_id, warehouse_id, product_id, on_hand_before, on_hand_after, reason, created_by, created_at`

// scanStockAdjustment は 1 行を StockAdjustment に読み取る。
func scanStockAdjustment(row pgx.Row) (StockAdjustment, error) {
	var a StockAdjustment
	if err := row.Scan(&a.ID, &a.TenantID, &a.WarehouseID, &a.ProductID, &a.OnHandBefore, &a.OnHandAfter, &a.Reason, &a.CreatedBy, &a.CreatedAt); err != nil {
		return StockAdjustment{}, err
	}
	return a, nil
}

// ListStockAdjustments は棚卸調整を created_at DESC, id DESC で返す。
func (s *PostgresStore) ListStockAdjustments(ctx context.Context, tenantID string, f ReceiptFilter) ([]StockAdjustment, string, error) {
	if f.WarehouseID != "" && !platform.IsUUID(f.WarehouseID) {
		return nil, "", &ValidationError{Field: "warehouse_id", Reason: "invalid"}
	}
	if f.ProductID != "" && !platform.IsUUID(f.ProductID) {
		return nil, "", &ValidationError{Field: "product_id", Reason: "invalid"}
	}
	limit := normalizeLimit(f.Limit)

	var items []StockAdjustment
	var nextCursor string
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		args := []any{}
		addArg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args)+1)
		}

		cond := ""
		if f.WarehouseID != "" {
			cond += " AND warehouse_id = " + addArg(f.WarehouseID)
		}
		if f.ProductID != "" {
			cond += " AND product_id = " + addArg(f.ProductID)
		}

		pageCond := ""
		if f.Cursor != "" {
			if !platform.IsUUID(f.Cursor) {
				return platform.ErrInvalidCursor
			}
			var cursorCreatedAt time.Time
			err := tx.QueryRow(ctx,
				`SELECT created_at FROM stock_adjustments WHERE tenant_id = $1 AND id = $2`, f.Cursor,
			).Scan(&cursorCreatedAt)
			if errors.Is(err, pgx.ErrNoRows) {
				return platform.ErrInvalidCursor
			}
			if err != nil {
				return fmt.Errorf("カーソルの棚卸調整を取得できない: %w", err)
			}
			pageCond = fmt.Sprintf(" AND (created_at, id) < (%s, %s)", addArg(cursorCreatedAt), addArg(f.Cursor))
		}

		limitPlaceholder := addArg(limit + 1)
		rows, err := tx.Query(ctx,
			`SELECT `+adjustmentColumns+` FROM stock_adjustments
			 WHERE tenant_id = $1`+cond+pageCond+`
			 ORDER BY created_at DESC, id DESC
			 LIMIT `+limitPlaceholder,
			args...,
		)
		if err != nil {
			return fmt.Errorf("棚卸調整を取得できない: %w", err)
		}
		defer rows.Close()

		adjustments := make([]StockAdjustment, 0, limit+1)
		for rows.Next() {
			a, err := scanStockAdjustment(rows)
			if err != nil {
				return fmt.Errorf("棚卸調整を読み取れない: %w", err)
			}
			adjustments = append(adjustments, a)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("棚卸調整を読み取れない: %w", err)
		}
		if len(adjustments) > limit {
			items = adjustments[:limit]
			nextCursor = items[limit-1].ID
		} else {
			items = adjustments
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if items == nil {
		items = []StockAdjustment{}
	}
	return items, nextCursor, nil
}

// AdjustStock は、在庫行をロックして実在庫を置き換え、棚卸調整と監査ログを同じトランザクションで記録する。
func (s *PostgresStore) AdjustStock(ctx context.Context, tenantID, actorID string, a StockAdjustment) (StockAdjustment, error) {
	now := a.CreatedAt
	if now.IsZero() {
		now = time.Now().UTC()
	}

	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		if err := ensureWarehouseActive(ctx, tx, a.WarehouseID); err != nil {
			return err
		}
		if err := ensureProductActive(ctx, tx, a.ProductID); err != nil {
			return err
		}

		var stockID string
		var onHand, allocated int64
		err := tx.QueryRow(ctx,
			`SELECT id, on_hand, allocated FROM stocks
			 WHERE tenant_id = $1 AND warehouse_id = $2 AND product_id = $3
			 FOR UPDATE`,
			a.WarehouseID, a.ProductID,
		).Scan(&stockID, &onHand, &allocated)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("在庫行を取得できない: %w", err)
		}

		if a.OnHandAfter < allocated {
			return &ValidationError{Field: "on_hand_after", Reason: "insufficient"}
		}

		a.OnHandBefore = onHand
		if _, err := tx.Exec(ctx,
			`UPDATE stocks SET on_hand = $2, updated_at = $3 WHERE tenant_id = $1 AND id = $4`,
			a.OnHandAfter, now, stockID,
		); err != nil {
			return fmt.Errorf("在庫を更新できない: %w", err)
		}

		if _, err := tx.Exec(ctx,
			`INSERT INTO stock_adjustments
			 (tenant_id, id, warehouse_id, product_id, on_hand_before, on_hand_after, reason, created_by, created_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			a.ID, a.WarehouseID, a.ProductID, onHand, a.OnHandAfter, a.Reason, a.CreatedBy, now,
		); err != nil {
			return fmt.Errorf("棚卸調整を登録できない: %w", err)
		}

		before, err := stockAuditJSON(a.WarehouseID, a.ProductID, onHand, allocated)
		if err != nil {
			return err
		}
		after, err := stockAuditJSON(a.WarehouseID, a.ProductID, a.OnHandAfter, allocated)
		if err != nil {
			return err
		}
		if err := audit.InsertTx(ctx, tx, audit.Entry{
			ID:         uuid.NewString(),
			TenantID:   tenantID,
			ActorID:    actorID,
			Action:     audit.ActionStockAdjusted,
			EntityType: audit.EntityStock,
			EntityID:   stockID,
			Before:     before,
			After:      after,
			CreatedAt:  now,
		}); err != nil {
			return fmt.Errorf("監査ログを記録できない: %w", err)
		}
		return nil
	})
	if err != nil {
		return StockAdjustment{}, err
	}
	a.TenantID = tenantID
	a.CreatedAt = now
	return a, nil
}
