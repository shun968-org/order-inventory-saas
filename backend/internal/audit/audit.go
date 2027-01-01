// Package audit は、誰がいつ何を変えたかの記録(監査ログ)を持つ。
// 記録は追記のみで、書き換えない。
package audit

import (
	"context"
	"encoding/json"
	"sort"
	"sync"
	"time"

	"example.com/order-inventory-saas/internal/platform"
)

// 監査ログの操作の名前。
const (
	ActionTenantCreated         = "tenant.created"
	ActionUserCreated           = "user.created"
	ActionUserUpdated           = "user.updated"
	ActionCustomerCreated       = "customer.created"
	ActionCustomerUpdated       = "customer.updated"
	ActionCustomerPricesUpdated = "customer_prices.updated"
	ActionProductCreated        = "product.created"
	ActionProductUpdated        = "product.updated"
	ActionWarehouseCreated      = "warehouse.created"
	ActionWarehouseUpdated      = "warehouse.updated"
	ActionStockReceived         = "stock.received"
	ActionStockAdjusted         = "stock.adjusted"
	ActionOrderCreated          = "order.created"
	ActionOrderUpdated          = "order.updated"
	ActionOrderConfirmed        = "order.confirmed"
	ActionOrderCancelled        = "order.cancelled"
	ActionShipmentCreated       = "shipment.created"
	ActionShipmentUpdated       = "shipment.updated"
	ActionShipmentShipped       = "shipment.shipped"
	ActionClosingExecuted       = "closing.executed"
	ActionInvoiceIssued         = "invoice.issued"
	ActionInvoicePDFGenerated   = "invoice.pdf_generated"
)

// 監査ログの対象の種類。
const (
	EntityTenant     = "tenant"
	EntityUser       = "user"
	EntityCustomer   = "customer"
	EntityProduct    = "product"
	EntityWarehouse  = "warehouse"
	EntityStock      = "stock"
	EntitySalesOrder = "sales_order"
	EntityShipment   = "shipment"
	EntityClosing    = "closing"
	EntityInvoice    = "invoice"
)

// Entry は監査ログの 1 件。
// Before / After は変更前後の JSON で、無ければ nil。
type Entry struct {
	ID         string          `json:"id"`
	TenantID   string          `json:"-"`
	ActorID    string          `json:"actor_user_id"`
	Action     string          `json:"action"`
	EntityType string          `json:"entity_type"`
	EntityID   string          `json:"entity_id"`
	Before     json.RawMessage `json:"before"`
	After      json.RawMessage `json:"after"`
	CreatedAt  time.Time       `json:"created_at"`
}

// Filter は監査ログの一覧の絞り込み。
// Limit が 0 なら 20、Cursor が空なら先頭から返す。
// Cursor は直前のページの最後の要素の ID。
// From / To はゼロ値なら指定なしで、CreatedAt >= From かつ CreatedAt < To で絞る。
type Filter struct {
	EntityType string
	EntityID   string
	From       time.Time
	To         time.Time
	Limit      int
	Cursor     string
}

// Store は監査ログの一覧を返す境界。記録は InsertTx で行う。
type Store interface {
	// List はテナントの監査ログを新しい順(created_at DESC, id DESC)に返す。
	// 続きがあれば nextCursor に最後の要素の ID を入れる。
	List(ctx context.Context, tenantID string, f Filter) (items []Entry, nextCursor string, err error)
}

// InsertTx は、テナントのトランザクションの中で監査ログを 1 件書き込む。
// 変更と同じトランザクションで呼び、変更がロールバックされたら記録も残らないようにする。
func InsertTx(ctx context.Context, tx platform.TenantTx, e Entry) error {
	var actorID any
	if e.ActorID != "" {
		actorID = e.ActorID
	}
	var before, after any
	if len(e.Before) > 0 {
		before = e.Before
	}
	if len(e.After) > 0 {
		after = e.After
	}
	_, err := tx.Exec(ctx, `INSERT INTO audit_logs
		(tenant_id, id, actor_user_id, action, entity_type, entity_id, before, after, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		e.ID, actorID, e.Action, e.EntityType, e.EntityID, before, after, e.CreatedAt)
	return err
}

// MemoryStore はテスト用の監査ログの保存先。List と Record を持つ。
type MemoryStore struct {
	mu      sync.Mutex
	entries []Entry
}

// NewMemoryStore は空の MemoryStore を作る。
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{}
}

// Record は監査ログを 1 件追記する。CreatedAt が空なら現在時刻(UTC)にする。
func (m *MemoryStore) Record(e Entry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now().UTC()
	}
	m.entries = append(m.entries, cloneEntry(e))
}

// Entries は記録した監査ログの写しを返す(テストの確認用)。
func (m *MemoryStore) Entries() []Entry {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Entry, len(m.entries))
	for i, e := range m.entries {
		out[i] = cloneEntry(e)
	}
	return out
}

func cloneEntry(e Entry) Entry {
	c := e
	if e.Before != nil {
		c.Before = append(json.RawMessage(nil), e.Before...)
	}
	if e.After != nil {
		c.After = append(json.RawMessage(nil), e.After...)
	}
	return c
}

// List は Store のメモリ実装。
func (m *MemoryStore) List(_ context.Context, tenantID string, f Filter) ([]Entry, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	limit := f.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	filtered := make([]Entry, 0, len(m.entries))
	for _, e := range m.entries {
		if e.TenantID != tenantID {
			continue
		}
		if f.EntityType != "" && e.EntityType != f.EntityType {
			continue
		}
		if f.EntityID != "" && e.EntityID != f.EntityID {
			continue
		}
		if !f.From.IsZero() && e.CreatedAt.Before(f.From) {
			continue
		}
		if !f.To.IsZero() && !e.CreatedAt.Before(f.To) {
			continue
		}
		filtered = append(filtered, e)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		if !filtered[i].CreatedAt.Equal(filtered[j].CreatedAt) {
			return filtered[i].CreatedAt.After(filtered[j].CreatedAt)
		}
		return filtered[i].ID > filtered[j].ID
	})

	start := 0
	if f.Cursor != "" {
		idx := -1
		for i, e := range filtered {
			if e.ID == f.Cursor {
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
		return []Entry{}, "", nil
	}
	end := start + limit
	nextCursor := ""
	if end < len(filtered) {
		nextCursor = filtered[end-1].ID
	} else {
		end = len(filtered)
	}
	items := make([]Entry, 0, end-start)
	for _, e := range filtered[start:end] {
		items = append(items, cloneEntry(e))
	}
	return items, nextCursor, nil
}
