// Package billing は、月次締め、請求、請求書 PDF、会計連携用 CSV という業務のまとまりを持つ。
// 締めと請求のルールは Service に置き、保存先は Store の裏に置く。
package billing

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"time"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/platform"
)

// 請求の操作に反したときのエラー。ハンドラはこれを HTTP の状態に変える。
var (
	// ErrNotFound は請求が見つからないこと(他テナントの ID を含む)を表す。
	ErrNotFound = fmt.Errorf("請求が見つからない: %w", platform.ErrNotFound)
	// ErrInvalidTransition は締め済みの期間と重なるなど、その状態からは操作できないことを表す。
	ErrInvalidTransition = fmt.Errorf("締めの状態からは操作できない: %w", platform.ErrInvalidTransition)
)

// ValidationError は入力のどの項目がなぜ正しくないかを表す。
// 業務パッケージ共通の platform.ValidationError の別名。
type ValidationError = platform.ValidationError

// 一覧の件数の既定値と上限。
const (
	defaultLimit = 20
	maxLimit     = 100
)

// periodPattern は請求一覧の period の形(YYYY-MM)。
var periodPattern = regexp.MustCompile(`^\d{4}-\d{2}$`)

// ClosingStatus は締めの状態。
type ClosingStatus string

const (
	// ClosingStatusClosed は締め済み。
	ClosingStatusClosed ClosingStatus = "closed"
)

// Valid は、定義済みの状態かどうかを返す。
func (s ClosingStatus) Valid() bool {
	return s == ClosingStatusClosed
}

// InvoiceStatus は請求の状態。
type InvoiceStatus string

const (
	// InvoiceStatusIssued は発行済み(未入金)。
	InvoiceStatusIssued InvoiceStatus = "issued"
	// InvoiceStatusPaid は入金済み。
	InvoiceStatusPaid InvoiceStatus = "paid"
)

// Valid は、定義済みの状態かどうかを返す。
func (s InvoiceStatus) Valid() bool {
	return s == InvoiceStatusIssued || s == InvoiceStatusPaid
}

// Closing は closings テーブルの 1 行と、その締めで作った請求の要約。
type Closing struct {
	ID          string           `json:"id"`
	PeriodStart string           `json:"period_start"`
	PeriodEnd   string           `json:"period_end"`
	Status      ClosingStatus    `json:"status"`
	ExecutedBy  string           `json:"executed_by"`
	ExecutedAt  time.Time        `json:"executed_at"`
	Invoices    []InvoiceSummary `json:"invoices,omitempty"`
	CreatedAt   time.Time        `json:"created_at"`
}

// InvoiceSummary は締めの一覧に付ける請求の要約。
type InvoiceSummary struct {
	ID           string `json:"id"`
	InvoiceNo    string `json:"invoice_no"`
	CustomerID   string `json:"customer_id"`
	CustomerCode string `json:"customer_code"`
	CustomerName string `json:"customer_name"`
	Total        int64  `json:"total"`
}

// Invoice は invoices テーブルの 1 行と、その明細。
type Invoice struct {
	ID             string        `json:"id"`
	InvoiceNo      string        `json:"invoice_no"`
	CustomerID     string        `json:"customer_id"`
	CustomerCode   string        `json:"customer_code"`
	CustomerName   string        `json:"customer_name"`
	ClosingID      string        `json:"closing_id"`
	PeriodStart    string        `json:"period_start"`
	PeriodEnd      string        `json:"period_end"`
	Subtotal       int64         `json:"subtotal"`
	Tax            int64         `json:"tax"`
	Total          int64         `json:"total"`
	Status         InvoiceStatus `json:"status"`
	Lines          []InvoiceLine `json:"lines,omitempty"`
	PDFGeneratedAt *time.Time    `json:"pdf_generated_at"`
	CreatedAt      time.Time     `json:"created_at"`
	UpdatedAt      time.Time     `json:"updated_at"`
}

// InvoiceLine は invoice_lines テーブルの 1 行と、受注・商品の表示用の情報。
type InvoiceLine struct {
	ID           string `json:"id"`
	SalesOrderID string `json:"sales_order_id"`
	OrderNo      string `json:"order_no"`
	ProductID    string `json:"product_id"`
	ProductCode  string `json:"product_code"`
	ProductName  string `json:"product_name"`
	Quantity     int64  `json:"quantity"`
	UnitPrice    int64  `json:"unit_price"`
	TaxRate      int    `json:"tax_rate"`
	Amount       int64  `json:"amount"`
}

// ListParams は締め一覧のページの指定。
// Limit が 0 なら 20、Cursor が空なら先頭から返す。
// Cursor は直前のページの最後の要素の ID。
type ListParams struct {
	Limit  int
	Cursor string
}

// RunClosingInput は締めを実行する期間の入力。
type RunClosingInput struct {
	PeriodStart string `json:"period_start"`
	PeriodEnd   string `json:"period_end"`
}

// InvoiceFilter は請求一覧・会計 CSV の絞り込み。
// Period は YYYY-MM、Status は issued / paid、CustomerID は UUID。
// Limit が 0 なら 20、Cursor が空なら先頭から返す。
type InvoiceFilter struct {
	CustomerID string
	Period     string
	Status     string
	Limit      int
	Cursor     string
}

// Store は締めと請求の保存先。
// 締めの実行は、請求の作成・採番・監査ログの記録を 1 つのトランザクションで行う。
type Store interface {
	// ListClosings はテナントの締めを created_at DESC, id DESC で返し、各締めに請求の要約を付ける。
	ListClosings(ctx context.Context, tenantID string, p ListParams) (items []Closing, nextCursor string, err error)
	// RunClosing は対象期間の shipped の出荷を取引先ごとに請求にまとめ、締めを closed で作る。
	// 締め済みの期間と重なれば ErrInvalidTransition。
	RunClosing(ctx context.Context, tenantID, actorID string, in RunClosingInput, now time.Time) (Closing, error)
	// ListInvoices はテナントの請求を created_at DESC, id DESC で返す。要素の Lines は空。
	ListInvoices(ctx context.Context, tenantID string, f InvoiceFilter) (items []Invoice, nextCursor string, err error)
	// GetInvoice は請求を明細つきで返す。なければ(他テナントの ID でも)ErrNotFound。
	GetInvoice(ctx context.Context, tenantID, id string) (Invoice, error)
	// GetInvoiceForPDF は請求を明細つきで返し、請求先住所も返す。
	// なければ(他テナントの ID でも)ErrNotFound。
	GetInvoiceForPDF(ctx context.Context, tenantID, id string) (Invoice, string, error)
	// MarkInvoicePDFGenerated は pdf_generated_at と updated_at を更新し、entry を監査ログに記録する。
	// 請求がいなければ(他テナントの ID でも)ErrNotFound。
	MarkInvoicePDFGenerated(ctx context.Context, tenantID, id string, entry audit.Entry) error
	// ExportInvoices はフィルタに合う請求を明細つきで invoice_no ASC で返す(ページングなし)。
	ExportInvoices(ctx context.Context, tenantID string, f InvoiceFilter) ([]Invoice, error)
}

// parseDate は YYYY-MM-DD の実在する日付を time.Time(UTC)に変える。
func parseDate(s string) (time.Time, bool) {
	if len(s) != 10 {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

// parsePeriod は YYYY-MM の月を解釈し、その月の初日と末日を YYYY-MM-DD で返す。
func parsePeriod(s string) (monthStart, monthEnd string, ok bool) {
	if !periodPattern.MatchString(s) {
		return "", "", false
	}
	t, err := time.Parse("2006-01", s)
	if err != nil {
		return "", "", false
	}
	return t.Format("2006-01-02"), t.AddDate(0, 1, -1).Format("2006-01-02"), true
}

// taxForRate は課税対象額に対する消費税を返す(R2: 1 円未満は切り捨て)。
func taxForRate(taxable int64, rate int) int64 {
	return taxable * int64(rate) / 100
}

// computeInvoiceTotals は明細から税抜合計・税合計・税込合計を計算する(R2)。
// 消費税は税率ごとに課税対象額を合計してから計算する。
func computeInvoiceTotals(lines []InvoiceLine) (subtotal, tax, total int64) {
	taxableByRate := map[int]int64{}
	for _, l := range lines {
		subtotal += l.Amount
		taxableByRate[l.TaxRate] += l.Amount
	}
	rates := make([]int, 0, len(taxableByRate))
	for r := range taxableByRate {
		rates = append(rates, r)
	}
	sort.Ints(rates)
	for _, r := range rates {
		tax += taxForRate(taxableByRate[r], r)
	}
	return subtotal, tax, subtotal + tax
}

// validateFilter は請求一覧・会計 CSV の絞り込みを検証し、Limit を整えたものを返す。
func validateFilter(f InvoiceFilter) (InvoiceFilter, error) {
	if f.Status != "" && !InvoiceStatus(f.Status).Valid() {
		return InvoiceFilter{}, &ValidationError{Field: "status", Reason: "invalid"}
	}
	if f.Period != "" {
		if _, _, ok := parsePeriod(f.Period); !ok {
			return InvoiceFilter{}, &ValidationError{Field: "period", Reason: "invalid"}
		}
	}
	if f.CustomerID != "" && !platform.IsUUID(f.CustomerID) {
		return InvoiceFilter{}, &ValidationError{Field: "customer_id", Reason: "invalid"}
	}
	if f.Cursor != "" && !platform.IsUUID(f.Cursor) {
		return InvoiceFilter{}, platform.ErrInvalidCursor
	}
	if f.Limit <= 0 {
		f.Limit = defaultLimit
	}
	if f.Limit > maxLimit {
		f.Limit = maxLimit
	}
	return f, nil
}
