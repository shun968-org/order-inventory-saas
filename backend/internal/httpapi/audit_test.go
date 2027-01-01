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
