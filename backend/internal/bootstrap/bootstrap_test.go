package bootstrap

import (
	"context"
	"encoding/json"
	"testing"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/tenant"
	"example.com/order-inventory-saas/internal/user"
)

func TestEnsureInitialCreatesTenantAdminAndAuditLogs(t *testing.T) {
	// Arrange
	ctx := context.Background()
	auditStore := audit.NewMemoryStore()
	tenantStore := tenant.NewMemoryStore(auditStore)
	userStore := user.NewMemoryStore(auditStore)
	stores := Stores{Tenants: tenantStore, Users: userStore}
	in := Initial{
		TenantName:       " テスト商事 ",
		AdminEmail:       "  Admin@Example.com ",
		AdminDisplayName: "管理者",
	}

	// Act
	if err := EnsureInitial(ctx, stores, in); err != nil {
		t.Fatalf("初期データを作成できない: %v", err)
	}

	// Assert: テナントが 1 件作られる。
	exists, err := tenantStore.Any(ctx)
	if err != nil {
		t.Fatalf("テナントの有無を確認できない: %v", err)
	}
	if !exists {
		t.Fatal("テナントが作られるはず")
	}

	// Assert: 管理者が正規化されたメールで作られる。
	admin, err := userStore.GetByEmail(ctx, "admin@example.com")
	if err != nil {
		t.Fatalf("管理者が作られるはず: %v", err)
	}
	if admin.Role != user.RoleAdmin || admin.Status != user.StatusActive {
		t.Fatalf("管理者は admin かつ active のはず: %+v", admin)
	}
	if admin.DisplayName != "管理者" {
		t.Fatalf("表示名が入るはず: got %q", admin.DisplayName)
	}
	tn, err := tenantStore.GetByID(ctx, admin.TenantID)
	if err != nil {
		t.Fatalf("管理者のテナントが作られるはず: %v", err)
	}
	if tn.Name != "テスト商事" {
		t.Fatalf("テナント名は前後の空白を除いて保存されるはず: got %q", tn.Name)
	}
	if tn.Status != tenant.StatusActive {
		t.Fatalf("テナントは active のはず: got %q", tn.Status)
	}

	// Assert: 監査ログが tenant.created と user.created の 2 件残る。
	entries := auditStore.Entries()
	if len(entries) != 2 {
		t.Fatalf("監査ログは 2 件のはず: got %d", len(entries))
	}
	if entries[0].Action != audit.ActionTenantCreated || entries[0].EntityID != tn.ID {
		t.Fatalf("1 件目は tenant.created のはず: %+v", entries[0])
	}
	if entries[1].Action != audit.ActionUserCreated || entries[1].EntityID != admin.ID {
		t.Fatalf("2 件目は user.created のはず: %+v", entries[1])
	}
	if entries[1].ActorID != admin.ID {
		t.Fatalf("user.created の操作者は管理者のはず: got %q", entries[1].ActorID)
	}
	var after map[string]any
	if err := json.Unmarshal(entries[1].After, &after); err != nil {
		t.Fatalf("user.created の after が JSON でない: %v", err)
	}
	if after["email"] != "admin@example.com" || after["role"] != "admin" {
		t.Fatalf("user.created の after が違う: %+v", after)
	}
}

func TestEnsureInitialIsIdempotent(t *testing.T) {
	// Arrange
	ctx := context.Background()
	auditStore := audit.NewMemoryStore()
	tenantStore := tenant.NewMemoryStore(auditStore)
	userStore := user.NewMemoryStore(auditStore)
	stores := Stores{Tenants: tenantStore, Users: userStore}
	in := Initial{TenantName: "テスト商事", AdminEmail: "admin@example.com", AdminDisplayName: "管理者"}
	if err := EnsureInitial(ctx, stores, in); err != nil {
		t.Fatalf("1 回目の初期化に失敗した: %v", err)
	}

	// Act: 2 回目を呼ぶ。
	if err := EnsureInitial(ctx, stores, Initial{
		TenantName:       "別のテナント",
		AdminEmail:       "other@example.com",
		AdminDisplayName: "別の管理者",
	}); err != nil {
		t.Fatalf("2 回目の初期化に失敗した: %v", err)
	}

	// Assert: テナント・ユーザー・監査ログは増えない。
	entries := auditStore.Entries()
	if len(entries) != 2 {
		t.Fatalf("監査ログは 2 件のままのはず: got %d", len(entries))
	}
	if _, err := userStore.GetByEmail(ctx, "other@example.com"); err == nil {
		t.Fatal("2 回目は別の管理者を作らないはず")
	}
	_, cursor, err := userStore.List(ctx, entries[0].TenantID, user.ListParams{})
	if err != nil {
		t.Fatalf("ユーザー一覧を取得できない: %v", err)
	}
	if cursor != "" {
		t.Fatalf("ユーザーは 1 人だけのはず: cursor=%q", cursor)
	}
}

func TestEnsureInitialUsesEmailAsDisplayNameWhenEmpty(t *testing.T) {
	// Arrange
	ctx := context.Background()
	auditStore := audit.NewMemoryStore()
	tenantStore := tenant.NewMemoryStore(auditStore)
	userStore := user.NewMemoryStore(auditStore)
	stores := Stores{Tenants: tenantStore, Users: userStore}

	// Act
	if err := EnsureInitial(ctx, stores, Initial{
		TenantName: "テスト商事",
		AdminEmail: "admin@example.com",
	}); err != nil {
		t.Fatalf("初期化に失敗した: %v", err)
	}

	// Assert: 表示名が空ならメールを使う。
	admin, err := userStore.GetByEmail(ctx, "admin@example.com")
	if err != nil {
		t.Fatalf("管理者が作られるはず: %v", err)
	}
	if admin.DisplayName != "admin@example.com" {
		t.Fatalf("表示名はメールになるはず: got %q", admin.DisplayName)
	}
}

func TestEnsureInitialValidation(t *testing.T) {
	cases := []struct {
		name string
		in   Initial
	}{
		{
			name: "管理者のメールが空",
			in:   Initial{TenantName: "テスト商事", AdminEmail: "  "},
		},
		{
			name: "テナント名が空",
			in:   Initial{TenantName: "  ", AdminEmail: "admin@example.com"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			auditStore := audit.NewMemoryStore()
			stores := Stores{
				Tenants: tenant.NewMemoryStore(auditStore),
				Users:   user.NewMemoryStore(auditStore),
			}

			// Act
			err := EnsureInitial(context.Background(), stores, tc.in)

			// Assert
			if err == nil {
				t.Fatal("入力の誤りはエラーになるはず")
			}
		})
	}
}
