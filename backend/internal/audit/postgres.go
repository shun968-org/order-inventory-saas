package audit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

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

// List はテナントの監査ログを新しい順(created_at DESC, id DESC)に返す。
// メモリ実装と同じく、Limit は既定 20・最大 100、Cursor は直前のページの最後の ID。
func (s *PostgresStore) List(ctx context.Context, tenantID string, f Filter) ([]Entry, string, error) {
	if f.EntityID != "" && !platform.IsUUID(f.EntityID) {
		return nil, "", &platform.ValidationError{Field: "entity_id", Reason: "invalid"}
	}
	if f.Cursor != "" && !platform.IsUUID(f.Cursor) {
		return nil, "", platform.ErrInvalidCursor
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	var items []Entry
	var nextCursor string
	err := s.db.WithTenant(ctx, tenantID, func(ctx context.Context, tx platform.TenantTx) error {
		// WithTenant が tenant_id を $1 に入れるので、こちらで足す引数は $2 から数える。
		args := []any{}
		// placeholders は引数を足したあとに使うプレースホルダの番号を返す。
		addArg := func(v any) string {
			args = append(args, v)
			return fmt.Sprintf("$%d", len(args)+1)
		}

		// 絞り込みの条件は cursor の検索にも一覧の検索にも同じものを使う。
		cond := ""
		if f.EntityType != "" {
			cond += " AND entity_type = " + addArg(f.EntityType)
		}
		if f.EntityID != "" {
			cond += " AND entity_id = " + addArg(f.EntityID)
		}
		if !f.From.IsZero() {
			cond += " AND created_at >= " + addArg(f.From)
		}
		if !f.To.IsZero() {
			cond += " AND created_at < " + addArg(f.To)
		}

		pageCond := cond
		if f.Cursor != "" {
			// カーソルは絞り込み後の並びの中で探す(メモリ実装と同じ)。
			cursorArgs := []any{f.Cursor}
			cursorCond := " AND id = $2"
			n := 2
			addCursorArg := func(v any) string {
				n++
				cursorArgs = append(cursorArgs, v)
				return fmt.Sprintf("$%d", n)
			}
			if f.EntityType != "" {
				cursorCond += " AND entity_type = " + addCursorArg(f.EntityType)
			}
			if f.EntityID != "" {
				cursorCond += " AND entity_id = " + addCursorArg(f.EntityID)
			}
			if !f.From.IsZero() {
				cursorCond += " AND created_at >= " + addCursorArg(f.From)
			}
			if !f.To.IsZero() {
				cursorCond += " AND created_at < " + addCursorArg(f.To)
			}
			var cursorCreatedAt time.Time
			err := tx.QueryRow(ctx,
				`SELECT created_at FROM audit_logs WHERE tenant_id = $1`+cursorCond,
				cursorArgs...,
			).Scan(&cursorCreatedAt)
			if errors.Is(err, pgx.ErrNoRows) {
				return platform.ErrInvalidCursor
			}
			if err != nil {
				return fmt.Errorf("カーソルの監査ログを取得できない: %w", err)
			}
			pageCond += fmt.Sprintf(" AND (created_at, id) < (%s, %s)", addArg(cursorCreatedAt), addArg(f.Cursor))
		}

		limitPlaceholder := addArg(limit + 1)
		rows, err := tx.Query(ctx,
			`SELECT id, actor_user_id, action, entity_type, entity_id, before, after, created_at
			 FROM audit_logs
			 WHERE tenant_id = $1`+pageCond+`
			 ORDER BY created_at DESC, id DESC
			 LIMIT `+limitPlaceholder,
			args...,
		)
		if err != nil {
			return fmt.Errorf("監査ログを取得できない: %w", err)
		}
		defer rows.Close()

		entries := make([]Entry, 0, limit+1)
		for rows.Next() {
			var e Entry
			var actorID *string
			var before, after []byte
			if err := rows.Scan(&e.ID, &actorID, &e.Action, &e.EntityType, &e.EntityID, &before, &after, &e.CreatedAt); err != nil {
				return fmt.Errorf("監査ログを読み取れない: %w", err)
			}
			e.TenantID = tenantID
			if actorID != nil {
				e.ActorID = *actorID
			}
			if len(before) > 0 {
				e.Before = json.RawMessage(before)
			}
			if len(after) > 0 {
				e.After = json.RawMessage(after)
			}
			entries = append(entries, e)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("監査ログを読み取れない: %w", err)
		}

		if len(entries) > limit {
			items = entries[:limit]
			nextCursor = items[limit-1].ID
		} else {
			items = entries
		}
		return nil
	})
	if err != nil {
		return nil, "", err
	}
	if items == nil {
		items = []Entry{}
	}
	return items, nextCursor, nil
}
