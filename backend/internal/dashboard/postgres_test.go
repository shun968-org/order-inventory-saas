package dashboard

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"example.com/order-inventory-saas/internal/platform"
)

// testDBLockKey は、パッケージをまたいで並行に動く統合テストを直列にするアドバイザリロックのキー。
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
// テーブルを空にしてから PostgresStore を返す。無ければ統合テストを飛ばす。
func setupPGTest(t *testing.T) (*platform.DB, *PostgresStore) {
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
		customer_prices, customers, products, warehouses, document_numbers,
		invoice_lines, invoices, closings, users, tenants CASCADE`); err != nil {
		t.Fatalf("テーブルを空にできない: %v", err)
	}
	return db, NewPostgresStore(db)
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

func createCustomer(t *testing.T, db *platform.DB, tenantID, code string, creditLimit int64) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO customers (id, tenant_id, code, name, billing_address, closing_day, payment_terms_days,
		                        credit_limit, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, '', 31, 30, $5, 'active', $6, $6)`,
		id, tenantID, code, "取引先"+code, creditLimit, now,
	); err != nil {
		t.Fatalf("取引先を作成できない: %v", err)
	}
	return id
}

func createProduct(t *testing.T, db *platform.DB, tenantID, code string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO products (id, tenant_id, code, name, unit, list_price, tax_rate, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, '個', 1000, 10, 'active', $5, $5)`,
		id, tenantID, code, "商品"+code, now,
	); err != nil {
		t.Fatalf("商品を作成できない: %v", err)
	}
	return id
}

func createWarehouse(t *testing.T, db *platform.DB, tenantID, code string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO warehouses (id, tenant_id, code, name, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, 'active', $5, $5)`,
		id, tenantID, code, "倉庫"+code, now,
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

func createOrderLine(t *testing.T, db *platform.DB, tenantID, orderID string, lineNo int, productID string, quantity, allocated int64) {
	t.Helper()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO sales_order_lines (id, tenant_id, sales_order_id, line_no, product_id, quantity,
		                                unit_price, tax_rate, amount, allocated_quantity, shipped_quantity,
		                                created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, 1000, 10, $7, $8, 0, $9, $9)`,
		uuid.NewString(), tenantID, orderID, lineNo, productID, quantity, quantity*1000, allocated, now,
	); err != nil {
		t.Fatalf("受注明細を作成できない: %v", err)
	}
}

func createShipment(t *testing.T, db *platform.DB, tenantID, orderID, createdBy, shippedOn, status string) {
	t.Helper()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO shipments (id, tenant_id, shipment_no, sales_order_id, shipped_on, status, created_by, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5::text::date, $6, $7, $8, $8)`,
		uuid.NewString(), tenantID, "SH-"+uuid.NewString(), orderID, shippedOn, status, createdBy, now,
	); err != nil {
		t.Fatalf("出荷を作成できない: %v", err)
	}
}

func createClosing(t *testing.T, db *platform.DB, tenantID, actorID string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO closings (id, tenant_id, period_start, period_end, status, executed_by, executed_at, created_at)
		 VALUES ($1, $2, '2027-01-01', '2027-01-31', 'closed', $3, $4, $4)`,
		id, tenantID, actorID, now,
	); err != nil {
		t.Fatalf("締めを作成できない: %v", err)
	}
	return id
}

func createInvoice(t *testing.T, db *platform.DB, tenantID, customerID, closingID, status string, total int64) {
	t.Helper()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO invoices (id, tenant_id, invoice_no, customer_id, closing_id, period_start, period_end,
		                       subtotal, tax, total, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, '2027-01-01', '2027-01-31', $6, 0, $6, $7, $8, $8)`,
		uuid.NewString(), tenantID, "INV-"+uuid.NewString(), customerID, closingID, total, status, now,
	); err != nil {
		t.Fatalf("請求を作成できない: %v", err)
	}
}

func TestPostgresSummaryCountsWithBoundariesAndTenantIsolation(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store := setupPGTest(t)
	tenantA := createTenant(t, db, "テナント A")
	actorA := createUser(t, db, tenantA, platform.RoleAdmin)
	productA1 := createProduct(t, db, tenantA, "P001")
	productA2 := createProduct(t, db, tenantA, "P002")
	productA3 := createProduct(t, db, tenantA, "P003")
	warehouseA1 := createWarehouse(t, db, tenantA, "W001")
	warehouseA2 := createWarehouse(t, db, tenantA, "W002")
	customerA1 := createCustomer(t, db, tenantA, "C001", 100000)
	customerA2 := createCustomer(t, db, tenantA, "C002", 50000)
	customerA3 := createCustomer(t, db, tenantA, "C003", 1000)
	customerA4 := createCustomer(t, db, tenantA, "C004", 0)
	createCustomer(t, db, tenantA, "C005", 100000) // 請求なし
	closingA := createClosing(t, db, tenantA, actorA)

	// 在庫: P001 は 2 倉庫とも利用可能 0(重複を除いて 1)、P002 は 1、P003 は 0。
	createStock(t, db, tenantA, warehouseA1, productA1, 5, 5)
	createStock(t, db, tenantA, warehouseA2, productA1, 10, 10)
	createStock(t, db, tenantA, warehouseA1, productA2, 10, 9)
	createStock(t, db, tenantA, warehouseA1, productA3, 0, 0)

	// 出荷: 今日(2027-01-10)に draft と shipped の 2 件、前日と翌日に各 1 件。
	orderForShipment := createOrder(t, db, tenantA, "SO-SHIP", customerA1, "shipped", actorA)
	createShipment(t, db, tenantA, orderForShipment, actorA, "2027-01-10", "draft")
	createShipment(t, db, tenantA, orderForShipment, actorA, "2027-01-10", "shipped")
	createShipment(t, db, tenantA, orderForShipment, actorA, "2027-01-09", "shipped")
	createShipment(t, db, tenantA, orderForShipment, actorA, "2027-01-11", "draft")

	// 受注: confirmed で未引当の明細があるものだけ数える。
	o1 := createOrder(t, db, tenantA, "SO-0001", customerA1, "confirmed", actorA)
	createOrderLine(t, db, tenantA, o1, 1, productA1, 10, 7)
	o2 := createOrder(t, db, tenantA, "SO-0002", customerA1, "confirmed", actorA) // 全数引当済み
	createOrderLine(t, db, tenantA, o2, 1, productA1, 5, 5)
	createOrderLine(t, db, tenantA, o2, 2, productA2, 3, 3)
	o3 := createOrder(t, db, tenantA, "SO-0003", customerA1, "partially_shipped", actorA) // confirmed ではない
	createOrderLine(t, db, tenantA, o3, 1, productA1, 10, 7)
	o4 := createOrder(t, db, tenantA, "SO-0004", customerA1, "draft", actorA)
	createOrderLine(t, db, tenantA, o4, 1, productA1, 10, 0)

	// 請求: issued の合計が限度額を超える取引先だけ数える。
	createInvoice(t, db, tenantA, customerA1, closingA, "issued", 60000)
	createInvoice(t, db, tenantA, customerA1, closingA, "issued", 50000) // 合計 110000 > 100000
	createInvoice(t, db, tenantA, customerA2, closingA, "issued", 50000) // ちょうど限度額
	createInvoice(t, db, tenantA, customerA3, closingA, "paid", 5000)    // 入金済みは含めない
	createInvoice(t, db, tenantA, customerA4, closingA, "issued", 1)     // 1 > 0

	// テナント B: どの集計もテナント A と違う値になるようにする。
	tenantB := createTenant(t, db, "テナント B")
	actorB := createUser(t, db, tenantB, platform.RoleAdmin)
	productB := createProduct(t, db, tenantB, "P001")
	warehouseB := createWarehouse(t, db, tenantB, "W001")
	customerB := createCustomer(t, db, tenantB, "C001", 100)
	closingB := createClosing(t, db, tenantB, actorB)
	createStock(t, db, tenantB, warehouseB, productB, 0, 0)
	orderB := createOrder(t, db, tenantB, "SO-0001", customerB, "confirmed", actorB)
	createOrderLine(t, db, tenantB, orderB, 1, productB, 5, 2)
	createShipment(t, db, tenantB, orderB, actorB, "2027-01-10", "shipped")
	createShipment(t, db, tenantB, orderB, actorB, "2027-01-10", "draft")
	createShipment(t, db, tenantB, orderB, actorB, "2027-01-10", "shipped")
	createInvoice(t, db, tenantB, customerB, closingB, "issued", 101)

	// Act
	gotA, err := store.Summary(ctx, tenantA, "2027-01-10")
	// Assert
	if err != nil {
		t.Fatalf("テナント A の集計を取得できない: %v", err)
	}
	wantA := Summary{TodaysShipments: 2, UnallocatedOrders: 1, CreditExceededCustomers: 2, LowStockProducts: 2}
	if gotA != wantA {
		t.Fatalf("テナント A の集計が違う: got %+v want %+v", gotA, wantA)
	}

	// Act
	gotB, err := store.Summary(ctx, tenantB, "2027-01-10")
	// Assert
	if err != nil {
		t.Fatalf("テナント B の集計を取得できない: %v", err)
	}
	wantB := Summary{TodaysShipments: 3, UnallocatedOrders: 1, CreditExceededCustomers: 1, LowStockProducts: 1}
	if gotB != wantB {
		t.Fatalf("テナント B の集計が違う: got %+v want %+v", gotB, wantB)
	}

	// Act: 今日が別の日なら、その日の出荷だけを数える。
	otherDay, err := store.Summary(ctx, tenantA, "2027-01-09")
	// Assert
	if err != nil {
		t.Fatalf("別の日の集計を取得できない: %v", err)
	}
	if otherDay.TodaysShipments != 1 {
		t.Fatalf("別の日の今日の出荷は 1 件のはず: got %d", otherDay.TodaysShipments)
	}
}
