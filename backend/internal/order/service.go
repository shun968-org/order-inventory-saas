package order

import (
	"bufio"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"example.com/order-inventory-saas/internal/platform"
)

// Service は受注のルール(権限、入力の検証、単価の決定、金額の計算、状態遷移)を持つ。
// 保存と在庫の引当は Store に任せる。
type Service struct {
	store Store
}

// NewService は Store を使う Service を作る。
func NewService(store Store) *Service {
	return &Service{store: store}
}

// canUseOrders は、受注の閲覧・作成・確認・取消ができるロールかを返す。
// docs/domain-model.md のロールと権限の表では admin と sales だけが操作できる。
func canUseOrders(actor platform.Actor) bool {
	return actor.HasRole(platform.RoleAdmin, platform.RoleSales)
}

// List はテナントの受注を新しい順に返す。admin と sales だけが呼べる。
func (s *Service) List(ctx context.Context, actor platform.Actor, f ListFilter) ([]SalesOrder, string, error) {
	if !canUseOrders(actor) {
		return nil, "", platform.ErrForbidden
	}
	if f.Status != "" && !f.Status.Valid() {
		return nil, "", &ValidationError{Field: "status", Reason: "invalid"}
	}
	if f.OrderedOnFrom != "" {
		if _, ok := parseDate(f.OrderedOnFrom); !ok {
			return nil, "", &ValidationError{Field: "ordered_on_from", Reason: "invalid"}
		}
	}
	if f.OrderedOnTo != "" {
		if _, ok := parseDate(f.OrderedOnTo); !ok {
			return nil, "", &ValidationError{Field: "ordered_on_to", Reason: "invalid"}
		}
	}
	if f.Limit <= 0 {
		f.Limit = defaultLimit
	}
	if f.Limit > maxLimit {
		f.Limit = maxLimit
	}
	return s.store.List(ctx, actor.TenantID, f)
}

// Get は受注の詳細を返す。admin と sales だけが呼べる。
func (s *Service) Get(ctx context.Context, actor platform.Actor, id string) (SalesOrder, error) {
	if !canUseOrders(actor) {
		return SalesOrder{}, platform.ErrForbidden
	}
	return s.store.Get(ctx, actor.TenantID, id)
}

// Create は受注を下書きとして作る。admin と sales だけが呼べる。
func (s *Service) Create(ctx context.Context, actor platform.Actor, in CreateInput) (SalesOrder, error) {
	if !canUseOrders(actor) {
		return SalesOrder{}, platform.ErrForbidden
	}
	o, err := s.build(ctx, actor, in)
	if err != nil {
		return SalesOrder{}, err
	}
	now := time.Now().UTC()
	o.ID = uuid.NewString()
	o.Status = StatusDraft
	o.CreatedAt = now
	o.UpdatedAt = now
	if err := s.store.Create(ctx, actor.TenantID, o, actor.UserID); err != nil {
		return SalesOrder{}, err
	}
	return s.store.Get(ctx, actor.TenantID, o.ID)
}

// Update は下書きの受注のヘッダと明細を入れ替える。admin と sales だけが呼べる。
func (s *Service) Update(ctx context.Context, actor platform.Actor, id string, in UpdateInput) (SalesOrder, error) {
	if !canUseOrders(actor) {
		return SalesOrder{}, platform.ErrForbidden
	}
	current, err := s.store.Get(ctx, actor.TenantID, id)
	if err != nil {
		return SalesOrder{}, err
	}
	if current.Status != StatusDraft {
		return SalesOrder{}, ErrInvalidTransition
	}
	next, err := s.build(ctx, actor, CreateInput(in))
	if err != nil {
		return SalesOrder{}, err
	}
	next.ID = id
	next.OrderNo = current.OrderNo
	next.Status = StatusDraft
	next.CreatedAt = current.CreatedAt
	next.UpdatedAt = time.Now().UTC()
	if err := s.store.Update(ctx, actor.TenantID, next, actor.UserID, current); err != nil {
		return SalesOrder{}, err
	}
	return s.store.Get(ctx, actor.TenantID, id)
}

// Confirm は受注を確認し、在庫の引当を行う。admin と sales だけが呼べる。
func (s *Service) Confirm(ctx context.Context, actor platform.Actor, id string) (SalesOrder, error) {
	if !canUseOrders(actor) {
		return SalesOrder{}, platform.ErrForbidden
	}
	if err := s.store.Confirm(ctx, actor.TenantID, id, actor.UserID); err != nil {
		return SalesOrder{}, err
	}
	return s.store.Get(ctx, actor.TenantID, id)
}

// Cancel は出荷前の受注を取り消す。admin と sales だけが呼べる。
func (s *Service) Cancel(ctx context.Context, actor platform.Actor, id string) (SalesOrder, error) {
	if !canUseOrders(actor) {
		return SalesOrder{}, platform.ErrForbidden
	}
	if err := s.store.Cancel(ctx, actor.TenantID, id, actor.UserID); err != nil {
		return SalesOrder{}, err
	}
	return s.store.Get(ctx, actor.TenantID, id)
}

// build は入力を検証し、R1 の単価と R2 の金額を決めて受注明細と合計を組み立てる。
// ID や状態など保存先が決める項目は呼び出し側で入れる。
func (s *Service) build(ctx context.Context, actor platform.Actor, in CreateInput) (SalesOrder, error) {
	customerID := strings.TrimSpace(in.CustomerID)
	if customerID == "" {
		return SalesOrder{}, &ValidationError{Field: "customer_id", Reason: "required"}
	}
	if in.OrderedOn == "" {
		return SalesOrder{}, &ValidationError{Field: "ordered_on", Reason: "required"}
	}
	orderedOn, ok := parseDate(in.OrderedOn)
	if !ok {
		return SalesOrder{}, &ValidationError{Field: "ordered_on", Reason: "invalid"}
	}
	if in.RequestedShipOn != nil {
		shipOn, ok := parseDate(*in.RequestedShipOn)
		if !ok {
			return SalesOrder{}, &ValidationError{Field: "requested_ship_on", Reason: "invalid"}
		}
		if shipOn.Before(orderedOn) {
			return SalesOrder{}, &ValidationError{Field: "requested_ship_on", Reason: "out_of_range"}
		}
	}
	if len(in.Lines) == 0 {
		return SalesOrder{}, &ValidationError{Field: "lines", Reason: "required"}
	}
	if len(in.Lines) > maxLines {
		return SalesOrder{}, &ValidationError{Field: "lines", Reason: "out_of_range"}
	}

	seen := make(map[string]bool, len(in.Lines))
	for i, ln := range in.Lines {
		// 単価を指定できるのは管理者だけ(api.md)。指定があれば他の検証より先に権限を確かめる。
		if ln.UnitPrice != nil && actor.Role != platform.RoleAdmin {
			return SalesOrder{}, platform.ErrForbidden
		}
		productID := strings.TrimSpace(ln.ProductID)
		if productID == "" {
			return SalesOrder{}, &ValidationError{Field: lineField(i, "product_id"), Reason: "required"}
		}
		if seen[productID] {
			return SalesOrder{}, &ValidationError{Field: lineField(i, "product_id"), Reason: "duplicate"}
		}
		seen[productID] = true
		if ln.Quantity <= 0 {
			return SalesOrder{}, &ValidationError{Field: lineField(i, "quantity"), Reason: "out_of_range"}
		}
		if ln.UnitPrice != nil && *ln.UnitPrice < 0 {
			return SalesOrder{}, &ValidationError{Field: lineField(i, "unit_price"), Reason: "out_of_range"}
		}
	}

	lines := make([]Line, 0, len(in.Lines))
	var customerCode, customerName string

	for i, ln := range in.Lines {
		productID := strings.TrimSpace(ln.ProductID)
		info, err := s.store.LookupProduct(ctx, actor.TenantID, customerID, productID)
		if err != nil {
			return SalesOrder{}, err
		}
		if info.CustomerStatus != statusActive {
			return SalesOrder{}, &ValidationError{Field: "customer_id", Reason: "invalid"}
		}
		if info.ProductStatus != statusActive {
			return SalesOrder{}, &ValidationError{Field: lineField(i, "product_id"), Reason: "invalid"}
		}
		if i == 0 {
			customerCode, customerName = info.CustomerCode, info.CustomerName
		}

		// R1 単価の決定: 明細で指定された単価 > 取引先別単価 > 標準単価。
		unitPrice := info.ListPrice
		if info.CustomerPrice != nil {
			unitPrice = *info.CustomerPrice
		}
		if ln.UnitPrice != nil {
			unitPrice = *ln.UnitPrice
		}
		amount := unitPrice * ln.Quantity

		lines = append(lines, Line{
			ID:                  uuid.NewString(),
			LineNo:              i + 1,
			ProductID:           productID,
			ProductCode:         info.Code,
			ProductName:         info.Name,
			Unit:                info.Unit,
			Quantity:            ln.Quantity,
			UnitPrice:           unitPrice,
			TaxRate:             info.TaxRate,
			Amount:              amount,
			AllocatedQuantity:   0,
			ShippedQuantity:     0,
			BackorderedQuantity: ln.Quantity,
		})
	}

	// R2 金額の計算: 税率ごとに合計してから税を計算し、1 円未満は切り捨てる。
	subtotal, tax := sumOrderTotals(lines)

	return SalesOrder{
		CustomerID:      customerID,
		CustomerCode:    customerCode,
		CustomerName:    customerName,
		OrderedOn:       in.OrderedOn,
		RequestedShipOn: in.RequestedShipOn,
		Subtotal:        subtotal,
		Tax:             tax,
		Total:           subtotal + tax,
		Lines:           lines,
	}, nil
}

// sumOrderTotals は明細から小計と税を計算する(R2)。
// 税は税率ごとに課税対象額を合計してから計算し、1 円未満は切り捨てる。
func sumOrderTotals(lines []Line) (subtotal, tax int64) {
	taxByRate := make(map[int]int64, 2)
	for _, l := range lines {
		subtotal += l.Amount
		taxByRate[l.TaxRate] += l.Amount
	}
	for rate, base := range taxByRate {
		tax += base * int64(rate) / 100
	}
	return subtotal, tax
}

// importHeader は発注 CSV の 1 行目のヘッダー。
var importHeader = []string{"customer_code", "ordered_on", "requested_ship_on", "product_code", "quantity"}

// Import は発注 CSV を取り込み、受注を下書きとして作る(api.md)。admin と sales だけが呼べる。
// 全行を検証し、1 行でも誤りがあれば何も登録せず ImportError にまとめて返す(Go のエラーにはしない)。
func (s *Service) Import(ctx context.Context, actor platform.Actor, r io.Reader) (ImportResult, error) {
	if !canUseOrders(actor) {
		return ImportResult{}, platform.ErrForbidden
	}

	// UTF-8 の BOM があれば除く。
	br := bufio.NewReader(r)
	if bom, err := br.Peek(3); err == nil && string(bom) == "\ufeff" {
		_, _ = br.Discard(3)
	}
	cr := csv.NewReader(br)
	// 列数が足りない行は不足項目を required として扱うため、列数の一致は csv.Reader に確かめさせない。
	cr.FieldsPerRecord = -1

	header, err := cr.Read()
	if err != nil {
		return ImportResult{}, &ValidationError{Field: "file", Reason: "invalid"}
	}
	if len(header) != len(importHeader) {
		return ImportResult{}, &ValidationError{Field: "file", Reason: "invalid"}
	}
	for i, h := range importHeader {
		if strings.TrimSpace(header[i]) != h {
			return ImportResult{}, &ValidationError{Field: "file", Reason: "invalid"}
		}
	}

	type importLine struct {
		product  ProductInfo
		quantity int64
	}
	type importGroup struct {
		customerID      string
		customerCode    string
		customerName    string
		orderedOn       string
		requestedShipOn *string
		lines           []importLine
		seenProducts    map[string]bool
	}

	var groups []*importGroup
	groupIndex := map[string]int{}
	var importErrs []ImportError
	// コードの引き直しを減らすため、取り込みの中で結果を覚えておく。
	customers := map[string]CustomerInfo{}
	customerErrReason := map[string]string{}
	products := map[string]ProductInfo{}
	productErrReason := map[string]string{}

	for rowNum := 2; ; rowNum++ {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return ImportResult{}, &ValidationError{Field: "file", Reason: "invalid"}
		}
		field := func(i int) string {
			if i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		customerCode := field(0)
		orderedOnRaw := field(1)
		shipRaw := field(2)
		productCode := field(3)
		quantityRaw := field(4)

		// customer_code
		var customer CustomerInfo
		customerOK := false
		if customerCode == "" {
			importErrs = append(importErrs, ImportError{Row: rowNum, Field: "customer_code", Reason: "required"})
		} else if info, ok := customers[customerCode]; ok {
			customer, customerOK = info, true
		} else if reason, ok := customerErrReason[customerCode]; ok {
			importErrs = append(importErrs, ImportError{Row: rowNum, Field: "customer_code", Reason: reason})
		} else {
			info, err := s.store.LookupCustomerByCode(ctx, actor.TenantID, customerCode)
			if err != nil {
				var ve *ValidationError
				if !errors.As(err, &ve) {
					return ImportResult{}, err
				}
				customerErrReason[customerCode] = ve.Reason
				importErrs = append(importErrs, ImportError{Row: rowNum, Field: "customer_code", Reason: ve.Reason})
			} else if info.Status != statusActive {
				customerErrReason[customerCode] = "invalid"
				importErrs = append(importErrs, ImportError{Row: rowNum, Field: "customer_code", Reason: "invalid"})
			} else {
				customers[customerCode] = info
				customer, customerOK = info, true
			}
		}

		// ordered_on
		var orderedOn time.Time
		orderedOnValid := false
		if orderedOnRaw == "" {
			importErrs = append(importErrs, ImportError{Row: rowNum, Field: "ordered_on", Reason: "required"})
		} else if t, ok := parseDate(orderedOnRaw); !ok {
			importErrs = append(importErrs, ImportError{Row: rowNum, Field: "ordered_on", Reason: "invalid"})
		} else {
			orderedOn, orderedOnValid = t, true
		}

		// requested_ship_on(空でよい)
		var shipOn *string
		if shipRaw != "" {
			shipDate, ok := parseDate(shipRaw)
			switch {
			case !ok:
				importErrs = append(importErrs, ImportError{Row: rowNum, Field: "requested_ship_on", Reason: "invalid"})
			case orderedOnValid && shipDate.Before(orderedOn):
				importErrs = append(importErrs, ImportError{Row: rowNum, Field: "requested_ship_on", Reason: "out_of_range"})
			default:
				v := shipRaw
				shipOn = &v
			}
		}

		// product_code(取引先が無効・不存在なら存在を確かめられないので、空かだけを見る)
		var product ProductInfo
		if productCode == "" {
			importErrs = append(importErrs, ImportError{Row: rowNum, Field: "product_code", Reason: "required"})
		} else if customerOK {
			key := customer.ID + "/" + productCode
			if info, ok := products[key]; ok {
				product = info
			} else if reason, ok := productErrReason[key]; ok {
				importErrs = append(importErrs, ImportError{Row: rowNum, Field: "product_code", Reason: reason})
			} else {
				info, err := s.store.LookupProductByCode(ctx, actor.TenantID, customer.ID, productCode)
				if err != nil {
					var ve *ValidationError
					if !errors.As(err, &ve) {
						return ImportResult{}, err
					}
					productErrReason[key] = ve.Reason
					importErrs = append(importErrs, ImportError{Row: rowNum, Field: "product_code", Reason: ve.Reason})
				} else if info.ProductStatus != statusActive {
					productErrReason[key] = "invalid"
					importErrs = append(importErrs, ImportError{Row: rowNum, Field: "product_code", Reason: "invalid"})
				} else {
					products[key] = info
					product = info
				}
			}
		}

		// quantity
		var quantity int64
		if quantityRaw == "" {
			importErrs = append(importErrs, ImportError{Row: rowNum, Field: "quantity", Reason: "required"})
		} else if q, err := strconv.ParseInt(quantityRaw, 10, 64); err != nil || q <= 0 {
			importErrs = append(importErrs, ImportError{Row: rowNum, Field: "quantity", Reason: "invalid"})
		} else {
			quantity = q
		}

		// 同じ (customer_code, ordered_on, requested_ship_on) の行を 1 つの受注にまとめる。
		key := customerCode + "\x00" + orderedOnRaw + "\x00" + shipRaw
		idx, ok := groupIndex[key]
		if !ok {
			idx = len(groups)
			groupIndex[key] = idx
			groups = append(groups, &importGroup{
				customerID:      customer.ID,
				customerCode:    customer.Code,
				customerName:    customer.Name,
				orderedOn:       orderedOnRaw,
				requestedShipOn: shipOn,
				seenProducts:    map[string]bool{},
			})
		}
		g := groups[idx]
		if productCode != "" {
			if g.seenProducts[productCode] {
				importErrs = append(importErrs, ImportError{Row: rowNum, Field: "product_code", Reason: "duplicate"})
			} else {
				g.seenProducts[productCode] = true
			}
		}
		g.lines = append(g.lines, importLine{product: product, quantity: quantity})
	}

	if len(importErrs) > 0 {
		return ImportResult{Imported: 0, Errors: importErrs}, nil
	}

	now := time.Now().UTC()
	orders := make([]SalesOrder, 0, len(groups))
	for _, g := range groups {
		o := SalesOrder{
			ID:              uuid.NewString(),
			CustomerID:      g.customerID,
			CustomerCode:    g.customerCode,
			CustomerName:    g.customerName,
			OrderedOn:       g.orderedOn,
			RequestedShipOn: g.requestedShipOn,
			Status:          StatusDraft,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
		for i, il := range g.lines {
			// R1 単価の決定: 取引先別単価 > 標準単価(CSV では単価を指定できない)。
			unitPrice := il.product.ListPrice
			if il.product.CustomerPrice != nil {
				unitPrice = *il.product.CustomerPrice
			}
			o.Lines = append(o.Lines, Line{
				ID:                  uuid.NewString(),
				LineNo:              i + 1,
				ProductID:           il.product.ProductID,
				ProductCode:         il.product.Code,
				ProductName:         il.product.Name,
				Unit:                il.product.Unit,
				Quantity:            il.quantity,
				UnitPrice:           unitPrice,
				TaxRate:             il.product.TaxRate,
				Amount:              unitPrice * il.quantity,
				AllocatedQuantity:   0,
				ShippedQuantity:     0,
				BackorderedQuantity: il.quantity,
			})
		}
		o.Subtotal, o.Tax = sumOrderTotals(o.Lines)
		o.Total = o.Subtotal + o.Tax
		orders = append(orders, o)
	}
	if err := s.store.CreateMany(ctx, actor.TenantID, orders, actor.UserID); err != nil {
		return ImportResult{}, err
	}
	return ImportResult{Imported: len(orders), Errors: []ImportError{}}, nil
}

// lineField は明細の項目名を返す(例: lines[0].quantity)。
func lineField(index int, name string) string {
	return fmt.Sprintf("lines[%d].%s", index, name)
}

// parseDate は YYYY-MM-DD の実在する日付かを返す。
func parseDate(s string) (time.Time, bool) {
	if len(s) != 10 {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return time.Time{}, false
	}
	if t.Format("2006-01-02") != s {
		return time.Time{}, false
	}
	return t, true
}
