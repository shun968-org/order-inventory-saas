package product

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

// seedProduct はテスト用に商品を保存先へ直接入れる。
func seedProduct(t *testing.T, store *MemoryStore, p Product) Product {
	t.Helper()
	if p.TenantID == "" {
		p.TenantID = testTenantID
	}
	if p.Unit == "" {
		p.Unit = "個"
	}
	if p.TaxRate == 0 {
		p.TaxRate = 10
	}
	if p.Status == "" {
		p.Status = StatusActive
	}
	if p.CreatedAt.IsZero() {
		p.CreatedAt = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
		p.UpdatedAt = p.CreatedAt
	}
	if err := store.Create(context.Background(), p.TenantID, p, audit.Entry{}); err != nil {
		t.Fatalf("テスト用商品を作成できない: %v", err)
	}
	return p
}

func actorWithRole(role string) platform.Actor {
	return platform.Actor{UserID: "actor-1", TenantID: testTenantID, Role: role}
}

func adminActor() platform.Actor {
	return actorWithRole(platform.RoleAdmin)
}

func TestServiceListAndGetAllowAllRoles(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seeded := seedProduct(t, store, Product{ID: "p1", Code: "SKU-001", Name: "商品 A", ListPrice: 1000})

	// Act & Assert: すべてのロールが一覧と詳細を取得できる。
	for _, role := range []string{platform.RoleAdmin, platform.RoleSales, platform.RoleWarehouse} {
		items, _, err := svc.List(ctx, actorWithRole(role), ListParams{})
		if err != nil {
			t.Fatalf("%s は一覧を取得できるはず: %v", role, err)
		}
		if len(items) != 1 || items[0].ID != seeded.ID {
			t.Fatalf("%s の一覧が違う: %+v", role, items)
		}
		got, err := svc.Get(ctx, actorWithRole(role), seeded.ID)
		if err != nil {
			t.Fatalf("%s は詳細を取得できるはず: %v", role, err)
		}
		if got.ID != seeded.ID {
			t.Fatalf("%s の詳細が違う: %+v", role, got)
		}
	}
}

func TestServiceGetOtherTenantIsNotFound(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedProduct(t, store, Product{ID: "other", TenantID: otherTenantID, Code: "SKU-001", Name: "別テナント"})

	// Act
	_, err := svc.Get(ctx, adminActor(), "other")

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの商品は ErrNotFound のはず: got %v", err)
	}
	if !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("platform.ErrNotFound を包むはず: got %v", err)
	}
}

func TestServiceListExcludesOtherTenant(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedProduct(t, store, Product{ID: "mine", Code: "A", Name: "自テナント"})
	seedProduct(t, store, Product{ID: "other", TenantID: otherTenantID, Code: "B", Name: "別テナント"})

	// Act
	items, _, err := svc.List(ctx, adminActor(), ListParams{})

	// Assert
	if err != nil {
		t.Fatalf("一覧を取得できない: %v", err)
	}
	if len(items) != 1 || items[0].ID != "mine" {
		t.Fatalf("自テナントの商品だけが返るはず: %+v", items)
	}
}

func TestServiceCreateAllowsOnlyAdmin(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, _, auditStore := newTestService()
	in := CreateInput{Code: "SKU-001", Name: "商品", Unit: "個", ListPrice: 1000, TaxRate: 10}

	// Act & Assert: admin 以外は拒否される。
	for _, role := range []string{platform.RoleSales, platform.RoleWarehouse} {
		_, err := svc.Create(ctx, actorWithRole(role), in)
		if !errors.Is(err, platform.ErrForbidden) {
			t.Fatalf("%s は商品を登録できないはず: got %v", role, err)
		}
	}
	if len(auditStore.Entries()) != 0 {
		t.Fatal("拒否されたときは監査ログを残さないはず")
	}
}

func TestServiceCreateValidation(t *testing.T) {
	cases := []struct {
		name   string
		in     CreateInput
		field  string
		reason string
	}{
		{
			name:   "コードが空",
			in:     CreateInput{Code: "  ", Name: "商品", Unit: "個", ListPrice: 1000, TaxRate: 10},
			field:  "code",
			reason: "required",
		},
		{
			name:   "コードが 65 文字",
			in:     CreateInput{Code: strings.Repeat("a", 65), Name: "商品", Unit: "個", ListPrice: 1000, TaxRate: 10},
			field:  "code",
			reason: "too_long",
		},
		{
			name:   "名前が空",
			in:     CreateInput{Code: "SKU-001", Name: "  ", Unit: "個", ListPrice: 1000, TaxRate: 10},
			field:  "name",
			reason: "required",
		},
		{
			name:   "単位が空",
			in:     CreateInput{Code: "SKU-001", Name: "商品", Unit: "  ", ListPrice: 1000, TaxRate: 10},
			field:  "unit",
			reason: "required",
		},
		{
			name:   "標準単価が負",
			in:     CreateInput{Code: "SKU-001", Name: "商品", Unit: "個", ListPrice: -1, TaxRate: 10},
			field:  "list_price",
			reason: "out_of_range",
		},
		{
			name:   "税率が 10 でも 8 でもない",
			in:     CreateInput{Code: "SKU-001", Name: "商品", Unit: "個", ListPrice: 1000, TaxRate: 5},
			field:  "tax_rate",
			reason: "invalid",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			ctx := context.Background()
			svc, _, auditStore := newTestService()

			// Act
			_, err := svc.Create(ctx, adminActor(), tc.in)

			// Assert
			if !errors.Is(err, ErrValidation) {
				t.Fatalf("入力の誤りは ErrValidation のはず: got %v", err)
			}
			var ve *platform.ValidationError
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

func TestServiceCreateSucceedsAndRecordsAudit(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, auditStore := newTestService()

	// Act
	got, err := svc.Create(ctx, adminActor(), CreateInput{
		Code:      "  SKU-001 ",
		Name:      " 商品 A ",
		Unit:      " 個 ",
		ListPrice: 1500,
		TaxRate:   8,
	})

	// Assert: 商品が作られ、項目がそろう。
	if err != nil {
		t.Fatalf("商品を登録できない: %v", err)
	}
	if got.ID == "" {
		t.Fatal("ID が採番されるはず")
	}
	if got.TenantID != testTenantID {
		t.Fatalf("テナントは操作者のテナントになるはず: got %q", got.TenantID)
	}
	if got.Code != "SKU-001" || got.Name != "商品 A" || got.Unit != "個" {
		t.Fatalf("前後の空白を除いて保存されるはず: %+v", got)
	}
	if got.ListPrice != 1500 || got.TaxRate != 8 || got.Status != StatusActive {
		t.Fatalf("単価・税率・状態が違う: %+v", got)
	}
	if got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Fatalf("作成日時と更新日時が入るはず: %+v", got)
	}
	saved, err := store.Get(ctx, testTenantID, got.ID)
	if err != nil {
		t.Fatalf("保存された商品を取得できない: %v", err)
	}
	if saved.Code != got.Code {
		t.Fatalf("保存された内容が違う: %+v", saved)
	}

	// Assert: 監査ログに product.created が残る。
	entries := auditStore.Entries()
	if len(entries) != 1 {
		t.Fatalf("監査ログが 1 件残るはず: got %d", len(entries))
	}
	e := entries[0]
	if e.Action != audit.ActionProductCreated {
		t.Fatalf("操作は product.created のはず: got %q", e.Action)
	}
	if e.ActorID != "actor-1" || e.TenantID != testTenantID || e.EntityType != audit.EntityProduct || e.EntityID != got.ID {
		t.Fatalf("監査ログの項目が違う: %+v", e)
	}
	if len(e.Before) != 0 {
		t.Fatalf("作成の before は空のはず: %s", e.Before)
	}
	var after map[string]any
	if err := json.Unmarshal(e.After, &after); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	wantAfter := map[string]any{
		"code":       "SKU-001",
		"name":       "商品 A",
		"unit":       "個",
		"list_price": float64(1500),
		"tax_rate":   float64(8),
		"status":     "active",
	}
	for k, want := range wantAfter {
		if after[k] != want {
			t.Fatalf("after の %s が違う: got=%v want=%v", k, after[k], want)
		}
	}
}

func TestServiceCreateDuplicateCodeIsConflict(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedProduct(t, store, Product{ID: "p1", Code: "SKU-001", Name: "既存"})

	// Act
	_, err := svc.Create(ctx, adminActor(), CreateInput{Code: "SKU-001", Name: "重複", Unit: "個", ListPrice: 100, TaxRate: 10})

	// Assert
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("同じコードは ErrConflict のはず: got %v", err)
	}
	if !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("platform.ErrConflict を包むはず: got %v", err)
	}

	// Act: 別テナントなら同じコードでも登録できる。
	other := platform.Actor{UserID: "actor-2", TenantID: otherTenantID, Role: platform.RoleAdmin}
	if _, err := svc.Create(ctx, other, CreateInput{Code: "SKU-001", Name: "別テナント", Unit: "個", ListPrice: 100, TaxRate: 10}); err != nil {
		t.Fatalf("別テナントでは同じコードを登録できるはず: %v", err)
	}
}

func TestServiceUpdateAllowsOnlyAdmin(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedProduct(t, store, Product{ID: "p1", Code: "SKU-001", Name: "対象"})
	name := "変更後"

	// Act & Assert: admin 以外は拒否される。
	for _, role := range []string{platform.RoleSales, platform.RoleWarehouse} {
		_, err := svc.Update(ctx, actorWithRole(role), "p1", UpdateInput{Name: &name})
		if !errors.Is(err, platform.ErrForbidden) {
			t.Fatalf("%s は商品を更新できないはず: got %v", role, err)
		}
	}
}

func TestServiceUpdateChangesFieldsAndRecordsBeforeAfter(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, auditStore := newTestService()
	seedProduct(t, store, Product{ID: "p1", Code: "SKU-001", Name: "変更前", Unit: "個", ListPrice: 1000, TaxRate: 10})
	baseline := len(auditStore.Entries())
	newCode := "SKU-002"
	newName := "変更後"
	newUnit := "箱"
	newPrice := int64(2000)
	newRate := 8
	newStatus := StatusDisabled

	// Act
	got, err := svc.Update(ctx, adminActor(), "p1", UpdateInput{
		Code:      &newCode,
		Name:      &newName,
		Unit:      &newUnit,
		ListPrice: &newPrice,
		TaxRate:   &newRate,
		Status:    &newStatus,
	})

	// Assert: 項目が変わる。
	if err != nil {
		t.Fatalf("商品を更新できない: %v", err)
	}
	if got.Code != "SKU-002" || got.Name != "変更後" || got.Unit != "箱" ||
		got.ListPrice != 2000 || got.TaxRate != 8 || got.Status != StatusDisabled {
		t.Fatalf("更新後の内容が違う: %+v", got)
	}
	if !got.UpdatedAt.After(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("UpdatedAt が更新されるはず: got %v", got.UpdatedAt)
	}

	// Assert: 監査ログに before / after が残る。
	entries := auditStore.Entries()
	if len(entries) != baseline+1 {
		t.Fatalf("監査ログが 1 件増えるはず: got %d", len(entries)-baseline)
	}
	e := entries[baseline]
	if e.Action != audit.ActionProductUpdated || e.ActorID != "actor-1" || e.EntityID != "p1" || e.EntityType != audit.EntityProduct {
		t.Fatalf("監査ログの項目が違う: %+v", e)
	}
	var before, after map[string]any
	if err := json.Unmarshal(e.Before, &before); err != nil {
		t.Fatalf("before が JSON でない: %v", err)
	}
	if err := json.Unmarshal(e.After, &after); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	if before["code"] != "SKU-001" || before["name"] != "変更前" || before["status"] != "active" {
		t.Fatalf("before が違う: %+v", before)
	}
	if after["code"] != "SKU-002" || after["name"] != "変更後" || after["unit"] != "箱" ||
		after["list_price"] != float64(2000) || after["tax_rate"] != float64(8) || after["status"] != "disabled" {
		t.Fatalf("after が違う: %+v", after)
	}
}

func TestServiceUpdateNoChangeWritesNothing(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, auditStore := newTestService()
	seeded := seedProduct(t, store, Product{ID: "p1", Code: "SKU-001", Name: "同じ", Unit: "個", ListPrice: 1000, TaxRate: 10})
	baseline := len(auditStore.Entries())
	sameCode := "SKU-001"
	sameName := "同じ"
	sameUnit := "個"
	samePrice := int64(1000)
	sameRate := 10
	sameStatus := StatusActive

	// Act
	got, err := svc.Update(ctx, adminActor(), "p1", UpdateInput{
		Code:      &sameCode,
		Name:      &sameName,
		Unit:      &sameUnit,
		ListPrice: &samePrice,
		TaxRate:   &sameRate,
		Status:    &sameStatus,
	})

	// Assert: 何も書かず現在の商品を返す。
	if err != nil {
		t.Fatalf("変更なしの更新は成功するはず: %v", err)
	}
	if got != seeded {
		t.Fatalf("変更前の商品がそのまま返るはず: got=%+v want=%+v", got, seeded)
	}
	if len(auditStore.Entries()) != baseline {
		t.Fatal("変更がなければ監査ログを残さないはず")
	}
}

func TestServiceUpdateValidation(t *testing.T) {
	cases := []struct {
		name   string
		in     UpdateInput
		field  string
		reason string
	}{
		{
			name:   "コードが空",
			in:     UpdateInput{Code: ptr("  ")},
			field:  "code",
			reason: "required",
		},
		{
			name:   "コードが 65 文字",
			in:     UpdateInput{Code: ptr(strings.Repeat("a", 65))},
			field:  "code",
			reason: "too_long",
		},
		{
			name:   "名前が空",
			in:     UpdateInput{Name: ptr("  ")},
			field:  "name",
			reason: "required",
		},
		{
			name:   "単位が空",
			in:     UpdateInput{Unit: ptr("  ")},
			field:  "unit",
			reason: "required",
		},
		{
			name:   "標準単価が負",
			in:     UpdateInput{ListPrice: ptr(int64(-1))},
			field:  "list_price",
			reason: "out_of_range",
		},
		{
			name:   "税率が未定義",
			in:     UpdateInput{TaxRate: ptr(0)},
			field:  "tax_rate",
			reason: "invalid",
		},
		{
			name:   "状態が未定義",
			in:     UpdateInput{Status: ptr(Status("deleted"))},
			field:  "status",
			reason: "invalid",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			ctx := context.Background()
			svc, store, auditStore := newTestService()
			seedProduct(t, store, Product{ID: "p1", Code: "SKU-001", Name: "対象"})
			baseline := len(auditStore.Entries())

			// Act
			_, err := svc.Update(ctx, adminActor(), "p1", tc.in)

			// Assert
			var ve *platform.ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("ValidationError が返るはず: got %v", err)
			}
			if ve.Field != tc.field || ve.Reason != tc.reason {
				t.Fatalf("項目と理由が違う: got=%+v want={%s %s}", ve, tc.field, tc.reason)
			}
			if len(auditStore.Entries()) != baseline {
				t.Fatal("検証エラーのときは監査ログを残さないはず")
			}
		})
	}
}

func TestServiceUpdateOtherTenantProductIsNotFound(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedProduct(t, store, Product{ID: "other", TenantID: otherTenantID, Code: "SKU-001", Name: "別テナント"})

	// Act
	_, err := svc.Update(ctx, adminActor(), "other", UpdateInput{Name: ptr("変更")})

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの商品は ErrNotFound のはず: got %v", err)
	}
}

func TestServiceUpdateDuplicateCodeIsConflict(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedProduct(t, store, Product{ID: "p1", Code: "SKU-001", Name: "1"})
	seedProduct(t, store, Product{ID: "p2", Code: "SKU-002", Name: "2"})

	// Act
	_, err := svc.Update(ctx, adminActor(), "p2", UpdateInput{Code: ptr("SKU-001")})

	// Assert
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("同じコードへの更新は ErrConflict のはず: got %v", err)
	}
}

func TestServiceListPaging(t *testing.T) {
	// Arrange: 5 件を時刻順に作る。
	ctx := context.Background()
	svc, store, _ := newTestService()
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	ids := []string{"p1", "p2", "p3", "p4", "p5"}
	for i, id := range ids {
		seedProduct(t, store, Product{
			ID: id, Code: "SKU-" + id, Name: "商品",
			CreatedAt: base.Add(time.Duration(i) * time.Second),
		})
	}

	// Act: 1 ページ目(limit 2)
	first, cursor, err := svc.List(ctx, adminActor(), ListParams{Limit: 2})

	// Assert
	if err != nil {
		t.Fatalf("1 ページ目を取得できない: %v", err)
	}
	if len(first) != 2 || first[0].ID != "p1" || first[1].ID != "p2" {
		t.Fatalf("1 ページ目が違う: %+v", first)
	}
	if cursor != "p2" {
		t.Fatalf("nextCursor は p2 のはず: got %q", cursor)
	}

	// Act: 2 ページ目
	second, cursor, err := svc.List(ctx, adminActor(), ListParams{Limit: 2, Cursor: cursor})

	// Assert
	if err != nil {
		t.Fatalf("2 ページ目を取得できない: %v", err)
	}
	if len(second) != 2 || second[0].ID != "p3" || second[1].ID != "p4" {
		t.Fatalf("2 ページ目が違う: %+v", second)
	}
	if cursor != "p4" {
		t.Fatalf("nextCursor は p4 のはず: got %q", cursor)
	}

	// Act: 3 ページ目
	third, cursor, err := svc.List(ctx, adminActor(), ListParams{Limit: 2, Cursor: cursor})

	// Assert
	if err != nil {
		t.Fatalf("3 ページ目を取得できない: %v", err)
	}
	if len(third) != 1 || third[0].ID != "p5" {
		t.Fatalf("3 ページ目が違う: %+v", third)
	}
	if cursor != "" {
		t.Fatalf("最後のページは nextCursor が空のはず: got %q", cursor)
	}

	// Act: 存在しないカーソル
	_, _, err = svc.List(ctx, adminActor(), ListParams{Cursor: "unknown"})

	// Assert
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("存在しないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}

func TestServiceListDefaultLimitAndMaxLimit(t *testing.T) {
	// Arrange: 25 件を作る。
	ctx := context.Background()
	svc, store, _ := newTestService()
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 25; i++ {
		seedProduct(t, store, Product{
			ID:        "p" + twoDigits(i),
			Code:      "SKU-" + twoDigits(i),
			Name:      "商品",
			CreatedAt: base.Add(time.Duration(i) * time.Second),
		})
	}

	// Act: limit を指定しないと 20 件。
	items, cursor, err := svc.List(ctx, adminActor(), ListParams{})

	// Assert
	if err != nil {
		t.Fatalf("一覧を取得できない: %v", err)
	}
	if len(items) != 20 {
		t.Fatalf("既定の limit は 20 のはず: got %d", len(items))
	}
	if cursor == "" {
		t.Fatal("続きがあるので nextCursor が返るはず")
	}

	// Act: limit が 100 を超えたら 100 に丸める(件数は 25)。
	items, cursor, err = svc.List(ctx, adminActor(), ListParams{Limit: 500})

	// Assert
	if err != nil {
		t.Fatalf("一覧を取得できない: %v", err)
	}
	if len(items) != 25 || cursor != "" {
		t.Fatalf("全件が返るはず: len=%d cursor=%q", len(items), cursor)
	}
}

// twoDigits は 0 から 99 の数を 2 桁の文字列にする。
func twoDigits(n int) string {
	return string([]byte{'0' + byte(n/10), '0' + byte(n%10)})
}

// ptr は値へのポインタを返す。
func ptr[T any](v T) *T {
	return &v
}
