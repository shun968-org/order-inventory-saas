package user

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

// userColumns は users の SELECT の列。scanUser の順番とそろえる。
const userColumns = `id, tenant_id, email, display_name, role, status, last_login_at, created_at, updated_at`

// scanUser は 1 行を User に読み取る。
func scanUser(row pgx.Row) (User, error) {
	var u User
	var role, status string
	if err := row.Scan(&u.ID, &u.TenantID, &u.Email, &u.DisplayName, &role, &status, &u.LastLoginAt, &u.CreatedAt, &u.UpdatedAt); err != nil {
		return User{}, err
	}
	u.Role = Role(role)
	u.Status = Status(status)
	return u, nil
}

// GetByID はテナントのユーザーを返す。なければ(他テナントの ID でも)ErrNotFound。
func (s *PostgresStore) GetByID(ctx context.Context, tenantID, id string) (User, error) {
	var u User
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		var err error
		u, err = scanUser(tx.QueryRow(ctx,
			`SELECT `+userColumns+` FROM users WHERE tenant_id = $1 AND id = $2`, id))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		return err
	})
	if err != nil {
		return User{}, err
	}
	return u, nil
}

// GetByEmail はメールでユーザーを返す。ログインで使うのでテナントは決まっていない。
// メールは全体で一意なので、テナントに紐づかない接続プールを直接使う。
func (s *PostgresStore) GetByEmail(ctx context.Context, email string) (User, error) {
	u, err := scanUser(s.db.Pool().QueryRow(ctx,
		`SELECT `+userColumns+` FROM users WHERE email = $1`, NormalizeEmail(email)))
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("メールでユーザーを取得できない: %w", err)
	}
	return u, nil
}

// List はテナントのユーザーを created_at ASC, id ASC で返す。
// メモリ実装と同じく、Limit は既定 20・最大 100、Cursor は直前のページの最後の ID。
func (s *PostgresStore) List(ctx context.Context, tenantID string, p ListParams) ([]User, string, error) {
	limit := p.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	var items []User
	var nextCursor string
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		args := []any{}
		pageCond := ""
		if p.Cursor != "" {
			var cursorCreatedAt time.Time
			err := tx.QueryRow(ctx,
				`SELECT created_at FROM users WHERE tenant_id = $1 AND id = $2`, p.Cursor,
			).Scan(&cursorCreatedAt)
			if errors.Is(err, pgx.ErrNoRows) {
				return platform.ErrInvalidCursor
			}
			if err != nil {
				return fmt.Errorf("カーソルのユーザーを取得できない: %w", err)
			}
			args = append(args, cursorCreatedAt, p.Cursor)
			pageCond = " AND (created_at, id) > ($2, $3)"
		}
		args = append(args, limit+1)
		rows, err := tx.Query(ctx,
			`SELECT `+userColumns+` FROM users
			 WHERE tenant_id = $1`+pageCond+`
			 ORDER BY created_at ASC, id ASC
			 LIMIT $`+fmt.Sprint(len(args)+1),
			args...,
		)
		if err != nil {
			return fmt.Errorf("ユーザーを取得できない: %w", err)
		}
		defer rows.Close()

		users := make([]User, 0, limit+1)
		for rows.Next() {
			u, err := scanUser(rows)
			if err != nil {
				return fmt.Errorf("ユーザーを読み取れない: %w", err)
			}
			users = append(users, u)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("ユーザーを読み取れない: %w", err)
		}
		if len(users) > limit {
			items = users[:limit]
			nextCursor = items[limit-1].ID
		} else {
			items = users
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if items == nil {
		items = []User{}
	}
	return items, nextCursor, nil
}

// Create はユーザーを作り、同じトランザクションで監査ログを記録する。
// 同じメールのユーザーがいれば ErrConflict。
func (s *PostgresStore) Create(ctx context.Context, u User, entry audit.Entry) error {
	return s.db.WithTenant(ctx, u.TenantID, func(ctx context.Context, tx platform.TenantTx) error {
		_, err := tx.Exec(ctx,
			`INSERT INTO users (tenant_id, id, email, display_name, role, status, last_login_at, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			u.ID, u.Email, u.DisplayName, string(u.Role), string(u.Status), u.LastLoginAt, u.CreatedAt, u.UpdatedAt,
		)
		if err != nil {
			if isUniqueViolation(err) {
				return ErrConflict
			}
			return fmt.Errorf("ユーザーを登録できない: %w", err)
		}
		if err := audit.InsertTx(ctx, tx, entry); err != nil {
			return fmt.Errorf("監査ログを記録できない: %w", err)
		}
		return nil
	})
}

// Update はユーザーを更新し、同じトランザクションで監査ログを記録する。
// テナントにユーザーがいなければ(他テナントの ID でも)ErrNotFound。
func (s *PostgresStore) Update(ctx context.Context, u User, entry audit.Entry) error {
	return s.db.WithTenant(ctx, u.TenantID, func(ctx context.Context, tx platform.TenantTx) error {
		tag, err := tx.Exec(ctx,
			`UPDATE users
			 SET email = $2, display_name = $3, role = $4, status = $5, last_login_at = $6, updated_at = $7
			 WHERE tenant_id = $1 AND id = $8`,
			u.Email, u.DisplayName, string(u.Role), string(u.Status), u.LastLoginAt, u.UpdatedAt, u.ID,
		)
		if err != nil {
			if isUniqueViolation(err) {
				return ErrConflict
			}
			return fmt.Errorf("ユーザーを更新できない: %w", err)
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

// CountActiveAdmins はテナントの有効な管理者の人数を返す。
func (s *PostgresStore) CountActiveAdmins(ctx context.Context, tenantID string) (int, error) {
	var n int
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		return tx.QueryRow(ctx,
			`SELECT count(*) FROM users WHERE tenant_id = $1 AND role = 'admin' AND status = 'active'`,
		).Scan(&n)
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// isUniqueViolation は、Postgres の一意制約違反(23505)かを返す。
func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
