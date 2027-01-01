package shipping

import (
	"context"
	"time"

	"github.com/google/uuid"

	"example.com/order-inventory-saas/internal/platform"
)

// Service は出荷の作成・更新・確定のルールを持つ。
// 権限の確認と入力の検証を行い、保存とトランザクションは Store に任せる。
type Service struct {
	store Store
}

// NewService は Store を使う Service を作る。
func NewService(store Store) *Service {
	return &Service{store: store}
}

// canManage は、出荷を作成・確定できるロールかを返す(admin と warehouse だけ)。
func canManage(actor platform.Actor) bool {
	return actor.HasRole(platform.RoleAdmin, platform.RoleWarehouse)
}

// List はテナントの出荷を新しい順に返す。admin と warehouse だけが呼べる。
func (s *Service) List(ctx context.Context, actor platform.Actor, f ListFilter) ([]Shipment, string, error) {
	if !canManage(actor) {
		return nil, "", platform.ErrForbidden
	}
	if f.Status != "" && !f.Status.Valid() {
		return nil, "", &platform.ValidationError{Field: "status", Reason: "invalid"}
	}
	if f.ShippedOnFrom != "" && !validDate(f.ShippedOnFrom) {
		return nil, "", &platform.ValidationError{Field: "shipped_on_from", Reason: "invalid"}
	}
	if f.ShippedOnTo != "" && !validDate(f.ShippedOnTo) {
		return nil, "", &platform.ValidationError{Field: "shipped_on_to", Reason: "invalid"}
	}
	return s.store.List(ctx, actor.TenantID, f)
}

// Get は出荷の詳細を返す。admin と warehouse だけが呼べる。
func (s *Service) Get(ctx context.Context, actor platform.Actor, id string) (Shipment, error) {
	if !canManage(actor) {
		return Shipment{}, platform.ErrForbidden
	}
	return s.store.Get(ctx, actor.TenantID, id)
}

// Create は受注から出荷の下書きを作る。admin と warehouse だけが呼べる。
func (s *Service) Create(ctx context.Context, actor platform.Actor, in CreateInput) (Shipment, error) {
	if !canManage(actor) {
		return Shipment{}, platform.ErrForbidden
	}
	if in.SalesOrderID == "" {
		return Shipment{}, &platform.ValidationError{Field: "sales_order_id", Reason: "required"}
	}
	shippedOn := time.Now().UTC().Format("2006-01-02")
	if in.ShippedOn != nil && *in.ShippedOn != "" {
		if _, err := time.Parse("2006-01-02", *in.ShippedOn); err != nil {
			return Shipment{}, &platform.ValidationError{Field: "shipped_on", Reason: "invalid"}
		}
		shippedOn = *in.ShippedOn
	}
	lines, err := buildLines(in.Lines)
	if err != nil {
		return Shipment{}, err
	}

	now := time.Now().UTC()
	sh := Shipment{
		ID:           uuid.NewString(),
		SalesOrderID: in.SalesOrderID,
		ShippedOn:    shippedOn,
		Status:       StatusDraft,
		Lines:        lines,
		CreatedBy:    actor.UserID,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.store.Create(ctx, actor.TenantID, sh, actor.UserID); err != nil {
		return Shipment{}, err
	}
	return s.store.Get(ctx, actor.TenantID, sh.ID)
}

// Update は下書きの出荷の明細を入れ替える。admin と warehouse だけが呼べる。
func (s *Service) Update(ctx context.Context, actor platform.Actor, id string, in UpdateInput) (Shipment, error) {
	if !canManage(actor) {
		return Shipment{}, platform.ErrForbidden
	}
	current, err := s.store.Get(ctx, actor.TenantID, id)
	if err != nil {
		return Shipment{}, err
	}
	if current.Status != StatusDraft {
		return Shipment{}, ErrInvalidTransition
	}
	lines, err := buildLines(in.Lines)
	if err != nil {
		return Shipment{}, err
	}

	next := current
	next.Lines = lines
	next.UpdatedAt = time.Now().UTC()
	if err := s.store.Update(ctx, actor.TenantID, next, actor.UserID, current); err != nil {
		return Shipment{}, err
	}
	return s.store.Get(ctx, actor.TenantID, id)
}

// Ship は下書きの出荷を確定する。admin と warehouse だけが呼べる。
func (s *Service) Ship(ctx context.Context, actor platform.Actor, id string) (Shipment, error) {
	if !canManage(actor) {
		return Shipment{}, platform.ErrForbidden
	}
	current, err := s.store.Get(ctx, actor.TenantID, id)
	if err != nil {
		return Shipment{}, err
	}
	if current.Status != StatusDraft {
		return Shipment{}, ErrInvalidTransition
	}
	if err := s.store.Ship(ctx, actor.TenantID, id, actor.UserID); err != nil {
		return Shipment{}, err
	}
	return s.store.Get(ctx, actor.TenantID, id)
}

// validDate は YYYY-MM-DD の形式で実在する日付かを返す。
func validDate(s string) bool {
	if len(s) != 10 {
		return false
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return false
	}
	return t.Format("2006-01-02") == s
}

// buildLines は入力の明細を検証し、保存用の明細に変える。
// 明細は 1〜100 件、各行の数量は正、受注明細と倉庫は必須で、
// 同じ (受注明細, 倉庫) の組は 1 回だけにする。
func buildLines(in []LineInput) ([]Line, error) {
	if len(in) == 0 {
		return nil, &platform.ValidationError{Field: "lines", Reason: "required"}
	}
	if len(in) > 100 {
		return nil, &platform.ValidationError{Field: "lines", Reason: "too_many"}
	}
	seen := make(map[[2]string]struct{}, len(in))
	lines := make([]Line, 0, len(in))
	for _, l := range in {
		if l.SalesOrderLineID == "" || l.WarehouseID == "" {
			return nil, &platform.ValidationError{Field: "lines", Reason: "required"}
		}
		if l.Quantity <= 0 {
			return nil, &platform.ValidationError{Field: "lines", Reason: "out_of_range"}
		}
		key := [2]string{l.SalesOrderLineID, l.WarehouseID}
		if _, dup := seen[key]; dup {
			return nil, &platform.ValidationError{Field: "lines", Reason: "duplicate"}
		}
		seen[key] = struct{}{}
		lines = append(lines, Line{
			ID:               uuid.NewString(),
			SalesOrderLineID: l.SalesOrderLineID,
			WarehouseID:      l.WarehouseID,
			Quantity:         l.Quantity,
		})
	}
	return lines, nil
}
