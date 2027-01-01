// Package order は受注(受注明細、在庫引当)の業務のまとまりを持つ。
// 受注のルールは Service に置き、保存先とトランザクションは Store の裏に置く。
package order

import (
	"context"
	"fmt"
	"time"

	"example.com/order-inventory-saas/internal/platform"
)

// 受注の操作に反したときのエラー。ハンドラはこれを HTTP の状態に変える。
var (
	// ErrNotFound は受注が見つからないこと(他テナントの ID を含む)を表す。
	ErrNotFound = fmt.Errorf("受注が見つからない: %w", platform.ErrNotFound)
	// ErrInvalidTransition は、その状態の受注からは操作できないことを表す。
	ErrInvalidTransition = fmt.Errorf("受注の状態からは操作できない: %w", platform.ErrInvalidTransition)
)

// ValidationError は、入力のどの項目がなぜ正しくないかを表す。
// 業務パッケージ共通の platform.ValidationError の別名。
type ValidationError = platform.ValidationError

// CreditLimitExceededError は、取引先の与信限度額を超えるため受注を確認できないことを表す(R3)。
// HTTP 層は errors.As で取り出し、details の limit / current / requested に使う。
type CreditLimitExceededError struct {
	Limit     int64 `json:"limit"`
	Current   int64 `json:"current"`
	Requested int64 `json:"requested"`
}

func (e *CreditLimitExceededError) Error() string {
	return "与信限度額を超えるため確認できません"
}

// Unwrap は errors.Is(err, platform.ErrCreditLimitExceeded) で判定できるようにする。
func (e *CreditLimitExceededError) Unwrap() error {
	return platform.ErrCreditLimitExceeded
}

// ImportError は、発注 CSV の 1 行の誤りを表す。Row はヘッダーを 1 行目として数えた行番号。
type ImportError struct {
	Row    int    `json:"row"`
	Field  string `json:"field"`
	Reason string `json:"reason"`
}

// ImportResult は、発注 CSV の取り込みの結果。誤りがあれば Imported は 0 になる。
type ImportResult struct {
	Imported int           `json:"imported"`
	Errors   []ImportError `json:"errors"`
}

// Status は受注の状態(docs/domain-model.md の状態遷移)。
type Status string

const (
	StatusDraft            Status = "draft"
	StatusConfirmed        Status = "confirmed"
	StatusPartiallyShipped Status = "partially_shipped"
	StatusShipped          Status = "shipped"
	StatusCancelled        Status = "cancelled"
)

// Valid は、定義済みの状態かどうかを返す。
func (s Status) Valid() bool {
	switch s {
	case StatusDraft, StatusConfirmed, StatusPartiallyShipped, StatusShipped, StatusCancelled:
		return true
	}
	return false
}

// 引当の状態。
const (
	AllocationActive   = "active"
	AllocationReleased = "released"
	AllocationShipped  = "shipped"
)

// マスタの有効状態。取引先・商品がこの値でなければ受注に使えない。
const statusActive = "active"

// 一覧の件数の既定値と上限。
const (
	defaultLimit = 20
	maxLimit     = 100
	maxLines     = 100
)

// SalesOrder は受注。一覧では Lines / Allocations / Shipments を空にする。
type SalesOrder struct {
	ID              string            `json:"id"`
	OrderNo         string            `json:"order_no"`
	CustomerID      string            `json:"customer_id"`
	CustomerCode    string            `json:"customer_code"`
	CustomerName    string            `json:"customer_name"`
	OrderedOn       string            `json:"ordered_on"`
	RequestedShipOn *string           `json:"requested_ship_on"`
	Status          Status            `json:"status"`
	Subtotal        int64             `json:"subtotal"`
	Tax             int64             `json:"tax"`
	Total           int64             `json:"total"`
	Lines           []Line            `json:"lines,omitempty"`
	Allocations     []Allocation      `json:"allocations,omitempty"`
	Shipments       []ShipmentSummary `json:"shipments,omitempty"`
	CreatedAt       time.Time         `json:"created_at"`
	UpdatedAt       time.Time         `json:"updated_at"`
}

// Line は受注明細。BackorderedQuantity は未引当の数量(数量 - 引当済数量)。
type Line struct {
	ID                  string `json:"id"`
	LineNo              int    `json:"line_no"`
	ProductID           string `json:"product_id"`
	ProductCode         string `json:"product_code"`
	ProductName         string `json:"product_name"`
	Unit                string `json:"unit"`
	Quantity            int64  `json:"quantity"`
	UnitPrice           int64  `json:"unit_price"`
	TaxRate             int    `json:"tax_rate"`
	Amount              int64  `json:"amount"`
	AllocatedQuantity   int64  `json:"allocated_quantity"`
	ShippedQuantity     int64  `json:"shipped_quantity"`
	BackorderedQuantity int64  `json:"backordered_quantity"`
}

// Allocation は受注明細の数量を特定の倉庫の在庫に確保したもの(引当)。
type Allocation struct {
	ID               string `json:"id"`
	SalesOrderLineID string `json:"sales_order_line_id"`
	WarehouseID      string `json:"warehouse_id"`
	WarehouseCode    string `json:"warehouse_code"`
	WarehouseName    string `json:"warehouse_name"`
	ProductID        string `json:"product_id"`
	Quantity         int64  `json:"quantity"`
	Status           string `json:"status"`
}

// ShipmentSummary は受注の詳細に添える出荷の要約。
type ShipmentSummary struct {
	ID         string `json:"id"`
	ShipmentNo string `json:"shipment_no"`
	Status     string `json:"status"`
	ShippedOn  string `json:"shipped_on"`
}

// LineInput は受注明細の入力。UnitPrice を指定できるのは管理者だけ。
type LineInput struct {
	ProductID string `json:"product_id"`
	Quantity  int64  `json:"quantity"`
	UnitPrice *int64 `json:"unit_price"`
}

// CreateInput は受注を作成するときの入力。
type CreateInput struct {
	CustomerID      string      `json:"customer_id"`
	OrderedOn       string      `json:"ordered_on"`
	RequestedShipOn *string     `json:"requested_ship_on"`
	Lines           []LineInput `json:"lines"`
}

// UpdateInput は下書きの受注を更新するときの入力。CreateInput と同じ形。
type UpdateInput CreateInput

// ListFilter は受注一覧の絞り込みとページの指定。
// Limit が 0 なら 20、Cursor が空なら先頭から返す。
// Cursor は直前のページの最後の要素の ID。
type ListFilter struct {
	Status        Status
	CustomerID    string
	OrderedOnFrom string
	OrderedOnTo   string
	Limit         int
	Cursor        string
}

// CustomerInfo は発注 CSV の取り込みでコードから引く取引先の情報。
type CustomerInfo struct {
	ID     string
	Code   string
	Name   string
	Status string
}

// ProductInfo は受注の単価と税を決めるために引く商品の情報(R1)。
// CustomerPrice は取引先別単価で、登録がなければ nil。
type ProductInfo struct {
	ProductID      string
	Code           string
	Name           string
	Unit           string
	TaxRate        int
	ListPrice      int64
	CustomerPrice  *int64
	CustomerCode   string
	CustomerName   string
	CustomerStatus string
	ProductStatus  string
}

// Store は受注の保存先。
// 変更系は採番・複数テーブルの更新・監査ログを同じトランザクションで行う。
type Store interface {
	// List はテナントの受注を created_at DESC, id DESC で返す。
	// 続きがあれば nextCursor に最後の要素の ID を入れる。
	List(ctx context.Context, tenantID string, f ListFilter) (items []SalesOrder, nextCursor string, err error)
	// Get は受注の詳細(明細、引当、出荷の要約)を返す。なければ(他テナントの ID でも)ErrNotFound。
	Get(ctx context.Context, tenantID, id string) (SalesOrder, error)
	// LookupProduct は単価と税を決めるための商品の情報を返す。
	// 取引先または商品が無ければ ValidationError(not_found)を返す。
	LookupProduct(ctx context.Context, tenantID, customerID, productID string) (ProductInfo, error)
	// LookupCustomerByCode は発注 CSV の取り込みのためにコードで取引先を引く。
	// 無ければ ValidationError(customer_code, not_found)を返す。
	LookupCustomerByCode(ctx context.Context, tenantID, code string) (CustomerInfo, error)
	// LookupProductByCode は発注 CSV の取り込みのためにコードで商品を引く。
	// 取引先別単価も付ける(取引先が空なら付けない)。無ければ ValidationError(product_code, not_found)を返す。
	LookupProductByCode(ctx context.Context, tenantID, customerID, code string) (ProductInfo, error)
	// Create は受注番号を採番し、受注と明細を登録し、監査ログ order.created を記録する。
	// 受注日が締め済みの期間なら ErrInvalidTransition。
	Create(ctx context.Context, tenantID string, o SalesOrder, actorID string) error
	// CreateMany は複数の受注を 1 つのトランザクションで作る(発注 CSV の取り込み)。
	// 1 件でも締め済みの期間なら全体をロールバックして ErrInvalidTransition。
	CreateMany(ctx context.Context, tenantID string, orders []SalesOrder, actorID string) error
	// Update は下書きの受注のヘッダと明細を入れ替え、監査ログ order.updated を記録する。
	// 下書きでなければ ErrInvalidTransition、無ければ ErrNotFound。
	// 変更前または変更後の受注日が締め済みの期間なら ErrInvalidTransition。
	Update(ctx context.Context, tenantID string, o SalesOrder, actorID string, before SalesOrder) error
	// Confirm は下書きの受注を確認し、与信を確認して在庫をロックし引当て、confirmed にして監査ログ order.confirmed を記録する。
	// 受注日が締め済みの期間なら ErrInvalidTransition、与信超過なら *CreditLimitExceededError。
	Confirm(ctx context.Context, tenantID, id, actorID string) error
	// Cancel は出荷前の受注を取り消し、有効な引当を解除して監査ログ order.cancelled を記録する。
	// 受注日が締め済みの期間なら ErrInvalidTransition。
	Cancel(ctx context.Context, tenantID, id, actorID string) error
}
