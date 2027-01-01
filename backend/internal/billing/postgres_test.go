package billing

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"example.com/order-inventory-saas/internal/audit"
	"example.com/order-inventory-saas/internal/platform"
)

// testDBLockKey は、パッケージをまたいで並行に動く統合テストを直列にするアドバイザリロックのキー。
// パッケージごとにテストが並行して走り、同じ DB を空にし合わないようにする。
const testDBLockKey int64 = 727001

// lockTestDB はテストが終わるまで DB 全体のアドバイザリロックを取る。
func lockTestDB(t *testing.T, db *platform.DB) {
	t.Helper()
	ctx := context.Background()
	conn, err := db.Pool().Acquire(ctx)
	if err != nil {
		t.Fatalf("ロック用の接続を取得できない: %v", err)
	}
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, testDBLockKey); err != nil {
		conn.Release()
		t.Fatalf("テスト用のロックを取得できない: %v", err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), `SELECT pg_advisory_unlock($1)`, testDBLockKey)
		conn.Release()
	})
}

// setupPGTest は TEST_DATABASE_DSN があれば実際の Postgres に接続し、
// テーブルを空にしてから PostgresStore と Service を返す。無ければ統合テストを飛ばす。
func setupPGTest(t *testing.T) (*platform.DB, *PostgresStore, *Service) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_DSN")
	if dsn == "" {
		t.Skip("TEST_DATABASE_DSN が設定されていないので Postgres の統合テストを飛ばす")
	}
	ctx := context.Background()
	db, err := platform.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("Postgres に接続できない: %v", err)
	}
	t.Cleanup(db.Close)
	lockTestDB(t, db)
	if err := db.Migrate(ctx); err != nil {
		t.Fatalf("マイグレーションを適用できない: %v", err)
	}
	if _, err := db.Pool().Exec(ctx, `TRUNCATE audit_logs, invoice_lines, invoices, closings, document_numbers,
		shipment_lines, shipments, stock_allocations, sales_order_lines, sales_orders,
		customer_prices, customers, products, warehouses, stocks, goods_receipts, stock_adjustments,
		users, tenants CASCADE`); err != nil {
		t.Fatalf("テーブルを空にできない: %v", err)
	}
	store := NewPostgresStore(db)
	return db, store, NewService(store)
}

// createTestTenant はテスト用のテナントを 1 件登録する。
func createTestTenant(t *testing.T, db *platform.DB, id, name string) {
	t.Helper()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO tenants (id, name, status, created_at, updated_at) VALUES ($1, $2, 'active', $3, $3)`,
		id, name, now,
	); err != nil {
		t.Fatalf("テスト用テナントを作成できない: %v", err)
	}
}

// createTestActor は操作者として使うユーザーを 1 件登録し、その ID を返す。
func createTestActor(t *testing.T, db *platform.DB, tenantID, email string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO users (id, tenant_id, email, display_name, role, status, created_at, updated_at)
		 VALUES ($1, $2, $3, '操作者', 'admin', 'active', $4, $4)`,
		id, tenantID, email, now,
	); err != nil {
		t.Fatalf("テスト用の操作者を作成できない: %v", err)
	}
	return id
}

// seedCustomer はテスト用の取引先を登録し、その ID を返す。
func seedCustomer(t *testing.T, db *platform.DB, tenantID, code, name, address string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO customers (id, tenant_id, code, name, billing_address, closing_day, payment_terms_days, credit_limit, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5, 31, 30, 1000000, 'active', $6, $6)`,
		id, tenantID, code, name, address, now,
	); err != nil {
		t.Fatalf("テスト用の取引先を作成できない: %v", err)
	}
	return id
}

// seedProduct はテスト用の商品を登録し、その ID を返す。
func seedProduct(t *testing.T, db *platform.DB, tenantID, code, name string, taxRate int) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool().Exec(context.Background(),
		`INSERT INTO products (id, tenant_id, code, name, unit, list_price, tax_rate, status, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, '個', 100, $5, 'active', $6, $6)`,
		id, tenantID, code, name, taxRate, now,
	); err != nil {
		t.Fatalf("テスト用の商品を作成できない: %v", err)
	}
	return id
}

// seedLine は出荷明細の材料。
type seedLine struct {
	productID string
	quantity  int64
	unitPrice int64
	taxRate   int
}

// seedOrderAndShipment は受注・受注明細・出荷・出荷明細を 1 組作る。
// 締めの集計だけを試すので、受注は shipped として直接入れる。
func seedOrderAndShipment(t *testing.T, db *platform.DB, tenantID, actorID, customerID, orderNo, shipmentNo, shippedOn, shipmentStatus string, lines []seedLine) string {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()
	orderID := uuid.NewString()
	if _, err := db.Pool().Exec(ctx,
		`INSERT INTO sales_orders (id, tenant_id, order_no, customer_id, ordered_on, status, subtotal, tax, total, created_by, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5::text::date, 'shipped', 0, 0, 0, $6, $7, $7)`,
		orderID, tenantID, orderNo, customerID, shippedOn, actorID, now,
	); err != nil {
		t.Fatalf("テスト用の受注を作成できない: %v", err)
	}

	warehouseID := uuid.NewString()
	if _, err := db.Pool().Exec(ctx,
		`INSERT INTO warehouses (id, tenant_id, code, name, status, created_at, updated_at)
		 VALUES ($1, $2, $3, 'テスト倉庫', 'active', $4, $4)`,
		warehouseID, tenantID, "W-"+shipmentNo, now,
	); err != nil {
		t.Fatalf("テスト用の倉庫を作成できない: %v", err)
	}

	shipmentID := uuid.NewString()
	var shippedBy any
	var shippedAt any
	if shipmentStatus == "shipped" {
		shippedBy = actorID
		shippedAt = now
	}
	if _, err := db.Pool().Exec(ctx,
		`INSERT INTO shipments (id, tenant_id, shipment_no, sales_order_id, shipped_on, status, created_by, shipped_by, shipped_at, created_at, updated_at)
		 VALUES ($1, $2, $3, $4, $5::text::date, $6, $7, $8, $9, $10, $10)`,
		shipmentID, tenantID, shipmentNo, orderID, shippedOn, shipmentStatus, actorID, shippedBy, shippedAt, now,
	); err != nil {
		t.Fatalf("テスト用の出荷を作成できない: %v", err)
	}

	for i, l := range lines {
		lineID := uuid.NewString()
		amount := l.unitPrice * l.quantity
		if _, err := db.Pool().Exec(ctx,
			`INSERT INTO sales_order_lines
			 (id, tenant_id, sales_order_id, line_no, product_id, quantity, unit_price, tax_rate, amount,
			  allocated_quantity, shipped_quantity, created_at, updated_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $6, $6, $10, $10)`,
			lineID, tenantID, orderID, i+1, l.productID, l.quantity, l.unitPrice, l.taxRate, amount, now,
		); err != nil {
			t.Fatalf("テスト用の受注明細を作成できない: %v", err)
		}
		if _, err := db.Pool().Exec(ctx,
			`INSERT INTO shipment_lines (id, tenant_id, shipment_id, sales_order_line_id, warehouse_id, product_id, quantity, created_at)
			 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			uuid.NewString(), tenantID, shipmentID, lineID, warehouseID, l.productID, l.quantity, now,
		); err != nil {
			t.Fatalf("テスト用の出荷明細を作成できない: %v", err)
		}
	}
	return orderID
}

func TestServiceRunClosingCreatesInvoicesWithTaxNumberingAndAudit(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actorID := createTestActor(t, db, tenantID, "actor@example.com")
	actor := platform.Actor{UserID: actorID, TenantID: tenantID, Role: platform.RoleAdmin}

	cA := seedCustomer(t, db, tenantID, "C-001", "取引先A", "東京都千代田区1-1-1")
	cB := seedCustomer(t, db, tenantID, "C-002", "取引先B", "大阪府大阪市1-1-1")
	_ = seedCustomer(t, db, tenantID, "C-003", "取引先C", "福岡県福岡市1-1-1")

	p10 := seedProduct(t, db, tenantID, "P-010", "ボルト", 10)
	p08 := seedProduct(t, db, tenantID, "P-008", "食品", 8)

	// 取引先 A: 10% は 105 + 100 = 205(税 20)、8% は 99(税 7)。
	seedOrderAndShipment(t, db, tenantID, actorID, cA, "SO-A1", "SH-A1", "2027-01-10", "shipped", []seedLine{
		{productID: p10, quantity: 3, unitPrice: 35, taxRate: 10},
		{productID: p08, quantity: 3, unitPrice: 33, taxRate: 8},
	})
	seedOrderAndShipment(t, db, tenantID, actorID, cA, "SO-A2", "SH-A2", "2027-01-20", "shipped", []seedLine{
		{productID: p10, quantity: 1, unitPrice: 100, taxRate: 10},
	})
	// 取引先 B: 期間の末日ちょうどの出荷。
	seedOrderAndShipment(t, db, tenantID, actorID, cB, "SO-B1", "SH-B1", "2027-01-31", "shipped", []seedLine{
		{productID: p10, quantity: 2, unitPrice: 500, taxRate: 10},
	})
	// 対象外: 期間外の出荷(前月・翌月)と下書きの出荷。
	seedOrderAndShipment(t, db, tenantID, actorID, cA, "SO-A0", "SH-A0", "2026-12-31", "shipped", []seedLine{
		{productID: p10, quantity: 10, unitPrice: 100, taxRate: 10},
	})
	seedOrderAndShipment(t, db, tenantID, actorID, cA, "SO-A3", "SH-A3", "2027-02-01", "shipped", []seedLine{
		{productID: p10, quantity: 10, unitPrice: 100, taxRate: 10},
	})
	seedOrderAndShipment(t, db, tenantID, actorID, cA, "SO-AD", "SH-AD", "2027-01-15", "draft", []seedLine{
		{productID: p10, quantity: 10, unitPrice: 100, taxRate: 10},
	})

	// Act: 1 月を締める。
	closing, err := svc.RunClosing(ctx, actor, RunClosingInput{PeriodStart: "2027-01-01", PeriodEnd: "2027-01-31"})

	// Assert: 締めが closed で作られ、出荷のある 2 取引先だけに請求ができる。
	if err != nil {
		t.Fatalf("締めを実行できない: %v", err)
	}
	if closing.Status != ClosingStatusClosed || closing.PeriodStart != "2027-01-01" || closing.PeriodEnd != "2027-01-31" {
		t.Fatalf("締めの内容が違う: %+v", closing)
	}
	if closing.ExecutedBy != actorID || closing.ExecutedAt.IsZero() || closing.CreatedAt.IsZero() {
		t.Fatalf("実行したユーザーと日時が入るはず: %+v", closing)
	}
	if len(closing.Invoices) != 2 {
		t.Fatalf("出荷のある 2 取引先に請求ができるはず: got %+v", closing.Invoices)
	}
	sumA, sumB := closing.Invoices[0], closing.Invoices[1]
	if sumA.CustomerID != cA || sumA.CustomerCode != "C-001" || sumA.CustomerName != "取引先A" ||
		sumA.InvoiceNo != "INV-202701-0001" || sumA.Total != 331 {
		t.Fatalf("取引先 A の請求の要約が違う: %+v", sumA)
	}
	if sumB.CustomerID != cB || sumB.CustomerCode != "C-002" || sumB.CustomerName != "取引先B" ||
		sumB.InvoiceNo != "INV-202701-0002" || sumB.Total != 1100 {
		t.Fatalf("取引先 B の請求の要約が違う: %+v", sumB)
	}

	// Assert: 取引先 A の請求は税率ごとに税を計算し、端数切り捨て。
	invA, err := svc.GetInvoice(ctx, actor, sumA.ID)
	if err != nil {
		t.Fatalf("請求 A を取得できない: %v", err)
	}
	if invA.Subtotal != 304 || invA.Tax != 27 || invA.Total != 331 || invA.Status != InvoiceStatusIssued {
		t.Fatalf("請求 A の金額が違う: %+v", invA)
	}
	if invA.ClosingID != closing.ID || invA.CustomerCode != "C-001" || invA.CustomerName != "取引先A" ||
		invA.PeriodStart != "2027-01-01" || invA.PeriodEnd != "2027-01-31" || invA.PDFGeneratedAt != nil {
		t.Fatalf("請求 A のヘッダが違う: %+v", invA)
	}
	if len(invA.Lines) != 3 {
		t.Fatalf("請求 A の明細は出荷明細 1 行につき 1 行で 3 行のはず: got %d", len(invA.Lines))
	}
	amounts := map[string]int64{}
	for _, l := range invA.Lines {
		if l.ID == "" || l.SalesOrderID == "" || l.OrderNo == "" || l.ProductCode == "" || l.ProductName == "" {
			t.Fatalf("明細に受注・商品の情報が付くはず: %+v", l)
		}
		amounts[l.ProductCode] += l.Amount
		if l.Amount != l.UnitPrice*l.Quantity {
			t.Fatalf("明細の金額は単価×数量のはず: %+v", l)
		}
	}
	if amounts["P-010"] != 205 || amounts["P-008"] != 99 {
		t.Fatalf("明細の金額が違う: %+v", amounts)
	}
	for _, l := range invA.Lines {
		if l.ProductCode == "P-008" && (l.TaxRate != 8 || l.Quantity != 3 || l.UnitPrice != 33) {
			t.Fatalf("8%% の明細が違う: %+v", l)
		}
		if l.ProductCode == "P-010" && l.TaxRate != 10 {
			t.Fatalf("10%% の明細が違う: %+v", l)
		}
	}

	// Assert: 監査ログに closing.executed と invoice.issued が残る。
	rows, err := db.Pool().Query(ctx,
		`SELECT action, entity_type, entity_id, actor_user_id, after::text FROM audit_logs
		 WHERE tenant_id = $1 ORDER BY action, entity_id`, tenantID)
	if err != nil {
		t.Fatalf("監査ログを取得できない: %v", err)
	}
	defer rows.Close()
	type auditRow struct {
		action, entityType, entityID, actorID, after string
	}
	var logs []auditRow
	for rows.Next() {
		var r auditRow
		if err := rows.Scan(&r.action, &r.entityType, &r.entityID, &r.actorID, &r.after); err != nil {
			t.Fatalf("監査ログを読み取れない: %v", err)
		}
		logs = append(logs, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("監査ログを読み取れない: %v", err)
	}
	closingAudits := 0
	invoiceAudits := 0
	for _, l := range logs {
		if l.actorID != actorID {
			t.Fatalf("監査ログの操作者が違う: %+v", l)
		}
		switch l.action {
		case audit.ActionClosingExecuted:
			closingAudits++
			if l.entityType != audit.EntityClosing || l.entityID != closing.ID {
				t.Fatalf("closing.executed の対象が違う: %+v", l)
			}
			var after struct {
				PeriodStart string `json:"period_start"`
				PeriodEnd   string `json:"period_end"`
				Invoices    []struct {
					InvoiceNo  string `json:"invoice_no"`
					CustomerID string `json:"customer_id"`
					Total      int64  `json:"total"`
				} `json:"invoices"`
			}
			if err := json.Unmarshal([]byte(l.after), &after); err != nil {
				t.Fatalf("closing.executed の after が JSON でない: %v", err)
			}
			if after.PeriodStart != "2027-01-01" || after.PeriodEnd != "2027-01-31" || len(after.Invoices) != 2 {
				t.Fatalf("closing.executed の after が違う: %+v", after)
			}
		case audit.ActionInvoiceIssued:
			invoiceAudits++
			if l.entityType != audit.EntityInvoice {
				t.Fatalf("invoice.issued の対象の種類が違う: %+v", l)
			}
			var after struct {
				InvoiceNo  string `json:"invoice_no"`
				CustomerID string `json:"customer_id"`
				Total      int64  `json:"total"`
			}
			if err := json.Unmarshal([]byte(l.after), &after); err != nil {
				t.Fatalf("invoice.issued の after が JSON でない: %v", err)
			}
			if after.InvoiceNo == "" || after.CustomerID == "" || after.Total == 0 {
				t.Fatalf("invoice.issued の after が違う: %+v", after)
			}
		}
	}
	if closingAudits != 1 || invoiceAudits != 2 {
		t.Fatalf("監査ログの件数が違う: closing=%d invoice=%d", closingAudits, invoiceAudits)
	}

	// Act & Assert: 同じ期間と重なる期間の二重締めは ErrInvalidTransition。
	_, err = svc.RunClosing(ctx, actor, RunClosingInput{PeriodStart: "2027-01-01", PeriodEnd: "2027-01-31"})
	if !errors.Is(err, ErrInvalidTransition) || !errors.Is(err, platform.ErrInvalidTransition) {
		t.Fatalf("同じ期間の二重締めは ErrInvalidTransition のはず: got %v", err)
	}
	_, err = svc.RunClosing(ctx, actor, RunClosingInput{PeriodStart: "2027-01-15", PeriodEnd: "2027-02-15"})
	if !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("重なる期間の締めは ErrInvalidTransition のはず: got %v", err)
	}
	var invoiceCount int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM invoices WHERE tenant_id = $1`, tenantID).Scan(&invoiceCount); err != nil {
		t.Fatalf("請求を数えられない: %v", err)
	}
	if invoiceCount != 2 {
		t.Fatalf("二重締めで請求が増えてはいけない: got %d", invoiceCount)
	}

	// Act: 2 月を締める。2 月の出荷は取引先 A の 1 件だけ。
	febClosing, err := svc.RunClosing(ctx, actor, RunClosingInput{PeriodStart: "2027-02-01", PeriodEnd: "2027-02-28"})

	// Assert: 採番は月ごとに 0001 から始まる。
	if err != nil {
		t.Fatalf("2 月の締めを実行できない: %v", err)
	}
	if len(febClosing.Invoices) != 1 || febClosing.Invoices[0].InvoiceNo != "INV-202702-0001" ||
		febClosing.Invoices[0].Total != 1100 {
		t.Fatalf("2 月の請求が違う: %+v", febClosing.Invoices)
	}

	// Act: 出荷が無い 3 月を締める。
	marClosing, err := svc.RunClosing(ctx, actor, RunClosingInput{PeriodStart: "2027-03-01", PeriodEnd: "2027-03-31"})

	// Assert: 出荷が 0 件でも締めは closed で作り、請求は作らない。
	if err != nil {
		t.Fatalf("出荷が無い期間の締めを実行できない: %v", err)
	}
	if marClosing.Status != ClosingStatusClosed || len(marClosing.Invoices) != 0 {
		t.Fatalf("出荷が無い締めの内容が違う: %+v", marClosing)
	}

	// Act: 締めの一覧を取得する。
	closings, cursor, err := svc.ListClosings(ctx, actor, ListParams{})

	// Assert: 新しい順に 3 件返り、各締めに請求の要約が付く。
	if err != nil {
		t.Fatalf("締めの一覧を取得できない: %v", err)
	}
	if len(closings) != 3 || cursor != "" {
		t.Fatalf("締めが 3 件返るはず: got %d cursor=%q", len(closings), cursor)
	}
	if closings[0].PeriodStart != "2027-03-01" || closings[1].PeriodStart != "2027-02-01" || closings[2].PeriodStart != "2027-01-01" {
		t.Fatalf("締めが新しい順ではない: %+v", closings)
	}
	if len(closings[2].Invoices) != 2 || closings[2].Invoices[0].InvoiceNo != "INV-202701-0001" {
		t.Fatalf("1 月の締めに請求の要約が付くはず: %+v", closings[2].Invoices)
	}
}

func TestServiceListInvoicesFiltersAndPaginates(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actorID := createTestActor(t, db, tenantID, "actor@example.com")
	admin := platform.Actor{UserID: actorID, TenantID: tenantID, Role: platform.RoleAdmin}
	sales := platform.Actor{UserID: actorID, TenantID: tenantID, Role: platform.RoleSales}
	warehouse := platform.Actor{UserID: actorID, TenantID: tenantID, Role: platform.RoleWarehouse}

	cA := seedCustomer(t, db, tenantID, "C-001", "取引先A", "住所A")
	cB := seedCustomer(t, db, tenantID, "C-002", "取引先B", "住所B")
	p10 := seedProduct(t, db, tenantID, "P-010", "ボルト", 10)

	seedOrderAndShipment(t, db, tenantID, actorID, cA, "SO-1", "SH-1", "2027-01-10", "shipped", []seedLine{{productID: p10, quantity: 1, unitPrice: 100, taxRate: 10}})
	seedOrderAndShipment(t, db, tenantID, actorID, cB, "SO-2", "SH-2", "2027-01-11", "shipped", []seedLine{{productID: p10, quantity: 2, unitPrice: 100, taxRate: 10}})
	seedOrderAndShipment(t, db, tenantID, actorID, cA, "SO-3", "SH-3", "2027-02-10", "shipped", []seedLine{{productID: p10, quantity: 3, unitPrice: 100, taxRate: 10}})
	seedOrderAndShipment(t, db, tenantID, actorID, cB, "SO-4", "SH-4", "2027-02-11", "shipped", []seedLine{{productID: p10, quantity: 4, unitPrice: 100, taxRate: 10}})
	if _, err := svc.RunClosing(ctx, admin, RunClosingInput{PeriodStart: "2027-01-01", PeriodEnd: "2027-01-31"}); err != nil {
		t.Fatalf("1 月の締めを実行できない: %v", err)
	}
	if _, err := svc.RunClosing(ctx, admin, RunClosingInput{PeriodStart: "2027-02-01", PeriodEnd: "2027-02-28"}); err != nil {
		t.Fatalf("2 月の締めを実行できない: %v", err)
	}

	// 一覧の順番を確かめられるよう、作成日時を請求番号ごとにずらし、1 件を入金済みにする。
	base := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	order := []string{"INV-202701-0001", "INV-202701-0002", "INV-202702-0001", "INV-202702-0002"}
	for i, no := range order {
		if _, err := db.Pool().Exec(ctx,
			`UPDATE invoices SET created_at = $2 WHERE tenant_id = $1 AND invoice_no = $3`,
			tenantID, base.Add(time.Duration(i+1)*time.Second), no,
		); err != nil {
			t.Fatalf("請求の作成日時を更新できない: %v", err)
		}
	}
	if _, err := db.Pool().Exec(ctx,
		`UPDATE invoices SET status = 'paid' WHERE tenant_id = $1 AND invoice_no = 'INV-202701-0002'`, tenantID,
	); err != nil {
		t.Fatalf("請求を入金済みにできない: %v", err)
	}

	// Act: すべて取得する。
	all, cursor, err := svc.ListInvoices(ctx, sales, InvoiceFilter{})

	// Assert: 4 件が新しい順に返り、明細は含めない。
	if err != nil {
		t.Fatalf("請求の一覧を取得できない: %v", err)
	}
	if len(all) != 4 || cursor != "" {
		t.Fatalf("請求が 4 件返るはず: got %d cursor=%q", len(all), cursor)
	}
	wantOrder := []string{"INV-202702-0002", "INV-202702-0001", "INV-202701-0002", "INV-202701-0001"}
	for i, want := range wantOrder {
		if all[i].InvoiceNo != want {
			t.Fatalf("並び順が違う: got=%s want=%s", all[i].InvoiceNo, want)
		}
		if len(all[i].Lines) != 0 {
			t.Fatalf("一覧の要素は明細を空にするはず: %+v", all[i].Lines)
		}
	}

	// Act & Assert: 期間で絞る。
	jan, _, err := svc.ListInvoices(ctx, admin, InvoiceFilter{Period: "2027-01"})
	if err != nil {
		t.Fatalf("期間で絞れない: %v", err)
	}
	if len(jan) != 2 || jan[0].PeriodStart != "2027-01-01" || jan[1].PeriodEnd != "2027-01-31" {
		t.Fatalf("期間の絞り込みが違う: %+v", jan)
	}

	// Act & Assert: 状態で絞る。
	paid, _, err := svc.ListInvoices(ctx, admin, InvoiceFilter{Status: "paid"})
	if err != nil {
		t.Fatalf("状態で絞れない: %v", err)
	}
	if len(paid) != 1 || paid[0].InvoiceNo != "INV-202701-0002" || paid[0].Status != InvoiceStatusPaid {
		t.Fatalf("状態の絞り込みが違う: %+v", paid)
	}

	// Act & Assert: 取引先で絞る。
	byCustomer, _, err := svc.ListInvoices(ctx, admin, InvoiceFilter{CustomerID: cA})
	if err != nil {
		t.Fatalf("取引先で絞れない: %v", err)
	}
	if len(byCustomer) != 2 || byCustomer[0].InvoiceNo != "INV-202702-0001" || byCustomer[1].InvoiceNo != "INV-202701-0001" {
		t.Fatalf("取引先の絞り込みが違う: %+v", byCustomer)
	}

	// Act & Assert: 期間と取引先を組み合わせる。
	combined, _, err := svc.ListInvoices(ctx, admin, InvoiceFilter{Period: "2027-02", CustomerID: cB})
	if err != nil {
		t.Fatalf("組み合わせた絞り込みができない: %v", err)
	}
	if len(combined) != 1 || combined[0].InvoiceNo != "INV-202702-0002" {
		t.Fatalf("組み合わせた絞り込みが違う: %+v", combined)
	}

	// Act: limit 2 でページングする。
	first, nextCursor, err := svc.ListInvoices(ctx, admin, InvoiceFilter{Limit: 2})

	// Assert
	if err != nil {
		t.Fatalf("1 ページ目を取得できない: %v", err)
	}
	if len(first) != 2 || first[0].InvoiceNo != "INV-202702-0002" || first[1].InvoiceNo != "INV-202702-0001" {
		t.Fatalf("1 ページ目が違う: %+v", first)
	}
	if nextCursor != first[1].ID {
		t.Fatalf("nextCursor は 2 件目の ID のはず: got %q", nextCursor)
	}
	second, nextCursor, err := svc.ListInvoices(ctx, admin, InvoiceFilter{Limit: 2, Cursor: nextCursor})
	if err != nil {
		t.Fatalf("2 ページ目を取得できない: %v", err)
	}
	if len(second) != 2 || second[0].InvoiceNo != "INV-202701-0002" || second[1].InvoiceNo != "INV-202701-0001" {
		t.Fatalf("2 ページ目が違う: %+v", second)
	}
	if nextCursor != "" {
		t.Fatalf("最後のページは nextCursor が空のはず: got %q", nextCursor)
	}

	// Act & Assert: 不正なカーソル・絞り込み。
	if _, _, err := svc.ListInvoices(ctx, admin, InvoiceFilter{Cursor: "abc"}); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("UUID でないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
	if _, _, err := svc.ListInvoices(ctx, admin, InvoiceFilter{Cursor: uuid.NewString()}); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("存在しないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
	var ve *platform.ValidationError
	if _, _, err := svc.ListInvoices(ctx, admin, InvoiceFilter{Period: "2027-1"}); !errors.As(err, &ve) || ve.Field != "period" || ve.Reason != "invalid" {
		t.Fatalf("不正な期間は ValidationError(period, invalid)のはず: got %v", err)
	}
	if _, _, err := svc.ListInvoices(ctx, admin, InvoiceFilter{CustomerID: "abc"}); !errors.As(err, &ve) || ve.Field != "customer_id" || ve.Reason != "invalid" {
		t.Fatalf("UUID でない customer_id は ValidationError(customer_id, invalid)のはず: got %v", err)
	}
	if _, _, err := svc.ListInvoices(ctx, admin, InvoiceFilter{Status: "unknown"}); !errors.As(err, &ve) || ve.Field != "status" || ve.Reason != "invalid" {
		t.Fatalf("不正な状態は ValidationError(status, invalid)のはず: got %v", err)
	}
	if _, _, err := svc.ListInvoices(ctx, warehouse, InvoiceFilter{}); !errors.Is(err, platform.ErrForbidden) {
		t.Fatalf("warehouse は請求の一覧を取得できないはず: got %v", err)
	}

	// Act & Assert: 締めの一覧のページングと不正なカーソル。
	closings, closingCursor, err := svc.ListClosings(ctx, admin, ListParams{Limit: 1})
	if err != nil {
		t.Fatalf("締めの 1 ページ目を取得できない: %v", err)
	}
	if len(closings) != 1 || closingCursor != closings[0].ID {
		t.Fatalf("締めの 1 ページ目が違う: %+v cursor=%q", closings, closingCursor)
	}
	closings2, closingCursor2, err := svc.ListClosings(ctx, admin, ListParams{Limit: 1, Cursor: closingCursor})
	if err != nil {
		t.Fatalf("締めの 2 ページ目を取得できない: %v", err)
	}
	if len(closings2) != 1 || closings2[0].ID == closings[0].ID || closingCursor2 != "" {
		t.Fatalf("締めの 2 ページ目が違う: %+v cursor=%q", closings2, closingCursor2)
	}
	if _, _, err := svc.ListClosings(ctx, admin, ListParams{Cursor: "abc"}); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("UUID でないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
	if _, _, err := svc.ListClosings(ctx, admin, ListParams{Cursor: uuid.NewString()}); !errors.Is(err, platform.ErrInvalidCursor) {
		t.Fatalf("存在しないカーソルは ErrInvalidCursor のはず: got %v", err)
	}
}

func TestServiceGetInvoicePDFAndTenantSeparation(t *testing.T) {
	// Arrange: テナント A とテナント B を作る。
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantA := uuid.NewString()
	tenantB := uuid.NewString()
	createTestTenant(t, db, tenantA, "テナント A")
	createTestTenant(t, db, tenantB, "テナント B")
	actorAID := createTestActor(t, db, tenantA, "actor-a@example.com")
	actorBID := createTestActor(t, db, tenantB, "actor-b@example.com")
	adminA := platform.Actor{UserID: actorAID, TenantID: tenantA, Role: platform.RoleAdmin}
	adminB := platform.Actor{UserID: actorBID, TenantID: tenantB, Role: platform.RoleAdmin}
	salesA := platform.Actor{UserID: actorAID, TenantID: tenantA, Role: platform.RoleSales}

	cA := seedCustomer(t, db, tenantA, "C-001", "株式会社テスト", "東京都千代田区1-1-1")
	cB := seedCustomer(t, db, tenantB, "C-001", "別テナント商事", "北海道札幌市1-1-1")
	pA := seedProduct(t, db, tenantA, "P-001", "ボルト", 10)
	pB := seedProduct(t, db, tenantB, "P-001", "ボルト", 10)
	seedOrderAndShipment(t, db, tenantA, actorAID, cA, "SO-A", "SH-A", "2027-01-10", "shipped", []seedLine{
		{productID: pA, quantity: 7, unitPrice: 90, taxRate: 10},
	})
	seedOrderAndShipment(t, db, tenantB, actorBID, cB, "SO-B", "SH-B", "2027-01-10", "shipped", []seedLine{
		{productID: pB, quantity: 1, unitPrice: 100, taxRate: 10},
	})
	closingA, err := svc.RunClosing(ctx, adminA, RunClosingInput{PeriodStart: "2027-01-01", PeriodEnd: "2027-01-31"})
	if err != nil {
		t.Fatalf("テナント A の締めを実行できない: %v", err)
	}
	closingB, err := svc.RunClosing(ctx, adminB, RunClosingInput{PeriodStart: "2027-01-01", PeriodEnd: "2027-01-31"})
	if err != nil {
		t.Fatalf("テナント B の締めを実行できない: %v", err)
	}
	invoiceA := closingA.Invoices[0].ID
	invoiceB := closingB.Invoices[0].ID

	// Act: 請求の詳細を取得する。
	got, err := svc.GetInvoice(ctx, salesA, invoiceA)

	// Assert: 明細に受注番号・商品コード・商品名が付く。
	if err != nil {
		t.Fatalf("請求を取得できない: %v", err)
	}
	if got.InvoiceNo != "INV-202701-0001" || got.CustomerCode != "C-001" || got.CustomerName != "株式会社テスト" {
		t.Fatalf("請求のヘッダが違う: %+v", got)
	}
	if len(got.Lines) != 1 || got.Lines[0].OrderNo != "SO-A" || got.Lines[0].ProductCode != "P-001" ||
		got.Lines[0].ProductName != "ボルト" || got.Lines[0].Quantity != 7 || got.Lines[0].UnitPrice != 90 ||
		got.Lines[0].TaxRate != 10 || got.Lines[0].Amount != 630 {
		t.Fatalf("請求明細が違う: %+v", got.Lines)
	}
	if got.PDFGeneratedAt != nil {
		t.Fatalf("PDF を出す前は pdf_generated_at が nil のはず: %v", got.PDFGeneratedAt)
	}

	// Act: 請求書 PDF を生成する。
	before := time.Now().UTC().Add(-time.Second)
	pdf, filename, err := svc.InvoicePDF(ctx, salesA, invoiceA)

	// Assert: PDF のバイト列とファイル名が返る。
	if err != nil {
		t.Fatalf("請求書 PDF を生成できない: %v", err)
	}
	if !strings.HasPrefix(string(pdf), "%PDF-") || len(pdf) < 1000 {
		t.Fatalf("PDF のバイト列が返るはず: len=%d", len(pdf))
	}
	if filename != "INV-202701-0001.pdf" {
		t.Fatalf("ファイル名が違う: got %q", filename)
	}

	// Assert: pdf_generated_at が更新される。
	after, err := svc.GetInvoice(ctx, salesA, invoiceA)
	if err != nil {
		t.Fatalf("PDF 生成後の請求を取得できない: %v", err)
	}
	if after.PDFGeneratedAt == nil || after.PDFGeneratedAt.Before(before) {
		t.Fatalf("pdf_generated_at が更新されるはず: %v", after.PDFGeneratedAt)
	}
	if !after.UpdatedAt.Equal(*after.PDFGeneratedAt) {
		t.Fatalf("updated_at も PDF 生成日時になるはず: updated_at=%v pdf=%v", after.UpdatedAt, after.PDFGeneratedAt)
	}

	// Assert: 監査ログ invoice.pdf_generated が残る。
	var action, entityType, entityID, actorUserID string
	if err := db.Pool().QueryRow(ctx,
		`SELECT action, entity_type, entity_id::text, actor_user_id::text FROM audit_logs
		 WHERE tenant_id = $1 AND action = $2`, tenantA, audit.ActionInvoicePDFGenerated,
	).Scan(&action, &entityType, &entityID, &actorUserID); err != nil {
		t.Fatalf("監査ログを取得できない: %v", err)
	}
	if entityType != audit.EntityInvoice || entityID != invoiceA || actorUserID != actorAID {
		t.Fatalf("監査ログの項目が違う: action=%s entity_type=%s entity_id=%s actor=%s", action, entityType, entityID, actorUserID)
	}

	// Act & Assert: 他テナントの請求は取得も PDF 生成もできない。
	if _, err := svc.GetInvoice(ctx, adminA, invoiceB); !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの請求の取得は ErrNotFound のはず: got %v", err)
	}
	if _, _, err := svc.InvoicePDF(ctx, adminA, invoiceB); !errors.Is(err, ErrNotFound) {
		t.Fatalf("他テナントの請求の PDF 生成は ErrNotFound のはず: got %v", err)
	}
	var pdfCount int
	if err := db.Pool().QueryRow(ctx,
		`SELECT count(*) FROM audit_logs WHERE tenant_id = $1 AND action = $2`, tenantB, audit.ActionInvoicePDFGenerated,
	).Scan(&pdfCount); err != nil {
		t.Fatalf("監査ログを数えられない: %v", err)
	}
	if pdfCount != 0 {
		t.Fatalf("他テナントの操作で監査ログが残ってはいけない: got %d", pdfCount)
	}

	// Act & Assert: 存在しない ID と UUID でない ID は ErrNotFound。
	if _, err := svc.GetInvoice(ctx, adminA, uuid.NewString()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("存在しない ID の取得は ErrNotFound のはず: got %v", err)
	}
	if _, err := svc.GetInvoice(ctx, adminA, "abc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない ID の取得は ErrNotFound のはず: got %v", err)
	}
	if _, _, err := svc.InvoicePDF(ctx, adminA, "abc"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("UUID でない ID の PDF 生成は ErrNotFound のはず: got %v", err)
	}
}

func TestServiceExportInvoicesCSVWithPostgresStore(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actorID := createTestActor(t, db, tenantID, "actor@example.com")
	admin := platform.Actor{UserID: actorID, TenantID: tenantID, Role: platform.RoleAdmin}

	cA := seedCustomer(t, db, tenantID, "C-001", "株式会社テスト", "住所A")
	cB := seedCustomer(t, db, tenantID, "C-002", "テスト,商事", "住所B")
	p10 := seedProduct(t, db, tenantID, "P-010", "ボルト", 10)
	p08 := seedProduct(t, db, tenantID, "P-008", "食品", 8)

	seedOrderAndShipment(t, db, tenantID, actorID, cA, "SO-A1", "SH-A1", "2027-01-10", "shipped", []seedLine{
		{productID: p10, quantity: 3, unitPrice: 35, taxRate: 10},
		{productID: p08, quantity: 3, unitPrice: 33, taxRate: 8},
	})
	seedOrderAndShipment(t, db, tenantID, actorID, cA, "SO-A2", "SH-A2", "2027-01-20", "shipped", []seedLine{
		{productID: p10, quantity: 1, unitPrice: 100, taxRate: 10},
	})
	seedOrderAndShipment(t, db, tenantID, actorID, cB, "SO-B1", "SH-B1", "2027-01-31", "shipped", []seedLine{
		{productID: p10, quantity: 2, unitPrice: 500, taxRate: 10},
	})
	if _, err := svc.RunClosing(ctx, admin, RunClosingInput{PeriodStart: "2027-01-01", PeriodEnd: "2027-01-31"}); err != nil {
		t.Fatalf("締めを実行できない: %v", err)
	}

	// Act: 会計 CSV を出力する。
	raw, err := svc.ExportInvoicesCSV(ctx, admin, InvoiceFilter{})

	// Assert: 請求ごと・税率ごとに 1 行、invoice_no 順、税は税率ごとに端数切り捨て。
	if err != nil {
		t.Fatalf("会計 CSV を出力できない: %v", err)
	}
	want := strings.Join([]string{
		"invoice_no,customer_code,customer_name,period_start,period_end,tax_rate,taxable_amount,tax_amount,total",
		"INV-202701-0001,C-001,株式会社テスト,2027-01-01,2027-01-31,8,99,7,106",
		"INV-202701-0001,C-001,株式会社テスト,2027-01-01,2027-01-31,10,205,20,225",
		`INV-202701-0002,C-002,"テスト,商事",2027-01-01,2027-01-31,10,1000,100,1100`,
		"",
	}, "\n")
	if string(raw) != want {
		t.Fatalf("CSV の内容が違う:\ngot:\n%s\nwant:\n%s", raw, want)
	}
	if strings.Contains(string(raw), "\r") {
		t.Fatalf("改行は LF のはず: %q", raw)
	}

	// Act & Assert: 絞り込みが効く。
	filtered, err := svc.ExportInvoicesCSV(ctx, admin, InvoiceFilter{CustomerID: cB})
	if err != nil {
		t.Fatalf("取引先で絞った CSV を出力できない: %v", err)
	}
	wantFiltered := strings.Join([]string{
		"invoice_no,customer_code,customer_name,period_start,period_end,tax_rate,taxable_amount,tax_amount,total",
		`INV-202701-0002,C-002,"テスト,商事",2027-01-01,2027-01-31,10,1000,100,1100`,
		"",
	}, "\n")
	if string(filtered) != wantFiltered {
		t.Fatalf("絞った CSV の内容が違う:\ngot:\n%s", filtered)
	}
	empty, err := svc.ExportInvoicesCSV(ctx, admin, InvoiceFilter{Period: "2027-02"})
	if err != nil {
		t.Fatalf("該当なしの CSV を出力できない: %v", err)
	}
	if string(empty) != "invoice_no,customer_code,customer_name,period_start,period_end,tax_rate,taxable_amount,tax_amount,total\n" {
		t.Fatalf("該当なしはヘッダーだけのはず: %q", empty)
	}
}

func TestServiceRunClosingValidationWithPostgresStore(t *testing.T) {
	// Arrange
	ctx := context.Background()
	db, _, svc := setupPGTest(t)
	tenantID := uuid.NewString()
	createTestTenant(t, db, tenantID, "テスト商事")
	actor := platform.Actor{UserID: createTestActor(t, db, tenantID, "actor@example.com"), TenantID: tenantID, Role: platform.RoleAdmin}

	// Act & Assert: 入力の検証エラー。
	cases := []struct {
		name   string
		in     RunClosingInput
		field  string
		reason string
	}{
		{"開始日が空", RunClosingInput{PeriodStart: "", PeriodEnd: "2027-01-31"}, "period_start", "required"},
		{"存在しない日付", RunClosingInput{PeriodStart: "2027-01-01", PeriodEnd: "2027-02-30"}, "period_end", "invalid"},
		{"開始日が終了日より後", RunClosingInput{PeriodStart: "2027-02-01", PeriodEnd: "2027-01-31"}, "period_end", "out_of_range"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.RunClosing(ctx, actor, tc.in)
			var ve *platform.ValidationError
			if !errors.As(err, &ve) || ve.Field != tc.field || ve.Reason != tc.reason {
				t.Fatalf("ValidationError(%s, %s)のはず: got %v", tc.field, tc.reason, err)
			}
		})
	}

	// Assert: 検証エラーのときは締めも監査ログも残らない。
	var closingCount int
	if err := db.Pool().QueryRow(ctx, `SELECT count(*) FROM closings`).Scan(&closingCount); err != nil {
		t.Fatalf("締めを数えられない: %v", err)
	}
	if closingCount != 0 {
		t.Fatalf("検証エラーのときは締めを作らないはず: got %d", closingCount)
	}
}
