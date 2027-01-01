package shipping

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"example.com/order-inventory-saas/internal/platform"
)

const testTenantID = "11111111-1111-1111-1111-111111111111"

// fakeStore は Service の単体テストで使う Store のフェイク。
type fakeStore struct {
	shipments  map[string]Shipment
	nextCursor string

	listFilter ListFilter
	listTenant string

	createCalls []createCall
	updateCalls []updateCall
	shipCalls   []shipCall
	getCalls    []getCall

	listErr   error
	getErr    error
	createErr error
	updateErr error
	shipErr   error
}

type createCall struct {
	tenantID string
	s        Shipment
	actorID  string
}

type updateCall struct {
	tenantID string
	s        Shipment
	actorID  string
	before   Shipment
}

type shipCall struct {
	tenantID string
	id       string
	actorID  string
}

type getCall struct {
	tenantID string
	id       string
}

func newFakeStore() *fakeStore {
	return &fakeStore{shipments: map[string]Shipment{}}
}

func (f *fakeStore) List(_ context.Context, tenantID string, filter ListFilter) ([]Shipment, string, error) {
	f.listTenant = tenantID
	f.listFilter = filter
	if f.listErr != nil {
		return nil, "", f.listErr
	}
	items := make([]Shipment, 0, len(f.shipments))
	for _, sh := range f.shipments {
		sh.Lines = nil
		items = append(items, sh)
	}
	return items, f.nextCursor, nil
}

func (f *fakeStore) Get(_ context.Context, tenantID, id string) (Shipment, error) {
	f.getCalls = append(f.getCalls, getCall{tenantID: tenantID, id: id})
	if f.getErr != nil {
		return Shipment{}, f.getErr
	}
	sh, ok := f.shipments[id]
	if !ok {
		return Shipment{}, ErrNotFound
	}
	sh.Lines = append([]Line(nil), sh.Lines...)
	return sh, nil
}

func (f *fakeStore) Create(_ context.Context, tenantID string, s Shipment, actorID string) error {
	f.createCalls = append(f.createCalls, createCall{tenantID: tenantID, s: s, actorID: actorID})
	if f.createErr != nil {
		return f.createErr
	}
	s.ShipmentNo = "SH-202701-0001"
	f.shipments[s.ID] = s
	return nil
}

func (f *fakeStore) Update(_ context.Context, tenantID string, s Shipment, actorID string, before Shipment) error {
	f.updateCalls = append(f.updateCalls, updateCall{tenantID: tenantID, s: s, actorID: actorID, before: before})
	if f.updateErr != nil {
		return f.updateErr
	}
	f.shipments[s.ID] = s
	return nil
}

func (f *fakeStore) Ship(_ context.Context, tenantID, id, actorID string) error {
	f.shipCalls = append(f.shipCalls, shipCall{tenantID: tenantID, id: id, actorID: actorID})
	if f.shipErr != nil {
		return f.shipErr
	}
	sh := f.shipments[id]
	sh.Status = StatusShipped
	f.shipments[id] = sh
	return nil
}

func adminActor(id string) platform.Actor {
	return platform.Actor{UserID: id, TenantID: testTenantID, Role: platform.RoleAdmin}
}

func warehouseActor(id string) platform.Actor {
	return platform.Actor{UserID: id, TenantID: testTenantID, Role: platform.RoleWarehouse}
}

func salesActor(id string) platform.Actor {
	return platform.Actor{UserID: id, TenantID: testTenantID, Role: platform.RoleSales}
}

func validCreateInput() CreateInput {
	return CreateInput{
		SalesOrderID: "so-1",
		Lines: []LineInput{
			{SalesOrderLineID: "sol-1", WarehouseID: "wh-1", Quantity: 2},
		},
	}
}

func seedShipment(store *fakeStore, sh Shipment) Shipment {
	if sh.ID == "" {
		sh.ID = "sh-1"
	}
	if sh.Status == "" {
		sh.Status = StatusDraft
	}
	store.shipments[sh.ID] = sh
	return sh
}

func TestServiceAllowsOnlyAdminAndWarehouse(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc := NewService(newFakeStore())
	actor := salesActor("sales-1")

	// Act & Assert: sales はどの操作もできない。
	if _, _, err := svc.List(ctx, actor, ListFilter{}); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("sales は一覧を取得できないはず: got %v", err)
	}
	if _, err := svc.Get(ctx, actor, "sh-1"); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("sales は詳細を取得できないはず: got %v", err)
	}
	if _, err := svc.Create(ctx, actor, validCreateInput()); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("sales は出荷を作成できないはず: got %v", err)
	}
	if _, err := svc.Update(ctx, actor, "sh-1", UpdateInput{Lines: validCreateInput().Lines}); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("sales は出荷を更新できないはず: got %v", err)
	}
	if _, err := svc.Ship(ctx, actor, "sh-1"); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("sales は出荷を確定できないはず: got %v", err)
	}
}

func TestServiceListPassesFilterAndValidatesStatus(t *testing.T) {
	// Arrange
	ctx := context.Background()
	store := newFakeStore()
	store.nextCursor = "sh-2"
	svc := NewService(store)

	// Act: 正しい状態で絞る。
	_, cursor, err := svc.List(ctx, adminActor("admin-1"), ListFilter{Status: StatusDraft, Limit: 5, Cursor: "sh-1"})

	// Assert
	if err != nil {
		t.Fatalf("一覧を取得できるはず: %v", err)
	}
	if cursor != "sh-2" {
		t.Fatalf("カーソルはそのまま返るはず: got %q", cursor)
	}
	if store.listTenant != testTenantID {
		t.Fatalf("テナントは操作者のテナントのはず: got %q", store.listTenant)
	}
	if store.listFilter.Status != StatusDraft || store.listFilter.Limit != 5 || store.listFilter.Cursor != "sh-1" {
		t.Fatalf("絞り込みがそのまま渡るはず: %+v", store.listFilter)
	}

	// Act: 未定義の状態で絞る。
	_, _, err = svc.List(ctx, warehouseActor("wh-1"), ListFilter{Status: Status("done")})

	// Assert
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "status" || ve.Reason != "invalid" {
		t.Fatalf("未定義の状態は ValidationError(status, invalid) のはず: got %v", err)
	}
}

func TestServiceGetReturnsNotFound(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc := NewService(newFakeStore())

	// Act
	_, err := svc.Get(ctx, warehouseActor("wh-1"), "missing")

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("存在しない出荷は ErrNotFound のはず: got %v", err)
	}
	if !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("ErrNotFound は platform.ErrNotFound を包むはず: got %v", err)
	}
}

func TestServiceCreateValidation(t *testing.T) {
	tooMany := make([]LineInput, 101)
	for i := range tooMany {
		tooMany[i] = LineInput{SalesOrderLineID: "sol-" + string(rune('a'+i%26)), WarehouseID: "wh-1", Quantity: 1}
	}
	invalidDate := "2027/01/10"

	cases := []struct {
		name   string
		in     CreateInput
		field  string
		reason string
	}{
		{
			name:   "受注 ID が空",
			in:     CreateInput{SalesOrderID: "", Lines: validCreateInput().Lines},
			field:  "sales_order_id",
			reason: "required",
		},
		{
			name:   "明細が無い",
			in:     CreateInput{SalesOrderID: "so-1"},
			field:  "lines",
			reason: "required",
		},
		{
			name:   "明細が 100 件を超える",
			in:     CreateInput{SalesOrderID: "so-1", Lines: tooMany},
			field:  "lines",
			reason: "too_many",
		},
		{
			name: "受注明細 ID が空",
			in: CreateInput{SalesOrderID: "so-1", Lines: []LineInput{
				{SalesOrderLineID: "", WarehouseID: "wh-1", Quantity: 1},
			}},
			field:  "lines",
			reason: "required",
		},
		{
			name: "倉庫 ID が空",
			in: CreateInput{SalesOrderID: "so-1", Lines: []LineInput{
				{SalesOrderLineID: "sol-1", WarehouseID: "", Quantity: 1},
			}},
			field:  "lines",
			reason: "required",
		},
		{
			name: "数量が 0",
			in: CreateInput{SalesOrderID: "so-1", Lines: []LineInput{
				{SalesOrderLineID: "sol-1", WarehouseID: "wh-1", Quantity: 0},
			}},
			field:  "lines",
			reason: "out_of_range",
		},
		{
			name: "数量が負",
			in: CreateInput{SalesOrderID: "so-1", Lines: []LineInput{
				{SalesOrderLineID: "sol-1", WarehouseID: "wh-1", Quantity: -1},
			}},
			field:  "lines",
			reason: "out_of_range",
		},
		{
			name: "同じ受注明細と倉庫が重複",
			in: CreateInput{SalesOrderID: "so-1", Lines: []LineInput{
				{SalesOrderLineID: "sol-1", WarehouseID: "wh-1", Quantity: 1},
				{SalesOrderLineID: "sol-1", WarehouseID: "wh-1", Quantity: 2},
			}},
			field:  "lines",
			reason: "duplicate",
		},
		{
			name:   "出荷日の形式が違う",
			in:     CreateInput{SalesOrderID: "so-1", ShippedOn: &invalidDate, Lines: validCreateInput().Lines},
			field:  "shipped_on",
			reason: "invalid",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			ctx := context.Background()
			store := newFakeStore()
			svc := NewService(store)

			// Act
			_, err := svc.Create(ctx, adminActor("admin-1"), tc.in)

			// Assert
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("ValidationError が返るはず: got %v", err)
			}
			if ve.Field != tc.field || ve.Reason != tc.reason {
				t.Fatalf("項目と理由が違う: got=%+v want={%s %s}", ve, tc.field, tc.reason)
			}
			if len(store.createCalls) != 0 {
				t.Fatal("検証エラーのときは保存しないはず")
			}
		})
	}
}

func TestServiceCreateStoresDraftAndReturnsDetail(t *testing.T) {
	// Arrange
	ctx := context.Background()
	store := newFakeStore()
	svc := NewService(store)
	shippedOn := "2027-01-10"

	// Act
	got, err := svc.Create(ctx, warehouseActor("wh-1"), CreateInput{
		SalesOrderID: "so-1",
		ShippedOn:    &shippedOn,
		Lines: []LineInput{
			{SalesOrderLineID: "sol-1", WarehouseID: "wh-1", Quantity: 3},
			{SalesOrderLineID: "sol-2", WarehouseID: "wh-2", Quantity: 5},
		},
	})

	// Assert: 下書きとして保存される。
	if err != nil {
		t.Fatalf("出荷を作成できるはず: %v", err)
	}
	if len(store.createCalls) != 1 {
		t.Fatalf("Create が 1 回呼ばれるはず: got %d", len(store.createCalls))
	}
	call := store.createCalls[0]
	if call.tenantID != testTenantID || call.actorID != "wh-1" {
		t.Fatalf("テナントと操作者が違う: %+v", call)
	}
	if call.s.Status != StatusDraft {
		t.Fatalf("状態は draft のはず: got %q", call.s.Status)
	}
	if call.s.ShippedOn != "2027-01-10" {
		t.Fatalf("出荷日がそのまま入るはず: got %q", call.s.ShippedOn)
	}
	if call.s.CreatedBy != "wh-1" || call.s.ID == "" {
		t.Fatalf("ID と作成者が入るはず: %+v", call.s)
	}
	if len(call.s.Lines) != 2 || call.s.Lines[0].Quantity != 3 || call.s.Lines[1].Quantity != 5 {
		t.Fatalf("明細が入るはず: %+v", call.s.Lines)
	}
	if call.s.Lines[0].ID == "" || call.s.Lines[0].SalesOrderLineID != "sol-1" || call.s.Lines[0].WarehouseID != "wh-1" {
		t.Fatalf("明細に ID と受注明細・倉庫が入るはず: %+v", call.s.Lines[0])
	}

	// Assert: 詳細は保存後の内容(採番された出荷番号つき)を返す。
	if got.ShipmentNo != "SH-202701-0001" {
		t.Fatalf("保存後の出荷番号つきで返るはず: got %q", got.ShipmentNo)
	}
	if len(got.Lines) != 2 {
		t.Fatalf("詳細は明細つきで返るはず: %+v", got.Lines)
	}
}

func TestServiceCreateDefaultsShippedOnToTodayUTC(t *testing.T) {
	// Arrange
	ctx := context.Background()
	store := newFakeStore()
	svc := NewService(store)
	empty := ""

	// Act: 未指定。
	if _, err := svc.Create(ctx, adminActor("admin-1"), validCreateInput()); err != nil {
		t.Fatalf("出荷を作成できるはず: %v", err)
	}
	// Act: 空文字。
	in := validCreateInput()
	in.ShippedOn = &empty
	if _, err := svc.Create(ctx, adminActor("admin-1"), in); err != nil {
		t.Fatalf("出荷を作成できるはず: %v", err)
	}

	// Assert
	want := time.Now().UTC().Format("2006-01-02")
	for _, call := range store.createCalls {
		if call.s.ShippedOn != want {
			t.Fatalf("出荷日は今日(UTC)になるはず: got=%q want=%q", call.s.ShippedOn, want)
		}
	}
}

func TestServiceCreatePropagatesStoreErrors(t *testing.T) {
	// Arrange
	ctx := context.Background()
	store := newFakeStore()
	store.createErr = ErrInvalidTransition
	svc := NewService(store)

	// Act
	_, err := svc.Create(ctx, adminActor("admin-1"), validCreateInput())

	// Assert
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("Store のエラーをそのまま返すはず: got %v", err)
	}
}

func TestServiceUpdateRejectsNonDraftAndNotFound(t *testing.T) {
	// Arrange
	ctx := context.Background()
	store := newFakeStore()
	svc := NewService(store)
	seedShipment(store, Shipment{ID: "sh-shipped", Status: StatusShipped})

	// Act: 確定済みの出荷。
	_, err := svc.Update(ctx, adminActor("admin-1"), "sh-shipped", UpdateInput{Lines: validCreateInput().Lines})

	// Assert
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("確定済みの出荷は更新できないはず: got %v", err)
	}
	if len(store.updateCalls) != 0 {
		t.Fatal("遷移できないときは保存しないはず")
	}

	// Act: 存在しない出荷。
	_, err = svc.Update(ctx, adminActor("admin-1"), "missing", UpdateInput{Lines: validCreateInput().Lines})

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("存在しない出荷は ErrNotFound のはず: got %v", err)
	}
}

func TestServiceUpdateReplacesLinesAndPassesBefore(t *testing.T) {
	// Arrange
	ctx := context.Background()
	store := newFakeStore()
	svc := NewService(store)
	oldLine := Line{ID: "line-old", SalesOrderLineID: "sol-1", WarehouseID: "wh-1", Quantity: 1}
	seedShipment(store, Shipment{
		ID: "sh-1", ShipmentNo: "SH-202701-0001", SalesOrderID: "so-1",
		Status: StatusDraft, Lines: []Line{oldLine},
		CreatedAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
	})

	// Act
	got, err := svc.Update(ctx, warehouseActor("wh-1"), "sh-1", UpdateInput{Lines: []LineInput{
		{SalesOrderLineID: "sol-1", WarehouseID: "wh-1", Quantity: 4},
	}})

	// Assert: 明細が入れ替わり、更新日時が進む。
	if err != nil {
		t.Fatalf("出荷を更新できるはず: %v", err)
	}
	if len(store.updateCalls) != 1 {
		t.Fatalf("Update が 1 回呼ばれるはず: got %d", len(store.updateCalls))
	}
	call := store.updateCalls[0]
	if call.tenantID != testTenantID || call.actorID != "wh-1" {
		t.Fatalf("テナントと操作者が違う: %+v", call)
	}
	if len(call.before.Lines) != 1 || call.before.Lines[0].ID != "line-old" {
		t.Fatalf("変更前の明細が渡るはず: %+v", call.before.Lines)
	}
	if len(call.s.Lines) != 1 || call.s.Lines[0].Quantity != 4 || call.s.Lines[0].ID == "line-old" {
		t.Fatalf("明細が新しい内容に入れ替わるはず: %+v", call.s.Lines)
	}
	if !call.s.UpdatedAt.After(call.before.UpdatedAt) {
		t.Fatalf("更新日時が進むはず: got %v", call.s.UpdatedAt)
	}
	if len(got.Lines) != 1 || got.Lines[0].Quantity != 4 {
		t.Fatalf("更新後の詳細が返るはず: %+v", got.Lines)
	}
}

func TestServiceUpdateValidation(t *testing.T) {
	// Arrange
	ctx := context.Background()
	store := newFakeStore()
	svc := NewService(store)
	seedShipment(store, Shipment{ID: "sh-1", Status: StatusDraft})

	// Act: 明細が空。
	_, err := svc.Update(ctx, adminActor("admin-1"), "sh-1", UpdateInput{Lines: nil})

	// Assert
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "lines" || ve.Reason != "required" {
		t.Fatalf("明細が空なら ValidationError(lines, required) のはず: got %v", err)
	}
	if len(store.updateCalls) != 0 {
		t.Fatal("検証エラーのときは保存しないはず")
	}
}

func TestServiceShipRejectsNonDraftAndNotFound(t *testing.T) {
	// Arrange
	ctx := context.Background()
	store := newFakeStore()
	svc := NewService(store)
	seedShipment(store, Shipment{ID: "sh-shipped", Status: StatusShipped})

	// Act: 確定済みの出荷。
	_, err := svc.Ship(ctx, adminActor("admin-1"), "sh-shipped")

	// Assert
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("確定済みの出荷は再度確定できないはず: got %v", err)
	}
	if len(store.shipCalls) != 0 {
		t.Fatal("遷移できないときは確定しないはず")
	}

	// Act: 存在しない出荷。
	_, err = svc.Ship(ctx, adminActor("admin-1"), "missing")

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("存在しない出荷は ErrNotFound のはず: got %v", err)
	}
}

func TestServiceShipCallsStoreAndReturnsDetail(t *testing.T) {
	// Arrange
	ctx := context.Background()
	store := newFakeStore()
	svc := NewService(store)
	seedShipment(store, Shipment{ID: "sh-1", Status: StatusDraft})

	// Act
	got, err := svc.Ship(ctx, warehouseActor("wh-1"), "sh-1")

	// Assert
	if err != nil {
		t.Fatalf("出荷を確定できるはず: %v", err)
	}
	if len(store.shipCalls) != 1 {
		t.Fatalf("Ship が 1 回呼ばれるはず: got %d", len(store.shipCalls))
	}
	call := store.shipCalls[0]
	if call.tenantID != testTenantID || call.id != "sh-1" || call.actorID != "wh-1" {
		t.Fatalf("確定の引数が違う: %+v", call)
	}
	if got.Status != StatusShipped {
		t.Fatalf("確定後の詳細が返るはず: got %q", got.Status)
	}
}

func TestShipmentJSONTags(t *testing.T) {
	// Arrange: 明細の無い出荷(一覧の要素の形)。
	sh := Shipment{ID: "sh-1", ShipmentNo: "SH-202701-0001", Status: StatusDraft}

	// Act
	raw, err := json.Marshal(sh)

	// Assert: 明細は省略され、項目名は API のとおり。
	if err != nil {
		t.Fatalf("JSON にできない: %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("JSON を読めない: %v", err)
	}
	for _, key := range []string{
		"id", "shipment_no", "sales_order_id", "order_no", "customer_id", "customer_code", "customer_name",
		"shipped_on", "status", "created_by", "shipped_by", "shipped_at", "created_at", "updated_at",
	} {
		if _, ok := got[key]; !ok {
			t.Fatalf("JSON に %s が無い: %s", key, raw)
		}
	}
	if _, ok := got["lines"]; ok {
		t.Fatalf("明細が空なら lines は省略されるはず: %s", raw)
	}

	// Act: 明細つき。
	sh.Lines = []Line{{ID: "line-1", SalesOrderLineID: "sol-1", WarehouseID: "wh-1", ProductID: "p-1", Quantity: 2}}
	raw, err = json.Marshal(sh)

	// Assert
	if err != nil {
		t.Fatalf("JSON にできない: %v", err)
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatalf("JSON を読めない: %v", err)
	}
	lines, ok := got["lines"].([]any)
	if !ok || len(lines) != 1 {
		t.Fatalf("明細つきなら lines が入るはず: %s", raw)
	}
	line := lines[0].(map[string]any)
	for _, key := range []string{
		"id", "sales_order_line_id", "warehouse_id", "warehouse_code", "warehouse_name",
		"product_id", "product_code", "product_name", "unit", "quantity",
	} {
		if _, ok := line[key]; !ok {
			t.Fatalf("明細の JSON に %s が無い: %s", key, raw)
		}
	}
}

func TestServiceShipPropagatesInsufficientAllocation(t *testing.T) {
	// Arrange
	ctx := context.Background()
	store := newFakeStore()
	store.shipErr = platform.ErrInsufficientAllocation
	svc := NewService(store)
	seedShipment(store, Shipment{ID: "sh-1", Status: StatusDraft})

	// Act
	_, err := svc.Ship(ctx, adminActor("admin-1"), "sh-1")

	// Assert
	if !errors.Is(err, platform.ErrInsufficientAllocation) {
		t.Fatalf("引当不足は platform.ErrInsufficientAllocation を包むはず: got %v", err)
	}
}

func TestServiceListValidatesShippedOnRange(t *testing.T) {
	// Arrange
	ctx := context.Background()
	store := newFakeStore()
	svc := NewService(store)

	// Act: 正しい日付の範囲を渡す。
	_, _, err := svc.List(ctx, adminActor("admin-1"), ListFilter{ShippedOnFrom: "2027-01-01", ShippedOnTo: "2027-01-31"})

	// Assert: そのまま Store に渡る。
	if err != nil {
		t.Fatalf("一覧を取得できるはず: %v", err)
	}
	if store.listFilter.ShippedOnFrom != "2027-01-01" || store.listFilter.ShippedOnTo != "2027-01-31" {
		t.Fatalf("出荷日の範囲がそのまま渡るはず: %+v", store.listFilter)
	}

	// Act & Assert: 形式や実在しない日付は ValidationError。
	cases := []struct {
		filter ListFilter
		field  string
	}{
		{ListFilter{ShippedOnFrom: "2027/01/01"}, "shipped_on_from"},
		{ListFilter{ShippedOnFrom: "2027-02-30"}, "shipped_on_from"},
		{ListFilter{ShippedOnTo: "2027-1-5"}, "shipped_on_to"},
		{ListFilter{ShippedOnTo: "not-a-date"}, "shipped_on_to"},
	}
	for _, tc := range cases {
		_, _, err := svc.List(ctx, warehouseActor("wh-1"), tc.filter)
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Field != tc.field || ve.Reason != "invalid" {
			t.Fatalf("ValidationError(%s, invalid) のはず: got %v", tc.field, err)
		}
	}
}
