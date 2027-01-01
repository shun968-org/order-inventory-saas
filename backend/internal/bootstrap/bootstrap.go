// Package bootstrap は、最初の起動に必要なテナントと管理者を用意する。
package bootstrap

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/tenant"
	"example.com/order-inventory-saas/internal/user"
)

// Stores は最初のデータを作るのに使う保存先。
type Stores struct {
	Tenants tenant.Store
	Users   user.Store
}

// Initial は最初に作るテナントと管理者の指定。
type Initial struct {
	TenantName       string
	AdminEmail       string
	AdminDisplayName string
}

// EnsureInitial は、テナントがまだ無ければテナントと最初の管理者(admin)を作る。
// すでにテナントがあれば何もしない。何度呼んでも同じ結果になる。
func EnsureInitial(ctx context.Context, stores Stores, in Initial) error {
	email := user.NormalizeEmail(in.AdminEmail)
	if email == "" {
		return errors.New("最初の管理者のメールが空")
	}
	name := strings.TrimSpace(in.TenantName)
	if name == "" {
		return errors.New("テナント名が空")
	}
	displayName := strings.TrimSpace(in.AdminDisplayName)
	if displayName == "" {
		displayName = email
	}

	exists, err := stores.Tenants.Any(ctx)
	if err != nil {
		return fmt.Errorf("テナントの有無を確認できない: %w", err)
	}
	if exists {
		return nil
	}

	now := time.Now().UTC()
	t := tenant.Tenant{
		ID:        uuid.NewString(),
		Name:      name,
		Status:    tenant.StatusActive,
		CreatedAt: now,
		UpdatedAt: now,
	}
	tenantAfter, err := json.Marshal(map[string]any{"name": t.Name, "status": t.Status})
	if err != nil {
		return err
	}
	if err := stores.Tenants.Create(ctx, t, audit.Entry{
		ID:         uuid.NewString(),
		TenantID:   t.ID,
		Action:     audit.ActionTenantCreated,
		EntityType: audit.EntityTenant,
		EntityID:   t.ID,
		After:      tenantAfter,
		CreatedAt:  now,
	}); err != nil {
		return fmt.Errorf("テナントを作れない: %w", err)
	}

	admin := user.User{
		ID:          uuid.NewString(),
		TenantID:    t.ID,
		Email:       email,
		DisplayName: displayName,
		Role:        user.RoleAdmin,
		Status:      user.StatusActive,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	userAfter, err := json.Marshal(map[string]any{
		"email":        admin.Email,
		"display_name": admin.DisplayName,
		"role":         admin.Role,
		"status":       admin.Status,
	})
	if err != nil {
		return err
	}
	if err := stores.Users.Create(ctx, admin, audit.Entry{
		ID:         uuid.NewString(),
		TenantID:   t.ID,
		ActorID:    admin.ID,
		Action:     audit.ActionUserCreated,
		EntityType: audit.EntityUser,
		EntityID:   admin.ID,
		After:      userAfter,
		CreatedAt:  now,
	}); err != nil {
		return fmt.Errorf("最初の管理者を作れない: %w", err)
	}
	return nil
}
