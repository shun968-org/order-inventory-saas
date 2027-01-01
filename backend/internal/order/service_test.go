package order

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"example.com/order-inventory-saas/internal/platform"
)

const testTenantID = "11111111-1111-1111-1111-111111111111"

// fakeStore は Service の単体テスト用の保存先。
// 呼び出しの引数を記録し、Orders をメモリに持つ。
type fakeStore struct {
	orders     map[string]SalesOrder
	customers  map[string]fakeCustomer
	products   map[string]ProductInfo
	prices     map[string]int64 // customerID + "/" + productID → 取引先別単価
	seq        int
	callCounts map[string]int

	lastListFilter  ListFilter
	listResult      []SalesOrder
	listCursor      string
	lastCreate      SalesOrder
	lastCreateActor string
	lastCreateMany  []SalesOrder
	createManyActor string
	lastUpdate      SalesOrder
	lastUpdatePrev  SalesOrder
	lastUpdateActor string
	lastActionID    string
	lastActionActor string

	createErr     error
	createManyErr error
	updateErr     error
	confirmErr    error
	cancelErr     error
	getErr        error
	listErr       error
}

type fakeCustomer struct {
	code   string
	name   string
	status string
}

func newFakeStore() *fakeStore {
	return &fakeStore{
		orders:     map[string]SalesOrder{},
		customers:  map[string]fakeCustomer{},
		products:   map[string]ProductInfo{},
		prices:     map[string]int64{},
		callCounts: map[string]int{},
	}
}

func (f *fakeStore) seedCustomer(id, code, name, status string) {
	f.customers[id] = fakeCustomer{code: code, name: name, status: status}
}

func (f *fakeStore) seedProduct(id, code, name, unit string, listPrice int64, taxRate int, status string) {
	f.products[id] = ProductInfo{
		ProductID: id, Code: code, Name: name, Unit: unit,
		ListPrice: listPrice, TaxRate: taxRate, ProductStatus: status,
	}
}

func (f *fakeStore) seedCustomerPrice(customerID, productID string, price int64) {
	f.prices[customerID+"/"+productID] = price
}

func (f *fakeStore) seedOrder(o SalesOrder) {
	if o.Status == "" {
		o.Status = StatusDraft
	}
	if o.CreatedAt.IsZero() {
		o.CreatedAt = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
		o.UpdatedAt = o.CreatedAt
	}
	f.orders[o.ID] = o
}

func (f *fakeStore) List(_ context.Context, _ string, fl ListFilter) ([]SalesOrder, string, error) {
	f.callCounts["List"]++
	f.lastListFilter = fl
	if f.listErr != nil {
		return nil, "", f.listErr
	}
	return f.listResult, f.listCursor, nil
}

func (f *fakeStore) Get(_ context.Context, tenantID, id string) (SalesOrder, error) {
	f.callCounts["Get"]++
	if f.getErr != nil {
		return SalesOrder{}, f.getErr
	}
	o, ok := f.orders[id]
	if !ok {
		return SalesOrder{}, ErrNotFound
	}
	return o, nil
}

func (f *fakeStore) LookupProduct(_ context.Context, _, customerID, productID string) (ProductInfo, error) {
	f.callCounts["LookupProduct"]++
	c, ok := f.customers[customerID]
	if !ok {
		return ProductInfo{}, &ValidationError{Field: "customer_id", Reason: "not_found"}
	}
	p, ok := f.products[productID]
	if !ok {
		return ProductInfo{}, &ValidationError{Field: "product_id", Reason: "not_found"}
	}
	p.CustomerCode = c.code
	p.CustomerName = c.name
	p.CustomerStatus = c.status
	if price, ok := f.prices[customerID+"/"+productID]; ok {
		v := price
		p.CustomerPrice = &v
	}
	return p, nil
}

func (f *fakeStore) LookupCustomerByCode(_ context.Context, _, code string) (CustomerInfo, error) {
	f.callCounts["LookupCustomerByCode"]++
	for id, c := range f.customers {
		if c.code == code {
			return CustomerInfo{ID: id, Code: c.code, Name: c.name, Status: c.status}, nil
		}
	}
	return CustomerInfo{}, &ValidationError{Field: "customer_code", Reason: "not_found"}
}

func (f *fakeStore) LookupProductByCode(_ context.Context, _, customerID, code string) (ProductInfo, error) {
	f.callCounts["LookupProductByCode"]++
	var found *ProductInfo
	for id, p := range f.products {
		if p.Code == code {
			cp := p
			cp.ProductID = id
			found = &cp
			break
		}
	}
	if found == nil {
		return ProductInfo{}, &ValidationError{Field: "product_code", Reason: "not_found"}
	}
	c, ok := f.customers[customerID]
	if !ok {
		return ProductInfo{}, &ValidationError{Field: "customer_code", Reason: "not_found"}
	}
	found.CustomerCode = c.code
	found.CustomerName = c.name
	found.CustomerStatus = c.status
	if price, ok := f.prices[customerID+"/"+found.ProductID]; ok {
		v := price
		found.CustomerPrice = &v
	}
	return *found, nil
}

func (f *fakeStore) CreateMany(_ context.Context, _ string, orders []SalesOrder, actorID string) error {
	f.callCounts["CreateMany"]++
	f.lastCreateMany = append([]SalesOrder(nil), orders...)
	f.createManyActor = actorID
	if f.createManyErr != nil {
		return f.createManyErr
	}
	for _, o := range orders {
		f.seq++
		o.OrderNo = fmt.Sprintf("SO-%s-%04d", o.OrderedOn[:4]+o.OrderedOn[5:7], f.seq)
		f.orders[o.ID] = o
	}
	return nil
}

func (f *fakeStore) Create(_ context.Context, _ string, o SalesOrder, actorID string) error {
	f.callCounts["Create"]++
	f.lastCreate = o
	f.lastCreateActor = actorID
	if f.createErr != nil {
		return f.createErr
	}
	f.seq++
	o.OrderNo = fmt.Sprintf("SO-%s-%04d", o.OrderedOn[:4]+o.OrderedOn[5:7], f.seq)
	f.orders[o.ID] = o
	return nil
}

func (f *fakeStore) Update(_ context.Context, _ string, o SalesOrder, actorID string, before SalesOrder) error {
	f.callCounts["Update"]++
	f.lastUpdate = o
	f.lastUpdatePrev = before
	f.lastUpdateActor = actorID
	if f.updateErr != nil {
		return f.updateErr
	}
	current, ok := f.orders[o.ID]
	if !ok {
		return ErrNotFound
	}
	if current.Status != StatusDraft {
		return ErrInvalidTransition
	}
	f.orders[o.ID] = o
	return nil
}

func (f *fakeStore) Confirm(_ context.Context, _, id, actorID string) error {
	f.callCounts["Confirm"]++
	f.lastActionID = id
	f.lastActionActor = actorID
	if f.confirmErr != nil {
		return f.confirmErr
	}
	o, ok := f.orders[id]
	if !ok {
		return ErrNotFound
	}
	if o.Status != StatusDraft {
		return ErrInvalidTransition
	}
	o.Status = StatusConfirmed
	f.orders[id] = o
	return nil
}

func (f *fakeStore) Cancel(_ context.Context, _, id, actorID string) error {
	f.callCounts["Cancel"]++
	f.lastActionID = id
	f.lastActionActor = actorID
	if f.cancelErr != nil {
		return f.cancelErr
	}
	o, ok := f.orders[id]
	if !ok {
		return ErrNotFound
	}
	if o.Status != StatusDraft && o.Status != StatusConfirmed {
		return ErrInvalidTransition
	}
	o.Status = StatusCancelled
	f.orders[id] = o
	return nil
}

func adminActor() platform.Actor {
	return platform.Actor{UserID: "actor-admin", TenantID: testTenantID, Role: platform.RoleAdmin}
}

func salesActor() platform.Actor {
	return platform.Actor{UserID: "actor-sales", TenantID: testTenantID, Role: platform.RoleSales}
}

func warehouseActor() platform.Actor {
	return platform.Actor{UserID: "actor-wh", TenantID: testTenantID, Role: platform.RoleWarehouse}
}

// newSeededService は、取引先 1 件と商品 2 件(税率 10 と 8)を入れた Service を作る。
func newSeededService() (*Service, *fakeStore) {
	store := newFakeStore()
	store.seedCustomer("cust-1", "C001", "取引先 1", "active")
	store.seedProduct("prod-10", "P010", "商品 10", "個", 1000, 10, "active")
	store.seedProduct("prod-08", "P008", "商品 8", "箱", 500, 8, "active")
	return NewService(store), store
}

func baseInput() CreateInput {
	ship := "2027-01-10"
	return CreateInput{
		CustomerID:      "cust-1",
		OrderedOn:       "2027-01-05",
		RequestedShipOn: &ship,
		Lines: []LineInput{
			{ProductID: "prod-10", Quantity: 2},
		},
	}
}

func TestServiceRoles(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newSeededService()
	store.seedOrder(SalesOrder{ID: "order-1", OrderNo: "SO-202701-0001"})

	// Act & Assert: warehouse はすべての操作を拒否される。
	if _, _, err := svc.List(ctx, warehouseActor(), ListFilter{}); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("warehouse は一覧を取得できないはず: got %v", err)
	}
	if _, err := svc.Get(ctx, warehouseActor(), "order-1"); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("warehouse は詳細を取得できないはず: got %v", err)
	}
	if _, err := svc.Create(ctx, warehouseActor(), baseInput()); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("warehouse は作成できないはず: got %v", err)
	}
	if _, err := svc.Update(ctx, warehouseActor(), "order-1", UpdateInput(baseInput())); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("warehouse は更新できないはず: got %v", err)
	}
	if _, err := svc.Confirm(ctx, warehouseActor(), "order-1"); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("warehouse は確認できないはず: got %v", err)
	}
	if _, err := svc.Cancel(ctx, warehouseActor(), "order-1"); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("warehouse は取り消せないはず: got %v", err)
	}
	if len(store.callCounts) != 0 {
		t.Fatalf("権限のない操作は Store を呼ばないはず: %v", store.callCounts)
	}

	// Act & Assert: sales は一覧・詳細・作成・更新・確認・取消ができる。
	if _, _, err := svc.List(ctx, salesActor(), ListFilter{}); err != nil {
		t.Fatalf("sales は一覧を取得できるはず: %v", err)
	}
	if _, err := svc.Get(ctx, salesActor(), "order-1"); err != nil {
		t.Fatalf("sales は詳細を取得できるはず: %v", err)
	}
	created, err := svc.Create(ctx, salesActor(), baseInput())
	if err != nil {
		t.Fatalf("sales は作成できるはず: %v", err)
	}
	if _, err := svc.Update(ctx, salesActor(), created.ID, UpdateInput(baseInput())); err != nil {
		t.Fatalf("sales は下書きを更新できるはず: %v", err)
	}
	if _, err := svc.Confirm(ctx, salesActor(), created.ID); err != nil {
		t.Fatalf("sales は確認できるはず: %v", err)
	}
	if _, err := svc.Cancel(ctx, salesActor(), created.ID); err != nil {
		t.Fatalf("sales は取り消せるはず: %v", err)
	}
}

func TestServiceCreateValidation(t *testing.T) {
	tooMany := make([]LineInput, 101)
	for i := range tooMany {
		tooMany[i] = LineInput{ProductID: fmt.Sprintf("prod-%d", i), Quantity: 1}
	}
	shipBeforeOrder := "2027-01-04"
	shipBad := "2027-13-01"
	negPrice := int64(-1)

	cases := []struct {
		name   string
		actor  platform.Actor
		mutate func(in *CreateInput)
		field  string
		reason string
	}{
		{name: "取引先が空", mutate: func(in *CreateInput) { in.CustomerID = "  " }, field: "customer_id", reason: "required"},
		{name: "受注日が空", mutate: func(in *CreateInput) { in.OrderedOn = "" }, field: "ordered_on", reason: "required"},
		{name: "受注日の形式が違う", mutate: func(in *CreateInput) { in.OrderedOn = "2027/01/05" }, field: "ordered_on", reason: "invalid"},
		{name: "受注日が存在しない日付", mutate: func(in *CreateInput) { in.OrderedOn = "2027-02-30" }, field: "ordered_on", reason: "invalid"},
		{name: "出荷希望日の形式が違う", mutate: func(in *CreateInput) { in.RequestedShipOn = &shipBad }, field: "requested_ship_on", reason: "invalid"},
		{name: "出荷希望日が受注日より前", mutate: func(in *CreateInput) { in.RequestedShipOn = &shipBeforeOrder }, field: "requested_ship_on", reason: "out_of_range"},
		{name: "明細が空", mutate: func(in *CreateInput) { in.Lines = nil }, field: "lines", reason: "required"},
		{name: "明細が 100 件を超える", mutate: func(in *CreateInput) { in.Lines = tooMany }, field: "lines", reason: "out_of_range"},
		{name: "商品が空", mutate: func(in *CreateInput) { in.Lines[0].ProductID = "" }, field: "lines[0].product_id", reason: "required"},
		{name: "数量が 0", mutate: func(in *CreateInput) { in.Lines[0].Quantity = 0 }, field: "lines[0].quantity", reason: "out_of_range"},
		{name: "数量が負", mutate: func(in *CreateInput) { in.Lines[0].Quantity = -3 }, field: "lines[0].quantity", reason: "out_of_range"},
		{
			name: "同じ商品が重複",
			mutate: func(in *CreateInput) {
				in.Lines = append(in.Lines, LineInput{ProductID: "prod-10", Quantity: 1})
			},
			field: "lines[1].product_id", reason: "duplicate",
		},
		{
			name:   "管理者の指定単価が負",
			actor:  adminActor(),
			mutate: func(in *CreateInput) { in.Lines[0].UnitPrice = &negPrice },
			field:  "lines[0].unit_price", reason: "out_of_range",
		},
		{name: "取引先が存在しない", mutate: func(in *CreateInput) { in.CustomerID = "unknown" }, field: "customer_id", reason: "not_found"},
		{name: "取引先が無効", mutate: func(in *CreateInput) { in.CustomerID = "cust-disabled" }, field: "customer_id", reason: "invalid"},
		{name: "商品が存在しない", mutate: func(in *CreateInput) { in.Lines[0].ProductID = "unknown" }, field: "product_id", reason: "not_found"},
		{name: "商品が無効", mutate: func(in *CreateInput) { in.Lines[0].ProductID = "prod-disabled" }, field: "lines[0].product_id", reason: "invalid"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			ctx := context.Background()
			svc, store := newSeededService()
			store.seedCustomer("cust-disabled", "C002", "無効な取引先", "disabled")
			store.seedProduct("prod-disabled", "P999", "無効な商品", "個", 100, 10, "disabled")
			actor := salesActor()
			if tc.actor.Role != "" {
				actor = tc.actor
			}
			in := baseInput()
			tc.mutate(&in)

			// Act
			_, err := svc.Create(ctx, actor, in)

			// Assert
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("ValidationError が返るはず: got %v", err)
			}
			if !errors.Is(err, platform.ErrValidation) {
				t.Fatalf("platform.ErrValidation で判定できるはず: got %v", err)
			}
			if ve.Field != tc.field || ve.Reason != tc.reason {
				t.Fatalf("項目と理由が違う: got=%+v want={%s %s}", ve, tc.field, tc.reason)
			}
			if store.callCounts["Create"] != 0 {
				t.Fatal("検証エラーのときは保存しないはず")
			}
		})
	}
}

func TestServiceCreateUnitPriceOnlyForAdmin(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newSeededService()
	price := int64(800)
	in := baseInput()
	in.Lines[0].UnitPrice = &price

	// Act: sales が単価を指定する。
	_, err := svc.Create(ctx, salesActor(), in)

	// Assert
	if !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("sales の単価指定は ErrForbidden のはず: got %v", err)
	}
	if store.callCounts["Create"] != 0 {
		t.Fatal("拒否したときは保存しないはず")
	}

	// Act: admin は単価を指定できる。
	created, err := svc.Create(ctx, adminActor(), in)

	// Assert
	if err != nil {
		t.Fatalf("admin は単価を指定できるはず: %v", err)
	}
	if created.Lines[0].UnitPrice != 800 || created.Lines[0].Amount != 1600 {
		t.Fatalf("指定した単価が使われるはず: %+v", created.Lines[0])
	}
}

func TestServiceCreatePricingPriorityAndTax(t *testing.T) {
	// Arrange: prod-10 は取引先別単価 900、prod-08 は標準単価 500、prod-other は明細で 123 を指定。
	ctx := context.Background()
	svc, store := newSeededService()
	store.seedProduct("prod-other", "P011", "商品 その他", "本", 1000, 10, "active")
	store.seedCustomerPrice("cust-1", "prod-10", 900)
	store.seedCustomerPrice("cust-1", "prod-other", 950)
	override := int64(123)
	ship := "2027-01-10"
	in := CreateInput{
		CustomerID:      "cust-1",
		OrderedOn:       "2027-01-05",
		RequestedShipOn: &ship,
		Lines: []LineInput{
			{ProductID: "prod-10", Quantity: 3},
			{ProductID: "prod-08", Quantity: 2},
			{ProductID: "prod-other", Quantity: 1, UnitPrice: &override},
		},
	}

	// Act
	got, err := svc.Create(ctx, adminActor(), in)

	// Assert: 単価は 取引先別単価 > 標準単価、指定があれば指定が最優先。
	if err != nil {
		t.Fatalf("受注を作成できない: %v", err)
	}
	if len(got.Lines) != 3 {
		t.Fatalf("明細が 3 件返るはず: got %d", len(got.Lines))
	}
	wantLines := []struct {
		lineNo    int
		productID string
		code      string
		name      string
		unit      string
		quantity  int64
		unitPrice int64
		taxRate   int
		amount    int64
	}{
		{1, "prod-10", "P010", "商品 10", "個", 3, 900, 10, 2700},
		{2, "prod-08", "P008", "商品 8", "箱", 2, 500, 8, 1000},
		{3, "prod-other", "P011", "商品 その他", "本", 1, 123, 10, 123},
	}
	seenIDs := map[string]bool{}
	for i, want := range wantLines {
		l := got.Lines[i]
		if l.LineNo != want.lineNo || l.ProductID != want.productID || l.ProductCode != want.code ||
			l.ProductName != want.name || l.Unit != want.unit || l.Quantity != want.quantity ||
			l.UnitPrice != want.unitPrice || l.TaxRate != want.taxRate || l.Amount != want.amount {
			t.Fatalf("%d 行目の明細が違う: got=%+v want=%+v", i+1, l, want)
		}
		if l.ID == "" || seenIDs[l.ID] {
			t.Fatalf("明細の ID が採番されるはず: %+v", l)
		}
		seenIDs[l.ID] = true
		if l.AllocatedQuantity != 0 || l.ShippedQuantity != 0 || l.BackorderedQuantity != want.quantity {
			t.Fatalf("引当前の数量が違う: %+v", l)
		}
	}
	// 税率 10%: 2700 + 123 = 2823 → 282、税率 8%: 1000 → 80。
	if got.Subtotal != 3823 {
		t.Fatalf("小計が違う: got %d want 3823", got.Subtotal)
	}
	if got.Tax != 362 {
		t.Fatalf("税が違う: got %d want 362", got.Tax)
	}
	if got.Total != 4185 {
		t.Fatalf("合計が違う: got %d want 4185", got.Total)
	}

	// Assert: 受注の項目。
	if got.ID == "" || got.OrderNo != "SO-202701-0001" {
		t.Fatalf("ID と受注番号が入るはず: %+v", got)
	}
	if got.Status != StatusDraft {
		t.Fatalf("作成直後は draft のはず: got %q", got.Status)
	}
	if got.CustomerID != "cust-1" || got.CustomerCode != "C001" || got.CustomerName != "取引先 1" {
		t.Fatalf("取引先の項目が違う: %+v", got)
	}
	if got.OrderedOn != "2027-01-05" || got.RequestedShipOn == nil || *got.RequestedShipOn != "2027-01-10" {
		t.Fatalf("日付が違う: %+v", got)
	}
	if got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Fatalf("作成日時と更新日時が入るはず: %+v", got)
	}
	if store.lastCreateActor != "actor-admin" {
		t.Fatalf("操作者が Store に渡るはず: got %q", store.lastCreateActor)
	}
	if store.lastCreate.ID != got.ID || len(store.lastCreate.Lines) != 3 {
		t.Fatalf("Store に渡した受注が違う: %+v", store.lastCreate)
	}
}

func TestServiceCreateTaxFloorsPerRate(t *testing.T) {
	// Arrange: 税率 10% の 1005 円と 8% の 1005 円。端数は税率ごとに切り捨てる。
	ctx := context.Background()
	svc, store := newSeededService()
	store.seedProduct("prod-a", "PA", "A", "個", 1005, 10, "active")
	store.seedProduct("prod-b", "PB", "B", "個", 1005, 8, "active")
	in := CreateInput{
		CustomerID: "cust-1",
		OrderedOn:  "2027-01-05",
		Lines: []LineInput{
			{ProductID: "prod-a", Quantity: 1},
			{ProductID: "prod-b", Quantity: 1},
		},
	}

	// Act
	got, err := svc.Create(ctx, salesActor(), in)

	// Assert: 1005*10/100 = 100 (100.5 切捨て)、1005*8/100 = 80 (80.4 切捨て)。
	if err != nil {
		t.Fatalf("受注を作成できない: %v", err)
	}
	if got.Subtotal != 2010 || got.Tax != 180 || got.Total != 2190 {
		t.Fatalf("金額が違う: subtotal=%d tax=%d total=%d", got.Subtotal, got.Tax, got.Total)
	}
	if got.RequestedShipOn != nil {
		t.Fatalf("出荷希望日は未指定なら nil のはず: got %v", *got.RequestedShipOn)
	}
}

func TestServiceCreateRequestedShipOnSameDayIsAllowed(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, _ := newSeededService()
	sameDay := "2027-01-05"
	in := baseInput()
	in.RequestedShipOn = &sameDay

	// Act
	_, err := svc.Create(ctx, salesActor(), in)

	// Assert
	if err != nil {
		t.Fatalf("受注日と同じ出荷希望日は許されるはず: %v", err)
	}
}

func TestServiceUpdateDraftReplacesLines(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newSeededService()
	store.seedCustomerPrice("cust-1", "prod-08", 450)
	seed := SalesOrder{
		ID: "order-1", OrderNo: "SO-202701-0001", CustomerID: "cust-1", CustomerCode: "C001", CustomerName: "取引先 1",
		OrderedOn: "2027-01-05", Status: StatusDraft, Subtotal: 2000, Tax: 200, Total: 2200,
		Lines:     []Line{{ID: "old-line", LineNo: 1, ProductID: "prod-10", Quantity: 2, UnitPrice: 1000, TaxRate: 10, Amount: 2000}},
		CreatedAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	seed.UpdatedAt = seed.CreatedAt
	store.seedOrder(seed)
	ship := "2027-02-01"
	in := UpdateInput{
		CustomerID:      "cust-1",
		OrderedOn:       "2027-01-20",
		RequestedShipOn: &ship,
		Lines: []LineInput{
			{ProductID: "prod-08", Quantity: 3},
		},
	}

	// Act
	got, err := svc.Update(ctx, salesActor(), "order-1", in)

	// Assert: ヘッダと明細が入れ替わり、ID・受注番号・作成日時は保たれる。
	if err != nil {
		t.Fatalf("下書きを更新できない: %v", err)
	}
	if got.ID != "order-1" || got.OrderNo != "SO-202701-0001" {
		t.Fatalf("ID と受注番号は変わらないはず: %+v", got)
	}
	if got.OrderedOn != "2027-01-20" || got.RequestedShipOn == nil || *got.RequestedShipOn != "2027-02-01" {
		t.Fatalf("日付が変わるはず: %+v", got)
	}
	if !got.CreatedAt.Equal(seed.CreatedAt) {
		t.Fatalf("作成日時は変わらないはず: got %v want %v", got.CreatedAt, seed.CreatedAt)
	}
	if !got.UpdatedAt.After(seed.UpdatedAt) {
		t.Fatalf("更新日時が進むはず: got %v", got.UpdatedAt)
	}
	if len(got.Lines) != 1 || got.Lines[0].ProductID != "prod-08" || got.Lines[0].UnitPrice != 450 || got.Lines[0].Amount != 1350 {
		t.Fatalf("明細が入れ替わるはず: %+v", got.Lines)
	}
	if got.Lines[0].ID == "old-line" {
		t.Fatal("明細は新しい ID で作り直すはず")
	}
	if got.Subtotal != 1350 || got.Tax != 108 || got.Total != 1458 {
		t.Fatalf("金額が計算し直されるはず: subtotal=%d tax=%d total=%d", got.Subtotal, got.Tax, got.Total)
	}
	if store.lastUpdateActor != "actor-sales" {
		t.Fatalf("操作者が Store に渡るはず: got %q", store.lastUpdateActor)
	}
	if store.lastUpdatePrev.ID != "order-1" || store.lastUpdatePrev.Subtotal != 2000 {
		t.Fatalf("更新前の受注が Store に渡るはず: %+v", store.lastUpdatePrev)
	}
}

func TestServiceUpdateRejectsNonDraftAndMissing(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newSeededService()
	for _, status := range []Status{StatusConfirmed, StatusPartiallyShipped, StatusShipped, StatusCancelled} {
		store.seedOrder(SalesOrder{ID: "order-" + string(status), OrderNo: "SO-202701-0002", Status: status})
	}

	// Act & Assert: 下書き以外は ErrInvalidTransition。
	for _, status := range []Status{StatusConfirmed, StatusPartiallyShipped, StatusShipped, StatusCancelled} {
		_, err := svc.Update(ctx, salesActor(), "order-"+string(status), UpdateInput(baseInput()))
		if !errors.Is(err, ErrInvalidTransition) {
			t.Fatalf("%s の受注は更新できないはず: got %v", status, err)
		}
	}
	if store.callCounts["Update"] != 0 {
		t.Fatal("状態が違うときは Store の Update を呼ばないはず")
	}

	// Act & Assert: 存在しない受注は ErrNotFound。
	_, err := svc.Update(ctx, salesActor(), "missing", UpdateInput(baseInput()))
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("存在しない受注は ErrNotFound のはず: got %v", err)
	}
}

func TestServiceUpdateSalesCannotSpecifyUnitPrice(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newSeededService()
	store.seedOrder(SalesOrder{ID: "order-1", OrderNo: "SO-202701-0001", Status: StatusDraft})
	price := int64(100)
	in := UpdateInput(baseInput())
	in.Lines[0].UnitPrice = &price

	// Act
	_, err := svc.Update(ctx, salesActor(), "order-1", in)

	// Assert
	if !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("sales の単価指定は ErrForbidden のはず: got %v", err)
	}
	if store.callCounts["Update"] != 0 {
		t.Fatal("拒否したときは保存しないはず")
	}
}

func TestServiceConfirmAndCancel(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newSeededService()
	store.seedOrder(SalesOrder{ID: "order-1", OrderNo: "SO-202701-0001", Status: StatusDraft})

	// Act: 確認する。
	confirmed, err := svc.Confirm(ctx, salesActor(), "order-1")

	// Assert
	if err != nil {
		t.Fatalf("受注を確認できない: %v", err)
	}
	if confirmed.Status != StatusConfirmed {
		t.Fatalf("確認後は confirmed のはず: got %q", confirmed.Status)
	}
	if store.lastActionID != "order-1" || store.lastActionActor != "actor-sales" {
		t.Fatalf("Store に受注 ID と操作者が渡るはず: id=%q actor=%q", store.lastActionID, store.lastActionActor)
	}

	// Act: もう一度確認する(冪等でない)。
	_, err = svc.Confirm(ctx, salesActor(), "order-1")

	// Assert
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("確認済みの再確認は ErrInvalidTransition のはず: got %v", err)
	}

	// Act: 取り消す。
	cancelled, err := svc.Cancel(ctx, adminActor(), "order-1")

	// Assert
	if err != nil {
		t.Fatalf("受注を取り消せない: %v", err)
	}
	if cancelled.Status != StatusCancelled {
		t.Fatalf("取消後は cancelled のはず: got %q", cancelled.Status)
	}
	if store.lastActionActor != "actor-admin" {
		t.Fatalf("操作者が Store に渡るはず: got %q", store.lastActionActor)
	}

	// Act: 取り消し済みを取り消す。
	_, err = svc.Cancel(ctx, adminActor(), "order-1")

	// Assert
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("取消済みの再取消は ErrInvalidTransition のはず: got %v", err)
	}
}

func TestServiceConfirmAndCancelPropagateErrors(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newSeededService()

	// Act & Assert: 存在しない受注。
	if _, err := svc.Confirm(ctx, salesActor(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("存在しない受注の確認は ErrNotFound のはず: got %v", err)
	}
	if _, err := svc.Cancel(ctx, salesActor(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("存在しない受注の取消は ErrNotFound のはず: got %v", err)
	}

	// Act & Assert: Store のエラーをそのまま返す。
	store.seedOrder(SalesOrder{ID: "order-1", OrderNo: "SO-202701-0001", Status: StatusShipped})
	if _, err := svc.Confirm(ctx, salesActor(), "order-1"); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("出荷済みの確認は ErrInvalidTransition のはず: got %v", err)
	}
	if _, err := svc.Cancel(ctx, salesActor(), "order-1"); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("出荷済みの取消は ErrInvalidTransition のはず: got %v", err)
	}
}

func TestServiceGetPropagatesNotFound(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, _ := newSeededService()

	// Act
	_, err := svc.Get(ctx, salesActor(), "missing")

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("存在しない受注は ErrNotFound のはず: got %v", err)
	}
	if !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("platform.ErrNotFound で判定できるはず: got %v", err)
	}
}

func TestServiceListNormalizesLimitAndValidatesFilter(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newSeededService()
	store.listResult = []SalesOrder{{ID: "order-1"}}
	store.listCursor = "order-1"

	cases := []struct {
		name      string
		limit     int
		wantLimit int
	}{
		{"既定", 0, 20},
		{"負の値は既定", -5, 20},
		{"最大を超える", 500, 100},
		{"そのまま", 30, 30},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			items, cursor, err := svc.List(ctx, salesActor(), ListFilter{Status: StatusConfirmed, Limit: tc.limit})

			// Assert
			if err != nil {
				t.Fatalf("一覧を取得できない: %v", err)
			}
			if len(items) != 1 || cursor != "order-1" {
				t.Fatalf("Store の結果が返るはず: items=%+v cursor=%q", items, cursor)
			}
			if store.lastListFilter.Limit != tc.wantLimit {
				t.Fatalf("limit が正規化されるはず: got %d want %d", store.lastListFilter.Limit, tc.wantLimit)
			}
			if store.lastListFilter.Status != StatusConfirmed {
				t.Fatalf("絞り込みが Store に渡るはず: %+v", store.lastListFilter)
			}
		})
	}

	// Act & Assert: 未定義の状態と形式の違う日付は ValidationError。
	badFilters := []struct {
		filter ListFilter
		field  string
	}{
		{ListFilter{Status: Status("unknown")}, "status"},
		{ListFilter{OrderedOnFrom: "2027/01/01"}, "ordered_on_from"},
		{ListFilter{OrderedOnTo: "2027-02-30"}, "ordered_on_to"},
	}
	for _, tc := range badFilters {
		_, _, err := svc.List(ctx, salesActor(), tc.filter)
		var ve *ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("ValidationError が返るはず: got %v", err)
		}
		if ve.Field != tc.field || ve.Reason != "invalid" {
			t.Fatalf("項目と理由が違う: got=%+v want={%s invalid}", ve, tc.field)
		}
	}
}

func TestServiceListPropagatesCursorError(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newSeededService()
	store.listErr = platform.ErrInvalidCursor

	// Act
	_, _, err := svc.List(ctx, salesActor(), ListFilter{Cursor: "missing"})

	// Assert
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("カーソルのエラーがそのまま返るはず: got %v", err)
	}
}

func TestServiceConfirmPropagatesCreditLimitAndClosedPeriodErrors(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newSeededService()
	store.seedOrder(SalesOrder{ID: "order-1", OrderNo: "SO-202701-0001", Status: StatusDraft})

	// Act: 与信超過のエラーを伝播する。
	store.confirmErr = &CreditLimitExceededError{Limit: 1000, Current: 900, Requested: 200}
	_, err := svc.Confirm(ctx, salesActor(), "order-1")

	// Assert
	var ce *CreditLimitExceededError
	if !errors.As(err, &ce) {
		t.Fatalf("CreditLimitExceededError が返るはず: got %v", err)
	}
	if !errors.Is(err, platform.ErrCreditLimitExceeded) {
		t.Fatalf("platform.ErrCreditLimitExceeded で判定できるはず: got %v", err)
	}
	if ce.Limit != 1000 || ce.Current != 900 || ce.Requested != 200 {
		t.Fatalf("与信の詳細が違う: %+v", ce)
	}
	if got, _ := store.Get(ctx, testTenantID, "order-1"); got.Status != StatusDraft {
		t.Fatalf("与信超過の受注は draft のままのはず: got %q", got.Status)
	}

	// Act: 締め済み期間のエラーを伝播する。
	store.confirmErr = fmt.Errorf("締め済みの期間の受注は変更できない: %w", platform.ErrInvalidTransition)
	_, err = svc.Confirm(ctx, salesActor(), "order-1")

	// Assert
	if !errors.Is(err, platform.ErrInvalidTransition) {
		t.Fatalf("締め済み期間の確認は ErrInvalidTransition のはず: got %v", err)
	}
	if got, _ := store.Get(ctx, testTenantID, "order-1"); got.Status != StatusDraft {
		t.Fatalf("締め済み期間の受注は draft のままのはず: got %q", got.Status)
	}
}

func TestServiceImportRoles(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newSeededService()
	csv := "customer_code,ordered_on,requested_ship_on,product_code,quantity\nC001,2027-01-05,,P010,1\n"

	// Act & Assert: warehouse は取り込めない。
	_, err := svc.Import(ctx, warehouseActor(), strings.NewReader(csv))
	if !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("warehouse は取り込めないはず: got %v", err)
	}
	if len(store.callCounts) != 0 {
		t.Fatalf("権限のない操作は Store を呼ばないはず: %v", store.callCounts)
	}

	// Act & Assert: sales と admin は取り込める。
	for _, actor := range []platform.Actor{salesActor(), adminActor()} {
		res, err := svc.Import(ctx, actor, strings.NewReader(csv))
		if err != nil {
			t.Fatalf("%s は取り込めるはず: %v", actor.Role, err)
		}
		if res.Imported != 1 {
			t.Fatalf("1 件取り込まれるはず: got %+v", res)
		}
	}
	if store.createManyActor != "actor-admin" {
		t.Fatalf("操作者が Store に渡るはず: got %q", store.createManyActor)
	}
}

func TestServiceImportInvalidHeaderAndSyntax(t *testing.T) {
	cases := []struct {
		name string
		csv  string
	}{
		{"空のファイル", ""},
		{"ヘッダーだけ違う", "code,ordered_on,requested_ship_on,product_code,quantity\nC001,2027-01-05,,P010,1\n"},
		{"ヘッダーの列が足りない", "customer_code,ordered_on,requested_ship_on,product_code\n"},
		{"ヘッダーの順番が違う", "ordered_on,customer_code,requested_ship_on,product_code,quantity\n"},
		{"CSV の構文が壊れている", "customer_code,ordered_on,requested_ship_on,product_code,quantity\nC001,\"2027-01-05,,P010,1\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			ctx := context.Background()
			svc, store := newSeededService()

			// Act
			_, err := svc.Import(ctx, salesActor(), strings.NewReader(tc.csv))

			// Assert
			var ve *ValidationError
			if !errors.As(err, &ve) || ve.Field != "file" || ve.Reason != "invalid" {
				t.Fatalf("ValidationError(file, invalid) のはず: got %v", err)
			}
			if store.callCounts["CreateMany"] != 0 {
				t.Fatal("ヘッダーが不正なら登録しないはず")
			}
		})
	}
}

func TestServiceImportCollectsAllErrorsAndRegistersNothing(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newSeededService()
	store.seedCustomer("cust-disabled", "C002", "無効な取引先", "disabled")
	store.seedProduct("prod-disabled", "P999", "無効な商品", "個", 100, 10, "disabled")
	csv := "customer_code,ordered_on,requested_ship_on,product_code,quantity\n" +
		"C404,2027-01-05,,P010,1\n" + // 2: 取引先がない
		"C002,2027-01-05,,P010,1\n" + // 3: 取引先が無効
		"C001,2027-02-30,,P010,1\n" + // 4: 受注日が実在しない
		"C001,2027-01-06,2027-01-04,P010,1\n" + // 5: 出荷希望日が受注日より前
		"C001,2027-01-07,,P404,1\n" + // 6: 商品がない
		"C001,2027-01-08,,P999,1\n" + // 7: 商品が無効
		"C001,2027-01-09,,P010,abc\n" + // 8: 数量が整数でない
		"C001,2027-01-10,,P010,0\n" + // 9: 数量が 0
		"C001,2027-01-11,,P010,1\n" + // 10: 正常
		"C001,2027-01-11,,P010,2\n" + // 11: 同じ受注で商品が重複
		"C001,2027-01-12,,,1\n" + // 12: 商品コードが空
		",2027-01-13,,P010,1\n" + // 13: 取引先コードが空
		"C001,,,P010,1\n" + // 14: 受注日が空
		"C001,2027-01-14,,P010\n" // 15: 数量の列が足りない

	// Act
	res, err := svc.Import(ctx, salesActor(), strings.NewReader(csv))

	// Assert: Go のエラーにはせず、すべての誤りを行番号つきで返す。
	if err != nil {
		t.Fatalf("誤りは ImportResult で返すはず: %v", err)
	}
	want := []ImportError{
		{Row: 2, Field: "customer_code", Reason: "not_found"},
		{Row: 3, Field: "customer_code", Reason: "invalid"},
		{Row: 4, Field: "ordered_on", Reason: "invalid"},
		{Row: 5, Field: "requested_ship_on", Reason: "out_of_range"},
		{Row: 6, Field: "product_code", Reason: "not_found"},
		{Row: 7, Field: "product_code", Reason: "invalid"},
		{Row: 8, Field: "quantity", Reason: "invalid"},
		{Row: 9, Field: "quantity", Reason: "invalid"},
		{Row: 11, Field: "product_code", Reason: "duplicate"},
		{Row: 12, Field: "product_code", Reason: "required"},
		{Row: 13, Field: "customer_code", Reason: "required"},
		{Row: 14, Field: "ordered_on", Reason: "required"},
		{Row: 15, Field: "quantity", Reason: "required"},
	}
	if res.Imported != 0 {
		t.Fatalf("誤りがあれば Imported は 0 のはず: got %d", res.Imported)
	}
	if len(res.Errors) != len(want) {
		t.Fatalf("誤りの件数が違う: got=%+v want=%+v", res.Errors, want)
	}
	for i := range want {
		if res.Errors[i] != want[i] {
			t.Fatalf("%d 件目の誤りが違う: got=%+v want=%+v", i+1, res.Errors[i], want[i])
		}
	}
	if store.callCounts["CreateMany"] != 0 {
		t.Fatal("誤りがあれば 1 件も登録しないはず")
	}
}

func TestServiceImportGroupsRowsAndPrices(t *testing.T) {
	// Arrange: BOM と前後の空白があってもよい。行は連続していなくてもよい。
	ctx := context.Background()
	svc, store := newSeededService()
	store.seedCustomerPrice("cust-1", "prod-10", 900)
	csv := "\ufeff customer_code , ordered_on , requested_ship_on , product_code , quantity \n" +
		"C001,2027-01-05,2027-01-10,P010,2\n" +
		"C001,2027-01-06,,P008,3\n" +
		"C001,2027-01-05,2027-01-10,P008,1\n"

	// Act
	res, err := svc.Import(ctx, salesActor(), strings.NewReader(csv))

	// Assert: 同じ (customer_code, ordered_on, requested_ship_on) の行を最初に現れた順にまとめる。
	if err != nil {
		t.Fatalf("取り込めない: %v", err)
	}
	if res.Imported != 2 || len(res.Errors) != 0 || res.Errors == nil {
		t.Fatalf("2 件取り込まれ、誤りは空のはず: %+v", res)
	}
	if len(store.lastCreateMany) != 2 {
		t.Fatalf("CreateMany に 2 件渡るはず: got %d", len(store.lastCreateMany))
	}
	first := store.lastCreateMany[0]
	if first.CustomerID != "cust-1" || first.CustomerCode != "C001" || first.CustomerName != "取引先 1" {
		t.Fatalf("1 件目の取引先が違う: %+v", first)
	}
	if first.OrderedOn != "2027-01-05" || first.RequestedShipOn == nil || *first.RequestedShipOn != "2027-01-10" {
		t.Fatalf("1 件目の日付が違う: %+v", first)
	}
	if first.Status != StatusDraft {
		t.Fatalf("取り込んだ受注は draft のはず: got %q", first.Status)
	}
	if len(first.Lines) != 2 {
		t.Fatalf("1 件目の明細が 2 件のはず: got %+v", first.Lines)
	}
	l0, l1 := first.Lines[0], first.Lines[1]
	if l0.LineNo != 1 || l0.ProductID != "prod-10" || l0.ProductCode != "P010" || l0.Quantity != 2 ||
		l0.UnitPrice != 900 || l0.TaxRate != 10 || l0.Amount != 1800 || l0.BackorderedQuantity != 2 {
		t.Fatalf("1 件目の 1 行目が違う: %+v", l0)
	}
	if l1.LineNo != 2 || l1.ProductID != "prod-08" || l1.ProductCode != "P008" || l1.Quantity != 1 ||
		l1.UnitPrice != 500 || l1.TaxRate != 8 || l1.Amount != 500 {
		t.Fatalf("1 件目の 2 行目が違う: %+v", l1)
	}
	// 10%: 1800 → 180、8%: 500 → 40。
	if first.Subtotal != 2300 || first.Tax != 220 || first.Total != 2520 {
		t.Fatalf("1 件目の金額が違う: subtotal=%d tax=%d total=%d", first.Subtotal, first.Tax, first.Total)
	}
	second := store.lastCreateMany[1]
	if second.OrderedOn != "2027-01-06" || second.RequestedShipOn != nil {
		t.Fatalf("2 件目の日付が違う: %+v", second)
	}
	if len(second.Lines) != 1 || second.Lines[0].ProductID != "prod-08" || second.Lines[0].Quantity != 3 ||
		second.Lines[0].UnitPrice != 500 || second.Lines[0].Amount != 1500 {
		t.Fatalf("2 件目の明細が違う: %+v", second.Lines)
	}
	// 8%: 1500 → 120。
	if second.Subtotal != 1500 || second.Tax != 120 || second.Total != 1620 {
		t.Fatalf("2 件目の金額が違う: subtotal=%d tax=%d total=%d", second.Subtotal, second.Tax, second.Total)
	}
	if store.createManyActor != "actor-sales" {
		t.Fatalf("操作者が Store に渡るはず: got %q", store.createManyActor)
	}
}

func TestServiceImportPropagatesCreateError(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store := newSeededService()
	store.createManyErr = fmt.Errorf("締め済みの期間の受注は変更できない: %w", platform.ErrInvalidTransition)
	csv := "customer_code,ordered_on,requested_ship_on,product_code,quantity\nC001,2027-01-05,,P010,1\n"

	// Act
	res, err := svc.Import(ctx, salesActor(), strings.NewReader(csv))

	// Assert: 締め済み期間などの登録時のエラーはそのまま返す。
	if !errors.Is(err, platform.ErrInvalidTransition) {
		t.Fatalf("ErrInvalidTransition が返るはず: got %v", err)
	}
	if res.Imported != 0 {
		t.Fatalf("失敗したら Imported は 0 のはず: got %d", res.Imported)
	}
}
