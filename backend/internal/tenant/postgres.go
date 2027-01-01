package tenant

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/platform"
)

// PostgresStore は Store の Postgres 実装。
type PostgresStore struct {
	db *platform.DB
}

// NewPostgresStore は DB を使う PostgresStore を作る。
func NewPostgresStore(db *platform.DB) *PostgresStore {
	return &PostgresStore{db: db}
}

// Create はテナントを作り、同じトランザクションで監査ログを記録する。
// テナントはまだ tenant_id で絞れないため、WrapTenantTx で監査ログを書く。
func (s *PostgresStore) Create(ctx context.Context, t Tenant, entry audit.Entry) error {
	tx, err := s.db.Pool().Begin(ctx)
	if err != nil {
		return fmt.Errorf("トランザクションを始められない: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx,
		`INSERT INTO tenants (id, name, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5)`,
		t.ID, t.Name, t.Status, t.CreatedAt, t.UpdatedAt,
	); err != nil {
		return fmt.Errorf("テナントを登録できない: %w", err)
	}
	if entry.TenantID == "" {
		entry.TenantID = t.ID
	}
	if err := audit.InsertTx(ctx, platform.WrapTenantTx(tx, t.ID), entry); err != nil {
		return fmt.Errorf("監査ログを記録できない: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("トランザクションをコミットできない: %w", err)
	}
	return nil
}

// GetByID は ID のテナントを返す。なければ ErrNotFound。
func (s *PostgresStore) GetByID(ctx context.Context, id string) (Tenant, error) {
	var t Tenant
	err := s.db.Pool().QueryRow(ctx,
		`SELECT id, name, status, created_at, updated_at FROM tenants WHERE id = $1`, id,
	).Scan(&t.ID, &t.Name, &t.Status, &t.CreatedAt, &t.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Tenant{}, ErrNotFound
	}
	if err != nil {
		return Tenant{}, fmt.Errorf("テナントを取得できない: %w", err)
	}
	return t, nil
}

// Any はテナントが 1 件以上あるかを返す。
func (s *PostgresStore) Any(ctx context.Context) (bool, error) {
	var exists bool
	if err := s.db.Pool().QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM tenants)`,
	).Scan(&exists); err != nil {
		return false, fmt.Errorf("テナントの有無を確認できない: %w", err)
	}
	return exists, nil
}
