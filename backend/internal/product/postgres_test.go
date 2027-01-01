package product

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
	if _, err := db.Pool().Exec(ctx, `TRUNCATE audit_logs, users, tenants CASCADE`); err != nil {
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

// newTestProduct はテスト用の Product を作る。
func newTestProduct(tenantID, code, name string, at time.Time) Product {
	return Product{
		ID:        uuid.NewString(),
		TenantID:  tenantID,
		Code:      code,
		Name:      name,
		Unit:      "個",
		ListPrice: 1000,
		TaxRate:   10,
		Status:    StatusActive,
		CreatedAt: at,
		UpdatedAt: at,
	}
}

func TestPostgresStoreCreateGetAndList(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store, _ := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	now := time.Now().UTC().Truncate(time.Microsecond)
	p := newTestProduct(tenantID, "SKU-001", "商品 A", now)
	if err := store.Create(ctx, tenantID, p, audit.Entry{
		ID: uuid.NewString(), TenantID: tenantID, Action: audit.ActionProductCreated,
		EntityType: audit.EntityProduct, EntityID: p.ID, After: []byte(`{"code":"SKU-001"}`), CreatedAt: now,
	}); err != nil {
		t.Fatalf("商品を作成できない: %v", err)
	}

	// Act
	got, err := store.Get(ctx, tenantID, p.ID)

	// Assert
	if err != nil {
		t.Fatalf("ID で商品を取得できない: %v", err)
	}
	if got.ID != p.ID || got.Code != "SKU-001" || got.Name != "商品 A" || got.Unit != "個" ||
		got.ListPrice != 1000 || got.TaxRate != 10 || got.Status != StatusActive {
		t.Fatalf("取得した商品が違う: %+v", got)
	}

	// Act: 存在しない ID
	_, err = store.Get(ctx, tenantID, uuid.NewString())

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("存在しない ID は ErrNotFound のはず: got %v", err)
	}
}

func TestPostgresStoreCreateDuplicateCodeIsConflict(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store, _ := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	now := time.Now().UTC()
	p1 := newTestProduct(tenantID, "DUP", "先着", now)
	if err := store.Create(ctx, tenantID, p1, audit.Entry{ID: uuid.NewString(), Action: audit.ActionProductCreated, EntityType: audit.EntityProduct, EntityID: p1.ID, CreatedAt: now}); err != nil {
		t.Fatalf("1 件目の商品を作成できない: %v", err)
	}
	p2 := newTestProduct(tenantID, "DUP", "後着", now)

	// Act
	err := store.Create(ctx, tenantID, p2, audit.Entry{ID: uuid.NewString(), Action: audit.ActionProductCreated, EntityType: audit.EntityProduct, EntityID: p2.ID, CreatedAt: now})

	// Assert: 同じコードは ErrConflict。監査ログは残らない。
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

func TestPostgresStoreListOrdersAndPaginates(t *testing.T) {
	// Arrange: 5 件を作成する。時刻は作成順に進める。
	ctx := context.Background()
	db, store, _ := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	base := time.Now().UTC().Truncate(time.Microsecond)
	created := make([]Product, 0, 5)
	for i := 0; i < 5; i++ {
		p := newTestProduct(tenantID, "SKU-"+string(rune('a'+i)), "商品", base.Add(time.Duration(i)*time.Second))
		if err := store.Create(ctx, tenantID, p, audit.Entry{ID: uuid.NewString(), Action: audit.ActionProductCreated, EntityType: audit.EntityProduct, EntityID: p.ID, CreatedAt: p.CreatedAt}); err != nil {
			t.Fatalf("商品を作成できない: %v", err)
		}
		created = append(created, p)
	}

	// Act: 1 ページ目(limit 2)
	first, cursor, err := store.List(ctx, tenantID, ListParams{Limit: 2})

	// Assert: 作成日時の昇順で返る。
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
	second, cursor, err := store.List(ctx, tenantID, ListParams{Limit: 2, Cursor: cursor})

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
	third, cursor, err := store.List(ctx, tenantID, ListParams{Limit: 2, Cursor: cursor})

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
	_, _, err = store.List(ctx, tenantID, ListParams{Cursor: uuid.NewString()})

	// Assert
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("存在しないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}

func TestPostgresStoreSeparatesTenants(t *testing.T) {
	// Arrange: テナント A と B にそれぞれ商品を作る。
	ctx := context.Background()
	db, store, _ := setupPGTest(t)
	tenantA := uuid.NewString()
	tenantB := uuid.NewString()
	createTestTenant(t, db, tenantA, "テナント A")
	createTestTenant(t, db, tenantB, "テナント B")
	now := time.Now().UTC().Truncate(time.Microsecond)
	pA := newTestProduct(tenantA, "SKU-001", "A の商品", now)
	pB := newTestProduct(tenantB, "SKU-001", "B の商品", now)
	for _, item := range []struct {
		tenantID string
		p        Product
	}{{tenantA, pA}, {tenantB, pB}} {
		if err := store.Create(ctx, item.tenantID, item.p, audit.Entry{ID: uuid.NewString(), Action: audit.ActionProductCreated, EntityType: audit.EntityProduct, EntityID: item.p.ID, CreatedAt: now}); err != nil {
			t.Fatalf("商品を作成できない: %v", err)
		}
	}

	// Act: テナント A の一覧
	items, _, err := store.List(ctx, tenantA, ListParams{})

	// Assert: テナント B の商品は含まれない。
	if err != nil {
		t.Fatalf("一覧を取得できない: %v", err)
	}
	if len(items) != 1 || items[0].ID != pA.ID {
		t.Fatalf("テナント A の商品だけが返るはず: %+v", items)
	}

	// Act: テナント A のコンテキストでテナント B の商品を取る。
	_, errGet := store.Get(ctx, tenantA, pB.ID)

	// Assert: 他テナントの ID は ErrNotFound。
	if !errors.Is(errGet, ErrNotFound) {
		t.Fatalf("他テナントの ID は ErrNotFound のはず: got %v", errGet)
	}
}

func TestPostgresStoreUpdateRecordsAuditAndRejectsOtherTenant(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store, _ := setupPGTest(t)
	tenantA := uuid.NewString()
	tenantB := uuid.NewString()
	createTestTenant(t, db, tenantA, "テナント A")
	createTestTenant(t, db, tenantB, "テナント B")
	actorID := createTestActor(t, db, tenantA, "actor-a@example.com")
	base := time.Now().UTC().Truncate(time.Microsecond)
	p := newTestProduct(tenantA, "SKU-001", "変更前", base)
	if err := store.Create(ctx, tenantA, p, audit.Entry{ID: uuid.NewString(), Action: audit.ActionProductCreated, EntityType: audit.EntityProduct, EntityID: p.ID, CreatedAt: base}); err != nil {
		t.Fatalf("商品を作成できない: %v", err)
	}

	// Act: 更新する。
	updated := p
	updated.Name = "変更後"
	updated.ListPrice = 2500
	updated.TaxRate = 8
	updated.UpdatedAt = base.Add(time.Minute)
	entry := audit.Entry{
		ID: uuid.NewString(), ActorID: actorID, Action: audit.ActionProductUpdated,
		EntityType: audit.EntityProduct, EntityID: p.ID,
		Before:    []byte(`{"name":"変更前","list_price":1000,"tax_rate":10}`),
		After:     []byte(`{"name":"変更後","list_price":2500,"tax_rate":8}`),
		CreatedAt: updated.UpdatedAt,
	}
	if err := store.Update(ctx, tenantA, updated, entry); err != nil {
		t.Fatalf("商品を更新できない: %v", err)
	}

	// Assert: 更新後の内容が保存される。
	got, err := store.Get(ctx, tenantA, p.ID)
	if err != nil {
		t.Fatalf("更新後の商品を取得できない: %v", err)
	}
	if got.Name != "変更後" || got.ListPrice != 2500 || got.TaxRate != 8 {
		t.Fatalf("更新後の内容が違う: %+v", got)
	}

	// Assert: 監査ログが同じトランザクションで残る。
	var action, before, after string
	if err := db.Pool().QueryRow(ctx,
		`SELECT action, before::text, after::text FROM audit_logs WHERE entity_id = $1 AND action = $2`,
		p.ID, audit.ActionProductUpdated,
	).Scan(&action, &before, &after); err != nil {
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

	// Act: 別テナントとして更新する(同じ ID でもテナントが違う)。
	err = store.Update(ctx, tenantB, updated, audit.Entry{
		ID: uuid.NewString(), Action: audit.ActionProductUpdated, EntityType: audit.EntityProduct, EntityID: p.ID,
	})

	// Assert: 他テナントの ID は ErrNotFound。
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの ID の更新は ErrNotFound のはず: got %v", err)
	}
}

func TestPostgresStoreUpdateDuplicateCodeIsConflict(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store, _ := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	base := time.Now().UTC().Truncate(time.Microsecond)
	p1 := newTestProduct(tenantID, "SKU-001", "1", base)
	p2 := newTestProduct(tenantID, "SKU-002", "2", base.Add(time.Second))
	for _, p := range []Product{p1, p2} {
		if err := store.Create(ctx, tenantID, p, audit.Entry{ID: uuid.NewString(), Action: audit.ActionProductCreated, EntityType: audit.EntityProduct, EntityID: p.ID, CreatedAt: p.CreatedAt}); err != nil {
			t.Fatalf("商品を作成できない: %v", err)
		}
	}

	// Act: p2 のコードを p1 と同じにする。
	p2.Code = "SKU-001"
	p2.UpdatedAt = base.Add(time.Minute)
	err := store.Update(ctx, tenantID, p2, audit.Entry{
		ID: uuid.NewString(), Action: audit.ActionProductUpdated, EntityType: audit.EntityProduct, EntityID: p2.ID,
	})

	// Assert
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("同じコードへの更新は ErrConflict のはず: got %v", err)
	}
}

func TestServiceWithPostgresStoreCreateAndUpdate(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actor := platform.Actor{UserID: createTestActor(t, db, tenantID, "actor@example.com"), TenantID: tenantID, Role: platform.RoleAdmin}

	// Act: 商品を登録する。
	created, err := svc.Create(ctx, actor, CreateInput{
		Code:      "SKU-001",
		Name:      "商品 A",
		Unit:      "個",
		ListPrice: 1000,
		TaxRate:   10,
	})

	// Assert
	if err != nil {
		t.Fatalf("商品を登録できない: %v", err)
	}
	if created.TenantID != tenantID || created.Code != "SKU-001" {
		t.Fatalf("登録した商品が違う: %+v", created)
	}

	// Act: 更新する。
	updated, err := svc.Update(ctx, actor, created.ID, UpdateInput{ListPrice: ptr(int64(1200))})

	// Assert
	if err != nil {
		t.Fatalf("商品を更新できない: %v", err)
	}
	if updated.ListPrice != 1200 {
		t.Fatalf("標準単価が変わるはず: got %d", updated.ListPrice)
	}

	// Assert: 監査ログに product.created と product.updated が残る。
	auditStore := audit.NewPostgresStore(db)
	entries, _, err := auditStore.List(ctx, tenantID, audit.Filter{EntityType: audit.EntityProduct, EntityID: created.ID})
	if err != nil {
		t.Fatalf("監査ログを取得できない: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("監査ログが 2 件残るはず: got %d", len(entries))
	}
	if entries[0].Action != audit.ActionProductUpdated || entries[1].Action != audit.ActionProductCreated {
		t.Fatalf("監査ログの操作が違う: %+v", entries)
	}
}

func TestServiceWithPostgresStoreOtherTenantIsNotFound(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantA := uuid.NewString()
	tenantB := uuid.NewString()
	createTestTenant(t, db, tenantA, "テナント A")
	createTestTenant(t, db, tenantB, "テナント B")
	actorA := platform.Actor{UserID: createTestActor(t, db, tenantA, "actor-a@example.com"), TenantID: tenantA, Role: platform.RoleAdmin}
	actorB := platform.Actor{UserID: createTestActor(t, db, tenantB, "actor-b@example.com"), TenantID: tenantB, Role: platform.RoleAdmin}
	created, err := svc.Create(ctx, actorB, CreateInput{Code: "SKU-001", Name: "B の商品", Unit: "個", ListPrice: 1000, TaxRate: 10})
	if err != nil {
		t.Fatalf("商品を登録できない: %v", err)
	}

	// Act: テナント A の管理者がテナント B の商品を取得・更新する。
	_, errGet := svc.Get(ctx, actorA, created.ID)
	_, errUpdate := svc.Update(ctx, actorA, created.ID, UpdateInput{Name: ptr("乗っ取り")})

	// Assert
	if !errors.Is(errGet, ErrNotFound) {
		t.Fatalf("他テナントの商品の取得は ErrNotFound のはず: got %v", errGet)
	}
	if !errors.Is(errUpdate, ErrNotFound) {
		t.Fatalf("他テナントの商品の更新は ErrNotFound のはず: got %v", errUpdate)
	}
}

func TestServiceWithPostgresStoreDuplicateCodeIsConflict(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actor := platform.Actor{UserID: createTestActor(t, db, tenantID, "actor@example.com"), TenantID: tenantID, Role: platform.RoleAdmin}
	if _, err := svc.Create(ctx, actor, CreateInput{Code: "SKU-001", Name: "先着", Unit: "個", ListPrice: 1000, TaxRate: 10}); err != nil {
		t.Fatalf("商品を登録できない: %v", err)
	}

	// Act
	_, err := svc.Create(ctx, actor, CreateInput{Code: "SKU-001", Name: "後着", Unit: "個", ListPrice: 1000, TaxRate: 10})

	// Assert
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("同じコードは ErrConflict のはず: got %v", err)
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
	created, err := svc.Create(ctx, actor, CreateInput{Code: "SKU-1", Name: "商品", Unit: "個", ListPrice: 100, TaxRate: 10})
	if err != nil {
		t.Fatalf("商品を作成できない: %v", err)
	}

	// Act & Assert: パスの ID が UUID でないときは見つからない扱い。
	if _, err := svc.Get(ctx, actor, "abc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない ID の取得は ErrNotFound のはず: got %v", err)
	}
	name := "変更"
	if _, err := svc.Update(ctx, actor, "abc", UpdateInput{Name: &name}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない ID の更新は ErrNotFound のはず: got %v", err)
	}
	if created.ID == "" {
		t.Fatal("商品 ID が空")
	}

	// Act & Assert: カーソルが UUID でないときは ErrInvalidCursor。
	if _, _, err := svc.List(ctx, actor, ListParams{Cursor: "abc"}); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("UUID でないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}
