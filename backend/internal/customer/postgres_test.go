package customer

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
	if _, err := db.Pool().Exec(ctx, `TRUNCATE audit_logs, customer_prices, customers, products, users, tenants CASCADE`); err != nil {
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
// 監査ログの actor_user_id は users への外部キーなので、操作者は users に存在する必要がある。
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

// createTestProduct はテスト用の商品を 1 件登録し、その ID を返す。
func createTestProduct(t *testing.T, db *platform.DB, tenantID, code string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO products (id, tenant_id, code, name, unit, list_price, tax_rate, status, created_at, updated_at)
		 VALUES ($1, $2, $3, '商品', '個', 1000, 10, 'active', $4, $4)`,
		id, tenantID, code, now,
	); err != nil {
		t.Fatalf("テスト用の商品を作成できない: %v", err)
	}
	return id
}

// newTestCustomer はテスト用の Customer を作る。
func newTestCustomer(tenantID, code, name string, at time.Time) Customer {
	return Customer{
		ID:               uuid.NewString(),
		TenantID:         tenantID,
		Code:             code,
		Name:             name,
		BillingAddress:   "東京都千代田区1-1-1",
		ClosingDay:       31,
		PaymentTermsDays: 30,
		CreditLimit:      1000000,
		Status:           StatusActive,
		CreatedAt:        at,
		UpdatedAt:        at,
	}
}

// auditEntry はテスト用の監査ログの entry を作る。
func auditEntry(tenantID, actorID, action, entityID string, at time.Time) audit.Entry {
	return audit.Entry{
		ID: uuid.NewString(), TenantID: tenantID, ActorID: actorID, Action: action,
		EntityType: audit.EntityCustomer, EntityID: entityID, After: []byte(`{}`), CreatedAt: at,
	}
}

func TestPostgresStoreCreateGetAndDuplicateCode(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store, _ := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actorID := createTestActor(t, db, tenantID, "actor@example.com")
	now := time.Now().UTC().Truncate(time.Microsecond)
	c := newTestCustomer(tenantID, "C-001", "株式会社テスト", now)

	// Act: 作成する。
	err := store.Create(ctx, tenantID, c, auditEntry(tenantID, actorID, audit.ActionCustomerCreated, c.ID, now))

	// Assert
	if err != nil {
		t.Fatalf("取引先を作成できない: %v", err)
	}

	// Act: 取得する。
	got, err := store.Get(ctx, tenantID, c.ID)

	// Assert
	if err != nil {
		t.Fatalf("取引先を取得できない: %v", err)
	}
	if got.ID != c.ID || got.Code != "C-001" || got.Name != "株式会社テスト" ||
		got.BillingAddress != c.BillingAddress || got.ClosingDay != 31 ||
		got.PaymentTermsDays != 30 || got.CreditLimit != 1000000 || got.Status != StatusActive {
		t.Fatalf("取得した取引先が違う: %+v", got)
	}
	if len(got.Prices) != 0 {
		t.Fatalf("単価は空のはず: %+v", got.Prices)
	}

	// Assert: 監査ログが残る。
	var action, entityType string
	if err := db.Pool().QueryRow(ctx,
		`SELECT action, entity_type FROM audit_logs WHERE entity_id = $1`, c.ID,
	).Scan(&action, &entityType); err != nil {
		t.Fatalf("監査ログを取得できない: %v", err)
	}
	if action != audit.ActionCustomerCreated || entityType != audit.EntityCustomer {
		t.Fatalf("監査ログが違う: action=%s entity_type=%s", action, entityType)
	}

	// Act: 同じコードでもう 1 件作る。
	dup := newTestCustomer(tenantID, "C-001", "重複", now)
	err = store.Create(ctx, tenantID, dup, auditEntry(tenantID, actorID, audit.ActionCustomerCreated, dup.ID, now))

	// Assert: ErrConflict。監査ログは増えない。
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("同じコードは ErrConflict のはず: got %v", err)
	}
	var n int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM audit_logs`).Scan(&n); err != nil {
		t.Fatalf("監査ログを数えられない: %v", err)
	}
	if n != 1 {
		t.Fatalf("失敗した作成の監査ログは残らないはず: got %d", n)
	}
}

func TestPostgresStoreGetAndUpdateOtherTenantIsNotFound(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store, _ := setupPGTest(t)
	tenantA := uuid.NewString()
	tenantB := uuid.NewString()
	createTestTenant(t, db, tenantA, "テナント A")
	createTestTenant(t, db, tenantB, "テナント B")
	actorA := createTestActor(t, db, tenantA, "actor-a@example.com")
	now := time.Now().UTC().Truncate(time.Microsecond)
	c := newTestCustomer(tenantA, "C-001", "A の取引先", now)
	if err := store.Create(ctx, tenantA, c, auditEntry(tenantA, actorA, audit.ActionCustomerCreated, c.ID, now)); err != nil {
		t.Fatalf("取引先を作成できない: %v", err)
	}

	// Act: テナント B として取得・更新する。
	_, errGet := store.Get(ctx, tenantB, c.ID)
	updated := c
	updated.Name = "乗っ取り"
	updated.UpdatedAt = now.Add(time.Minute)
	errUpdate := store.Update(ctx, tenantB, updated, auditEntry(tenantB, actorA, audit.ActionCustomerUpdated, c.ID, updated.UpdatedAt))

	// Assert: どちらも ErrNotFound。
	if !errors.Is(errGet, ErrNotFound) {
		t.Fatalf("他テナントの ID の取得は ErrNotFound のはず: got %v", errGet)
	}
	if !errors.Is(errUpdate, ErrNotFound) {
		t.Fatalf("他テナントの ID の更新は ErrNotFound のはず: got %v", errUpdate)
	}

	// Assert: 元の内容は変わっていない。
	got, err := store.Get(ctx, tenantA, c.ID)
	if err != nil {
		t.Fatalf("取引先を取得できない: %v", err)
	}
	if got.Name != "A の取引先" {
		t.Fatalf("他テナントの更新で変わってはいけない: %+v", got)
	}
}

func TestPostgresStoreUpdateRecordsAuditAndRejectsDuplicateCode(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store, _ := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actorID := createTestActor(t, db, tenantID, "actor@example.com")
	base := time.Now().UTC().Truncate(time.Microsecond)
	c1 := newTestCustomer(tenantID, "C-001", "変更前", base)
	c2 := newTestCustomer(tenantID, "C-002", "別の取引先", base)
	for _, c := range []Customer{c1, c2} {
		if err := store.Create(ctx, tenantID, c, auditEntry(tenantID, actorID, audit.ActionCustomerCreated, c.ID, base)); err != nil {
			t.Fatalf("取引先を作成できない: %v", err)
		}
	}

	// Act: 更新する。
	updated := c1
	updated.Name = "変更後"
	updated.Status = StatusDisabled
	updated.UpdatedAt = base.Add(time.Minute)
	entry := audit.Entry{
		ID: uuid.NewString(), TenantID: tenantID, ActorID: actorID, Action: audit.ActionCustomerUpdated,
		EntityType: audit.EntityCustomer, EntityID: c1.ID,
		Before:    []byte(`{"name":"変更前","status":"active"}`),
		After:     []byte(`{"name":"変更後","status":"disabled"}`),
		CreatedAt: updated.UpdatedAt,
	}
	if err := store.Update(ctx, tenantID, updated, entry); err != nil {
		t.Fatalf("取引先を更新できない: %v", err)
	}

	// Assert: 更新後の内容が保存される。
	got, err := store.Get(ctx, tenantID, c1.ID)
	if err != nil {
		t.Fatalf("更新後の取引先を取得できない: %v", err)
	}
	if got.Name != "変更後" || got.Status != StatusDisabled {
		t.Fatalf("更新後の内容が違う: %+v", got)
	}

	// Assert: 監査ログが残る。
	var before, after string
	if err := db.Pool().QueryRow(ctx,
		`SELECT before::text, after::text FROM audit_logs WHERE entity_id = $1 AND action = $2`,
		c1.ID, audit.ActionCustomerUpdated,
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
	if beforeMap["name"] != "変更前" || afterMap["name"] != "変更後" {
		t.Fatalf("before / after が違う: before=%v after=%v", beforeMap, afterMap)
	}

	// Act: 別の取引先のコードに変える。
	dup := c2
	dup.Code = "C-001"
	dup.UpdatedAt = base.Add(time.Minute)
	err = store.Update(ctx, tenantID, dup, auditEntry(tenantID, actorID, audit.ActionCustomerUpdated, c2.ID, dup.UpdatedAt))

	// Assert: ErrConflict。
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("同じコードへの更新は ErrConflict のはず: got %v", err)
	}
}

func TestPostgresStoreReplacePrices(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store, _ := setupPGTest(t)
	tenantID := uuid.NewString()
	otherTenant := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	createTestTenant(t, db, otherTenant, "別テナント")
	actorID := createTestActor(t, db, tenantID, "actor@example.com")
	now := time.Now().UTC().Truncate(time.Microsecond)
	c := newTestCustomer(tenantID, "C-001", "取引先", now)
	if err := store.Create(ctx, tenantID, c, auditEntry(tenantID, actorID, audit.ActionCustomerCreated, c.ID, now)); err != nil {
		t.Fatalf("取引先を作成できない: %v", err)
	}
	p1 := createTestProduct(t, db, tenantID, "P-001")
	p2 := createTestProduct(t, db, tenantID, "P-002")

	// Act: 2 件の単価を登録する。
	prices := []CustomerPrice{{ProductID: p2, UnitPrice: 2500}, {ProductID: p1, UnitPrice: 1000}}
	entry := audit.Entry{
		ID: uuid.NewString(), TenantID: tenantID, ActorID: actorID, Action: audit.ActionCustomerPricesUpdated,
		EntityType: audit.EntityCustomer, EntityID: c.ID, After: []byte(`{"items":[]}`), CreatedAt: now,
	}
	if err := store.ReplacePrices(ctx, tenantID, c.ID, prices, entry); err != nil {
		t.Fatalf("単価を登録できない: %v", err)
	}

	// Assert: 単価つきで取得できる。
	got, err := store.Get(ctx, tenantID, c.ID)
	if err != nil {
		t.Fatalf("取引先を取得できない: %v", err)
	}
	if len(got.Prices) != 2 {
		t.Fatalf("単価が 2 件返るはず: %+v", got.Prices)
	}
	priceByProduct := map[string]int64{}
	for _, p := range got.Prices {
		priceByProduct[p.ProductID] = p.UnitPrice
	}
	if priceByProduct[p1] != 1000 || priceByProduct[p2] != 2500 {
		t.Fatalf("登録した単価が違う: %+v", got.Prices)
	}

	// Assert: 監査ログが残る。
	var action, entityType string
	if err := db.Pool().QueryRow(ctx,
		`SELECT action, entity_type FROM audit_logs WHERE entity_id = $1 AND action = $2`,
		c.ID, audit.ActionCustomerPricesUpdated,
	).Scan(&action, &entityType); err != nil {
		t.Fatalf("監査ログを取得できない: %v", err)
	}
	if entityType != audit.EntityCustomer {
		t.Fatalf("監査ログの対象が違う: %s", entityType)
	}

	// Act: 1 件に置き換える。
	entry = auditEntry(tenantID, actorID, audit.ActionCustomerPricesUpdated, c.ID, now)
	if err := store.ReplacePrices(ctx, tenantID, c.ID, []CustomerPrice{{ProductID: p1, UnitPrice: 1100}}, entry); err != nil {
		t.Fatalf("単価を置き換えられない: %v", err)
	}
	got, err = store.Get(ctx, tenantID, c.ID)

	// Assert: 前の単価は消え、置き換えた 1 件だけになる。
	if err != nil {
		t.Fatalf("取引先を取得できない: %v", err)
	}
	if len(got.Prices) != 1 || got.Prices[0] != (CustomerPrice{ProductID: p1, UnitPrice: 1100}) {
		t.Fatalf("置き換えた単価が違う: %+v", got.Prices)
	}

	// Act: 空で全削除する。
	entry = auditEntry(tenantID, actorID, audit.ActionCustomerPricesUpdated, c.ID, now)
	if err := store.ReplacePrices(ctx, tenantID, c.ID, []CustomerPrice{}, entry); err != nil {
		t.Fatalf("単価を全削除できない: %v", err)
	}
	got, err = store.Get(ctx, tenantID, c.ID)

	// Assert
	if err != nil {
		t.Fatalf("取引先を取得できない: %v", err)
	}
	if len(got.Prices) != 0 {
		t.Fatalf("単価が全削除されるはず: %+v", got.Prices)
	}
}

func TestPostgresStoreReplacePricesRejectsMissingCustomerAndProduct(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store, _ := setupPGTest(t)
	tenantID := uuid.NewString()
	otherTenant := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	createTestTenant(t, db, otherTenant, "別テナント")
	actorID := createTestActor(t, db, tenantID, "actor@example.com")
	now := time.Now().UTC().Truncate(time.Microsecond)
	c := newTestCustomer(tenantID, "C-001", "取引先", now)
	if err := store.Create(ctx, tenantID, c, auditEntry(tenantID, actorID, audit.ActionCustomerCreated, c.ID, now)); err != nil {
		t.Fatalf("取引先を作成できない: %v", err)
	}
	p1 := createTestProduct(t, db, tenantID, "P-001")
	entry := auditEntry(tenantID, actorID, audit.ActionCustomerPricesUpdated, c.ID, now)

	// Act: 存在しない取引先。
	err := store.ReplacePrices(ctx, tenantID, uuid.NewString(), []CustomerPrice{{ProductID: p1, UnitPrice: 100}}, entry)

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("存在しない取引先は ErrNotFound のはず: got %v", err)
	}

	// Act: 他テナントの取引先。
	err = store.ReplacePrices(ctx, otherTenant, c.ID, []CustomerPrice{{ProductID: p1, UnitPrice: 100}}, entry)

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの取引先は ErrNotFound のはず: got %v", err)
	}

	// Act: 存在しない商品 ID(外部キー違反)。先に登録済みの単価があってもロールバックされる。
	entry = auditEntry(tenantID, actorID, audit.ActionCustomerPricesUpdated, c.ID, now)
	if err := store.ReplacePrices(ctx, tenantID, c.ID, []CustomerPrice{{ProductID: p1, UnitPrice: 100}}, entry); err != nil {
		t.Fatalf("単価を登録できない: %v", err)
	}
	err = store.ReplacePrices(ctx, tenantID, c.ID, []CustomerPrice{
		{ProductID: p1, UnitPrice: 200},
		{ProductID: uuid.NewString(), UnitPrice: 300},
	}, entry)

	// Assert: ValidationError{product_id, not_found}。
	var ve *platform.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("存在しない商品は ValidationError のはず: got %v", err)
	}
	if ve.Field != "product_id" || ve.Reason != "not_found" {
		t.Fatalf("項目と理由が違う: got=%+v", ve)
	}

	// Assert: 単価は置き換え前のまま。
	got, err := store.Get(ctx, tenantID, c.ID)
	if err != nil {
		t.Fatalf("取引先を取得できない: %v", err)
	}
	if len(got.Prices) != 1 || got.Prices[0] != (CustomerPrice{ProductID: p1, UnitPrice: 100}) {
		t.Fatalf("失敗した置き換えで単価が変わってはいけない: %+v", got.Prices)
	}
}

func TestPostgresStoreListOrdersPaginatesAndSeparatesTenants(t *testing.T) {
	// Arrange: テナント A に 5 件、テナント B に 1 件を作る。
	ctx := context.Background()
	db, store, _ := setupPGTest(t)
	tenantA := uuid.NewString()
	tenantB := uuid.NewString()
	createTestTenant(t, db, tenantA, "テナント A")
	createTestTenant(t, db, tenantB, "テナント B")
	actorA := createTestActor(t, db, tenantA, "actor-a@example.com")
	actorB := createTestActor(t, db, tenantB, "actor-b@example.com")
	base := time.Now().UTC().Truncate(time.Microsecond)
	created := make([]Customer, 0, 5)
	for i := 0; i < 5; i++ {
		c := newTestCustomer(tenantA, "A-00"+string(rune('1'+i)), "A の取引先", base.Add(time.Duration(i)*time.Second))
		if err := store.Create(ctx, tenantA, c, auditEntry(tenantA, actorA, audit.ActionCustomerCreated, c.ID, c.CreatedAt)); err != nil {
			t.Fatalf("取引先を作成できない: %v", err)
		}
		created = append(created, c)
	}
	cB := newTestCustomer(tenantB, "B-001", "B の取引先", base)
	if err := store.Create(ctx, tenantB, cB, auditEntry(tenantB, actorB, audit.ActionCustomerCreated, cB.ID, base)); err != nil {
		t.Fatalf("取引先を作成できない: %v", err)
	}

	// Act: 1 ページ目(limit 2)
	first, cursor, err := store.List(ctx, tenantA, ListParams{Limit: 2})

	// Assert: 作成日時の昇順で返り、テナント B は含まれない。
	if err != nil {
		t.Fatalf("1 ページ目を取得できない: %v", err)
	}
	if len(first) != 2 || first[0].ID != created[0].ID || first[1].ID != created[1].ID {
		t.Fatalf("1 ページ目が違う: %+v", first)
	}
	if cursor != created[1].ID {
		t.Fatalf("nextCursor はページの最後の ID のはず: got %q", cursor)
	}

	// Act: 2 ページ目
	second, cursor, err := store.List(ctx, tenantA, ListParams{Limit: 2, Cursor: cursor})

	// Assert
	if err != nil {
		t.Fatalf("2 ページ目を取得できない: %v", err)
	}
	if len(second) != 2 || second[0].ID != created[2].ID || second[1].ID != created[3].ID {
		t.Fatalf("2 ページ目が違う: %+v", second)
	}
	if cursor != created[3].ID {
		t.Fatalf("nextCursor は 4 件目の ID のはず: got %q", cursor)
	}

	// Act: 3 ページ目
	third, cursor, err := store.List(ctx, tenantA, ListParams{Limit: 2, Cursor: cursor})

	// Assert
	if err != nil {
		t.Fatalf("3 ページ目を取得できない: %v", err)
	}
	if len(third) != 1 || third[0].ID != created[4].ID {
		t.Fatalf("3 ページ目が違う: %+v", third)
	}
	if cursor != "" {
		t.Fatalf("最後のページは nextCursor が空のはず: got %q", cursor)
	}

	// Act: 存在しないカーソル
	_, _, err = store.List(ctx, tenantA, ListParams{Cursor: uuid.NewString()})

	// Assert
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("存在しないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}

func TestServiceWithPostgresStoreCreateUpdatePutPrices(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actor := platform.Actor{UserID: createTestActor(t, db, tenantID, "actor@example.com"), TenantID: tenantID, Role: platform.RoleSales}
	productID := createTestProduct(t, db, tenantID, "P-001")

	// Act: 作成する。
	created, err := svc.Create(ctx, actor, validCreateInput())

	// Assert
	if err != nil {
		t.Fatalf("取引先を作成できない: %v", err)
	}
	if created.TenantID != tenantID || created.Code != "C-001" || created.Status != StatusActive {
		t.Fatalf("作成した取引先が違う: %+v", created)
	}

	// Act: 更新する。
	updated, err := svc.Update(ctx, actor, created.ID, UpdateInput{Name: ptr("変更後")})

	// Assert
	if err != nil {
		t.Fatalf("取引先を更新できない: %v", err)
	}
	if updated.Name != "変更後" {
		t.Fatalf("名前が変わるはず: got %q", updated.Name)
	}

	// Act: 単価を登録する。
	prices, err := svc.PutPrices(ctx, actor, created.ID, []PriceInput{{ProductID: productID, UnitPrice: 1500}})

	// Assert
	if err != nil {
		t.Fatalf("単価を登録できない: %v", err)
	}
	if len(prices) != 1 || prices[0].UnitPrice != 1500 {
		t.Fatalf("登録した単価が違う: %+v", prices)
	}

	// Assert: 取得すると単価が付いてくる。
	got, err := svc.Get(ctx, actor, created.ID)
	if err != nil {
		t.Fatalf("取引先を取得できない: %v", err)
	}
	if len(got.Prices) != 1 || got.Prices[0] != (CustomerPrice{ProductID: productID, UnitPrice: 1500}) {
		t.Fatalf("取得した単価が違う: %+v", got.Prices)
	}

	// Assert: 監査ログに customer.created, customer.updated, customer_prices.updated が残る。
	auditStore := audit.NewPostgresStore(db)
	entries, _, err := auditStore.List(ctx, tenantID, audit.Filter{EntityType: audit.EntityCustomer, EntityID: created.ID})
	if err != nil {
		t.Fatalf("監査ログを取得できない: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("監査ログが 3 件残るはず: got %d", len(entries))
	}
	wantActions := map[string]bool{
		audit.ActionCustomerCreated:       true,
		audit.ActionCustomerUpdated:       true,
		audit.ActionCustomerPricesUpdated: true,
	}
	for _, e := range entries {
		if !wantActions[e.Action] {
			t.Fatalf("想定外の監査ログの操作: %s", e.Action)
		}
		delete(wantActions, e.Action)
	}
	if len(wantActions) != 0 {
		t.Fatalf("監査ログが足りない: %v", wantActions)
	}
}

func TestServiceWithPostgresStoreOtherTenantIsNotFound(t *testing.T) {
	// Arrange: テナント B の取引先を、テナント A の操作者で操作する。
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantA := uuid.NewString()
	tenantB := uuid.NewString()
	createTestTenant(t, db, tenantA, "テナント A")
	createTestTenant(t, db, tenantB, "テナント B")
	actorA := platform.Actor{UserID: createTestActor(t, db, tenantA, "actor-a@example.com"), TenantID: tenantA, Role: platform.RoleAdmin}
	actorB := platform.Actor{UserID: createTestActor(t, db, tenantB, "actor-b@example.com"), TenantID: tenantB, Role: platform.RoleAdmin}
	in := validCreateInput()
	created, err := svc.Create(ctx, actorB, in)
	if err != nil {
		t.Fatalf("取引先を作成できない: %v", err)
	}
	productID := createTestProduct(t, db, tenantB, "P-001")

	// Act: 取得・更新・単価更新。
	_, errGet := svc.Get(ctx, actorA, created.ID)
	_, errUpdate := svc.Update(ctx, actorA, created.ID, UpdateInput{Name: ptr("乗っ取り")})
	_, errPrices := svc.PutPrices(ctx, actorA, created.ID, []PriceInput{{ProductID: productID, UnitPrice: 1}})

	// Assert: すべて ErrNotFound。
	if !errors.Is(errGet, ErrNotFound) {
		t.Fatalf("他テナントの取得は ErrNotFound のはず: got %v", errGet)
	}
	if !errors.Is(errUpdate, ErrNotFound) {
		t.Fatalf("他テナントの更新は ErrNotFound のはず: got %v", errUpdate)
	}
	if !errors.Is(errPrices, ErrNotFound) {
		t.Fatalf("他テナントの単価更新は ErrNotFound のはず: got %v", errPrices)
	}
}

func TestPostgresInvalidUUIDHandling(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actorID := createTestActor(t, db, tenantID, "actor@example.com")
	actor := platform.Actor{UserID: actorID, TenantID: tenantID, Role: platform.RoleAdmin}
	productID := createTestProduct(t, db, tenantID, "P-001")
	created, err := svc.Create(ctx, actor, CreateInput{
		Code: "C-001", Name: "取引先", ClosingDay: 31, PaymentTermsDays: 30, CreditLimit: 0,
	})
	if err != nil {
		t.Fatalf("取引先を作成できない: %v", err)
	}

	// Act & Assert: パスの ID が UUID でないときは見つからない扱い。
	if _, err := svc.Get(ctx, actor, "abc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない ID の取得は ErrNotFound のはず: got %v", err)
	}
	if _, err := svc.Update(ctx, actor, "abc", UpdateInput{}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない ID の更新は ErrNotFound のはず: got %v", err)
	}
	if _, err := svc.PutPrices(ctx, actor, "abc", []PriceInput{{ProductID: productID, UnitPrice: 100}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない取引先 ID の単価更新は ErrNotFound のはず: got %v", err)
	}

	// Act & Assert: ボディの商品 ID が UUID でないときは検証エラー。
	_, err = svc.PutPrices(ctx, actor, created.ID, []PriceInput{{ProductID: "abc", UnitPrice: 100}})
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "product_id" || ve.Reason != "invalid" {
		t.Fatalf("UUID でない商品 ID は ValidationError(product_id, invalid) のはず: got %v", err)
	}

	// Act & Assert: カーソルが UUID でないときは ErrInvalidCursor。
	if _, _, err := svc.List(ctx, actor, ListParams{Cursor: "abc"}); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("UUID でないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}
