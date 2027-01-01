// Package shipping は、出荷の作成・更新・確定という業務のまとまりを持つ。
// 出荷のルールは Service に置き、保存先と在庫・引当・受注の更新は Store の裏に置く。
package shipping

import (
	"context"
	"fmt"
	"time"

	"example.com/order-inventory-saas/internal/platform"
)

// 出荷の操作に反したときのエラー。ハンドラはこれを HTTP の状態に変える。
var (
	// ErrNotFound は出荷(または受注)が見つからないこと(他テナントの ID を含む)を表す。
	ErrNotFound = fmt.Errorf("出荷が見つからない: %w", platform.ErrNotFound)
	// ErrInvalidTransition は、その状態の出荷や受注からは操作できないことを表す。
	ErrInvalidTransition = fmt.Errorf("出荷の状態からは操作できない: %w", platform.ErrInvalidTransition)
)

// ValidationError は、入力のどの項目がなぜ正しくないかを表す。
// 業務パッケージ共通の platform.ValidationError の別名。
type ValidationError = platform.ValidationError

// Status は出荷の状態。
type Status string

const (
	// StatusDraft は作成中(ピッキングの対象)。編集と確定ができる。
	StatusDraft Status = "draft"
	// StatusShipped は出荷確定済み。変更できない。
	StatusShipped Status = "shipped"
)

// Valid は、定義済みの状態かどうかを返す。
func (s Status) Valid() bool {
	switch s {
	case StatusDraft, StatusShipped:
		return true
	}
	return false
}

// Shipment は出荷 1 件。一覧の要素では Lines を空にする。
type Shipment struct {
	ID           string     `json:"id"`
	ShipmentNo   string     `json:"shipment_no"`
	SalesOrderID string     `json:"sales_order_id"`
	OrderNo      string     `json:"order_no"`
	CustomerID   string     `json:"customer_id"`
	CustomerCode string     `json:"customer_code"`
	CustomerName string     `json:"customer_name"`
	ShippedOn    string     `json:"shipped_on"`
	Status       Status     `json:"status"`
	Lines        []Line     `json:"lines,omitempty"`
	CreatedBy    string     `json:"created_by"`
	ShippedBy    *string    `json:"shipped_by"`
	ShippedAt    *time.Time `json:"shipped_at"`
	CreatedAt    time.Time  `json:"created_at"`
	UpdatedAt    time.Time  `json:"updated_at"`
}

// Line は出荷明細 1 行。受注明細と倉庫、商品、数量を持つ。
type Line struct {
	ID               string `json:"id"`
	SalesOrderLineID string `json:"sales_order_line_id"`
	WarehouseID      string `json:"warehouse_id"`
	WarehouseCode    string `json:"warehouse_code"`
	WarehouseName    string `json:"warehouse_name"`
	ProductID        string `json:"product_id"`
	ProductCode      string `json:"product_code"`
	ProductName      string `json:"product_name"`
	Unit             string `json:"unit"`
	Quantity         int64  `json:"quantity"`
}

// LineInput は出荷明細 1 行の入力。
type LineInput struct {
	SalesOrderLineID string `json:"sales_order_line_id"`
	WarehouseID      string `json:"warehouse_id"`
	Quantity         int64  `json:"quantity"`
}

// CreateInput は受注から出荷の下書きを作るときの入力。
// ShippedOn が nil なら今日(UTC)の日付を使う。
type CreateInput struct {
	SalesOrderID string      `json:"sales_order_id"`
	ShippedOn    *string     `json:"shipped_on"`
	Lines        []LineInput `json:"lines"`
}

// UpdateInput は下書きの出荷の明細を入れ替えるときの入力。
type UpdateInput struct {
	Lines []LineInput `json:"lines"`
}

// ListFilter は出荷一覧の絞り込みとページの指定。
// Limit が 0 なら 20、Cursor が空なら先頭から返す。
// Cursor は直前のページの最後の要素の ID。
// ShippedOnFrom / ShippedOnTo は YYYY-MM-DD で、出荷日の範囲(両端を含む)を絞る。
type ListFilter struct {
	Status        Status
	ShippedOnFrom string
	ShippedOnTo   string
	Limit         int
	Cursor        string
}

// Store は出荷の保存先。
// Create / Update / Ship は、採番・挿入・状態更新・監査ログを 1 つのトランザクションで行う。
type Store interface {
	// List はテナントの出荷を created_at DESC, id DESC で返す。要素の Lines は空。
	List(ctx context.Context, tenantID string, f ListFilter) (items []Shipment, nextCursor string, err error)
	// Get はテナントの出荷を明細つきで返す。なければ(他テナントの ID でも)ErrNotFound。
	Get(ctx context.Context, tenantID, id string) (Shipment, error)
	// Create は出荷を採番して登録し、監査ログ shipment.created を記録する。
	// 受注が confirmed / partially_shipped でなければ ErrInvalidTransition、
	// 受注が無ければ ErrNotFound、引当を超える明細は ValidationError。
	Create(ctx context.Context, tenantID string, s Shipment, actorID string) error
	// Update は下書きの出荷の明細を入れ替え、監査ログ shipment.updated を記録する。
	// 下書きでなければ ErrInvalidTransition、なければ ErrNotFound。
	Update(ctx context.Context, tenantID string, s Shipment, actorID string, before Shipment) error
	// Ship は出荷を確定し、在庫・引当・受注の状態を更新して監査ログ shipment.shipped を記録する。
	// 下書きでなければ ErrInvalidTransition、在庫や引当が足りなければ platform.ErrInsufficientAllocation を包む。
	Ship(ctx context.Context, tenantID, id, actorID string) error
}
