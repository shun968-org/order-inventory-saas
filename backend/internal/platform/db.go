// Package platform は、DB 接続、テナント単位のトランザクション、マイグレーションという土台を持つ。
package platform

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// TenantTx は、テナントに紐づいたトランザクション。
//
// Query / QueryRow / Exec は、引数の先頭に tenant_id を $1 として自動で差し込む。
// SQL は必ず tenant_id を $1 で書く(例: WHERE tenant_id = $1 AND id = $2)。
// これにより、テナントの条件を書き忘れたクエリを業務パッケージから組み立てられない。
// 他の引数は $2 から順に書く。
type TenantTx interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

type scopedTx struct {
	tx       pgx.Tx
	tenantID string
}

func (s scopedTx) argsWithTenant(args []any) []any {
	all := make([]any, 0, len(args)+1)
	all = append(all, s.tenantID)
	return append(all, args...)
}

func (s scopedTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	return s.tx.Query(ctx, sql, s.argsWithTenant(args)...)
}

func (s scopedTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	return s.tx.QueryRow(ctx, sql, s.argsWithTenant(args)...)
}

func (s scopedTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	return s.tx.Exec(ctx, sql, s.argsWithTenant(args)...)
}

// WrapTenantTx は、自分で始めたトランザクションを TenantTx で包む。
// テナントの行そのものを作る前(まだ tenant_id を条件にできない)に、
// 同じトランザクションで監査ログを書きたいときに使う。
func WrapTenantTx(tx pgx.Tx, tenantID string) TenantTx {
	return scopedTx{tx: tx, tenantID: tenantID}
}

// DB は Postgres の接続プールを持つ。
type DB struct {
	pool *pgxpool.Pool
}

// Open は DSN で Postgres に接続し、ping で疎通を確かめる。
func Open(ctx context.Context, dsn string) (*DB, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("DB の接続プールを作れない: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("DB に接続できない: %w", err)
	}
	return &DB{pool: pool}, nil
}

// Close は接続プールを閉じる。
func (db *DB) Close() {
	db.pool.Close()
}

// Pool はテナントに紐づかない操作(テナントの作成、接続確認)に使う接続プールを返す。
func (db *DB) Pool() *pgxpool.Pool {
	return db.pool
}

// Ping は DB の疎通を確かめる。
func (db *DB) Ping(ctx context.Context) error {
	return db.pool.Ping(ctx)
}

// WithTenant は、テナントに紐づいたトランザクションの中で fn を実行する。
// fn がエラーを返せばロールバックし、そうでなければコミットする。
// fn に渡す TenantTx は tenant_id を $1 として自動で差し込む。
func (db *DB) WithTenant(ctx context.Context, tenantID string, fn func(ctx context.Context, tx TenantTx) error) error {
	if tenantID == "" {
		return errors.New("tenantID が空")
	}
	tx, err := db.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("トランザクションを始められない: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := fn(ctx, scopedTx{tx: tx, tenantID: tenantID}); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("トランザクションをコミットできない: %w", err)
	}
	return nil
}
