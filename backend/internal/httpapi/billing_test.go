package httpapi

import (
	"encoding/json"
	"net/http"
	"testing"

	"example.com/order-inventory-saas/internal/billing"
	"example.com/order-inventory-saas/internal/platform"
	"example.com/order-inventory-saas/internal/user"
)

func TestListClosings(t *testing.T) {
	// Arrange
	items := []billing.Closing{{ID: "cl1", PeriodStart: "2027-01-01", PeriodEnd: "2027-01-31", Status: billing.ClosingStatusClosed}}
	fake := &fakeBillingService{closings: items, closingsNext: "cl1"}
	h := newStage1Handler(t, stage1Deps{billing: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/closings?limit=10&cursor=cl0", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastList.Limit != 10 || fake.lastList.Cursor != "cl0" {
		t.Fatalf("一覧の指定が違う: %+v", fake.lastList)
	}
	if fake.lastActor.Role != platform.RoleAdmin {
		t.Fatalf("Actor が違う: %+v", fake.lastActor)
	}
	var body struct {
		Items      []billing.Closing `json:"items"`
		NextCursor *string           `json:"next_cursor"`
	}
	decodeJSONBody(t, rec, &body)
	if len(body.Items) != 1 || body.Items[0].ID != "cl1" {
		t.Fatalf("items が違う: %+v", body.Items)
	}
	if body.NextCursor == nil || *body.NextCursor != "cl1" {
		t.Fatalf("next_cursor が違う: %v", body.NextCursor)
	}
}

func TestListClosingsEmpty(t *testing.T) {
	// Arrange
	h := newStage1Handler(t, stage1Deps{})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/closings", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	assertEmptyList(t, rec)
}

func TestRunClosing(t *testing.T) {
	// Arrange
	fake := &fakeBillingService{closingRes: billing.Closing{ID: "cl1", PeriodStart: "2027-01-01", PeriodEnd: "2027-01-31", Status: billing.ClosingStatusClosed}}
	h := newStage1Handler(t, stage1Deps{billing: fake})

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/closings", "admin@example.com",
		`{"period_start":"2027-01-01","period_end":"2027-01-31"}`)

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastClosing.PeriodStart != "2027-01-01" || fake.lastClosing.PeriodEnd != "2027-01-31" {
		t.Fatalf("期間が違う: %+v", fake.lastClosing)
	}
	var body billing.Closing
	decodeJSONBody(t, rec, &body)
	if body.ID != "cl1" || body.Status != billing.ClosingStatusClosed {
		t.Fatalf("返した締めが違う: %+v", body)
	}
}

func TestRunClosingValidationError(t *testing.T) {
	// Arrange
	fake := &fakeBillingService{closingErr: &platform.ValidationError{Field: "period_start", Reason: "invalid"}}
	h := newStage1Handler(t, stage1Deps{billing: fake})

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/closings", "admin@example.com",
		`{"period_start":"2027-13-01","period_end":"2027-01-31"}`)

	// Assert
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("400 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	body := decodeError(t, rec)
	if body.Error.Code != "validation_failed" {
		t.Fatalf("code は validation_failed のはず: got %q", body.Error.Code)
	}
	if len(body.Error.Details) != 1 || body.Error.Details[0].Field != "period_start" || body.Error.Details[0].Reason != "invalid" {
		t.Fatalf("details が違う: %+v", body.Error.Details)
	}
}

func TestRunClosingBadJSONIs400(t *testing.T) {
	// Arrange
	fake := &fakeBillingService{}
	h := newStage1Handler(t, stage1Deps{billing: fake})

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/closings", "admin@example.com", `{"period_start":"2027-01-01","extra":1}`)

	// Assert
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("400 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if body := decodeError(t, rec); body.Error.Code != "validation_failed" {
		t.Fatalf("code は validation_failed のはず: got %q", body.Error.Code)
	}
	if fake.called {
		t.Fatal("JSON が不正なら業務層を呼ばない")
	}
}

func TestListInvoices(t *testing.T) {
	// Arrange
	items := []billing.Invoice{{ID: "inv1", InvoiceNo: "INV-202701-0001", Total: 1125, Status: billing.InvoiceStatusIssued}}
	fake := &fakeBillingService{invoices: items, invoicesNext: "inv1"}
	h := newStage1Handler(t, stage1Deps{billing: fake})

	// Act
	rec := do(t, h, http.MethodGet,
		"/api/v1/invoices?customer_id=c1&period=2027-01&status=issued&limit=10&cursor=inv0",
		"sales@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	want := billing.InvoiceFilter{CustomerID: "c1", Period: "2027-01", Status: "issued", Limit: 10, Cursor: "inv0"}
	if fake.lastFilter != want {
		t.Fatalf("絞り込みが違う: got %+v want %+v", fake.lastFilter, want)
	}
	if fake.lastActor.Role != platform.RoleSales {
		t.Fatalf("Actor が違う: %+v", fake.lastActor)
	}
	var body struct {
		Items      []billing.Invoice `json:"items"`
		NextCursor *string           `json:"next_cursor"`
	}
	decodeJSONBody(t, rec, &body)
	if len(body.Items) != 1 || body.Items[0].InvoiceNo != "INV-202701-0001" {
		t.Fatalf("items が違う: %+v", body.Items)
	}
	if body.NextCursor == nil || *body.NextCursor != "inv1" {
		t.Fatalf("next_cursor が違う: %v", body.NextCursor)
	}
}

func TestListInvoicesEmpty(t *testing.T) {
	// Arrange
	h := newStage1Handler(t, stage1Deps{})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/invoices", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	assertEmptyList(t, rec)
}

func TestListInvoicesValidationError(t *testing.T) {
	// Arrange
	fake := &fakeBillingService{invoicesErr: &platform.ValidationError{Field: "period", Reason: "invalid"}}
	h := newStage1Handler(t, stage1Deps{billing: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/invoices?period=2027-13", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("400 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	body := decodeError(t, rec)
	if body.Error.Code != "validation_failed" || len(body.Error.Details) != 1 ||
		body.Error.Details[0].Field != "period" || body.Error.Details[0].Reason != "invalid" {
		t.Fatalf("エラーが違う: %+v", body.Error)
	}
}

func TestGetInvoice(t *testing.T) {
	// Arrange
	fake := &fakeBillingService{invoiceRes: billing.Invoice{ID: "inv1", InvoiceNo: "INV-202701-0001", Status: billing.InvoiceStatusIssued}}
	h := newStage1Handler(t, stage1Deps{billing: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/invoices/inv1", "sales@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastID != "inv1" {
		t.Fatalf("ID が違う: got %q", fake.lastID)
	}
	var body billing.Invoice
	decodeJSONBody(t, rec, &body)
	if body.ID != "inv1" || body.InvoiceNo != "INV-202701-0001" {
		t.Fatalf("返した請求が違う: %+v", body)
	}
}

func TestGetInvoiceNotFound(t *testing.T) {
	// Arrange
	fake := &fakeBillingService{invoiceErr: platform.ErrNotFound}
	h := newStage1Handler(t, stage1Deps{billing: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/invoices/unknown", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusNotFound {
		t.Fatalf("404 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if body := decodeError(t, rec); body.Error.Code != "not_found" {
		t.Fatalf("code は not_found のはず: got %q", body.Error.Code)
	}
}

func TestInvoicePDF(t *testing.T) {
	// Arrange
	fake := &fakeBillingService{pdf: []byte("%PDF-1.4 ..."), pdfFilename: "INV-202701-0001.pdf"}
	h := newStage1Handler(t, stage1Deps{billing: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/invoices/inv1/pdf", "sales@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if fake.lastID != "inv1" {
		t.Fatalf("ID が違う: got %q", fake.lastID)
	}
	if got := rec.Header().Get("Content-Type"); got != "application/pdf" {
		t.Fatalf("Content-Type が違う: got %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="INV-202701-0001.pdf"` {
		t.Fatalf("Content-Disposition が違う: got %q", got)
	}
	if got := rec.Body.String(); got != "%PDF-1.4 ..." {
		t.Fatalf("本文が違う: got %q", got)
	}
}

func TestInvoicePDFErrorIsJSON(t *testing.T) {
	// Arrange
	fake := &fakeBillingService{pdfErr: platform.ErrNotFound}
	h := newStage1Handler(t, stage1Deps{billing: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/invoices/unknown/pdf", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusNotFound {
		t.Fatalf("404 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type は JSON のはず: got %q", got)
	}
	if body := decodeError(t, rec); body.Error.Code != "not_found" {
		t.Fatalf("code は not_found のはず: got %q", body.Error.Code)
	}
}

func TestExportInvoicesCSV(t *testing.T) {
	// Arrange
	fake := &fakeBillingService{csv: []byte("invoice_no,customer_code\nINV-202701-0001,C-001\n")}
	h := newStage1Handler(t, stage1Deps{billing: fake})

	// Act
	rec := do(t, h, http.MethodGet,
		"/api/v1/invoices/export.csv?customer_id=c1&period=2027-01&status=issued",
		"sales@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if !fake.csvCalled {
		t.Fatal("CSV の書き出しが呼ばれるはず")
	}
	want := billing.InvoiceFilter{CustomerID: "c1", Period: "2027-01", Status: "issued"}
	if fake.lastCSVFilter.CustomerID != want.CustomerID || fake.lastCSVFilter.Period != want.Period || fake.lastCSVFilter.Status != want.Status {
		t.Fatalf("絞り込みが違う: got %+v want %+v", fake.lastCSVFilter, want)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/csv; charset=utf-8" {
		t.Fatalf("Content-Type が違う: got %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != `attachment; filename="invoices.csv"` {
		t.Fatalf("Content-Disposition が違う: got %q", got)
	}
	if got := rec.Body.String(); got != "invoice_no,customer_code\nINV-202701-0001,C-001\n" {
		t.Fatalf("本文が違う: got %q", got)
	}
}

func TestBillingRoleRestrictions(t *testing.T) {
	cases := []struct {
		name    string
		method  string
		path    string
		body    string
		allowed []user.Role
	}{
		{"GET /closings", http.MethodGet, "/api/v1/closings", "", []user.Role{user.RoleAdmin}},
		{"POST /closings", http.MethodPost, "/api/v1/closings", `{"period_start":"2027-01-01","period_end":"2027-01-31"}`, []user.Role{user.RoleAdmin}},
		{"GET /invoices", http.MethodGet, "/api/v1/invoices", "", []user.Role{user.RoleAdmin, user.RoleSales}},
		{"GET /invoices/{id}", http.MethodGet, "/api/v1/invoices/inv1", "", []user.Role{user.RoleAdmin, user.RoleSales}},
		{"GET /invoices/{id}/pdf", http.MethodGet, "/api/v1/invoices/inv1/pdf", "", []user.Role{user.RoleAdmin, user.RoleSales}},
		{"GET /invoices/export.csv", http.MethodGet, "/api/v1/invoices/export.csv", "", []user.Role{user.RoleAdmin, user.RoleSales}},
	}
	emails := map[user.Role]string{
		user.RoleAdmin:     "admin@example.com",
		user.RoleSales:     "sales@example.com",
		user.RoleWarehouse: "warehouse@example.com",
	}
	for _, tc := range cases {
		for _, role := range []user.Role{user.RoleAdmin, user.RoleSales, user.RoleWarehouse} {
			t.Run(tc.name+"/"+string(role), func(t *testing.T) {
				// Arrange
				fake := &fakeBillingService{}
				h := newStage1Handler(t, stage1Deps{billing: fake})
				allowed := false
				for _, r := range tc.allowed {
					if r == role {
						allowed = true
					}
				}

				// Act
				rec := do(t, h, tc.method, tc.path, emails[role], tc.body)

				// Assert
				if !allowed {
					if rec.Code != http.StatusForbidden {
						t.Fatalf("403 のはず: got %d (%s)", rec.Code, rec.Body.String())
					}
					if body := decodeError(t, rec); body.Error.Code != "forbidden" {
						t.Fatalf("code は forbidden のはず: got %q", body.Error.Code)
					}
					if fake.called {
						t.Fatal("権限のないロールでは業務層を呼ばない")
					}
					return
				}
				if rec.Code == http.StatusForbidden {
					t.Fatalf("許可されるロールのはず: got 403 (%s)", rec.Body.String())
				}
				if !fake.called {
					t.Fatal("許可されるロールでは業務層が呼ばれるはず")
				}
			})
		}
	}
}

func TestBillingInvalidLimit(t *testing.T) {
	cases := []struct {
		name string
		path string
	}{
		{"GET /closings", "/api/v1/closings?limit=0"},
		{"GET /invoices", "/api/v1/invoices?limit=101"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			fake := &fakeBillingService{}
			h := newStage1Handler(t, stage1Deps{billing: fake})

			// Act
			rec := do(t, h, http.MethodGet, tc.path, "admin@example.com", "")

			// Assert
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("400 のはず: got %d (%s)", rec.Code, rec.Body.String())
			}
			body := decodeError(t, rec)
			if body.Error.Code != "validation_failed" || len(body.Error.Details) != 1 ||
				body.Error.Details[0].Field != "limit" || body.Error.Details[0].Reason != "invalid" {
				t.Fatalf("エラーが違う: %+v", body.Error)
			}
			if fake.called {
				t.Fatal("limit が不正なら業務層を呼ばない")
			}
		})
	}
}

func TestExportInvoicesCSVError(t *testing.T) {
	// Arrange
	fake := &fakeBillingService{csvErr: &platform.ValidationError{Field: "status", Reason: "invalid"}}
	h := newStage1Handler(t, stage1Deps{billing: fake})

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/invoices/export.csv?status=bad", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("400 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("エラーの Content-Type は JSON のはず: got %q", got)
	}
	body := decodeError(t, rec)
	if body.Error.Code != "validation_failed" || len(body.Error.Details) != 1 || body.Error.Details[0].Field != "status" {
		t.Fatalf("エラーが違う: %+v", body.Error)
	}
}

// 念のため、締めの JSON の形が docs/api.md の例と合うことを確かめる。
func TestClosingJSONShape(t *testing.T) {
	// Arrange
	fake := &fakeBillingService{closingRes: billing.Closing{
		ID: "cl1", PeriodStart: "2027-01-01", PeriodEnd: "2027-01-31", Status: billing.ClosingStatusClosed,
		Invoices: []billing.InvoiceSummary{{ID: "inv1", InvoiceNo: "INV-202701-0001", Total: 1125}},
	}}
	h := newStage1Handler(t, stage1Deps{billing: fake})

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/closings", "admin@example.com",
		`{"period_start":"2027-01-01","period_end":"2027-01-31"}`)

	// Assert
	var body map[string]json.RawMessage
	decodeJSONBody(t, rec, &body)
	for _, key := range []string{"id", "period_start", "period_end", "status", "invoices"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("応答に %q がない: %s", key, rec.Body.String())
		}
	}
}
