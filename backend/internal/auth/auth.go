// Package auth は、リクエストの認証(誰か)と認可(その人にその操作が許されるか)を行う。
package auth

import (
	"context"

	"example.com/order-inventory-saas/internal/user"
)

// UserFinder は、ログインしたメールからユーザーを引く境界。
// 保存先の実装は user パッケージにある。
type UserFinder interface {
	FindByEmail(ctx context.Context, email string) (user.User, error)
}

// Identity は認証済みのリクエストのユーザー。
type Identity struct {
	UserID   string
	TenantID string
	Email    string
	Role     user.Role
}

type identityKey struct{}

// IdentityFromContext は、ミドルウェアが入れた Identity を取り出す。
func IdentityFromContext(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(identityKey{}).(Identity)
	return id, ok
}

// withIdentity は context に Identity を入れる。
func withIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, identityKey{}, id)
}
