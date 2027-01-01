package billing

import (
	"bytes"
	"encoding/csv"
	"sort"
	"strconv"
)

// csvHeader は会計連携用 CSV の 1 行目。
var csvHeader = []string{
	"invoice_no", "customer_code", "customer_name",
	"period_start", "period_end", "tax_rate",
	"taxable_amount", "tax_amount", "total",
}

// buildInvoiceCSV は請求を会計連携用の CSV にする。
// 請求ごと・税率ごとに 1 行にし、invoice_no の昇順、税率の昇順に並べる。
// 文字コードは UTF-8、改行は LF。
func buildInvoiceCSV(invoices []Invoice) ([]byte, error) {
	sorted := append([]Invoice(nil), invoices...)
	sort.SliceStable(sorted, func(i, j int) bool {
		if sorted[i].InvoiceNo != sorted[j].InvoiceNo {
			return sorted[i].InvoiceNo < sorted[j].InvoiceNo
		}
		return sorted[i].ID < sorted[j].ID
	})

	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write(csvHeader); err != nil {
		return nil, err
	}
	for _, inv := range sorted {
		taxableByRate := map[int]int64{}
		for _, l := range inv.Lines {
			taxableByRate[l.TaxRate] += l.Amount
		}
		rates := make([]int, 0, len(taxableByRate))
		for r := range taxableByRate {
			rates = append(rates, r)
		}
		sort.Ints(rates)
		for _, rate := range rates {
			taxable := taxableByRate[rate]
			tax := taxForRate(taxable, rate)
			row := []string{
				inv.InvoiceNo,
				inv.CustomerCode,
				inv.CustomerName,
				inv.PeriodStart,
				inv.PeriodEnd,
				strconv.Itoa(rate),
				strconv.FormatInt(taxable, 10),
				strconv.FormatInt(tax, 10),
				strconv.FormatInt(taxable+tax, 10),
			}
			if err := w.Write(row); err != nil {
				return nil, err
			}
		}
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
