package audit

import (
	"context"
	"errors"
	"testing"
	"time"

	"example.com/order-inventory-saas/internal/platform"
)

// entry はテスト用の監査ログを 1 件作る。
func entry(id, tenantID, entityType, entityID string, at time.Time) Entry {
	return Entry{
		ID:         id,
		TenantID:   tenantID,
		Action:     ActionUserUpdated,
		EntityType: entityType,
		EntityID:   entityID,
		CreatedAt:  at,
	}
}

func TestMemoryStoreListFiltersByTenantAndOrdersNewestFirst(t *testing.T) {
	// Arrange
	ctx := context.Background()
	store := NewMemoryStore()
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	store.Record(entry("a1", "tenant-a", EntityUser, "u1", base))
	store.Record(entry("a2", "tenant-a", EntityUser, "u2", base.Add(time.Minute)))
	store.Record(entry("b1", "tenant-b", EntityUser, "u3", base.Add(2*time.Minute)))
	store.Record(entry("a3", "tenant-a", EntityUser, "u3", base.Add(3*time.Minute)))

	// Act
	items, nextCursor, err := store.List(ctx, "tenant-a", Filter{})

	// Assert: 他テナントは含まず、新しい順に並ぶ。
	if err != nil {
		t.Fatalf("一覧を取得できない: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("テナント A の 3 件が返るはず: got %d", len(items))
	}
	wantOrder := []string{"a3", "a2", "a1"}
	for i, want := range wantOrder {
		if items[i].ID != want {
			t.Fatalf("%d 番目は %s のはず: got %s", i, want, items[i].ID)
		}
	}
	if nextCursor != "" {
		t.Fatalf("全件収まるときは nextCursor が空のはず: got %q", nextCursor)
	}
}

func TestMemoryStoreListTieBreaksByIDDesc(t *testing.T) {
	// Arrange
	ctx := context.Background()
	store := NewMemoryStore()
	at := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	store.Record(entry("a1", "tenant-a", EntityUser, "u1", at))
	store.Record(entry("a3", "tenant-a", EntityUser, "u1", at))
	store.Record(entry("a2", "tenant-a", EntityUser, "u1", at))

	// Act
	items, _, err := store.List(ctx, "tenant-a", Filter{})

	// Assert: 同時刻なら ID の降順。
	if err != nil {
		t.Fatalf("一覧を取得できない: %v", err)
	}
	wantOrder := []string{"a3", "a2", "a1"}
	for i, want := range wantOrder {
		if items[i].ID != want {
			t.Fatalf("%d 番目は %s のはず: got %s", i, want, items[i].ID)
		}
	}
}

func TestMemoryStoreListFiltersByEntity(t *testing.T) {
	// Arrange
	ctx := context.Background()
	store := NewMemoryStore()
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	store.Record(entry("a1", "tenant-a", EntityUser, "u1", base))
	store.Record(entry("a2", "tenant-a", EntityTenant, "u1", base.Add(time.Minute)))
	store.Record(entry("a3", "tenant-a", EntityUser, "u2", base.Add(2*time.Minute)))

	// Act: EntityType だけで絞る。
	byType, _, err := store.List(ctx, "tenant-a", Filter{EntityType: EntityUser})
	if err != nil {
		t.Fatalf("一覧を取得できない: %v", err)
	}

	// Assert
	if len(byType) != 2 || byType[0].ID != "a3" || byType[1].ID != "a1" {
		t.Fatalf("EntityType で絞った結果が違う: %+v", byType)
	}

	// Act: EntityType と EntityID の両方で絞る。
	byBoth, _, err := store.List(ctx, "tenant-a", Filter{EntityType: EntityUser, EntityID: "u1"})
	if err != nil {
		t.Fatalf("一覧を取得できない: %v", err)
	}

	// Assert
	if len(byBoth) != 1 || byBoth[0].ID != "a1" {
		t.Fatalf("EntityType と EntityID で絞った結果が違う: %+v", byBoth)
	}
}

func TestMemoryStoreListFiltersByPeriod(t *testing.T) {
	// Arrange: 1 時間おきに 4 件入れる(e1 が最も古い)。
	ctx := context.Background()
	store := NewMemoryStore()
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	ids := []string{"e1", "e2", "e3", "e4"}
	for i, id := range ids {
		store.Record(entry(id, "tenant-a", EntityUser, "u1", base.Add(time.Duration(i)*time.Hour)))
	}

	cases := []struct {
		name   string
		filter Filter
		want   []string
	}{
		{"From のみ(From 以上)", Filter{From: base.Add(time.Hour)}, []string{"e4", "e3", "e2"}},
		{"To のみ(To 未満)", Filter{To: base.Add(2 * time.Hour)}, []string{"e2", "e1"}},
		{"両方(From 以上 To 未満)", Filter{From: base.Add(time.Hour), To: base.Add(3 * time.Hour)}, []string{"e3", "e2"}},
		{"範囲外(未来)", Filter{From: base.Add(10 * time.Hour)}, []string{}},
		{"範囲外(過去)", Filter{To: base}, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			items, _, err := store.List(ctx, "tenant-a", tc.filter)

			// Assert
			if err != nil {
				t.Fatalf("一覧を取得できない: %v", err)
			}
			if len(items) != len(tc.want) {
				t.Fatalf("件数が違う: got %d want %d (%+v)", len(items), len(tc.want), items)
			}
			for i, want := range tc.want {
				if items[i].ID != want {
					t.Fatalf("%d 件目は %s のはず: got %s", i, want, items[i].ID)
				}
			}
		})
	}

	// Act: 期間とカーソルを組み合わせてページを送る。
	first, cursor, err := store.List(ctx, "tenant-a", Filter{From: base.Add(time.Hour), Limit: 2})
	// Assert
	if err != nil {
		t.Fatalf("1 ページ目を取得できない: %v", err)
	}
	if len(first) != 2 || first[0].ID != "e4" || first[1].ID != "e3" || cursor != "e3" {
		t.Fatalf("1 ページ目が違う: %+v cursor=%q", first, cursor)
	}
	// Act
	second, cursor, err := store.List(ctx, "tenant-a", Filter{From: base.Add(time.Hour), Limit: 2, Cursor: cursor})
	// Assert
	if err != nil {
		t.Fatalf("2 ページ目を取得できない: %v", err)
	}
	if len(second) != 1 || second[0].ID != "e2" || cursor != "" {
		t.Fatalf("2 ページ目が違う: %+v cursor=%q", second, cursor)
	}

	// Act & Assert: 期間の外にあるカーソルは ErrInvalidCursor。
	_, _, err = store.List(ctx, "tenant-a", Filter{From: base.Add(time.Hour), Cursor: "e1"})
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("期間の外のカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}

func TestMemoryStoreListPagination(t *testing.T) {
	// Arrange: 5 件を新しい順に e5, e4, e3, e2, e1 と並ぶように入れる。
	ctx := context.Background()
	store := NewMemoryStore()
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		store.Record(entry("e"+string(rune('1'+i)), "tenant-a", EntityUser, "u1", base.Add(time.Duration(i)*time.Minute)))
	}

	// Act: 1 ページ目(limit 2)
	first, cursor, err := store.List(ctx, "tenant-a", Filter{Limit: 2})
	if err != nil {
		t.Fatalf("1 ページ目を取得できない: %v", err)
	}

	// Assert
	if len(first) != 2 || first[0].ID != "e5" || first[1].ID != "e4" {
		t.Fatalf("1 ページ目が違う: %+v", first)
	}
	if cursor != "e4" {
		t.Fatalf("nextCursor はページの最後の ID のはず: got %q", cursor)
	}

	// Act: 2 ページ目
	second, cursor, err := store.List(ctx, "tenant-a", Filter{Limit: 2, Cursor: cursor})
	if err != nil {
		t.Fatalf("2 ページ目を取得できない: %v", err)
	}

	// Assert
	if len(second) != 2 || second[0].ID != "e3" || second[1].ID != "e2" {
		t.Fatalf("2 ページ目が違う: %+v", second)
	}
	if cursor != "e2" {
		t.Fatalf("nextCursor は e2 のはず: got %q", cursor)
	}

	// Act: 3 ページ目(最後)
	third, cursor, err := store.List(ctx, "tenant-a", Filter{Limit: 2, Cursor: cursor})
	if err != nil {
		t.Fatalf("3 ページ目を取得できない: %v", err)
	}

	// Assert
	if len(third) != 1 || third[0].ID != "e1" {
		t.Fatalf("3 ページ目が違う: %+v", third)
	}
	if cursor != "" {
		t.Fatalf("最後のページは nextCursor が空のはず: got %q", cursor)
	}
}

func TestMemoryStoreListCursorInvalid(t *testing.T) {
	// Arrange
	ctx := context.Background()
	store := NewMemoryStore()
	store.Record(entry("a1", "tenant-a", EntityUser, "u1", time.Now().UTC()))

	// Act: 存在しない ID
	_, _, err := store.List(ctx, "tenant-a", Filter{Cursor: "unknown"})

	// Assert
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("存在しないカーソルは ErrInvalidCursor のはず: got %v", err)
	}

	// Act: 他テナントの ID
	store.Record(entry("b1", "tenant-b", EntityUser, "u2", time.Now().UTC()))
	_, _, err = store.List(ctx, "tenant-a", Filter{Cursor: "b1"})

	// Assert: 他テナントの ID も見つからないので ErrInvalidCursor。
	if !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("他テナントのカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}

func TestMemoryStoreListLimitBounds(t *testing.T) {
	// Arrange: 25 件入れて、既定の limit が 20 になることを確かめる。
	ctx := context.Background()
	store := NewMemoryStore()
	base := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := 0; i < 25; i++ {
		store.Record(entry("id-"+string(rune('a'+i)), "tenant-a", EntityUser, "u1", base.Add(time.Duration(i)*time.Minute)))
	}

	// Act
	items, cursor, err := store.List(ctx, "tenant-a", Filter{})

	// Assert: 既定は 20 件。
	if err != nil {
		t.Fatalf("一覧を取得できない: %v", err)
	}
	if len(items) != 20 {
		t.Fatalf("既定の limit は 20 件のはず: got %d", len(items))
	}
	if cursor == "" {
		t.Fatal("続きがあるので nextCursor が入るはず")
	}

	// Act: 100 を超える limit は 100 に丸める。
	big, _, err := store.List(ctx, "tenant-a", Filter{Limit: 1000})

	// Assert: 25 件しかないので全件。
	if err != nil {
		t.Fatalf("一覧を取得できない: %v", err)
	}
	if len(big) != 25 {
		t.Fatalf("全件返るはず: got %d", len(big))
	}
}

func TestMemoryStoreRecordClonesEntry(t *testing.T) {
	// Arrange
	store := NewMemoryStore()
	original := []byte(`{"role":"sales"}`)
	store.Record(Entry{ID: "a1", TenantID: "tenant-a", EntityType: EntityUser, EntityID: "u1", Before: original})

	// Act: 記録後に元のスライスを書き換える。
	original[0] = 'X'
	items, _, err := store.List(context.Background(), "tenant-a", Filter{})

	// Assert: 記録した内容は変わらない。
	if err != nil {
		t.Fatalf("一覧を取得できない: %v", err)
	}
	if string(items[0].Before) != `{"role":"sales"}` {
		t.Fatalf("記録した内容は変わらないはず: got %s", items[0].Before)
	}
}
