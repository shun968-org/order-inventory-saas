// Package product は商品(SKU)という業務のまとまりを持つ。
// 商品の管理のルールは Service に置き、保存先は Store の裏に置く。
package product

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/platform"
)

// 商品の操作に反したときのエラー。ハンドラはこれを HTTP の状態に変える。
var (
	// ErrNotFound は商品が見つからないこと(他テナントの商品を含む)を表す。
	ErrNotFound = fmt.Errorf("商品が見つからない: %w", platform.ErrNotFound)
	// ErrConflict は、同じコードの商品がすでにいることを表す。
	ErrConflict = fmt.Errorf("商品のコードがすでにある: %w", platform.ErrConflict)
	// ErrValidation は、入力が正しくないことを表す。詳細は ValidationError が持つ。
	// 業務パッケージ共通の platform.ErrValidation と同じ値を使う。
	ErrValidation = platform.ErrValidation
)

// ValidationError は、入力のどの項目がなぜ正しくないかを表す。
// 業務パッケージ共通の platform.ValidationError の別名。
type ValidationError = platform.ValidationError

// Status は商品の状態。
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

// Product は products テーブルの 1 行。
type Product struct {
	ID        string    `json:"id"`
	TenantID  string    `json:"-"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Unit      string    `json:"unit"`
	ListPrice int64     `json:"list_price"`
	TaxRate   int       `json:"tax_rate"`
	Status    Status    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ListParams は商品一覧のページの指定。
// Limit が 0 なら 20、Cursor が空なら先頭から返す。
// Cursor は直前のページの最後の要素の ID。
type ListParams struct {
	Limit  int
	Cursor string
}

// CreateInput は商品を登録するときの入力。
type CreateInput struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	Unit      string `json:"unit"`
	ListPrice int64  `json:"list_price"`
	TaxRate   int    `json:"tax_rate"`
}

// UpdateInput は商品を更新するときの入力。nil の項目は変えない。
type UpdateInput struct {
	Code      *string `json:"code"`
	Name      *string `json:"name"`
	Unit      *string `json:"unit"`
	ListPrice *int64  `json:"list_price"`
	TaxRate   *int    `json:"tax_rate"`
	Status    *Status `json:"status"`
}

// Store は商品の保存先。
// 変更系の Create / Update は監査ログの entry を同じトランザクションで記録する。
type Store interface {
	// Get はテナントの商品を返す。なければ(他テナントの ID でも)ErrNotFound。
	Get(ctx context.Context, tenantID, id string) (Product, error)
	// List はテナントの商品を created_at ASC, id ASC で返す。
	List(ctx context.Context, tenantID string, p ListParams) (items []Product, nextCursor string, err error)
	// Create は商品を作り、entry を監査ログに記録する。同じコードがいれば ErrConflict。
	Create(ctx context.Context, tenantID string, p Product, entry audit.Entry) error
	// Update は商品を更新し、entry を監査ログに記録する。いなければ ErrNotFound、同じコードがいれば ErrConflict。
	Update(ctx context.Context, tenantID string, p Product, entry audit.Entry) error
}

// MemoryStore はテスト用の商品の保存先。
type MemoryStore struct {
	mu       sync.Mutex
	products map[string]Product
	order    []string
	audit    *audit.MemoryStore
}

// NewMemoryStore は空の MemoryStore を作る。auditStore が nil なら監査ログは記録しない。
func NewMemoryStore(auditStore *audit.MemoryStore) *MemoryStore {
	return &MemoryStore{products: map[string]Product{}, audit: auditStore}
}

func (m *MemoryStore) Get(_ context.Context, tenantID, id string) (Product, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.products[id]
	if !ok || p.TenantID != tenantID {
		return Product{}, ErrNotFound
	}
	return p, nil
}

func (m *MemoryStore) List(_ context.Context, tenantID string, p ListParams) ([]Product, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	limit := p.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	filtered := make([]Product, 0, len(m.order))
	for _, id := range m.order {
		if m.products[id].TenantID == tenantID {
			filtered = append(filtered, m.products[id])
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
		for i, item := range filtered {
			if item.ID == p.Cursor {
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
		return []Product{}, "", nil
	}
	end := start + limit
	nextCursor := ""
	if end < len(filtered) {
		nextCursor = filtered[end-1].ID
	} else {
		end = len(filtered)
	}
	return append([]Product(nil), filtered[start:end]...), nextCursor, nil
}

func (m *MemoryStore) Create(_ context.Context, tenantID string, p Product, entry audit.Entry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.products {
		if existing.TenantID == tenantID && existing.Code == p.Code {
			return ErrConflict
		}
	}
	m.products[p.ID] = p
	m.order = append(m.order, p.ID)
	m.record(tenantID, entry)
	return nil
}

func (m *MemoryStore) Update(_ context.Context, tenantID string, p Product, entry audit.Entry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	existing, ok := m.products[p.ID]
	if !ok || existing.TenantID != tenantID {
		return ErrNotFound
	}
	for id, other := range m.products {
		if id != p.ID && other.TenantID == tenantID && other.Code == p.Code {
			return ErrConflict
		}
	}
	m.products[p.ID] = p
	m.record(tenantID, entry)
	return nil
}

func (m *MemoryStore) record(tenantID string, entry audit.Entry) {
	if m.audit == nil {
		return
	}
	if entry.TenantID == "" {
		entry.TenantID = tenantID
	}
	m.audit.Record(entry)
}
