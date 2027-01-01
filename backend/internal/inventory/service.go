package inventory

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

// 入力の文字数の上限。
const (
	maxCodeLength   = 50
	maxNameLength   = 200
	maxNoteLength   = 500
	maxReasonLength = 500
)

// Service は倉庫・在庫・入荷・棚卸調整のルールを持つ。
// 権限の確認と入力の検証を行い、保存と監査ログは Store に任せる。
type Service struct {
	store Store
}

// NewService は Store を使う Service を作る。
func NewService(store Store) *Service {
	return &Service{store: store}
}

// ListWarehouses はテナントの倉庫を返す。すべてのロールが呼べる。
func (s *Service) ListWarehouses(ctx context.Context, actor platform.Actor, p ListParams) ([]Warehouse, string, error) {
	return s.store.ListWarehouses(ctx, actor.TenantID, p)
}

// GetWarehouse は倉庫の詳細を返す。すべてのロールが呼べる。
func (s *Service) GetWarehouse(ctx context.Context, actor platform.Actor, id string) (Warehouse, error) {
	return s.store.GetWarehouse(ctx, actor.TenantID, id)
}

// CreateWarehouse は倉庫を登録する。管理者だけが呼べる。
func (s *Service) CreateWarehouse(ctx context.Context, actor platform.Actor, in CreateWarehouseInput) (Warehouse, error) {
	if !actor.HasRole(platform.RoleAdmin) {
		return Warehouse{}, platform.ErrForbidden
	}

	code := strings.TrimSpace(in.Code)
	if code == "" {
		return Warehouse{}, &ValidationError{Field: "code", Reason: "required"}
	}
	if utf8.RuneCountInString(code) > maxCodeLength {
		return Warehouse{}, &ValidationError{Field: "code", Reason: "too_long"}
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Warehouse{}, &ValidationError{Field: "name", Reason: "required"}
	}
	if utf8.RuneCountInString(name) > maxNameLength {
		return Warehouse{}, &ValidationError{Field: "name", Reason: "too_long"}
	}

	now := time.Now().UTC()
	w := Warehouse{
		ID:        uuid.NewString(),
		TenantID:  actor.TenantID,
		Code:      code,
		Name:      name,
		Status:    StatusActive,
		CreatedAt: now,
		UpdatedAt: now,
	}
	after, err := warehouseAuditJSON(w)
	if err != nil {
		return Warehouse{}, err
	}
	entry := audit.Entry{
		ID:         uuid.NewString(),
		Action:     audit.ActionWarehouseCreated,
		ActorID:    actor.UserID,
		TenantID:   actor.TenantID,
		EntityType: audit.EntityWarehouse,
		EntityID:   w.ID,
		After:      after,
		CreatedAt:  now,
	}
	if err := s.store.CreateWarehouse(ctx, w, entry); err != nil {
		return Warehouse{}, err
	}
	return w, nil
}

// UpdateWarehouse は倉庫の名前と状態を変更する。管理者だけが呼べる。
// 変更がないときは書かずに現在の倉庫を返す。
func (s *Service) UpdateWarehouse(ctx context.Context, actor platform.Actor, id string, in UpdateWarehouseInput) (Warehouse, error) {
	if !actor.HasRole(platform.RoleAdmin) {
		return Warehouse{}, platform.ErrForbidden
	}
	current, err := s.store.GetWarehouse(ctx, actor.TenantID, id)
	if err != nil {
		return Warehouse{}, err
	}

	next := current
	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return Warehouse{}, &ValidationError{Field: "name", Reason: "required"}
		}
		if utf8.RuneCountInString(name) > maxNameLength {
			return Warehouse{}, &ValidationError{Field: "name", Reason: "too_long"}
		}
		next.Name = name
	}
	if in.Status != nil {
		if !in.Status.Valid() {
			return Warehouse{}, &ValidationError{Field: "status", Reason: "invalid"}
		}
		next.Status = *in.Status
	}

	if next.Name == current.Name && next.Status == current.Status {
		return current, nil
	}

	now := time.Now().UTC()
	next.UpdatedAt = now
	before, err := warehouseAuditJSON(current)
	if err != nil {
		return Warehouse{}, err
	}
	after, err := warehouseAuditJSON(next)
	if err != nil {
		return Warehouse{}, err
	}
	entry := audit.Entry{
		ID:         uuid.NewString(),
		Action:     audit.ActionWarehouseUpdated,
		ActorID:    actor.UserID,
		TenantID:   actor.TenantID,
		EntityType: audit.EntityWarehouse,
		EntityID:   id,
		Before:     before,
		After:      after,
		CreatedAt:  now,
	}
	if err := s.store.UpdateWarehouse(ctx, next, entry); err != nil {
		return Warehouse{}, err
	}
	return next, nil
}

// warehouseAuditJSON は倉庫の監査ログの before / after を作る。
func warehouseAuditJSON(w Warehouse) (json.RawMessage, error) {
	b, err := json.Marshal(map[string]any{
		"code":   w.Code,
		"name":   w.Name,
		"status": w.Status,
	})
	if err != nil {
		return nil, err
	}
	return b, nil
}

// ListStocks は在庫の一覧を返す。すべてのロールが呼べる。
func (s *Service) ListStocks(ctx context.Context, actor platform.Actor, f StockFilter) ([]Stock, string, error) {
	return s.store.ListStocks(ctx, actor.TenantID, f)
}

// GetStock は倉庫と商品の組の在庫を、有効な引当の内訳つきで返す。すべてのロールが呼べる。
func (s *Service) GetStock(ctx context.Context, actor platform.Actor, warehouseID, productID string) (StockDetail, error) {
	if warehouseID == "" {
		return StockDetail{}, &ValidationError{Field: "warehouse_id", Reason: "required"}
	}
	if productID == "" {
		return StockDetail{}, &ValidationError{Field: "product_id", Reason: "required"}
	}
	return s.store.GetStock(ctx, actor.TenantID, warehouseID, productID)
}

// ListGoodsReceipts は入荷の一覧を返す。すべてのロールが呼べる。
func (s *Service) ListGoodsReceipts(ctx context.Context, actor platform.Actor, f ReceiptFilter) ([]GoodsReceipt, string, error) {
	return s.store.ListGoodsReceipts(ctx, actor.TenantID, f)
}

// ReceiveGoods は入荷を登録し、実在庫を増やす。admin と warehouse だけが呼べる。
func (s *Service) ReceiveGoods(ctx context.Context, actor platform.Actor, in ReceiveInput) (GoodsReceipt, error) {
	if !actor.HasRole(platform.RoleAdmin, platform.RoleWarehouse) {
		return GoodsReceipt{}, platform.ErrForbidden
	}

	warehouseID := strings.TrimSpace(in.WarehouseID)
	if warehouseID == "" {
		return GoodsReceipt{}, &ValidationError{Field: "warehouse_id", Reason: "required"}
	}
	productID := strings.TrimSpace(in.ProductID)
	if productID == "" {
		return GoodsReceipt{}, &ValidationError{Field: "product_id", Reason: "required"}
	}
	if in.Quantity <= 0 {
		return GoodsReceipt{}, &ValidationError{Field: "quantity", Reason: "out_of_range"}
	}
	receivedOn := strings.TrimSpace(in.ReceivedOn)
	if !validDate(receivedOn) {
		return GoodsReceipt{}, &ValidationError{Field: "received_on", Reason: "invalid"}
	}
	note := strings.TrimSpace(in.Note)
	if utf8.RuneCountInString(note) > maxNoteLength {
		return GoodsReceipt{}, &ValidationError{Field: "note", Reason: "too_long"}
	}

	now := time.Now().UTC()
	r := GoodsReceipt{
		ID:          uuid.NewString(),
		TenantID:    actor.TenantID,
		WarehouseID: warehouseID,
		ProductID:   productID,
		Quantity:    in.Quantity,
		ReceivedOn:  receivedOn,
		Note:        note,
		CreatedBy:   actor.UserID,
		CreatedAt:   now,
	}
	return s.store.ReceiveGoods(ctx, actor.TenantID, actor.UserID, r)
}

// ListStockAdjustments は棚卸調整の一覧を返す。すべてのロールが呼べる。
func (s *Service) ListStockAdjustments(ctx context.Context, actor platform.Actor, f ReceiptFilter) ([]StockAdjustment, string, error) {
	return s.store.ListStockAdjustments(ctx, actor.TenantID, f)
}

// AdjustStock は棚卸調整を登録し、実在庫を調整後の数量に置き換える。admin と warehouse だけが呼べる。
func (s *Service) AdjustStock(ctx context.Context, actor platform.Actor, in AdjustInput) (StockAdjustment, error) {
	if !actor.HasRole(platform.RoleAdmin, platform.RoleWarehouse) {
		return StockAdjustment{}, platform.ErrForbidden
	}

	warehouseID := strings.TrimSpace(in.WarehouseID)
	if warehouseID == "" {
		return StockAdjustment{}, &ValidationError{Field: "warehouse_id", Reason: "required"}
	}
	productID := strings.TrimSpace(in.ProductID)
	if productID == "" {
		return StockAdjustment{}, &ValidationError{Field: "product_id", Reason: "required"}
	}
	if in.OnHandAfter < 0 {
		return StockAdjustment{}, &ValidationError{Field: "on_hand_after", Reason: "out_of_range"}
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		return StockAdjustment{}, &ValidationError{Field: "reason", Reason: "required"}
	}
	if utf8.RuneCountInString(reason) > maxReasonLength {
		return StockAdjustment{}, &ValidationError{Field: "reason", Reason: "too_long"}
	}

	now := time.Now().UTC()
	a := StockAdjustment{
		ID:          uuid.NewString(),
		TenantID:    actor.TenantID,
		WarehouseID: warehouseID,
		ProductID:   productID,
		OnHandAfter: in.OnHandAfter,
		Reason:      reason,
		CreatedBy:   actor.UserID,
		CreatedAt:   now,
	}
	return s.store.AdjustStock(ctx, actor.TenantID, actor.UserID, a)
}

// validDate は "YYYY-MM-DD" の形式で実在する日付かを返す。
func validDate(s string) bool {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return false
	}
	return t.Format("2006-01-02") == s
}
