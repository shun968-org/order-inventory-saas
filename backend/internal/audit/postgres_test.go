package audit

import (
	"context"
	"errors"
	"os"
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

// createTestUser はテスト用のユーザーを 1 件登録する。
func createTestUser(t *testing.T, db *platform.DB, tenantID, email string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO users (id, tenant_id, email, display_name, role, status, created_at, updated_at)
		 VALUES ($1, $2, $3, '利用者', 'admin', 'active', $4, $4)`,
		id, tenantID, email, now,
	); err != nil {
		t.Fatalf("テスト用ユーザーを作成できない: %v", err)
	}
	return id
}

// insertEntry はテナントのトランザクションで監査ログを 1 件書き込む。
func insertEntry(t *testing.T, db *platform.DB, tenantID string, e Entry) {
	t.Helper()
	if e.ID == "" {
		e.ID = uuid.NewString()
	}
	err := db.WithTenant(context.Background(), tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		return InsertTx(ctx, tx, e)
	})
	if err != nil {
		t.Fatalf("監査ログを書き込めない: %v", err)
	}
}

func TestPostgresStoreListFiltersTenantAndOrdersNewestFirst(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store := setupPGTest(t)
	tenantA := uuid.NewString()
	tenantB := uuid.NewString()
	createTestTenant(t, db, tenantA, "テナント A")
	createTestTenant(t, db, tenantB, "テナント B")
	actorA := createTestUser(t, db, tenantA, "a@example.com")
	actorB := createTestUser(t, db, tenantB, "b@example.com")
	base := time.Now().UTC().Truncate(time.Microsecond)
	e1 := Entry{ID: uuid.NewString(), ActorID: actorA, Action: ActionUserCreated, EntityType: EntityUser, EntityID: uuid.NewString(), After: []byte(`{"role":"sales"}`), CreatedAt: base}
	e2 := Entry{ID: uuid.NewString(), ActorID: actorA, Action: ActionUserUpdated, EntityType: EntityUser, EntityID: e1.EntityID, Before: []byte(`{"role":"sales"}`), After: []byte(`{"role":"warehouse"}`), CreatedAt: base.Add(time.Minute)}
	eB := Entry{ID: uuid.NewString(), ActorID: actorB, Action: ActionUserCreated, EntityType: EntityUser, EntityID: uuid.NewString(), CreatedAt: base.Add(2 * time.Minute)}
	insertEntry(t, db, tenantA, e1)
	insertEntry(t, db, tenantA, e2)
	insertEntry(t, db, tenantB, eB)

	// Act
	items, nextCursor, err := store.List(ctx, tenantA, Filter{})

	// Assert: テナント A の 2 件が新しい順に返り、項目が往復する。
	if err != nil {
		t.Fatalf("監査ログを取得できない: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("テナント A の 2 件が返るはず: got %d", len(items))
	}
	if items[0].ID != e2.ID || items[1].ID != e1.ID {
		t.Fatalf("新しい順に並ぶはず: got %s, %s", items[0].ID, items[1].ID)
	}
	if nextCursor != "" {
		t.Fatalf("全件収まるときは nextCursor が空のはず: got %q", nextCursor)
	}
	if items[0].ActorID != actorA || items[0].Action != ActionUserUpdated || items[0].EntityType != EntityUser || items[0].EntityID != e1.EntityID {
		t.Fatalf("取得した監査ログの項目が違う: %+v", items[0])
	}
	if string(items[0].Before) != `{"role": "sales"}` && string(items[0].Before) != `{"role":"sales"}` {
		t.Fatalf("before が往復しない: got %s", items[0].Before)
	}
	if items[0].TenantID != tenantA {
		t.Fatalf("TenantID が入るはず: got %q", items[0].TenantID)
	}
}

func TestPostgresStoreListFiltersByEntity(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	base := time.Now().UTC().Truncate(time.Microsecond)
	entity1 := uuid.NewString()
	entity2 := uuid.NewString()
	insertEntry(t, db, tenantID, Entry{ID: uuid.NewString(), Action: ActionUserCreated, EntityType: EntityUser, EntityID: entity1, CreatedAt: base})
	insertEntry(t, db, tenantID, Entry{ID: uuid.NewString(), Action: ActionTenantCreated, EntityType: EntityTenant, EntityID: entity1, CreatedAt: base.Add(time.Minute)})
	insertEntry(t, db, tenantID, Entry{ID: uuid.NewString(), Action: ActionUserUpdated, EntityType: EntityUser, EntityID: entity2, CreatedAt: base.Add(2 * time.Minute)})

	// Act: EntityType だけで絞る。
	byType, _, err := store.List(ctx, tenantID, Filter{EntityType: EntityUser})
	if err != nil {
		t.Fatalf("監査ログを取得できない: %v", err)
	}

	// Assert
	if len(byType) != 2 {
		t.Fatalf("EntityType で絞ると 2 件のはず: got %d", len(byType))
	}
	for _, e := range byType {
		if e.EntityType != EntityUser {
			t.Fatalf("EntityType が違う: %+v", e)
		}
	}

	// Act: EntityType と EntityID の両方で絞る。
	byBoth, _, err := store.List(ctx, tenantID, Filter{EntityType: EntityUser, EntityID: entity2})
	if err != nil {
		t.Fatalf("監査ログを取得できない: %v", err)
	}

	// Assert
	if len(byBoth) != 1 || byBoth[0].EntityID != entity2 {
		t.Fatalf("EntityType と EntityID で絞った結果が違う: %+v", byBoth)
	}
}

func TestPostgresStoreListPaginates(t *testing.T) {
	// Arrange: 5 件を古い順に入れる。
	ctx := context.Background()
	db, store := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	base := time.Now().UTC().Truncate(time.Microsecond)
	ids := make([]string, 5)
	for i := 0; i < 5; i++ {
		ids[i] = uuid.NewString()
		insertEntry(t, db, tenantID, Entry{
			ID: ids[i], Action: ActionUserCreated, EntityType: EntityUser, EntityID: uuid.NewString(),
			CreatedAt: base.Add(time.Duration(i) * time.Minute),
		})
	}

	// Act: 1 ページ目(limit 2)
	first, cursor, err := store.List(ctx, tenantID, Filter{Limit: 2})

	// Assert: 新しい順なので ids[4], ids[3]。
	if err != nil {
		t.Fatalf("1 ページ目を取得できない: %v", err)
	}
	if len(first) != 2 || first[0].ID != ids[4] || first[1].ID != ids[3] {
		t.Fatalf("1 ページ目が違う: %+v", first)
	}
	if cursor != ids[3] {
		t.Fatalf("nextCursor はページの最後の ID のはず: got %q", cursor)
	}

	// Act: 2 ページ目
	second, cursor, err := store.List(ctx, tenantID, Filter{Limit: 2, Cursor: cursor})

	// Assert
	if err != nil {
		t.Fatalf("2 ページ目を取得できない: %v", err)
	}
	if len(second) != 2 || second[0].ID != ids[2] || second[1].ID != ids[1] {
		t.Fatalf("2 ページ目が違う: %+v", second)
	}
	if cursor != ids[1] {
		t.Fatalf("nextCursor は ids[1] のはず: got %q", cursor)
	}

	// Act: 3 ページ目
	third, cursor, err := store.List(ctx, tenantID, Filter{Limit: 2, Cursor: cursor})

	// Assert
	if err != nil {
		t.Fatalf("3 ページ目を取得できない: %v", err)
	}
	if len(third) != 1 || third[0].ID != ids[0] {
		t.Fatalf("3 ページ目が違う: %+v", third)
	}
	if cursor != "" {
		t.Fatalf("最後のページは nextCursor が空のはず: got %q", cursor)
	}
}

func TestPostgresStoreListCursorInvalid(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store := setupPGTest(t)
	tenantA := uuid.NewString()
	tenantB := uuid.NewString()
	createTestTenant(t, db, tenantA, "テナント A")
	createTestTenant(t, db, tenantB, "テナント B")
	insertEntry(t, db, tenantA, Entry{ID: uuid.NewString(), Action: ActionUserCreated, EntityType: EntityUser, EntityID: uuid.NewString(), CreatedAt: time.Now().UTC()})
	otherID := uuid.NewString()
	insertEntry(t, db, tenantB, Entry{ID: otherID, Action: ActionUserCreated, EntityType: EntityUser, EntityID: uuid.NewString(), CreatedAt: time.Now().UTC()})

	// Act: 存在しない ID
	_, _, err := store.List(ctx, tenantA, Filter{Cursor: uuid.NewString()})

	// Assert
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("存在しないカーソルは ErrInvalidCursor のはず: got %v", err)
	}

	// Act: 他テナントの ID
	_, _, err = store.List(ctx, tenantA, Filter{Cursor: otherID})

	// Assert
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("他テナントのカーソルは ErrInvalidCursor のはず: got %v", err)
	}

	// Act: 絞り込みに合わないカーソル(EntityType が違う)
	insertEntry(t, db, tenantA, Entry{ID: uuid.NewString(), Action: ActionTenantCreated, EntityType: EntityTenant, EntityID: uuid.NewString(), CreatedAt: time.Now().UTC()})
	tenantEntryID := uuid.NewString()
	insertEntry(t, db, tenantA, Entry{ID: tenantEntryID, Action: ActionTenantCreated, EntityType: EntityTenant, EntityID: uuid.NewString(), CreatedAt: time.Now().UTC()})
	_, _, err = store.List(ctx, tenantA, Filter{EntityType: EntityUser, Cursor: tenantEntryID})

	// Assert: 絞り込み後の並びに存在しないカーソルは ErrInvalidCursor。
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("絞り込みに合わないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}

func TestPostgresStoreListCursorWithFilter(t *testing.T) {
	// Arrange: EntityType で絞った中でページを送る。
	ctx := context.Background()
	db, store := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	base := time.Now().UTC().Truncate(time.Microsecond)
	userIDs := make([]string, 3)
	for i := 0; i < 3; i++ {
		userIDs[i] = uuid.NewString()
		insertEntry(t, db, tenantID, Entry{ID: userIDs[i], Action: ActionUserCreated, EntityType: EntityUser, EntityID: uuid.NewString(), CreatedAt: base.Add(time.Duration(i) * time.Minute)})
		insertEntry(t, db, tenantID, Entry{ID: uuid.NewString(), Action: ActionTenantCreated, EntityType: EntityTenant, EntityID: uuid.NewString(), CreatedAt: base.Add(time.Duration(i)*time.Minute + 30*time.Second)})
	}

	// Act
	first, cursor, err := store.List(ctx, tenantID, Filter{EntityType: EntityUser, Limit: 2})
	if err != nil {
		t.Fatalf("1 ページ目を取得できない: %v", err)
	}
	second, cursor, err := store.List(ctx, tenantID, Filter{EntityType: EntityUser, Limit: 2, Cursor: cursor})

	// Assert
	if len(first) != 2 || first[0].ID != userIDs[2] || first[1].ID != userIDs[1] {
		t.Fatalf("1 ページ目が違う: %+v", first)
	}
	if len(second) != 1 || second[0].ID != userIDs[0] {
		t.Fatalf("2 ページ目が違う: %+v", second)
	}
	if cursor != "" {
		t.Fatalf("最後のページは nextCursor が空のはず: got %q", cursor)
	}
}

func TestPostgresStoreListFiltersByPeriod(t *testing.T) {
	// Arrange: 1 時間おきに 4 件入れる(e1 が最も古い)。
	ctx := context.Background()
	db, store := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	ids := []string{uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()}
	for i, id := range ids {
		insertEntry(t, db, tenantID, Entry{
			ID: id, Action: ActionUserCreated, EntityType: EntityUser, EntityID: uuid.NewString(),
			CreatedAt: base.Add(time.Duration(i) * time.Hour),
		})
	}

	cases := []struct {
		name   string
		filter Filter
		want   []string
	}{
		{"From のみ(From 以上)", Filter{From: base.Add(time.Hour)}, []string{ids[3], ids[2], ids[1]}},
		{"To のみ(To 未満)", Filter{To: base.Add(2 * time.Hour)}, []string{ids[1], ids[0]}},
		{"両方(From 以上 To 未満)", Filter{From: base.Add(time.Hour), To: base.Add(3 * time.Hour)}, []string{ids[2], ids[1]}},
		{"範囲外(未来)", Filter{From: base.Add(10 * time.Hour)}, []string{}},
		{"範囲外(過去)", Filter{To: base}, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			items, _, err := store.List(ctx, tenantID, tc.filter)

			// Assert
			if err != nil {
				t.Fatalf("監査ログを取得できない: %v", err)
			}
			if len(items) != len(tc.want) {
				t.Fatalf("件数が違う: got %d want %d (%+v)", len(items), len(tc.want), items)
			}
			for i, want := range tc.want {
				if items[i].ID != want {
					t.Fatalf("%d 件目は %s のはず: got %s", i, want, items[i].ID)
				}
			}
		})
	}

	// Act: 期間とカーソルを組み合わせてページを送る。
	first, cursor, err := store.List(ctx, tenantID, Filter{From: base.Add(time.Hour), Limit: 2})
	// Assert
	if err != nil {
		t.Fatalf("1 ページ目を取得できない: %v", err)
	}
	if len(first) != 2 || first[0].ID != ids[3] || first[1].ID != ids[2] || cursor != ids[2] {
		t.Fatalf("1 ページ目が違う: %+v cursor=%q", first, cursor)
	}
	// Act
	second, cursor, err := store.List(ctx, tenantID, Filter{From: base.Add(time.Hour), Limit: 2, Cursor: cursor})
	// Assert
	if err != nil {
		t.Fatalf("2 ページ目を取得できない: %v", err)
	}
	if len(second) != 1 || second[0].ID != ids[1] || cursor != "" {
		t.Fatalf("2 ページ目が違う: %+v cursor=%q", second, cursor)
	}

	// Act & Assert: 期間の外にあるカーソルは ErrInvalidCursor。
	_, _, err = store.List(ctx, tenantID, Filter{From: base.Add(time.Hour), Cursor: ids[0]})
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("期間の外のカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}

func TestPostgresStoreListLimitDefaults(t *testing.T) {
	// Arrange: 25 件入れる。
	ctx := context.Background()
	db, store := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	base := time.Now().UTC().Truncate(time.Microsecond)
	for i := 0; i < 25; i++ {
		insertEntry(t, db, tenantID, Entry{ID: uuid.NewString(), Action: ActionUserCreated, EntityType: EntityUser, EntityID: uuid.NewString(), CreatedAt: base.Add(time.Duration(i) * time.Second)})
	}

	// Act
	items, cursor, err := store.List(ctx, tenantID, Filter{})

	// Assert: 既定は 20 件。
	if err != nil {
		t.Fatalf("監査ログを取得できない: %v", err)
	}
	if len(items) != 20 {
		t.Fatalf("既定の limit は 20 件のはず: got %d", len(items))
	}
	if cursor == "" {
		t.Fatal("続きがあるので nextCursor が入るはず")
	}

	// Act: 100 を超える limit は 100 に丸める(25 件しかないので全件)。
	big, cursor, err := store.List(ctx, tenantID, Filter{Limit: 1000})

	// Assert
	if err != nil {
		t.Fatalf("監査ログを取得できない: %v", err)
	}
	if len(big) != 25 {
		t.Fatalf("全件返るはず: got %d", len(big))
	}
	if cursor != "" {
		t.Fatalf("全件収まるときは nextCursor が空のはず: got %q", cursor)
	}
}

func TestPostgresStoreListInvalidUUID(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")

	// Act: entity_id が UUID でない。
	_, _, err := store.List(ctx, tenantID, Filter{EntityID: "abc"})

	// Assert: 検証エラー。
	var ve *platform.ValidationError
	if !errors.As(err, &ve) || ve.Field != "entity_id" || ve.Reason != "invalid" {
		t.Fatalf("UUID でない entity_id は ValidationError(entity_id, invalid) のはず: got %v", err)
	}

	// Act: cursor が UUID でない。
	_, _, err = store.List(ctx, tenantID, Filter{Cursor: "abc"})

	// Assert: ErrInvalidCursor。
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("UUID でないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}
