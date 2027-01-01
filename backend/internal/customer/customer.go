// Package customer は取引先(得意先)と取引先別単価という業務のまとまりを持つ。
// 取引先の管理のルールは Service に置き、保存先は Store の裏に置く。
package customer

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/platform"
)

// 取引先の操作に反したときのエラー。ハンドラはこれを HTTP の状態に変える。
var (
	// ErrNotFound は取引先が見つからないこと(他テナントの ID を含む)を表す。
	ErrNotFound = fmt.Errorf("取引先が見つからない: %w", platform.ErrNotFound)
	// ErrConflict は同じコードの取引先がすでにあることを表す。
	ErrConflict = fmt.Errorf("取引先のコードがすでにある: %w", platform.ErrConflict)
)

// ValidationError は入力のどの項目がなぜ正しくないかを表す。
// 業務パッケージ共通の platform.ValidationError の別名。
type ValidationError = platform.ValidationError

// Status は取引先の状態。
type Status string

const (
	StatusActive   Status = "active"
	StatusDisabled Status = "disabled"
)

// Valid は、定義済みの状態かどうかを返す。
func (s Status) Valid() bool {
	switch s {
	case StatusActive, StatusDisabled:
		return true
	}
	return false
}

// Customer は customers テーブルの 1 行。
// TenantID は API のレスポンスに出さない。
type Customer struct {
	ID               string          `json:"id"`
	TenantID         string          `json:"-"`
	Code             string          `json:"code"`
	Name             string          `json:"name"`
	BillingAddress   string          `json:"billing_address"`
	ClosingDay       int             `json:"closing_day"`
	PaymentTermsDays int             `json:"payment_terms_days"`
	CreditLimit      int64           `json:"credit_limit"`
	Status           Status          `json:"status"`
	Prices           []CustomerPrice `json:"prices,omitempty"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
}

// CustomerPrice は取引先と商品の組ごとの単価。未登録なら商品の標準単価を使う(R1)。
type CustomerPrice struct {
	ProductID string `json:"product_id"`
	UnitPrice int64  `json:"unit_price"`
}

// ListParams は取引先一覧のページの指定。
// Limit が 0 なら 20、Cursor が空なら先頭から返す。
// Cursor は直前のページの最後の要素の ID。
type ListParams struct {
	Limit  int
	Cursor string
}

// CreateInput は取引先を登録するときの入力。
type CreateInput struct {
	Code             string `json:"code"`
	Name             string `json:"name"`
	BillingAddress   string `json:"billing_address"`
	ClosingDay       int    `json:"closing_day"`
	PaymentTermsDays int    `json:"payment_terms_days"`
	CreditLimit      int64  `json:"credit_limit"`
}

// UpdateInput は取引先を更新するときの入力。nil の項目は変えない。
type UpdateInput struct {
	Code             *string `json:"code"`
	Name             *string `json:"name"`
	BillingAddress   *string `json:"billing_address"`
	ClosingDay       *int    `json:"closing_day"`
	PaymentTermsDays *int    `json:"payment_terms_days"`
	CreditLimit      *int64  `json:"credit_limit"`
	Status           *Status `json:"status"`
}

// PriceInput は取引先別単価の 1 件の入力。
type PriceInput struct {
	ProductID string `json:"product_id"`
	UnitPrice int64  `json:"unit_price"`
}

// Store は取引先の保存先。
// 変更系の Create / Update / ReplacePrices は監査ログの entry を同じトランザクションで記録する。
type Store interface {
	// Get はテナントの取引先を単価つきで返す。なければ(他テナントの ID でも)ErrNotFound。
	Get(ctx context.Context, tenantID, id string) (Customer, error)
	// List はテナントの取引先を created_at ASC, id ASC で返す。
	List(ctx context.Context, tenantID string, p ListParams) (items []Customer, nextCursor string, err error)
	// Create は取引先を作り、entry を監査ログに記録する。同じコードがいれば ErrConflict。
	Create(ctx context.Context, tenantID string, c Customer, entry audit.Entry) error
	// Update は取引先を更新し、entry を監査ログに記録する。いなければ ErrNotFound、同じコードがいれば ErrConflict。
	Update(ctx context.Context, tenantID string, c Customer, entry audit.Entry) error
	// ReplacePrices は取引先の単価を prices の一覧で置き換え、entry を監査ログに記録する。
	// 取引先がいなければ ErrNotFound。存在しない商品は ValidationError{Field: "product_id", Reason: "not_found"}。
	ReplacePrices(ctx context.Context, tenantID, customerID string, prices []CustomerPrice, entry audit.Entry) error
}

// MemoryStore はテスト用の取引先の保存先。
type MemoryStore struct {
	mu        sync.Mutex
	customers map[string]Customer
	prices    map[string][]CustomerPrice
	order     []string
	audit     *audit.MemoryStore
}

// NewMemoryStore は空の MemoryStore を作る。auditStore が nil なら監査ログは記録しない。
func NewMemoryStore(auditStore *audit.MemoryStore) *MemoryStore {
	return &MemoryStore{
		customers: map[string]Customer{},
		prices:    map[string][]CustomerPrice{},
		audit:     auditStore,
	}
}

func (m *MemoryStore) Get(_ context.Context, tenantID, id string) (Customer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.customers[id]
	if !ok || c.TenantID != tenantID {
		return Customer{}, ErrNotFound
	}
	return m.withPrices(c), nil
}

func (m *MemoryStore) List(_ context.Context, tenantID string, p ListParams) ([]Customer, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	limit := p.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	filtered := make([]Customer, 0, len(m.order))
	for _, id := range m.order {
		if m.customers[id].TenantID == tenantID {
			filtered = append(filtered, m.customers[id])
		}
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		if !filtered[i].CreatedAt.Equal(filtered[j].CreatedAt) {
			return filtered[i].CreatedAt.Before(filtered[j].CreatedAt)
		}
		return filtered[i].ID < filtered[j].ID
	})

	start := 0
	if p.Cursor != "" {
		idx := -1
		for i, c := range filtered {
			if c.ID == p.Cursor {
				idx = i
				break
			}
		}
		if idx < 0 {
			return nil, "", platform.ErrInvalidCursor
		}
		start = idx + 1
	}
	if start >= len(filtered) {
		return []Customer{}, "", nil
	}
	end := start + limit
	nextCursor := ""
	if end < len(filtered) {
		nextCursor = filtered[end-1].ID
	} else {
		end = len(filtered)
	}
	items := make([]Customer, 0, end-start)
	for _, c := range filtered[start:end] {
		items = append(items, c)
	}
	return items, nextCursor, nil
}

func (m *MemoryStore) Create(_ context.Context, tenantID string, c Customer, entry audit.Entry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.customers {
		if existing.TenantID == tenantID && existing.Code == c.Code {
			return ErrConflict
		}
	}
	c.TenantID = tenantID
	c.Prices = nil
	m.customers[c.ID] = c
	m.order = append(m.order, c.ID)
	m.record(tenantID, entry)
	return nil
}

func (m *MemoryStore) Update(_ context.Context, tenantID string, c Customer, entry audit.Entry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	existing, ok := m.customers[c.ID]
	if !ok || existing.TenantID != tenantID {
		return ErrNotFound
	}
	for id, other := range m.customers {
		if id != c.ID && other.TenantID == tenantID && other.Code == c.Code {
			return ErrConflict
		}
	}
	c.TenantID = tenantID
	c.Prices = nil
	m.customers[c.ID] = c
	m.record(tenantID, entry)
	return nil
}

func (m *MemoryStore) ReplacePrices(_ context.Context, tenantID, customerID string, prices []CustomerPrice, entry audit.Entry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.customers[customerID]
	if !ok || c.TenantID != tenantID {
		return ErrNotFound
	}
	// メモリ実装では商品の存在は確かめない。
	m.prices[customerID] = append([]CustomerPrice(nil), prices...)
	m.record(tenantID, entry)
	return nil
}

// withPrices は取引先に単価の写しを付けて返す。m.mu を取った状態で呼ぶ。
func (m *MemoryStore) withPrices(c Customer) Customer {
	prices := m.prices[c.ID]
	if len(prices) == 0 {
		c.Prices = nil
		return c
	}
	c.Prices = append([]CustomerPrice(nil), prices...)
	return c
}

func (m *MemoryStore) record(tenantID string, entry audit.Entry) {
	if m.audit == nil {
		return
	}
	// 操作名の無い entry は、テストの下準備で保存先へ直接入れるときのもの。記録しない。
	if entry.Action == "" {
		return
	}
	if entry.TenantID == "" {
		entry.TenantID = tenantID
	}
	m.audit.Record(entry)
}
