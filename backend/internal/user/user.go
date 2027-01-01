// Package user はユーザー、ロール、状態という業務のまとまりを持つ。
// ユーザーの管理のルールは Service に置き、保存先は Store の裏に置く。
package user

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/platform"
)

// ユーザーの操作に反したときのエラー。ハンドラはこれを HTTP の状態に変える。
var (
	// ErrNotFound はユーザーが見つからないこと(他テナントのユーザーを含む)を表す。
	ErrNotFound = errors.New("ユーザーが見つからない")
	// ErrForbidden は、その人のロールでは操作できないことを表す。
	ErrForbidden = errors.New("権限がない")
	// ErrValidation は、入力が正しくないことを表す。詳細は ValidationError が持つ。
	// 業務パッケージ共通の platform.ErrValidation と同じ値を使う。
	ErrValidation = platform.ErrValidation
	// ErrConflict は、同じメールのユーザーがすでにいることを表す。
	ErrConflict = errors.New("すでに登録されている")
	// ErrSelfChange は、自分自身のロールや状態を変更しようとしたことを表す。
	ErrSelfChange = errors.New("自分自身は変更できない")
	// ErrLastAdmin は、最後の有効な管理者を降格・無効化しようとしたことを表す。
	ErrLastAdmin = errors.New("最後の管理者は変更できない")
)

// ValidationError は、入力のどの項目がなぜ正しくないかを表す。
// 業務パッケージ共通の platform.ValidationError の別名。
type ValidationError = platform.ValidationError

// Role はユーザーに 1 つだけ割り当てるロール。
// 権限は強さの順ではなく、操作ごとに決まる(docs/domain-model.md のロールと権限の表)。
type Role string

const (
	RoleAdmin     Role = "admin"
	RoleSales     Role = "sales"
	RoleWarehouse Role = "warehouse"
)

// Valid は、定義済みのロールかどうかを返す。
func (r Role) Valid() bool {
	switch r {
	case RoleAdmin, RoleSales, RoleWarehouse:
		return true
	}
	return false
}

// Status はユーザーの状態。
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

// User は users テーブルの 1 行。
type User struct {
	ID          string     `json:"id"`
	TenantID    string     `json:"tenant_id"`
	Email       string     `json:"email"`
	DisplayName string     `json:"display_name"`
	Role        Role       `json:"role"`
	Status      Status     `json:"status"`
	LastLoginAt *time.Time `json:"last_login_at"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// Actor は操作する人。操作のルールはこの人のロールと所属テナントで決める。
type Actor struct {
	UserID   string
	TenantID string
	Email    string
	Role     Role
}

// ListParams はユーザー一覧のページの指定。
// Limit が 0 なら 20、Cursor が空なら先頭から返す。
// Cursor は直前のページの最後の要素の ID。
type ListParams struct {
	Limit  int
	Cursor string
}

// InviteInput はユーザーを登録するときの入力。
type InviteInput struct {
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Role        Role   `json:"role"`
}

// UpdateInput はユーザーを更新するときの入力。nil の項目は変えない。
type UpdateInput struct {
	DisplayName *string `json:"display_name"`
	Role        *Role   `json:"role"`
	Status      *Status `json:"status"`
}

// Store はユーザーの保存先。
// 変更系の Create / Update は監査ログの entry を同じトランザクションで記録する。
type Store interface {
	// GetByID はテナントのユーザーを返す。なければ(他テナントの ID でも)ErrNotFound。
	GetByID(ctx context.Context, tenantID, id string) (User, error)
	// GetByEmail はメールでユーザーを返す(ログインで使う。メールは全体で一意)。
	GetByEmail(ctx context.Context, email string) (User, error)
	// List はテナントのユーザーを created_at ASC, id ASC で返す。
	List(ctx context.Context, tenantID string, p ListParams) (items []User, nextCursor string, err error)
	// Create はユーザーを作り、entry を監査ログに記録する。同じメールがいれば ErrConflict。
	Create(ctx context.Context, u User, entry audit.Entry) error
	// Update はユーザーを更新し、entry を監査ログに記録する。いなければ ErrNotFound。
	Update(ctx context.Context, u User, entry audit.Entry) error
	// CountActiveAdmins はテナントの有効な管理者の人数を返す。
	CountActiveAdmins(ctx context.Context, tenantID string) (int, error)
}

// NormalizeEmail は、保存と検索で同じ表記になるようにそろえる。
func NormalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// MemoryStore はテスト用のユーザーの保存先。
type MemoryStore struct {
	mu    sync.Mutex
	users map[string]User
	order []string
	audit *audit.MemoryStore
}

// NewMemoryStore は空の MemoryStore を作る。auditStore が nil なら監査ログは記録しない。
func NewMemoryStore(auditStore *audit.MemoryStore) *MemoryStore {
	return &MemoryStore{users: map[string]User{}, audit: auditStore}
}

func (m *MemoryStore) GetByID(_ context.Context, tenantID, id string) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	u, ok := m.users[id]
	if !ok || u.TenantID != tenantID {
		return User{}, ErrNotFound
	}
	return u, nil
}

func (m *MemoryStore) GetByEmail(_ context.Context, email string) (User, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	normalized := NormalizeEmail(email)
	for _, id := range m.order {
		if m.users[id].Email == normalized {
			return m.users[id], nil
		}
	}
	return User{}, ErrNotFound
}

func (m *MemoryStore) List(_ context.Context, tenantID string, p ListParams) ([]User, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	limit := p.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	filtered := make([]User, 0, len(m.order))
	for _, id := range m.order {
		if m.users[id].TenantID == tenantID {
			filtered = append(filtered, m.users[id])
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
		for i, u := range filtered {
			if u.ID == p.Cursor {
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
		return []User{}, "", nil
	}
	end := start + limit
	nextCursor := ""
	if end < len(filtered) {
		nextCursor = filtered[end-1].ID
	} else {
		end = len(filtered)
	}
	return append([]User(nil), filtered[start:end]...), nextCursor, nil
}

func (m *MemoryStore) Create(_ context.Context, u User, entry audit.Entry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.users {
		if existing.Email == u.Email {
			return ErrConflict
		}
	}
	m.users[u.ID] = u
	m.order = append(m.order, u.ID)
	m.record(u.TenantID, entry)
	return nil
}

func (m *MemoryStore) Update(_ context.Context, u User, entry audit.Entry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, ok := m.users[u.ID]; !ok {
		return ErrNotFound
	}
	m.users[u.ID] = u
	m.record(u.TenantID, entry)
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

func (m *MemoryStore) CountActiveAdmins(_ context.Context, tenantID string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, u := range m.users {
		if u.TenantID == tenantID && u.Role == RoleAdmin && u.Status == StatusActive {
			n++
		}
	}
	return n, nil
}
