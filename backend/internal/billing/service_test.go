package billing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/platform"
)

const testTenantID = "11111111-1111-1111-1111-111111111111"

// fakeStore は Service の単体テストで使う Store のフェイク。
type fakeStore struct {
	closings      []Closing
	closingCursor string
	invoices      []Invoice
	invoiceCursor string
	getInvoice    Invoice
	pdfAddress    string
	exported      []Invoice
	err           error

	called           string
	lastTenantID     string
	lastActorID      string
	lastListParams   ListParams
	lastRunClosingIn RunClosingInput
	lastFilter       InvoiceFilter
	lastMarkEntry    audit.Entry
	markCalled       bool
}

func (f *fakeStore) ListClosings(_ context.Context, tenantID string, p ListParams) ([]Closing, string, error) {
	f.called = "ListClosings"
	f.lastTenantID = tenantID
	f.lastListParams = p
	return f.closings, f.closingCursor, f.err
}

func (f *fakeStore) RunClosing(_ context.Context, tenantID, actorID string, in RunClosingInput, _ time.Time) (Closing, error) {
	f.called = "RunClosing"
	f.lastTenantID = tenantID
	f.lastActorID = actorID
	f.lastRunClosingIn = in
	if f.err != nil {
		return Closing{}, f.err
	}
	if len(f.closings) > 0 {
		return f.closings[0], nil
	}
	return Closing{
		ID: "closing-1", PeriodStart: in.PeriodStart, PeriodEnd: in.PeriodEnd,
		Status: ClosingStatusClosed, ExecutedBy: actorID,
	}, nil
}

func (f *fakeStore) ListInvoices(_ context.Context, tenantID string, filter InvoiceFilter) ([]Invoice, string, error) {
	f.called = "ListInvoices"
	f.lastTenantID = tenantID
	f.lastFilter = filter
	return f.invoices, f.invoiceCursor, f.err
}

func (f *fakeStore) GetInvoice(_ context.Context, tenantID, id string) (Invoice, error) {
	f.called = "GetInvoice"
	f.lastTenantID = tenantID
	if f.err != nil {
		return Invoice{}, f.err
	}
	return f.getInvoice, nil
}

func (f *fakeStore) GetInvoiceForPDF(_ context.Context, tenantID, id string) (Invoice, string, error) {
	f.called = "GetInvoiceForPDF"
	f.lastTenantID = tenantID
	if f.err != nil {
		return Invoice{}, "", f.err
	}
	return f.getInvoice, f.pdfAddress, nil
}

func (f *fakeStore) MarkInvoicePDFGenerated(_ context.Context, tenantID, id string, entry audit.Entry) error {
	f.called = "MarkInvoicePDFGenerated"
	f.lastTenantID = tenantID
	f.lastMarkEntry = entry
	f.markCalled = true
	return f.err
}

func (f *fakeStore) ExportInvoices(_ context.Context, tenantID string, filter InvoiceFilter) ([]Invoice, error) {
	f.called = "ExportInvoices"
	f.lastTenantID = tenantID
	f.lastFilter = filter
	return f.exported, f.err
}

func actorWithRole(role string) platform.Actor {
	return platform.Actor{UserID: "actor-" + role, TenantID: testTenantID, Role: role}
}

func newTestService() (*Service, *fakeStore) {
	store := &fakeStore{}
	return NewService(store), store
}

func TestServiceListClosingsAllowsOnlyAdmin(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newTestService()
	store.closings = []Closing{{ID: "closing-1", PeriodStart: "2027-01-01", PeriodEnd: "2027-01-31", Status: ClosingStatusClosed}}

	// Act & Assert: admin は取得できる。
	got, _, err := svc.ListClosings(ctx, actorWithRole(platform.RoleAdmin), ListParams{})
	if err != nil {
		t.Fatalf("admin は締めの一覧を取得できるはず: %v", err)
	}
	if len(got) != 1 || store.lastTenantID != testTenantID {
		t.Fatalf("締めの一覧が違う: %+v tenant=%q", got, store.lastTenantID)
	}

	// Act & Assert: sales と warehouse は拒否される。
	for _, role := range []string{platform.RoleSales, platform.RoleWarehouse} {
		if _, _, err := svc.ListClosings(ctx, actorWithRole(role), ListParams{}); !errors.Is(err, platform.ErrForbidden) {
			t.Fatalf("%s は締めの一覧を取得できないはず: got %v", role, err)
		}
	}
}

func TestServiceListClosingsNormalizesLimitAndRejectsInvalidCursor(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newTestService()

	// Act: limit 0 は既定値、limit 200 は上限に丸める。
	if _, _, err := svc.ListClosings(ctx, actorWithRole(platform.RoleAdmin), ListParams{}); err != nil {
		t.Fatalf("一覧を取得できない: %v", err)
	}
	if store.lastListParams.Limit != 20 {
		t.Fatalf("limit 0 は 20 になるはず: got %d", store.lastListParams.Limit)
	}
	if _, _, err := svc.ListClosings(ctx, actorWithRole(platform.RoleAdmin), ListParams{Limit: 200}); err != nil {
		t.Fatalf("一覧を取得できない: %v", err)
	}
	if store.lastListParams.Limit != 100 {
		t.Fatalf("limit 200 は 100 になるはず: got %d", store.lastListParams.Limit)
	}

	// Act: UUID でないカーソル。
	_, _, err := svc.ListClosings(ctx, actorWithRole(platform.RoleAdmin), ListParams{Cursor: "abc"})

	// Assert
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("UUID でないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}

func TestServiceRunClosingAllowsOnlyAdmin(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newTestService()
	in := RunClosingInput{PeriodStart: "2027-01-01", PeriodEnd: "2027-01-31"}

	// Act & Assert: sales と warehouse は拒否される。
	for _, role := range []string{platform.RoleSales, platform.RoleWarehouse} {
		if _, err := svc.RunClosing(ctx, actorWithRole(role), in); !errors.Is(err, platform.ErrForbidden) {
			t.Fatalf("%s は締めを実行できないはず: got %v", role, err)
		}
	}
	if store.called != "" {
		t.Fatalf("権限がないときは保存先を呼ばないはず: got %s", store.called)
	}

	// Act: admin は実行できる。
	got, err := svc.RunClosing(ctx, actorWithRole(platform.RoleAdmin), in)

	// Assert
	if err != nil {
		t.Fatalf("admin は締めを実行できるはず: %v", err)
	}
	if got.Status != ClosingStatusClosed || store.lastActorID != "actor-admin" {
		t.Fatalf("締めの結果が違う: %+v", got)
	}
}

func TestServiceRunClosingValidation(t *testing.T) {
	cases := []struct {
		name   string
		in     RunClosingInput
		field  string
		reason string
	}{
		{
			name:   "開始日が空",
			in:     RunClosingInput{PeriodStart: "  ", PeriodEnd: "2027-01-31"},
			field:  "period_start",
			reason: "required",
		},
		{
			name:   "終了日が空",
			in:     RunClosingInput{PeriodStart: "2027-01-01", PeriodEnd: ""},
			field:  "period_end",
			reason: "required",
		},
		{
			name:   "開始日の形が違う",
			in:     RunClosingInput{PeriodStart: "2027/01/01", PeriodEnd: "2027-01-31"},
			field:  "period_start",
			reason: "invalid",
		},
		{
			name:   "存在しない日付",
			in:     RunClosingInput{PeriodStart: "2027-01-01", PeriodEnd: "2027-02-30"},
			field:  "period_end",
			reason: "invalid",
		},
		{
			name:   "開始日が終了日より後",
			in:     RunClosingInput{PeriodStart: "2027-02-01", PeriodEnd: "2027-01-31"},
			field:  "period_end",
			reason: "out_of_range",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			ctx := context.Background()
			svc, store := newTestService()

			// Act
			_, err := svc.RunClosing(ctx, actorWithRole(platform.RoleAdmin), tc.in)

			// Assert
			var ve *platform.ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("ValidationError が返るはず: got %v", err)
			}
			if ve.Field != tc.field || ve.Reason != tc.reason {
				t.Fatalf("項目と理由が違う: got=%+v want={%s %s}", ve, tc.field, tc.reason)
			}
			if store.called != "" {
				t.Fatalf("検証エラーのときは保存先を呼ばないはず: got %s", store.called)
			}
		})
	}
}

func TestServiceRunClosingAcceptsSameDayPeriod(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, _ := newTestService()

	// Act
	_, err := svc.RunClosing(ctx, actorWithRole(platform.RoleAdmin), RunClosingInput{PeriodStart: "2027-01-31", PeriodEnd: "2027-01-31"})

	// Assert
	if err != nil {
		t.Fatalf("開始日と終了日が同じ期間は実行できるはず: %v", err)
	}
}

func TestServiceRunClosingOverlapIsInvalidTransition(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newTestService()
	store.err = ErrInvalidTransition

	// Act
	_, err := svc.RunClosing(ctx, actorWithRole(platform.RoleAdmin), RunClosingInput{PeriodStart: "2027-01-01", PeriodEnd: "2027-01-31"})

	// Assert
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("重なる期間は ErrInvalidTransition のはず: got %v", err)
	}
	if !errors.Is(err, platform.ErrInvalidTransition) {
		t.Fatalf("ErrInvalidTransition は platform.ErrInvalidTransition を包むはず: got %v", err)
	}
}

func TestServiceListInvoicesAllowsAdminAndSales(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newTestService()
	store.invoices = []Invoice{{ID: "inv-1", InvoiceNo: "INV-202701-0001", Status: InvoiceStatusIssued}}

	// Act & Assert: admin と sales は取得できる。
	for _, role := range []string{platform.RoleAdmin, platform.RoleSales} {
		got, _, err := svc.ListInvoices(ctx, actorWithRole(role), InvoiceFilter{})
		if err != nil {
			t.Fatalf("%s は請求の一覧を取得できるはず: %v", role, err)
		}
		if len(got) != 1 {
			t.Fatalf("%s に 1 件返るはず: got %d", role, len(got))
		}
	}

	// Act & Assert: warehouse は拒否される。
	if _, _, err := svc.ListInvoices(ctx, actorWithRole(platform.RoleWarehouse), InvoiceFilter{}); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("warehouse は請求の一覧を取得できないはず: got %v", err)
	}
}

func TestServiceListInvoicesFilterValidation(t *testing.T) {
	validCustomerID := "22222222-2222-2222-2222-222222222222"
	cases := []struct {
		name   string
		filter InvoiceFilter
		field  string
		reason string
	}{
		{
			name:   "状態が未定義",
			filter: InvoiceFilter{Status: "cancelled"},
			field:  "status",
			reason: "invalid",
		},
		{
			name:   "期間の形が違う",
			filter: InvoiceFilter{Period: "2027-1"},
			field:  "period",
			reason: "invalid",
		},
		{
			name:   "期間の月が範囲外",
			filter: InvoiceFilter{Period: "2027-13"},
			field:  "period",
			reason: "invalid",
		},
		{
			name:   "取引先 ID が UUID でない",
			filter: InvoiceFilter{CustomerID: "abc"},
			field:  "customer_id",
			reason: "invalid",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			ctx := context.Background()
			svc, store := newTestService()

			// Act
			_, _, err := svc.ListInvoices(ctx, actorWithRole(platform.RoleAdmin), tc.filter)

			// Assert
			var ve *platform.ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("ValidationError が返るはず: got %v", err)
			}
			if ve.Field != tc.field || ve.Reason != tc.reason {
				t.Fatalf("項目と理由が違う: got=%+v want={%s %s}", ve, tc.field, tc.reason)
			}
			if store.called != "" {
				t.Fatalf("検証エラーのときは保存先を呼ばないはず: got %s", store.called)
			}
		})
	}

	t.Run("カーソルが UUID でない", func(t *testing.T) {
		ctx := context.Background()
		svc, _ := newTestService()
		if _, _, err := svc.ListInvoices(ctx, actorWithRole(platform.RoleAdmin), InvoiceFilter{Cursor: "abc"}); !errors.Is(err, platform.ErrInvalidCursor) {
			t.Fatalf("UUID でないカーソルは ErrInvalidCursor のはず: got %v", err)
		}
	})

	t.Run("正しいフィルタは整えて渡す", func(t *testing.T) {
		ctx := context.Background()
		svc, store := newTestService()
		_, _, err := svc.ListInvoices(ctx, actorWithRole(platform.RoleSales), InvoiceFilter{
			CustomerID: validCustomerID, Period: "2027-01", Status: "issued", Limit: 500,
		})
		if err != nil {
			t.Fatalf("請求の一覧を取得できない: %v", err)
		}
		want := InvoiceFilter{CustomerID: validCustomerID, Period: "2027-01", Status: "issued", Limit: 100}
		if store.lastFilter != want {
			t.Fatalf("保存先に渡すフィルタが違う: got=%+v want=%+v", store.lastFilter, want)
		}
	})

	t.Run("limit 0 は 20", func(t *testing.T) {
		ctx := context.Background()
		svc, store := newTestService()
		if _, _, err := svc.ListInvoices(ctx, actorWithRole(platform.RoleAdmin), InvoiceFilter{}); err != nil {
			t.Fatalf("請求の一覧を取得できない: %v", err)
		}
		if store.lastFilter.Limit != 20 {
			t.Fatalf("limit 0 は 20 になるはず: got %d", store.lastFilter.Limit)
		}
	})
}

func TestServiceGetInvoiceRolesAndInvalidID(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newTestService()
	store.getInvoice = Invoice{ID: "22222222-2222-2222-2222-222222222222", InvoiceNo: "INV-202701-0001"}

	// Act & Assert: admin と sales は取得できる。
	for _, role := range []string{platform.RoleAdmin, platform.RoleSales} {
		if _, err := svc.GetInvoice(ctx, actorWithRole(role), store.getInvoice.ID); err != nil {
			t.Fatalf("%s は請求を取得できるはず: %v", role, err)
		}
	}

	// Act & Assert: warehouse は拒否される。
	if _, err := svc.GetInvoice(ctx, actorWithRole(platform.RoleWarehouse), store.getInvoice.ID); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("warehouse は請求を取得できないはず: got %v", err)
	}

	// Act & Assert: UUID でない ID は ErrNotFound。
	if _, err := svc.GetInvoice(ctx, actorWithRole(platform.RoleAdmin), "abc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない ID は ErrNotFound のはず: got %v", err)
	}
}

func TestServiceInvoicePDFGeneratesPDFAndRecordsAudit(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newTestService()
	invoiceID := "22222222-2222-2222-2222-222222222222"
	store.getInvoice = Invoice{
		ID: invoiceID, InvoiceNo: "INV-202701-0001",
		CustomerCode: "C-001", CustomerName: "株式会社テスト",
		PeriodStart: "2027-01-01", PeriodEnd: "2027-01-31",
		Subtotal: 1030, Tax: 95, Total: 1125, Status: InvoiceStatusIssued,
		Lines: []InvoiceLine{
			{ID: "line-1", SalesOrderID: "so-1", OrderNo: "SO-202701-0001", ProductID: "p-1", ProductCode: "P-001", ProductName: "ボルト", Quantity: 7, UnitPrice: 90, TaxRate: 10, Amount: 630},
			{ID: "line-2", SalesOrderID: "so-1", OrderNo: "SO-202701-0001", ProductID: "p-2", ProductCode: "P-002", ProductName: "ナット", Quantity: 4, UnitPrice: 100, TaxRate: 10, Amount: 400},
		},
	}
	store.pdfAddress = "東京都千代田区1-1-1"

	// Act
	pdf, filename, err := svc.InvoicePDF(ctx, actorWithRole(platform.RoleSales), invoiceID)

	// Assert: PDF のバイト列とファイル名が返る。
	if err != nil {
		t.Fatalf("請求書 PDF を生成できない: %v", err)
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("PDF のバイト列が返るはず: head=%q", pdf[:min(len(pdf), 16)])
	}
	if len(pdf) < 1000 {
		t.Fatalf("PDF が小さすぎる: %d bytes", len(pdf))
	}
	if filename != "INV-202701-0001.pdf" {
		t.Fatalf("ファイル名が違う: got %q", filename)
	}

	// Assert: 監査ログ invoice.pdf_generated が保存先に渡る。
	if !store.markCalled {
		t.Fatal("PDF 生成日時の更新が呼ばれるはず")
	}
	e := store.lastMarkEntry
	if e.Action != audit.ActionInvoicePDFGenerated || e.EntityType != audit.EntityInvoice ||
		e.EntityID != invoiceID || e.ActorID != "actor-sales" || e.TenantID != testTenantID {
		t.Fatalf("監査ログの項目が違う: %+v", e)
	}
	var after map[string]any
	if err := json.Unmarshal(e.After, &after); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	if after["invoice_no"] != "INV-202701-0001" {
		t.Fatalf("after の請求番号が違う: %+v", after)
	}

	// Assert: warehouse は拒否され、UUID でない ID は ErrNotFound。
	if _, _, err := svc.InvoicePDF(ctx, actorWithRole(platform.RoleWarehouse), invoiceID); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("warehouse は PDF を生成できないはず: got %v", err)
	}
	if _, _, err := svc.InvoicePDF(ctx, actorWithRole(platform.RoleAdmin), "abc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない ID は ErrNotFound のはず: got %v", err)
	}
}

func TestServiceExportInvoicesCSV(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newTestService()
	store.exported = []Invoice{
		{
			InvoiceNo: "INV-202701-0002", CustomerCode: "C-002", CustomerName: "テスト,商事",
			PeriodStart: "2027-01-01", PeriodEnd: "2027-01-31",
			Lines: []InvoiceLine{
				{Amount: 105, TaxRate: 10},
				{Amount: 100, TaxRate: 10},
				{Amount: 99, TaxRate: 8},
			},
		},
		{
			InvoiceNo: "INV-202701-0001", CustomerCode: "C-001", CustomerName: "株式会社テスト",
			PeriodStart: "2027-01-01", PeriodEnd: "2027-01-31",
			Lines: []InvoiceLine{
				{Amount: 1000, TaxRate: 10},
			},
		},
	}

	// Act
	raw, err := svc.ExportInvoicesCSV(ctx, actorWithRole(platform.RoleSales), InvoiceFilter{Period: "2027-01"})

	// Assert: invoice_no 順・税率順に並び、税は税率ごとに端数切り捨てで計算する。
	if err != nil {
		t.Fatalf("会計 CSV を出力できない: %v", err)
	}
	want := strings.Join([]string{
		"invoice_no,customer_code,customer_name,period_start,period_end,tax_rate,taxable_amount,tax_amount,total",
		"INV-202701-0001,C-001,株式会社テスト,2027-01-01,2027-01-31,10,1000,100,1100",
		`INV-202701-0002,C-002,"テスト,商事",2027-01-01,2027-01-31,8,99,7,106`,
		`INV-202701-0002,C-002,"テスト,商事",2027-01-01,2027-01-31,10,205,20,225`,
		"",
	}, "\n")
	if string(raw) != want {
		t.Fatalf("CSV の内容が違う:\ngot:\n%s\nwant:\n%s", raw, want)
	}
	if bytes.Contains(raw, []byte("\r")) {
		t.Fatalf("改行は LF のはず: %q", raw)
	}

	// Assert: 絞り込みが検証され、保存先に渡る。
	if store.lastFilter.Period != "2027-01" {
		t.Fatalf("絞り込みが保存先に渡るはず: %+v", store.lastFilter)
	}

	// Act & Assert: warehouse は拒否される。
	if _, err := svc.ExportInvoicesCSV(ctx, actorWithRole(platform.RoleWarehouse), InvoiceFilter{}); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("warehouse は CSV を出力できないはず: got %v", err)
	}

	// Act & Assert: 絞り込みが不正なら ValidationError。
	_, err = svc.ExportInvoicesCSV(ctx, actorWithRole(platform.RoleAdmin), InvoiceFilter{Period: "2027/01"})
	var ve *platform.ValidationError
	if !errors.As(err, &ve) || ve.Field != "period" || ve.Reason != "invalid" {
		t.Fatalf("不正な期間は ValidationError(period, invalid)のはず: got %v", err)
	}
}

func TestComputeInvoiceTotals(t *testing.T) {
	// Arrange
	lines := []InvoiceLine{
		{Amount: 105, TaxRate: 10},
		{Amount: 100, TaxRate: 10},
		{Amount: 99, TaxRate: 8},
		{Amount: 50, TaxRate: 8},
	}

	// Act
	subtotal, tax, total := computeInvoiceTotals(lines)

	// Assert: 10% は floor(205*10/100)=20、8% は floor(149*8/100)=11。
	if subtotal != 354 || tax != 31 || total != 385 {
		t.Fatalf("合計が違う: subtotal=%d tax=%d total=%d", subtotal, tax, total)
	}
}

func TestBillingJSONTags(t *testing.T) {
	// Arrange
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	c := Closing{
		ID: "cl-1", PeriodStart: "2027-01-01", PeriodEnd: "2027-01-31",
		Status: ClosingStatusClosed, ExecutedBy: "u-1", ExecutedAt: now, CreatedAt: now,
	}
	inv := Invoice{
		ID: "inv-1", InvoiceNo: "INV-202701-0001", Status: InvoiceStatusIssued,
		PDFGeneratedAt: nil, CreatedAt: now, UpdatedAt: now,
	}

	// Act
	rawClosing, err := json.Marshal(c)
	if err != nil {
		t.Fatalf("締めを JSON にできない: %v", err)
	}
	rawInvoice, err := json.Marshal(inv)
	if err != nil {
		t.Fatalf("請求を JSON にできない: %v", err)
	}

	// Assert: 空の invoices / lines は出さない。
	var cm, im map[string]any
	if err := json.Unmarshal(rawClosing, &cm); err != nil {
		t.Fatalf("締めの JSON を読み取れない: %v", err)
	}
	if _, ok := cm["invoices"]; ok {
		t.Fatalf("請求が空なら invoices は出さないはず: %s", rawClosing)
	}
	if cm["period_start"] != "2027-01-01" || cm["executed_by"] != "u-1" {
		t.Fatalf("締めの JSON の項目が違う: %s", rawClosing)
	}
	if err := json.Unmarshal(rawInvoice, &im); err != nil {
		t.Fatalf("請求の JSON を読み取れない: %v", err)
	}
	if _, ok := im["lines"]; ok {
		t.Fatalf("明細が空なら lines は出さないはず: %s", rawInvoice)
	}
	if _, ok := im["pdf_generated_at"]; !ok || im["pdf_generated_at"] != nil {
		t.Fatalf("pdf_generated_at は null で出るはず: %s", rawInvoice)
	}
}
