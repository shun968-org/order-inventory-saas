package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/platform"
	"example.com/order-inventory-saas/internal/user"
)

func TestListAuditLogs(t *testing.T) {
	// Arrange
	admin := testUser("admin@example.com", user.RoleAdmin)
	createdAt := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	entries := []audit.Entry{{
		ID:         "entry-1",
		TenantID:   admin.TenantID,
		ActorID:    admin.ID,
		Action:     audit.ActionUserCreated,
		EntityType: audit.EntityUser,
		EntityID:   "target-id",
		After:      json.RawMessage(`{"role":"sales"}`),
		CreatedAt:  createdAt,
	}}
	svc := &fakeUserService{users: map[string]user.User{admin.Email: admin}}
	auditStore := &fakeAuditStore{items: entries, next: "entry-1"}
	h := newTestHandler(t, svc, auditStore, "")

	// Act
	rec := do(t, h, http.MethodGet,
		"/api/v1/audit-logs?limit=10&cursor=entry-0&entity_type=user&entity_id=target-id",
		"admin@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if !auditStore.called {
		t.Fatal("監査ログの保存先が呼ばれるはず")
	}
	if auditStore.lastTenantID != admin.TenantID {
		t.Fatalf("テナントはログインしたユーザーの所属のはず: got %q", auditStore.lastTenantID)
	}
	wantFilter := audit.Filter{EntityType: "user", EntityID: "target-id", Limit: 10, Cursor: "entry-0"}
	if auditStore.lastFilter != wantFilter {
		t.Fatalf("絞り込みが違う: got %+v want %+v", auditStore.lastFilter, wantFilter)
	}
	var body struct {
		Items      []audit.Entry `json:"items"`
		NextCursor *string       `json:"next_cursor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("JSON を解釈できない: %v", err)
	}
	if len(body.Items) != 1 || body.Items[0].ID != "entry-1" {
		t.Fatalf("items が違う: %+v", body.Items)
	}
	if body.NextCursor == nil || *body.NextCursor != "entry-1" {
		t.Fatalf("next_cursor が違う: %v", body.NextCursor)
	}
}

func TestListAuditLogsFromTo(t *testing.T) {
	// Arrange
	admin := testUser("admin@example.com", user.RoleAdmin)
	svc := &fakeUserService{users: map[string]user.User{admin.Email: admin}}
	auditStore := &fakeAuditStore{}
	h := newTestHandler(t, svc, auditStore, "")

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/audit-logs?from=2027-01-05&to=2027-01-31", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	wantFrom := time.Date(2027, 1, 5, 0, 0, 0, 0, time.UTC)
	wantTo := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	if !auditStore.lastFilter.From.Equal(wantFrom) || auditStore.lastFilter.From.Location() != time.UTC {
		t.Fatalf("from は 2027-01-05 の 0 時 UTC のはず: got %v", auditStore.lastFilter.From)
	}
	if !auditStore.lastFilter.To.Equal(wantTo) || auditStore.lastFilter.To.Location() != time.UTC {
		t.Fatalf("to は 2027-02-01 の 0 時 UTC のはず: got %v", auditStore.lastFilter.To)
	}
}

func TestListAuditLogsWithoutFromTo(t *testing.T) {
	// Arrange
	admin := testUser("admin@example.com", user.RoleAdmin)
	svc := &fakeUserService{users: map[string]user.User{admin.Email: admin}}
	auditStore := &fakeAuditStore{}
	h := newTestHandler(t, svc, auditStore, "")

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/audit-logs", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if !auditStore.lastFilter.From.IsZero() || !auditStore.lastFilter.To.IsZero() {
		t.Fatalf("from / to はゼロ値のはず: %+v", auditStore.lastFilter)
	}
}

func TestListAuditLogsInvalidFromTo(t *testing.T) {
	cases := []struct {
		name  string
		query string
		field string
	}{
		{"from が不正", "from=2027-13-01", "from"},
		{"from が形式違い", "from=2027/01/05", "from"},
		{"to が不正", "to=not-a-date", "to"},
		{"to が形式違い", "to=20270131", "to"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			admin := testUser("admin@example.com", user.RoleAdmin)
			svc := &fakeUserService{users: map[string]user.User{admin.Email: admin}}
			auditStore := &fakeAuditStore{}
			h := newTestHandler(t, svc, auditStore, "")

			// Act
			rec := do(t, h, http.MethodGet, "/api/v1/audit-logs?"+tc.query, "admin@example.com", "")

			// Assert
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("400 のはず: got %d (%s)", rec.Code, rec.Body.String())
			}
			body := decodeError(t, rec)
			if body.Error.Code != "validation_failed" || len(body.Error.Details) != 1 ||
				body.Error.Details[0].Field != tc.field || body.Error.Details[0].Reason != "invalid" {
				t.Fatalf("エラーが違う: %+v", body.Error)
			}
			if auditStore.called {
				t.Fatal("from / to が不正なら保存先を呼ばない")
			}
		})
	}
}

func TestListAuditLogsDefaultPage(t *testing.T) {
	// Arrange
	admin := testUser("admin@example.com", user.RoleAdmin)
	svc := &fakeUserService{users: map[string]user.User{admin.Email: admin}}
	auditStore := &fakeAuditStore{}
	h := newTestHandler(t, svc, auditStore, "")

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/audit-logs", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if auditStore.lastFilter.Limit != 20 {
		t.Fatalf("既定の limit は 20 のはず: got %d", auditStore.lastFilter.Limit)
	}
	var body map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("JSON を解釈できない: %v", err)
	}
	if string(body["items"]) != "[]" {
		t.Fatalf("items は空配列のはず: %s", body["items"])
	}
	if string(body["next_cursor"]) != "null" {
		t.Fatalf("next_cursor は null のはず: %s", body["next_cursor"])
	}
}

func TestListAuditLogsInvalidLimit(t *testing.T) {
	// Arrange
	admin := testUser("admin@example.com", user.RoleAdmin)
	svc := &fakeUserService{users: map[string]user.User{admin.Email: admin}}
	auditStore := &fakeAuditStore{}
	h := newTestHandler(t, svc, auditStore, "")

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/audit-logs?limit=500", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("400 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	body := decodeError(t, rec)
	if body.Error.Code != "validation_failed" {
		t.Fatalf("code は validation_failed のはず: got %q", body.Error.Code)
	}
	if len(body.Error.Details) != 1 || body.Error.Details[0].Field != "limit" || body.Error.Details[0].Reason != "invalid" {
		t.Fatalf("details が違う: %+v", body.Error.Details)
	}
	if auditStore.called {
		t.Fatal("limit が不正なら保存先を呼ばない")
	}
}

func TestListAuditLogsInvalidCursor(t *testing.T) {
	// Arrange
	admin := testUser("admin@example.com", user.RoleAdmin)
	svc := &fakeUserService{users: map[string]user.User{admin.Email: admin}}
	auditStore := &fakeAuditStore{err: platform.ErrInvalidCursor}
	h := newTestHandler(t, svc, auditStore, "")

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/audit-logs?cursor=unknown", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("400 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	body := decodeError(t, rec)
	if body.Error.Code != "validation_failed" {
		t.Fatalf("code は validation_failed のはず: got %q", body.Error.Code)
	}
	if len(body.Error.Details) != 1 || body.Error.Details[0].Field != "cursor" || body.Error.Details[0].Reason != "invalid" {
		t.Fatalf("details が違う: %+v", body.Error.Details)
	}
}

func TestListAuditLogsStoreErrorIs500(t *testing.T) {
	// Arrange
	admin := testUser("admin@example.com", user.RoleAdmin)
	svc := &fakeUserService{users: map[string]user.User{admin.Email: admin}}
	auditStore := &fakeAuditStore{err: errors.New("DB の接続に失敗した")}
	h := newTestHandler(t, svc, auditStore, "")

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/audit-logs", "admin@example.com", "")

	// Assert
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("500 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	body := decodeError(t, rec)
	if body.Error.Code != "internal" {
		t.Fatalf("code は internal のはず: got %q", body.Error.Code)
	}
	if body.Error.Message == "DB の接続に失敗した" {
		t.Fatal("内部のエラー文言を応答に出さない")
	}
}
