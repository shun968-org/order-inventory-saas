package notify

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

func createUser(t *testing.T, db *platform.DB, tenantID, email, role, status string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO users (id, tenant_id, email, display_name, role, status, created_at, updated_at)
		 VALUES ($1, $2, $3, '利用者', $4, $5, $6, $6)`,
		id, tenantID, email, role, status, now,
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

// createOrder は受注を 1 件登録する。requestedShipOn が空なら NULL にする。
func createOrder(t *testing.T, db *platform.DB, tenantID, orderNo, customerID, status, requestedShipOn, createdBy string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	var requested any
	if requestedShipOn != "" {
		requested = requestedShipOn
	}
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO sales_orders (id, tenant_id, order_no, customer_id, ordered_on, requested_ship_on, status,
		                           subtotal, tax, total, created_by, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, '2027-01-01', $5::text::date, $6, 0, 0, 0, $7, $8, $8)`,
		id, tenantID, orderNo, customerID, requested, status, createdBy, now,
	); err != nil {
		t.Fatalf("受注を作成できない: %v", err)
	}
	return id
}

func createOrderLine(t *testing.T, db *platform.DB, tenantID, orderID string, lineNo int, productID string, quantity, shipped int64) {
	t.Helper()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO sales_order_lines (id, tenant_id, sales_order_id, line_no, product_id, quantity,
		                                unit_price, tax_rate, amount, allocated_quantity, shipped_quantity,
		                                created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, 1000, 10, $7, $6, $8, $9, $9)`,
		uuid.NewString(), tenantID, orderID, lineNo, productID, quantity, quantity*1000, shipped, now,
	); err != nil {
		t.Fatalf("受注明細を作成できない: %v", err)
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

func TestPostgresListDelayedShipments(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store := setupPGTest(t)
	tenantA := createTenant(t, db, "テナント A")
	actorA := createUser(t, db, tenantA, "admin-a@example.com", "admin", "active")
	customerA := createCustomer(t, db, tenantA, "C001", 1000000)
	productA := createProduct(t, db, tenantA, "P001")

	// 出荷希望日が昨日で、一部だけ出荷済み → 対象(残り 7)。
	o1 := createOrder(t, db, tenantA, "SO-0001", customerA, "confirmed", "2027-01-09", actorA)
	createOrderLine(t, db, tenantA, o1, 1, productA, 10, 3)
	// partially_shipped で、出荷希望日が過去。全数出荷済みの明細は残りに含めない → 対象(残り 6)。
	o2 := createOrder(t, db, tenantA, "SO-0002", customerA, "partially_shipped", "2027-01-05", actorA)
	createOrderLine(t, db, tenantA, o2, 1, productA, 10, 4)
	createOrderLine(t, db, tenantA, o2, 2, productA, 5, 5)
	// 出荷希望日が今日(2027-01-10)→ 対象外。
	o3 := createOrder(t, db, tenantA, "SO-0003", customerA, "confirmed", "2027-01-10", actorA)
	createOrderLine(t, db, tenantA, o3, 1, productA, 5, 0)
	// 出荷希望日が未来 → 対象外。
	o4 := createOrder(t, db, tenantA, "SO-0004", customerA, "confirmed", "2027-01-11", actorA)
	createOrderLine(t, db, tenantA, o4, 1, productA, 5, 0)
	// 出荷希望日が NULL → 対象外。
	o5 := createOrder(t, db, tenantA, "SO-0005", customerA, "confirmed", "", actorA)
	createOrderLine(t, db, tenantA, o5, 1, productA, 5, 0)
	// 全数出荷済み → 対象外。
	o6 := createOrder(t, db, tenantA, "SO-0006", customerA, "confirmed", "2027-01-01", actorA)
	createOrderLine(t, db, tenantA, o6, 1, productA, 5, 5)
	// draft / shipped / cancelled → 対象外。
	o7 := createOrder(t, db, tenantA, "SO-0007", customerA, "draft", "2027-01-01", actorA)
	createOrderLine(t, db, tenantA, o7, 1, productA, 5, 0)
	o8 := createOrder(t, db, tenantA, "SO-0008", customerA, "shipped", "2027-01-01", actorA)
	createOrderLine(t, db, tenantA, o8, 1, productA, 5, 5)
	o9 := createOrder(t, db, tenantA, "SO-0009", customerA, "cancelled", "2027-01-01", actorA)
	createOrderLine(t, db, tenantA, o9, 1, productA, 5, 0)

	// テナント B の対象は混ざらない。
	tenantB := createTenant(t, db, "テナント B")
	actorB := createUser(t, db, tenantB, "admin-b@example.com", "admin", "active")
	customerB := createCustomer(t, db, tenantB, "C001", 1000000)
	productB := createProduct(t, db, tenantB, "P001")
	oB := createOrder(t, db, tenantB, "SO-0001", customerB, "confirmed", "2027-01-01", actorB)
	createOrderLine(t, db, tenantB, oB, 1, productB, 9, 0)

	// Act
	got, err := store.ListDelayedShipments(ctx, tenantA, "2027-01-10")

	// Assert: 出荷希望日の古い順に返る。
	if err != nil {
		t.Fatalf("出荷遅延を取得できない: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("2 件のはず: got %+v", got)
	}
	if got[0].OrderID != o2 || got[0].OrderNo != "SO-0002" || got[0].CustomerName != "取引先C001" ||
		got[0].RequestedShipOn != "2027-01-05" || got[0].Remaining != 6 {
		t.Fatalf("1 件目が違う: %+v", got[0])
	}
	if got[1].OrderID != o1 || got[1].OrderNo != "SO-0001" || got[1].RequestedShipOn != "2027-01-09" || got[1].Remaining != 7 {
		t.Fatalf("2 件目が違う: %+v", got[1])
	}
}

func TestPostgresListCreditExceededCustomers(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store := setupPGTest(t)
	tenantA := createTenant(t, db, "テナント A")
	actorA := createUser(t, db, tenantA, "admin-a@example.com", "admin", "active")
	closingA := createClosing(t, db, tenantA, actorA)

	// 合計 110000 > 100000 → 対象。
	c1 := createCustomer(t, db, tenantA, "C001", 100000)
	createInvoice(t, db, tenantA, c1, closingA, "issued", 60000)
	createInvoice(t, db, tenantA, c1, closingA, "issued", 50000)
	// ちょうど 50000 == 50000 → 対象外。
	c2 := createCustomer(t, db, tenantA, "C002", 50000)
	createInvoice(t, db, tenantA, c2, closingA, "issued", 50000)
	// 入金済み(paid)は未回収残高に含めない → 対象外。
	c3 := createCustomer(t, db, tenantA, "C003", 1000)
	createInvoice(t, db, tenantA, c3, closingA, "paid", 5000)
	// 1 > 0 → 対象。
	c4 := createCustomer(t, db, tenantA, "C004", 0)
	createInvoice(t, db, tenantA, c4, closingA, "issued", 1)
	// 請求なし → 対象外。
	createCustomer(t, db, tenantA, "C005", 100000)

	// テナント B の対象は混ざらない。
	tenantB := createTenant(t, db, "テナント B")
	actorB := createUser(t, db, tenantB, "admin-b@example.com", "admin", "active")
	closingB := createClosing(t, db, tenantB, actorB)
	cB := createCustomer(t, db, tenantB, "C001", 100)
	createInvoice(t, db, tenantB, cB, closingB, "issued", 200)

	// Act
	got, err := store.ListCreditExceededCustomers(ctx, tenantA)

	// Assert: 取引先コード順に返る。
	if err != nil {
		t.Fatalf("与信超過の取引先を取得できない: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("2 件のはず: got %+v", got)
	}
	if got[0].CustomerID != c1 || got[0].Code != "C001" || got[0].Name != "取引先C001" ||
		got[0].Outstanding != 110000 || got[0].CreditLimit != 100000 {
		t.Fatalf("1 件目が違う: %+v", got[0])
	}
	if got[1].CustomerID != c4 || got[1].Code != "C004" || got[1].Outstanding != 1 || got[1].CreditLimit != 0 {
		t.Fatalf("2 件目が違う: %+v", got[1])
	}
}

func TestPostgresListAdminEmailsAndTenants(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store := setupPGTest(t)
	tenantA := createTenant(t, db, "テナント A")
	tenantB := createTenant(t, db, "テナント B")
	createUser(t, db, tenantA, "a-admin2@example.com", "admin", "active")
	createUser(t, db, tenantA, "a-admin1@example.com", "admin", "active")
	createUser(t, db, tenantA, "a-disabled@example.com", "admin", "disabled")
	createUser(t, db, tenantA, "a-sales@example.com", "sales", "active")
	createUser(t, db, tenantA, "a-warehouse@example.com", "warehouse", "active")
	createUser(t, db, tenantB, "b-admin@example.com", "admin", "active")

	// Act
	tenants, err := store.ListTenants(ctx)
	// Assert
	if err != nil {
		t.Fatalf("テナントを取得できない: %v", err)
	}
	if len(tenants) != 2 {
		t.Fatalf("2 テナントのはず: got %+v", tenants)
	}
	if !((tenants[0] == tenantA && tenants[1] == tenantB) || (tenants[0] == tenantB && tenants[1] == tenantA)) {
		t.Fatalf("テナントの ID が違う: got %+v", tenants)
	}

	// Act: 有効な管理者のメールだけがメールアドレス順に返る。
	emailsA, err := store.ListAdminEmails(ctx, tenantA)
	// Assert
	if err != nil {
		t.Fatalf("管理者のメールを取得できない: %v", err)
	}
	if len(emailsA) != 2 || emailsA[0] != "a-admin1@example.com" || emailsA[1] != "a-admin2@example.com" {
		t.Fatalf("テナント A の有効な管理者のメールが違う: got %+v", emailsA)
	}

	// Act
	emailsB, err := store.ListAdminEmails(ctx, tenantB)
	// Assert
	if err != nil {
		t.Fatalf("管理者のメールを取得できない: %v", err)
	}
	if len(emailsB) != 1 || emailsB[0] != "b-admin@example.com" {
		t.Fatalf("テナント B の有効な管理者のメールが違う: got %+v", emailsB)
	}
}
