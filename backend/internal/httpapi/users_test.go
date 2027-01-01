package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"example.com/order-inventory-saas/internal/platform"
	"example.com/order-inventory-saas/internal/user"
)

func TestMeReturnsIdentity(t *testing.T) {
	cases := []struct {
		name string
		role user.Role
	}{
		{"admin", user.RoleAdmin},
		{"sales", user.RoleSales},
		{"warehouse", user.RoleWarehouse},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			u := testUser("me@example.com", tc.role)
			svc := &fakeUserService{users: map[string]user.User{u.Email: u}}
			h := newTestHandler(t, svc, nil, "")

			// Act
			rec := do(t, h, http.MethodGet, "/api/v1/me", "me@example.com", "")

			// Assert
			if rec.Code != http.StatusOK {
				t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
			}
			var body struct {
				ID       string    `json:"id"`
				TenantID string    `json:"tenant_id"`
				Email    string    `json:"email"`
				Role     user.Role `json:"role"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatalf("JSON を解釈できない: %v", err)
			}
			if body.ID != u.ID || body.TenantID != u.TenantID || body.Email != u.Email || body.Role != tc.role {
				t.Fatalf("自分の情報が違う: %+v", body)
			}
		})
	}
}

func TestHealthzReturnsOK(t *testing.T) {
	// Arrange
	h := newTestHandler(t, &fakeUserService{}, nil, "")

	// Act
	rec := do(t, h, http.MethodGet, "/healthz", "", "")

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d", rec.Code)
	}
	if rec.Body.String() != "ok" {
		t.Fatalf("本文は ok のはず: got %q", rec.Body.String())
	}
}

func TestAdminOnlyEndpointsRejectOtherRoles(t *testing.T) {
	users := map[string]user.User{
		"admin@example.com":     testUser("admin@example.com", user.RoleAdmin),
		"sales@example.com":     testUser("sales@example.com", user.RoleSales),
		"warehouse@example.com": testUser("warehouse@example.com", user.RoleWarehouse),
	}

	cases := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{"GET /users", http.MethodGet, "/api/v1/users", ""},
		{"POST /users", http.MethodPost, "/api/v1/users", `{"email":"new@example.com","display_name":"新規","role":"sales"}`},
		{"PATCH /users/{id}", http.MethodPatch, "/api/v1/users/id-sales@example.com", `{"display_name":"変更"}`},
		{"GET /audit-logs", http.MethodGet, "/api/v1/audit-logs", ""},
	}

	for _, tc := range cases {
		for _, email := range []string{"sales@example.com", "warehouse@example.com"} {
			t.Run(tc.name+"/"+email, func(t *testing.T) {
				// Arrange
				svc := &fakeUserService{users: users}
				h := newTestHandler(t, svc, nil, "")

				// Act
				rec := do(t, h, tc.method, tc.path, email, tc.body)

				// Assert
				if rec.Code != http.StatusForbidden {
					t.Fatalf("403 のはず: got %d (%s)", rec.Code, rec.Body.String())
				}
				body := decodeError(t, rec)
				if body.Error.Code != "forbidden" {
					t.Fatalf("code は forbidden のはず: got %q", body.Error.Code)
				}
				if svc.listCalled || svc.inviteCalled || svc.updateCalled {
					t.Fatal("権限のないロールでは業務層を呼ばない")
				}
			})
		}
	}
}

func TestUnauthenticatedErrorFormat(t *testing.T) {
	// Arrange
	h := newTestHandler(t, &fakeUserService{}, nil, "")

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/me", "", "")

	// Assert
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("401 のはず: got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type が違う: %q", ct)
	}
	body := decodeError(t, rec)
	if body.Error.Code != "unauthenticated" || body.Error.Message == "" {
		t.Fatalf("エラー形式が違う: %+v", body.Error)
	}
}

func TestListUsers(t *testing.T) {
	t.Run("既定の limit は 20 で next_cursor は null", func(t *testing.T) {
		// Arrange
		admin := testUser("admin@example.com", user.RoleAdmin)
		items := []user.User{testUser("a@example.com", user.RoleSales)}
		svc := &fakeUserService{
			users:     map[string]user.User{admin.Email: admin},
			listItems: items,
		}
		h := newTestHandler(t, svc, nil, "")

		// Act
		rec := do(t, h, http.MethodGet, "/api/v1/users", "admin@example.com", "")

		// Assert
		if rec.Code != http.StatusOK {
			t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
		}
		if svc.listParams.Limit != 20 || svc.listParams.Cursor != "" {
			t.Fatalf("既定のページ指定が違う: %+v", svc.listParams)
		}
		if svc.listActor.UserID != admin.ID || svc.listActor.TenantID != admin.TenantID || svc.listActor.Role != user.RoleAdmin {
			t.Fatalf("Actor が違う: %+v", svc.listActor)
		}
		var body struct {
			Items      []user.User `json:"items"`
			NextCursor *string     `json:"next_cursor"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("JSON を解釈できない: %v", err)
		}
		if len(body.Items) != 1 || body.Items[0].ID != items[0].ID {
			t.Fatalf("items が違う: %+v", body.Items)
		}
		if body.NextCursor != nil {
			t.Fatalf("next_cursor は null のはず: %v", *body.NextCursor)
		}
	})

	t.Run("limit と cursor を業務層に渡し next_cursor を返す", func(t *testing.T) {
		// Arrange
		admin := testUser("admin@example.com", user.RoleAdmin)
		svc := &fakeUserService{
			users:     map[string]user.User{admin.Email: admin},
			listItems: []user.User{testUser("b@example.com", user.RoleSales)},
			listNext:  "id-b@example.com",
		}
		h := newTestHandler(t, svc, nil, "")

		// Act
		rec := do(t, h, http.MethodGet, "/api/v1/users?limit=30&cursor=id-a%40example.com", "admin@example.com", "")

		// Assert
		if rec.Code != http.StatusOK {
			t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
		}
		if svc.listParams.Limit != 30 || svc.listParams.Cursor != "id-a@example.com" {
			t.Fatalf("ページ指定が違う: %+v", svc.listParams)
		}
		var body struct {
			NextCursor *string `json:"next_cursor"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("JSON を解釈できない: %v", err)
		}
		if body.NextCursor == nil || *body.NextCursor != "id-b@example.com" {
			t.Fatalf("next_cursor が違う: %v", body.NextCursor)
		}
	})

	t.Run("items が空なら空配列で返す", func(t *testing.T) {
		// Arrange
		admin := testUser("admin@example.com", user.RoleAdmin)
		svc := &fakeUserService{users: map[string]user.User{admin.Email: admin}}
		h := newTestHandler(t, svc, nil, "")

		// Act
		rec := do(t, h, http.MethodGet, "/api/v1/users", "admin@example.com", "")

		// Assert
		if rec.Code != http.StatusOK {
			t.Fatalf("200 のはず: got %d", rec.Code)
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
	})
}

func TestListUsersInvalidLimit(t *testing.T) {
	cases := []string{"abc", "0", "101", "-1", "1.5", "%205"}

	for _, raw := range cases {
		t.Run(raw, func(t *testing.T) {
			// Arrange
			admin := testUser("admin@example.com", user.RoleAdmin)
			svc := &fakeUserService{users: map[string]user.User{admin.Email: admin}}
			h := newTestHandler(t, svc, nil, "")

			// Act
			rec := do(t, h, http.MethodGet, "/api/v1/users?limit="+raw, "admin@example.com", "")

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
			if svc.listCalled {
				t.Fatal("limit が不正なら業務層を呼ばない")
			}
		})
	}
}

func TestListUsersInvalidCursor(t *testing.T) {
	// Arrange
	admin := testUser("admin@example.com", user.RoleAdmin)
	svc := &fakeUserService{
		users:   map[string]user.User{admin.Email: admin},
		listErr: platform.ErrInvalidCursor,
	}
	h := newTestHandler(t, svc, nil, "")

	// Act
	rec := do(t, h, http.MethodGet, "/api/v1/users?cursor=unknown", "admin@example.com", "")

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

func TestInviteUser(t *testing.T) {
	// Arrange
	admin := testUser("admin@example.com", user.RoleAdmin)
	created := testUser("new@example.com", user.RoleSales)
	created.ID = "new-id"
	svc := &fakeUserService{
		users:        map[string]user.User{admin.Email: admin},
		inviteResult: created,
	}
	h := newTestHandler(t, svc, nil, "")

	// Act
	rec := do(t, h, http.MethodPost, "/api/v1/users", "admin@example.com",
		`{"email":"New@Example.com","display_name":"新規 太郎","role":"sales"}`)

	// Assert
	if rec.Code != http.StatusCreated {
		t.Fatalf("201 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if !svc.inviteCalled {
		t.Fatal("業務層が呼ばれるはず")
	}
	wantIn := user.InviteInput{Email: "New@Example.com", DisplayName: "新規 太郎", Role: user.RoleSales}
	if svc.inviteInput != wantIn {
		t.Fatalf("入力が違う: %+v", svc.inviteInput)
	}
	if svc.inviteActor.UserID != admin.ID || svc.inviteActor.TenantID != admin.TenantID {
		t.Fatalf("Actor が違う: %+v", svc.inviteActor)
	}
	var body user.User
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("JSON を解釈できない: %v", err)
	}
	if body.ID != "new-id" || body.Email != "new@example.com" || body.Role != user.RoleSales {
		t.Fatalf("返したユーザーが違う: %+v", body)
	}
}

func TestInviteUserBadJSONIs400(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"壊れた JSON", `{"email":`},
		{"空の本文", ``},
		{"未知の項目", `{"email":"a@example.com","display_name":"a","role":"sales","extra":1}`},
		{"型が違う", `{"email":"a@example.com","display_name":"a","role":123}`},
		{"JSON の後に余分なデータ", `{"email":"a@example.com","display_name":"a","role":"sales"}{"x":1}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			admin := testUser("admin@example.com", user.RoleAdmin)
			svc := &fakeUserService{users: map[string]user.User{admin.Email: admin}}
			h := newTestHandler(t, svc, nil, "")

			// Act
			rec := do(t, h, http.MethodPost, "/api/v1/users", "admin@example.com", tc.body)

			// Assert
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("400 のはず: got %d (%s)", rec.Code, rec.Body.String())
			}
			body := decodeError(t, rec)
			if body.Error.Code != "validation_failed" {
				t.Fatalf("code は validation_failed のはず: got %q", body.Error.Code)
			}
			if svc.inviteCalled {
				t.Fatal("JSON が不正なら業務層を呼ばない")
			}
		})
	}
}

func TestServiceErrorsAreMappedToHTTP(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
		wantDetail *user.ValidationError
	}{
		{"権限がない", user.ErrForbidden, http.StatusForbidden, "forbidden", nil},
		{"見つからない", user.ErrNotFound, http.StatusNotFound, "not_found", nil},
		{"入力が正しくない", user.ErrValidation, http.StatusBadRequest, "validation_failed", nil},
		{"項目の検証エラー", &user.ValidationError{Field: "email", Reason: "invalid"}, http.StatusBadRequest, "validation_failed", &user.ValidationError{Field: "email", Reason: "invalid"}},
		{"すでにいる", user.ErrConflict, http.StatusConflict, "already_exists", nil},
		{"自分自身の変更", user.ErrSelfChange, http.StatusConflict, "invalid_transition", nil},
		{"最後の管理者", user.ErrLastAdmin, http.StatusConflict, "invalid_transition", nil},
		{"想定外のエラー", errors.New("DB の中身に関わるエラー"), http.StatusInternalServerError, "internal", nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			admin := testUser("admin@example.com", user.RoleAdmin)
			svc := &fakeUserService{
				users:     map[string]user.User{admin.Email: admin},
				inviteErr: tc.err,
			}
			h := newTestHandler(t, svc, nil, "")

			// Act
			rec := do(t, h, http.MethodPost, "/api/v1/users", "admin@example.com",
				`{"email":"a@example.com","display_name":"a","role":"sales"}`)

			// Assert
			if rec.Code != tc.wantStatus {
				t.Fatalf("%d のはず: got %d (%s)", tc.wantStatus, rec.Code, rec.Body.String())
			}
			body := decodeError(t, rec)
			if body.Error.Code != tc.wantCode {
				t.Fatalf("code は %q のはず: got %q", tc.wantCode, body.Error.Code)
			}
			if body.Error.Message == "" {
				t.Fatal("message は空にしない")
			}
			if tc.wantDetail != nil {
				if len(body.Error.Details) != 1 || body.Error.Details[0] != *tc.wantDetail {
					t.Fatalf("details が違う: %+v", body.Error.Details)
				}
			}
			if tc.wantStatus == http.StatusConflict {
				if body.Error.Message != tc.err.Error() {
					t.Fatalf("message はエラー文言のはず: got %q want %q", body.Error.Message, tc.err.Error())
				}
			}
			if tc.wantStatus == http.StatusInternalServerError && body.Error.Message == tc.err.Error() {
				t.Fatal("内部のエラー文言を応答に出さない")
			}
		})
	}
}

func TestUpdateUser(t *testing.T) {
	// Arrange
	admin := testUser("admin@example.com", user.RoleAdmin)
	target := testUser("target@example.com", user.RoleWarehouse)
	target.DisplayName = "新しい名前"
	svc := &fakeUserService{
		users:        map[string]user.User{admin.Email: admin},
		updateResult: target,
	}
	h := newTestHandler(t, svc, nil, "")

	// Act
	rec := do(t, h, http.MethodPatch, "/api/v1/users/target-id", "admin@example.com",
		`{"display_name":"新しい名前","role":"warehouse","status":"active"}`)

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if svc.updateID != "target-id" {
		t.Fatalf("ID が違う: got %q", svc.updateID)
	}
	if svc.updateInput.DisplayName == nil || *svc.updateInput.DisplayName != "新しい名前" {
		t.Fatalf("display_name が違う: %+v", svc.updateInput)
	}
	if svc.updateInput.Role == nil || *svc.updateInput.Role != user.RoleWarehouse {
		t.Fatalf("role が違う: %+v", svc.updateInput)
	}
	if svc.updateInput.Status == nil || *svc.updateInput.Status != user.StatusActive {
		t.Fatalf("status が違う: %+v", svc.updateInput)
	}
	var body user.User
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("JSON を解釈できない: %v", err)
	}
	if body.ID != target.ID || body.DisplayName != "新しい名前" {
		t.Fatalf("返したユーザーが違う: %+v", body)
	}
}

func TestUpdateUserPartialKeepsNil(t *testing.T) {
	// Arrange
	admin := testUser("admin@example.com", user.RoleAdmin)
	target := testUser("target@example.com", user.RoleSales)
	svc := &fakeUserService{
		users:        map[string]user.User{admin.Email: admin},
		updateResult: target,
	}
	h := newTestHandler(t, svc, nil, "")

	// Act
	rec := do(t, h, http.MethodPatch, "/api/v1/users/target-id", "admin@example.com", `{"role":"sales"}`)

	// Assert
	if rec.Code != http.StatusOK {
		t.Fatalf("200 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if svc.updateInput.DisplayName != nil || svc.updateInput.Status != nil {
		t.Fatalf("指定しなかった項目は nil のはず: %+v", svc.updateInput)
	}
	if svc.updateInput.Role == nil || *svc.updateInput.Role != user.RoleSales {
		t.Fatalf("role が違う: %+v", svc.updateInput)
	}
}

func TestUpdateUserErrors(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   string
	}{
		{"見つからない", user.ErrNotFound, http.StatusNotFound, "not_found"},
		{"自分自身の変更", user.ErrSelfChange, http.StatusConflict, "invalid_transition"},
		{"最後の管理者", user.ErrLastAdmin, http.StatusConflict, "invalid_transition"},
		{"項目の検証エラー", &user.ValidationError{Field: "role", Reason: "invalid"}, http.StatusBadRequest, "validation_failed"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Arrange
			admin := testUser("admin@example.com", user.RoleAdmin)
			svc := &fakeUserService{
				users:     map[string]user.User{admin.Email: admin},
				updateErr: tc.err,
			}
			h := newTestHandler(t, svc, nil, "")

			// Act
			rec := do(t, h, http.MethodPatch, "/api/v1/users/target-id", "admin@example.com", `{"role":"sales"}`)

			// Assert
			if rec.Code != tc.wantStatus {
				t.Fatalf("%d のはず: got %d (%s)", tc.wantStatus, rec.Code, rec.Body.String())
			}
			if body := decodeError(t, rec); body.Error.Code != tc.wantCode {
				t.Fatalf("code は %q のはず: got %q", tc.wantCode, body.Error.Code)
			}
		})
	}
}

func TestUpdateUserBadJSONIs400(t *testing.T) {
	// Arrange
	admin := testUser("admin@example.com", user.RoleAdmin)
	svc := &fakeUserService{users: map[string]user.User{admin.Email: admin}}
	h := newTestHandler(t, svc, nil, "")

	// Act
	rec := do(t, h, http.MethodPatch, "/api/v1/users/target-id", "admin@example.com", `{"unknown":true}`)

	// Assert
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("400 のはず: got %d (%s)", rec.Code, rec.Body.String())
	}
	if body := decodeError(t, rec); body.Error.Code != "validation_failed" {
		t.Fatalf("code は validation_failed のはず: got %q", body.Error.Code)
	}
	if svc.updateCalled {
		t.Fatal("JSON が不正なら業務層を呼ばない")
	}
}
