// Package tenant はテナント(販売元の企業)を持つ。
package tenant

import (
	"context"
	"errors"
	"sync"
	"time"

	"example.com/order-inventory-saas/internal/audit"
)

// ErrNotFound はテナントが見つからないことを表す。
var ErrNotFound = errors.New("テナントが見つからない")

// StatusActive は有効なテナントを表す。
const StatusActive = "active"

// Tenant は tenants テーブルの 1 行。
type Tenant struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Store はテナントの保存先。テナントはまだ tenant_id を持たないので、
// テナントに紐づかない操作として扱う。作成時の監査ログは entry で受け取り、同じトランザクションで記録する。
type Store interface {
	// Create はテナントを作り、entry を監査ログに記録する。
	Create(ctx context.Context, t Tenant, entry audit.Entry) error
	// GetByID は ID のテナントを返す。なければ ErrNotFound。
	GetByID(ctx context.Context, id string) (Tenant, error)
	// Any はテナントが 1 件以上あるかを返す。
	Any(ctx context.Context) (bool, error)
}

// MemoryStore はテスト用のテナントの保存先。
type MemoryStore struct {
	mu      sync.Mutex
	tenants map[string]Tenant
	order   []string
	audit   *audit.MemoryStore
}

// NewMemoryStore は空の MemoryStore を作る。auditStore が nil なら監査ログは記録しない。
func NewMemoryStore(auditStore *audit.MemoryStore) *MemoryStore {
	return &MemoryStore{tenants: map[string]Tenant{}, audit: auditStore}
}

func (m *MemoryStore) Create(_ context.Context, t Tenant, entry audit.Entry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, exists := m.tenants[t.ID]; exists {
		return errors.New("同じ ID のテナントがすでにある")
	}
	m.tenants[t.ID] = t
	m.order = append(m.order, t.ID)
	if m.audit != nil {
		if entry.TenantID == "" {
			entry.TenantID = t.ID
		}
		m.audit.Record(entry)
	}
	return nil
}

func (m *MemoryStore) GetByID(_ context.Context, id string) (Tenant, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tenants[id]
	if !ok {
		return Tenant{}, ErrNotFound
	}
	return t, nil
}

func (m *MemoryStore) Any(_ context.Context) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.order) > 0, nil
}
