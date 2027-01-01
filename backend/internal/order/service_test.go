package order

import (
	"context"
	"errors"
	"fmt"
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
	lastUpdate      SalesOrder
	lastUpdatePrev  SalesOrder
	lastUpdateActor string
	lastActionID    string
	lastActionActor string

	createErr  error
	updateErr  error
	confirmErr error
	cancelErr  error
	getErr     error
	listErr    error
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
