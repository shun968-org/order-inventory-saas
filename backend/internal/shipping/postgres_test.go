package shipping

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/platform"
)

// testDBLockKey は、パッケージをまたいで並行に動く統合テストを直列にするアドバイザリロックのキー。
// user パッケージと同じキーを使い、同じ DB を空にし合わないようにする。
const testDBLockKey int64 = 727001

// lockTestDB はテストが終わるまで DB 全体のアドバイザリロックを取る。
func lockTestDB(t *testing.T, db *platform.DB) {
	t.Helper()
	ctx := context.Background()
	conn, err := db.Pool().Acquire(ctx)
	if err != nil {
		t.Fatalf("ロック用の接続を取得できない: %v", err)
	}
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, testDBLockKey); err != nil {
		conn.Release()
		t.Fatalf("テスト用のロックを取得できない: %v", err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, testDBLockKey)
		conn.Release()
	})
}

// setupPGTest は TEST_DATABASE_DSN があれば実際の Postgres に接続し、
// テーブルを空にしてから PostgresStore と Service を返す。無ければ統合テストを飛ばす。
func setupPGTest(t *testing.T) (*platform.DB, *PostgresStore, *Service) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN が設定されていないので Postgres の統合テストを飛ばす")
	}
	ctx := context.Background()
	db, err := platform.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Postgres に接続できない: %v", err)
	}
	t.Cleanup(db.Close)
	lockTestDB(t, db)
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("マイグレーションを適用できない: %v", err)
	}
	if _, err := db.Pool().Exec(ctx, `TRUNCATE audit_logs, shipment_lines, shipments, stock_allocations,
		sales_order_lines, sales_orders, stocks, goods_receipts, stock_adjustments,
		customer_prices, customers, products, warehouses, document_numbers, users, tenants CASCADE`); err != nil {
		t.Fatalf("テーブルを空にできない: %v", err)
	}
	store := NewPostgresStore(db)
	return db, store, NewService(store)
}

// basic は統合テストの準備データ一式。受注は confirmed、数量 10、引当 10、在庫は実在庫 20・引当 10。
type basic struct {
	tenantID     string
	actorID      string
	actor        platform.Actor
	customerID   string
	productID    string
	warehouseID  string
	orderID      string
	orderLineID  string
	allocationID string
}

func createTenant(t *testing.T, db *platform.DB, name string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO tenants (id, name, status, created_at, updated_at) VALUES ($1, $2, 'active', $3, $3)`,
		id, name, now,
	); err != nil {
		t.Fatalf("テナントを作成できない: %v", err)
	}
	return id
}

func createUser(t *testing.T, db *platform.DB, tenantID, role string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO users (id, tenant_id, email, display_name, role, status, created_at, updated_at)
		 VALUES ($1, $2, $3, '操作者', $4, 'active', $5, $5)`,
		id, tenantID, id+"@example.com", role, now,
	); err != nil {
		t.Fatalf("ユーザーを作成できない: %v", err)
	}
	return id
}

func createCustomer(t *testing.T, db *platform.DB, tenantID, code, name string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO customers (id, tenant_id, code, name, billing_address, closing_day, payment_terms_days,
		                        credit_limit, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, '', 31, 30, 1000000, 'active', $5, $5)`,
		id, tenantID, code, name, now,
	); err != nil {
		t.Fatalf("取引先を作成できない: %v", err)
	}
	return id
}

func createProduct(t *testing.T, db *platform.DB, tenantID, code, name, unit string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO products (id, tenant_id, code, name, unit, list_price, tax_rate, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, 1000, 10, 'active', $6, $6)`,
		id, tenantID, code, name, unit, now,
	); err != nil {
		t.Fatalf("商品を作成できない: %v", err)
	}
	return id
}

func createWarehouse(t *testing.T, db *platform.DB, tenantID, code, name string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO warehouses (id, tenant_id, code, name, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, 'active', $5, $5)`,
		id, tenantID, code, name, now,
	); err != nil {
		t.Fatalf("倉庫を作成できない: %v", err)
	}
	return id
}

func createStock(t *testing.T, db *platform.DB, tenantID, warehouseID, productID string, onHand, allocated int64) {
	t.Helper()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO stocks (id, tenant_id, warehouse_id, product_id, on_hand, allocated, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $7)`,
		uuid.NewString(), tenantID, warehouseID, productID, onHand, allocated, now,
	); err != nil {
		t.Fatalf("在庫を作成できない: %v", err)
	}
}

func createOrder(t *testing.T, db *platform.DB, tenantID, orderNo, customerID, status, createdBy string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO sales_orders (id, tenant_id, order_no, customer_id, ordered_on, status,
		                           subtotal, tax, total, created_by, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, '2027-01-05', $5, 0, 0, 0, $6, $7, $7)`,
		id, tenantID, orderNo, customerID, status, createdBy, now,
	); err != nil {
		t.Fatalf("受注を作成できない: %v", err)
	}
	return id
}

func createOrderLine(t *testing.T, db *platform.DB, tenantID, orderID string, lineNo int, productID string, quantity, allocatedQty, shippedQty int64) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO sales_order_lines (id, tenant_id, sales_order_id, line_no, product_id, quantity,
		                                unit_price, tax_rate, amount, allocated_quantity, shipped_quantity,
		                                created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, 1000, 10, $7, $8, $9, $10, $10)`,
		id, tenantID, orderID, lineNo, productID, quantity, quantity*1000, allocatedQty, shippedQty, now,
	); err != nil {
		t.Fatalf("受注明細を作成できない: %v", err)
	}
	return id
}

func createAllocation(t *testing.T, db *platform.DB, tenantID, orderLineID, warehouseID, productID string, quantity int64, status string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO stock_allocations (id, tenant_id, sales_order_line_id, warehouse_id, product_id,
		                                quantity, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $8)`,
		id, tenantID, orderLineID, warehouseID, productID, quantity, status, now,
	); err != nil {
		t.Fatalf("引当を作成できない: %v", err)
	}
	return id
}

// seedBasic は統合テスト用の準備データを一式作る。
func seedBasic(t *testing.T, db *platform.DB) basic {
	t.Helper()
	tenantID := createTenant(t, db, "テスト商事")
	actorID := createUser(t, db, tenantID, platform.RoleWarehouse)
	customerID := createCustomer(t, db, tenantID, "C001", "取引先A")
	productID := createProduct(t, db, tenantID, "P001", "商品A", "個")
	warehouseID := createWarehouse(t, db, tenantID, "W001", "東京倉庫")
	createStock(t, db, tenantID, warehouseID, productID, 20, 10)
	orderID := createOrder(t, db, tenantID, "SO-202701-0001", customerID, "confirmed", actorID)
	orderLineID := createOrderLine(t, db, tenantID, orderID, 1, productID, 10, 10, 0)
	allocationID := createAllocation(t, db, tenantID, orderLineID, warehouseID, productID, 10, "active")
	return basic{
		tenantID:     tenantID,
		actorID:      actorID,
		actor:        platform.Actor{UserID: actorID, TenantID: tenantID, Role: platform.RoleWarehouse},
		customerID:   customerID,
		productID:    productID,
		warehouseID:  warehouseID,
		orderID:      orderID,
		orderLineID:  orderLineID,
		allocationID: allocationID,
	}
}

func queryStock(t *testing.T, db *platform.DB, tenantID, warehouseID, productID string) (int64, int64) {
	t.Helper()
	var onHand, allocated int64
	if err := db.Pool().QueryRow(context.Background(),
		`SELECT on_hand, allocated FROM stocks WHERE tenant_id = $1 AND warehouse_id = $2 AND product_id = $3`,
		tenantID, warehouseID, productID,
	).Scan(&onHand, &allocated); err != nil {
		t.Fatalf("在庫を取得できない: %v", err)
	}
	return onHand, allocated
}

func queryAllocation(t *testing.T, db *platform.DB, tenantID, id string) (int64, string) {
	t.Helper()
	var quantity int64
	var status string
	if err := db.Pool().QueryRow(context.Background(),
		`SELECT quantity, status FROM stock_allocations WHERE tenant_id = $1 AND id = $2`,
		tenantID, id,
	).Scan(&quantity, &status); err != nil {
		t.Fatalf("引当を取得できない: %v", err)
	}
	return quantity, status
}

func queryOrderStatus(t *testing.T, db *platform.DB, tenantID, orderID string) string {
	t.Helper()
	var status string
	if err := db.Pool().QueryRow(context.Background(),
		`SELECT status FROM sales_orders WHERE tenant_id = $1 AND id = $2`,
		tenantID, orderID,
	).Scan(&status); err != nil {
		t.Fatalf("受注を取得できない: %v", err)
	}
	return status
}

func queryLineQuantities(t *testing.T, db *platform.DB, tenantID, lineID string) (int64, int64) {
	t.Helper()
	var allocated, shipped int64
	if err := db.Pool().QueryRow(context.Background(),
		`SELECT allocated_quantity, shipped_quantity FROM sales_order_lines WHERE tenant_id = $1 AND id = $2`,
		tenantID, lineID,
	).Scan(&allocated, &shipped); err != nil {
		t.Fatalf("受注明細を取得できない: %v", err)
	}
	return allocated, shipped
}

// createClosing は締めを 1 件登録する。status は closed または open。
func createClosing(t *testing.T, db *platform.DB, tenantID, actorID, start, end, status string) {
	t.Helper()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO closings (id, tenant_id, period_start, period_end, status, executed_by, executed_at, created_at)
		 VALUES ($1, $2, $3::text::date, $4::text::date, $5, $6, $7, $7)`,
		uuid.NewString(), tenantID, start, end, status, actorID, now,
	); err != nil {
		t.Fatalf("締めを作成できない: %v", err)
	}
}

// queryAudit は指定の操作・対象の監査ログを新しい順に返す。
func queryAudit(t *testing.T, db *platform.DB, tenantID, action, entityID string) []audit.Entry {
	t.Helper()
	rows, err := db.Pool().Query(context.Background(),
		`SELECT before, after FROM audit_logs
		 WHERE tenant_id = $1 AND action = $2 AND entity_id = $3 ORDER BY created_at ASC`,
		tenantID, action, entityID,
	)
	if err != nil {
		t.Fatalf("監査ログを取得できない: %v", err)
	}
	defer rows.Close()
	var out []audit.Entry
	for rows.Next() {
		var e audit.Entry
		if err := rows.Scan(&e.Before, &e.After); err != nil {
			t.Fatalf("監査ログを読み取れない: %v", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("監査ログを読み取れない: %v", err)
	}
	return out
}

func TestPostgresCreateNumbersAndRecordsAudit(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	b := seedBasic(t, db)
	shippedOn := "2027-01-10"

	// Act
	created, err := svc.Create(ctx, b.actor, CreateInput{
		SalesOrderID: b.orderID,
		ShippedOn:    &shippedOn,
		Lines:        []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 4}},
	})

	// Assert: 採番され、受注・取引先・明細の名前つきで返る。
	if err != nil {
		t.Fatalf("出荷を作成できない: %v", err)
	}
	if created.ShipmentNo != "SH-202701-0001" {
		t.Fatalf("出荷番号が違う: got %q", created.ShipmentNo)
	}
	if created.Status != StatusDraft || created.ShippedOn != "2027-01-10" {
		t.Fatalf("状態と出荷日が違う: %+v", created)
	}
	if created.SalesOrderID != b.orderID || created.OrderNo != "SO-202701-0001" {
		t.Fatalf("受注の情報が違う: %+v", created)
	}
	if created.CustomerID != b.customerID || created.CustomerCode != "C001" || created.CustomerName != "取引先A" {
		t.Fatalf("取引先の情報が違う: %+v", created)
	}
	if created.CreatedBy != b.actorID || created.ShippedBy != nil || created.ShippedAt != nil {
		t.Fatalf("作成者と確定の情報が違う: %+v", created)
	}
	if len(created.Lines) != 1 {
		t.Fatalf("明細が 1 件返るはず: got %d", len(created.Lines))
	}
	line := created.Lines[0]
	if line.SalesOrderLineID != b.orderLineID || line.WarehouseID != b.warehouseID || line.ProductID != b.productID {
		t.Fatalf("明細の ID が違う: %+v", line)
	}
	if line.WarehouseCode != "W001" || line.WarehouseName != "東京倉庫" ||
		line.ProductCode != "P001" || line.ProductName != "商品A" || line.Unit != "個" || line.Quantity != 4 {
		t.Fatalf("明細の名前と数量が違う: %+v", line)
	}

	// Assert: 監査ログ shipment.created に After が残る。
	entries := queryAudit(t, db, b.tenantID, audit.ActionShipmentCreated, created.ID)
	if len(entries) != 1 {
		t.Fatalf("shipment.created が 1 件残るはず: got %d", len(entries))
	}
	var after map[string]any
	if err := json.Unmarshal(entries[0].After, &after); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	if after["shipment_no"] != "SH-202701-0001" || after["sales_order_id"] != b.orderID || after["shipped_on"] != "2027-01-10" {
		t.Fatalf("after の項目が違う: %+v", after)
	}
	lines, ok := after["lines"].([]any)
	if !ok || len(lines) != 1 {
		t.Fatalf("after の lines が違う: %+v", after["lines"])
	}
	first, _ := lines[0].(map[string]any)
	if first["sales_order_line_id"] != b.orderLineID || first["warehouse_id"] != b.warehouseID ||
		first["product_id"] != b.productID || first["quantity"] != float64(4) {
		t.Fatalf("after の明細が違う: %+v", first)
	}

	// Act: 同じ年月の 2 件目と、別の年月の 1 件目。
	second, err := svc.Create(ctx, b.actor, CreateInput{
		SalesOrderID: b.orderID,
		ShippedOn:    &shippedOn,
		Lines:        []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("2 件目の出荷を作成できない: %v", err)
	}
	nextMonth := "2027-02-01"
	third, err := svc.Create(ctx, b.actor, CreateInput{
		SalesOrderID: b.orderID,
		ShippedOn:    &nextMonth,
		Lines:        []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("別の年月の出荷を作成できない: %v", err)
	}

	// Assert: 年月ごとに連番になる。
	if second.ShipmentNo != "SH-202701-0002" {
		t.Fatalf("2 件目の出荷番号が違う: got %q", second.ShipmentNo)
	}
	if third.ShipmentNo != "SH-202702-0001" {
		t.Fatalf("別の年月の出荷番号が違う: got %q", third.ShipmentNo)
	}
}

func TestPostgresCreateRejectsExceedingAllocation(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	b := seedBasic(t, db) // 引当 10

	// Act: 引当を超える数量。
	_, err := svc.Create(ctx, b.actor, CreateInput{
		SalesOrderID: b.orderID,
		Lines:        []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 11}},
	})

	// Assert
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "lines" || ve.Reason != "insufficient" {
		t.Fatalf("引当を超える数量は ValidationError(lines, insufficient) のはず: got %v", err)
	}
	var n int
	if err := db.Pool().QueryRow(context.Background(), `SELECT count(*) FROM shipments`).Scan(&n); err != nil {
		t.Fatalf("出荷を数えられない: %v", err)
	}
	if n != 0 {
		t.Fatalf("検証エラーのときは出荷を登録しないはず: got %d", n)
	}

	// Act: 下書きが 6 件あるところに 5 件を追加しようとする(6+5 > 10)。
	if _, err := svc.Create(ctx, b.actor, CreateInput{
		SalesOrderID: b.orderID,
		Lines:        []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 6}},
	}); err != nil {
		t.Fatalf("1 件目の下書きを作成できない: %v", err)
	}
	_, err = svc.Create(ctx, b.actor, CreateInput{
		SalesOrderID: b.orderID,
		Lines:        []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 5}},
	})
	if !errors.As(err, &ve) || ve.Reason != "insufficient" {
		t.Fatalf("下書きの合計が引当を超えるときは ValidationError(lines, insufficient) のはず: got %v", err)
	}

	// Act: 残りちょうどの 4 件なら追加できる。
	if _, err := svc.Create(ctx, b.actor, CreateInput{
		SalesOrderID: b.orderID,
		Lines:        []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 4}},
	}); err != nil {
		t.Fatalf("残りちょうどの数量なら作成できるはず: %v", err)
	}

	// Arrange: 引当が無い明細と、別の受注の明細。
	noAllocLine := createOrderLine(t, db, b.tenantID, b.orderID, 2, b.productID, 5, 0, 0)
	otherOrder := createOrder(t, db, b.tenantID, "SO-202701-0002", b.customerID, "confirmed", b.actorID)
	otherLine := createOrderLine(t, db, b.tenantID, otherOrder, 1, b.productID, 5, 0, 0)

	// Act: 引当が無い明細。
	_, err = svc.Create(ctx, b.actor, CreateInput{
		SalesOrderID: b.orderID,
		Lines:        []LineInput{{SalesOrderLineID: noAllocLine, WarehouseID: b.warehouseID, Quantity: 1}},
	})
	// Assert
	if !errors.As(err, &ve) || ve.Field != "lines" || ve.Reason != "insufficient" {
		t.Fatalf("引当が無い明細は ValidationError(lines, insufficient) のはず: got %v", err)
	}

	// Act: 別の受注の明細。
	_, err = svc.Create(ctx, b.actor, CreateInput{
		SalesOrderID: b.orderID,
		Lines:        []LineInput{{SalesOrderLineID: otherLine, WarehouseID: b.warehouseID, Quantity: 1}},
	})
	// Assert
	if !errors.As(err, &ve) || ve.Field != "lines" || ve.Reason != "invalid" {
		t.Fatalf("別の受注の明細は ValidationError(lines, invalid) のはず: got %v", err)
	}
}

func TestPostgresCreateRejectsWrongOrderState(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	b := seedBasic(t, db)
	in := CreateInput{
		SalesOrderID: b.orderID,
		Lines:        []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 1}},
	}

	// Act & Assert: draft と cancelled の受注からは作れない。
	for _, status := range []string{"draft", "cancelled", "shipped"} {
		if _, err := db.Pool().Exec(context.Background(),
			`UPDATE sales_orders SET status = $1 WHERE tenant_id = $2 AND id = $3`, status, b.tenantID, b.orderID,
		); err != nil {
			t.Fatalf("受注の状態を変えられない: %v", err)
		}
		_, err := svc.Create(ctx, b.actor, in)
		if !errors.Is(err, ErrInvalidTransition) {
			t.Fatalf("受注が %s のときは ErrInvalidTransition のはず: got %v", status, err)
		}
	}

	// Act: 存在しない受注。
	_, err := svc.Create(ctx, b.actor, CreateInput{
		SalesOrderID: uuid.NewString(),
		Lines:        in.Lines,
	})

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("存在しない受注は ErrNotFound のはず: got %v", err)
	}
}

func TestPostgresUpdateReplacesLinesAndRecordsAudit(t *testing.T) {
	// Arrange: 引当 10 の受注に、下書き A(4 件)を作る。
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	b := seedBasic(t, db)
	a, err := svc.Create(ctx, b.actor, CreateInput{
		SalesOrderID: b.orderID,
		Lines:        []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 4}},
	})
	if err != nil {
		t.Fatalf("下書き A を作成できない: %v", err)
	}
	// 下書き B(5 件)。
	bShip, err := svc.Create(ctx, b.actor, CreateInput{
		SalesOrderID: b.orderID,
		Lines:        []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 5}},
	})
	if err != nil {
		t.Fatalf("下書き B を作成できない: %v", err)
	}

	// Act: B を 6 件にする(4+6=10 でちょうど)。
	updated, err := svc.Update(ctx, b.actor, bShip.ID, UpdateInput{
		Lines: []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 6}},
	})

	// Assert
	if err != nil {
		t.Fatalf("引当の範囲なら更新できるはず: %v", err)
	}
	if len(updated.Lines) != 1 || updated.Lines[0].Quantity != 6 || updated.Lines[0].ID == bShip.Lines[0].ID {
		t.Fatalf("明細が入れ替わるはず: %+v", updated.Lines)
	}

	// Act: B を 7 件にする(4+7 > 10)。
	_, err = svc.Update(ctx, b.actor, bShip.ID, UpdateInput{
		Lines: []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 7}},
	})
	// Assert: 自分の出荷の既存分は除いて計算されるので、B 自身の 6 件は数えないが A の 4 件は数える。
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "lines" || ve.Reason != "insufficient" {
		t.Fatalf("他の下書きと合わせて引当を超えるときは ValidationError(lines, insufficient) のはず: got %v", err)
	}

	// Act: A を 4 件のまま(自分の 4 件は除くので 5+4=9 で収まる)。
	updatedA, err := svc.Update(ctx, b.actor, a.ID, UpdateInput{
		Lines: []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 4}},
	})
	// Assert
	if err != nil {
		t.Fatalf("自分の既存分は上限から除かれるはず: %v", err)
	}
	if len(updatedA.Lines) != 1 || updatedA.Lines[0].Quantity != 4 {
		t.Fatalf("更新後の明細が違う: %+v", updatedA.Lines)
	}

	// Assert: 監査ログ shipment.updated に Before / After が残る。
	entries := queryAudit(t, db, b.tenantID, audit.ActionShipmentUpdated, bShip.ID)
	if len(entries) != 1 {
		t.Fatalf("shipment.updated が 1 件残るはず: got %d", len(entries))
	}
	var before, after map[string]any
	if err := json.Unmarshal(entries[0].Before, &before); err != nil {
		t.Fatalf("before が JSON でない: %v", err)
	}
	if err := json.Unmarshal(entries[0].After, &after); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	beforeLines, _ := before["lines"].([]any)
	afterLines, _ := after["lines"].([]any)
	if len(beforeLines) != 1 || len(afterLines) != 1 {
		t.Fatalf("before / after の明細が違う: before=%+v after=%+v", before, after)
	}
	if beforeLines[0].(map[string]any)["quantity"] != float64(5) || afterLines[0].(map[string]any)["quantity"] != float64(6) {
		t.Fatalf("before / after の数量が違う: before=%+v after=%+v", beforeLines[0], afterLines[0])
	}

	// Act: 確定した出荷は更新できない。
	if _, err := svc.Ship(ctx, b.actor, a.ID); err != nil {
		t.Fatalf("出荷を確定できない: %v", err)
	}
	_, err = svc.Update(ctx, b.actor, a.ID, UpdateInput{
		Lines: []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 1}},
	})
	// Assert
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("確定済みの出荷は ErrInvalidTransition のはず: got %v", err)
	}
}

func TestPostgresShipFullDecrementsStockAndShipsOrder(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	b := seedBasic(t, db) // 在庫 20 / 引当 10、受注明細 10、引当 10
	created, err := svc.Create(ctx, b.actor, CreateInput{
		SalesOrderID: b.orderID,
		Lines:        []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 10}},
	})
	if err != nil {
		t.Fatalf("出荷を作成できない: %v", err)
	}

	// Act
	shipped, err := svc.Ship(ctx, b.actor, created.ID)

	// Assert: 出荷が確定し、確定者と日時が入る。
	if err != nil {
		t.Fatalf("出荷を確定できない: %v", err)
	}
	if shipped.Status != StatusShipped {
		t.Fatalf("状態は shipped のはず: got %q", shipped.Status)
	}
	if shipped.ShippedBy == nil || *shipped.ShippedBy != b.actorID {
		t.Fatalf("確定者が入るはず: got %v", shipped.ShippedBy)
	}
	if shipped.ShippedAt == nil {
		t.Fatal("確定日時が入るはず")
	}

	// Assert: 在庫の実在庫と引当済が同時に減る。
	onHand, allocated := queryStock(t, db, b.tenantID, b.warehouseID, b.productID)
	if onHand != 10 || allocated != 0 {
		t.Fatalf("在庫が 20/10 から 10/0 になるはず: got %d/%d", onHand, allocated)
	}
	// Assert: 引当は shipped になる。
	allocQty, allocStatus := queryAllocation(t, db, b.tenantID, b.allocationID)
	if allocQty != 10 || allocStatus != "shipped" {
		t.Fatalf("引当が shipped になるはず: got %d/%s", allocQty, allocStatus)
	}
	// Assert: 受注明細の出荷済数量が増え、受注は shipped になる。
	allocatedQty, shippedQty := queryLineQuantities(t, db, b.tenantID, b.orderLineID)
	if allocatedQty != 10 || shippedQty != 10 {
		t.Fatalf("受注明細の数量が違う: allocated=%d shipped=%d", allocatedQty, shippedQty)
	}
	if status := queryOrderStatus(t, db, b.tenantID, b.orderID); status != "shipped" {
		t.Fatalf("受注は shipped になるはず: got %q", status)
	}

	// Assert: 監査ログ shipment.shipped に Before / After が残る。
	entries := queryAudit(t, db, b.tenantID, audit.ActionShipmentShipped, created.ID)
	if len(entries) != 1 {
		t.Fatalf("shipment.shipped が 1 件残るはず: got %d", len(entries))
	}
	var before, after map[string]any
	if err := json.Unmarshal(entries[0].Before, &before); err != nil {
		t.Fatalf("before が JSON でない: %v", err)
	}
	if err := json.Unmarshal(entries[0].After, &after); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	if before["status"] != "draft" {
		t.Fatalf("before の状態は draft のはず: %+v", before)
	}
	if after["status"] != "shipped" || after["sales_order_id"] != b.orderID || after["order_status"] != "shipped" {
		t.Fatalf("after が違う: %+v", after)
	}

	// Act: 確定済みの出荷を再度確定する。
	_, err = svc.Ship(ctx, b.actor, created.ID)

	// Assert
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("確定済みの出荷は ErrInvalidTransition のはず: got %v", err)
	}
}

func TestPostgresShipPartialTwiceFromSameOrder(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	b := seedBasic(t, db) // 在庫 20 / 引当 10、受注明細 10、引当 10

	// Act: 1 回目に 4 件を出荷する。
	first, err := svc.Create(ctx, b.actor, CreateInput{
		SalesOrderID: b.orderID,
		Lines:        []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 4}},
	})
	if err != nil {
		t.Fatalf("1 回目の出荷を作成できない: %v", err)
	}
	if _, err := svc.Ship(ctx, b.actor, first.ID); err != nil {
		t.Fatalf("1 回目の出荷を確定できない: %v", err)
	}

	// Assert: 一部出荷の状態になる。
	onHand, allocated := queryStock(t, db, b.tenantID, b.warehouseID, b.productID)
	if onHand != 16 || allocated != 6 {
		t.Fatalf("在庫が 16/6 になるはず: got %d/%d", onHand, allocated)
	}
	allocQty, allocStatus := queryAllocation(t, db, b.tenantID, b.allocationID)
	if allocQty != 6 || allocStatus != "active" {
		t.Fatalf("引当は 6 件で active のまま残るはず: got %d/%s", allocQty, allocStatus)
	}
	_, shippedQty := queryLineQuantities(t, db, b.tenantID, b.orderLineID)
	if shippedQty != 4 {
		t.Fatalf("出荷済数量は 4 になるはず: got %d", shippedQty)
	}
	if status := queryOrderStatus(t, db, b.tenantID, b.orderID); status != "partially_shipped" {
		t.Fatalf("受注は partially_shipped になるはず: got %q", status)
	}

	// Act: 残りの引当 6 件を超える 7 件は作れない。
	_, err = svc.Create(ctx, b.actor, CreateInput{
		SalesOrderID: b.orderID,
		Lines:        []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 7}},
	})
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "lines" || ve.Reason != "insufficient" {
		t.Fatalf("残りの引当を超える数量は ValidationError(lines, insufficient) のはず: got %v", err)
	}

	// Act: 2 回目に残りの 6 件を出荷する。
	second, err := svc.Create(ctx, b.actor, CreateInput{
		SalesOrderID: b.orderID,
		Lines:        []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 6}},
	})
	if err != nil {
		t.Fatalf("2 回目の出荷を作成できない: %v", err)
	}
	if _, err := svc.Ship(ctx, b.actor, second.ID); err != nil {
		t.Fatalf("2 回目の出荷を確定できない: %v", err)
	}

	// Assert: 全数出荷で受注が shipped になる。
	onHand, allocated = queryStock(t, db, b.tenantID, b.warehouseID, b.productID)
	if onHand != 10 || allocated != 0 {
		t.Fatalf("在庫が 10/0 になるはず: got %d/%d", onHand, allocated)
	}
	allocQty, allocStatus = queryAllocation(t, db, b.tenantID, b.allocationID)
	if allocQty != 6 || allocStatus != "shipped" {
		t.Fatalf("引当が shipped になるはず: got %d/%s", allocQty, allocStatus)
	}
	_, shippedQty = queryLineQuantities(t, db, b.tenantID, b.orderLineID)
	if shippedQty != 10 {
		t.Fatalf("出荷済数量は 10 になるはず: got %d", shippedQty)
	}
	if status := queryOrderStatus(t, db, b.tenantID, b.orderID); status != "shipped" {
		t.Fatalf("受注は shipped になるはず: got %q", status)
	}
}

func TestPostgresShipInsufficientAllocationRollsBack(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	b := seedBasic(t, db)
	created, err := svc.Create(ctx, b.actor, CreateInput{
		SalesOrderID: b.orderID,
		Lines:        []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 6}},
	})
	if err != nil {
		t.Fatalf("出荷を作成できない: %v", err)
	}

	// Act: 出荷確定の前に在庫の引当済を減らす(実在庫は足りるが引当が足りない)。
	if _, err := db.Pool().Exec(context.Background(),
		`UPDATE stocks SET allocated = 5 WHERE tenant_id = $1 AND warehouse_id = $2 AND product_id = $3`,
		b.tenantID, b.warehouseID, b.productID,
	); err != nil {
		t.Fatalf("在庫を変えられない: %v", err)
	}
	_, err = svc.Ship(ctx, b.actor, created.ID)

	// Assert: 引当不足のエラーになり、何も変わらない。
	if !errors.Is(err, platform.ErrInsufficientAllocation) {
		t.Fatalf("引当が足りないときは platform.ErrInsufficientAllocation のはず: got %v", err)
	}
	got, err := svc.Get(ctx, b.actor, created.ID)
	if err != nil {
		t.Fatalf("出荷を取得できない: %v", err)
	}
	if got.Status != StatusDraft || got.ShippedBy != nil {
		t.Fatalf("ロールバックされて下書きのままのはず: %+v", got)
	}
	onHand, allocated := queryStock(t, db, b.tenantID, b.warehouseID, b.productID)
	if onHand != 20 || allocated != 5 {
		t.Fatalf("在庫は変わらないはず: got %d/%d", onHand, allocated)
	}
	if status := queryOrderStatus(t, db, b.tenantID, b.orderID); status != "confirmed" {
		t.Fatalf("受注は confirmed のままのはず: got %q", status)
	}
	if entries := queryAudit(t, db, b.tenantID, audit.ActionShipmentShipped, created.ID); len(entries) != 0 {
		t.Fatalf("失敗した確定の監査ログは残らないはず: got %d", len(entries))
	}

	// Arrange: 在庫の引当済を戻し、引当の数量を出荷数量より少なくする。
	if _, err := db.Pool().Exec(context.Background(),
		`UPDATE stocks SET allocated = 10 WHERE tenant_id = $1 AND warehouse_id = $2 AND product_id = $3`,
		b.tenantID, b.warehouseID, b.productID,
	); err != nil {
		t.Fatalf("在庫を戻せない: %v", err)
	}
	if _, err := db.Pool().Exec(context.Background(),
		`UPDATE stock_allocations SET quantity = 5 WHERE tenant_id = $1 AND id = $2`,
		b.tenantID, b.allocationID,
	); err != nil {
		t.Fatalf("引当を変えられない: %v", err)
	}

	// Act
	_, err = svc.Ship(ctx, b.actor, created.ID)

	// Assert: 引当が足りないエラーになり、在庫は戻る。
	if !errors.Is(err, platform.ErrInsufficientAllocation) {
		t.Fatalf("引当が足りないときは platform.ErrInsufficientAllocation のはず: got %v", err)
	}
	onHand, allocated = queryStock(t, db, b.tenantID, b.warehouseID, b.productID)
	if onHand != 20 || allocated != 10 {
		t.Fatalf("在庫はロールバックされるはず: got %d/%d", onHand, allocated)
	}
}

func TestPostgresListFiltersOrdersAndPaginates(t *testing.T) {
	// Arrange: 3 件の出荷を作り、作成日時を決めておく。
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	b := seedBasic(t, db)
	ids := make([]string, 0, 3)
	for i := 0; i < 3; i++ {
		sh, err := svc.Create(ctx, b.actor, CreateInput{
			SalesOrderID: b.orderID,
			Lines:        []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 1}},
		})
		if err != nil {
			t.Fatalf("出荷を作成できない: %v", err)
		}
		ids = append(ids, sh.ID)
	}
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, id := range ids {
		if _, err := db.Pool().Exec(context.Background(),
			`UPDATE shipments SET created_at = $1 WHERE tenant_id = $2 AND id = $3`,
			base.Add(time.Duration(i)*time.Minute), b.tenantID, id,
		); err != nil {
			t.Fatalf("作成日時を変えられない: %v", err)
		}
	}

	// Act: 1 ページ目(limit 2)。
	first, cursor, err := svc.List(ctx, b.actor, ListFilter{Limit: 2})

	// Assert: 新しい順に返り、要素の明細は空。
	if err != nil {
		t.Fatalf("1 ページ目を取得できない: %v", err)
	}
	if len(first) != 2 || first[0].ID != ids[2] || first[1].ID != ids[1] {
		t.Fatalf("1 ページ目が新しい順でない: %+v", first)
	}
	if len(first[0].Lines) != 0 {
		t.Fatalf("一覧の要素の明細は空のはず: %+v", first[0].Lines)
	}
	if cursor != ids[1] {
		t.Fatalf("nextCursor はページの最後の ID のはず: got %q", cursor)
	}

	// Act: 2 ページ目。
	second, cursor, err := svc.List(ctx, b.actor, ListFilter{Limit: 2, Cursor: cursor})

	// Assert
	if err != nil {
		t.Fatalf("2 ページ目を取得できない: %v", err)
	}
	if len(second) != 1 || second[0].ID != ids[0] {
		t.Fatalf("2 ページ目が違う: %+v", second)
	}
	if cursor != "" {
		t.Fatalf("最後のページは nextCursor が空のはず: got %q", cursor)
	}

	// Act: 確定した 1 件だけに絞る。
	if _, err := svc.Ship(ctx, b.actor, ids[2]); err != nil {
		t.Fatalf("出荷を確定できない: %v", err)
	}
	shipped, _, err := svc.List(ctx, b.actor, ListFilter{Status: StatusShipped})
	draft, _, err2 := svc.List(ctx, b.actor, ListFilter{Status: StatusDraft})

	// Assert
	if err != nil || err2 != nil {
		t.Fatalf("状態で絞った一覧を取得できない: %v / %v", err, err2)
	}
	if len(shipped) != 1 || shipped[0].ID != ids[2] {
		t.Fatalf("shipped で絞った結果が違う: %+v", shipped)
	}
	if len(draft) != 2 {
		t.Fatalf("draft は 2 件のはず: got %d", len(draft))
	}

	// Act: 存在しないカーソル。
	_, _, err = svc.List(ctx, b.actor, ListFilter{Cursor: uuid.NewString()})

	// Assert
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("存在しないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}

func TestPostgresOtherTenantIsNotFound(t *testing.T) {
	// Arrange: テナント A と B をそれぞれ用意する。
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	a := seedBasic(t, db)
	tenantB := createTenant(t, db, "別テナント")
	actorBID := createUser(t, db, tenantB, platform.RoleAdmin)
	actorB := platform.Actor{UserID: actorBID, TenantID: tenantB, Role: platform.RoleAdmin}
	customerB := createCustomer(t, db, tenantB, "C001", "B の取引先")
	productB := createProduct(t, db, tenantB, "P001", "B の商品", "個")
	warehouseB := createWarehouse(t, db, tenantB, "W001", "B の倉庫")
	createStock(t, db, tenantB, warehouseB, productB, 20, 10)
	orderB := createOrder(t, db, tenantB, "SO-202701-0001", customerB, "confirmed", actorBID)
	lineB := createOrderLine(t, db, tenantB, orderB, 1, productB, 10, 10, 0)
	createAllocation(t, db, tenantB, lineB, warehouseB, productB, 10, "active")

	shipmentB, err := svc.Create(ctx, actorB, CreateInput{
		SalesOrderID: orderB,
		Lines:        []LineInput{{SalesOrderLineID: lineB, WarehouseID: warehouseB, Quantity: 2}},
	})
	if err != nil {
		t.Fatalf("テナント B の出荷を作成できない: %v", err)
	}

	// Act & Assert: テナント A からは B の出荷を取得・更新・確定できない。
	if _, err := svc.Get(ctx, a.actor, shipmentB.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの出荷の取得は ErrNotFound のはず: got %v", err)
	}
	if _, err := svc.Update(ctx, a.actor, shipmentB.ID, UpdateInput{
		Lines: []LineInput{{SalesOrderLineID: a.orderLineID, WarehouseID: a.warehouseID, Quantity: 1}},
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの出荷の更新は ErrNotFound のはず: got %v", err)
	}
	if _, err := svc.Ship(ctx, a.actor, shipmentB.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの出荷の確定は ErrNotFound のはず: got %v", err)
	}
	// Act & Assert: テナント A からは B の受注で出荷を作れない。
	if _, err := svc.Create(ctx, a.actor, CreateInput{
		SalesOrderID: orderB,
		Lines:        []LineInput{{SalesOrderLineID: lineB, WarehouseID: warehouseB, Quantity: 1}},
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの受注の出荷作成は ErrNotFound のはず: got %v", err)
	}

	// Act & Assert: 一覧には自分のテナントの出荷だけが返る。
	itemsA, _, err := svc.List(ctx, a.actor, ListFilter{})
	if err != nil {
		t.Fatalf("テナント A の一覧を取得できない: %v", err)
	}
	itemsB, _, err := svc.List(ctx, actorB, ListFilter{})
	if err != nil {
		t.Fatalf("テナント B の一覧を取得できない: %v", err)
	}
	if len(itemsA) != 0 {
		t.Fatalf("テナント A には出荷が無いはず: got %d", len(itemsA))
	}
	if len(itemsB) != 1 || itemsB[0].ID != shipmentB.ID {
		t.Fatalf("テナント B には自分の出荷だけが返るはず: %+v", itemsB)
	}
}

func TestPostgresListFiltersByShippedOn(t *testing.T) {
	// Arrange: 出荷日が違う 3 件を作る。
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	b := seedBasic(t, db)
	dates := []string{"2027-01-05", "2027-01-10", "2027-01-15"}
	ids := make([]string, 0, len(dates))
	for _, d := range dates {
		shippedOn := d
		sh, err := svc.Create(ctx, b.actor, CreateInput{
			SalesOrderID: b.orderID,
			ShippedOn:    &shippedOn,
			Lines:        []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 1}},
		})
		if err != nil {
			t.Fatalf("出荷を作成できない: %v", err)
		}
		ids = append(ids, sh.ID)
	}

	// Act & Assert: 開始日だけ・終了日だけ・両方(両端を含む)で絞れる。
	cases := []struct {
		name   string
		filter ListFilter
		want   []string
	}{
		{"開始日だけ", ListFilter{ShippedOnFrom: "2027-01-10"}, []string{ids[2], ids[1]}},
		{"終了日だけ", ListFilter{ShippedOnTo: "2027-01-10"}, []string{ids[1], ids[0]}},
		{"両方(両端を含む)", ListFilter{ShippedOnFrom: "2027-01-10", ShippedOnTo: "2027-01-10"}, []string{ids[1]}},
		{"範囲外", ListFilter{ShippedOnFrom: "2027-02-01"}, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			items, _, err := svc.List(ctx, b.actor, tc.filter)

			// Assert
			if err != nil {
				t.Fatalf("出荷一覧を取得できない: %v", err)
			}
			if len(items) != len(tc.want) {
				t.Fatalf("件数が違う: got %d want %d (%+v)", len(items), len(tc.want), items)
			}
			for i, wantID := range tc.want {
				if items[i].ID != wantID {
					t.Fatalf("%d 件目の ID が違う: got %q want %q", i, items[i].ID, wantID)
				}
			}
		})
	}
}

func TestPostgresRejectsShipmentInClosedPeriod(t *testing.T) {
	// Arrange: 2027-01-01〜2027-01-31 を締め済みにする。
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	b := seedBasic(t, db)
	createClosing(t, db, b.tenantID, b.actorID, "2027-01-01", "2027-01-31", "closed")
	lines := []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 1}}

	// Act & Assert: 締め済みの期間の初日・末日・中日は作成できない。
	for _, d := range []string{"2027-01-01", "2027-01-15", "2027-01-31"} {
		shippedOn := d
		_, err := svc.Create(ctx, b.actor, CreateInput{SalesOrderID: b.orderID, ShippedOn: &shippedOn, Lines: lines})
		if !errors.Is(err, platform.ErrInvalidTransition) {
			t.Fatalf("%s の出荷作成は platform.ErrInvalidTransition のはず: got %v", d, err)
		}
	}
	var n int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM shipments WHERE tenant_id = $1`, b.tenantID).Scan(&n); err != nil {
		t.Fatalf("出荷を数えられない: %v", err)
	}
	if n != 0 {
		t.Fatalf("締め済みの期間には出荷を登録しないはず: got %d", n)
	}

	// Act: 締め済みの期間の翌日なら作成できる。
	nextMonth := "2027-02-01"
	draft, err := svc.Create(ctx, b.actor, CreateInput{SalesOrderID: b.orderID, ShippedOn: &nextMonth, Lines: lines})

	// Assert
	if err != nil {
		t.Fatalf("締め済みの期間の外なら作成できるはず: %v", err)
	}

	// Act: open の締めしかない期間は作成できる。
	createClosing(t, db, b.tenantID, b.actorID, "2027-03-01", "2027-03-31", "open")
	march := "2027-03-05"
	if _, err := svc.Create(ctx, b.actor, CreateInput{SalesOrderID: b.orderID, ShippedOn: &march, Lines: lines}); err != nil {
		t.Fatalf("open の締めの期間は作成できるはず: %v", err)
	}

	// Arrange: 下書きの出荷日が締め済みの期間に入るようにする(2027-01-15)。
	if _, err := db.Pool().Exec(ctx,
		`UPDATE shipments SET shipped_on = '2027-01-15'::date WHERE tenant_id = $1 AND id = $2`, b.tenantID, draft.ID,
	); err != nil {
		t.Fatalf("出荷日を変えられない: %v", err)
	}

	// Act & Assert: 更新も確定も、現在の出荷日が締め済みなら拒否する。
	_, err = svc.Update(ctx, b.actor, draft.ID, UpdateInput{Lines: lines})
	if !errors.Is(err, platform.ErrInvalidTransition) {
		t.Fatalf("締め済みの期間の出荷の更新は platform.ErrInvalidTransition のはず: got %v", err)
	}
	_, err = svc.Ship(ctx, b.actor, draft.ID)
	if !errors.Is(err, platform.ErrInvalidTransition) {
		t.Fatalf("締め済みの期間の出荷の確定は platform.ErrInvalidTransition のはず: got %v", err)
	}
	got, err := svc.Get(ctx, b.actor, draft.ID)
	if err != nil {
		t.Fatalf("出荷を取得できない: %v", err)
	}
	if got.Status != StatusDraft {
		t.Fatalf("確定は拒否され下書きのままのはず: got %q", got.Status)
	}
	onHand, allocated := queryStock(t, db, b.tenantID, b.warehouseID, b.productID)
	if onHand != 20 || allocated != 10 {
		t.Fatalf("在庫は変わらないはず: got %d/%d", onHand, allocated)
	}

	// Arrange: 別テナントの締め済み期間は、テナント A の出荷を止めない。
	tenantB := createTenant(t, db, "別テナント")
	actorBID := createUser(t, db, tenantB, platform.RoleAdmin)
	createClosing(t, db, tenantB, actorBID, "2027-04-01", "2027-04-30", "closed")
	april := "2027-04-10"

	// Act
	_, err = svc.Create(ctx, b.actor, CreateInput{SalesOrderID: b.orderID, ShippedOn: &april, Lines: lines})

	// Assert
	if err != nil {
		t.Fatalf("別テナントの締めは影響しないはず: %v", err)
	}
}

func TestPostgresInvalidUUIDHandling(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	b := seedBasic(t, db)

	// Act & Assert: パスの ID が UUID でないときは見つからない扱い。
	if _, err := svc.Get(ctx, b.actor, "abc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない出荷 ID の取得は ErrNotFound のはず: got %v", err)
	}
	if _, err := svc.Update(ctx, b.actor, "abc", UpdateInput{
		Lines: []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 1}},
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない出荷 ID の更新は ErrNotFound のはず: got %v", err)
	}
	if _, err := svc.Ship(ctx, b.actor, "abc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない出荷 ID の確定は ErrNotFound のはず: got %v", err)
	}

	// Act & Assert: ボディの ID が UUID でないときは検証エラー。
	bodyCases := []struct {
		name  string
		in    CreateInput
		field string
	}{
		{
			"受注 ID",
			CreateInput{SalesOrderID: "abc", Lines: []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 1}}},
			"sales_order_id",
		},
		{
			"受注明細 ID",
			CreateInput{SalesOrderID: b.orderID, Lines: []LineInput{{SalesOrderLineID: "abc", WarehouseID: b.warehouseID, Quantity: 1}}},
			"lines[0].sales_order_line_id",
		},
		{
			"倉庫 ID",
			CreateInput{SalesOrderID: b.orderID, Lines: []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: "abc", Quantity: 1}}},
			"lines[0].warehouse_id",
		},
	}
	for _, tc := range bodyCases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			_, err := svc.Create(ctx, b.actor, tc.in)

			// Assert
			var ve *platform.ValidationError
			if !errors.As(err, &ve) || ve.Field != tc.field || ve.Reason != "invalid" {
				t.Fatalf("ValidationError(%s, invalid) のはず: got %v", tc.field, err)
			}
		})
	}

	// Act & Assert: 更新の明細の ID が UUID でないときも検証エラー。
	sh, err := svc.Create(ctx, b.actor, CreateInput{
		SalesOrderID: b.orderID,
		Lines:        []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: b.warehouseID, Quantity: 1}},
	})
	if err != nil {
		t.Fatalf("出荷を作成できない: %v", err)
	}
	_, err = svc.Update(ctx, b.actor, sh.ID, UpdateInput{
		Lines: []LineInput{{SalesOrderLineID: b.orderLineID, WarehouseID: "abc", Quantity: 1}},
	})
	var ve *platform.ValidationError
	if !errors.As(err, &ve) || ve.Field != "lines[0].warehouse_id" || ve.Reason != "invalid" {
		t.Fatalf("更新の UUID でない倉庫 ID は ValidationError(lines[0].warehouse_id, invalid) のはず: got %v", err)
	}

	// Act & Assert: カーソルが UUID でないときは ErrInvalidCursor。
	if _, _, err := svc.List(ctx, b.actor, ListFilter{Cursor: "abc"}); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("UUID でないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}
