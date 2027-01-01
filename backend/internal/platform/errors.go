package platform

import (
	"errors"
	"fmt"
)

// 業務パッケージが共通で使うエラー。各パッケージのエラーはこれを包み(fmt.Errorf("...: %w", ErrXxx))、
// HTTP 層は errors.Is で判定して状態コードに変える。
var (
	// ErrNotFound は、対象が見つからないこと(他テナントの ID を含む)を表す。
	ErrNotFound = errors.New("見つからない")
	// ErrForbidden は、その人のロールでは操作できないことを表す。
	ErrForbidden = errors.New("権限がない")
	// ErrValidation は、入力が正しくないことを表す。詳細は ValidationError が持つ。
	ErrValidation = errors.New("入力が正しくない")
	// ErrConflict は、同じ一意の値(コード、メールなど)がすでにあることを表す。
	ErrConflict = errors.New("すでに登録されている")
	// ErrInvalidTransition は、その状態からは操作できないことを表す。
	ErrInvalidTransition = errors.New("その状態からは操作できない")
	// ErrInsufficientAllocation は、引当済の数量を超える出荷を表す。
	ErrInsufficientAllocation = errors.New("引当済の数量を超える出荷")
	// ErrCreditLimitExceeded は、与信限度額を超える受注の確認を表す。
	// 詳細は各パッケージのエラー型(limit / current / requested)が持つ。
	ErrCreditLimitExceeded = errors.New("与信限度額を超える")
	// ErrInvalidCursor は、一覧のカーソルが存在しない ID を指していることを表す。
	ErrInvalidCursor = errors.New("カーソルが正しくない")
)

// ValidationError は、入力のどの項目がなぜ正しくないかを表す。
type ValidationError struct {
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Reason)
}

// Unwrap は errors.Is(err, ErrValidation) で判定できるようにする。
func (e *ValidationError) Unwrap() error {
	return ErrValidation
}
