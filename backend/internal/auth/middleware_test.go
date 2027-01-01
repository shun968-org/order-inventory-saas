package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"example.com/order-inventory-saas/internal/user"
)

// fakeFinder は UserFinder のテスト用の実装。
type fakeFinder struct {
	users   map[string]user.User
	findErr error
}

func (f *fakeFinder) FindByEmail(_ context.Context, email string) (user.User, error) {
	if f.findErr != nil {
		return user.User{}, f.findErr
	}
	u, ok := f.users[user.NormalizeEmail(email)]
	if !ok {
		return user.User{}, user.ErrNotFound
	}
	return u, nil
}

// oidcHeader は、ALB が付ける x-amzn-oidc-data と同じ形の JWT を作る。
// 署名は検証しないので、中身は適当でよい。
func oidcHeader(email string) string {
	payload, _ := json.Marshal(map[string]string{"email": email})
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`))
	return header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".signature"
}

// identityRecorder は、ミドルウェアが入れた Identity を記録して 200 を返す next ハンドラ。
type identityRecorder struct {
	called   bool
	identity Identity
	ok       bool
}

func (r *identityRecorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.called = true
	r.identity, r.ok = IdentityFromContext(req.Context())
	w.WriteHeader(http.StatusOK)
}

func newTestUser(email string, role user.Role, status user.Status) user.User {
	return user.User{
		ID:       "u-" + email,
		TenantID: "t-1",
		Email:    user.NormalizeEmail(email),
		Role:     role,
		Status:   status,
	}
}

// doRequest はリクエストを送る。header が空なら x-amzn-oidc-data を付けない。
func doRequest(t *testing.T, h http.Handler, method, path, header string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if header != "" {
		req.Header.Set("x-amzn-oidc-data", header)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// errorCode はエラー応答の code を返す。
func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("エラーの JSON を解釈できない: %v (%s)", err, rec.Body.String())
	}
	return body.Error.Code
}

func TestHealthzWithoutAuth(t *testing.T) {
	// Arrange
	finder := &fakeFinder{}
	next := &identityRecorder{}
	h := Middleware(finder, "", next)

	// Act
	rec := doRequest(t, h, http.MethodGet, "/healthz", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("ヘルスチェックは認証なしで 200 のはず: got %d", rec.Code)
	}
	if !next.called {
		t.Fatal("ヘルスチェックは next に渡るはず")
	}
	if next.ok {
		t.Fatal("ヘルスチェックには Identity を入れない")
	}
}

func TestHeaderEmailIsUsed(t *testing.T) {
	// Arrange
	u := newTestUser("sales@example.com", user.RoleSales, user.StatusActive)
	finder := &fakeFinder{users: map[string]user.User{u.Email: u}}
	next := &identityRecorder{}
	h := Middleware(finder, "dev@example.com", next)

	// Act
	rec := doRequest(t, h, http.MethodGet, "/api/v1/me", oidcHeader("Sales@Example.com"))

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if !next.called || !next.ok {
		t.Fatal("Identity が context に入るはず")
	}
	want := Identity{UserID: u.ID, TenantID: u.TenantID, Email: u.Email, Role: user.RoleSales}
	if next.identity != want {
		t.Fatalf("Identity が違う: got %+v want %+v", next.identity, want)
	}
}

func TestDevEmailFallback(t *testing.T) {
	// Arrange
	u := newTestUser("dev@example.com", user.RoleWarehouse, user.StatusActive)
	finder := &fakeFinder{users: map[string]user.User{u.Email: u}}
	next := &identityRecorder{}
	h := Middleware(finder, "Dev@Example.com", next)

	// Act
	rec := doRequest(t, h, http.MethodGet, "/api/v1/me", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("devEmail で認証されて 200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if !next.called || next.identity.Email != "dev@example.com" {
		t.Fatalf("devEmail の Identity が入るはず: %+v", next.identity)
	}
}

func TestUnauthenticatedIs401(t *testing.T) {
	// Arrange
	finder := &fakeFinder{}
	valid := newTestUser("admin@example.com", user.RoleAdmin, user.StatusActive)
	finder.users = map[string]user.User{valid.Email: valid}

	cases := []struct {
		name     string
		header   string
		devEmail string
	}{
		{"ヘッダも devEmail も空", "", ""},
		{"JWT の形でない", "not-a-jwt", "admin@example.com"},
		{"ペイロードが base64url でない", "aaa.!!!.ccc", "admin@example.com"},
		{"ペイロードが JSON でない", "aaa." + base64.RawURLEncoding.EncodeToString([]byte("not-json")) + ".ccc", ""},
		{"email クレームがない", "aaa." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"x"}`)) + ".ccc", ""},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			next := &identityRecorder{}
			h := Middleware(finder, tc.devEmail, next)

			// Act
			rec := doRequest(t, h, http.MethodGet, "/api/v1/me", tc.header)

			// Assert
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("401 のはず: got %d (%s)", rec.Code, rec.Body.String())
			}
			if code := errorCode(t, rec); code != "unauthenticated" {
				t.Fatalf("code は unauthenticated のはず: got %q", code)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
				t.Fatalf("Content-Type が違う: %q", ct)
			}
			if next.called {
				t.Fatal("認証に失敗したら next を呼ばない")
			}
		})
	}
}

func TestUnregisteredUserIs403(t *testing.T) {
	// Arrange
	finder := &fakeFinder{users: map[string]user.User{}}
	next := &identityRecorder{}
	h := Middleware(finder, "", next)

	// Act
	rec := doRequest(t, h, http.MethodGet, "/api/v1/me", oidcHeader("stranger@example.com"))

	// Assert
	if rec.Code != http.StatusForbidden {
		t.Fatalf("未登録のユーザーは 403 のはず: got %d", rec.Code)
	}
	if code := errorCode(t, rec); code != "forbidden" {
		t.Fatalf("code は forbidden のはず: got %q", code)
	}
	if next.called {
		t.Fatal("next を呼ばない")
	}
}

func TestDisabledUserIs403(t *testing.T) {
	// Arrange
	u := newTestUser("admin@example.com", user.RoleAdmin, user.StatusDisabled)
	finder := &fakeFinder{users: map[string]user.User{u.Email: u}}
	next := &identityRecorder{}
	h := Middleware(finder, "", next)

	// Act
	rec := doRequest(t, h, http.MethodGet, "/api/v1/me", oidcHeader("admin@example.com"))

	// Assert
	if rec.Code != http.StatusForbidden {
		t.Fatalf("無効なユーザーは 403 のはず: got %d", rec.Code)
	}
	if next.called {
		t.Fatal("next を呼ばない")
	}
}

func TestFinderErrorIs500(t *testing.T) {
	// Arrange
	finder := &fakeFinder{findErr: errors.New("DB の接続に失敗した")}
	next := &identityRecorder{}
	h := Middleware(finder, "", next)

	// Act
	rec := doRequest(t, h, http.MethodGet, "/api/v1/me", oidcHeader("admin@example.com"))

	// Assert
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("500 のはず: got %d", rec.Code)
	}
	if code := errorCode(t, rec); code != "internal" {
		t.Fatalf("code は internal のはず: got %q", code)
	}
	if next.called {
		t.Fatal("next を呼ばない")
	}
}

func TestRoleNotAllowedIs403(t *testing.T) {
	cases := []struct {
		name   string
		method string
		path   string
		role   user.Role
	}{
		{"sales は GET /users 不可", http.MethodGet, "/api/v1/users", user.RoleSales},
		{"warehouse は GET /users 不可", http.MethodGet, "/api/v1/users", user.RoleWarehouse},
		{"sales は POST /users 不可", http.MethodPost, "/api/v1/users", user.RoleSales},
		{"warehouse は PATCH /users/{id} 不可", http.MethodPatch, "/api/v1/users/u-1", user.RoleWarehouse},
		{"sales は GET /audit-logs 不可", http.MethodGet, "/api/v1/audit-logs", user.RoleSales},
		{"warehouse は GET /audit-logs 不可", http.MethodGet, "/api/v1/audit-logs", user.RoleWarehouse},
		{"admin は未知のルート不可", http.MethodGet, "/api/v1/unknown", user.RoleAdmin},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			u := newTestUser("user@example.com", tc.role, user.StatusActive)
			finder := &fakeFinder{users: map[string]user.User{u.Email: u}}
			next := &identityRecorder{}
			h := Middleware(finder, "", next)

			// Act
			rec := doRequest(t, h, tc.method, tc.path, oidcHeader("user@example.com"))

			// Assert
			if rec.Code != http.StatusForbidden {
				t.Fatalf("403 のはず: got %d (%s)", rec.Code, rec.Body.String())
			}
			if code := errorCode(t, rec); code != "forbidden" {
				t.Fatalf("code は forbidden のはず: got %q", code)
			}
			if next.called {
				t.Fatal("next を呼ばない")
			}
		})
	}
}

func TestAllowedRolePassesToNext(t *testing.T) {
	cases := []struct {
		name   string
		method string
		path   string
		role   user.Role
	}{
		{"admin は GET /me", http.MethodGet, "/api/v1/me", user.RoleAdmin},
		{"sales は GET /me", http.MethodGet, "/api/v1/me", user.RoleSales},
		{"warehouse は GET /me", http.MethodGet, "/api/v1/me", user.RoleWarehouse},
		{"admin は GET /users", http.MethodGet, "/api/v1/users", user.RoleAdmin},
		{"admin は POST /users", http.MethodPost, "/api/v1/users", user.RoleAdmin},
		{"admin は PATCH /users/{id}", http.MethodPatch, "/api/v1/users/u-1", user.RoleAdmin},
		{"admin は GET /audit-logs", http.MethodGet, "/api/v1/audit-logs", user.RoleAdmin},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			u := newTestUser("user@example.com", tc.role, user.StatusActive)
			finder := &fakeFinder{users: map[string]user.User{u.Email: u}}
			next := &identityRecorder{}
			h := Middleware(finder, "", next)

			// Act
			rec := doRequest(t, h, tc.method, tc.path, oidcHeader("user@example.com"))

			// Assert
			if rec.Code != http.StatusOK {
				t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
			}
			if !next.called || !next.ok {
				t.Fatal("Identity が context に入るはず")
			}
			if next.identity.Role != tc.role || next.identity.UserID != u.ID || next.identity.TenantID != u.TenantID {
				t.Fatalf("Identity が違う: %+v", next.identity)
			}
		})
	}
}
