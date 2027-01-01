package order

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"example.com/order-inventory-saas/internal/platform"
)

// Service は受注のルール(権限、入力の検証、単価の決定、金額の計算、状態遷移)を持つ。
// 保存と在庫の引当は Store に任せる。
type Service struct {
	store Store
}

// NewService は Store を使う Service を作る。
func NewService(store Store) *Service {
	return &Service{store: store}
}

// canUseOrders は、受注の閲覧・作成・確認・取消ができるロールかを返す。
// docs/domain-model.md のロールと権限の表では admin と sales だけが操作できる。
func canUseOrders(actor platform.Actor) bool {
	return actor.HasRole(platform.RoleAdmin, platform.RoleSales)
}

// List はテナントの受注を新しい順に返す。admin と sales だけが呼べる。
func (s *Service) List(ctx context.Context, actor platform.Actor, f ListFilter) ([]SalesOrder, string, error) {
	if !canUseOrders(actor) {
		return nil, "", platform.ErrForbidden
	}
	if f.Status != "" && !f.Status.Valid() {
		return nil, "", &ValidationError{Field: "status", Reason: "invalid"}
	}
	if f.OrderedOnFrom != "" {
		if _, ok := parseDate(f.OrderedOnFrom); !ok {
			return nil, "", &ValidationError{Field: "ordered_on_from", Reason: "invalid"}
		}
	}
	if f.OrderedOnTo != "" {
		if _, ok := parseDate(f.OrderedOnTo); !ok {
			return nil, "", &ValidationError{Field: "ordered_on_to", Reason: "invalid"}
		}
	}
	if f.Limit <= 0 {
		f.Limit = defaultLimit
	}
	if f.Limit > maxLimit {
		f.Limit = maxLimit
	}
	return s.store.List(ctx, actor.TenantID, f)
}

// Get は受注の詳細を返す。admin と sales だけが呼べる。
func (s *Service) Get(ctx context.Context, actor platform.Actor, id string) (SalesOrder, error) {
	if !canUseOrders(actor) {
		return SalesOrder{}, platform.ErrForbidden
	}
	return s.store.Get(ctx, actor.TenantID, id)
}

// Create は受注を下書きとして作る。admin と sales だけが呼べる。
func (s *Service) Create(ctx context.Context, actor platform.Actor, in CreateInput) (SalesOrder, error) {
	if !canUseOrders(actor) {
		return SalesOrder{}, platform.ErrForbidden
	}
	o, err := s.build(ctx, actor, in)
	if err != nil {
		return SalesOrder{}, err
	}
	now := time.Now().UTC()
	o.ID = uuid.NewString()
	o.Status = StatusDraft
	o.CreatedAt = now
	o.UpdatedAt = now
	if err := s.store.Create(ctx, actor.TenantID, o, actor.UserID); err != nil {
		return SalesOrder{}, err
	}
	return s.store.Get(ctx, actor.TenantID, o.ID)
}

// Update は下書きの受注のヘッダと明細を入れ替える。admin と sales だけが呼べる。
func (s *Service) Update(ctx context.Context, actor platform.Actor, id string, in UpdateInput) (SalesOrder, error) {
	if !canUseOrders(actor) {
		return SalesOrder{}, platform.ErrForbidden
	}
	current, err := s.store.Get(ctx, actor.TenantID, id)
	if err != nil {
		return SalesOrder{}, err
	}
	if current.Status != StatusDraft {
		return SalesOrder{}, ErrInvalidTransition
	}
	next, err := s.build(ctx, actor, CreateInput(in))
	if err != nil {
		return SalesOrder{}, err
	}
	next.ID = id
	next.OrderNo = current.OrderNo
	next.Status = StatusDraft
	next.CreatedAt = current.CreatedAt
	next.UpdatedAt = time.Now().UTC()
	if err := s.store.Update(ctx, actor.TenantID, next, actor.UserID, current); err != nil {
		return SalesOrder{}, err
	}
	return s.store.Get(ctx, actor.TenantID, id)
}

// Confirm は受注を確認し、在庫の引当を行う。admin と sales だけが呼べる。
func (s *Service) Confirm(ctx context.Context, actor platform.Actor, id string) (SalesOrder, error) {
	if !canUseOrders(actor) {
		return SalesOrder{}, platform.ErrForbidden
	}
	if err := s.store.Confirm(ctx, actor.TenantID, id, actor.UserID); err != nil {
		return SalesOrder{}, err
	}
	return s.store.Get(ctx, actor.TenantID, id)
}

// Cancel は出荷前の受注を取り消す。admin と sales だけが呼べる。
func (s *Service) Cancel(ctx context.Context, actor platform.Actor, id string) (SalesOrder, error) {
	if !canUseOrders(actor) {
		return SalesOrder{}, platform.ErrForbidden
	}
	if err := s.store.Cancel(ctx, actor.TenantID, id, actor.UserID); err != nil {
		return SalesOrder{}, err
	}
	return s.store.Get(ctx, actor.TenantID, id)
}

// build は入力を検証し、R1 の単価と R2 の金額を決めて受注明細と合計を組み立てる。
// ID や状態など保存先が決める項目は呼び出し側で入れる。
func (s *Service) build(ctx context.Context, actor platform.Actor, in CreateInput) (SalesOrder, error) {
	customerID := strings.TrimSpace(in.CustomerID)
	if customerID == "" {
		return SalesOrder{}, &ValidationError{Field: "customer_id", Reason: "required"}
	}
	if in.OrderedOn == "" {
		return SalesOrder{}, &ValidationError{Field: "ordered_on", Reason: "required"}
	}
	orderedOn, ok := parseDate(in.OrderedOn)
	if !ok {
		return SalesOrder{}, &ValidationError{Field: "ordered_on", Reason: "invalid"}
	}
	if in.RequestedShipOn != nil {
		shipOn, ok := parseDate(*in.RequestedShipOn)
		if !ok {
			return SalesOrder{}, &ValidationError{Field: "requested_ship_on", Reason: "invalid"}
		}
		if shipOn.Before(orderedOn) {
			return SalesOrder{}, &ValidationError{Field: "requested_ship_on", Reason: "out_of_range"}
		}
	}
	if len(in.Lines) == 0 {
		return SalesOrder{}, &ValidationError{Field: "lines", Reason: "required"}
	}
	if len(in.Lines) > maxLines {
		return SalesOrder{}, &ValidationError{Field: "lines", Reason: "out_of_range"}
	}

	seen := make(map[string]bool, len(in.Lines))
	for i, ln := range in.Lines {
		// 単価を指定できるのは管理者だけ(api.md)。指定があれば他の検証より先に権限を確かめる。
		if ln.UnitPrice != nil && actor.Role != platform.RoleAdmin {
			return SalesOrder{}, platform.ErrForbidden
		}
		productID := strings.TrimSpace(ln.ProductID)
		if productID == "" {
			return SalesOrder{}, &ValidationError{Field: lineField(i, "product_id"), Reason: "required"}
		}
		if seen[productID] {
			return SalesOrder{}, &ValidationError{Field: lineField(i, "product_id"), Reason: "duplicate"}
		}
		seen[productID] = true
		if ln.Quantity <= 0 {
			return SalesOrder{}, &ValidationError{Field: lineField(i, "quantity"), Reason: "out_of_range"}
		}
		if ln.UnitPrice != nil && *ln.UnitPrice < 0 {
			return SalesOrder{}, &ValidationError{Field: lineField(i, "unit_price"), Reason: "out_of_range"}
		}
	}

	lines := make([]Line, 0, len(in.Lines))
	var subtotal int64
	taxByRate := make(map[int]int64, 2)
	var customerCode, customerName string

	for i, ln := range in.Lines {
		productID := strings.TrimSpace(ln.ProductID)
		info, err := s.store.LookupProduct(ctx, actor.TenantID, customerID, productID)
		if err != nil {
			return SalesOrder{}, err
		}
		if info.CustomerStatus != statusActive {
			return SalesOrder{}, &ValidationError{Field: "customer_id", Reason: "invalid"}
		}
		if info.ProductStatus != statusActive {
			return SalesOrder{}, &ValidationError{Field: lineField(i, "product_id"), Reason: "invalid"}
		}
		if i == 0 {
			customerCode, customerName = info.CustomerCode, info.CustomerName
		}

		// R1 単価の決定: 明細で指定された単価 > 取引先別単価 > 標準単価。
		unitPrice := info.ListPrice
		if info.CustomerPrice != nil {
			unitPrice = *info.CustomerPrice
		}
		if ln.UnitPrice != nil {
			unitPrice = *ln.UnitPrice
		}
		amount := unitPrice * ln.Quantity

		lines = append(lines, Line{
			ID:                  uuid.NewString(),
			LineNo:              i + 1,
			ProductID:           productID,
			ProductCode:         info.Code,
			ProductName:         info.Name,
			Unit:                info.Unit,
			Quantity:            ln.Quantity,
			UnitPrice:           unitPrice,
			TaxRate:             info.TaxRate,
			Amount:              amount,
			AllocatedQuantity:   0,
			ShippedQuantity:     0,
			BackorderedQuantity: ln.Quantity,
		})
		subtotal += amount
		taxByRate[info.TaxRate] += amount
	}

	// R2 金額の計算: 税率ごとに合計してから税を計算し、1 円未満は切り捨てる。
	var tax int64
	for rate, base := range taxByRate {
		tax += base * int64(rate) / 100
	}

	return SalesOrder{
		CustomerID:      customerID,
		CustomerCode:    customerCode,
		CustomerName:    customerName,
		OrderedOn:       in.OrderedOn,
		RequestedShipOn: in.RequestedShipOn,
		Subtotal:        subtotal,
		Tax:             tax,
		Total:           subtotal + tax,
		Lines:           lines,
	}, nil
}

// lineField は明細の項目名を返す(例: lines[0].quantity)。
func lineField(index int, name string) string {
	return fmt.Sprintf("lines[%d].%s", index, name)
}

// parseDate は YYYY-MM-DD の実在する日付かを返す。
func parseDate(s string) (time.Time, bool) {
	if len(s) != 10 {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}, false
	}
	if t.Format("2006-01-02") != s {
		return time.Time{}, false
	}
	return t, true
}
