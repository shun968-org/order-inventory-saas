package customer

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

// maxCodeLength は取引先コードの最大文字数。
const maxCodeLength = 64

// Service は取引先と取引先別単価の管理のルールを持つ。
// 権限の確認と入力の検証を行い、保存と監査ログは Store に任せる。
type Service struct {
	store Store
}

// NewService は Store を使う Service を作る。
func NewService(store Store) *Service {
	return &Service{store: store}
}

// List はテナントの取引先を返す。すべてのロールが呼べる。
func (s *Service) List(ctx context.Context, actor platform.Actor, p ListParams) ([]Customer, string, error) {
	return s.store.List(ctx, actor.TenantID, p)
}

// Get は取引先を単価つきで返す。すべてのロールが呼べる。
func (s *Service) Get(ctx context.Context, actor platform.Actor, id string) (Customer, error) {
	return s.store.Get(ctx, actor.TenantID, id)
}

// Create は取引先を登録する。管理者と営業だけが呼べる。
func (s *Service) Create(ctx context.Context, actor platform.Actor, in CreateInput) (Customer, error) {
	if !canEdit(actor) {
		return Customer{}, platform.ErrForbidden
	}

	code, err := validateCode(in.Code)
	if err != nil {
		return Customer{}, err
	}
	name, err := validateName(in.Name)
	if err != nil {
		return Customer{}, err
	}
	if err := validateClosingDay(in.ClosingDay); err != nil {
		return Customer{}, err
	}
	if err := validatePaymentTermsDays(in.PaymentTermsDays); err != nil {
		return Customer{}, err
	}
	if err := validateCreditLimit(in.CreditLimit); err != nil {
		return Customer{}, err
	}

	now := time.Now().UTC()
	c := Customer{
		ID:               uuid.NewString(),
		TenantID:         actor.TenantID,
		Code:             code,
		Name:             name,
		BillingAddress:   strings.TrimSpace(in.BillingAddress),
		ClosingDay:       in.ClosingDay,
		PaymentTermsDays: in.PaymentTermsDays,
		CreditLimit:      in.CreditLimit,
		Status:           StatusActive,
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	after, err := json.Marshal(customerAuditFields(c))
	if err != nil {
		return Customer{}, err
	}
	entry := audit.Entry{
		ID:         uuid.NewString(),
		Action:     audit.ActionCustomerCreated,
		ActorID:    actor.UserID,
		TenantID:   actor.TenantID,
		EntityType: audit.EntityCustomer,
		EntityID:   c.ID,
		After:      after,
		CreatedAt:  now,
	}
	if err := s.store.Create(ctx, actor.TenantID, c, entry); err != nil {
		return Customer{}, err
	}
	return c, nil
}

// Update は取引先の項目を変更する。管理者と営業だけが呼べる。
func (s *Service) Update(ctx context.Context, actor platform.Actor, id string, in UpdateInput) (Customer, error) {
	if !canEdit(actor) {
		return Customer{}, platform.ErrForbidden
	}
	current, err := s.store.Get(ctx, actor.TenantID, id)
	if err != nil {
		return Customer{}, err
	}

	next := current
	if in.Code != nil {
		code, err := validateCode(*in.Code)
		if err != nil {
			return Customer{}, err
		}
		next.Code = code
	}
	if in.Name != nil {
		name, err := validateName(*in.Name)
		if err != nil {
			return Customer{}, err
		}
		next.Name = name
	}
	if in.BillingAddress != nil {
		next.BillingAddress = strings.TrimSpace(*in.BillingAddress)
	}
	if in.ClosingDay != nil {
		if err := validateClosingDay(*in.ClosingDay); err != nil {
			return Customer{}, err
		}
		next.ClosingDay = *in.ClosingDay
	}
	if in.PaymentTermsDays != nil {
		if err := validatePaymentTermsDays(*in.PaymentTermsDays); err != nil {
			return Customer{}, err
		}
		next.PaymentTermsDays = *in.PaymentTermsDays
	}
	if in.CreditLimit != nil {
		if err := validateCreditLimit(*in.CreditLimit); err != nil {
			return Customer{}, err
		}
		next.CreditLimit = *in.CreditLimit
	}
	if in.Status != nil {
		if !in.Status.Valid() {
			return Customer{}, &ValidationError{Field: "status", Reason: "invalid"}
		}
		next.Status = *in.Status
	}

	// 変更がなければ書き込まず、監査ログも残さない。
	if next.Code == current.Code &&
		next.Name == current.Name &&
		next.BillingAddress == current.BillingAddress &&
		next.ClosingDay == current.ClosingDay &&
		next.PaymentTermsDays == current.PaymentTermsDays &&
		next.CreditLimit == current.CreditLimit &&
		next.Status == current.Status {
		return current, nil
	}

	now := time.Now().UTC()
	next.UpdatedAt = now
	before, err := json.Marshal(customerAuditFields(current))
	if err != nil {
		return Customer{}, err
	}
	after, err := json.Marshal(customerAuditFields(next))
	if err != nil {
		return Customer{}, err
	}
	entry := audit.Entry{
		ID:         uuid.NewString(),
		Action:     audit.ActionCustomerUpdated,
		ActorID:    actor.UserID,
		TenantID:   actor.TenantID,
		EntityType: audit.EntityCustomer,
		EntityID:   id,
		Before:     before,
		After:      after,
		CreatedAt:  now,
	}
	if err := s.store.Update(ctx, actor.TenantID, next, entry); err != nil {
		return Customer{}, err
	}
	return next, nil
}

// PutPrices は取引先の単価を items の一覧で置き換える。管理者と営業だけが呼べる。
// items が空なら単価をすべて削除する。
func (s *Service) PutPrices(ctx context.Context, actor platform.Actor, customerID string, items []PriceInput) ([]CustomerPrice, error) {
	if !canEdit(actor) {
		return nil, platform.ErrForbidden
	}

	prices := make([]CustomerPrice, 0, len(items))
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		productID := strings.TrimSpace(item.ProductID)
		if productID == "" {
			return nil, &ValidationError{Field: "product_id", Reason: "required"}
		}
		if seen[productID] {
			return nil, &ValidationError{Field: "product_id", Reason: "duplicate"}
		}
		seen[productID] = true
		if item.UnitPrice < 0 {
			return nil, &ValidationError{Field: "unit_price", Reason: "out_of_range"}
		}
		prices = append(prices, CustomerPrice{ProductID: productID, UnitPrice: item.UnitPrice})
	}

	now := time.Now().UTC()
	after, err := json.Marshal(struct {
		Items []CustomerPrice `json:"items"`
	}{Items: prices})
	if err != nil {
		return nil, err
	}
	entry := audit.Entry{
		ID:         uuid.NewString(),
		Action:     audit.ActionCustomerPricesUpdated,
		ActorID:    actor.UserID,
		TenantID:   actor.TenantID,
		EntityType: audit.EntityCustomer,
		EntityID:   customerID,
		After:      after,
		CreatedAt:  now,
	}
	if err := s.store.ReplacePrices(ctx, actor.TenantID, customerID, prices, entry); err != nil {
		return nil, err
	}
	return prices, nil
}

// canEdit は取引先のマスタを編集できるロールかを返す。
func canEdit(actor platform.Actor) bool {
	return actor.HasRole(platform.RoleAdmin, platform.RoleSales)
}

// customerAuditFields は監査ログの before / after に入れる取引先の項目を返す。
func customerAuditFields(c Customer) map[string]any {
	return map[string]any{
		"code":               c.Code,
		"name":               c.Name,
		"billing_address":    c.BillingAddress,
		"closing_day":        c.ClosingDay,
		"payment_terms_days": c.PaymentTermsDays,
		"credit_limit":       c.CreditLimit,
		"status":             c.Status,
	}
}

func validateCode(raw string) (string, error) {
	code := strings.TrimSpace(raw)
	if code == "" {
		return "", &ValidationError{Field: "code", Reason: "required"}
	}
	if utf8.RuneCountInString(code) > maxCodeLength {
		return "", &ValidationError{Field: "code", Reason: "too_long"}
	}
	return code, nil
}

func validateName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", &ValidationError{Field: "name", Reason: "required"}
	}
	return name, nil
}

func validateClosingDay(v int) error {
	if v < 1 || v > 31 {
		return &ValidationError{Field: "closing_day", Reason: "out_of_range"}
	}
	return nil
}

func validatePaymentTermsDays(v int) error {
	if v < 0 {
		return &ValidationError{Field: "payment_terms_days", Reason: "out_of_range"}
	}
	return nil
}

func validateCreditLimit(v int64) error {
	if v < 0 {
		return &ValidationError{Field: "credit_limit", Reason: "out_of_range"}
	}
	return nil
}
