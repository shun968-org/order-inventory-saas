package notify

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Result は 1 回の実行の結果。
// Sent は送ったメールの通数、DelayedShipments と CreditExceededCustomers は対象の件数。
type Result struct {
	Sent                    int
	DelayedShipments        int
	CreditExceededCustomers int
}

// Service は全テナントの通知対象を集めて管理者にメールを送る。
type Service struct {
	store  Store
	mailer Mailer
	now    func() time.Time
}

// NewService は Store と Mailer を使う Service を作る。now が nil なら time.Now を使う。
func NewService(store Store, mailer Mailer, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{store: store, mailer: mailer, now: now}
}

// Run は全テナントの通知対象を集め、テナントごとに 1 通ずつ管理者に送る。
// 対象が無いテナント、有効な管理者がいないテナントには送らない。
func (s *Service) Run(ctx context.Context) (Result, error) {
	var result Result
	today := s.now().UTC().Format("2006-01-02")
	tenants, err := s.store.ListTenants(ctx)
	if err != nil {
		return result, fmt.Errorf("テナントを取得できない: %w", err)
	}
	for _, tenantID := range tenants {
		delayed, err := s.store.ListDelayedShipments(ctx, tenantID, today)
		if err != nil {
			return result, fmt.Errorf("出荷遅延を取得できない: %w", err)
		}
		exceeded, err := s.store.ListCreditExceededCustomers(ctx, tenantID)
		if err != nil {
			return result, fmt.Errorf("与信超過の取引先を取得できない: %w", err)
		}
		result.DelayedShipments += len(delayed)
		result.CreditExceededCustomers += len(exceeded)
		if len(delayed) == 0 && len(exceeded) == 0 {
			continue
		}
		emails, err := s.store.ListAdminEmails(ctx, tenantID)
		if err != nil {
			return result, fmt.Errorf("管理者のメールを取得できない: %w", err)
		}
		if len(emails) == 0 {
			continue
		}
		subject, body := formatMail(today, delayed, exceeded)
		if err := s.mailer.Send(ctx, emails, subject, body); err != nil {
			return result, fmt.Errorf("通知メールを送れない: %w", err)
		}
		result.Sent++
	}
	return result, nil
}

// formatMail は通知メールの件名と本文を作る。
// 本文には対象の番号・名前・金額などの要約だけを並べ、秘密情報は入れない。
func formatMail(today string, delayed []DelayedShipment, exceeded []CreditExceededCustomer) (subject, body string) {
	parts := make([]string, 0, 2)
	if len(delayed) > 0 {
		parts = append(parts, fmt.Sprintf("出荷遅延 %d 件", len(delayed)))
	}
	if len(exceeded) > 0 {
		parts = append(parts, fmt.Sprintf("与信超過 %d 件", len(exceeded)))
	}
	subject = fmt.Sprintf("【通知】%s (%s)", strings.Join(parts, "・"), today)

	var b strings.Builder
	if len(delayed) > 0 {
		b.WriteString("■ 出荷遅延\n")
		for _, d := range delayed {
			fmt.Fprintf(&b, "- 受注番号 %s / 取引先 %s / 出荷希望日 %s / 未出荷数量 %d\n",
				d.OrderNo, d.CustomerName, d.RequestedShipOn, d.Remaining)
		}
		b.WriteString("\n")
	}
	if len(exceeded) > 0 {
		b.WriteString("■ 与信超過\n")
		for _, c := range exceeded {
			fmt.Fprintf(&b, "- 取引先 %s %s / 未回収残高 %d 円 / 与信限度額 %d 円\n",
				c.Code, c.Name, c.Outstanding, c.CreditLimit)
		}
	}
	return subject, b.String()
}
