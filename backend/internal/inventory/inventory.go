// Package inventory は倉庫、在庫、入荷、棚卸調整という業務のまとまりを持つ。
// 業務のルールは Service に置き、保存先は Store の裏に置く。
package inventory

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/platform"
)

// 在庫の操作に反したときのエラー。ハンドラはこれを HTTP の状態に変える。
var (
	// ErrNotFound は、倉庫・在庫が見つからないこと(他テナントのデータを含む)を表す。
	ErrNotFound = fmt.Errorf("見つからない: %w", platform.ErrNotFound)
	// ErrConflict は、同じ倉庫コードがすでにあることを表す。
	ErrConflict = fmt.Errorf("コードがすでにある: %w", platform.ErrConflict)
)

// ValidationError は、入力のどの項目がなぜ正しくないかを表す。
// 業務パッケージ共通の platform.ValidationError の別名。
type ValidationError = platform.ValidationError

// Status は倉庫の状態。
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

// Warehouse は warehouses テーブルの 1 行。
type Warehouse struct {
	ID        string    `json:"id"`
	TenantID  string    `json:"-"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	Status    Status    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Stock は倉庫と商品の組ごとの在庫。利用可能在庫は on_hand - allocated で求める。
type Stock struct {
	WarehouseID   string `json:"warehouse_id"`
	WarehouseCode string `json:"warehouse_code"`
	WarehouseName string `json:"warehouse_name"`
	ProductID     string `json:"product_id"`
	ProductCode   string `json:"product_code"`
	ProductName   string `json:"product_name"`
	Unit          string `json:"unit"`
	OnHand        int64  `json:"on_hand"`
	Allocated     int64  `json:"allocated"`
	Available     int64  `json:"available"`
}

// AllocationView は在庫詳細に載せる有効な引当の内訳。
type AllocationView struct {
	ID           string    `json:"id"`
	SalesOrderID string    `json:"sales_order_id"`
	OrderNo      string    `json:"order_no"`
	Quantity     int64     `json:"quantity"`
	CreatedAt    time.Time `json:"created_at"`
}

// StockDetail は在庫の詳細。Stock の項目に有効な引当の内訳を加える。
type StockDetail struct {
	Stock
	Allocations []AllocationView `json:"allocations"`
}

// GoodsReceipt は goods_receipts テーブルの 1 行。
// ReceivedOn は "YYYY-MM-DD" の文字列。
type GoodsReceipt struct {
	ID          string    `json:"id"`
	TenantID    string    `json:"-"`
	WarehouseID string    `json:"warehouse_id"`
	ProductID   string    `json:"product_id"`
	Quantity    int64     `json:"quantity"`
	ReceivedOn  string    `json:"received_on"`
	Note        string    `json:"note"`
	CreatedBy   string    `json:"created_by"`
	CreatedAt   time.Time `json:"created_at"`
}

// StockAdjustment は stock_adjustments テーブルの 1 行。
type StockAdjustment struct {
	ID           string    `json:"id"`
	TenantID     string    `json:"-"`
	WarehouseID  string    `json:"warehouse_id"`
	ProductID    string    `json:"product_id"`
	OnHandBefore int64     `json:"on_hand_before"`
	OnHandAfter  int64     `json:"on_hand_after"`
	Reason       string    `json:"reason"`
	CreatedBy    string    `json:"created_by"`
	CreatedAt    time.Time `json:"created_at"`
}

// ListParams は倉庫一覧のページの指定。
// Limit が 0 なら 20、Cursor が空なら先頭から返す。
// Cursor は直前のページの最後の要素の ID。
type ListParams struct {
	Limit  int
	Cursor string
}

// CreateWarehouseInput は倉庫を登録するときの入力。
type CreateWarehouseInput struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// UpdateWarehouseInput は倉庫を更新するときの入力。nil の項目は変えない。
type UpdateWarehouseInput struct {
	Name   *string `json:"name"`
	Status *Status `json:"status"`
}

// StockFilter は在庫一覧の絞り込みとページの指定。
// Limit が 0 なら 20、Cursor が空なら先頭から返す。
// Cursor は直前のページの最後の在庫行の ID。
type StockFilter struct {
	WarehouseID string
	ProductID   string
	AvailableLt *int64
	Limit       int
	Cursor      string
}

// ReceiptFilter は入荷・棚卸調整の一覧の絞り込みとページの指定。
// Limit が 0 なら 20、Cursor が空なら先頭から返す。
// Cursor は直前のページの最後の要素の ID。
type ReceiptFilter struct {
	WarehouseID string
	ProductID   string
	Limit       int
	Cursor      string
}

// ReceiveInput は入荷を登録するときの入力。
type ReceiveInput struct {
	WarehouseID string `json:"warehouse_id"`
	ProductID   string `json:"product_id"`
	Quantity    int64  `json:"quantity"`
	ReceivedOn  string `json:"received_on"`
	Note        string `json:"note"`
}

// AdjustInput は棚卸調整を登録するときの入力。
type AdjustInput struct {
	WarehouseID string `json:"warehouse_id"`
	ProductID   string `json:"product_id"`
	OnHandAfter int64  `json:"on_hand_after"`
	Reason      string `json:"reason"`
}

// Store は倉庫・在庫・入荷・棚卸調整の保存先。
// 在庫を変える操作(ReceiveGoods / AdjustStock)は、在庫行のロックと監査ログの記録を
// 同じトランザクションで行う。倉庫の Create / Update は Service が作った監査ログの entry を記録する。
type Store interface {
	// ListWarehouses はテナントの倉庫を created_at ASC, id ASC で返す。
	ListWarehouses(ctx context.Context, tenantID string, p ListParams) (items []Warehouse, nextCursor string, err error)
	// GetWarehouse はテナントの倉庫を返す。なければ(他テナントの ID でも)ErrNotFound。
	GetWarehouse(ctx context.Context, tenantID, id string) (Warehouse, error)
	// CreateWarehouse は倉庫を作り、entry を監査ログに記録する。同じコードがいれば ErrConflict。
	CreateWarehouse(ctx context.Context, w Warehouse, entry audit.Entry) error
	// UpdateWarehouse は倉庫を更新し、entry を監査ログに記録する。いなければ ErrNotFound。
	UpdateWarehouse(ctx context.Context, w Warehouse, entry audit.Entry) error

	// ListStocks は在庫を倉庫コード ASC、商品コード ASC、在庫行の id ASC で返す。
	ListStocks(ctx context.Context, tenantID string, f StockFilter) (items []Stock, nextCursor string, err error)
	// GetStock は倉庫と商品の組の在庫を、有効な引当の内訳つきで返す。なければ ErrNotFound。
	GetStock(ctx context.Context, tenantID, warehouseID, productID string) (StockDetail, error)

	// ListGoodsReceipts は入荷を created_at DESC, id DESC で返す。
	ListGoodsReceipts(ctx context.Context, tenantID string, f ReceiptFilter) (items []GoodsReceipt, nextCursor string, err error)
	// ReceiveGoods は在庫行をロックして実在庫を増やし、入荷と監査ログを記録する。
	// 倉庫・商品が無ければ ValidationError(not_found)、無効なら ValidationError(invalid)。
	ReceiveGoods(ctx context.Context, tenantID, actorID string, r GoodsReceipt) (GoodsReceipt, error)

	// ListStockAdjustments は棚卸調整を created_at DESC, id DESC で返す。
	ListStockAdjustments(ctx context.Context, tenantID string, f ReceiptFilter) (items []StockAdjustment, nextCursor string, err error)
	// AdjustStock は在庫行をロックして実在庫を置き換え、棚卸調整と監査ログを記録する。
	// 在庫行が無ければ ErrNotFound。on_hand_after が引当済より小さければ ValidationError(insufficient)。
	AdjustStock(ctx context.Context, tenantID, actorID string, a StockAdjustment) (StockAdjustment, error)
}

// normalizeLimit は一覧の件数を既定 20・最大 100 にそろえる。
func normalizeLimit(limit int) int {
	if limit <= 0 {
		return 20
	}
	if limit > 100 {
		return 100
	}
	return limit
}

// stockAuditJSON は在庫の監査ログの before / after を作る。
func stockAuditJSON(warehouseID, productID string, onHand, allocated int64) (json.RawMessage, error) {
	b, err := json.Marshal(map[string]any{
		"warehouse_id": warehouseID,
		"product_id":   productID,
		"on_hand":      onHand,
		"allocated":    allocated,
	})
	if err != nil {
		return nil, err
	}
	return b, nil
}

// memoryStock はメモリ実装の在庫行。表示用の倉庫・商品の情報もあわせて持つ。
type memoryStock struct {
	ID            string
	TenantID      string
	WarehouseID   string
	WarehouseCode string
	WarehouseName string
	ProductID     string
	ProductCode   string
	ProductName   string
	Unit          string
	OnHand        int64
	Allocated     int64
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

func (s memoryStock) toStock() Stock {
	return Stock{
		WarehouseID:   s.WarehouseID,
		WarehouseCode: s.WarehouseCode,
		WarehouseName: s.WarehouseName,
		ProductID:     s.ProductID,
		ProductCode:   s.ProductCode,
		ProductName:   s.ProductName,
		Unit:          s.Unit,
		OnHand:        s.OnHand,
		Allocated:     s.Allocated,
		Available:     s.OnHand - s.Allocated,
	}
}

// memoryAllocation はメモリ実装の有効な引当。
type memoryAllocation struct {
	TenantID    string
	WarehouseID string
	ProductID   string
	View        AllocationView
}

// SeedStock はテスト用に、在庫行と表示用の倉庫・商品の情報をメモリへ直接入れる。
type SeedStock struct {
	ID            string
	TenantID      string
	WarehouseID   string
	WarehouseCode string
	WarehouseName string
	ProductID     string
	ProductCode   string
	ProductName   string
	Unit          string
	OnHand        int64
	Allocated     int64
	CreatedAt     time.Time
}

// SeedAllocation はテスト用に、有効な引当をメモリへ直接入れる。
type SeedAllocation struct {
	TenantID    string
	WarehouseID string
	ProductID   string
	View        AllocationView
}

// MemoryStore はテスト用の倉庫・在庫・入荷・棚卸調整の保存先。
type MemoryStore struct {
	mu           sync.Mutex
	warehouses   map[string]Warehouse
	warehouseIDs []string
	stocks       map[string]*memoryStock
	stockIDs     []string
	receipts     []GoodsReceipt
	adjustments  []StockAdjustment
	allocations  []memoryAllocation
	audit        *audit.MemoryStore
}

// NewMemoryStore は空の MemoryStore を作る。auditStore が nil なら監査ログは記録しない。
func NewMemoryStore(auditStore *audit.MemoryStore) *MemoryStore {
	return &MemoryStore{
		warehouses: map[string]Warehouse{},
		stocks:     map[string]*memoryStock{},
		audit:      auditStore,
	}
}

// SeedStock はテスト用の在庫行を登録する。ID が空なら採番する。
func (m *MemoryStore) SeedStock(s SeedStock) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s.ID == "" {
		s.ID = uuid.NewString()
	}
	if s.CreatedAt.IsZero() {
		s.CreatedAt = time.Now().UTC()
	}
	m.stocks[s.ID] = &memoryStock{
		ID:            s.ID,
		TenantID:      s.TenantID,
		WarehouseID:   s.WarehouseID,
		WarehouseCode: s.WarehouseCode,
		WarehouseName: s.WarehouseName,
		ProductID:     s.ProductID,
		ProductCode:   s.ProductCode,
		ProductName:   s.ProductName,
		Unit:          s.Unit,
		OnHand:        s.OnHand,
		Allocated:     s.Allocated,
		CreatedAt:     s.CreatedAt,
		UpdatedAt:     s.CreatedAt,
	}
	m.stockIDs = append(m.stockIDs, s.ID)
}

// SeedAllocation はテスト用の有効な引当を登録する。
func (m *MemoryStore) SeedAllocation(a SeedAllocation) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.allocations = append(m.allocations, memoryAllocation{
		TenantID:    a.TenantID,
		WarehouseID: a.WarehouseID,
		ProductID:   a.ProductID,
		View:        a.View,
	})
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

func (m *MemoryStore) ListWarehouses(_ context.Context, tenantID string, p ListParams) ([]Warehouse, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	limit := normalizeLimit(p.Limit)
	filtered := make([]Warehouse, 0, len(m.warehouseIDs))
	for _, id := range m.warehouseIDs {
		if w := m.warehouses[id]; w.TenantID == tenantID {
			filtered = append(filtered, w)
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
		for i, w := range filtered {
			if w.ID == p.Cursor {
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
		return []Warehouse{}, "", nil
	}
	end := start + limit
	nextCursor := ""
	if end < len(filtered) {
		nextCursor = filtered[end-1].ID
	} else {
		end = len(filtered)
	}
	return append([]Warehouse(nil), filtered[start:end]...), nextCursor, nil
}

func (m *MemoryStore) GetWarehouse(_ context.Context, tenantID, id string) (Warehouse, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w, ok := m.warehouses[id]
	if !ok || w.TenantID != tenantID {
		return Warehouse{}, ErrNotFound
	}
	return w, nil
}

func (m *MemoryStore) CreateWarehouse(_ context.Context, w Warehouse, entry audit.Entry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, existing := range m.warehouses {
		if existing.TenantID == w.TenantID && existing.Code == w.Code {
			return ErrConflict
		}
	}
	m.warehouses[w.ID] = w
	m.warehouseIDs = append(m.warehouseIDs, w.ID)
	m.record(w.TenantID, entry)
	return nil
}

func (m *MemoryStore) UpdateWarehouse(_ context.Context, w Warehouse, entry audit.Entry) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	current, ok := m.warehouses[w.ID]
	if !ok || current.TenantID != w.TenantID {
		return ErrNotFound
	}
	for _, existing := range m.warehouses {
		if existing.TenantID == w.TenantID && existing.Code == w.Code && existing.ID != w.ID {
			return ErrConflict
		}
	}
	m.warehouses[w.ID] = w
	m.record(w.TenantID, entry)
	return nil
}

func (m *MemoryStore) ListStocks(_ context.Context, tenantID string, f StockFilter) ([]Stock, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	limit := normalizeLimit(f.Limit)
	filtered := make([]*memoryStock, 0, len(m.stockIDs))
	for _, id := range m.stockIDs {
		s := m.stocks[id]
		if s == nil || s.TenantID != tenantID {
			continue
		}
		if f.WarehouseID != "" && s.WarehouseID != f.WarehouseID {
			continue
		}
		if f.ProductID != "" && s.ProductID != f.ProductID {
			continue
		}
		if f.AvailableLt != nil && s.OnHand-s.Allocated >= *f.AvailableLt {
			continue
		}
		filtered = append(filtered, s)
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		if filtered[i].WarehouseCode != filtered[j].WarehouseCode {
			return filtered[i].WarehouseCode < filtered[j].WarehouseCode
		}
		if filtered[i].ProductCode != filtered[j].ProductCode {
			return filtered[i].ProductCode < filtered[j].ProductCode
		}
		return filtered[i].ID < filtered[j].ID
	})

	start := 0
	if f.Cursor != "" {
		idx := -1
		for i, s := range filtered {
			if s.ID == f.Cursor {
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
		return []Stock{}, "", nil
	}
	end := start + limit
	nextCursor := ""
	if end < len(filtered) {
		nextCursor = filtered[end-1].ID
	} else {
		end = len(filtered)
	}
	items := make([]Stock, 0, end-start)
	for _, s := range filtered[start:end] {
		items = append(items, s.toStock())
	}
	return items, nextCursor, nil
}

func (m *MemoryStore) GetStock(_ context.Context, tenantID, warehouseID, productID string) (StockDetail, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	var found *memoryStock
	for _, id := range m.stockIDs {
		s := m.stocks[id]
		if s != nil && s.TenantID == tenantID && s.WarehouseID == warehouseID && s.ProductID == productID {
			found = s
			break
		}
	}
	if found == nil {
		return StockDetail{}, ErrNotFound
	}
	allocs := make([]AllocationView, 0)
	for _, a := range m.allocations {
		if a.TenantID == tenantID && a.WarehouseID == warehouseID && a.ProductID == productID {
			allocs = append(allocs, a.View)
		}
	}
	sort.SliceStable(allocs, func(i, j int) bool {
		if !allocs[i].CreatedAt.Equal(allocs[j].CreatedAt) {
			return allocs[i].CreatedAt.Before(allocs[j].CreatedAt)
		}
		return allocs[i].ID < allocs[j].ID
	})
	return StockDetail{Stock: found.toStock(), Allocations: allocs}, nil
}

func (m *MemoryStore) ListGoodsReceipts(_ context.Context, tenantID string, f ReceiptFilter) ([]GoodsReceipt, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	limit := normalizeLimit(f.Limit)
	filtered := make([]GoodsReceipt, 0, len(m.receipts))
	for _, r := range m.receipts {
		if r.TenantID != tenantID {
			continue
		}
		if f.WarehouseID != "" && r.WarehouseID != f.WarehouseID {
			continue
		}
		if f.ProductID != "" && r.ProductID != f.ProductID {
			continue
		}
		filtered = append(filtered, r)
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
		for i, r := range filtered {
			if r.ID == f.Cursor {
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
		return []GoodsReceipt{}, "", nil
	}
	end := start + limit
	nextCursor := ""
	if end < len(filtered) {
		nextCursor = filtered[end-1].ID
	} else {
		end = len(filtered)
	}
	return append([]GoodsReceipt(nil), filtered[start:end]...), nextCursor, nil
}

func (m *MemoryStore) ReceiveGoods(_ context.Context, tenantID, actorID string, r GoodsReceipt) (GoodsReceipt, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	stock := m.findStock(tenantID, r.WarehouseID, r.ProductID)
	if stock == nil {
		stock = &memoryStock{
			ID:          uuid.NewString(),
			TenantID:    tenantID,
			WarehouseID: r.WarehouseID,
			ProductID:   r.ProductID,
			CreatedAt:   r.CreatedAt,
			UpdatedAt:   r.CreatedAt,
		}
		// 倉庫の表示用の情報が登録済みなら在庫行にも写す。
		if w, ok := m.warehouses[r.WarehouseID]; ok && w.TenantID == tenantID {
			stock.WarehouseCode = w.Code
			stock.WarehouseName = w.Name
		}
		m.stocks[stock.ID] = stock
		m.stockIDs = append(m.stockIDs, stock.ID)
	}
	beforeOnHand := stock.OnHand
	stock.OnHand += r.Quantity
	stock.UpdatedAt = r.CreatedAt

	r.TenantID = tenantID
	m.receipts = append(m.receipts, r)

	before, err := stockAuditJSON(stock.WarehouseID, stock.ProductID, beforeOnHand, stock.Allocated)
	if err != nil {
		return GoodsReceipt{}, err
	}
	after, err := stockAuditJSON(stock.WarehouseID, stock.ProductID, stock.OnHand, stock.Allocated)
	if err != nil {
		return GoodsReceipt{}, err
	}
	m.record(tenantID, audit.Entry{
		ID:         uuid.NewString(),
		TenantID:   tenantID,
		ActorID:    actorID,
		Action:     audit.ActionStockReceived,
		EntityType: audit.EntityStock,
		EntityID:   stock.ID,
		Before:     before,
		After:      after,
		CreatedAt:  r.CreatedAt,
	})
	return r, nil
}

func (m *MemoryStore) ListStockAdjustments(_ context.Context, tenantID string, f ReceiptFilter) ([]StockAdjustment, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	limit := normalizeLimit(f.Limit)
	filtered := make([]StockAdjustment, 0, len(m.adjustments))
	for _, a := range m.adjustments {
		if a.TenantID != tenantID {
			continue
		}
		if f.WarehouseID != "" && a.WarehouseID != f.WarehouseID {
			continue
		}
		if f.ProductID != "" && a.ProductID != f.ProductID {
			continue
		}
		filtered = append(filtered, a)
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
		for i, a := range filtered {
			if a.ID == f.Cursor {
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
		return []StockAdjustment{}, "", nil
	}
	end := start + limit
	nextCursor := ""
	if end < len(filtered) {
		nextCursor = filtered[end-1].ID
	} else {
		end = len(filtered)
	}
	return append([]StockAdjustment(nil), filtered[start:end]...), nextCursor, nil
}

func (m *MemoryStore) AdjustStock(_ context.Context, tenantID, actorID string, a StockAdjustment) (StockAdjustment, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	stock := m.findStock(tenantID, a.WarehouseID, a.ProductID)
	if stock == nil {
		return StockAdjustment{}, ErrNotFound
	}
	if a.OnHandAfter < stock.Allocated {
		return StockAdjustment{}, &ValidationError{Field: "on_hand_after", Reason: "insufficient"}
	}
	beforeOnHand := stock.OnHand
	stock.OnHand = a.OnHandAfter
	stock.UpdatedAt = a.CreatedAt

	a.TenantID = tenantID
	a.OnHandBefore = beforeOnHand
	m.adjustments = append(m.adjustments, a)

	before, err := stockAuditJSON(stock.WarehouseID, stock.ProductID, beforeOnHand, stock.Allocated)
	if err != nil {
		return StockAdjustment{}, err
	}
	after, err := stockAuditJSON(stock.WarehouseID, stock.ProductID, stock.OnHand, stock.Allocated)
	if err != nil {
		return StockAdjustment{}, err
	}
	m.record(tenantID, audit.Entry{
		ID:         uuid.NewString(),
		TenantID:   tenantID,
		ActorID:    actorID,
		Action:     audit.ActionStockAdjusted,
		EntityType: audit.EntityStock,
		EntityID:   stock.ID,
		Before:     before,
		After:      after,
		CreatedAt:  a.CreatedAt,
	})
	return a, nil
}

// findStock はテナント・倉庫・商品が一致する在庫行を返す。呼び出し側でロックを取る。
func (m *MemoryStore) findStock(tenantID, warehouseID, productID string) *memoryStock {
	for _, id := range m.stockIDs {
		s := m.stocks[id]
		if s != nil && s.TenantID == tenantID && s.WarehouseID == warehouseID && s.ProductID == productID {
			return s
		}
	}
	return nil
}
