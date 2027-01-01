package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/platform"
)

const (
	testTenantID  = "11111111-1111-1111-1111-111111111111"
	otherTenantID = "22222222-2222-2222-2222-222222222222"
)

// newTestService は、メモリの保存先を使う Service を作る。
func newTestService() (*Service, *MemoryStore, *audit.MemoryStore) {
	auditStore := audit.NewMemoryStore()
	store := NewMemoryStore(auditStore)
	return NewService(store), store, auditStore
}

func actorWithRole(role string) platform.Actor {
	return platform.Actor{UserID: "user-" + role, TenantID: testTenantID, Role: role}
}

func adminActor() platform.Actor     { return actorWithRole(platform.RoleAdmin) }
func salesActor() platform.Actor     { return actorWithRole(platform.RoleSales) }
func warehouseActor() platform.Actor { return actorWithRole(platform.RoleWarehouse) }

// seedWarehouse はテスト用に倉庫を保存先へ直接入れる。
func seedWarehouse(t *testing.T, store *MemoryStore, id, code string, at time.Time) {
	t.Helper()
	store.warehouses[id] = Warehouse{
		ID: id, TenantID: testTenantID, Code: code, Name: "倉庫 " + code,
		Status: StatusActive, CreatedAt: at, UpdatedAt: at,
	}
	store.warehouseIDs = append(store.warehouseIDs, id)
}

func TestServiceWarehousePermissions(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedWarehouse(t, store, "w1", "WH-1", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))

	// Act & Assert: 全ロールが一覧と詳細を取得できる。
	for _, actor := range []platform.Actor{adminActor(), salesActor(), warehouseActor()} {
		if _, _, err := svc.ListWarehouses(ctx, actor, ListParams{}); err != nil {
			t.Fatalf("%s は倉庫一覧を取得できるはず: %v", actor.Role, err)
		}
		if _, err := svc.GetWarehouse(ctx, actor, "w1"); err != nil {
			t.Fatalf("%s は倉庫詳細を取得できるはず: %v", actor.Role, err)
		}
	}

	// Act & Assert: 作成は admin 以外拒否される。
	for _, actor := range []platform.Actor{salesActor(), warehouseActor()} {
		_, err := svc.CreateWarehouse(ctx, actor, CreateWarehouseInput{Code: "WH-2", Name: "第二"})
		if !errors.Is(err, platform.ErrForbidden) {
			t.Fatalf("%s は倉庫を作成できないはず: got %v", actor.Role, err)
		}
		_, err = svc.UpdateWarehouse(ctx, actor, "w1", UpdateWarehouseInput{})
		if !errors.Is(err, platform.ErrForbidden) {
			t.Fatalf("%s は倉庫を更新できないはず: got %v", actor.Role, err)
		}
	}
}

func TestServiceCreateWarehouseValidation(t *testing.T) {
	long := strings.Repeat("あ", 51)
	cases := []struct {
		name   string
		in     CreateWarehouseInput
		field  string
		reason string
	}{
		{name: "コードが空", in: CreateWarehouseInput{Code: "  ", Name: "第一"}, field: "code", reason: "required"},
		{name: "コードが長すぎる", in: CreateWarehouseInput{Code: long, Name: "第一"}, field: "code", reason: "too_long"},
		{name: "名前が空", in: CreateWarehouseInput{Code: "WH-1", Name: "  "}, field: "name", reason: "required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			ctx := context.Background()
			svc, _, auditStore := newTestService()

			// Act
			_, err := svc.CreateWarehouse(ctx, adminActor(), tc.in)

			// Assert
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("ValidationError が返るはず: got %v", err)
			}
			if ve.Field != tc.field || ve.Reason != tc.reason {
				t.Fatalf("項目と理由が違う: got=%+v want={%s %s}", ve, tc.field, tc.reason)
			}
			if len(auditStore.Entries()) != 0 {
				t.Fatal("検証エラーのときは監査ログを残さないはず")
			}
		})
	}
}

func TestServiceCreateWarehouseAndAuditLog(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, _, auditStore := newTestService()

	// Act
	got, err := svc.CreateWarehouse(ctx, adminActor(), CreateWarehouseInput{Code: " WH-1 ", Name: " 東京倉庫 "})

	// Assert: 前後の空白を除いて保存され、状態は active。
	if err != nil {
		t.Fatalf("倉庫を登録できない: %v", err)
	}
	if got.ID == "" || got.Code != "WH-1" || got.Name != "東京倉庫" || got.Status != StatusActive {
		t.Fatalf("登録した倉庫が違う: %+v", got)
	}
	if got.TenantID != testTenantID {
		t.Fatalf("テナントは操作者のテナントになるはず: got %q", got.TenantID)
	}

	// Assert: 監査ログに warehouse.created が残る。
	entries := auditStore.Entries()
	if len(entries) != 1 {
		t.Fatalf("監査ログが 1 件残るはず: got %d", len(entries))
	}
	e := entries[0]
	if e.Action != audit.ActionWarehouseCreated || e.ActorID != adminActor().UserID ||
		e.EntityType != audit.EntityWarehouse || e.EntityID != got.ID || e.TenantID != testTenantID {
		t.Fatalf("監査ログの項目が違う: %+v", e)
	}
	var after map[string]any
	if err := json.Unmarshal(e.After, &after); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	if after["code"] != "WH-1" || after["name"] != "東京倉庫" || after["status"] != "active" {
		t.Fatalf("after が違う: %+v", after)
	}

	// Act: 同じコードで登録する。
	_, err = svc.CreateWarehouse(ctx, adminActor(), CreateWarehouseInput{Code: "WH-1", Name: "重複"})

	// Assert
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("同じコードは ErrConflict のはず: got %v", err)
	}
}

func TestServiceUpdateWarehouseRecordsBeforeAfterAndNoChangeWritesNothing(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, _, auditStore := newTestService()
	created, err := svc.CreateWarehouse(ctx, adminActor(), CreateWarehouseInput{Code: "WH-1", Name: "変更前"})
	if err != nil {
		t.Fatalf("倉庫を登録できない: %v", err)
	}
	baseline := len(auditStore.Entries())
	newName := "変更後"
	disabled := StatusDisabled

	// Act: 名前と状態を変える。
	got, err := svc.UpdateWarehouse(ctx, adminActor(), created.ID, UpdateWarehouseInput{Name: &newName, Status: &disabled})

	// Assert
	if err != nil {
		t.Fatalf("倉庫を更新できない: %v", err)
	}
	if got.Name != "変更後" || got.Status != StatusDisabled {
		t.Fatalf("更新後の倉庫が違う: %+v", got)
	}
	if !got.UpdatedAt.After(created.UpdatedAt) {
		t.Fatalf("UpdatedAt が更新されるはず: got %v", got.UpdatedAt)
	}
	entries := auditStore.Entries()
	if len(entries) != baseline+1 {
		t.Fatalf("監査ログが 1 件増えるはず: got %d", len(entries)-baseline)
	}
	e := entries[baseline]
	if e.Action != audit.ActionWarehouseUpdated || e.EntityType != audit.EntityWarehouse || e.EntityID != created.ID {
		t.Fatalf("監査ログの項目が違う: %+v", e)
	}
	var before, after map[string]any
	if err := json.Unmarshal(e.Before, &before); err != nil {
		t.Fatalf("before が JSON でない: %v", err)
	}
	if err := json.Unmarshal(e.After, &after); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	if before["name"] != "変更前" || before["status"] != "active" {
		t.Fatalf("before が違う: %+v", before)
	}
	if after["name"] != "変更後" || after["status"] != "disabled" {
		t.Fatalf("after が違う: %+v", after)
	}

	// Act: 同じ内容で更新する。
	sameName := "変更後"
	sameStatus := StatusDisabled
	gotAgain, err := svc.UpdateWarehouse(ctx, adminActor(), created.ID, UpdateWarehouseInput{Name: &sameName, Status: &sameStatus})

	// Assert: 何も書かず現在の倉庫を返す。
	if err != nil {
		t.Fatalf("変更なしの更新は成功するはず: %v", err)
	}
	if gotAgain != got {
		t.Fatalf("変更前の倉庫がそのまま返るはず: got=%+v want=%+v", gotAgain, got)
	}
	if len(auditStore.Entries()) != baseline+1 {
		t.Fatal("変更がなければ監査ログを残さないはず")
	}
}

func TestServiceUpdateWarehouseValidationAndNotFound(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, _, _ := newTestService()
	created, err := svc.CreateWarehouse(ctx, adminActor(), CreateWarehouseInput{Code: "WH-1", Name: "倉庫"})
	if err != nil {
		t.Fatalf("倉庫を登録できない: %v", err)
	}

	// Act & Assert: 入力の誤り。
	empty := "  "
	var ve *ValidationError
	_, err = svc.UpdateWarehouse(ctx, adminActor(), created.ID, UpdateWarehouseInput{Name: &empty})
	if !errors.As(err, &ve) || ve.Field != "name" || ve.Reason != "required" {
		t.Fatalf("名前が空は ValidationError(name, required) のはず: got %v", err)
	}
	badStatus := Status("deleted")
	_, err = svc.UpdateWarehouse(ctx, adminActor(), created.ID, UpdateWarehouseInput{Status: &badStatus})
	if !errors.As(err, &ve) || ve.Field != "status" || ve.Reason != "invalid" {
		t.Fatalf("未定義の状態は ValidationError(status, invalid) のはず: got %v", err)
	}

	// Act & Assert: 存在しない ID は ErrNotFound。
	_, err = svc.UpdateWarehouse(ctx, adminActor(), "missing", UpdateWarehouseInput{Name: &empty})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("存在しない倉庫は ErrNotFound のはず: got %v", err)
	}
}

func TestServiceReceiveGoodsPermissions(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, _, _ := newTestService()
	in := ReceiveInput{WarehouseID: "w1", ProductID: "p1", Quantity: 1, ReceivedOn: "2027-01-05"}

	// Act & Assert: sales は拒否される。
	if _, err := svc.ReceiveGoods(ctx, salesActor(), in); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("sales は入荷できないはず: got %v", err)
	}
	// Act & Assert: admin と warehouse は登録できる。
	for _, actor := range []platform.Actor{adminActor(), warehouseActor()} {
		if _, err := svc.ReceiveGoods(ctx, actor, in); err != nil {
			t.Fatalf("%s は入荷できるはず: %v", actor.Role, err)
		}
	}
}

func TestServiceReceiveGoodsValidation(t *testing.T) {
	longNote := strings.Repeat("あ", 501)
	cases := []struct {
		name   string
		in     ReceiveInput
		field  string
		reason string
	}{
		{name: "倉庫が空", in: ReceiveInput{WarehouseID: "", ProductID: "p1", Quantity: 1, ReceivedOn: "2027-01-05"}, field: "warehouse_id", reason: "required"},
		{name: "商品が空", in: ReceiveInput{WarehouseID: "w1", ProductID: "", Quantity: 1, ReceivedOn: "2027-01-05"}, field: "product_id", reason: "required"},
		{name: "数量が 0", in: ReceiveInput{WarehouseID: "w1", ProductID: "p1", Quantity: 0, ReceivedOn: "2027-01-05"}, field: "quantity", reason: "out_of_range"},
		{name: "数量が負", in: ReceiveInput{WarehouseID: "w1", ProductID: "p1", Quantity: -3, ReceivedOn: "2027-01-05"}, field: "quantity", reason: "out_of_range"},
		{name: "入荷日が実在しない", in: ReceiveInput{WarehouseID: "w1", ProductID: "p1", Quantity: 1, ReceivedOn: "2027-02-30"}, field: "received_on", reason: "invalid"},
		{name: "入荷日の形式が違う", in: ReceiveInput{WarehouseID: "w1", ProductID: "p1", Quantity: 1, ReceivedOn: "2027/01/05"}, field: "received_on", reason: "invalid"},
		{name: "入荷日が空", in: ReceiveInput{WarehouseID: "w1", ProductID: "p1", Quantity: 1, ReceivedOn: ""}, field: "received_on", reason: "invalid"},
		{name: "備考が長すぎる", in: ReceiveInput{WarehouseID: "w1", ProductID: "p1", Quantity: 1, ReceivedOn: "2027-01-05", Note: longNote}, field: "note", reason: "too_long"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			ctx := context.Background()
			svc, _, auditStore := newTestService()

			// Act
			_, err := svc.ReceiveGoods(ctx, warehouseActor(), tc.in)

			// Assert
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("ValidationError が返るはず: got %v", err)
			}
			if ve.Field != tc.field || ve.Reason != tc.reason {
				t.Fatalf("項目と理由が違う: got=%+v want={%s %s}", ve, tc.field, tc.reason)
			}
			if len(auditStore.Entries()) != 0 {
				t.Fatal("検証エラーのときは監査ログを残さないはず")
			}
		})
	}
}

func TestServiceReceiveGoodsIncreasesOnHandAndRecordsAudit(t *testing.T) {
	// Arrange: 実在庫 5、引当済 2 の在庫行。
	ctx := context.Background()
	svc, store, auditStore := newTestService()
	store.SeedStock(SeedStock{
		ID: "stock-1", TenantID: testTenantID, WarehouseID: "w1", WarehouseCode: "WH-1", WarehouseName: "東京",
		ProductID: "p1", ProductCode: "P-1", ProductName: "ボルト", Unit: "個",
		OnHand: 5, Allocated: 2, CreatedAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
	})

	// Act: 3 個入荷する。
	got, err := svc.ReceiveGoods(ctx, warehouseActor(), ReceiveInput{
		WarehouseID: "w1", ProductID: "p1", Quantity: 3, ReceivedOn: "2027-01-05", Note: " 仕入先 A ",
	})

	// Assert: 入荷の記録が作られる。
	if err != nil {
		t.Fatalf("入荷できない: %v", err)
	}
	if got.ID == "" || got.TenantID != testTenantID || got.Quantity != 3 || got.ReceivedOn != "2027-01-05" ||
		got.Note != "仕入先 A" || got.CreatedBy != warehouseActor().UserID {
		t.Fatalf("入荷の記録が違う: %+v", got)
	}

	// Assert: 実在庫が 8、利用可能在庫が 6 になる。
	detail, err := svc.GetStock(ctx, salesActor(), "w1", "p1")
	if err != nil {
		t.Fatalf("在庫を取得できない: %v", err)
	}
	if detail.OnHand != 8 || detail.Allocated != 2 || detail.Available != 6 {
		t.Fatalf("在庫の数量が違う: %+v", detail.Stock)
	}

	// Assert: 監査ログに stock.received と before / after が残る。
	entries := auditStore.Entries()
	if len(entries) != 1 {
		t.Fatalf("監査ログが 1 件残るはず: got %d", len(entries))
	}
	e := entries[0]
	if e.Action != audit.ActionStockReceived || e.ActorID != warehouseActor().UserID ||
		e.EntityType != audit.EntityStock || e.EntityID != "stock-1" || e.TenantID != testTenantID {
		t.Fatalf("監査ログの項目が違う: %+v", e)
	}
	var before, after map[string]any
	if err := json.Unmarshal(e.Before, &before); err != nil {
		t.Fatalf("before が JSON でない: %v", err)
	}
	if err := json.Unmarshal(e.After, &after); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	if before["warehouse_id"] != "w1" || before["product_id"] != "p1" || before["on_hand"] != float64(5) || before["allocated"] != float64(2) {
		t.Fatalf("before が違う: %+v", before)
	}
	if after["on_hand"] != float64(8) || after["allocated"] != float64(2) {
		t.Fatalf("after が違う: %+v", after)
	}
}

func TestServiceReceiveGoodsCreatesStockRowWhenMissing(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedWarehouse(t, store, "w1", "WH-1", time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))

	// Act: 在庫行が無い状態で入荷する。
	if _, err := svc.ReceiveGoods(ctx, adminActor(), ReceiveInput{
		WarehouseID: "w1", ProductID: "p1", Quantity: 4, ReceivedOn: "2027-01-05",
	}); err != nil {
		t.Fatalf("入荷できない: %v", err)
	}

	// Assert: 在庫行が作られ、実在庫が 4 になる。
	detail, err := svc.GetStock(ctx, adminActor(), "w1", "p1")
	if err != nil {
		t.Fatalf("在庫を取得できない: %v", err)
	}
	if detail.OnHand != 4 || detail.Allocated != 0 || detail.Available != 4 {
		t.Fatalf("在庫の数量が違う: %+v", detail.Stock)
	}
}

func TestServiceAdjustStockPermissions(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, _, _ := newTestService()
	in := AdjustInput{WarehouseID: "w1", ProductID: "p1", OnHandAfter: 3, Reason: "棚卸"}

	// Act & Assert
	if _, err := svc.AdjustStock(ctx, salesActor(), in); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("sales は棚卸調整できないはず: got %v", err)
	}
}

func TestServiceAdjustStockValidation(t *testing.T) {
	longReason := strings.Repeat("あ", 501)
	cases := []struct {
		name   string
		in     AdjustInput
		field  string
		reason string
	}{
		{name: "倉庫が空", in: AdjustInput{WarehouseID: "", ProductID: "p1", OnHandAfter: 1, Reason: "棚卸"}, field: "warehouse_id", reason: "required"},
		{name: "商品が空", in: AdjustInput{WarehouseID: "w1", ProductID: "", OnHandAfter: 1, Reason: "棚卸"}, field: "product_id", reason: "required"},
		{name: "調整後が負", in: AdjustInput{WarehouseID: "w1", ProductID: "p1", OnHandAfter: -1, Reason: "棚卸"}, field: "on_hand_after", reason: "out_of_range"},
		{name: "理由が空", in: AdjustInput{WarehouseID: "w1", ProductID: "p1", OnHandAfter: 1, Reason: "  "}, field: "reason", reason: "required"},
		{name: "理由が長すぎる", in: AdjustInput{WarehouseID: "w1", ProductID: "p1", OnHandAfter: 1, Reason: longReason}, field: "reason", reason: "too_long"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			ctx := context.Background()
			svc, _, auditStore := newTestService()

			// Act
			_, err := svc.AdjustStock(ctx, adminActor(), tc.in)

			// Assert
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("ValidationError が返るはず: got %v", err)
			}
			if ve.Field != tc.field || ve.Reason != tc.reason {
				t.Fatalf("項目と理由が違う: got=%+v want={%s %s}", ve, tc.field, tc.reason)
			}
			if len(auditStore.Entries()) != 0 {
				t.Fatal("検証エラーのときは監査ログを残さないはず")
			}
		})
	}
}

func TestServiceAdjustStockReplacesOnHandAndRejectsBelowAllocated(t *testing.T) {
	// Arrange: 実在庫 10、引当済 4 の在庫行。
	ctx := context.Background()
	svc, store, auditStore := newTestService()
	store.SeedStock(SeedStock{
		ID: "stock-1", TenantID: testTenantID, WarehouseID: "w1", ProductID: "p1",
		OnHand: 10, Allocated: 4, CreatedAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
	})

	// Act: 6 に調整する。
	got, err := svc.AdjustStock(ctx, warehouseActor(), AdjustInput{
		WarehouseID: "w1", ProductID: "p1", OnHandAfter: 6, Reason: "棚卸で 6 個",
	})

	// Assert: on_hand_before と on_hand_after が入り、実在庫が置き換わる。
	if err != nil {
		t.Fatalf("棚卸調整できない: %v", err)
	}
	if got.OnHandBefore != 10 || got.OnHandAfter != 6 || got.Reason != "棚卸で 6 個" || got.CreatedBy != warehouseActor().UserID {
		t.Fatalf("棚卸調整の記録が違う: %+v", got)
	}
	detail, err := svcGetStock(t, ctx, svc, "w1", "p1")
	if err != nil {
		t.Fatalf("在庫を取得できない: %v", err)
	}
	if detail.OnHand != 6 || detail.Allocated != 4 || detail.Available != 2 {
		t.Fatalf("在庫の数量が違う: %+v", detail.Stock)
	}

	// Assert: 監査ログに stock.adjusted と before / after が残る。
	entries := auditStore.Entries()
	if len(entries) != 1 {
		t.Fatalf("監査ログが 1 件残るはず: got %d", len(entries))
	}
	e := entries[0]
	if e.Action != audit.ActionStockAdjusted || e.EntityType != audit.EntityStock || e.EntityID != "stock-1" ||
		e.ActorID != warehouseActor().UserID {
		t.Fatalf("監査ログの項目が違う: %+v", e)
	}
	var before, after map[string]any
	if err := json.Unmarshal(e.Before, &before); err != nil {
		t.Fatalf("before が JSON でない: %v", err)
	}
	if err := json.Unmarshal(e.After, &after); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	if before["on_hand"] != float64(10) || after["on_hand"] != float64(6) || after["allocated"] != float64(4) {
		t.Fatalf("before / after が違う: before=%v after=%v", before, after)
	}

	// Act: 引当済の 4 未満の 3 に調整する。
	_, err = svc.AdjustStock(ctx, warehouseActor(), AdjustInput{
		WarehouseID: "w1", ProductID: "p1", OnHandAfter: 3, Reason: "減らしすぎ",
	})

	// Assert: 拒否され、在庫と監査ログは変わらない。
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Field != "on_hand_after" || ve.Reason != "insufficient" {
		t.Fatalf("引当済未満は ValidationError(on_hand_after, insufficient) のはず: got %v", err)
	}
	detail, err = svc.GetStock(ctx, warehouseActor(), "w1", "p1")
	if err != nil {
		t.Fatalf("在庫を取得できない: %v", err)
	}
	if detail.OnHand != 6 {
		t.Fatalf("拒否された調整で在庫が変わるはずがない: got %d", detail.OnHand)
	}
	if len(auditStore.Entries()) != 1 {
		t.Fatal("拒否された調整は監査ログを残さないはず")
	}
}

func TestServiceAdjustStockMissingStockIsNotFound(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, _, _ := newTestService()

	// Act
	_, err := svc.AdjustStock(ctx, adminActor(), AdjustInput{
		WarehouseID: "w1", ProductID: "p1", OnHandAfter: 0, Reason: "棚卸",
	})

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("在庫行が無ければ ErrNotFound のはず: got %v", err)
	}
}

func TestServiceGetStockOtherTenantIsNotFound(t *testing.T) {
	// Arrange: 別テナントの在庫行。
	ctx := context.Background()
	svc, store, _ := newTestService()
	store.SeedStock(SeedStock{
		ID: "stock-other", TenantID: otherTenantID, WarehouseID: "w1", ProductID: "p1",
		OnHand: 5, CreatedAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
	})

	// Act
	_, err := svc.GetStock(ctx, adminActor(), "w1", "p1")

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの在庫は ErrNotFound のはず: got %v", err)
	}
}

func TestServiceGetStockWithAllocations(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	store.SeedStock(SeedStock{
		ID: "stock-1", TenantID: testTenantID, WarehouseID: "w1", WarehouseCode: "WH-1", WarehouseName: "東京",
		ProductID: "p1", ProductCode: "P-1", ProductName: "ボルト", Unit: "個",
		OnHand: 10, Allocated: 5, CreatedAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
	})
	t1 := time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC)
	t2 := time.Date(2027, 1, 3, 0, 0, 0, 0, time.UTC)
	store.SeedAllocation(SeedAllocation{
		TenantID: testTenantID, WarehouseID: "w1", ProductID: "p1",
		View: AllocationView{ID: "a2", SalesOrderID: "so2", OrderNo: "SO-202701-0002", Quantity: 3, CreatedAt: t2},
	})
	store.SeedAllocation(SeedAllocation{
		TenantID: testTenantID, WarehouseID: "w1", ProductID: "p1",
		View: AllocationView{ID: "a1", SalesOrderID: "so1", OrderNo: "SO-202701-0001", Quantity: 2, CreatedAt: t1},
	})
	store.SeedAllocation(SeedAllocation{
		TenantID: otherTenantID, WarehouseID: "w1", ProductID: "p1",
		View: AllocationView{ID: "other", SalesOrderID: "so3", OrderNo: "SO-202701-0003", Quantity: 1, CreatedAt: t1},
	})

	// Act
	got, err := svc.GetStock(ctx, salesActor(), "w1", "p1")

	// Assert: 引当は作成日時の昇順で、テナントの分だけ返る。
	if err != nil {
		t.Fatalf("在庫詳細を取得できない: %v", err)
	}
	if got.OnHand != 10 || got.Allocated != 5 || got.Available != 5 {
		t.Fatalf("在庫の数量が違う: %+v", got.Stock)
	}
	if got.WarehouseCode != "WH-1" || got.ProductName != "ボルト" || got.Unit != "個" {
		t.Fatalf("倉庫・商品の情報が違う: %+v", got.Stock)
	}
	if len(got.Allocations) != 2 {
		t.Fatalf("引当が 2 件返るはず: got %+v", got.Allocations)
	}
	if got.Allocations[0].ID != "a1" || got.Allocations[1].ID != "a2" {
		t.Fatalf("引当の並び順が違う: %+v", got.Allocations)
	}
	if got.Allocations[0].OrderNo != "SO-202701-0001" || got.Allocations[0].Quantity != 2 {
		t.Fatalf("引当の内容が違う: %+v", got.Allocations[0])
	}
}

func TestServiceListStocksFiltersOrdersAndPaginates(t *testing.T) {
	// Arrange: 倉庫コード・商品コードの違う在庫を 5 行。
	ctx := context.Background()
	svc, store, _ := newTestService()
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	seeds := []SeedStock{
		{ID: "s1", TenantID: testTenantID, WarehouseID: "w1", WarehouseCode: "WH-1", ProductID: "p1", ProductCode: "P-1", OnHand: 10, Allocated: 0, CreatedAt: base},
		{ID: "s2", TenantID: testTenantID, WarehouseID: "w1", WarehouseCode: "WH-1", ProductID: "p2", ProductCode: "P-2", OnHand: 2, Allocated: 1, CreatedAt: base},
		{ID: "s3", TenantID: testTenantID, WarehouseID: "w2", WarehouseCode: "WH-2", ProductID: "p1", ProductCode: "P-1", OnHand: 5, Allocated: 0, CreatedAt: base},
		{ID: "s4", TenantID: testTenantID, WarehouseID: "w2", WarehouseCode: "WH-2", ProductID: "p2", ProductCode: "P-2", OnHand: 8, Allocated: 7, CreatedAt: base},
		{ID: "s5", TenantID: otherTenantID, WarehouseID: "w1", WarehouseCode: "WH-1", ProductID: "p1", ProductCode: "P-1", OnHand: 99, CreatedAt: base},
	}
	for _, s := range seeds {
		store.SeedStock(s)
	}

	// Act: 1 ページ目(limit 2)。
	first, cursor, err := svc.ListStocks(ctx, salesActor(), StockFilter{Limit: 2})

	// Assert: 倉庫コード ASC、商品コード ASC で返り、他テナントは含まない。
	if err != nil {
		t.Fatalf("在庫一覧を取得できない: %v", err)
	}
	if len(first) != 2 || first[0].WarehouseID != "w1" || first[0].ProductID != "p1" ||
		first[1].WarehouseID != "w1" || first[1].ProductID != "p2" {
		t.Fatalf("1 ページ目が違う: %+v", first)
	}
	if first[1].Available != 1 {
		t.Fatalf("利用可能在庫は on_hand - allocated のはず: got %d", first[1].Available)
	}
	if cursor != "s2" {
		t.Fatalf("nextCursor は末尾の在庫の ID のはず: got %q", cursor)
	}

	// Act: 2 ページ目。
	second, cursor, err := svc.ListStocks(ctx, salesActor(), StockFilter{Limit: 2, Cursor: cursor})

	// Assert
	if err != nil {
		t.Fatalf("2 ページ目を取得できない: %v", err)
	}
	if len(second) != 2 || second[0].WarehouseID != "w2" || second[0].ProductID != "p1" ||
		second[1].WarehouseID != "w2" || second[1].ProductID != "p2" {
		t.Fatalf("2 ページ目が違う: %+v", second)
	}
	if cursor != "" {
		t.Fatalf("最後のページは nextCursor が空のはず: got %q", cursor)
	}

	// Act: 倉庫で絞る。
	byWarehouse, _, err := svc.ListStocks(ctx, salesActor(), StockFilter{WarehouseID: "w2"})

	// Assert
	if err != nil {
		t.Fatalf("倉庫で絞れない: %v", err)
	}
	if len(byWarehouse) != 2 {
		t.Fatalf("倉庫 w2 の在庫は 2 件のはず: got %d", len(byWarehouse))
	}

	// Act: 商品で絞る。
	byProduct, _, err := svc.ListStocks(ctx, salesActor(), StockFilter{ProductID: "p1"})

	// Assert
	if err != nil {
		t.Fatalf("商品で絞れない: %v", err)
	}
	if len(byProduct) != 2 {
		t.Fatalf("商品 p1 の在庫は 2 件のはず: got %d", len(byProduct))
	}

	// Act: 利用可能在庫が 2 未満で絞る(available < 2)。
	lt := int64(2)
	low, _, err := svc.ListStocks(ctx, salesActor(), StockFilter{AvailableLt: &lt})

	// Assert: s2(available 1) と s4(available 1) だけ。
	if err != nil {
		t.Fatalf("利用可能在庫で絞れない: %v", err)
	}
	if len(low) != 2 || low[0].ProductID != "p2" || low[1].ProductID != "p2" {
		t.Fatalf("利用可能在庫で絞った結果が違う: %+v", low)
	}

	// Act: 存在しないカーソル。
	_, _, err = svc.ListStocks(ctx, salesActor(), StockFilter{Cursor: "missing"})

	// Assert
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("存在しないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}

func TestServiceListGoodsReceiptsAndAdjustmentsFilterAndPaginate(t *testing.T) {
	// Arrange: 入荷 3 件、棚卸調整 2 件を時系列で作る。
	ctx := context.Background()
	svc, store, _ := newTestService()
	store.SeedStock(SeedStock{ID: "stock-1", TenantID: testTenantID, WarehouseID: "w1", ProductID: "p1", OnHand: 0})
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

	receiptIDs := make([]string, 0, 3)
	for i := 0; i < 3; i++ {
		store.receipts = append(store.receipts, GoodsReceipt{
			ID: "r" + string(rune('1'+i)), TenantID: testTenantID,
			WarehouseID: "w1", ProductID: "p1", Quantity: 1, ReceivedOn: "2027-01-05",
			CreatedAt: base.Add(time.Duration(i) * time.Minute),
		})
		receiptIDs = append(receiptIDs, "r"+string(rune('1'+i)))
	}
	// 別の倉庫・別テナントの入荷は絞り込みで除かれる。
	store.receipts = append(store.receipts,
		GoodsReceipt{ID: "r-other-wh", TenantID: testTenantID, WarehouseID: "w2", ProductID: "p1", Quantity: 1, CreatedAt: base.Add(time.Hour)},
		GoodsReceipt{ID: "r-other-tenant", TenantID: otherTenantID, WarehouseID: "w1", ProductID: "p1", Quantity: 1, CreatedAt: base.Add(time.Hour)},
	)
	store.adjustments = append(store.adjustments,
		StockAdjustment{ID: "a1", TenantID: testTenantID, WarehouseID: "w1", ProductID: "p1", OnHandBefore: 1, OnHandAfter: 2, Reason: "1", CreatedAt: base},
		StockAdjustment{ID: "a2", TenantID: testTenantID, WarehouseID: "w1", ProductID: "p1", OnHandBefore: 2, OnHandAfter: 3, Reason: "2", CreatedAt: base.Add(time.Minute)},
	)

	// Act: 入荷の 1 ページ目(limit 2)。
	first, cursor, err := svc.ListGoodsReceipts(ctx, salesActor(), ReceiptFilter{WarehouseID: "w1", Limit: 2})

	// Assert: 新しい順(created_at DESC)で返る。
	if err != nil {
		t.Fatalf("入荷一覧を取得できない: %v", err)
	}
	if len(first) != 2 || first[0].ID != receiptIDs[2] || first[1].ID != receiptIDs[1] {
		t.Fatalf("1 ページ目が違う: %+v", first)
	}
	if cursor != receiptIDs[1] {
		t.Fatalf("nextCursor は末尾の ID のはず: got %q", cursor)
	}

	// Act: 2 ページ目。
	second, cursor, err := svc.ListGoodsReceipts(ctx, salesActor(), ReceiptFilter{WarehouseID: "w1", Limit: 2, Cursor: cursor})

	// Assert
	if err != nil {
		t.Fatalf("2 ページ目を取得できない: %v", err)
	}
	if len(second) != 1 || second[0].ID != receiptIDs[0] || cursor != "" {
		t.Fatalf("2 ページ目が違う: %+v cursor=%q", second, cursor)
	}

	// Act: 棚卸調整の一覧。
	adjustments, _, err := svc.ListStockAdjustments(ctx, salesActor(), ReceiptFilter{ProductID: "p1"})

	// Assert: 新しい順で 2 件。
	if err != nil {
		t.Fatalf("棚卸調整一覧を取得できない: %v", err)
	}
	if len(adjustments) != 2 || adjustments[0].ID != "a2" || adjustments[1].ID != "a1" {
		t.Fatalf("棚卸調整の並びが違う: %+v", adjustments)
	}

	// Act: 存在しないカーソル。
	_, _, err = svc.ListGoodsReceipts(ctx, salesActor(), ReceiptFilter{Cursor: "missing"})

	// Assert
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("存在しないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}

// svcGetStock は在庫詳細を取るテスト用の補助。
func svcGetStock(t *testing.T, ctx context.Context, svc *Service, warehouseID, productID string) (StockDetail, error) {
	t.Helper()
	return svc.GetStock(ctx, adminActor(), warehouseID, productID)
}
