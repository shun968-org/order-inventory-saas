package user

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"example.com/order-inventory-saas/internal/audit"
)

const testTenantID = "11111111-1111-1111-1111-111111111111"

// newTestService は、メモリの保存先を使う Service を作る。
func newTestService() (*Service, *MemoryStore, *audit.MemoryStore) {
	auditStore := audit.NewMemoryStore()
	store := NewMemoryStore(auditStore)
	return NewService(store), store, auditStore
}

// seedUser はテスト用にユーザーを保存先へ直接入れる。
func seedUser(t *testing.T, store *MemoryStore, u User) User {
	t.Helper()
	if u.TenantID == "" {
		u.TenantID = testTenantID
	}
	if u.Status == "" {
		u.Status = StatusActive
	}
	if u.CreatedAt.IsZero() {
		u.CreatedAt = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
		u.UpdatedAt = u.CreatedAt
	}
	if err := store.Create(context.Background(), u, audit.Entry{}); err != nil {
		t.Fatalf("テスト用ユーザーを作成できない: %v", err)
	}
	return u
}

func adminActor(id string) Actor {
	return Actor{UserID: id, TenantID: testTenantID, Role: RoleAdmin}
}

func TestServiceListAllowsOnlyAdmin(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedUser(t, store, User{ID: "u1", Email: "a@example.com", DisplayName: "A", Role: RoleAdmin})
	seedUser(t, store, User{ID: "u2", Email: "b@example.com", DisplayName: "B", Role: RoleSales})

	// Act: admin は一覧を取得できる。
	items, _, err := svc.List(ctx, adminActor("u1"), ListParams{})

	// Assert
	if err != nil {
		t.Fatalf("admin は一覧を取得できるはず: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("2 人のユーザーが返るはず: got %d", len(items))
	}

	// Act: admin 以外は拒否される。
	for _, role := range []Role{RoleSales, RoleWarehouse} {
		_, _, err := svc.List(ctx, Actor{UserID: "u2", TenantID: testTenantID, Role: role}, ListParams{})

		// Assert
		if !errors.Is(err, ErrForbidden) {
			t.Fatalf("%s は一覧を取得できないはず: got %v", role, err)
		}
	}
}

func TestServiceInviteAllowsOnlyAdmin(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, _, _ := newTestService()
	in := InviteInput{Email: "new@example.com", DisplayName: "新人", Role: RoleSales}

	// Act & Assert: admin 以外は拒否される。
	for _, role := range []Role{RoleSales, RoleWarehouse} {
		_, err := svc.Invite(ctx, Actor{UserID: "u2", TenantID: testTenantID, Role: role}, in)
		if !errors.Is(err, ErrForbidden) {
			t.Fatalf("%s はユーザーを登録できないはず: got %v", role, err)
		}
	}
}

func TestServiceInviteValidation(t *testing.T) {
	cases := []struct {
		name   string
		in     InviteInput
		field  string
		reason string
	}{
		{
			name:   "メールが空",
			in:     InviteInput{Email: "  ", DisplayName: "新人", Role: RoleSales},
			field:  "email",
			reason: "invalid",
		},
		{
			name:   "メールに @ が無い",
			in:     InviteInput{Email: "not-an-email", DisplayName: "新人", Role: RoleSales},
			field:  "email",
			reason: "invalid",
		},
		{
			name:   "表示名が空",
			in:     InviteInput{Email: "new@example.com", DisplayName: "  ", Role: RoleSales},
			field:  "display_name",
			reason: "required",
		},
		{
			name:   "ロールが未定義",
			in:     InviteInput{Email: "new@example.com", DisplayName: "新人", Role: Role("owner")},
			field:  "role",
			reason: "invalid",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			ctx := context.Background()
			svc, _, auditStore := newTestService()

			// Act
			_, err := svc.Invite(ctx, adminActor("admin-1"), tc.in)

			// Assert
			if !errors.Is(err, ErrValidation) {
				t.Fatalf("入力の誤りは ErrValidation のはず: got %v", err)
			}
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("ValidationError が返るはず: got %v", err)
			}
			if ve.Field != tc.field || ve.Reason != tc.reason {
				t.Fatalf("項目と理由が違う: got=%+v want={%s %s}", ve, tc.field, tc.reason)
			}
			if len(auditStore.Entries()) != 0 {
				t.Fatal("検証エラーのときは監査ログを残さないはず")
			}
		})
	}
}

func TestServiceInviteCreatesUserAndAuditLog(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, auditStore := newTestService()

	// Act
	got, err := svc.Invite(ctx, adminActor("admin-1"), InviteInput{
		Email:       "  New.User@Example.com ",
		DisplayName: " 新人 太郎 ",
		Role:        RoleSales,
	})

	// Assert: ユーザーが作られ、項目がそろう。
	if err != nil {
		t.Fatalf("ユーザーを登録できない: %v", err)
	}
	if got.ID == "" {
		t.Fatal("ID が採番されるはず")
	}
	if got.TenantID != testTenantID {
		t.Fatalf("テナントは操作者のテナントになるはず: got %q", got.TenantID)
	}
	if got.Email != "new.user@example.com" {
		t.Fatalf("メールは正規化して保存されるはず: got %q", got.Email)
	}
	if got.DisplayName != "新人 太郎" {
		t.Fatalf("表示名は前後の空白を除いて保存されるはず: got %q", got.DisplayName)
	}
	if got.Role != RoleSales || got.Status != StatusActive {
		t.Fatalf("ロールと状態が違う: %+v", got)
	}
	if got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Fatalf("作成日時と更新日時が入るはず: %+v", got)
	}
	saved, err := store.GetByID(ctx, testTenantID, got.ID)
	if err != nil {
		t.Fatalf("保存されたユーザーを取得できない: %v", err)
	}
	if saved.Email != got.Email {
		t.Fatalf("保存された内容が違う: %+v", saved)
	}

	// Assert: 監査ログに user.created が残る。
	entries := auditStore.Entries()
	if len(entries) != 1 {
		t.Fatalf("監査ログが 1 件残るはず: got %d", len(entries))
	}
	e := entries[0]
	if e.Action != audit.ActionUserCreated {
		t.Fatalf("操作は user.created のはず: got %q", e.Action)
	}
	if e.ActorID != "admin-1" || e.TenantID != testTenantID || e.EntityType != audit.EntityUser || e.EntityID != got.ID {
		t.Fatalf("監査ログの項目が違う: %+v", e)
	}
	var after map[string]any
	if err := json.Unmarshal(e.After, &after); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	wantAfter := map[string]any{
		"email":        "new.user@example.com",
		"display_name": "新人 太郎",
		"role":         "sales",
		"status":       "active",
	}
	for k, want := range wantAfter {
		if after[k] != want {
			t.Fatalf("after の %s が違う: got=%v want=%v", k, after[k], want)
		}
	}
}

func TestServiceInviteDuplicateEmailIsConflict(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedUser(t, store, User{ID: "u1", Email: "dup@example.com", DisplayName: "既存", Role: RoleSales})

	// Act
	_, err := svc.Invite(ctx, adminActor("admin-1"), InviteInput{
		Email:       "DUP@example.com",
		DisplayName: "重複",
		Role:        RoleWarehouse,
	})

	// Assert
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("同じメールは ErrConflict のはず: got %v", err)
	}
}

func TestServiceUpdateAllowsOnlyAdmin(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedUser(t, store, User{ID: "u1", Email: "target@example.com", DisplayName: "対象", Role: RoleSales})
	name := "変更後"

	// Act & Assert: admin 以外は拒否される。
	for _, role := range []Role{RoleSales, RoleWarehouse} {
		_, err := svc.Update(ctx, Actor{UserID: "u2", TenantID: testTenantID, Role: role}, "u1", UpdateInput{DisplayName: &name})
		if !errors.Is(err, ErrForbidden) {
			t.Fatalf("%s はユーザーを更新できないはず: got %v", role, err)
		}
	}
}

func TestServiceUpdateChangesFieldsAndRecordsBeforeAfter(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, auditStore := newTestService()
	seedUser(t, store, User{ID: "u1", Email: "target@example.com", DisplayName: "変更前", Role: RoleSales})
	baseline := len(auditStore.Entries())
	newName := "変更後"
	newRole := RoleWarehouse
	newStatus := StatusDisabled

	// Act
	got, err := svc.Update(ctx, adminActor("admin-1"), "u1", UpdateInput{
		DisplayName: &newName,
		Role:        &newRole,
		Status:      &newStatus,
	})

	// Assert: 項目が変わる。
	if err != nil {
		t.Fatalf("ユーザーを更新できない: %v", err)
	}
	if got.DisplayName != "変更後" || got.Role != RoleWarehouse || got.Status != StatusDisabled {
		t.Fatalf("更新後の内容が違う: %+v", got)
	}
	if !got.UpdatedAt.After(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("UpdatedAt が更新されるはず: got %v", got.UpdatedAt)
	}

	// Assert: 監査ログに before / after が残る。
	entries := auditStore.Entries()
	if len(entries) != baseline+1 {
		t.Fatalf("監査ログが 1 件増えるはず: got %d", len(entries)-baseline)
	}
	e := entries[baseline]
	if e.Action != audit.ActionUserUpdated || e.ActorID != "admin-1" || e.EntityID != "u1" || e.EntityType != audit.EntityUser {
		t.Fatalf("監査ログの項目が違う: %+v", e)
	}
	var before, after map[string]any
	if err := json.Unmarshal(e.Before, &before); err != nil {
		t.Fatalf("before が JSON でない: %v", err)
	}
	if err := json.Unmarshal(e.After, &after); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	if before["display_name"] != "変更前" || before["role"] != "sales" || before["status"] != "active" {
		t.Fatalf("before が違う: %+v", before)
	}
	if after["display_name"] != "変更後" || after["role"] != "warehouse" || after["status"] != "disabled" {
		t.Fatalf("after が違う: %+v", after)
	}
}

func TestServiceUpdateNoChangeWritesNothing(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, auditStore := newTestService()
	seeded := seedUser(t, store, User{ID: "u1", Email: "target@example.com", DisplayName: "同じ", Role: RoleSales})
	baseline := len(auditStore.Entries())
	sameName := "同じ"
	sameRole := RoleSales
	sameStatus := StatusActive

	// Act
	got, err := svc.Update(ctx, adminActor("admin-1"), "u1", UpdateInput{
		DisplayName: &sameName,
		Role:        &sameRole,
		Status:      &sameStatus,
	})

	// Assert: 何も書かず現在のユーザーを返す。
	if err != nil {
		t.Fatalf("変更なしの更新は成功するはず: %v", err)
	}
	if got != seeded {
		t.Fatalf("変更前のユーザーがそのまま返るはず: got=%+v want=%+v", got, seeded)
	}
	if len(auditStore.Entries()) != baseline {
		t.Fatal("変更がなければ監査ログを残さないはず")
	}
}

func TestServiceUpdateValidation(t *testing.T) {
	cases := []struct {
		name   string
		in     UpdateInput
		field  string
		reason string
	}{
		{
			name:   "表示名が空",
			in:     UpdateInput{DisplayName: ptr("  ")},
			field:  "display_name",
			reason: "required",
		},
		{
			name:   "ロールが未定義",
			in:     UpdateInput{Role: ptr(Role("owner"))},
			field:  "role",
			reason: "invalid",
		},
		{
			name:   "状態が未定義",
			in:     UpdateInput{Status: ptr(Status("deleted"))},
			field:  "status",
			reason: "invalid",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			ctx := context.Background()
			svc, store, _ := newTestService()
			seedUser(t, store, User{ID: "u1", Email: "target@example.com", DisplayName: "対象", Role: RoleSales})

			// Act
			_, err := svc.Update(ctx, adminActor("admin-1"), "u1", tc.in)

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

func TestServiceUpdateSelfChangeIsRejected(t *testing.T) {
	// Arrange: 管理者が 2 人いて、最後の管理者のルールには当たらないようにする。
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedUser(t, store, User{ID: "admin-1", Email: "a1@example.com", DisplayName: "管理者1", Role: RoleAdmin})
	seedUser(t, store, User{ID: "admin-2", Email: "a2@example.com", DisplayName: "管理者2", Role: RoleAdmin})
	actor := adminActor("admin-1")

	// Act: 自分のロールを変える。
	_, err := svc.Update(ctx, actor, "admin-1", UpdateInput{Role: ptr(RoleSales)})

	// Assert
	if !errors.Is(err, ErrSelfChange) {
		t.Fatalf("自分のロール変更は ErrSelfChange のはず: got %v", err)
	}

	// Act: 自分を無効化する。
	_, err = svc.Update(ctx, actor, "admin-1", UpdateInput{Status: ptr(StatusDisabled)})

	// Assert
	if !errors.Is(err, ErrSelfChange) {
		t.Fatalf("自分の無効化は ErrSelfChange のはず: got %v", err)
	}

	// Act: 自分の表示名だけ変える。
	got, err := svc.Update(ctx, actor, "admin-1", UpdateInput{DisplayName: ptr("新しい名前")})

	// Assert: 表示名の変更は自分でもできる。
	if err != nil {
		t.Fatalf("自分の表示名の変更はできるはず: %v", err)
	}
	if got.DisplayName != "新しい名前" {
		t.Fatalf("表示名が変わるはず: got %q", got.DisplayName)
	}
}

func TestServiceUpdateLastAdminIsRejected(t *testing.T) {
	// Arrange: 有効な管理者が 1 人だけのテナント。操作者は別テナントの管理者にはできないので、
	// ここでは対象を admin-2、操作者を admin-1 とし、admin-1 を無効化しておいて有効な管理者を 1 人にする。
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedUser(t, store, User{ID: "admin-1", Email: "a1@example.com", DisplayName: "管理者1", Role: RoleAdmin, Status: StatusDisabled})
	seedUser(t, store, User{ID: "admin-2", Email: "a2@example.com", DisplayName: "管理者2", Role: RoleAdmin})
	actor := adminActor("admin-1")

	// Act: 最後の有効な管理者を降格する。
	_, err := svc.Update(ctx, actor, "admin-2", UpdateInput{Role: ptr(RoleSales)})

	// Assert
	if !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("最後の管理者の降格は ErrLastAdmin のはず: got %v", err)
	}

	// Act: 最後の有効な管理者を無効化する。
	_, err = svc.Update(ctx, actor, "admin-2", UpdateInput{Status: ptr(StatusDisabled)})

	// Assert
	if !errors.Is(err, ErrLastAdmin) {
		t.Fatalf("最後の管理者の無効化は ErrLastAdmin のはず: got %v", err)
	}

	// Act: 表示名の変更はできる。
	got, err := svc.Update(ctx, actor, "admin-2", UpdateInput{DisplayName: ptr("名前変更")})

	// Assert
	if err != nil {
		t.Fatalf("表示名の変更はできるはず: %v", err)
	}
	if got.DisplayName != "名前変更" {
		t.Fatalf("表示名が変わるはず: got %q", got.DisplayName)
	}
}

func TestServiceUpdateAllowsDemotionWhenAnotherActiveAdminExists(t *testing.T) {
	// Arrange: 有効な管理者が 2 人いる。
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedUser(t, store, User{ID: "admin-1", Email: "a1@example.com", DisplayName: "管理者1", Role: RoleAdmin})
	seedUser(t, store, User{ID: "admin-2", Email: "a2@example.com", DisplayName: "管理者2", Role: RoleAdmin})

	// Act: もう 1 人の管理者を降格する。
	got, err := svc.Update(ctx, adminActor("admin-1"), "admin-2", UpdateInput{Role: ptr(RoleSales)})

	// Assert
	if err != nil {
		t.Fatalf("別の有効な管理者がいれば降格できるはず: %v", err)
	}
	if got.Role != RoleSales {
		t.Fatalf("ロールが sales になるはず: got %q", got.Role)
	}
}

func TestServiceUpdateOtherTenantUserIsNotFound(t *testing.T) {
	// Arrange: 別テナントのユーザー。
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedUser(t, store, User{
		ID: "other-user", TenantID: "22222222-2222-2222-2222-222222222222",
		Email: "other@example.com", DisplayName: "別テナント", Role: RoleSales,
	})

	// Act
	_, err := svc.Update(ctx, adminActor("admin-1"), "other-user", UpdateInput{DisplayName: ptr("変更")})

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("別テナントのユーザーは ErrNotFound のはず: got %v", err)
	}
}

func TestServiceFindByEmail(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seeded := seedUser(t, store, User{ID: "u1", Email: "user@example.com", DisplayName: "利用者", Role: RoleSales})

	// Act: 大文字と空白を含むメールでも引ける。
	got, err := svc.FindByEmail(ctx, "  USER@Example.com ")

	// Assert
	if err != nil {
		t.Fatalf("メールでユーザーを引けるはず: %v", err)
	}
	if got.ID != seeded.ID {
		t.Fatalf("登録したユーザーが返るはず: got %+v", got)
	}

	// Act: 存在しないメール。
	_, err = svc.FindByEmail(ctx, "unknown@example.com")

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("存在しないメールは ErrNotFound のはず: got %v", err)
	}
}

// ptr は値へのポインタを返す。
func ptr[T any](v T) *T {
	return &v
}
