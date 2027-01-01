package billing

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/platform"
)

// Service は締めと請求のルール(権限、入力の検証、PDF と CSV の生成)を持つ。
// 保存と締めの集計は Store に任せる。
type Service struct {
	store Store
}

// NewService は Store を使う Service を作る。
func NewService(store Store) *Service {
	return &Service{store: store}
}

// canManageClosings は、締めの一覧・実行ができるロールかを返す。admin だけが操作できる。
func canManageClosings(actor platform.Actor) bool {
	return actor.HasRole(platform.RoleAdmin)
}

// canViewInvoices は、請求の閲覧・PDF 出力・CSV 出力ができるロールかを返す。
// admin と sales だけが操作できる。
func canViewInvoices(actor platform.Actor) bool {
	return actor.HasRole(platform.RoleAdmin, platform.RoleSales)
}

// ListClosings はテナントの締めを新しい順に返す。admin だけが呼べる。
func (s *Service) ListClosings(ctx context.Context, actor platform.Actor, p ListParams) ([]Closing, string, error) {
	if !canManageClosings(actor) {
		return nil, "", platform.ErrForbidden
	}
	if p.Cursor != "" && !platform.IsUUID(p.Cursor) {
		return nil, "", platform.ErrInvalidCursor
	}
	if p.Limit <= 0 {
		p.Limit = defaultLimit
	}
	if p.Limit > maxLimit {
		p.Limit = maxLimit
	}
	return s.store.ListClosings(ctx, actor.TenantID, p)
}

// RunClosing は期間を指定して締めを実行する。admin だけが呼べる。
func (s *Service) RunClosing(ctx context.Context, actor platform.Actor, in RunClosingInput) (Closing, error) {
	if !canManageClosings(actor) {
		return Closing{}, platform.ErrForbidden
	}
	start, err := validateDate("period_start", in.PeriodStart)
	if err != nil {
		return Closing{}, err
	}
	end, err := validateDate("period_end", in.PeriodEnd)
	if err != nil {
		return Closing{}, err
	}
	if end.Before(start) {
		return Closing{}, &ValidationError{Field: "period_end", Reason: "out_of_range"}
	}
	normalized := RunClosingInput{PeriodStart: start.Format("2006-01-02"), PeriodEnd: end.Format("2006-01-02")}
	return s.store.RunClosing(ctx, actor.TenantID, actor.UserID, normalized, time.Now().UTC())
}

// ListInvoices は請求を新しい順に返す。admin と sales だけが呼べる。
func (s *Service) ListInvoices(ctx context.Context, actor platform.Actor, f InvoiceFilter) ([]Invoice, string, error) {
	if !canViewInvoices(actor) {
		return nil, "", platform.ErrForbidden
	}
	normalized, err := validateFilter(f)
	if err != nil {
		return nil, "", err
	}
	return s.store.ListInvoices(ctx, actor.TenantID, normalized)
}

// GetInvoice は請求を明細つきで返す。admin と sales だけが呼べる。
func (s *Service) GetInvoice(ctx context.Context, actor platform.Actor, id string) (Invoice, error) {
	if !canViewInvoices(actor) {
		return Invoice{}, platform.ErrForbidden
	}
	if !platform.IsUUID(id) {
		return Invoice{}, ErrNotFound
	}
	return s.store.GetInvoice(ctx, actor.TenantID, id)
}

// InvoicePDF は請求書の PDF を生成して返す。admin と sales だけが呼べる。
// 生成時に pdf_generated_at を更新し、監査ログ invoice.pdf_generated を残す。
func (s *Service) InvoicePDF(ctx context.Context, actor platform.Actor, id string) (pdf []byte, filename string, err error) {
	if !canViewInvoices(actor) {
		return nil, "", platform.ErrForbidden
	}
	if !platform.IsUUID(id) {
		return nil, "", ErrNotFound
	}
	inv, billingAddress, err := s.store.GetInvoiceForPDF(ctx, actor.TenantID, id)
	if err != nil {
		return nil, "", err
	}
	pdf, err = buildInvoicePDF(inv, billingAddress)
	if err != nil {
		return nil, "", err
	}
	now := time.Now().UTC()
	after, err := json.Marshal(map[string]any{
		"invoice_no":       inv.InvoiceNo,
		"pdf_generated_at": now,
	})
	if err != nil {
		return nil, "", err
	}
	entry := audit.Entry{
		ID:         uuid.NewString(),
		TenantID:   actor.TenantID,
		ActorID:    actor.UserID,
		Action:     audit.ActionInvoicePDFGenerated,
		EntityType: audit.EntityInvoice,
		EntityID:   id,
		After:      after,
		CreatedAt:  now,
	}
	if err := s.store.MarkInvoicePDFGenerated(ctx, actor.TenantID, id, entry); err != nil {
		return nil, "", err
	}
	return pdf, inv.InvoiceNo + ".pdf", nil
}

// ExportInvoicesCSV は会計連携用の CSV を返す。admin と sales だけが呼べる。
// 絞り込みは ListInvoices と同じで、ページングはしない。
func (s *Service) ExportInvoicesCSV(ctx context.Context, actor platform.Actor, f InvoiceFilter) ([]byte, error) {
	if !canViewInvoices(actor) {
		return nil, platform.ErrForbidden
	}
	normalized, err := validateFilter(f)
	if err != nil {
		return nil, err
	}
	invoices, err := s.store.ExportInvoices(ctx, actor.TenantID, normalized)
	if err != nil {
		return nil, err
	}
	return buildInvoiceCSV(invoices)
}

// validateDate は YYYY-MM-DD の実在する日付を検証する。
func validateDate(field, raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}, &ValidationError{Field: field, Reason: "required"}
	}
	t, ok := parseDate(s)
	if !ok {
		return time.Time{}, &ValidationError{Field: field, Reason: "invalid"}
	}
	return t, nil
}
