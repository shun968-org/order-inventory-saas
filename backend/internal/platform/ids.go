package platform

import (
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

// IsUUID は、文字列が UUID として解釈できるかを返す。
// パスやボディ・クエリの ID に UUID でない文字列が来ても、
// Postgres の 22P02(invalid input syntax for type uuid)にせず、
// 見つからない扱いや検証エラーにするために使う。
func IsUUID(s string) bool {
	_, err := uuid.Parse(s)
	return err == nil
}

// IsInvalidTextRepresentation は、Postgres のエラーが 22P02(文字列表現が正しくない)かを返す。
func IsInvalidTextRepresentation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "22P02"
}
