package platform

import (
	"errors"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
)

func TestIsUUID(t *testing.T) {
	// Arrange
	cases := []struct {
		name string
		in   string
		want bool
	}{
		{"UUID", "11111111-1111-1111-1111-111111111111", true},
		{"UUID でない文字列", "abc", false},
		{"空文字", "", false},
		{"桁が足りない", "11111111-1111-1111-1111-11111111111", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			got := IsUUID(tc.in)

			// Assert
			if got != tc.want {
				t.Fatalf("IsUUID(%q) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestIsInvalidTextRepresentation(t *testing.T) {
	// Arrange
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"22P02 の PgError", &pgconn.PgError{Code: "22P02"}, true},
		{"22P02 を包んだエラー", fmt.Errorf("取得できない: %w", &pgconn.PgError{Code: "22P02"}), true},
		{"別の PgError", &pgconn.PgError{Code: "23505"}, false},
		{"PgError でないエラー", errors.New("その他のエラー"), false},
		{"nil", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Act
			got := IsInvalidTextRepresentation(tc.err)

			// Assert
			if got != tc.want {
				t.Fatalf("IsInvalidTextRepresentation(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}
