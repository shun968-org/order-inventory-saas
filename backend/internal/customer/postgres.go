package customer

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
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

// customerColumns は customers の SELECT の列。scanCustomer の順番とそろえる。
const customerColumns = `id, tenant_id, code, name, billing_address, closing_day, payment_terms_days, credit_limit, status, created_at, updated_at`

// scanCustomer は 1 行を Customer に読み取る。
func scanCustomer(row pgx.Row) (Customer, error) {
	var c Customer
	var status string
	if err := row.Scan(&c.ID, &c.TenantID, &c.Code, &c.Name, &c.BillingAddress,
		&c.ClosingDay, &c.PaymentTermsDays, &c.CreditLimit, &status, &c.CreatedAt, &c.UpdatedAt); err != nil {
		return Customer{}, err
	}
	c.Status = Status(status)
	return c, nil
}

// Get はテナントの取引先を単価つきで返す。なければ(他テナントの ID でも)ErrNotFound。
func (s *PostgresStore) Get(ctx context.Context, tenantID, id string) (Customer, error) {
	if !platform.IsUUID(id) {
		return Customer{}, ErrNotFound
	}
	var c Customer
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		var err error
		c, err = scanCustomer(tx.QueryRow(ctx,
			`SELECT `+customerColumns+` FROM customers WHERE tenant_id = $1 AND id = $2`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("取引先を取得できない: %w", err)
		}
		prices, err := loadPrices(ctx, tx, id)
		if err != nil {
			return err
		}
		c.Prices = prices
		return nil
	})
	if err != nil {
		return Customer{}, err
	}
	return c, nil
}

// loadPrices は取引先の単価を商品 ID の昇順で返す。
func loadPrices(ctx context.Context, tx platform.TenantTx, customerID string) ([]CustomerPrice, error) {
	rows, err := tx.Query(ctx,
		`SELECT product_id, unit_price FROM customer_prices
		 WHERE tenant_id = $1 AND customer_id = $2
		 ORDER BY product_id ASC`, customerID)
	if err != nil {
		return nil, fmt.Errorf("取引先の単価を取得できない: %w", err)
	}
	defer rows.Close()

	prices := []CustomerPrice{}
	for rows.Next() {
		var p CustomerPrice
		if err := rows.Scan(&p.ProductID, &p.UnitPrice); err != nil {
			return nil, fmt.Errorf("取引先の単価を読み取れない: %w", err)
		}
		prices = append(prices, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("取引先の単価を読み取れない: %w", err)
	}
	return prices, nil
}

// List はテナントの取引先を created_at ASC, id ASC で返す。
// メモリ実装と同じく、Limit は既定 20・最大 100、Cursor は直前のページの最後の ID。
func (s *PostgresStore) List(ctx context.Context, tenantID string, p ListParams) ([]Customer, string, error) {
	limit := p.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	var items []Customer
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
				`SELECT created_at FROM customers WHERE tenant_id = $1 AND id = $2`, p.Cursor,
			).Scan(&cursorCreatedAt)
			if errors.Is(err, pgx.ErrNoRows) {
				return platform.ErrInvalidCursor
			}
			if err != nil {
				return fmt.Errorf("カーソルの取引先を取得できない: %w", err)
			}
			args = append(args, cursorCreatedAt, p.Cursor)
			pageCond = " AND (created_at, id) > ($2, $3)"
		}
		args = append(args, limit+1)
		rows, err := tx.Query(ctx,
			`SELECT `+customerColumns+` FROM customers
			 WHERE tenant_id = $1`+pageCond+`
			 ORDER BY created_at ASC, id ASC
			 LIMIT $`+fmt.Sprint(len(args)+1),
			args...,
		)
		if err != nil {
			return fmt.Errorf("取引先を取得できない: %w", err)
		}
		defer rows.Close()

		customers := make([]Customer, 0, limit+1)
		for rows.Next() {
			c, err := scanCustomer(rows)
			if err != nil {
				return fmt.Errorf("取引先を読み取れない: %w", err)
			}
			customers = append(customers, c)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("取引先を読み取れない: %w", err)
		}
		if len(customers) > limit {
			items = customers[:limit]
			nextCursor = items[limit-1].ID
		} else {
			items = customers
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if items == nil {
		items = []Customer{}
	}
	return items, nextCursor, nil
}

// Create は取引先を作り、同じトランザクションで監査ログを記録する。
// 同じコードの取引先がいれば ErrConflict。
func (s *PostgresStore) Create(ctx context.Context, tenantID string, c Customer, entry audit.Entry) error {
	return s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO customers (tenant_id, id, code, name, billing_address, closing_day, payment_terms_days, credit_limit, status, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11)`,
			c.ID, c.Code, c.Name, c.BillingAddress, c.ClosingDay, c.PaymentTermsDays, c.CreditLimit, string(c.Status), c.CreatedAt, c.UpdatedAt,
		)
		if err != nil {
			if isUniqueViolation(err) {
				return ErrConflict
			}
			return fmt.Errorf("取引先を登録できない: %w", err)
		}
		if err := audit.InsertTx(ctx, tx, entry); err != nil {
			return fmt.Errorf("監査ログを記録できない: %w", err)
		}
		return nil
	})
}

// Update は取引先を更新し、同じトランザクションで監査ログを記録する。
// テナントに取引先がいなければ(他テナントの ID でも)ErrNotFound、同じコードがいれば ErrConflict。
func (s *PostgresStore) Update(ctx context.Context, tenantID string, c Customer, entry audit.Entry) error {
	if !platform.IsUUID(c.ID) {
		return ErrNotFound
	}
	return s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE customers
			 SET code = $2, name = $3, billing_address = $4, closing_day = $5, payment_terms_days = $6,
			     credit_limit = $7, status = $8, updated_at = $9
			 WHERE tenant_id = $1 AND id = $10`,
			c.Code, c.Name, c.BillingAddress, c.ClosingDay, c.PaymentTermsDays, c.CreditLimit, string(c.Status), c.UpdatedAt, c.ID,
		)
		if err != nil {
			if isUniqueViolation(err) {
				return ErrConflict
			}
			return fmt.Errorf("取引先を更新できない: %w", err)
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

// ReplacePrices は取引先の単価を prices の一覧で置き換え、同じトランザクションで監査ログを記録する。
// 取引先がいなければ(他テナントの ID でも)ErrNotFound。
// 存在しない商品 ID の外部キー違反は ValidationError{Field: "product_id", Reason: "not_found"} にする。
func (s *PostgresStore) ReplacePrices(ctx context.Context, tenantID, customerID string, prices []CustomerPrice, entry audit.Entry) error {
	if !platform.IsUUID(customerID) {
		return ErrNotFound
	}
	for _, p := range prices {
		if !platform.IsUUID(p.ProductID) {
			return &ValidationError{Field: "product_id", Reason: "invalid"}
		}
	}
	return s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		var exists int
		err := tx.QueryRow(ctx,
			`SELECT 1 FROM customers WHERE tenant_id = $1 AND id = $2`, customerID,
		).Scan(&exists)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("取引先を確認できない: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`DELETE FROM customer_prices WHERE tenant_id = $1 AND customer_id = $2`, customerID,
		); err != nil {
			return fmt.Errorf("取引先の単価を削除できない: %w", err)
		}
		now := time.Now().UTC()
		for _, p := range prices {
			_, err := tx.Exec(ctx,
				`INSERT INTO customer_prices (tenant_id, id, customer_id, product_id, unit_price, created_at, updated_at)
				 VALUES ($1, $2, $3, $4, $5, $6, $6)`,
				uuid.NewString(), customerID, p.ProductID, p.UnitPrice, now,
			)
			if err != nil {
				if isForeignKeyViolation(err) {
					return &ValidationError{Field: "product_id", Reason: "not_found"}
				}
				return fmt.Errorf("取引先の単価を登録できない: %w", err)
			}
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

// isForeignKeyViolation は、Postgres の外部キー制約違反(23503)かを返す。
func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}
