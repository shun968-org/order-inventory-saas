package dashboard

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"example.com/order-inventory-saas/internal/platform"
)

// fakeStore は Service の単体テストで使う Store のフェイク。
type fakeStore struct {
	summary Summary
	err     error

	calls  int
	tenant string
	today  string
}

func (f *fakeStore) Summary(_ context.Context, tenantID string, today string) (Summary, error) {
	f.calls++
	f.tenant = tenantID
	f.today = today
	if f.err != nil {
		return Summary{}, f.err
	}
	return f.summary, nil
}

func TestServiceSummaryUsesTodayUTCAndPassesTenant(t *testing.T) {
	// Arrange: 日本時間の 2027-01-05 01:00 は UTC では 2027-01-04 16:00。
	store := &fakeStore{summary: Summary{
		TodaysShipments: 2, UnallocatedOrders: 1, CreditExceededCustomers: 0, LowStockProducts: 3,
	}}
	jst := time.FixedZone("JST", 9*60*60)
	svc := NewService(store, func() time.Time {
		return time.Date(2027, 1, 5, 1, 0, 0, 0, jst)
	})
	actor := platform.Actor{UserID: "u1", TenantID: "tenant-a", Role: platform.RoleAdmin}

	// Act
	got, err := svc.Summary(context.Background(), actor)

	// Assert
	if err != nil {
		t.Fatalf("集計を取得できるはず: %v", err)
	}
	if store.tenant != "tenant-a" {
		t.Fatalf("操作者のテナントが渡るはず: got %q", store.tenant)
	}
	if store.today != "2027-01-04" {
		t.Fatalf("今日は UTC の日付になるはず: got %q", store.today)
	}
	if got != store.summary {
		t.Fatalf("Store の集計がそのまま返るはず: got %+v want %+v", got, store.summary)
	}
}

func TestServiceSummaryAllowsAllRoles(t *testing.T) {
	// Arrange
	store := &fakeStore{}
	svc := NewService(store, func() time.Time {
		return time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	})

	// Act & Assert: admin / sales / warehouse のどれも呼べる。
	for _, role := range []string{platform.RoleAdmin, platform.RoleSales, platform.RoleWarehouse} {
		actor := platform.Actor{UserID: "u1", TenantID: "tenant-a", Role: role}
		if _, err := svc.Summary(context.Background(), actor); err != nil {
			t.Fatalf("ロール %s は集計を取得できるはず: %v", role, err)
		}
	}
	if store.calls != 3 {
		t.Fatalf("Store が 3 回呼ばれるはず: got %d", store.calls)
	}
}

func TestServiceSummaryPropagatesStoreError(t *testing.T) {
	// Arrange
	storeErr := errors.New("DB が落ちた")
	store := &fakeStore{err: storeErr}
	svc := NewService(store, nil)
	actor := platform.Actor{UserID: "u1", TenantID: "tenant-a", Role: platform.RoleAdmin}

	// Act
	_, err := svc.Summary(context.Background(), actor)

	// Assert
	if !errors.Is(err, storeErr) {
		t.Fatalf("Store のエラーをそのまま返すはず: got %v", err)
	}
}

func TestNewServiceDefaultsNowToTimeNow(t *testing.T) {
	// Arrange
	store := &fakeStore{}
	svc := NewService(store, nil)
	actor := platform.Actor{UserID: "u1", TenantID: "tenant-a", Role: platform.RoleAdmin}

	// Act
	_, err := svc.Summary(context.Background(), actor)

	// Assert: now が nil でも今日(UTC)の日付で呼ばれる。
	if err != nil {
		t.Fatalf("集計を取得できるはず: %v", err)
	}
	if want := time.Now().UTC().Format("2006-01-02"); store.today != want {
		t.Fatalf("今日は UTC の日付になるはず: got %q want %q", store.today, want)
	}
}

func TestSummaryJSONTags(t *testing.T) {
	// Arrange
	raw, err := json.Marshal(Summary{
		TodaysShipments: 2, UnallocatedOrders: 1, CreditExceededCustomers: 0, LowStockProducts: 3,
	})
	// Act & Assert
	if err != nil {
		t.Fatalf("JSON にできない: %v", err)
	}
	want := `{"today_shipments":2,"unallocated_orders":1,"credit_exceeded_customers":0,"low_stock_products":3}`
	if string(raw) != want {
		t.Fatalf("JSON の項目名が違う: got %s want %s", raw, want)
	}
}
