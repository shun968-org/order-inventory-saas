package product

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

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

// productColumns は products の SELECT の列。scanProduct の順番とそろえる。
const productColumns = `id, tenant_id, code, name, unit, list_price, tax_rate, status, created_at, updated_at`

// scanProduct は 1 行を Product に読み取る。
func scanProduct(row pgx.Row) (Product, error) {
	var p Product
	var status string
	if err := row.Scan(&p.ID, &p.TenantID, &p.Code, &p.Name, &p.Unit, &p.ListPrice, &p.TaxRate, &status, &p.CreatedAt, &p.UpdatedAt); err != nil {
		return Product{}, err
	}
	p.Status = Status(status)
	return p, nil
}

// Get はテナントの商品を返す。なければ(他テナントの ID でも)ErrNotFound。
func (s *PostgresStore) Get(ctx context.Context, tenantID, id string) (Product, error) {
	if !platform.IsUUID(id) {
		return Product{}, ErrNotFound
	}
	var p Product
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		var err error
		p, err = scanProduct(tx.QueryRow(ctx,
			`SELECT `+productColumns+` FROM products WHERE tenant_id = $1 AND id = $2`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	if err != nil {
		return Product{}, err
	}
	return p, nil
}

// List はテナントの商品を created_at ASC, id ASC で返す。
// メモリ実装と同じく、Limit は既定 20・最大 100、Cursor は直前のページの最後の ID。
func (s *PostgresStore) List(ctx context.Context, tenantID string, p ListParams) ([]Product, string, error) {
	limit := p.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	var items []Product
	var nextCursor string
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		args := []any{}
		pageCond := ""
		if p.Cursor != "" {
			if !platform.IsUUID(p.Cursor) {
				return platform.ErrInvalidCursor
			}
			var cursorCreatedAt time.Time
			err := tx.QueryRow(ctx,
				`SELECT created_at FROM products WHERE tenant_id = $1 AND id = $2`, p.Cursor,
			).Scan(&cursorCreatedAt)
			if errors.Is(err, pgx.ErrNoRows) {
				return platform.ErrInvalidCursor
			}
			if err != nil {
				return fmt.Errorf("カーソルの商品を取得できない: %w", err)
			}
			args = append(args, cursorCreatedAt, p.Cursor)
			pageCond = " AND (created_at, id) > ($2, $3)"
		}
		args = append(args, limit+1)
		rows, err := tx.Query(ctx,
			`SELECT `+productColumns+` FROM products
			 WHERE tenant_id = $1`+pageCond+`
			 ORDER BY created_at ASC, id ASC
			 LIMIT $`+fmt.Sprint(len(args)+1),
			args...,
		)
		if err != nil {
			return fmt.Errorf("商品を取得できない: %w", err)
		}
		defer rows.Close()

		products := make([]Product, 0, limit+1)
		for rows.Next() {
			item, err := scanProduct(rows)
			if err != nil {
				return fmt.Errorf("商品を読み取れない: %w", err)
			}
			products = append(products, item)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("商品を読み取れない: %w", err)
		}
		if len(products) > limit {
			items = products[:limit]
			nextCursor = items[limit-1].ID
		} else {
			items = products
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if items == nil {
		items = []Product{}
	}
	return items, nextCursor, nil
}

// Create は商品を作り、同じトランザクションで監査ログを記録する。
// 同じコードの商品がいれば ErrConflict。
func (s *PostgresStore) Create(ctx context.Context, tenantID string, p Product, entry audit.Entry) error {
	return s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO products (tenant_id, id, code, name, unit, list_price, tax_rate, status, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			p.ID, p.Code, p.Name, p.Unit, p.ListPrice, p.TaxRate, string(p.Status), p.CreatedAt, p.UpdatedAt,
		)
		if err != nil {
			if isUniqueViolation(err) {
				return ErrConflict
			}
			return fmt.Errorf("商品を登録できない: %w", err)
		}
		if err := audit.InsertTx(ctx, tx, entry); err != nil {
			return fmt.Errorf("監査ログを記録できない: %w", err)
		}
		return nil
	})
}

// Update は商品を更新し、同じトランザクションで監査ログを記録する。
// テナントに商品がいなければ(他テナントの ID でも)ErrNotFound、同じコードがいれば ErrConflict。
func (s *PostgresStore) Update(ctx context.Context, tenantID string, p Product, entry audit.Entry) error {
	if !platform.IsUUID(p.ID) {
		return ErrNotFound
	}
	return s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE products
			 SET code = $2, name = $3, unit = $4, list_price = $5, tax_rate = $6, status = $7, updated_at = $8
			 WHERE tenant_id = $1 AND id = $9`,
			p.Code, p.Name, p.Unit, p.ListPrice, p.TaxRate, string(p.Status), p.UpdatedAt, p.ID,
		)
		if err != nil {
			if isUniqueViolation(err) {
				return ErrConflict
			}
			return fmt.Errorf("商品を更新できない: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		if err := audit.InsertTx(ctx, tx, entry); err != nil {
			return fmt.Errorf("監査ログを記録できない: %w", err)
		}
		return nil
	})
}

// isUniqueViolation は、Postgres の一意制約違反(23505)かを返す。
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
