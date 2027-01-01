package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/platform"
)

// testDBLockKey は、パッケージをまたいで並行に動く統合テストを直列にするアドバイザリロックのキー。
// 他のパッケージの postgres_test.go と同じキーを使い、同じ DB を空にし合わないようにする。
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
	if _, err := db.Pool().Exec(ctx,
		`TRUNCATE audit_logs, stock_adjustments, goods_receipts, stock_allocations, shipment_lines, shipments,
		 sales_order_lines, sales_orders, document_numbers, stocks, warehouses, products, customer_prices,
		 customers, users, tenants CASCADE`,
	); err != nil {
		t.Fatalf("テーブルを空にできない: %v", err)
	}
	store := NewPostgresStore(db)
	return db, store, NewService(store)
}

// createTestTenant はテスト用のテナントを 1 件登録する。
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
func createTestActor(t *testing.T, db *platform.DB, tenantID, role string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO users (id, tenant_id, email, display_name, role, status, created_at, updated_at)
		 VALUES ($1, $2, $3, '操作者', $4, 'active', $5, $5)`,
		id, tenantID, id+"@example.com", role, now,
	); err != nil {
		t.Fatalf("テスト用の操作者を作成できない: %v", err)
	}
	return id
}

// createTestWarehouse はテスト用の倉庫を 1 件登録し、その ID を返す。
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

// createTestProduct はテスト用の商品を 1 件登録し、その ID を返す。
func createTestProduct(t *testing.T, db *platform.DB, tenantID, code, name, unit, status string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO products (id, tenant_id, code, name, unit, list_price, tax_rate, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, 100, 10, $6, $7, $7)`,
		id, tenantID, code, name, unit, status, now,
	); err != nil {
		t.Fatalf("テスト用の商品を作成できない: %v", err)
	}
	return id
}

func TestPostgresWarehouseCreateUpdateAndAudit(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actor := platform.Actor{UserID: createTestActor(t, db, tenantID, platform.RoleAdmin), TenantID: tenantID, Role: platform.RoleAdmin}

	// Act: 倉庫を作る。
	created, err := svc.CreateWarehouse(ctx, actor, CreateWarehouseInput{Code: "WH-1", Name: "東京倉庫"})

	// Assert
	if err != nil {
		t.Fatalf("倉庫を登録できない: %v", err)
	}
	if created.Code != "WH-1" || created.Status != StatusActive {
		t.Fatalf("登録した倉庫が違う: %+v", created)
	}

	// Act: 更新する。
	disabled := StatusDisabled
	updated, err := svc.UpdateWarehouse(ctx, actor, created.ID, UpdateWarehouseInput{Name: ptr("大阪倉庫"), Status: &disabled})

	// Assert
	if err != nil {
		t.Fatalf("倉庫を更新できない: %v", err)
	}
	if updated.Name != "大阪倉庫" || updated.Status != StatusDisabled {
		t.Fatalf("更新後の倉庫が違う: %+v", updated)
	}

	// Assert: 監査ログが 2 件残る。
	auditStore := audit.NewPostgresStore(db)
	entries, _, err := auditStore.List(ctx, tenantID, audit.Filter{EntityType: audit.EntityWarehouse, EntityID: created.ID})
	if err != nil {
		t.Fatalf("監査ログを取得できない: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("監査ログが 2 件残るはず: got %d", len(entries))
	}
	if entries[0].Action != audit.ActionWarehouseUpdated || entries[1].Action != audit.ActionWarehouseCreated {
		t.Fatalf("監査ログの操作が違う: %+v", entries)
	}
	var after map[string]any
	if err := json.Unmarshal(entries[0].After, &after); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	if after["name"] != "大阪倉庫" || after["status"] != "disabled" {
		t.Fatalf("after が違う: %+v", after)
	}

	// Act: 同じコードでもう 1 件作る。
	_, err = svc.CreateWarehouse(ctx, actor, CreateWarehouseInput{Code: "WH-1", Name: "重複"})

	// Assert
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("同じコードは ErrConflict のはず: got %v", err)
	}

	// Act: 一覧を取る。
	items, _, err := svc.ListWarehouses(ctx, actor, ListParams{})

	// Assert
	if err != nil {
		t.Fatalf("倉庫一覧を取得できない: %v", err)
	}
	if len(items) != 1 || items[0].ID != created.ID {
		t.Fatalf("倉庫一覧が違う: %+v", items)
	}
}

func TestPostgresReceiveGoodsAndAdjustStock(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actorID := createTestActor(t, db, tenantID, platform.RoleWarehouse)
	actor := platform.Actor{UserID: actorID, TenantID: tenantID, Role: platform.RoleWarehouse}
	warehouseID := createTestWarehouse(t, db, tenantID, "WH-1", "東京倉庫", "active")
	productID := createTestProduct(t, db, tenantID, "P-1", "ボルト", "個", "active")

	// Act: 5 個入荷する。
	r1, err := svc.ReceiveGoods(ctx, actor, ReceiveInput{
		WarehouseID: warehouseID, ProductID: productID, Quantity: 5, ReceivedOn: "2027-01-05", Note: "初回",
	})

	// Assert
	if err != nil {
		t.Fatalf("入荷できない: %v", err)
	}
	if r1.ID == "" || r1.ReceivedOn != "2027-01-05" || r1.CreatedBy != actorID {
		t.Fatalf("入荷の記録が違う: %+v", r1)
	}
	detail, err := svc.GetStock(ctx, actor, warehouseID, productID)
	if err != nil {
		t.Fatalf("在庫を取得できない: %v", err)
	}
	if detail.OnHand != 5 || detail.Allocated != 0 || detail.Available != 5 {
		t.Fatalf("入荷後の在庫が違う: %+v", detail.Stock)
	}
	if detail.WarehouseCode != "WH-1" || detail.ProductCode != "P-1" || detail.Unit != "個" {
		t.Fatalf("在庫詳細の倉庫・商品の情報が違う: %+v", detail.Stock)
	}

	// Act: さらに 3 個入荷する(同じ在庫行に加算される)。
	if _, err := svc.ReceiveGoods(ctx, actor, ReceiveInput{
		WarehouseID: warehouseID, ProductID: productID, Quantity: 3, ReceivedOn: "2027-01-06",
	}); err != nil {
		t.Fatalf("2 回目の入荷ができない: %v", err)
	}

	// Assert: 在庫行は 1 行のまま、実在庫が 8 になる。
	var stockRows int
	if err := db.Pool().QueryRow(ctx,
		`SELECT count(*) FROM stocks WHERE tenant_id = $1 AND warehouse_id = $2 AND product_id = $3`,
		tenantID, warehouseID, productID,
	).Scan(&stockRows); err != nil {
		t.Fatalf("在庫行を数えられない: %v", err)
	}
	if stockRows != 1 {
		t.Fatalf("在庫行は 1 行のはず: got %d", stockRows)
	}
	detail, err = svc.GetStock(ctx, actor, warehouseID, productID)
	if err != nil {
		t.Fatalf("在庫を取得できない: %v", err)
	}
	if detail.OnHand != 8 {
		t.Fatalf("2 回の入荷で実在庫は 8 のはず: got %d", detail.OnHand)
	}

	// Arrange: 引当済を 2 にする(監査ログの before / after に引当済が入ることも確かめる)。
	if _, err := db.Pool().Exec(ctx, `UPDATE stocks SET allocated = 2 WHERE tenant_id = $1 AND warehouse_id = $2 AND product_id = $3`,
		tenantID, warehouseID, productID); err != nil {
		t.Fatalf("引当済を設定できない: %v", err)
	}

	// Act: 6 に棚卸調整する。
	adj, err := svc.AdjustStock(ctx, actor, AdjustInput{
		WarehouseID: warehouseID, ProductID: productID, OnHandAfter: 6, Reason: "棚卸で 6 個",
	})

	// Assert
	if err != nil {
		t.Fatalf("棚卸調整できない: %v", err)
	}
	if adj.OnHandBefore != 8 || adj.OnHandAfter != 6 || adj.Reason != "棚卸で 6 個" || adj.CreatedBy != actorID {
		t.Fatalf("棚卸調整の記録が違う: %+v", adj)
	}
	detail, err = svc.GetStock(ctx, actor, warehouseID, productID)
	if err != nil {
		t.Fatalf("在庫を取得できない: %v", err)
	}
	if detail.OnHand != 6 {
		t.Fatalf("調整後の実在庫は 6 のはず: got %d", detail.OnHand)
	}

	// Arrange: 引当済を 4 にする。
	if _, err := db.Pool().Exec(ctx, `UPDATE stocks SET allocated = 4 WHERE tenant_id = $1 AND warehouse_id = $2 AND product_id = $3`,
		tenantID, warehouseID, productID); err != nil {
		t.Fatalf("引当済を設定できない: %v", err)
	}

	// Act: 引当済未満の 3 に調整する。
	_, err = svc.AdjustStock(ctx, actor, AdjustInput{
		WarehouseID: warehouseID, ProductID: productID, OnHandAfter: 3, Reason: "減らしすぎ",
	})

	// Assert: 拒否され、在庫も棚卸調整も変わらない。
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "on_hand_after" || ve.Reason != "insufficient" {
		t.Fatalf("引当済未満は ValidationError(on_hand_after, insufficient) のはず: got %v", err)
	}
	detail, err = svc.GetStock(ctx, actor, warehouseID, productID)
	if err != nil {
		t.Fatalf("在庫を取得できない: %v", err)
	}
	if detail.OnHand != 6 || detail.Available != 2 {
		t.Fatalf("拒否された調整で在庫が変わるはずがない: %+v", detail.Stock)
	}

	// Assert: 監査ログに stock.received が 2 件、stock.adjusted が 1 件残り、before / after が入っている。
	var receivedCount, adjustedCount int
	if err := db.Pool().QueryRow(ctx,
		`SELECT
		   count(*) FILTER (WHERE action = 'stock.received'),
		   count(*) FILTER (WHERE action = 'stock.adjusted')
		 FROM audit_logs WHERE tenant_id = $1 AND entity_type = 'stock'`,
		tenantID,
	).Scan(&receivedCount, &adjustedCount); err != nil {
		t.Fatalf("監査ログを数えられない: %v", err)
	}
	if receivedCount != 2 || adjustedCount != 1 {
		t.Fatalf("監査ログの件数が違う: received=%d adjusted=%d", receivedCount, adjustedCount)
	}
	var before, after string
	if err := db.Pool().QueryRow(ctx,
		`SELECT before::text, after::text FROM audit_logs
		 WHERE tenant_id = $1 AND action = 'stock.adjusted' ORDER BY created_at DESC LIMIT 1`,
		tenantID,
	).Scan(&before, &after); err != nil {
		t.Fatalf("監査ログを取得できない: %v", err)
	}
	var beforeMap, afterMap map[string]any
	if err := json.Unmarshal([]byte(before), &beforeMap); err != nil {
		t.Fatalf("before が JSON でない: %v", err)
	}
	if err := json.Unmarshal([]byte(after), &afterMap); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	if beforeMap["on_hand"] != float64(8) || afterMap["on_hand"] != float64(6) || afterMap["allocated"] != float64(2) {
		t.Fatalf("before / after が違う: before=%v after=%v", beforeMap, afterMap)
	}

	// Act: 入荷と棚卸調整の一覧。
	receipts, _, err := svc.ListGoodsReceipts(ctx, actor, ReceiptFilter{WarehouseID: warehouseID})
	if err != nil {
		t.Fatalf("入荷一覧を取得できない: %v", err)
	}
	adjustments, _, err := svc.ListStockAdjustments(ctx, actor, ReceiptFilter{WarehouseID: warehouseID})
	if err != nil {
		t.Fatalf("棚卸調整一覧を取得できない: %v", err)
	}

	// Assert: 新しい順で返る。
	if len(receipts) != 2 || receipts[0].ReceivedOn != "2027-01-06" || receipts[1].ReceivedOn != "2027-01-05" {
		t.Fatalf("入荷一覧が違う: %+v", receipts)
	}
	if len(adjustments) != 1 || adjustments[0].ID != adj.ID {
		t.Fatalf("棚卸調整一覧が違う: %+v", adjustments)
	}
}

func TestPostgresReceiveGoodsRejectsMissingOrDisabledWarehouseAndProduct(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actor := platform.Actor{UserID: createTestActor(t, db, tenantID, platform.RoleAdmin), TenantID: tenantID, Role: platform.RoleAdmin}
	activeWarehouse := createTestWarehouse(t, db, tenantID, "WH-1", "有効倉庫", "active")
	disabledWarehouse := createTestWarehouse(t, db, tenantID, "WH-2", "無効倉庫", "disabled")
	activeProduct := createTestProduct(t, db, tenantID, "P-1", "有効商品", "個", "active")
	disabledProduct := createTestProduct(t, db, tenantID, "P-2", "無効商品", "個", "disabled")

	cases := []struct {
		name        string
		warehouseID string
		productID   string
		field       string
		reason      string
	}{
		{name: "倉庫が存在しない", warehouseID: uuid.NewString(), productID: activeProduct, field: "warehouse_id", reason: "not_found"},
		{name: "倉庫が無効", warehouseID: disabledWarehouse, productID: activeProduct, field: "warehouse_id", reason: "invalid"},
		{name: "商品が存在しない", warehouseID: activeWarehouse, productID: uuid.NewString(), field: "product_id", reason: "not_found"},
		{name: "商品が無効", warehouseID: activeWarehouse, productID: disabledProduct, field: "product_id", reason: "invalid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			_, err := svc.ReceiveGoods(ctx, actor, ReceiveInput{
				WarehouseID: tc.warehouseID, ProductID: tc.productID, Quantity: 1, ReceivedOn: "2027-01-05",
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

	// Act: 棚卸調整でも無効な倉庫・商品は拒否される。
	_, err := svc.AdjustStock(ctx, actor, AdjustInput{
		WarehouseID: disabledWarehouse, ProductID: activeProduct, OnHandAfter: 1, Reason: "棚卸",
	})

	// Assert
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "warehouse_id" || ve.Reason != "invalid" {
		t.Fatalf("無効な倉庫は ValidationError(warehouse_id, invalid) のはず: got %v", err)
	}
}

func TestPostgresConcurrentReceiveGoodsDoesNotDuplicateStock(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actorID := createTestActor(t, db, tenantID, platform.RoleWarehouse)
	actor := platform.Actor{UserID: actorID, TenantID: tenantID, Role: platform.RoleWarehouse}
	warehouseID := createTestWarehouse(t, db, tenantID, "WH-1", "東京倉庫", "active")
	productID := createTestProduct(t, db, tenantID, "P-1", "ボルト", "個", "active")

	const n = 8
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := svc.ReceiveGoods(ctx, actor, ReceiveInput{
				WarehouseID: warehouseID, ProductID: productID, Quantity: 1, ReceivedOn: "2027-01-05",
			})
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)

	// Assert: すべて成功する。
	for err := range errs {
		if err != nil {
			t.Fatalf("同時入荷が失敗した: %v", err)
		}
	}

	// Assert: 在庫行は 1 行で、実在庫の合計が 8 になる。
	var stockRows int
	var onHand int64
	if err := db.Pool().QueryRow(ctx,
		`SELECT count(*), COALESCE(sum(on_hand), 0) FROM stocks
		 WHERE tenant_id = $1 AND warehouse_id = $2 AND product_id = $3`,
		tenantID, warehouseID, productID,
	).Scan(&stockRows, &onHand); err != nil {
		t.Fatalf("在庫行を数えられない: %v", err)
	}
	if stockRows != 1 || onHand != n {
		t.Fatalf("同時入荷でも在庫行は 1 行で合計は %d のはず: rows=%d on_hand=%d", n, stockRows, onHand)
	}
	var receiptRows, auditRows int
	if err := db.Pool().QueryRow(ctx,
		`SELECT (SELECT count(*) FROM goods_receipts WHERE tenant_id = $1),
		        (SELECT count(*) FROM audit_logs WHERE tenant_id = $1 AND action = 'stock.received')`,
		tenantID,
	).Scan(&receiptRows, &auditRows); err != nil {
		t.Fatalf("入荷と監査ログを数えられない: %v", err)
	}
	if receiptRows != n || auditRows != n {
		t.Fatalf("入荷と監査ログはそれぞれ %d 件のはず: receipts=%d audits=%d", n, receiptRows, auditRows)
	}

	// Assert: 一覧でも 1 行だけ返る。
	items, _, err := svc.ListStocks(ctx, actor, StockFilter{})
	if err != nil {
		t.Fatalf("在庫一覧を取得できない: %v", err)
	}
	if len(items) != 1 || items[0].OnHand != n {
		t.Fatalf("在庫一覧が違う: %+v", items)
	}
}

func TestPostgresTenantIsolation(t *testing.T) {
	// Arrange: テナント A と B にそれぞれ倉庫・商品・在庫を作る。
	ctx := context.Background()
	db, store, svc := setupPGTest(t)
	tenantA := uuid.NewString()
	tenantB := uuid.NewString()
	createTestTenant(t, db, tenantA, "テナント A")
	createTestTenant(t, db, tenantB, "テナント B")
	actorA := platform.Actor{UserID: createTestActor(t, db, tenantA, platform.RoleAdmin), TenantID: tenantA, Role: platform.RoleAdmin}
	actorB := platform.Actor{UserID: createTestActor(t, db, tenantB, platform.RoleAdmin), TenantID: tenantB, Role: platform.RoleAdmin}
	warehouseA := createTestWarehouse(t, db, tenantA, "WH-1", "A の倉庫", "active")
	productA := createTestProduct(t, db, tenantA, "P-1", "A の商品", "個", "active")
	warehouseB := createTestWarehouse(t, db, tenantB, "WH-1", "B の倉庫", "active")
	productB := createTestProduct(t, db, tenantB, "P-1", "B の商品", "個", "active")
	if _, err := svc.ReceiveGoods(ctx, actorA, ReceiveInput{WarehouseID: warehouseA, ProductID: productA, Quantity: 5, ReceivedOn: "2027-01-05"}); err != nil {
		t.Fatalf("A の入荷ができない: %v", err)
	}
	if _, err := svc.ReceiveGoods(ctx, actorB, ReceiveInput{WarehouseID: warehouseB, ProductID: productB, Quantity: 7, ReceivedOn: "2027-01-05"}); err != nil {
		t.Fatalf("B の入荷ができない: %v", err)
	}

	// Act & Assert: A から B の在庫は見えない。
	if _, err := svc.GetStock(ctx, actorA, warehouseB, productB); !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの在庫は ErrNotFound のはず: got %v", err)
	}
	if _, err := svc.GetWarehouse(ctx, actorA, warehouseB); !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの倉庫は ErrNotFound のはず: got %v", err)
	}

	// Act: A の一覧。
	stocks, _, err := svc.ListStocks(ctx, actorA, StockFilter{})
	if err != nil {
		t.Fatalf("在庫一覧を取得できない: %v", err)
	}
	receipts, _, err := svc.ListGoodsReceipts(ctx, actorA, ReceiptFilter{})
	if err != nil {
		t.Fatalf("入荷一覧を取得できない: %v", err)
	}

	// Assert: B のデータは含まれない。
	if len(stocks) != 1 || stocks[0].WarehouseID != warehouseA || stocks[0].OnHand != 5 {
		t.Fatalf("A の在庫だけが返るはず: %+v", stocks)
	}
	if len(receipts) != 1 || receipts[0].WarehouseID != warehouseA {
		t.Fatalf("A の入荷だけが返るはず: %+v", receipts)
	}

	// Act & Assert: A から B の倉庫・商品へ入荷はできない。
	_, err = svc.ReceiveGoods(ctx, actorA, ReceiveInput{WarehouseID: warehouseB, ProductID: productB, Quantity: 1, ReceivedOn: "2027-01-05"})
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "warehouse_id" || ve.Reason != "not_found" {
		t.Fatalf("他テナントの倉庫への入荷は ValidationError(warehouse_id, not_found) のはず: got %v", err)
	}
	_, err = store.GetStock(ctx, tenantA, warehouseB, productB)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("Store の他テナントの在庫も ErrNotFound のはず: got %v", err)
	}
}

func TestPostgresListStocksOrdersFiltersAndPaginates(t *testing.T) {
	// Arrange: 倉庫 2、商品 2、在庫 4 行。
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actor := platform.Actor{UserID: createTestActor(t, db, tenantID, platform.RoleSales), TenantID: tenantID, Role: platform.RoleSales}
	warehouse1 := createTestWarehouse(t, db, tenantID, "WH-1", "東京", "active")
	warehouse2 := createTestWarehouse(t, db, tenantID, "WH-2", "大阪", "active")
	product1 := createTestProduct(t, db, tenantID, "P-1", "ボルト", "個", "active")
	product2 := createTestProduct(t, db, tenantID, "P-2", "ナット", "個", "active")
	now := time.Now().UTC()
	rows := []struct {
		warehouseID, productID string
		onHand, allocated      int64
	}{
		{warehouse1, product1, 10, 0},
		{warehouse1, product2, 2, 1},
		{warehouse2, product1, 5, 0},
		{warehouse2, product2, 8, 7},
	}
	for _, r := range rows {
		if _, err := db.Pool().Exec(ctx,
			`INSERT INTO stocks (id, tenant_id, warehouse_id, product_id, on_hand, allocated, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $7)`,
			uuid.NewString(), tenantID, r.warehouseID, r.productID, r.onHand, r.allocated, now,
		); err != nil {
			t.Fatalf("テスト用の在庫を作成できない: %v", err)
		}
	}

	// Act: 1 ページ目(limit 2)。
	first, cursor, err := svc.ListStocks(ctx, actor, StockFilter{Limit: 2})

	// Assert: 倉庫コード ASC、商品コード ASC で返る。
	if err != nil {
		t.Fatalf("在庫一覧を取得できない: %v", err)
	}
	if len(first) != 2 || first[0].WarehouseID != warehouse1 || first[0].ProductID != product1 ||
		first[1].WarehouseID != warehouse1 || first[1].ProductID != product2 {
		t.Fatalf("1 ページ目が違う: %+v", first)
	}
	if first[1].Available != 1 || cursor == "" {
		t.Fatalf("利用可能在庫か nextCursor が違う: %+v cursor=%q", first[1], cursor)
	}

	// Act: 2 ページ目。
	second, cursor, err := svc.ListStocks(ctx, actor, StockFilter{Limit: 2, Cursor: cursor})

	// Assert
	if err != nil {
		t.Fatalf("2 ページ目を取得できない: %v", err)
	}
	if len(second) != 2 || second[0].WarehouseID != warehouse2 || second[0].ProductID != product1 ||
		second[1].WarehouseID != warehouse2 || second[1].ProductID != product2 {
		t.Fatalf("2 ページ目が違う: %+v", second)
	}
	if cursor != "" {
		t.Fatalf("最後のページは nextCursor が空のはず: got %q", cursor)
	}

	// Act: 倉庫で絞る。
	byWarehouse, _, err := svc.ListStocks(ctx, actor, StockFilter{WarehouseID: warehouse2})

	// Assert
	if err != nil {
		t.Fatalf("倉庫で絞れない: %v", err)
	}
	if len(byWarehouse) != 2 || byWarehouse[0].WarehouseID != warehouse2 || byWarehouse[1].WarehouseID != warehouse2 {
		t.Fatalf("倉庫で絞った結果が違う: %+v", byWarehouse)
	}

	// Act: 利用可能在庫が 2 未満で絞る。
	lt := int64(2)
	low, _, err := svc.ListStocks(ctx, actor, StockFilter{AvailableLt: &lt})

	// Assert
	if err != nil {
		t.Fatalf("利用可能在庫で絞れない: %v", err)
	}
	if len(low) != 2 || low[0].ProductID != product2 || low[1].ProductID != product2 {
		t.Fatalf("利用可能在庫で絞った結果が違う: %+v", low)
	}

	// Act: 存在しないカーソル。
	_, _, err = svc.ListStocks(ctx, actor, StockFilter{Cursor: uuid.NewString()})

	// Assert
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("存在しないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}

func TestPostgresGetStockReturnsActiveAllocations(t *testing.T) {
	// Arrange: 有効な引当と解除済の引当を 1 件ずつ作る。
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actorID := createTestActor(t, db, tenantID, platform.RoleSales)
	actor := platform.Actor{UserID: actorID, TenantID: tenantID, Role: platform.RoleSales}
	warehouseID := createTestWarehouse(t, db, tenantID, "WH-1", "東京", "active")
	productID := createTestProduct(t, db, tenantID, "P-1", "ボルト", "個", "active")
	now := time.Now().UTC().Truncate(time.Microsecond)
	if _, err := db.Pool().Exec(ctx,
		`INSERT INTO stocks (id, tenant_id, warehouse_id, product_id, on_hand, allocated, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, 10, 5, $5, $5)`,
		uuid.NewString(), tenantID, warehouseID, productID, now,
	); err != nil {
		t.Fatalf("テスト用の在庫を作成できない: %v", err)
	}
	customerID := uuid.NewString()
	if _, err := db.Pool().Exec(ctx,
		`INSERT INTO customers (id, tenant_id, code, name, closing_day, payment_terms_days, credit_limit, status, created_at, updated_at)
		 VALUES ($1, $2, 'C-1', '取引先', 31, 30, 1000000, 'active', $3, $3)`,
		customerID, tenantID, now,
	); err != nil {
		t.Fatalf("テスト用の取引先を作成できない: %v", err)
	}
	orderID := uuid.NewString()
	if _, err := db.Pool().Exec(ctx,
		`INSERT INTO sales_orders (id, tenant_id, order_no, customer_id, ordered_on, status, created_by, created_at, updated_at)
		 VALUES ($1, $2, 'SO-202701-0001', $3, '2027-01-05', 'confirmed', $4, $5, $5)`,
		orderID, tenantID, customerID, actorID, now,
	); err != nil {
		t.Fatalf("テスト用の受注を作成できない: %v", err)
	}
	lineID := uuid.NewString()
	if _, err := db.Pool().Exec(ctx,
		`INSERT INTO sales_order_lines (id, tenant_id, sales_order_id, line_no, product_id, quantity, unit_price, tax_rate, amount, allocated_quantity, created_at, updated_at)
		 VALUES ($1, $2, $3, 1, $4, 5, 100, 10, 500, 5, $5, $5)`,
		lineID, tenantID, orderID, productID, now,
	); err != nil {
		t.Fatalf("テスト用の受注明細を作成できない: %v", err)
	}
	activeID := uuid.NewString()
	if _, err := db.Pool().Exec(ctx,
		`INSERT INTO stock_allocations (id, tenant_id, sales_order_line_id, warehouse_id, product_id, quantity, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, 5, 'active', $6, $6)`,
		activeID, tenantID, lineID, warehouseID, productID, now,
	); err != nil {
		t.Fatalf("テスト用の引当を作成できない: %v", err)
	}
	if _, err := db.Pool().Exec(ctx,
		`INSERT INTO stock_allocations (id, tenant_id, sales_order_line_id, warehouse_id, product_id, quantity, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, 1, 'released', $6, $6)`,
		uuid.NewString(), tenantID, lineID, warehouseID, productID, now,
	); err != nil {
		t.Fatalf("テスト用の解除済の引当を作成できない: %v", err)
	}

	// Act
	detail, err := svc.GetStock(ctx, actor, warehouseID, productID)

	// Assert: 有効な引当だけが受注番号つきで返る。
	if err != nil {
		t.Fatalf("在庫詳細を取得できない: %v", err)
	}
	if detail.OnHand != 10 || detail.Allocated != 5 || detail.Available != 5 {
		t.Fatalf("在庫の数量が違う: %+v", detail.Stock)
	}
	if len(detail.Allocations) != 1 {
		t.Fatalf("有効な引当が 1 件返るはず: got %+v", detail.Allocations)
	}
	a := detail.Allocations[0]
	if a.ID != activeID || a.SalesOrderID != orderID || a.OrderNo != "SO-202701-0001" || a.Quantity != 5 {
		t.Fatalf("引当の内容が違う: %+v", a)
	}
}

// ptr は値へのポインタを返す。
func ptr[T any](v T) *T {
	return &v
}

func TestPostgresInvalidUUIDHandling(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actorID := createTestActor(t, db, tenantID, platform.RoleAdmin)
	actor := platform.Actor{UserID: actorID, TenantID: tenantID, Role: platform.RoleAdmin}
	warehouseID := createTestWarehouse(t, db, tenantID, "WH-1", "東京", "active")
	productID := createTestProduct(t, db, tenantID, "P-1", "ボルト", "個", "active")

	// Act & Assert: パスの ID が UUID でないときは見つからない扱い。
	if _, err := svc.GetWarehouse(ctx, actor, "abc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない倉庫 ID の取得は ErrNotFound のはず: got %v", err)
	}
	if _, err := svc.UpdateWarehouse(ctx, actor, "abc", UpdateWarehouseInput{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない倉庫 ID の更新は ErrNotFound のはず: got %v", err)
	}
	if _, err := svc.GetStock(ctx, actor, "abc", productID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない倉庫 ID の在庫取得は ErrNotFound のはず: got %v", err)
	}
	if _, err := svc.GetStock(ctx, actor, warehouseID, "abc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない商品 ID の在庫取得は ErrNotFound のはず: got %v", err)
	}

	// Act & Assert: ボディの ID が UUID でないときは検証エラー。
	bodyCases := []struct {
		name   string
		call   func() error
		field  string
		reason string
	}{
		{"入荷の倉庫 ID", func() error {
			_, err := svc.ReceiveGoods(ctx, actor, ReceiveInput{WarehouseID: "abc", ProductID: productID, Quantity: 1, ReceivedOn: "2027-01-05"})
			return err
		}, "warehouse_id", "invalid"},
		{"入荷の商品 ID", func() error {
			_, err := svc.ReceiveGoods(ctx, actor, ReceiveInput{WarehouseID: warehouseID, ProductID: "abc", Quantity: 1, ReceivedOn: "2027-01-05"})
			return err
		}, "product_id", "invalid"},
		{"棚卸調整の倉庫 ID", func() error {
			_, err := svc.AdjustStock(ctx, actor, AdjustInput{WarehouseID: "abc", ProductID: productID, OnHandAfter: 1, Reason: "棚卸"})
			return err
		}, "warehouse_id", "invalid"},
		{"棚卸調整の商品 ID", func() error {
			_, err := svc.AdjustStock(ctx, actor, AdjustInput{WarehouseID: warehouseID, ProductID: "abc", OnHandAfter: 1, Reason: "棚卸"})
			return err
		}, "product_id", "invalid"},
		{"在庫一覧の倉庫フィルタ", func() error {
			_, _, err := svc.ListStocks(ctx, actor, StockFilter{WarehouseID: "abc"})
			return err
		}, "warehouse_id", "invalid"},
		{"在庫一覧の商品フィルタ", func() error {
			_, _, err := svc.ListStocks(ctx, actor, StockFilter{ProductID: "abc"})
			return err
		}, "product_id", "invalid"},
		{"入荷一覧の倉庫フィルタ", func() error {
			_, _, err := svc.ListGoodsReceipts(ctx, actor, ReceiptFilter{WarehouseID: "abc"})
			return err
		}, "warehouse_id", "invalid"},
		{"入荷一覧の商品フィルタ", func() error {
			_, _, err := svc.ListGoodsReceipts(ctx, actor, ReceiptFilter{ProductID: "abc"})
			return err
		}, "product_id", "invalid"},
		{"棚卸調整一覧の倉庫フィルタ", func() error {
			_, _, err := svc.ListStockAdjustments(ctx, actor, ReceiptFilter{WarehouseID: "abc"})
			return err
		}, "warehouse_id", "invalid"},
		{"棚卸調整一覧の商品フィルタ", func() error {
			_, _, err := svc.ListStockAdjustments(ctx, actor, ReceiptFilter{ProductID: "abc"})
			return err
		}, "product_id", "invalid"},
	}
	for _, tc := range bodyCases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			err := tc.call()

			// Assert
			var ve *ValidationError
			if !errors.As(err, &ve) || ve.Field != tc.field || ve.Reason != tc.reason {
				t.Fatalf("ValidationError(%s, %s) のはず: got %v", tc.field, tc.reason, err)
			}
		})
	}

	// Act & Assert: カーソルが UUID でないときは ErrInvalidCursor。
	cursorCases := []struct {
		name string
		call func() error
	}{
		{"倉庫一覧", func() error { _, _, err := svc.ListWarehouses(ctx, actor, ListParams{Cursor: "abc"}); return err }},
		{"在庫一覧", func() error { _, _, err := svc.ListStocks(ctx, actor, StockFilter{Cursor: "abc"}); return err }},
		{"入荷一覧", func() error { _, _, err := svc.ListGoodsReceipts(ctx, actor, ReceiptFilter{Cursor: "abc"}); return err }},
		{"棚卸調整一覧", func() error {
			_, _, err := svc.ListStockAdjustments(ctx, actor, ReceiptFilter{Cursor: "abc"})
			return err
		}},
	}
	for _, tc := range cursorCases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			err := tc.call()

			// Assert
			if !errors.Is(err, platform.ErrInvalidCursor) {
				t.Fatalf("UUID でないカーソルは ErrInvalidCursor のはず: got %v", err)
			}
		})
	}
}
