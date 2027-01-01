package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/platform"
)

// PostgresStore は Store の Postgres 実装。
// 締めの実行は、請求の作成・採番・監査ログの記録を
// platform.DB.WithTenant の 1 つのトランザクションの中で行う。
type PostgresStore struct {
	db *platform.DB
}

// NewPostgresStore は DB を使う PostgresStore を作る。
func NewPostgresStore(db *platform.DB) *PostgresStore {
	return &PostgresStore{db: db}
}

// closingColumns は closings の SELECT の列。scanClosing の順番とそろえる。
const closingColumns = `id, to_char(period_start, 'YYYY-MM-DD'), to_char(period_end, 'YYYY-MM-DD'),
	status, executed_by, executed_at, created_at`

// scanClosing は 1 行を Closing に読み取る。
func scanClosing(row pgx.Row) (Closing, error) {
	var c Closing
	var status string
	if err := row.Scan(&c.ID, &c.PeriodStart, &c.PeriodEnd, &status,
		&c.ExecutedBy, &c.ExecutedAt, &c.CreatedAt); err != nil {
		return Closing{}, err
	}
	c.Status = ClosingStatus(status)
	return c, nil
}

// invoiceHeaderSelect は請求のヘッダの SELECT。scanInvoiceHeader の順番とそろえる。
const invoiceHeaderSelect = `SELECT i.id, i.invoice_no, i.customer_id, c.code, c.name, i.closing_id,
	to_char(i.period_start, 'YYYY-MM-DD'), to_char(i.period_end, 'YYYY-MM-DD'),
	i.subtotal, i.tax, i.total, i.status, i.pdf_generated_at, i.created_at, i.updated_at
	FROM invoices i
	JOIN customers c ON c.tenant_id = i.tenant_id AND c.id = i.customer_id`

// scanInvoiceHeader は 1 行を Invoice のヘッダ部分に読み取る。
func scanInvoiceHeader(row pgx.Row) (Invoice, error) {
	var inv Invoice
	var status string
	if err := row.Scan(
		&inv.ID, &inv.InvoiceNo, &inv.CustomerID, &inv.CustomerCode, &inv.CustomerName, &inv.ClosingID,
		&inv.PeriodStart, &inv.PeriodEnd,
		&inv.Subtotal, &inv.Tax, &inv.Total, &status, &inv.PDFGeneratedAt, &inv.CreatedAt, &inv.UpdatedAt,
	); err != nil {
		return Invoice{}, err
	}
	inv.Status = InvoiceStatus(status)
	return inv, nil
}

// ListClosings はテナントの締めを created_at DESC, id DESC で返す。
// 各締めに、その締めで作った請求の要約を付ける。
// Limit は既定 20・最大 100、Cursor は直前のページの最後の ID。
func (s *PostgresStore) ListClosings(ctx context.Context, tenantID string, p ListParams) ([]Closing, string, error) {
	limit := p.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}

	var items []Closing
	var nextCursor string
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		args := []any{}
		pageCond := ""
		if p.Cursor != "" {
			if !platform.IsUUID(p.Cursor) {
				return platform.ErrInvalidCursor
			}
			var cursorCreatedAt time.Time
			err := tx.QueryRow(ctx,
				`SELECT created_at FROM closings WHERE tenant_id = $1 AND id = $2`, p.Cursor,
			).Scan(&cursorCreatedAt)
			if errors.Is(err, pgx.ErrNoRows) {
				return platform.ErrInvalidCursor
			}
			if err != nil {
				return fmt.Errorf("カーソルの締めを取得できない: %w", err)
			}
			args = append(args, cursorCreatedAt, p.Cursor)
			pageCond = " AND (created_at, id) < ($2, $3)"
		}
		args = append(args, limit+1)
		rows, err := tx.Query(ctx,
			`SELECT `+closingColumns+` FROM closings
			 WHERE tenant_id = $1`+pageCond+`
			 ORDER BY created_at DESC, id DESC
			 LIMIT $`+fmt.Sprint(len(args)+1),
			args...,
		)
		if err != nil {
			return fmt.Errorf("締めを取得できない: %w", err)
		}
		defer rows.Close()

		closings := make([]Closing, 0, limit+1)
		for rows.Next() {
			c, err := scanClosing(rows)
			if err != nil {
				return fmt.Errorf("締めを読み取れない: %w", err)
			}
			closings = append(closings, c)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("締めを読み取れない: %w", err)
		}
		if len(closings) > limit {
			items = closings[:limit]
			nextCursor = items[limit-1].ID
		} else {
			items = closings
		}
		if len(items) == 0 {
			return nil
		}
		ids := make([]string, len(items))
		for i, c := range items {
			ids[i] = c.ID
		}
		summaries, err := loadInvoiceSummaries(ctx, tx, ids)
		if err != nil {
			return err
		}
		for i := range items {
			items[i].Invoices = summaries[items[i].ID]
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if items == nil {
		items = []Closing{}
	}
	return items, nextCursor, nil
}

// loadInvoiceSummaries は締めごとの請求の要約を返す。
func loadInvoiceSummaries(ctx context.Context, tx platform.TenantTx, closingIDs []string) (map[string][]InvoiceSummary, error) {
	placeholders := make([]string, len(closingIDs))
	args := make([]any, len(closingIDs))
	for i, id := range closingIDs {
		placeholders[i] = fmt.Sprintf("$%d", i+2)
		args[i] = id
	}
	rows, err := tx.Query(ctx,
		`SELECT i.closing_id, i.id, i.invoice_no, i.customer_id, c.code, c.name, i.total
		 FROM invoices i
		 JOIN customers c ON c.tenant_id = i.tenant_id AND c.id = i.customer_id
		 WHERE i.tenant_id = $1 AND i.closing_id IN (`+strings.Join(placeholders, ", ")+`)
		 ORDER BY i.invoice_no ASC, i.id ASC`,
		args...,
	)
	if err != nil {
		return nil, fmt.Errorf("請求の要約を取得できない: %w", err)
	}
	defer rows.Close()

	summaries := map[string][]InvoiceSummary{}
	for rows.Next() {
		var closingID string
		var s InvoiceSummary
		if err := rows.Scan(&closingID, &s.ID, &s.InvoiceNo, &s.CustomerID, &s.CustomerCode, &s.CustomerName, &s.Total); err != nil {
			return nil, fmt.Errorf("請求の要約を読み取れない: %w", err)
		}
		summaries[closingID] = append(summaries[closingID], s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("請求の要約を読み取れない: %w", err)
	}
	return summaries, nil
}

// shipmentBillingLine は締めの対象になる出荷明細 1 行。
type shipmentBillingLine struct {
	CustomerID   string
	CustomerCode string
	CustomerName string
	SalesOrderID string
	OrderNo      string
	ProductID    string
	ProductCode  string
	ProductName  string
	Quantity     int64
	UnitPrice    int64
	TaxRate      int
}

// customerInvoiceGroup は取引先ごとにまとめた請求の材料。
type customerInvoiceGroup struct {
	customerID   string
	customerCode string
	customerName string
	lines        []InvoiceLine
}

// RunClosing は対象期間(period_start <= shipped_on <= period_end)の shipped の出荷を
// 取引先ごとに集計し、取引先ごとに請求(issued)を作り、締めを closed で作る。
// 締め済みの期間と 1 日でも重なれば ErrInvalidTransition。
// 出荷が無い取引先には請求を作らない。出荷が 0 件でも締めは作る。
func (s *PostgresStore) RunClosing(ctx context.Context, tenantID, actorID string, in RunClosingInput, now time.Time) (Closing, error) {
	var result Closing
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		// 締め済みの期間と重なっていないか確かめる。
		var overlap int
		if err := tx.QueryRow(ctx,
			`SELECT count(*) FROM closings
			 WHERE tenant_id = $1 AND status = 'closed'
			   AND period_start <= $2::text::date AND period_end >= $3::text::date`,
			in.PeriodEnd, in.PeriodStart,
		).Scan(&overlap); err != nil {
			return fmt.Errorf("締め済みの期間を確認できない: %w", err)
		}
		if overlap > 0 {
			return ErrInvalidTransition
		}

		// 対象期間の shipped の出荷明細を取引先・受注の順に集める。
		rows, err := tx.Query(ctx,
			`SELECT so.customer_id, c.code, c.name,
			        sh.sales_order_id, so.order_no,
			        sl.product_id, p.code, p.name,
			        sl.quantity, sol.unit_price, sol.tax_rate
			 FROM shipment_lines sl
			 JOIN shipments sh ON sh.tenant_id = sl.tenant_id AND sh.id = sl.shipment_id
			 JOIN sales_order_lines sol ON sol.tenant_id = sl.tenant_id AND sol.id = sl.sales_order_line_id
			 JOIN sales_orders so ON so.tenant_id = sh.tenant_id AND so.id = sh.sales_order_id
			 JOIN customers c ON c.tenant_id = so.tenant_id AND c.id = so.customer_id
			 JOIN products p ON p.tenant_id = sl.tenant_id AND p.id = sl.product_id
			 WHERE sl.tenant_id = $1 AND sh.status = 'shipped'
			   AND sh.shipped_on >= $2::text::date AND sh.shipped_on <= $3::text::date
			 ORDER BY c.code ASC, c.id ASC, sh.shipped_on ASC, sh.id ASC, sol.line_no ASC, sl.id ASC`,
			in.PeriodStart, in.PeriodEnd,
		)
		if err != nil {
			return fmt.Errorf("締めの対象の出荷明細を取得できない: %w", err)
		}
		sourceLines := make([]shipmentBillingLine, 0)
		for rows.Next() {
			var l shipmentBillingLine
			if err := rows.Scan(
				&l.CustomerID, &l.CustomerCode, &l.CustomerName,
				&l.SalesOrderID, &l.OrderNo,
				&l.ProductID, &l.ProductCode, &l.ProductName,
				&l.Quantity, &l.UnitPrice, &l.TaxRate,
			); err != nil {
				rows.Close()
				return fmt.Errorf("締めの対象の出荷明細を読み取れない: %w", err)
			}
			sourceLines = append(sourceLines, l)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return fmt.Errorf("締めの対象の出荷明細を読み取れない: %w", err)
		}
		rows.Close()

		// 取引先ごとにまとめる(取得順のまま)。
		groups := make([]*customerInvoiceGroup, 0)
		groupByCustomer := map[string]*customerInvoiceGroup{}
		for _, l := range sourceLines {
			g, ok := groupByCustomer[l.CustomerID]
			if !ok {
				g = &customerInvoiceGroup{
					customerID:   l.CustomerID,
					customerCode: l.CustomerCode,
					customerName: l.CustomerName,
				}
				groupByCustomer[l.CustomerID] = g
				groups = append(groups, g)
			}
			g.lines = append(g.lines, InvoiceLine{
				ID:           uuid.NewString(),
				SalesOrderID: l.SalesOrderID,
				OrderNo:      l.OrderNo,
				ProductID:    l.ProductID,
				ProductCode:  l.ProductCode,
				ProductName:  l.ProductName,
				Quantity:     l.Quantity,
				UnitPrice:    l.UnitPrice,
				TaxRate:      l.TaxRate,
				Amount:       l.UnitPrice * l.Quantity,
			})
		}

		// 締めを作る。同じ期間がすでにある場合は一意制約違反を ErrInvalidTransition にする。
		closingID := uuid.NewString()
		if _, err := tx.Exec(ctx,
			`INSERT INTO closings (tenant_id, id, period_start, period_end, status, executed_by, executed_at, created_at)
			 VALUES ($1, $2, $3::text::date, $4::text::date, 'closed', $5, $6, $6)`,
			closingID, in.PeriodStart, in.PeriodEnd, actorID, now,
		); err != nil {
			if isUniqueViolation(err) {
				return ErrInvalidTransition
			}
			return fmt.Errorf("締めを登録できない: %w", err)
		}

		summaries := make([]InvoiceSummary, 0, len(groups))
		summaryAudits := make([]map[string]any, 0, len(groups))
		for _, g := range groups {
			invoiceNo, err := nextInvoiceNo(ctx, tx, in.PeriodEnd)
			if err != nil {
				return err
			}
			subtotal, tax, total := computeInvoiceTotals(g.lines)
			invoiceID := uuid.NewString()
			if _, err := tx.Exec(ctx,
				`INSERT INTO invoices
				 (tenant_id, id, invoice_no, customer_id, closing_id, period_start, period_end,
				  subtotal, tax, total, status, created_at, updated_at)
				 VALUES ($1, $2, $3, $4, $5, $6::text::date, $7::text::date, $8, $9, $10, 'issued', $11, $11)`,
				invoiceID, invoiceNo, g.customerID, closingID, in.PeriodStart, in.PeriodEnd,
				subtotal, tax, total, now,
			); err != nil {
				return fmt.Errorf("請求を登録できない: %w", err)
			}
			for _, l := range g.lines {
				if _, err := tx.Exec(ctx,
					`INSERT INTO invoice_lines
					 (tenant_id, id, invoice_id, sales_order_id, product_id, quantity, unit_price, tax_rate, amount, created_at)
					 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
					l.ID, invoiceID, l.SalesOrderID, l.ProductID, l.Quantity, l.UnitPrice, l.TaxRate, l.Amount, now,
				); err != nil {
					return fmt.Errorf("請求明細を登録できない: %w", err)
				}
			}

			summary := InvoiceSummary{
				ID:           invoiceID,
				InvoiceNo:    invoiceNo,
				CustomerID:   g.customerID,
				CustomerCode: g.customerCode,
				CustomerName: g.customerName,
				Total:        total,
			}
			summaries = append(summaries, summary)
			summaryAudits = append(summaryAudits, map[string]any{
				"invoice_no":  invoiceNo,
				"customer_id": g.customerID,
				"total":       total,
			})

			if err := insertAudit(ctx, tx, tenantID, actorID, audit.ActionInvoiceIssued, audit.EntityInvoice, invoiceID,
				map[string]any{
					"invoice_no":  invoiceNo,
					"customer_id": g.customerID,
					"total":       total,
				}, now); err != nil {
				return err
			}
		}

		if err := insertAudit(ctx, tx, tenantID, actorID, audit.ActionClosingExecuted, audit.EntityClosing, closingID,
			map[string]any{
				"period_start": in.PeriodStart,
				"period_end":   in.PeriodEnd,
				"invoices":     summaryAudits,
			}, now); err != nil {
			return err
		}

		result = Closing{
			ID:          closingID,
			PeriodStart: in.PeriodStart,
			PeriodEnd:   in.PeriodEnd,
			Status:      ClosingStatusClosed,
			ExecutedBy:  actorID,
			ExecutedAt:  now,
			Invoices:    summaries,
			CreatedAt:   now,
		}
		return nil
	})
	if err != nil {
		return Closing{}, err
	}
	return result, nil
}

// nextInvoiceNo は請求番号 INV-YYYYMM-0001 を採番する。YYYYMM は periodEnd の年月から取る。
// document_numbers の行を UPDATE ... RETURNING で増やすので、同時でも重複しない。
func nextInvoiceNo(ctx context.Context, tx platform.TenantTx, periodEnd string) (string, error) {
	t, ok := parseDate(periodEnd)
	if !ok {
		return "", fmt.Errorf("締めの終了日を解釈できない: %q", periodEnd)
	}
	period := t.Format("200601")
	var seq int
	if err := tx.QueryRow(ctx, `INSERT INTO document_numbers (tenant_id, kind, period, last_seq)
		VALUES ($1, 'invoice', $2, 1)
		ON CONFLICT (tenant_id, kind, period) DO UPDATE SET last_seq = document_numbers.last_seq + 1
		RETURNING last_seq`, period).Scan(&seq); err != nil {
		return "", fmt.Errorf("請求番号を採番できない: %w", err)
	}
	return fmt.Sprintf("INV-%s-%04d", period, seq), nil
}

// ListInvoices はテナントの請求を created_at DESC, id DESC で返す。要素の Lines は空。
// Limit は既定 20・最大 100、Cursor は直前のページの最後の ID。
func (s *PostgresStore) ListInvoices(ctx context.Context, tenantID string, f InvoiceFilter) ([]Invoice, string, error) {
	if _, err := validateFilter(f); err != nil {
		return nil, "", err
	}
	limit := f.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	if limit > maxLimit {
		limit = maxLimit
	}

	var items []Invoice
	var nextCursor string
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		args := []any{}
		addArg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args)+1)
		}
		where := ""
		if f.Status != "" {
			where += " AND i.status = " + addArg(f.Status)
		}
		if f.CustomerID != "" {
			where += " AND i.customer_id = " + addArg(f.CustomerID)
		}
		if f.Period != "" {
			monthStart, monthEnd, _ := parsePeriod(f.Period)
			where += " AND i.period_start >= " + addArg(monthStart) + "::text::date"
			where += " AND i.period_end <= " + addArg(monthEnd) + "::text::date"
		}
		if f.Cursor != "" {
			if !platform.IsUUID(f.Cursor) {
				return platform.ErrInvalidCursor
			}
			var cursorCreatedAt time.Time
			err := tx.QueryRow(ctx,
				`SELECT created_at FROM invoices WHERE tenant_id = $1 AND id = $2`, f.Cursor,
			).Scan(&cursorCreatedAt)
			if errors.Is(err, pgx.ErrNoRows) {
				return platform.ErrInvalidCursor
			}
			if err != nil {
				return fmt.Errorf("カーソルの請求を取得できない: %w", err)
			}
			where += " AND (i.created_at, i.id) < (" + addArg(cursorCreatedAt) + ", " + addArg(f.Cursor) + ")"
		}
		limitPlaceholder := addArg(limit + 1)
		rows, err := tx.Query(ctx,
			invoiceHeaderSelect+` WHERE i.tenant_id = $1`+where+`
			 ORDER BY i.created_at DESC, i.id DESC
			 LIMIT `+limitPlaceholder,
			args...,
		)
		if err != nil {
			return fmt.Errorf("請求を取得できない: %w", err)
		}
		defer rows.Close()

		invoices := make([]Invoice, 0, limit+1)
		for rows.Next() {
			inv, err := scanInvoiceHeader(rows)
			if err != nil {
				return fmt.Errorf("請求を読み取れない: %w", err)
			}
			inv.Lines = nil
			invoices = append(invoices, inv)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("請求を読み取れない: %w", err)
		}
		if len(invoices) > limit {
			items = invoices[:limit]
			nextCursor = items[limit-1].ID
		} else {
			items = invoices
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if items == nil {
		items = []Invoice{}
	}
	return items, nextCursor, nil
}

// GetInvoice は請求を明細つきで返す。なければ(他テナントの ID でも)ErrNotFound。
func (s *PostgresStore) GetInvoice(ctx context.Context, tenantID, id string) (Invoice, error) {
	inv, _, err := s.getInvoice(ctx, tenantID, id, false)
	return inv, err
}

// GetInvoiceForPDF は請求を明細つきで返し、請求先住所も返す。
// なければ(他テナントの ID でも)ErrNotFound。
func (s *PostgresStore) GetInvoiceForPDF(ctx context.Context, tenantID, id string) (Invoice, string, error) {
	return s.getInvoice(ctx, tenantID, id, true)
}

// getInvoice は請求を明細つきで取得する。withAddress なら請求先住所も取得する。
func (s *PostgresStore) getInvoice(ctx context.Context, tenantID, id string, withAddress bool) (Invoice, string, error) {
	if !platform.IsUUID(id) {
		return Invoice{}, "", ErrNotFound
	}
	var inv Invoice
	var billingAddress string
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		var err error
		if withAddress {
			row := tx.QueryRow(ctx,
				`SELECT i.id, i.invoice_no, i.customer_id, c.code, c.name, i.closing_id,
				        to_char(i.period_start, 'YYYY-MM-DD'), to_char(i.period_end, 'YYYY-MM-DD'),
				        i.subtotal, i.tax, i.total, i.status, i.pdf_generated_at, i.created_at, i.updated_at,
				        c.billing_address
				 FROM invoices i
				 JOIN customers c ON c.tenant_id = i.tenant_id AND c.id = i.customer_id
				 WHERE i.tenant_id = $1 AND i.id = $2`, id)
			var status string
			err = row.Scan(
				&inv.ID, &inv.InvoiceNo, &inv.CustomerID, &inv.CustomerCode, &inv.CustomerName, &inv.ClosingID,
				&inv.PeriodStart, &inv.PeriodEnd,
				&inv.Subtotal, &inv.Tax, &inv.Total, &status, &inv.PDFGeneratedAt, &inv.CreatedAt, &inv.UpdatedAt,
				&billingAddress,
			)
			inv.Status = InvoiceStatus(status)
		} else {
			inv, err = scanInvoiceHeader(tx.QueryRow(ctx,
				invoiceHeaderSelect+` WHERE i.tenant_id = $1 AND i.id = $2`, id))
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("請求を取得できない: %w", err)
		}
		lines, err := loadInvoiceLines(ctx, tx, inv.ID)
		if err != nil {
			return err
		}
		inv.Lines = lines
		return nil
	})
	if err != nil {
		return Invoice{}, "", err
	}
	return inv, billingAddress, nil
}

// loadInvoiceLines は請求明細を受注番号・商品の情報つきで返す。
func loadInvoiceLines(ctx context.Context, tx platform.TenantTx, invoiceID string) ([]InvoiceLine, error) {
	rows, err := tx.Query(ctx,
		`SELECT il.id, il.sales_order_id, so.order_no, il.product_id, p.code, p.name,
		        il.quantity, il.unit_price, il.tax_rate, il.amount
		 FROM invoice_lines il
		 JOIN sales_orders so ON so.tenant_id = il.tenant_id AND so.id = il.sales_order_id
		 JOIN products p ON p.tenant_id = il.tenant_id AND p.id = il.product_id
		 WHERE il.tenant_id = $1 AND il.invoice_id = $2
		 ORDER BY so.order_no ASC, p.code ASC, il.id ASC`,
		invoiceID,
	)
	if err != nil {
		return nil, fmt.Errorf("請求明細を取得できない: %w", err)
	}
	defer rows.Close()

	lines := make([]InvoiceLine, 0)
	for rows.Next() {
		var l InvoiceLine
		if err := rows.Scan(
			&l.ID, &l.SalesOrderID, &l.OrderNo, &l.ProductID, &l.ProductCode, &l.ProductName,
			&l.Quantity, &l.UnitPrice, &l.TaxRate, &l.Amount,
		); err != nil {
			return nil, fmt.Errorf("請求明細を読み取れない: %w", err)
		}
		lines = append(lines, l)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("請求明細を読み取れない: %w", err)
	}
	return lines, nil
}

// MarkInvoicePDFGenerated は pdf_generated_at と updated_at を更新し、entry を監査ログに記録する。
func (s *PostgresStore) MarkInvoicePDFGenerated(ctx context.Context, tenantID, id string, entry audit.Entry) error {
	if !platform.IsUUID(id) {
		return ErrNotFound
	}
	return s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		at := entry.CreatedAt
		tag, err := tx.Exec(ctx,
			`UPDATE invoices SET pdf_generated_at = $2, updated_at = $2 WHERE tenant_id = $1 AND id = $3`,
			at, id,
		)
		if err != nil {
			return fmt.Errorf("請求の PDF 生成日時を更新できない: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if err := audit.InsertTx(ctx, tx, entry); err != nil {
			return fmt.Errorf("監査ログを記録できない: %w", err)
		}
		return nil
	})
}

// ExportInvoices はフィルタに合う請求を明細つきで invoice_no ASC で返す(ページングなし)。
func (s *PostgresStore) ExportInvoices(ctx context.Context, tenantID string, f InvoiceFilter) ([]Invoice, error) {
	if _, err := validateFilter(f); err != nil {
		return nil, err
	}
	var items []Invoice
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		args := []any{}
		addArg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args)+1)
		}
		where := ""
		if f.Status != "" {
			where += " AND i.status = " + addArg(f.Status)
		}
		if f.CustomerID != "" {
			where += " AND i.customer_id = " + addArg(f.CustomerID)
		}
		if f.Period != "" {
			monthStart, monthEnd, _ := parsePeriod(f.Period)
			where += " AND i.period_start >= " + addArg(monthStart) + "::text::date"
			where += " AND i.period_end <= " + addArg(monthEnd) + "::text::date"
		}
		rows, err := tx.Query(ctx,
			invoiceHeaderSelect+` WHERE i.tenant_id = $1`+where+`
			 ORDER BY i.invoice_no ASC, i.id ASC`,
			args...,
		)
		if err != nil {
			return fmt.Errorf("請求を取得できない: %w", err)
		}
		defer rows.Close()

		invoices := make([]Invoice, 0)
		for rows.Next() {
			inv, err := scanInvoiceHeader(rows)
			if err != nil {
				return fmt.Errorf("請求を読み取れない: %w", err)
			}
			invoices = append(invoices, inv)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("請求を読み取れない: %w", err)
		}
		rows.Close()

		for i := range invoices {
			lines, err := loadInvoiceLines(ctx, tx, invoices[i].ID)
			if err != nil {
				return err
			}
			invoices[i].Lines = lines
		}
		items = invoices
		return nil
	})
	if err != nil {
		return nil, err
	}
	if items == nil {
		items = []Invoice{}
	}
	return items, nil
}

// insertAudit は監査ログを同じトランザクションで記録する。
func insertAudit(ctx context.Context, tx platform.TenantTx, tenantID, actorID, action, entityType, entityID string, after any, at time.Time) error {
	entry := audit.Entry{
		ID:         uuid.NewString(),
		TenantID:   tenantID,
		ActorID:    actorID,
		Action:     action,
		EntityType: entityType,
		EntityID:   entityID,
		CreatedAt:  at,
	}
	if after != nil {
		b, err := json.Marshal(after)
		if err != nil {
			return fmt.Errorf("監査ログの after を作れない: %w", err)
		}
		entry.After = b
	}
	if err := audit.InsertTx(ctx, tx, entry); err != nil {
		return fmt.Errorf("監査ログを記録できない: %w", err)
	}
	return nil
}

// isUniqueViolation は、Postgres の一意制約違反(23505)かを返す。
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
