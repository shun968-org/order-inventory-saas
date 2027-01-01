package httpapi

import (
	"fmt"
	"net/http"

	"example.com/order-inventory-saas/internal/billing"
)

// handleListClosings は締めの一覧を返す。admin だけ。
func (a *api) handleListClosings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()

	limit, ok := parseLimit(q.Get("limit"))
	if !ok {
		writeInvalidField(w, "limit")
		return
	}

	items, nextCursor, err := a.billing.ListClosings(ctx, platformActor(ctx), billing.ListParams{
		Limit:  limit,
		Cursor: q.Get("cursor"),
	})
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	if items == nil {
		items = []billing.Closing{}
	}
	writeJSON(w, http.StatusOK, newListResponse(items, nextCursor))
}

// runClosingRequest は POST /api/v1/closings のリクエスト。
type runClosingRequest struct {
	PeriodStart string `json:"period_start"`
	PeriodEnd   string `json:"period_end"`
}

// handleRunClosing は期間を指定して締めを実行する。admin だけ。同期処理。
func (a *api) handleRunClosing(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var req runClosingRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeBadJSON(w)
		return
	}

	c, err := a.billing.RunClosing(ctx, platformActor(ctx), billing.RunClosingInput{
		PeriodStart: req.PeriodStart,
		PeriodEnd:   req.PeriodEnd,
	})
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

// invoiceFilterFromQuery は、請求の一覧と CSV で共通の絞り込みをクエリから作る。
// limit は呼び出し側で検証してから入れる。
func invoiceFilterFromQuery(r *http.Request, limit int) billing.InvoiceFilter {
	q := r.URL.Query()
	return billing.InvoiceFilter{
		CustomerID: q.Get("customer_id"),
		Period:     q.Get("period"),
		Status:     q.Get("status"),
		Limit:      limit,
		Cursor:     q.Get("cursor"),
	}
}

// handleListInvoices は請求の一覧を返す。admin と sales だけ。
func (a *api) handleListInvoices(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()

	limit, ok := parseLimit(q.Get("limit"))
	if !ok {
		writeInvalidField(w, "limit")
		return
	}

	items, nextCursor, err := a.billing.ListInvoices(ctx, platformActor(ctx), invoiceFilterFromQuery(r, limit))
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	if items == nil {
		items = []billing.Invoice{}
	}
	writeJSON(w, http.StatusOK, newListResponse(items, nextCursor))
}

// handleGetInvoice は請求の詳細を返す。admin と sales だけ。
func (a *api) handleGetInvoice(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	inv, err := a.billing.GetInvoice(ctx, platformActor(ctx), r.PathValue("id"))
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

// handleInvoicePDF は請求書 PDF を返す。admin と sales だけ。
func (a *api) handleInvoicePDF(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pdf, filename, err := a.billing.InvoicePDF(ctx, platformActor(ctx), r.PathValue("id"))
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(pdf)
}

// handleExportInvoicesCSV は会計連携用の CSV を返す。admin と sales だけ。
// 絞り込みは /invoices と同じクエリ(customer_id、period、status)を使える。ページングはしない。
func (a *api) handleExportInvoicesCSV(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	data, err := a.billing.ExportInvoicesCSV(ctx, platformActor(ctx), invoiceFilterFromQuery(r, 0))
	if err != nil {
		writeServiceError(ctx, w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="invoices.csv"`)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
