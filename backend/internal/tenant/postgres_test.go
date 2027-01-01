package tenant

import (
	"context"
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
	if _, err := db.Pool().Exec(ctx, `TRUNCATE audit_logs, users, tenants CASCADE`); err != nil {
		t.Fatalf("テーブルを空にできない: %v", err)
	}
	return db, NewPostgresStore(db)
}

func TestPostgresStoreAny(t *testing.T) {
	// Arrange
	ctx := context.Background()
	_, store := setupPGTest(t)

	// Act: 空のとき
	empty, err := store.Any(ctx)
	if err != nil {
		t.Fatalf("有無を確認できない: %v", err)
	}

	// Assert
	if empty {
		t.Fatal("空のときは false のはず")
	}

	// Act: 1 件作ったとき
	now := time.Now().UTC().Truncate(time.Microsecond)
	tn := Tenant{ID: uuid.NewString(), Name: "テスト商事", Status: StatusActive, CreatedAt: now, UpdatedAt: now}
	if err := store.Create(ctx, tn, audit.Entry{
		ID: uuid.NewString(), Action: audit.ActionTenantCreated, EntityType: audit.EntityTenant, EntityID: tn.ID,
		After: []byte(`{"name":"テスト商事","status":"active"}`), CreatedAt: now,
	}); err != nil {
		t.Fatalf("テナントを作成できない: %v", err)
	}
	got, err := store.Any(ctx)

	// Assert
	if err != nil {
		t.Fatalf("有無を確認できない: %v", err)
	}
	if !got {
		t.Fatal("1 件あるときは true のはず")
	}
}

func TestPostgresStoreCreateAndGetByID(t *testing.T) {
	// Arrange
	ctx := context.Background()
	_, store := setupPGTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	tn := Tenant{ID: uuid.NewString(), Name: "テスト商事", Status: StatusActive, CreatedAt: now, UpdatedAt: now}
	entry := audit.Entry{
		ID: uuid.NewString(), Action: audit.ActionTenantCreated, EntityType: audit.EntityTenant, EntityID: tn.ID,
		After: []byte(`{"name":"テスト商事","status":"active"}`), CreatedAt: now,
	}

	// Act
	if err := store.Create(ctx, tn, entry); err != nil {
		t.Fatalf("テナントを作成できない: %v", err)
	}
	got, err := store.GetByID(ctx, tn.ID)

	// Assert: 作成した内容が返る。
	if err != nil {
		t.Fatalf("テナントを取得できない: %v", err)
	}
	if got.ID != tn.ID || got.Name != tn.Name || got.Status != tn.Status {
		t.Fatalf("取得したテナントが違う: got=%+v want=%+v", got, tn)
	}
	if !got.CreatedAt.Equal(tn.CreatedAt) || !got.UpdatedAt.Equal(tn.UpdatedAt) {
		t.Fatalf("日時が一致するはず: got=%+v want=%+v", got, tn)
	}
}

func TestPostgresStoreCreateRecordsAuditLog(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store := setupPGTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	tn := Tenant{ID: uuid.NewString(), Name: "テスト商事", Status: StatusActive, CreatedAt: now, UpdatedAt: now}
	// entry の TenantID は空のまま渡し、テナントの ID で記録されることを確かめる。
	entry := audit.Entry{
		ID: uuid.NewString(), Action: audit.ActionTenantCreated, EntityType: audit.EntityTenant, EntityID: tn.ID,
		After: []byte(`{"name":"テスト商事","status":"active"}`), CreatedAt: now,
	}

	// Act
	if err := store.Create(ctx, tn, entry); err != nil {
		t.Fatalf("テナントを作成できない: %v", err)
	}

	// Assert: 監査ログが同じトランザクションで記録される。
	auditStore := audit.NewPostgresStore(db)
	entries, _, err := auditStore.List(ctx, tn.ID, audit.Filter{})
	if err != nil {
		t.Fatalf("監査ログを取得できない: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("監査ログが 1 件記録されるはず: got %d", len(entries))
	}
	if entries[0].ID != entry.ID || entries[0].Action != audit.ActionTenantCreated || entries[0].EntityID != tn.ID {
		t.Fatalf("記録された監査ログが違う: %+v", entries[0])
	}
	if entries[0].ActorID != "" {
		t.Fatalf("操作者がいない監査ログは actor が空のはず: got %q", entries[0].ActorID)
	}
}

func TestPostgresStoreCreateRollsBackWhenAuditFails(t *testing.T) {
	// Arrange: 監査ログの ID が重複して INSERT が失敗するようにする。
	ctx := context.Background()
	_, store := setupPGTest(t)
	now := time.Now().UTC().Truncate(time.Microsecond)
	first := Tenant{ID: uuid.NewString(), Name: "先着", Status: StatusActive, CreatedAt: now, UpdatedAt: now}
	duplicateAuditID := uuid.NewString()
	if err := store.Create(ctx, first, audit.Entry{
		ID: duplicateAuditID, Action: audit.ActionTenantCreated, EntityType: audit.EntityTenant, EntityID: first.ID, CreatedAt: now,
	}); err != nil {
		t.Fatalf("1 件目のテナントを作成できない: %v", err)
	}
	second := Tenant{ID: uuid.NewString(), Name: "後着", Status: StatusActive, CreatedAt: now, UpdatedAt: now}

	// Act: 同じ監査ログ ID で 2 件目を作る。
	err := store.Create(ctx, second, audit.Entry{
		ID: duplicateAuditID, Action: audit.ActionTenantCreated, EntityType: audit.EntityTenant, EntityID: second.ID, CreatedAt: now,
	})

	// Assert: エラーになり、テナントは残らない。
	if err == nil {
		t.Fatal("監査ログの書き込みに失敗したらエラーになるはず")
	}
	if _, err := store.GetByID(ctx, second.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ロールバックされてテナントは残らないはず: got %v", err)
	}
}

func TestPostgresStoreGetByIDNotFound(t *testing.T) {
	// Arrange
	_, store := setupPGTest(t)

	// Act
	_, err := store.GetByID(context.Background(), uuid.NewString())

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("存在しないテナントは ErrNotFound のはず: got %v", err)
	}
}
