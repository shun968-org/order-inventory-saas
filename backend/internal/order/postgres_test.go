package order

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"example.com/order-inventory-saas/internal/platform"
)

// testDBLockKey は、パッケージをまたいで並行に動く統合テストを直列にするアドバイザリロックのキー。
// パッケージごとにテストが並行して走り、同じ DB を空にし合わないようにする。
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
	if _, err := db.Pool().Exec(ctx, `TRUNCATE audit_logs, users, tenants CASCADE`); err != nil {
		t.Fatalf("テーブルを空にできない: %v", err)
	}
	store := NewPostgresStore(db)
	return db, store, NewService(store)
}

func createTestTenant(t *testing.T, db *platform.DB, id, name string) {
	t.Helper()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO tenants (id, name, status, created_at, updated_at) VALUES ($1, $2, 'active', $3, $3)`,
		id, name, now,
	); err != nil {
		t.Fatalf("テスト用テナントを作成できない: %v", err)
	}
}

// createTestActor は操作者として使うユーザーを 1 件登録し、その ID を返す。
func createTestActor(t *testing.T, db *platform.DB, tenantID, email string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO users (id, tenant_id, email, display_name, role, status, created_at, updated_at)
		 VALUES ($1, $2, $3, '操作者', 'admin', 'active', $4, $4)`,
		id, tenantID, email, now,
	); err != nil {
		t.Fatalf("テスト用の操作者を作成できない: %v", err)
	}
	return id
}

func createTestCustomer(t *testing.T, db *platform.DB, tenantID, code, name, status string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO customers (id, tenant_id, code, name, closing_day, payment_terms_days, credit_limit, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, 31, 30, 1000000, $5, $6, $6)`,
		id, tenantID, code, name, status, now,
	); err != nil {
		t.Fatalf("テスト用の取引先を作成できない: %v", err)
	}
	return id
}

func createTestProduct(t *testing.T, db *platform.DB, tenantID, code, name, unit string, listPrice int64, taxRate int, status string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO products (id, tenant_id, code, name, unit, list_price, tax_rate, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)`,
		id, tenantID, code, name, unit, listPrice, taxRate, status, now,
	); err != nil {
		t.Fatalf("テスト用の商品を作成できない: %v", err)
	}
	return id
}

func setTestCustomerPrice(t *testing.T, db *platform.DB, tenantID, customerID, productID string, price int64) {
	t.Helper()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO customer_prices (id, tenant_id, customer_id, product_id, unit_price, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $6)`,
		uuid.NewString(), tenantID, customerID, productID, price, now,
	); err != nil {
		t.Fatalf("テスト用の取引先別単価を作成できない: %v", err)
	}
}

func createTestWarehouse(t *testing.T, db *platform.DB, tenantID, code, name, status string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO warehouses (id, tenant_id, code, name, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, $6, $6)`,
		id, tenantID, code, name, status, now,
	); err != nil {
		t.Fatalf("テスト用の倉庫を作成できない: %v", err)
	}
	return id
}

func setTestStock(t *testing.T, db *platform.DB, tenantID, warehouseID, productID string, onHand int64) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO stocks (id, tenant_id, warehouse_id, product_id, on_hand, allocated, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, 0, $6, $6)`,
		id, tenantID, warehouseID, productID, onHand, now,
	); err != nil {
		t.Fatalf("テスト用の在庫を作成できない: %v", err)
	}
	return id
}

func stockAllocated(t *testing.T, db *platform.DB, stockID string) int64 {
	t.Helper()
	var allocated int64
	if err := db.Pool().QueryRow(context.Background(),
		`SELECT allocated FROM stocks WHERE id = $1`, stockID,
	).Scan(&allocated); err != nil {
		t.Fatalf("在庫の引当済を取得できない: %v", err)
	}
	return allocated
}

func orderActor(tenantID, userID string) platform.Actor {
	return platform.Actor{UserID: userID, TenantID: tenantID, Role: platform.RoleAdmin}
}

// createDraftOrder は Service で下書きの受注を 1 件作る。
func createDraftOrder(t *testing.T, svc *Service, actor platform.Actor, customerID, orderedOn string, lines ...LineInput) SalesOrder {
	t.Helper()
	o, err := svc.Create(context.Background(), actor, CreateInput{
		CustomerID: customerID,
		OrderedOn:  orderedOn,
		Lines:      lines,
	})
	if err != nil {
		t.Fatalf("テスト用の受注を作成できない: %v", err)
	}
	return o
}

func TestPostgresCreateUpdatePricingTaxAndAudit(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actor := orderActor(tenantID, createTestActor(t, db, tenantID, "actor@example.com"))
	sales := platform.Actor{UserID: actor.UserID, TenantID: tenantID, Role: platform.RoleSales}
	customerID := createTestCustomer(t, db, tenantID, "C001", "取引先 1", "active")
	p10 := createTestProduct(t, db, tenantID, "P010", "商品 10", "個", 1000, 10, "active")
	p08 := createTestProduct(t, db, tenantID, "P008", "商品 8", "箱", 500, 8, "active")
	setTestCustomerPrice(t, db, tenantID, customerID, p10, 900)
	ship := "2027-01-10"

	// Act: sales が単価を指定すると拒否される。
	override := int64(800)
	_, err := svc.Create(ctx, sales, CreateInput{
		CustomerID: customerID, OrderedOn: "2027-01-05",
		Lines: []LineInput{{ProductID: p10, Quantity: 1, UnitPrice: &override}},
	})
	if !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("sales の単価指定は ErrForbidden のはず: got %v", err)
	}

	// Act: 作成する。p10 は取引先別単価 900、p08 は標準単価 500。
	created, err := svc.Create(ctx, sales, CreateInput{
		CustomerID:      customerID,
		OrderedOn:       "2027-01-05",
		RequestedShipOn: &ship,
		Lines: []LineInput{
			{ProductID: p10, Quantity: 3},
			{ProductID: p08, Quantity: 2},
		},
	})

	// Assert: 単価の優先順位と税計算(10%: 2700 → 270、8%: 1000 → 80)。
	if err != nil {
		t.Fatalf("受注を作成できない: %v", err)
	}
	if created.OrderNo != "SO-202701-0001" {
		t.Fatalf("受注番号が違う: got %q", created.OrderNo)
	}
	if created.Status != StatusDraft || created.CustomerCode != "C001" || created.CustomerName != "取引先 1" {
		t.Fatalf("作成した受注の項目が違う: %+v", created)
	}
	if created.OrderedOn != "2027-01-05" || created.RequestedShipOn == nil || *created.RequestedShipOn != "2027-01-10" {
		t.Fatalf("日付が違う: %+v", created)
	}
	if len(created.Lines) != 2 {
		t.Fatalf("明細が 2 件のはず: got %d", len(created.Lines))
	}
	if created.Lines[0].UnitPrice != 900 || created.Lines[0].TaxRate != 10 || created.Lines[0].Amount != 2700 ||
		created.Lines[0].ProductCode != "P010" || created.Lines[0].ProductName != "商品 10" || created.Lines[0].Unit != "個" {
		t.Fatalf("1 行目の明細が違う: %+v", created.Lines[0])
	}
	if created.Lines[1].UnitPrice != 500 || created.Lines[1].TaxRate != 8 || created.Lines[1].Amount != 1000 ||
		created.Lines[1].BackorderedQuantity != 2 {
		t.Fatalf("2 行目の明細が違う: %+v", created.Lines[1])
	}
	if created.Subtotal != 3700 || created.Tax != 350 || created.Total != 4050 {
		t.Fatalf("金額が違う: subtotal=%d tax=%d total=%d", created.Subtotal, created.Tax, created.Total)
	}

	// Act: admin が指定単価つきで更新する。p08 は 499 円(8% → 39 円に切捨て)、p10 は取引先別単価 900 円。
	override = 499
	updated, err := svc.Update(ctx, actor, created.ID, UpdateInput{
		CustomerID: customerID,
		OrderedOn:  "2027-01-20",
		Lines: []LineInput{
			{ProductID: p08, Quantity: 1, UnitPrice: &override},
			{ProductID: p10, Quantity: 1},
		},
	})

	// Assert: 明細が入れ替わり、金額が計算し直される。
	if err != nil {
		t.Fatalf("下書きを更新できない: %v", err)
	}
	if updated.OrderNo != "SO-202701-0001" || updated.Status != StatusDraft {
		t.Fatalf("受注番号と状態は変わらないはず: %+v", updated)
	}
	if !updated.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("作成日時は変わらないはず: got %v want %v", updated.CreatedAt, created.CreatedAt)
	}
	if updated.OrderedOn != "2027-01-20" || updated.RequestedShipOn != nil {
		t.Fatalf("日付が更新されるはず: %+v", updated)
	}
	if len(updated.Lines) != 2 || updated.Lines[0].ProductID != p08 || updated.Lines[0].UnitPrice != 499 ||
		updated.Lines[0].Amount != 499 || updated.Lines[1].ProductID != p10 || updated.Lines[1].UnitPrice != 900 {
		t.Fatalf("明細が入れ替わるはず: %+v", updated.Lines)
	}
	// 8%: 499 → 39、10%: 900 → 90。
	if updated.Subtotal != 1399 || updated.Tax != 129 || updated.Total != 1528 {
		t.Fatalf("金額が違う: subtotal=%d tax=%d total=%d", updated.Subtotal, updated.Tax, updated.Total)
	}

	// Assert: 監査ログに order.created と order.updated が残る。
	var createdAfter, updatedBefore, updatedAfter string
	if err := db.Pool().QueryRow(ctx,
		`SELECT after::text FROM audit_logs WHERE tenant_id = $1 AND entity_type = 'sales_order' AND entity_id = $2 AND action = $3`,
		tenantID, created.ID, "order.created",
	).Scan(&createdAfter); err != nil {
		t.Fatalf("order.created の監査ログを取得できない: %v", err)
	}
	var createdMap map[string]any
	if err := json.Unmarshal([]byte(createdAfter), &createdMap); err != nil {
		t.Fatalf("order.created の after が JSON でない: %v", err)
	}
	if createdMap["order_no"] != "SO-202701-0001" || createdMap["customer_id"] != customerID ||
		createdMap["status"] != "draft" || createdMap["subtotal"] != float64(3700) ||
		createdMap["tax"] != float64(350) || createdMap["total"] != float64(4050) {
		t.Fatalf("order.created の after が違う: %+v", createdMap)
	}
	if lines, ok := createdMap["lines"].([]any); !ok || len(lines) != 2 {
		t.Fatalf("order.created の after に明細が 2 件入るはず: %+v", createdMap["lines"])
	}
	if err := db.Pool().QueryRow(ctx,
		`SELECT before::text, after::text FROM audit_logs WHERE tenant_id = $1 AND entity_type = 'sales_order' AND entity_id = $2 AND action = $3`,
		tenantID, created.ID, "order.updated",
	).Scan(&updatedBefore, &updatedAfter); err != nil {
		t.Fatalf("order.updated の監査ログを取得できない: %v", err)
	}
	var beforeMap, afterMap map[string]any
	if err := json.Unmarshal([]byte(updatedBefore), &beforeMap); err != nil {
		t.Fatalf("order.updated の before が JSON でない: %v", err)
	}
	if err := json.Unmarshal([]byte(updatedAfter), &afterMap); err != nil {
		t.Fatalf("order.updated の after が JSON でない: %v", err)
	}
	if beforeMap["subtotal"] != float64(3700) || afterMap["subtotal"] != float64(1399) ||
		beforeMap["ordered_on"] != "2027-01-05" || afterMap["ordered_on"] != "2027-01-20" {
		t.Fatalf("order.updated の before / after が違う: before=%+v after=%+v", beforeMap, afterMap)
	}

	// Act & Assert: 確認済みの受注は更新できない。
	if _, err := svc.Confirm(ctx, actor, created.ID); err != nil {
		t.Fatalf("受注を確認できない: %v", err)
	}
	_, err = svc.Update(ctx, actor, created.ID, UpdateInput{
		CustomerID: customerID, OrderedOn: "2027-01-21",
		Lines: []LineInput{{ProductID: p10, Quantity: 1}},
	})
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("確認済みの受注は更新できないはず: got %v", err)
	}
}

func TestPostgresCreateValidationForDisabledMaster(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actor := orderActor(tenantID, createTestActor(t, db, tenantID, "actor@example.com"))
	activeCustomer := createTestCustomer(t, db, tenantID, "C001", "有効な取引先", "active")
	disabledCustomer := createTestCustomer(t, db, tenantID, "C002", "無効な取引先", "disabled")
	activeProduct := createTestProduct(t, db, tenantID, "P001", "有効な商品", "個", 100, 10, "active")
	disabledProduct := createTestProduct(t, db, tenantID, "P002", "無効な商品", "個", 100, 10, "disabled")

	cases := []struct {
		name       string
		customerID string
		productID  string
		field      string
		reason     string
	}{
		{"取引先が無効", disabledCustomer, activeProduct, "customer_id", "invalid"},
		{"取引先が存在しない", uuid.NewString(), activeProduct, "customer_id", "not_found"},
		{"商品が無効", activeCustomer, disabledProduct, "lines[0].product_id", "invalid"},
		{"商品が存在しない", activeCustomer, uuid.NewString(), "product_id", "not_found"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			_, err := svc.Create(ctx, actor, CreateInput{
				CustomerID: tc.customerID,
				OrderedOn:  "2027-01-05",
				Lines:      []LineInput{{ProductID: tc.productID, Quantity: 1}},
			})

			// Assert
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("ValidationError が返るはず: got %v", err)
			}
			if ve.Field != tc.field || ve.Reason != tc.reason {
				t.Fatalf("項目と理由が違う: got=%+v want={%s %s}", ve, tc.field, tc.reason)
			}
		})
	}
}

func TestPostgresConfirmAllocatesInWarehouseCodeOrder(t *testing.T) {
	// Arrange: 倉庫は WH-B、WH-A、無効な WH-0 の順に作り、在庫を入れる。
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actor := orderActor(tenantID, createTestActor(t, db, tenantID, "actor@example.com"))
	customerID := createTestCustomer(t, db, tenantID, "C001", "取引先 1", "active")
	productID := createTestProduct(t, db, tenantID, "P001", "商品 1", "個", 100, 10, "active")
	whB := createTestWarehouse(t, db, tenantID, "WH-B", "倉庫 B", "active")
	whA := createTestWarehouse(t, db, tenantID, "WH-A", "倉庫 A", "active")
	whDisabled := createTestWarehouse(t, db, tenantID, "WH-0", "無効な倉庫", "disabled")
	stockB := setTestStock(t, db, tenantID, whB, productID, 5)
	stockA := setTestStock(t, db, tenantID, whA, productID, 10)
	stockDisabled := setTestStock(t, db, tenantID, whDisabled, productID, 100)
	order := createDraftOrder(t, svc, actor, customerID, "2027-01-05", LineInput{ProductID: productID, Quantity: 12})

	// Act
	got, err := svc.Confirm(ctx, actor, order.ID)

	// Assert: WH-A から 10、WH-B から 2 を引当てる(倉庫コード昇順)。無効な倉庫は使わない。
	if err != nil {
		t.Fatalf("受注を確認できない: %v", err)
	}
	if got.Status != StatusConfirmed {
		t.Fatalf("確認後は confirmed のはず: got %q", got.Status)
	}
	if len(got.Allocations) != 2 {
		t.Fatalf("引当が 2 件のはず: got %+v", got.Allocations)
	}
	if got.Allocations[0].WarehouseID != whA || got.Allocations[0].WarehouseCode != "WH-A" || got.Allocations[0].Quantity != 10 {
		t.Fatalf("1 件目の引当が違う: %+v", got.Allocations[0])
	}
	if got.Allocations[1].WarehouseID != whB || got.Allocations[1].WarehouseCode != "WH-B" || got.Allocations[1].Quantity != 2 {
		t.Fatalf("2 件目の引当が違う: %+v", got.Allocations[1])
	}
	for _, a := range got.Allocations {
		if a.Status != AllocationActive || a.SalesOrderLineID != got.Lines[0].ID || a.ProductID != productID || a.WarehouseName == "" {
			t.Fatalf("引当の項目が違う: %+v", a)
		}
	}
	if got.Lines[0].AllocatedQuantity != 12 || got.Lines[0].BackorderedQuantity != 0 {
		t.Fatalf("明細の引当済数量が違う: %+v", got.Lines[0])
	}
	if stockAllocated(t, db, stockA) != 10 || stockAllocated(t, db, stockB) != 2 || stockAllocated(t, db, stockDisabled) != 0 {
		t.Fatalf("在庫の引当済が違う: A=%d B=%d disabled=%d",
			stockAllocated(t, db, stockA), stockAllocated(t, db, stockB), stockAllocated(t, db, stockDisabled))
	}

	// Assert: 監査ログ order.confirmed が残る。
	var beforeText, afterText string
	if err := db.Pool().QueryRow(ctx,
		`SELECT before::text, after::text FROM audit_logs WHERE tenant_id = $1 AND entity_type = 'sales_order' AND entity_id = $2 AND action = $3`,
		tenantID, order.ID, "order.confirmed",
	).Scan(&beforeText, &afterText); err != nil {
		t.Fatalf("order.confirmed の監査ログを取得できない: %v", err)
	}
	var beforeMap, afterMap map[string]any
	if err := json.Unmarshal([]byte(beforeText), &beforeMap); err != nil {
		t.Fatalf("before が JSON でない: %v", err)
	}
	if err := json.Unmarshal([]byte(afterText), &afterMap); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	if beforeMap["status"] != "draft" || afterMap["status"] != "confirmed" {
		t.Fatalf("before / after の状態が違う: before=%+v after=%+v", beforeMap, afterMap)
	}
	lines, ok := afterMap["lines"].([]any)
	if !ok || len(lines) != 1 {
		t.Fatalf("after に明細が 1 件入るはず: %+v", afterMap["lines"])
	}
	lineMap, _ := lines[0].(map[string]any)
	if lineMap["line_id"] != got.Lines[0].ID || lineMap["allocated_quantity"] != float64(12) {
		t.Fatalf("after の明細が違う: %+v", lineMap)
	}

	// Act & Assert: 確認済みの受注を再確認できない。
	if _, err := svc.Confirm(ctx, actor, order.ID); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("再確認は ErrInvalidTransition のはず: got %v", err)
	}
}

func TestPostgresConfirmPartialBackorder(t *testing.T) {
	// Arrange: 在庫 5 に対して 8 を発注する。
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actor := orderActor(tenantID, createTestActor(t, db, tenantID, "actor@example.com"))
	customerID := createTestCustomer(t, db, tenantID, "C001", "取引先 1", "active")
	productID := createTestProduct(t, db, tenantID, "P001", "商品 1", "個", 100, 10, "active")
	wh := createTestWarehouse(t, db, tenantID, "WH-A", "倉庫 A", "active")
	stockID := setTestStock(t, db, tenantID, wh, productID, 5)
	order := createDraftOrder(t, svc, actor, customerID, "2027-01-05", LineInput{ProductID: productID, Quantity: 8})

	// Act
	got, err := svc.Confirm(ctx, actor, order.ID)

	// Assert: 5 だけ引当て、残り 3 はバックオーダーとして残す。
	if err != nil {
		t.Fatalf("受注を確認できない: %v", err)
	}
	if got.Status != StatusConfirmed {
		t.Fatalf("一部しか引当てられなくても confirmed のはず: got %q", got.Status)
	}
	if got.Lines[0].AllocatedQuantity != 5 || got.Lines[0].BackorderedQuantity != 3 {
		t.Fatalf("引当済とバックオーダーが違う: %+v", got.Lines[0])
	}
	if len(got.Allocations) != 1 || got.Allocations[0].Quantity != 5 {
		t.Fatalf("引当が 1 件 5 のはず: %+v", got.Allocations)
	}
	if stockAllocated(t, db, stockID) != 5 {
		t.Fatalf("在庫の引当済は 5 のはず: got %d", stockAllocated(t, db, stockID))
	}
}

func TestPostgresConfirmConcurrentDoesNotOverAllocate(t *testing.T) {
	// Arrange: 在庫 10 に対して、7 を発注した受注を 2 つ作り、同時に確認する。
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actor := orderActor(tenantID, createTestActor(t, db, tenantID, "actor@example.com"))
	customerID := createTestCustomer(t, db, tenantID, "C001", "取引先 1", "active")
	productID := createTestProduct(t, db, tenantID, "P001", "商品 1", "個", 100, 10, "active")
	wh := createTestWarehouse(t, db, tenantID, "WH-A", "倉庫 A", "active")
	stockID := setTestStock(t, db, tenantID, wh, productID, 10)
	order1 := createDraftOrder(t, svc, actor, customerID, "2027-01-05", LineInput{ProductID: productID, Quantity: 7})
	order2 := createDraftOrder(t, svc, actor, customerID, "2027-01-05", LineInput{ProductID: productID, Quantity: 7})

	// Act: 2 つの確認を同時に走らせる。
	var wg sync.WaitGroup
	errs := make([]error, 2)
	ids := []string{order1.ID, order2.ID}
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = svc.Confirm(ctx, actor, ids[i])
		}(i)
	}
	wg.Wait()

	// Assert: どちらも成功し、合計の引当は在庫 10 を超えない。
	for i, err := range errs {
		if err != nil {
			t.Fatalf("同時の確認 %d が失敗した: %v", i, err)
		}
	}
	var totalAllocated int64
	if err := db.Pool().QueryRow(ctx,
		`SELECT coalesce(sum(quantity), 0) FROM stock_allocations WHERE tenant_id = $1 AND product_id = $2 AND status = 'active'`,
		tenantID, productID,
	).Scan(&totalAllocated); err != nil {
		t.Fatalf("引当の合計を取得できない: %v", err)
	}
	if totalAllocated != 10 {
		t.Fatalf("引当の合計は在庫 10 と一致するはず: got %d", totalAllocated)
	}
	if got := stockAllocated(t, db, stockID); got != 10 {
		t.Fatalf("在庫の引当済は 10 のはず: got %d", got)
	}

	var sumLines int64
	for _, id := range ids {
		o, err := svc.Get(ctx, actor, id)
		if err != nil {
			t.Fatalf("確認後の受注を取得できない: %v", err)
		}
		if o.Status != StatusConfirmed {
			t.Fatalf("受注は confirmed のはず: %+v", o.Status)
		}
		allocated := o.Lines[0].AllocatedQuantity
		if allocated < 0 || allocated > 7 {
			t.Fatalf("明細の引当済は 0〜7 のはず: got %d", allocated)
		}
		if o.Lines[0].BackorderedQuantity != 7-allocated {
			t.Fatalf("バックオーダーが合わない: %+v", o.Lines[0])
		}
		sumLines += allocated
	}
	if sumLines != 10 {
		t.Fatalf("明細の引当済の合計は 10 のはず: got %d", sumLines)
	}
}

func TestPostgresCancelReleasesAllocations(t *testing.T) {
	// Arrange: 在庫 10 に対して 6 を確認した受注。
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actor := orderActor(tenantID, createTestActor(t, db, tenantID, "actor@example.com"))
	customerID := createTestCustomer(t, db, tenantID, "C001", "取引先 1", "active")
	productID := createTestProduct(t, db, tenantID, "P001", "商品 1", "個", 100, 10, "active")
	wh := createTestWarehouse(t, db, tenantID, "WH-A", "倉庫 A", "active")
	stockID := setTestStock(t, db, tenantID, wh, productID, 10)
	order := createDraftOrder(t, svc, actor, customerID, "2027-01-05", LineInput{ProductID: productID, Quantity: 6})
	if _, err := svc.Confirm(ctx, actor, order.ID); err != nil {
		t.Fatalf("受注を確認できない: %v", err)
	}
	if stockAllocated(t, db, stockID) != 6 {
		t.Fatalf("確認後は引当済 6 のはず: got %d", stockAllocated(t, db, stockID))
	}

	// Act
	got, err := svc.Cancel(ctx, actor, order.ID)

	// Assert: 引当が解除され、在庫の引当済が戻る。
	if err != nil {
		t.Fatalf("受注を取り消せない: %v", err)
	}
	if got.Status != StatusCancelled {
		t.Fatalf("取消後は cancelled のはず: got %q", got.Status)
	}
	if got.Lines[0].AllocatedQuantity != 0 || got.Lines[0].BackorderedQuantity != 6 {
		t.Fatalf("明細の引当済が 0 に戻るはず: %+v", got.Lines[0])
	}
	if len(got.Allocations) != 1 || got.Allocations[0].Status != AllocationReleased {
		t.Fatalf("引当が released になるはず: %+v", got.Allocations)
	}
	if stockAllocated(t, db, stockID) != 0 {
		t.Fatalf("在庫の引当済が 0 に戻るはず: got %d", stockAllocated(t, db, stockID))
	}

	// Assert: 監査ログ order.cancelled が残る。
	var beforeText, afterText string
	if err := db.Pool().QueryRow(ctx,
		`SELECT before::text, after::text FROM audit_logs WHERE tenant_id = $1 AND entity_type = 'sales_order' AND entity_id = $2 AND action = $3`,
		tenantID, order.ID, "order.cancelled",
	).Scan(&beforeText, &afterText); err != nil {
		t.Fatalf("order.cancelled の監査ログを取得できない: %v", err)
	}
	var beforeMap, afterMap map[string]any
	if err := json.Unmarshal([]byte(beforeText), &beforeMap); err != nil {
		t.Fatalf("before が JSON でない: %v", err)
	}
	if err := json.Unmarshal([]byte(afterText), &afterMap); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	if beforeMap["status"] != "confirmed" || afterMap["status"] != "cancelled" {
		t.Fatalf("before / after の状態が違う: before=%+v after=%+v", beforeMap, afterMap)
	}

	// Act: 下書きの受注も取り消せる。
	draft := createDraftOrder(t, svc, actor, customerID, "2027-01-05", LineInput{ProductID: productID, Quantity: 1})
	cancelledDraft, err := svc.Cancel(ctx, actor, draft.ID)

	// Assert
	if err != nil {
		t.Fatalf("下書きの受注を取り消せない: %v", err)
	}
	if cancelledDraft.Status != StatusCancelled {
		t.Fatalf("下書きの取消後は cancelled のはず: got %q", cancelledDraft.Status)
	}

	// Act & Assert: 取消済みの受注は再取消できない。
	if _, err := svc.Cancel(ctx, actor, order.ID); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("取消済みの再取消は ErrInvalidTransition のはず: got %v", err)
	}
}

func TestPostgresCancelBlockedByShipment(t *testing.T) {
	// Arrange: 確認済みの受注に出荷(draft)がある。
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actorUserID := createTestActor(t, db, tenantID, "actor@example.com")
	actor := orderActor(tenantID, actorUserID)
	customerID := createTestCustomer(t, db, tenantID, "C001", "取引先 1", "active")
	productID := createTestProduct(t, db, tenantID, "P001", "商品 1", "個", 100, 10, "active")
	wh := createTestWarehouse(t, db, tenantID, "WH-A", "倉庫 A", "active")
	stockID := setTestStock(t, db, tenantID, wh, productID, 10)
	order := createDraftOrder(t, svc, actor, customerID, "2027-01-05", LineInput{ProductID: productID, Quantity: 6})
	if _, err := svc.Confirm(ctx, actor, order.ID); err != nil {
		t.Fatalf("受注を確認できない: %v", err)
	}
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(ctx,
		`INSERT INTO shipments (id, tenant_id, shipment_no, sales_order_id, shipped_on, status, created_by, created_at, updated_at)
		 VALUES ($1, $2, 'SH-202701-0001', $3, '2027-01-10', 'draft', $4, $5, $5)`,
		uuid.NewString(), tenantID, order.ID, actorUserID, now,
	); err != nil {
		t.Fatalf("テスト用の出荷を作成できない: %v", err)
	}

	// Act
	_, err := svc.Cancel(ctx, actor, order.ID)

	// Assert: 出荷があるので取り消せず、引当も残る。
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("出荷がある受注の取消は ErrInvalidTransition のはず: got %v", err)
	}
	got, err := svc.Get(ctx, actor, order.ID)
	if err != nil {
		t.Fatalf("受注を取得できない: %v", err)
	}
	if got.Status != StatusConfirmed {
		t.Fatalf("状態は confirmed のままのはず: got %q", got.Status)
	}
	if len(got.Shipments) != 1 || got.Shipments[0].ShipmentNo != "SH-202701-0001" || got.Shipments[0].ShippedOn != "2027-01-10" {
		t.Fatalf("詳細に出荷の要約が入るはず: %+v", got.Shipments)
	}
	if stockAllocated(t, db, stockID) != 6 {
		t.Fatalf("引当済は残るはず: got %d", stockAllocated(t, db, stockID))
	}

	// Act & Assert: 出荷済み(shipped)の受注も取り消せない。
	if _, err := db.Pool().Exec(ctx,
		`UPDATE sales_orders SET status = 'shipped' WHERE tenant_id = $1 AND id = $2`, tenantID, order.ID,
	); err != nil {
		t.Fatalf("受注の状態を変えられない: %v", err)
	}
	if _, err := svc.Cancel(ctx, actor, order.ID); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("出荷済みの受注の取消は ErrInvalidTransition のはず: got %v", err)
	}
}

func TestPostgresOtherTenantIsNotFound(t *testing.T) {
	// Arrange: テナント A と B があり、B に受注がある。
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantA := uuid.NewString()
	tenantB := uuid.NewString()
	createTestTenant(t, db, tenantA, "テナント A")
	createTestTenant(t, db, tenantB, "テナント B")
	actorA := orderActor(tenantA, createTestActor(t, db, tenantA, "a@example.com"))
	actorB := orderActor(tenantB, createTestActor(t, db, tenantB, "b@example.com"))
	customerB := createTestCustomer(t, db, tenantB, "C001", "B の取引先", "active")
	productB := createTestProduct(t, db, tenantB, "P001", "B の商品", "個", 100, 10, "active")
	orderB := createDraftOrder(t, svc, actorB, customerB, "2027-01-05", LineInput{ProductID: productB, Quantity: 1})

	// Act & Assert: テナント A からは B の受注を参照も変更もできない。
	if _, err := svc.Get(ctx, actorA, orderB.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの詳細取得は ErrNotFound のはず: got %v", err)
	}
	if _, err := svc.Update(ctx, actorA, orderB.ID, UpdateInput{
		CustomerID: customerB, OrderedOn: "2027-01-06",
		Lines: []LineInput{{ProductID: productB, Quantity: 1}},
	}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの更新は ErrNotFound のはず: got %v", err)
	}
	if _, err := svc.Confirm(ctx, actorA, orderB.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの確認は ErrNotFound のはず: got %v", err)
	}
	if _, err := svc.Cancel(ctx, actorA, orderB.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの取消は ErrNotFound のはず: got %v", err)
	}

	// Act: テナント A の一覧。
	items, _, err := svc.List(ctx, actorA, ListFilter{})

	// Assert: テナント B の受注は含まれない。
	if err != nil {
		t.Fatalf("一覧を取得できない: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("テナント A の一覧は空のはず: got %d 件", len(items))
	}

	// Act & Assert: テナント A の操作者が B の取引先・商品で作ろうとしても見つからない。
	_, err = svc.Create(ctx, actorA, CreateInput{
		CustomerID: customerB, OrderedOn: "2027-01-05",
		Lines: []LineInput{{ProductID: productB, Quantity: 1}},
	})
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "customer_id" || ve.Reason != "not_found" {
		t.Fatalf("他テナントの取引先は ValidationError(not_found)のはず: got %v", err)
	}
}

func TestPostgresOrderNoNumberingPerPeriod(t *testing.T) {
	// Arrange
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actor := orderActor(tenantID, createTestActor(t, db, tenantID, "actor@example.com"))
	customerID := createTestCustomer(t, db, tenantID, "C001", "取引先 1", "active")
	productID := createTestProduct(t, db, tenantID, "P001", "商品 1", "個", 100, 10, "active")
	line := LineInput{ProductID: productID, Quantity: 1}

	// Act: 年月ごとに採番する。
	o1 := createDraftOrder(t, svc, actor, customerID, "2027-01-05", line)
	o2 := createDraftOrder(t, svc, actor, customerID, "2027-01-31", line)
	o3 := createDraftOrder(t, svc, actor, customerID, "2027-02-01", line)
	o4 := createDraftOrder(t, svc, actor, customerID, "2027-01-10", line)

	// Assert: SO-YYYYMM-0001 が年月ごとに増え、重複しない。
	want := map[string]string{o1.ID: "SO-202701-0001", o2.ID: "SO-202701-0002", o3.ID: "SO-202702-0001", o4.ID: "SO-202701-0003"}
	seen := map[string]bool{}
	for _, o := range []SalesOrder{o1, o2, o3, o4} {
		if o.OrderNo != want[o.ID] {
			t.Fatalf("受注番号が違う: got %q want %q", o.OrderNo, want[o.ID])
		}
		if seen[o.OrderNo] {
			t.Fatalf("受注番号が重複している: %q", o.OrderNo)
		}
		seen[o.OrderNo] = true
	}
}

func TestPostgresListFiltersAndPagination(t *testing.T) {
	// Arrange: 3 件の受注を作り、作成日時をずらす。
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actor := orderActor(tenantID, createTestActor(t, db, tenantID, "actor@example.com"))
	customer1 := createTestCustomer(t, db, tenantID, "C001", "取引先 1", "active")
	customer2 := createTestCustomer(t, db, tenantID, "C002", "取引先 2", "active")
	productID := createTestProduct(t, db, tenantID, "P001", "商品 1", "個", 100, 10, "active")
	line := LineInput{ProductID: productID, Quantity: 1}

	o1 := createDraftOrder(t, svc, actor, customer1, "2027-01-05", line)
	o2 := createDraftOrder(t, svc, actor, customer1, "2027-01-10", line)
	o3 := createDraftOrder(t, svc, actor, customer2, "2027-02-01", line)
	if _, err := svc.Confirm(ctx, actor, o2.ID); err != nil {
		t.Fatalf("受注を確認できない: %v", err)
	}
	base := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	for i, id := range []string{o1.ID, o2.ID, o3.ID} {
		if _, err := db.Pool().Exec(ctx,
			`UPDATE sales_orders SET created_at = $2 WHERE tenant_id = $1 AND id = $3`,
			tenantID, base.Add(time.Duration(i)*time.Minute), id,
		); err != nil {
			t.Fatalf("作成日時を変えられない: %v", err)
		}
	}

	// Act: 1 ページ目(limit 2)。
	first, cursor, err := svc.List(ctx, actor, ListFilter{Limit: 2})

	// Assert: created_at DESC で返る。
	if err != nil {
		t.Fatalf("1 ページ目を取得できない: %v", err)
	}
	if len(first) != 2 || first[0].ID != o3.ID || first[1].ID != o2.ID {
		t.Fatalf("1 ページ目が違う: %+v", first)
	}
	if cursor != o2.ID {
		t.Fatalf("nextCursor はページの最後の ID のはず: got %q", cursor)
	}
	if len(first[0].Lines) != 0 || len(first[0].Allocations) != 0 || len(first[0].Shipments) != 0 {
		t.Fatalf("一覧の要素には明細・引当・出荷を含めないはず: %+v", first[0])
	}
	if first[0].CustomerCode != "C002" || first[0].CustomerName != "取引先 2" {
		t.Fatalf("一覧に取引先のコードと名前が入るはず: %+v", first[0])
	}

	// Act: 2 ページ目。
	second, cursor, err := svc.List(ctx, actor, ListFilter{Limit: 2, Cursor: cursor})

	// Assert
	if err != nil {
		t.Fatalf("2 ページ目を取得できない: %v", err)
	}
	if len(second) != 1 || second[0].ID != o1.ID {
		t.Fatalf("2 ページ目が違う: %+v", second)
	}
	if cursor != "" {
		t.Fatalf("最後のページは nextCursor が空のはず: got %q", cursor)
	}

	// Act & Assert: 絞り込み。
	confirmed, _, err := svc.List(ctx, actor, ListFilter{Status: StatusConfirmed})
	if err != nil {
		t.Fatalf("状態で絞った一覧を取得できない: %v", err)
	}
	if len(confirmed) != 1 || confirmed[0].ID != o2.ID {
		t.Fatalf("status の絞り込みが違う: %+v", confirmed)
	}
	byCustomer, _, err := svc.List(ctx, actor, ListFilter{CustomerID: customer2})
	if err != nil {
		t.Fatalf("取引先で絞った一覧を取得できない: %v", err)
	}
	if len(byCustomer) != 1 || byCustomer[0].ID != o3.ID {
		t.Fatalf("customer_id の絞り込みが違う: %+v", byCustomer)
	}
	byDate, _, err := svc.List(ctx, actor, ListFilter{OrderedOnFrom: "2027-01-06", OrderedOnTo: "2027-01-31"})
	if err != nil {
		t.Fatalf("期間で絞った一覧を取得できない: %v", err)
	}
	if len(byDate) != 1 || byDate[0].ID != o2.ID {
		t.Fatalf("ordered_on の絞り込みが違う: %+v", byDate)
	}

	// Act & Assert: 存在しないカーソル。
	_, _, err = svc.List(ctx, actor, ListFilter{Cursor: uuid.NewString()})
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("存在しないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}

func TestPostgresInvalidUUIDHandling(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actor := orderActor(tenantID, createTestActor(t, db, tenantID, "actor@example.com"))
	customerID := createTestCustomer(t, db, tenantID, "C001", "取引先 1", "active")
	productID := createTestProduct(t, db, tenantID, "P001", "商品 1", "個", 1000, 10, "active")

	// Act & Assert: パスの ID が UUID でないときは見つからない扱い。
	if _, err := svc.Get(ctx, actor, "abc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない受注 ID の取得は ErrNotFound のはず: got %v", err)
	}
	if _, err := svc.Update(ctx, actor, "abc", UpdateInput{CustomerID: customerID, OrderedOn: "2027-01-05", Lines: []LineInput{{ProductID: productID, Quantity: 1}}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない受注 ID の更新は ErrNotFound のはず: got %v", err)
	}
	if _, err := svc.Confirm(ctx, actor, "abc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない受注 ID の確認は ErrNotFound のはず: got %v", err)
	}
	if _, err := svc.Cancel(ctx, actor, "abc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない受注 ID の取消は ErrNotFound のはず: got %v", err)
	}

	// Act & Assert: ボディの ID が UUID でないときは検証エラー。
	bodyCases := []struct {
		name  string
		in    CreateInput
		field string
	}{
		{
			"取引先 ID",
			CreateInput{CustomerID: "abc", OrderedOn: "2027-01-05", Lines: []LineInput{{ProductID: productID, Quantity: 1}}},
			"customer_id",
		},
		{
			"商品 ID",
			CreateInput{CustomerID: customerID, OrderedOn: "2027-01-05", Lines: []LineInput{{ProductID: "abc", Quantity: 1}}},
			"product_id",
		},
	}
	for _, tc := range bodyCases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			_, err := svc.Create(ctx, actor, tc.in)

			// Assert
			var ve *ValidationError
			if !errors.As(err, &ve) || ve.Field != tc.field || ve.Reason != "invalid" {
				t.Fatalf("ValidationError(%s, invalid) のはず: got %v", tc.field, err)
			}
		})
	}

	// Act & Assert: クエリの customer_id が UUID でないときは検証エラー。
	_, _, err := svc.List(ctx, actor, ListFilter{CustomerID: "abc"})
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "customer_id" || ve.Reason != "invalid" {
		t.Fatalf("UUID でない customer_id は ValidationError(customer_id, invalid) のはず: got %v", err)
	}

	// Act & Assert: カーソルが UUID でないときは ErrInvalidCursor。
	if _, _, err := svc.List(ctx, actor, ListFilter{Cursor: "abc"}); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("UUID でないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}
