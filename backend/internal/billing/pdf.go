package billing

import (
	"bytes"
	_ "embed"
	"fmt"
	"strconv"
	"strings"

	"github.com/go-pdf/fpdf"
)

// ipaexgTTF は請求書 PDF に埋め込む日本語フォント(IPAexGothic)。
// ライセンスは fonts/IPA_Font_License_Agreement_v1.0.txt に同梱している。
//
//go:embed fonts/ipaexg.ttf
var ipaexgTTF []byte

// PDF のレイアウト(単位は mm)。
const (
	pdfMarginX  = 15.0
	pdfMarginY  = 15.0
	pdfPageW    = 210.0
	pdfPageH    = 297.0
	pdfTableW   = 180.0
	pdfRowH     = 7.0
	pdfHeaderH  = 8.0
	pdfFontName = "ipaexg"
)

// pdfColumns は明細の表の列。幅の合計は pdfTableW になる。
var pdfColumns = []struct {
	title string
	width float64
}{
	{"受注番号", 38},
	{"商品コード", 24},
	{"商品名", 48},
	{"数量", 15},
	{"単価", 20},
	{"税率", 13},
	{"金額", 22},
}

// buildInvoicePDF は請求書の PDF を作る。
func buildInvoicePDF(inv Invoice, billingAddress string) ([]byte, error) {
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(pdfMarginX, pdfMarginY, pdfMarginX)
	pdf.SetAutoPageBreak(false, pdfMarginY)
	pdf.AddUTF8FontFromBytes(pdfFontName, "", ipaexgTTF)
	pdf.AddPage()

	// タイトルと請求番号。
	pdf.SetFont(pdfFontName, "", 20)
	pdf.SetXY(pdfMarginX, 18)
	pdf.CellFormat(80, 12, "請求書", "", 0, "L", false, 0, "")

	pdf.SetFont(pdfFontName, "", 10)
	pdf.SetXY(110, 20)
	pdf.CellFormat(85, 6, "請求番号: "+inv.InvoiceNo, "", 0, "R", false, 0, "")

	// 請求先と請求期間。
	pdf.SetFont(pdfFontName, "", 10)
	pdf.SetXY(pdfMarginX, 38)
	pdf.CellFormat(30, 6, "請求先", "", 0, "L", false, 0, "")
	pdf.CellFormat(0, 6, inv.CustomerName+" ("+inv.CustomerCode+")", "", 1, "L", false, 0, "")

	if strings.TrimSpace(billingAddress) != "" {
		pdf.SetX(pdfMarginX)
		pdf.CellFormat(30, 6, "請求先住所", "", 0, "L", false, 0, "")
		pdf.MultiCell(pdfTableW-30, 5, billingAddress, "", "L", false)
	}

	pdf.SetX(pdfMarginX)
	pdf.CellFormat(30, 6, "請求期間", "", 0, "L", false, 0, "")
	pdf.CellFormat(0, 6, inv.PeriodStart+" 〜 "+inv.PeriodEnd, "", 1, "L", false, 0, "")

	// 明細の表。
	y := pdf.GetY() + 6
	drawTableHeader(pdf, y)
	y += pdfHeaderH
	for _, l := range inv.Lines {
		if y+pdfRowH > pdfPageH-pdfMarginY {
			pdf.AddPage()
			y = pdfMarginY
			drawTableHeader(pdf, y)
			y += pdfHeaderH
		}
		cells := []string{
			l.OrderNo,
			l.ProductCode,
			l.ProductName,
			strconv.FormatInt(l.Quantity, 10),
			formatYen(l.UnitPrice),
			strconv.Itoa(l.TaxRate) + "%",
			formatYen(l.Amount),
		}
		aligns := []string{"L", "L", "L", "R", "R", "R", "R"}
		x := pdfMarginX
		pdf.SetFont(pdfFontName, "", 8)
		for i, col := range pdfColumns {
			txt := fitText(pdf, cells[i], col.width-2)
			pdf.Rect(x, y, col.width, pdfRowH, "D")
			pdf.SetXY(x+1, y)
			pdf.CellFormat(col.width-2, pdfRowH, txt, "", 0, aligns[i], false, 0, "")
			x += col.width
		}
		y += pdfRowH
	}

	// 合計。
	y += 4
	if y+24 > pdfPageH-pdfMarginY {
		pdf.AddPage()
		y = pdfMarginY
	}
	pdf.SetFont(pdfFontName, "", 10)
	totals := []struct {
		label string
		value int64
	}{
		{"税抜合計", inv.Subtotal},
		{"消費税", inv.Tax},
		{"税込合計", inv.Total},
	}
	for i, t := range totals {
		rowY := y + float64(i)*7
		if i == len(totals)-1 {
			pdf.SetFont(pdfFontName, "", 11)
		}
		pdf.SetXY(120, rowY)
		pdf.CellFormat(35, 7, t.label, "1", 0, "L", false, 0, "")
		pdf.CellFormat(40, 7, formatYen(t.value)+" 円", "1", 0, "R", false, 0, "")
	}

	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, fmt.Errorf("請求書 PDF を書き出せない: %w", err)
	}
	return buf.Bytes(), nil
}

// drawTableHeader は明細の表のヘッダーを描く。
func drawTableHeader(pdf *fpdf.Fpdf, y float64) {
	pdf.SetFont(pdfFontName, "", 8)
	pdf.SetFillColor(235, 235, 235)
	x := pdfMarginX
	for _, col := range pdfColumns {
		pdf.Rect(x, y, col.width, pdfHeaderH, "FD")
		pdf.SetXY(x, y)
		pdf.CellFormat(col.width, pdfHeaderH, col.title, "", 0, "C", false, 0, "")
		x += col.width
	}
	pdf.SetFillColor(255, 255, 255)
}

// fitText は文字列が幅に収まらないとき、末尾を "..." に置き換えて切り詰める。
func fitText(pdf *fpdf.Fpdf, s string, width float64) string {
	if pdf.GetStringWidth(s) <= width {
		return s
	}
	const ellipsis = "..."
	maxW := width - pdf.GetStringWidth(ellipsis)
	runes := []rune(s)
	for len(runes) > 0 && pdf.GetStringWidth(string(runes)) > maxW {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + ellipsis
}

// formatYen は金額を 3 桁ごとにカンマで区切った文字列にする。
func formatYen(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}
