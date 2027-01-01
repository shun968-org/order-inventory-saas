package customer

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

const testTenantID = "11111111-1111-1111-1111-111111111111"

// newTestService は、メモリの保存先を使う Service を作る。
func newTestService() (*Service, *MemoryStore, *audit.MemoryStore) {
	auditStore := audit.NewMemoryStore()
	store := NewMemoryStore(auditStore)
	return NewService(store), store, auditStore
}

// seedCustomer はテスト用に取引先を保存先へ直接入れる。
func seedCustomer(t *testing.T, store *MemoryStore, c Customer) Customer {
	t.Helper()
	if c.TenantID == "" {
		c.TenantID = testTenantID
	}
	if c.Status == "" {
		c.Status = StatusActive
	}
	if c.ClosingDay == 0 {
		c.ClosingDay = 31
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
		c.UpdatedAt = c.CreatedAt
	}
	if err := store.Create(context.Background(), c.TenantID, c, audit.Entry{}); err != nil {
		t.Fatalf("テスト用の取引先を作成できない: %v", err)
	}
	return c
}

func actorWithRole(role string) platform.Actor {
	return platform.Actor{UserID: "actor-" + role, TenantID: testTenantID, Role: role}
}

func validCreateInput() CreateInput {
	return CreateInput{
		Code:             "C-001",
		Name:             "株式会社テスト",
		BillingAddress:   "東京都千代田区1-1-1",
		ClosingDay:       31,
		PaymentTermsDays: 30,
		CreditLimit:      1000000,
	}
}

func TestServiceListAllowsAllRoles(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedCustomer(t, store, Customer{ID: "c1", Code: "C-001", Name: "取引先1"})
	seedCustomer(t, store, Customer{ID: "c2", Code: "C-002", Name: "取引先2"})

	// Act & Assert: すべてのロールが一覧を取得できる。
	for _, role := range []string{platform.RoleAdmin, platform.RoleSales, platform.RoleWarehouse} {
		items, _, err := svc.List(ctx, actorWithRole(role), ListParams{})
		if err != nil {
			t.Fatalf("%s は一覧を取得できるはず: %v", role, err)
		}
		if len(items) != 2 {
			t.Fatalf("%s に 2 件返るはず: got %d", role, len(items))
		}
	}
}

func TestServiceListPaginatesAndRejectsInvalidCursor(t *testing.T) {
	// Arrange: 5 件を時刻順に作る。
	ctx := context.Background()
	svc, store, _ := newTestService()
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		seedCustomer(t, store, Customer{
			ID:        string(rune('a' + i)),
			Code:      "C-00" + string(rune('a'+i)),
			Name:      "取引先",
			CreatedAt: base.Add(time.Duration(i) * time.Second),
			UpdatedAt: base.Add(time.Duration(i) * time.Second),
		})
	}

	// Act: 1 ページ目(limit 2)
	first, cursor, err := svc.List(ctx, actorWithRole(platform.RoleSales), ListParams{Limit: 2})

	// Assert
	if err != nil {
		t.Fatalf("1 ページ目を取得できない: %v", err)
	}
	if len(first) != 2 || first[0].ID != "a" || first[1].ID != "b" {
		t.Fatalf("1 ページ目が違う: %+v", first)
	}
	if cursor != "b" {
		t.Fatalf("nextCursor は b のはず: got %q", cursor)
	}

	// Act: 2 ページ目
	second, cursor, err := svc.List(ctx, actorWithRole(platform.RoleSales), ListParams{Limit: 2, Cursor: cursor})

	// Assert
	if err != nil {
		t.Fatalf("2 ページ目を取得できない: %v", err)
	}
	if len(second) != 2 || second[0].ID != "c" || second[1].ID != "d" {
		t.Fatalf("2 ページ目が違う: %+v", second)
	}
	if cursor != "d" {
		t.Fatalf("nextCursor は d のはず: got %q", cursor)
	}

	// Act: 3 ページ目
	third, cursor, err := svc.List(ctx, actorWithRole(platform.RoleSales), ListParams{Limit: 2, Cursor: cursor})

	// Assert
	if err != nil {
		t.Fatalf("3 ページ目を取得できない: %v", err)
	}
	if len(third) != 1 || third[0].ID != "e" {
		t.Fatalf("3 ページ目が違う: %+v", third)
	}
	if cursor != "" {
		t.Fatalf("最後のページは nextCursor が空のはず: got %q", cursor)
	}

	// Act: 存在しないカーソル
	_, _, err = svc.List(ctx, actorWithRole(platform.RoleSales), ListParams{Cursor: "missing"})

	// Assert
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("存在しないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}

func TestServiceGetAllowsAllRolesAndReturnsPrices(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedCustomer(t, store, Customer{ID: "c1", Code: "C-001", Name: "取引先"})
	if err := store.ReplacePrices(ctx, testTenantID, "c1", []CustomerPrice{
		{ProductID: "p1", UnitPrice: 1200},
		{ProductID: "p2", UnitPrice: 3400},
	}, audit.Entry{}); err != nil {
		t.Fatalf("テスト用の単価を登録できない: %v", err)
	}

	// Act & Assert: すべてのロールが単価つきで取得できる。
	for _, role := range []string{platform.RoleAdmin, platform.RoleSales, platform.RoleWarehouse} {
		got, err := svc.Get(ctx, actorWithRole(role), "c1")
		if err != nil {
			t.Fatalf("%s は取引先を取得できるはず: %v", role, err)
		}
		if got.Code != "C-001" || len(got.Prices) != 2 {
			t.Fatalf("取引先か単価が違う: %+v", got)
		}
	}

	// Act: 存在しない ID
	_, err := svc.Get(ctx, actorWithRole(platform.RoleAdmin), "missing")

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("存在しない ID は ErrNotFound のはず: got %v", err)
	}
}

func TestServiceGetOtherTenantIsNotFound(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedCustomer(t, store, Customer{ID: "other", TenantID: "22222222-2222-2222-2222-222222222222", Code: "C-001", Name: "別テナント"})

	// Act
	_, err := svc.Get(ctx, actorWithRole(platform.RoleAdmin), "other")

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの取引先は ErrNotFound のはず: got %v", err)
	}
	if !errors.Is(err, platform.ErrNotFound) {
		t.Fatalf("ErrNotFound は platform.ErrNotFound を包むはず: got %v", err)
	}
}

func TestServiceCreateAllowsOnlyAdminAndSales(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, _, _ := newTestService()

	// Act & Assert: 倉庫は拒否される。
	_, err := svc.Create(ctx, actorWithRole(platform.RoleWarehouse), validCreateInput())
	if !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("warehouse は取引先を登録できないはず: got %v", err)
	}

	// Act & Assert: 管理者と営業は登録できる。
	for _, role := range []string{platform.RoleAdmin, platform.RoleSales} {
		in := validCreateInput()
		in.Code = "C-" + role
		got, err := svc.Create(ctx, actorWithRole(role), in)
		if err != nil {
			t.Fatalf("%s は取引先を登録できるはず: %v", role, err)
		}
		if got.ID == "" {
			t.Fatalf("%s の作成で ID が採番されるはず", role)
		}
	}
}

func TestServiceCreateNormalizesAndRecordsAuditLog(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, auditStore := newTestService()

	// Act
	got, err := svc.Create(ctx, actorWithRole(platform.RoleSales), CreateInput{
		Code:             "  C-001  ",
		Name:             "  株式会社テスト  ",
		BillingAddress:   "  東京都千代田区1-1-1  ",
		ClosingDay:       15,
		PaymentTermsDays: 45,
		CreditLimit:      500000,
	})

	// Assert: 項目がそろう。
	if err != nil {
		t.Fatalf("取引先を登録できない: %v", err)
	}
	if got.Code != "C-001" || got.Name != "株式会社テスト" || got.BillingAddress != "東京都千代田区1-1-1" {
		t.Fatalf("前後の空白を除いて保存されるはず: %+v", got)
	}
	if got.TenantID != testTenantID || got.Status != StatusActive {
		t.Fatalf("テナントと状態が違う: %+v", got)
	}
	if got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Fatalf("作成日時と更新日時が入るはず: %+v", got)
	}
	saved, err := store.Get(ctx, testTenantID, got.ID)
	if err != nil {
		t.Fatalf("保存された取引先を取得できない: %v", err)
	}
	if saved.Code != got.Code {
		t.Fatalf("保存された内容が違う: %+v", saved)
	}

	// Assert: 監査ログに customer.created が残る。
	entries := auditStore.Entries()
	if len(entries) != 1 {
		t.Fatalf("監査ログが 1 件残るはず: got %d", len(entries))
	}
	e := entries[0]
	if e.Action != audit.ActionCustomerCreated || e.ActorID != "actor-sales" ||
		e.TenantID != testTenantID || e.EntityType != audit.EntityCustomer || e.EntityID != got.ID {
		t.Fatalf("監査ログの項目が違う: %+v", e)
	}
	if e.Before != nil {
		t.Fatalf("作成の before は nil のはず: %s", e.Before)
	}
	var after map[string]any
	if err := json.Unmarshal(e.After, &after); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	wantAfter := map[string]any{
		"code":               "C-001",
		"name":               "株式会社テスト",
		"billing_address":    "東京都千代田区1-1-1",
		"closing_day":        float64(15),
		"payment_terms_days": float64(45),
		"credit_limit":       float64(500000),
		"status":             "active",
	}
	for k, want := range wantAfter {
		if after[k] != want {
			t.Fatalf("after の %s が違う: got=%v want=%v", k, after[k], want)
		}
	}
}

func TestServiceCreateValidation(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*CreateInput)
		field  string
		reason string
	}{
		{
			name:   "コードが空",
			mutate: func(in *CreateInput) { in.Code = "  " },
			field:  "code",
			reason: "required",
		},
		{
			name:   "コードが 64 文字を超える",
			mutate: func(in *CreateInput) { in.Code = strings.Repeat("あ", 65) },
			field:  "code",
			reason: "too_long",
		},
		{
			name:   "名前が空",
			mutate: func(in *CreateInput) { in.Name = "  " },
			field:  "name",
			reason: "required",
		},
		{
			name:   "締め日が 0",
			mutate: func(in *CreateInput) { in.ClosingDay = 0 },
			field:  "closing_day",
			reason: "out_of_range",
		},
		{
			name:   "締め日が 32",
			mutate: func(in *CreateInput) { in.ClosingDay = 32 },
			field:  "closing_day",
			reason: "out_of_range",
		},
		{
			name:   "支払サイトが負",
			mutate: func(in *CreateInput) { in.PaymentTermsDays = -1 },
			field:  "payment_terms_days",
			reason: "out_of_range",
		},
		{
			name:   "与信限度額が負",
			mutate: func(in *CreateInput) { in.CreditLimit = -1 },
			field:  "credit_limit",
			reason: "out_of_range",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			ctx := context.Background()
			svc, _, auditStore := newTestService()
			in := validCreateInput()
			tc.mutate(&in)

			// Act
			_, err := svc.Create(ctx, actorWithRole(platform.RoleAdmin), in)

			// Assert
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

func TestServiceCreateCodeBoundaryLengthIsAccepted(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, _, _ := newTestService()
	in := validCreateInput()
	in.Code = strings.Repeat("あ", 64)

	// Act
	got, err := svc.Create(ctx, actorWithRole(platform.RoleAdmin), in)

	// Assert
	if err != nil {
		t.Fatalf("64 文字ちょうどのコードは登録できるはず: %v", err)
	}
	if got.Code != in.Code {
		t.Fatalf("コードがそのまま保存されるはず: got %q", got.Code)
	}
}

func TestServiceCreateDuplicateCodeIsConflict(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedCustomer(t, store, Customer{ID: "c1", Code: "C-001", Name: "既存"})

	// Act: 同じテナントで同じコード。
	_, err := svc.Create(ctx, actorWithRole(platform.RoleAdmin), validCreateInput())

	// Assert
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("同じコードは ErrConflict のはず: got %v", err)
	}
	if !errors.Is(err, platform.ErrConflict) {
		t.Fatalf("ErrConflict は platform.ErrConflict を包むはず: got %v", err)
	}

	// Act: 別テナントなら同じコードでも登録できる。
	other := actorWithRole(platform.RoleAdmin)
	other.TenantID = "22222222-2222-2222-2222-222222222222"
	if _, err := svc.Create(ctx, other, validCreateInput()); err != nil {
		t.Fatalf("別テナントでは同じコードを登録できるはず: %v", err)
	}
}

func TestServiceUpdateAllowsOnlyAdminAndSales(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedCustomer(t, store, Customer{ID: "c1", Code: "C-001", Name: "対象"})
	name := "変更後"

	// Act & Assert: 倉庫は拒否される。
	_, err := svc.Update(ctx, actorWithRole(platform.RoleWarehouse), "c1", UpdateInput{Name: &name})
	if !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("warehouse は取引先を更新できないはず: got %v", err)
	}

	// Act & Assert: 管理者と営業は更新できる。
	for _, role := range []string{platform.RoleAdmin, platform.RoleSales} {
		got, err := svc.Update(ctx, actorWithRole(role), "c1", UpdateInput{Name: &name})
		if err != nil {
			t.Fatalf("%s は取引先を更新できるはず: %v", role, err)
		}
		if got.Name != "変更後" {
			t.Fatalf("%s の更新で名前が変わるはず: got %q", role, got.Name)
		}
	}
}

func TestServiceUpdateChangesFieldsAndRecordsBeforeAfter(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, auditStore := newTestService()
	seedCustomer(t, store, Customer{
		ID: "c1", Code: "C-001", Name: "変更前", BillingAddress: "旧住所",
		ClosingDay: 10, PaymentTermsDays: 30, CreditLimit: 100000, Status: StatusActive,
	})
	newCode := "  C-002  "
	newName := " 変更後 "
	newAddress := " 新住所 "
	newClosingDay := 25
	newTerms := 60
	newLimit := int64(200000)
	newStatus := StatusDisabled

	// Act
	got, err := svc.Update(ctx, actorWithRole(platform.RoleAdmin), "c1", UpdateInput{
		Code:             &newCode,
		Name:             &newName,
		BillingAddress:   &newAddress,
		ClosingDay:       &newClosingDay,
		PaymentTermsDays: &newTerms,
		CreditLimit:      &newLimit,
		Status:           &newStatus,
	})

	// Assert: 項目が変わる。
	if err != nil {
		t.Fatalf("取引先を更新できない: %v", err)
	}
	if got.Code != "C-002" || got.Name != "変更後" || got.BillingAddress != "新住所" ||
		got.ClosingDay != 25 || got.PaymentTermsDays != 60 || got.CreditLimit != 200000 || got.Status != StatusDisabled {
		t.Fatalf("更新後の内容が違う: %+v", got)
	}
	if !got.UpdatedAt.After(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("UpdatedAt が更新されるはず: got %v", got.UpdatedAt)
	}

	// Assert: 監査ログに before / after が残る。
	entries := auditStore.Entries()
	if len(entries) != 1 {
		t.Fatalf("監査ログが 1 件残るはず: got %d", len(entries))
	}
	e := entries[0]
	if e.Action != audit.ActionCustomerUpdated || e.ActorID != "actor-admin" ||
		e.EntityType != audit.EntityCustomer || e.EntityID != "c1" {
		t.Fatalf("監査ログの項目が違う: %+v", e)
	}
	var before, after map[string]any
	if err := json.Unmarshal(e.Before, &before); err != nil {
		t.Fatalf("before が JSON でない: %v", err)
	}
	if err := json.Unmarshal(e.After, &after); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	if before["code"] != "C-001" || before["name"] != "変更前" || before["billing_address"] != "旧住所" ||
		before["closing_day"] != float64(10) || before["payment_terms_days"] != float64(30) ||
		before["credit_limit"] != float64(100000) || before["status"] != "active" {
		t.Fatalf("before が違う: %+v", before)
	}
	if after["code"] != "C-002" || after["name"] != "変更後" || after["billing_address"] != "新住所" ||
		after["closing_day"] != float64(25) || after["payment_terms_days"] != float64(60) ||
		after["credit_limit"] != float64(200000) || after["status"] != "disabled" {
		t.Fatalf("after が違う: %+v", after)
	}
}

func TestServiceUpdateNoChangeWritesNothing(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, auditStore := newTestService()
	seedCustomer(t, store, Customer{
		ID: "c1", Code: "C-001", Name: "同じ", BillingAddress: "住所",
		ClosingDay: 10, PaymentTermsDays: 30, CreditLimit: 100000, Status: StatusActive,
	})
	sameCode := "C-001"
	sameName := "同じ"
	sameAddress := " 住所 "
	sameClosingDay := 10
	sameTerms := 30
	sameLimit := int64(100000)
	sameStatus := StatusActive

	// Act
	got, err := svc.Update(ctx, actorWithRole(platform.RoleAdmin), "c1", UpdateInput{
		Code:             &sameCode,
		Name:             &sameName,
		BillingAddress:   &sameAddress,
		ClosingDay:       &sameClosingDay,
		PaymentTermsDays: &sameTerms,
		CreditLimit:      &sameLimit,
		Status:           &sameStatus,
	})

	// Assert: 何も書かず現在の取引先を返す。
	if err != nil {
		t.Fatalf("変更なしの更新は成功するはず: %v", err)
	}
	if got.Code != "C-001" || got.Name != "同じ" {
		t.Fatalf("変更前の取引先がそのまま返るはず: %+v", got)
	}
	if len(auditStore.Entries()) != 0 {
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
			name:   "コードが 64 文字を超える",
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
			name:   "締め日が範囲外",
			in:     UpdateInput{ClosingDay: ptr(0)},
			field:  "closing_day",
			reason: "out_of_range",
		},
		{
			name:   "支払サイトが負",
			in:     UpdateInput{PaymentTermsDays: ptr(-1)},
			field:  "payment_terms_days",
			reason: "out_of_range",
		},
		{
			name:   "与信限度額が負",
			in:     UpdateInput{CreditLimit: ptr(int64(-1))},
			field:  "credit_limit",
			reason: "out_of_range",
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
			seedCustomer(t, store, Customer{ID: "c1", Code: "C-001", Name: "対象"})

			// Act
			_, err := svc.Update(ctx, actorWithRole(platform.RoleAdmin), "c1", tc.in)

			// Assert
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

func TestServiceUpdateOtherTenantCustomerIsNotFound(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedCustomer(t, store, Customer{ID: "other", TenantID: "22222222-2222-2222-2222-222222222222", Code: "C-001", Name: "別テナント"})

	// Act
	_, err := svc.Update(ctx, actorWithRole(platform.RoleAdmin), "other", UpdateInput{Name: ptr("変更")})

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの取引先は ErrNotFound のはず: got %v", err)
	}
}

func TestServiceUpdateDuplicateCodeIsConflict(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedCustomer(t, store, Customer{ID: "c1", Code: "C-001", Name: "1"})
	seedCustomer(t, store, Customer{ID: "c2", Code: "C-002", Name: "2"})

	// Act
	_, err := svc.Update(ctx, actorWithRole(platform.RoleAdmin), "c2", UpdateInput{Code: ptr("C-001")})

	// Assert
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("同じコードへの変更は ErrConflict のはず: got %v", err)
	}
}

func TestServicePutPricesAllowsOnlyAdminAndSales(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedCustomer(t, store, Customer{ID: "c1", Code: "C-001", Name: "対象"})
	items := []PriceInput{{ProductID: "p1", UnitPrice: 1000}}

	// Act & Assert: 倉庫は拒否される。
	_, err := svc.PutPrices(ctx, actorWithRole(platform.RoleWarehouse), "c1", items)
	if !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("warehouse は単価を更新できないはず: got %v", err)
	}

	// Act & Assert: 管理者と営業は更新できる。
	for _, role := range []string{platform.RoleAdmin, platform.RoleSales} {
		got, err := svc.PutPrices(ctx, actorWithRole(role), "c1", items)
		if err != nil {
			t.Fatalf("%s は単価を更新できるはず: %v", role, err)
		}
		if len(got) != 1 || got[0].UnitPrice != 1000 {
			t.Fatalf("%s の単価更新が違う: %+v", role, got)
		}
	}
}

func TestServicePutPricesReplacesAndRecordsAudit(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, auditStore := newTestService()
	seedCustomer(t, store, Customer{ID: "c1", Code: "C-001", Name: "対象"})

	// Act: 2 件を登録する。
	got, err := svc.PutPrices(ctx, actorWithRole(platform.RoleSales), "c1", []PriceInput{
		{ProductID: " p1 ", UnitPrice: 1000},
		{ProductID: "p2", UnitPrice: 2500},
	})

	// Assert
	if err != nil {
		t.Fatalf("単価を登録できない: %v", err)
	}
	if len(got) != 2 || got[0].ProductID != "p1" || got[0].UnitPrice != 1000 || got[1].UnitPrice != 2500 {
		t.Fatalf("登録した単価が違う: %+v", got)
	}

	// Assert: 監査ログに customer_prices.updated が残る。
	entries := auditStore.Entries()
	if len(entries) != 1 {
		t.Fatalf("監査ログが 1 件残るはず: got %d", len(entries))
	}
	e := entries[0]
	if e.Action != audit.ActionCustomerPricesUpdated || e.ActorID != "actor-sales" ||
		e.TenantID != testTenantID || e.EntityType != audit.EntityCustomer || e.EntityID != "c1" {
		t.Fatalf("監査ログの項目が違う: %+v", e)
	}
	if e.Before != nil {
		t.Fatalf("単価更新の before は nil のはず: %s", e.Before)
	}
	var after struct {
		Items []CustomerPrice `json:"items"`
	}
	if err := json.Unmarshal(e.After, &after); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	if len(after.Items) != 2 || after.Items[0] != (CustomerPrice{ProductID: "p1", UnitPrice: 1000}) ||
		after.Items[1] != (CustomerPrice{ProductID: "p2", UnitPrice: 2500}) {
		t.Fatalf("after の items が違う: %+v", after.Items)
	}

	// Act: 1 件に置き換える。
	got, err = svc.PutPrices(ctx, actorWithRole(platform.RoleAdmin), "c1", []PriceInput{{ProductID: "p3", UnitPrice: 3000}})

	// Assert: 前の単価は消え、置き換えた 1 件だけになる。
	if err != nil {
		t.Fatalf("単価を置き換えられない: %v", err)
	}
	if len(got) != 1 || got[0].ProductID != "p3" {
		t.Fatalf("置き換えた単価が違う: %+v", got)
	}
	c, err := svc.Get(ctx, actorWithRole(platform.RoleAdmin), "c1")
	if err != nil {
		t.Fatalf("取引先を取得できない: %v", err)
	}
	if len(c.Prices) != 1 || c.Prices[0].ProductID != "p3" || c.Prices[0].UnitPrice != 3000 {
		t.Fatalf("保存された単価が違う: %+v", c.Prices)
	}

	// Act: 空で全削除する。
	got, err = svc.PutPrices(ctx, actorWithRole(platform.RoleAdmin), "c1", []PriceInput{})

	// Assert
	if err != nil {
		t.Fatalf("単価を全削除できない: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("空の一覧が返るはず: %+v", got)
	}
	c, err = svc.Get(ctx, actorWithRole(platform.RoleAdmin), "c1")
	if err != nil {
		t.Fatalf("取引先を取得できない: %v", err)
	}
	if len(c.Prices) != 0 {
		t.Fatalf("単価が全削除されるはず: %+v", c.Prices)
	}

	// Assert: 監査ログは 3 件で、最後の after は空の items。
	entries = auditStore.Entries()
	if len(entries) != 3 {
		t.Fatalf("監査ログが 3 件残るはず: got %d", len(entries))
	}
	after = struct {
		Items []CustomerPrice `json:"items"`
	}{}
	if err := json.Unmarshal(entries[2].After, &after); err != nil {
		t.Fatalf("after が JSON でない: %v", err)
	}
	if after.Items == nil || len(after.Items) != 0 {
		t.Fatalf("after の items は空の配列のはず: %s", entries[2].After)
	}
}

func TestServicePutPricesValidation(t *testing.T) {
	cases := []struct {
		name   string
		items  []PriceInput
		field  string
		reason string
	}{
		{
			name:   "商品 ID が空",
			items:  []PriceInput{{ProductID: "  ", UnitPrice: 100}},
			field:  "product_id",
			reason: "required",
		},
		{
			name:   "商品 ID が重複",
			items:  []PriceInput{{ProductID: "p1", UnitPrice: 100}, {ProductID: "p1", UnitPrice: 200}},
			field:  "product_id",
			reason: "duplicate",
		},
		{
			name:   "単価が負",
			items:  []PriceInput{{ProductID: "p1", UnitPrice: -1}},
			field:  "unit_price",
			reason: "out_of_range",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			ctx := context.Background()
			svc, store, auditStore := newTestService()
			seedCustomer(t, store, Customer{ID: "c1", Code: "C-001", Name: "対象"})

			// Act
			_, err := svc.PutPrices(ctx, actorWithRole(platform.RoleAdmin), "c1", tc.items)

			// Assert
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

func TestServicePutPricesOtherTenantCustomerIsNotFound(t *testing.T) {
	// Arrange
	ctx := context.Background()
	svc, store, _ := newTestService()
	seedCustomer(t, store, Customer{ID: "other", TenantID: "22222222-2222-2222-2222-222222222222", Code: "C-001", Name: "別テナント"})

	// Act
	_, err := svc.PutPrices(ctx, actorWithRole(platform.RoleAdmin), "other", []PriceInput{{ProductID: "p1", UnitPrice: 100}})

	// Assert
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの取引先は ErrNotFound のはず: got %v", err)
	}
}

func TestCustomerJSONDoesNotIncludeTenantID(t *testing.T) {
	// Arrange
	c := Customer{
		ID: "c1", TenantID: testTenantID, Code: "C-001", Name: "取引先",
		BillingAddress: "住所", ClosingDay: 31, PaymentTermsDays: 30, CreditLimit: 100,
		Status: StatusActive, CreatedAt: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC),
	}

	// Act
	raw, err := json.Marshal(c)

	// Assert
	if err != nil {
		t.Fatalf("JSON にできない: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("JSON を読み取れない: %v", err)
	}
	if _, ok := m["tenant_id"]; ok {
		t.Fatalf("tenant_id は JSON に出さないはず: %s", raw)
	}
	if _, ok := m["prices"]; ok {
		t.Fatalf("単価が空なら prices は出さないはず: %s", raw)
	}
}

// ptr は値へのポインタを返す。
func ptr[T any](v T) *T {
	return &v
}
