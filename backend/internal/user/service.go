package user

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"example.com/order-inventory-saas/internal/audit"
)

// Service はユーザーとロールの管理のルールを持つ。
// 権限の確認と入力の検証を行い、保存と監査ログは Store に任せる。
type Service struct {
	store Store
}

// NewService は Store を使う Service を作る。
func NewService(store Store) *Service {
	return &Service{store: store}
}

// List はテナントのユーザーを返す。管理者だけが呼べる。
func (s *Service) List(ctx context.Context, actor Actor, p ListParams) ([]User, string, error) {
	if actor.Role != RoleAdmin {
		return nil, "", ErrForbidden
	}
	return s.store.List(ctx, actor.TenantID, p)
}

// Invite はユーザーを登録する。管理者だけが呼べる。
func (s *Service) Invite(ctx context.Context, actor Actor, in InviteInput) (User, error) {
	if actor.Role != RoleAdmin {
		return User{}, ErrForbidden
	}

	email := NormalizeEmail(in.Email)
	if email == "" || !strings.Contains(email, "@") {
		return User{}, &ValidationError{Field: "email", Reason: "invalid"}
	}
	displayName := strings.TrimSpace(in.DisplayName)
	if displayName == "" {
		return User{}, &ValidationError{Field: "display_name", Reason: "required"}
	}
	if !in.Role.Valid() {
		return User{}, &ValidationError{Field: "role", Reason: "invalid"}
	}

	now := time.Now().UTC()
	u := User{
		ID:          uuid.NewString(),
		TenantID:    actor.TenantID,
		Email:       email,
		DisplayName: displayName,
		Role:        in.Role,
		Status:      StatusActive,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	after, err := json.Marshal(map[string]any{
		"email":        u.Email,
		"display_name": u.DisplayName,
		"role":         u.Role,
		"status":       u.Status,
	})
	if err != nil {
		return User{}, err
	}
	entry := audit.Entry{
		ID:         uuid.NewString(),
		Action:     audit.ActionUserCreated,
		ActorID:    actor.UserID,
		TenantID:   actor.TenantID,
		EntityType: audit.EntityUser,
		EntityID:   u.ID,
		After:      after,
		CreatedAt:  now,
	}
	if err := s.store.Create(ctx, u, entry); err != nil {
		return User{}, err
	}
	return u, nil
}

// Update はユーザーの表示名・ロール・状態を変更する。管理者だけが呼べる。
func (s *Service) Update(ctx context.Context, actor Actor, id string, in UpdateInput) (User, error) {
	if actor.Role != RoleAdmin {
		return User{}, ErrForbidden
	}
	current, err := s.store.GetByID(ctx, actor.TenantID, id)
	if err != nil {
		return User{}, err
	}

	next := current
	if in.DisplayName != nil {
		name := strings.TrimSpace(*in.DisplayName)
		if name == "" {
			return User{}, &ValidationError{Field: "display_name", Reason: "required"}
		}
		next.DisplayName = name
	}
	if in.Role != nil {
		if !in.Role.Valid() {
			return User{}, &ValidationError{Field: "role", Reason: "invalid"}
		}
		next.Role = *in.Role
	}
	if in.Status != nil {
		if !in.Status.Valid() {
			return User{}, &ValidationError{Field: "status", Reason: "invalid"}
		}
		next.Status = *in.Status
	}

	if next.DisplayName == current.DisplayName && next.Role == current.Role && next.Status == current.Status {
		return current, nil
	}

	if actor.UserID == id {
		if next.Role != current.Role || next.Status == StatusDisabled {
			return User{}, ErrSelfChange
		}
	}

	if current.Role == RoleAdmin && current.Status == StatusActive &&
		(next.Role != RoleAdmin || next.Status == StatusDisabled) {
		n, err := s.store.CountActiveAdmins(ctx, actor.TenantID)
		if err != nil {
			return User{}, err
		}
		if n <= 1 {
			return User{}, ErrLastAdmin
		}
	}

	now := time.Now().UTC()
	next.UpdatedAt = now
	before, err := json.Marshal(map[string]any{
		"display_name": current.DisplayName,
		"role":         current.Role,
		"status":       current.Status,
	})
	if err != nil {
		return User{}, err
	}
	after, err := json.Marshal(map[string]any{
		"display_name": next.DisplayName,
		"role":         next.Role,
		"status":       next.Status,
	})
	if err != nil {
		return User{}, err
	}
	entry := audit.Entry{
		ID:         uuid.NewString(),
		Action:     audit.ActionUserUpdated,
		ActorID:    actor.UserID,
		TenantID:   actor.TenantID,
		EntityType: audit.EntityUser,
		EntityID:   id,
		Before:     before,
		After:      after,
		CreatedAt:  now,
	}
	if err := s.store.Update(ctx, next, entry); err != nil {
		return User{}, err
	}
	return next, nil
}

// FindByEmail はメールでユーザーを引く。ログインで使う。
func (s *Service) FindByEmail(ctx context.Context, email string) (User, error) {
	u, err := s.store.GetByEmail(ctx, NormalizeEmail(email))
	if errors.Is(err, ErrNotFound) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, err
	}
	return u, nil
}
