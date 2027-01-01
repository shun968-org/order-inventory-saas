package user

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

// newTestUser はテスト用の User を作る。
func newTestUser(tenantID, email, displayName string, role Role, at time.Time) User {
	return User{
		ID:          uuid.NewString(),
		TenantID:    tenantID,
		Email:       email,
		DisplayName: displayName,
		Role:        role,
		Status:      StatusActive,
		CreatedAt:   at,
		UpdatedAt:   at,
	}
}

func TestPostgresStoreGetByIDAndGetByEmail(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store, _ := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	now := time.Now().UTC().Truncate(time.Microsecond)
	u := newTestUser(tenantID, "user@example.com", "利用者", RoleSales, now)
	if err := store.Create(ctx, u, audit.Entry{
		ID: uuid.NewString(), TenantID: tenantID, ActorID: u.ID, Action: audit.ActionUserCreated,
		EntityType: audit.EntityUser, EntityID: u.ID, After: []byte(`{"email":"user@example.com"}`), CreatedAt: now,
	}); err != nil {
		t.Fatalf("ユーザーを作成できない: %v", err)
	}

	// Act
	gotByID, err := store.GetByID(ctx, tenantID, u.ID)
	if err != nil {
		t.Fatalf("ID でユーザーを取得できない: %v", err)
	}

	// Assert
	if gotByID.ID != u.ID || gotByID.Email != u.Email || gotByID.Role != RoleSales || gotByID.Status != StatusActive {
		t.Fatalf("取得したユーザーが違う: %+v", gotByID)
	}
	if gotByID.LastLoginAt != nil {
		t.Fatalf("last_login_at は nil のはず: got %v", gotByID.LastLoginAt)
	}

	// Act: 大文字のメールでも引ける。
	gotByEmail, err := store.GetByEmail(ctx, "USER@example.com")
	if err != nil {
		t.Fatalf("メールでユーザーを取得できない: %v", err)
	}

	// Assert
	if gotByEmail.ID != u.ID {
		t.Fatalf("メールで引いたユーザーが違う: %+v", gotByEmail)
	}

	// Act: 存在しない ID とメール。
	_, errID := store.GetByID(ctx, tenantID, uuid.NewString())
	_, errEmail := store.GetByEmail(ctx, "unknown@example.com")

	// Assert
	if !errors.Is(errID, ErrNotFound) {
		t.Fatalf("存在しない ID は ErrNotFound のはず: got %v", errID)
	}
	if !errors.Is(errEmail, ErrNotFound) {
		t.Fatalf("存在しないメールは ErrNotFound のはず: got %v", errEmail)
	}
}

func TestPostgresStoreCreateDuplicateEmailIsConflict(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, store, _ := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	now := time.Now().UTC()
	u1 := newTestUser(tenantID, "dup@example.com", "先着", RoleSales, now)
	if err := store.Create(ctx, u1, audit.Entry{ID: uuid.NewString(), Action: audit.ActionUserCreated, EntityType: audit.EntityUser, EntityID: u1.ID, CreatedAt: now}); err != nil {
		t.Fatalf("1 人目のユーザーを作成できない: %v", err)
	}
	u2 := newTestUser(tenantID, "dup@example.com", "後着", RoleWarehouse, now)

	// Act
	err := store.Create(ctx, u2, audit.Entry{ID: uuid.NewString(), Action: audit.ActionUserCreated, EntityType: audit.EntityUser, EntityID: u2.ID, CreatedAt: now})

	// Assert: 同じメールは ErrConflict。監査ログは残らない。
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("同じメールは ErrConflict のはず: got %v", err)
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
	// Arrange: 5 人を作成する。時刻は作成順に進める。
	ctx := context.Background()
	db, store, _ := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	base := time.Now().UTC().Truncate(time.Microsecond)
	created := make([]User, 0, 5)
	for i := 0; i < 5; i++ {
		u := newTestUser(tenantID, "u"+string(rune('a'+i))+"@example.com", "利用者", RoleSales, base.Add(time.Duration(i)*time.Second))
		if err := store.Create(ctx, u, audit.Entry{ID: uuid.NewString(), Action: audit.ActionUserCreated, EntityType: audit.EntityUser, EntityID: u.ID, CreatedAt: u.CreatedAt}); err != nil {
			t.Fatalf("ユーザーを作成できない: %v", err)
		}
		created = append(created, u)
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
		t.Fatalf("nextCursor は 4 人目の ID のはず: got %q", cursor)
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

func TestPostgresStoreListSeparatesTenants(t *testing.T) {
	// Arrange: テナント A と B にそれぞれユーザーを作る。
	ctx := context.Background()
	db, store, _ := setupPGTest(t)
	tenantA := uuid.NewString()
	tenantB := uuid.NewString()
	createTestTenant(t, db, tenantA, "テナント A")
	createTestTenant(t, db, tenantB, "テナント B")
	now := time.Now().UTC()
	uA := newTestUser(tenantA, "a@example.com", "A の利用者", RoleAdmin, now)
	uB := newTestUser(tenantB, "b@example.com", "B の利用者", RoleAdmin, now)
	for _, u := range []User{uA, uB} {
		if err := store.Create(ctx, u, audit.Entry{ID: uuid.NewString(), Action: audit.ActionUserCreated, EntityType: audit.EntityUser, EntityID: u.ID, CreatedAt: now}); err != nil {
			t.Fatalf("ユーザーを作成できない: %v", err)
		}
	}

	// Act: テナント A の一覧と管理者数。
	items, _, err := store.List(ctx, tenantA, ListParams{})
	if err != nil {
		t.Fatalf("一覧を取得できない: %v", err)
	}
	admins, err := store.CountActiveAdmins(ctx, tenantA)
	if err != nil {
		t.Fatalf("管理者数を取得できない: %v", err)
	}

	// Assert: テナント B のユーザーは含まれない。
	if len(items) != 1 || items[0].ID != uA.ID {
		t.Fatalf("テナント A のユーザーだけが返るはず: %+v", items)
	}
	if admins != 1 {
		t.Fatalf("テナント A の有効な管理者は 1 人のはず: got %d", admins)
	}

	// Act: テナント A のコンテキストでテナント B のユーザーを取る。
	_, errGet := store.GetByID(ctx, tenantA, uB.ID)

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
	base := time.Now().UTC().Truncate(time.Microsecond)
	u := newTestUser(tenantA, "user@example.com", "変更前", RoleSales, base)
	if err := store.Create(ctx, u, audit.Entry{ID: uuid.NewString(), Action: audit.ActionUserCreated, EntityType: audit.EntityUser, EntityID: u.ID, CreatedAt: base}); err != nil {
		t.Fatalf("ユーザーを作成できない: %v", err)
	}

	// Act: 更新する。
	updated := u
	updated.DisplayName = "変更後"
	updated.Role = RoleWarehouse
	updated.UpdatedAt = base.Add(time.Minute)
	entry := audit.Entry{
		ID: uuid.NewString(), ActorID: u.ID, Action: audit.ActionUserUpdated,
		EntityType: audit.EntityUser, EntityID: u.ID,
		Before:    []byte(`{"display_name":"変更前","role":"sales","status":"active"}`),
		After:     []byte(`{"display_name":"変更後","role":"warehouse","status":"active"}`),
		CreatedAt: updated.UpdatedAt,
	}
	if err := store.Update(ctx, updated, entry); err != nil {
		t.Fatalf("ユーザーを更新できない: %v", err)
	}

	// Assert: 更新後の内容が保存される。
	got, err := store.GetByID(ctx, tenantA, u.ID)
	if err != nil {
		t.Fatalf("更新後のユーザーを取得できない: %v", err)
	}
	if got.DisplayName != "変更後" || got.Role != RoleWarehouse {
		t.Fatalf("更新後の内容が違う: %+v", got)
	}

	// Assert: 監査ログが同じトランザクションで残る。
	var action, before, after string
	if err := db.Pool().QueryRow(ctx,
		`SELECT action, before::text, after::text FROM audit_logs WHERE entity_id = $1 AND action = $2`,
		u.ID, audit.ActionUserUpdated,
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
	if beforeMap["display_name"] != "変更前" || afterMap["display_name"] != "変更後" {
		t.Fatalf("before / after が違う: before=%v after=%v", beforeMap, afterMap)
	}

	// Act: 別テナントとして更新する(同じ ID でもテナントが違う)。
	wrongTenant := updated
	wrongTenant.TenantID = tenantB
	err = store.Update(ctx, wrongTenant, audit.Entry{
		ID: uuid.NewString(), Action: audit.ActionUserUpdated, EntityType: audit.EntityUser, EntityID: u.ID,
	})

	// Assert: 他テナントの ID は ErrNotFound。
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの ID の更新は ErrNotFound のはず: got %v", err)
	}
}

func TestServiceWithPostgresStoreInviteAndUpdate(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actor := Actor{UserID: createTestActor(t, db, tenantID, "actor@example.com"), TenantID: tenantID, Role: RoleAdmin}

	// Act: ユーザーを招待する。
	invited, err := svc.Invite(ctx, actor, InviteInput{
		Email:       "invited@example.com",
		DisplayName: "招待された人",
		Role:        RoleSales,
	})

	// Assert
	if err != nil {
		t.Fatalf("ユーザーを招待できない: %v", err)
	}
	if invited.TenantID != tenantID || invited.Email != "invited@example.com" {
		t.Fatalf("招待したユーザーが違う: %+v", invited)
	}

	// Act: 更新する。
	updated, err := svc.Update(ctx, actor, invited.ID, UpdateInput{Role: ptr(RoleWarehouse)})

	// Assert
	if err != nil {
		t.Fatalf("ユーザーを更新できない: %v", err)
	}
	if updated.Role != RoleWarehouse {
		t.Fatalf("ロールが変わるはず: got %q", updated.Role)
	}

	// Assert: 監査ログに user.created と user.updated が残る。
	auditStore := audit.NewPostgresStore(db)
	entries, _, err := auditStore.List(ctx, tenantID, audit.Filter{EntityType: audit.EntityUser, EntityID: invited.ID})
	if err != nil {
		t.Fatalf("監査ログを取得できない: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("監査ログが 2 件残るはず: got %d", len(entries))
	}
	if entries[0].Action != audit.ActionUserUpdated || entries[1].Action != audit.ActionUserCreated {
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
	actorA := Actor{UserID: createTestActor(t, db, tenantA, "actor-a@example.com"), TenantID: tenantA, Role: RoleAdmin}
	actorB := Actor{UserID: createTestActor(t, db, tenantB, "actor-b@example.com"), TenantID: tenantB, Role: RoleAdmin}
	invited, err := svc.Invite(ctx, actorB, InviteInput{Email: "b@example.com", DisplayName: "B の人", Role: RoleSales})
	if err != nil {
		t.Fatalf("ユーザーを招待できない: %v", err)
	}

	// Act: テナント A の管理者がテナント B のユーザーを更新する。
	_, err = svc.Update(ctx, actorA, invited.ID, UpdateInput{DisplayName: ptr("乗っ取り")})

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントのユーザーは ErrNotFound のはず: got %v", err)
	}
}
