package tenant

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/order-inventory-saas/internal/audit"
)

func TestMemoryStoreCreateAndGet(t *testing.T) {
	// Arrange
	ctx := context.Background()
	auditStore := audit.NewMemoryStore()
	store := NewMemoryStore(auditStore)
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	tn := Tenant{ID: "tenant-1", Name: "テスト商事", Status: StatusActive, CreatedAt: now, UpdatedAt: now}

	// Act: 作成して取得する。
	if err := store.Create(ctx, tn, audit.Entry{
		ID:         "audit-1",
		Action:     audit.ActionTenantCreated,
		EntityType: audit.EntityTenant,
		EntityID:   tn.ID,
		After:      []byte(`{"name":"テスト商事","status":"active"}`),
		CreatedAt:  now,
	}); err != nil {
		t.Fatalf("テナントを作成できない: %v", err)
	}
	got, err := store.GetByID(ctx, tn.ID)

	// Assert: 作成した内容が返る。
	if err != nil {
		t.Fatalf("テナントを取得できない: %v", err)
	}
	if got != tn {
		t.Fatalf("作成したテナントと一致するはず: got=%+v want=%+v", got, tn)
	}
}

func TestMemoryStoreCreateRecordsAuditWithTenantID(t *testing.T) {
	// Arrange
	ctx := context.Background()
	auditStore := audit.NewMemoryStore()
	store := NewMemoryStore(auditStore)
	tn := Tenant{ID: "tenant-1", Name: "テスト商事", Status: StatusActive}

	// Act
	if err := store.Create(ctx, tn, audit.Entry{
		ID:         "audit-1",
		Action:     audit.ActionTenantCreated,
		EntityType: audit.EntityTenant,
		EntityID:   tn.ID,
	}); err != nil {
		t.Fatalf("テナントを作成できない: %v", err)
	}

	// Assert: entry の TenantID が空なら作成したテナントの ID で記録される。
	entries := auditStore.Entries()
	if len(entries) != 1 {
		t.Fatalf("監査ログが 1 件記録されるはず: got %d", len(entries))
	}
	if entries[0].TenantID != tn.ID {
		t.Fatalf("監査ログの TenantID がテナントの ID になるはず: got %q", entries[0].TenantID)
	}
}

func TestMemoryStoreGetByIDNotFound(t *testing.T) {
	// Arrange
	store := NewMemoryStore(nil)

	// Act
	_, err := store.GetByID(context.Background(), "unknown")

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("存在しないテナントは ErrNotFound のはず: got %v", err)
	}
}

func TestMemoryStoreAny(t *testing.T) {
	// Arrange
	ctx := context.Background()
	store := NewMemoryStore(nil)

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
	if err := store.Create(ctx, Tenant{ID: "tenant-1", Name: "テスト商事", Status: StatusActive}, audit.Entry{}); err != nil {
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

func TestMemoryStoreCreateDuplicateID(t *testing.T) {
	// Arrange
	ctx := context.Background()
	store := NewMemoryStore(nil)
	tn := Tenant{ID: "tenant-1", Name: "テスト商事", Status: StatusActive}
	if err := store.Create(ctx, tn, audit.Entry{}); err != nil {
		t.Fatalf("テナントを作成できない: %v", err)
	}

	// Act
	err := store.Create(ctx, tn, audit.Entry{})

	// Assert
	if err == nil {
		t.Fatal("同じ ID のテナントは作成できないはず")
	}
}
