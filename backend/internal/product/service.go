package product

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/platform"
)

// codeMaxLength は商品コードの最大の文字数。
const codeMaxLength = 64

// Service は商品の管理のルールを持つ。
// 権限の確認と入力の検証を行い、保存と監査ログは Store に任せる。
type Service struct {
	store Store
}

// NewService は Store を使う Service を作る。
func NewService(store Store) *Service {
	return &Service{store: store}
}

// List はテナントの商品を返す。すべてのロールが呼べる。
func (s *Service) List(ctx context.Context, actor platform.Actor, p ListParams) ([]Product, string, error) {
	return s.store.List(ctx, actor.TenantID, p)
}

// Get はテナントの商品を返す。すべてのロールが呼べる。
func (s *Service) Get(ctx context.Context, actor platform.Actor, id string) (Product, error) {
	return s.store.Get(ctx, actor.TenantID, id)
}

// Create は商品を登録する。管理者だけが呼べる。
func (s *Service) Create(ctx context.Context, actor platform.Actor, in CreateInput) (Product, error) {
	if !actor.HasRole(platform.RoleAdmin) {
		return Product{}, platform.ErrForbidden
	}

	code := strings.TrimSpace(in.Code)
	if err := validateCode(code); err != nil {
		return Product{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Product{}, &platform.ValidationError{Field: "name", Reason: "required"}
	}
	unit := strings.TrimSpace(in.Unit)
	if unit == "" {
		return Product{}, &platform.ValidationError{Field: "unit", Reason: "required"}
	}
	if err := validateListPrice(in.ListPrice); err != nil {
		return Product{}, err
	}
	if err := validateTaxRate(in.TaxRate); err != nil {
		return Product{}, err
	}

	now := time.Now().UTC()
	p := Product{
		ID:        uuid.NewString(),
		TenantID:  actor.TenantID,
		Code:      code,
		Name:      name,
		Unit:      unit,
		ListPrice: in.ListPrice,
		TaxRate:   in.TaxRate,
		Status:    StatusActive,
		CreatedAt: now,
		UpdatedAt: now,
	}
	after, err := marshalAuditFields(p)
	if err != nil {
		return Product{}, err
	}
	entry := audit.Entry{
		ID:         uuid.NewString(),
		Action:     audit.ActionProductCreated,
		ActorID:    actor.UserID,
		TenantID:   actor.TenantID,
		EntityType: audit.EntityProduct,
		EntityID:   p.ID,
		After:      after,
		CreatedAt:  now,
	}
	if err := s.store.Create(ctx, actor.TenantID, p, entry); err != nil {
		return Product{}, err
	}
	return p, nil
}

// Update は商品の項目を変更する。管理者だけが呼べる。
func (s *Service) Update(ctx context.Context, actor platform.Actor, id string, in UpdateInput) (Product, error) {
	if !actor.HasRole(platform.RoleAdmin) {
		return Product{}, platform.ErrForbidden
	}
	current, err := s.store.Get(ctx, actor.TenantID, id)
	if err != nil {
		return Product{}, err
	}

	next := current
	if in.Code != nil {
		code := strings.TrimSpace(*in.Code)
		if err := validateCode(code); err != nil {
			return Product{}, err
		}
		next.Code = code
	}
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return Product{}, &platform.ValidationError{Field: "name", Reason: "required"}
		}
		next.Name = name
	}
	if in.Unit != nil {
		unit := strings.TrimSpace(*in.Unit)
		if unit == "" {
			return Product{}, &platform.ValidationError{Field: "unit", Reason: "required"}
		}
		next.Unit = unit
	}
	if in.ListPrice != nil {
		if err := validateListPrice(*in.ListPrice); err != nil {
			return Product{}, err
		}
		next.ListPrice = *in.ListPrice
	}
	if in.TaxRate != nil {
		if err := validateTaxRate(*in.TaxRate); err != nil {
			return Product{}, err
		}
		next.TaxRate = *in.TaxRate
	}
	if in.Status != nil {
		if !in.Status.Valid() {
			return Product{}, &platform.ValidationError{Field: "status", Reason: "invalid"}
		}
		next.Status = *in.Status
	}

	if next.Code == current.Code && next.Name == current.Name && next.Unit == current.Unit &&
		next.ListPrice == current.ListPrice && next.TaxRate == current.TaxRate && next.Status == current.Status {
		return current, nil
	}

	now := time.Now().UTC()
	next.UpdatedAt = now
	before, err := marshalAuditFields(current)
	if err != nil {
		return Product{}, err
	}
	after, err := marshalAuditFields(next)
	if err != nil {
		return Product{}, err
	}
	entry := audit.Entry{
		ID:         uuid.NewString(),
		Action:     audit.ActionProductUpdated,
		ActorID:    actor.UserID,
		TenantID:   actor.TenantID,
		EntityType: audit.EntityProduct,
		EntityID:   id,
		Before:     before,
		After:      after,
		CreatedAt:  now,
	}
	if err := s.store.Update(ctx, actor.TenantID, next, entry); err != nil {
		return Product{}, err
	}
	return next, nil
}

// validateCode は商品コードを検証する。
func validateCode(code string) error {
	if code == "" {
		return &platform.ValidationError{Field: "code", Reason: "required"}
	}
	if utf8.RuneCountInString(code) > codeMaxLength {
		return &platform.ValidationError{Field: "code", Reason: "too_long"}
	}
	return nil
}

// validateListPrice は標準単価を検証する。
func validateListPrice(price int64) error {
	if price < 0 {
		return &platform.ValidationError{Field: "list_price", Reason: "out_of_range"}
	}
	return nil
}

// validateTaxRate は税区分を検証する。標準 10% と軽減 8% だけを認める。
func validateTaxRate(rate int) error {
	if rate != 10 && rate != 8 {
		return &platform.ValidationError{Field: "tax_rate", Reason: "invalid"}
	}
	return nil
}

// marshalAuditFields は監査ログの before / after に残す項目を JSON にする。
func marshalAuditFields(p Product) ([]byte, error) {
	return json.Marshal(map[string]any{
		"code":       p.Code,
		"name":       p.Name,
		"unit":       p.Unit,
		"list_price": p.ListPrice,
		"tax_rate":   p.TaxRate,
		"status":     p.Status,
	})
}
