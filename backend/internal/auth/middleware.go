package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"example.com/order-inventory-saas/internal/user"
)

// Middleware は、ALB の OIDC ヘッダから email を取り出し、UserFinder でユーザーを引いて
// ルートごとに許可されたロールかを判定する。結果は slog で出す。
// devEmail は AUTH_DEV_EMAIL の値で、ヘッダがないときだけ使う(ローカル開発専用)。
func Middleware(finder UserFinder, devEmail string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// ヘルスチェックは認証・認可なしで通す。
		if isPublic(r.Method, r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}

		ctx := r.Context()
		email, err := resolveEmail(r.Header.Get("x-amzn-oidc-data"), devEmail)
		if err != nil {
			logAuthz(ctx, "", "", r, false, "unauthenticated")
			writeAuthError(w, http.StatusUnauthorized, "unauthenticated", "認証されていない")
			return
		}

		roles, ok := allowedRoles(r.Method, r.URL.Path)
		if !ok {
			logAuthz(ctx, email, "", r, false, "no rule")
			writeAuthError(w, http.StatusForbidden, "forbidden", "権限がない")
			return
		}

		u, err := finder.FindByEmail(ctx, email)
		if errors.Is(err, user.ErrNotFound) {
			logAuthz(ctx, email, "", r, false, "unregistered")
			writeAuthError(w, http.StatusForbidden, "forbidden", "権限がない")
			return
		}
		if err != nil {
			slog.ErrorContext(ctx, "認証のためのユーザー取得に失敗した", "error", err)
			logAuthz(ctx, email, "", r, false, "lookup failed")
			writeAuthError(w, http.StatusInternalServerError, "internal", "サーバーエラー")
			return
		}

		if u.Status != user.StatusActive {
			logAuthz(ctx, email, u.Role, r, false, "inactive")
			writeAuthError(w, http.StatusForbidden, "forbidden", "権限がない")
			return
		}

		if !hasRole(roles, u.Role) {
			logAuthz(ctx, email, u.Role, r, false, "role not allowed")
			writeAuthError(w, http.StatusForbidden, "forbidden", "権限がない")
			return
		}

		logAuthz(ctx, email, u.Role, r, true, "")
		id := Identity{
			UserID:   u.ID,
			TenantID: u.TenantID,
			Email:    u.Email,
			Role:     u.Role,
		}
		next.ServeHTTP(w, r.WithContext(withIdentity(ctx, id)))
	})
}

// resolveEmail は、x-amzn-oidc-data ヘッダから email を取り出す。ヘッダが空なら devEmail を使う。
// ヘッダがあるのに解釈できないときは、devEmail に落とさずエラーにする。
func resolveEmail(header, devEmail string) (string, error) {
	if header != "" {
		return emailFromOIDCHeader(header)
	}
	email := user.NormalizeEmail(devEmail)
	if email == "" {
		return "", errors.New("メールが空")
	}
	return email, nil
}

// emailFromOIDCHeader は、ALB が付ける x-amzn-oidc-data(JWT)のペイロードから email を取り出す。
// 本番は ALB が署名を検証する。ここではペイロードの email だけを使い、署名は検証しない。
func emailFromOIDCHeader(header string) (string, error) {
	parts := strings.Split(header, ".")
	if len(parts) < 2 || parts[1] == "" {
		return "", errors.New("JWT の形ではない")
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return "", errors.New("ペイロードを base64url で解釈できない")
	}
	var claims struct {
		Email string `json:"email"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil {
		return "", errors.New("ペイロードの JSON を解釈できない")
	}
	email := user.NormalizeEmail(claims.Email)
	if email == "" {
		return "", errors.New("email クレームがない")
	}
	return email, nil
}

// hasRole は、ロールの集合に role が含まれるかを返す。
func hasRole(roles []user.Role, role user.Role) bool {
	for _, r := range roles {
		if r == role {
			return true
		}
	}
	return false
}

// logAuthz は認可の結果を出す。メール、ロール、メソッド、パス、許可されたかだけを出し、
// DB の中身やトークンは出さない。
func logAuthz(ctx context.Context, email string, role user.Role, r *http.Request, allowed bool, reason string) {
	attrs := []any{
		"email", email,
		"role", string(role),
		"method", r.Method,
		"path", r.URL.Path,
		"allowed", allowed,
	}
	if reason != "" {
		attrs = append(attrs, "reason", reason)
	}
	slog.InfoContext(ctx, "認可の結果", attrs...)
}

// writeAuthError は、認証・認可のエラーを API のエラー形式で返す。
func writeAuthError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"code":    code,
			"message": message,
		},
	})
}
