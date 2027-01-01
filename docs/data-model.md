# データモデル

DB は PostgreSQL を使う。テーブル名と列名は snake_case、ID は UUID とする。

## 共通の決まり

- 業務のデータを持つテーブルは、すべて `tenant_id` を持つ([ADR-0001](adr/0001-multi-tenant-with-tenant-id-column.md))。
- 一意制約とインデックスは `tenant_id` を先頭に含める。例外は `users.email` で、ログイン時にメールからユーザーを引くため全体で一意にする(1 人のユーザーは 1 つのテナントにだけ属する)。
- すべてのテーブルに `created_at`、`updated_at` を持つ。監査ログは追記のみで `updated_at` を持たない。
- 金額は整数の円(税抜・税・税込をそれぞれ列に持つ)。数量は整数。
- 削除は論理削除にせず、状態(`status`)で扱う。受注などの取引データは消さない。

## テーブル

### テナントとユーザー

| テーブル | 主な列 | 制約 |
| --- | --- | --- |
| `tenants` | `id`, `name`, `status` | — |
| `users` | `id`, `tenant_id`, `email`, `display_name`, `role`, `status`, `last_login_at` | `UNIQUE (email)`。`role` は `admin` / `sales` / `warehouse`。`status` は `active` / `disabled` |

### マスタ

| テーブル | 主な列 | 制約 |
| --- | --- | --- |
| `customers` | `id`, `tenant_id`, `code`, `name`, `billing_address`, `closing_day`, `payment_terms_days`, `credit_limit`, `status` | `UNIQUE (tenant_id, code)`。`closing_day` は 1〜31。`credit_limit >= 0` |
| `products` | `id`, `tenant_id`, `code`, `name`, `unit`, `list_price`, `tax_rate`, `status` | `UNIQUE (tenant_id, code)`。`tax_rate` は 10 または 8。`list_price >= 0` |
| `customer_prices` | `id`, `tenant_id`, `customer_id`, `product_id`, `unit_price` | `UNIQUE (tenant_id, customer_id, product_id)`。`unit_price >= 0` |
| `warehouses` | `id`, `tenant_id`, `code`, `name`, `status` | `UNIQUE (tenant_id, code)` |

### 在庫

| テーブル | 主な列 | 制約 |
| --- | --- | --- |
| `stocks` | `id`, `tenant_id`, `warehouse_id`, `product_id`, `on_hand`, `allocated` | `UNIQUE (tenant_id, warehouse_id, product_id)`。`CHECK (on_hand >= 0 AND allocated >= 0 AND allocated <= on_hand)` |
| `goods_receipts` | `id`, `tenant_id`, `warehouse_id`, `product_id`, `quantity`, `received_on`, `note`, `created_by` | `quantity > 0` |
| `stock_adjustments` | `id`, `tenant_id`, `warehouse_id`, `product_id`, `on_hand_before`, `on_hand_after`, `reason`, `created_by` | `on_hand_after >= allocated` |

利用可能在庫は列に持たず `on_hand - allocated` で求める。

### 受注

| テーブル | 主な列 | 制約 |
| --- | --- | --- |
| `sales_orders` | `id`, `tenant_id`, `order_no`, `customer_id`, `ordered_on`, `requested_ship_on`, `status`, `subtotal`, `tax`, `total`, `created_by` | `UNIQUE (tenant_id, order_no)`。`status` は `draft` / `confirmed` / `partially_shipped` / `shipped` / `cancelled` |
| `sales_order_lines` | `id`, `tenant_id`, `sales_order_id`, `line_no`, `product_id`, `quantity`, `unit_price`, `tax_rate`, `amount`, `allocated_quantity`, `shipped_quantity` | `CHECK (0 <= allocated_quantity AND allocated_quantity <= quantity)`、`CHECK (0 <= shipped_quantity AND shipped_quantity <= allocated_quantity)` |

### 引当と出荷

| テーブル | 主な列 | 制約 |
| --- | --- | --- |
| `stock_allocations` | `id`, `tenant_id`, `sales_order_line_id`, `warehouse_id`, `product_id`, `quantity`, `status` | `status` は `active` / `released` / `shipped` |
| `shipments` | `id`, `tenant_id`, `shipment_no`, `sales_order_id`, `shipped_on`, `status`, `created_by`, `shipped_by`, `shipped_at` | `UNIQUE (tenant_id, shipment_no)`。`status` は `draft` / `shipped` |
| `shipment_lines` | `id`, `tenant_id`, `shipment_id`, `sales_order_line_id`, `warehouse_id`, `product_id`, `quantity` | `quantity > 0` |

### 請求

| テーブル | 主な列 | 制約 |
| --- | --- | --- |
| `closings` | `id`, `tenant_id`, `period_start`, `period_end`, `status`, `executed_by`, `executed_at` | `UNIQUE (tenant_id, period_start, period_end)`。`status` は `open` / `closed` |
| `invoices` | `id`, `tenant_id`, `invoice_no`, `customer_id`, `closing_id`, `period_start`, `period_end`, `subtotal`, `tax`, `total`, `status`, `pdf_generated_at` | `UNIQUE (tenant_id, invoice_no)`。`status` は `issued` / `paid` |
| `invoice_lines` | `id`, `tenant_id`, `invoice_id`, `sales_order_id`, `product_id`, `quantity`, `unit_price`, `tax_rate`, `amount` | — |

### 共通

| テーブル | 主な列 | 制約 |
| --- | --- | --- |
| `audit_logs` | `id`, `tenant_id`, `actor_user_id`, `action`, `entity_type`, `entity_id`, `before`, `after`, `created_at` | `before` と `after` は JSONB。更新しない |
| `document_numbers` | `tenant_id`, `kind`, `period`, `last_seq` | `PRIMARY KEY (tenant_id, kind, period)`。`kind` は `sales_order` / `shipment` / `invoice`。`period` は `YYYYMM` |

## 採番

受注番号 `SO-YYYYMM-0001`、出荷番号 `SH-YYYYMM-0001`、請求番号 `INV-YYYYMM-0001`。

`document_numbers` の行を `UPDATE ... SET last_seq = last_seq + 1 WHERE ... RETURNING last_seq` で増やし、同じトランザクションで採番する。行がなければ `INSERT ... ON CONFLICT DO UPDATE` で作る。採番の抜けは許すが、重複は許さない。

## トランザクションとロック

| 操作 | トランザクションの中で行うこと |
| --- | --- |
| 受注の確認 | 与信チェック → 在庫行を `SELECT ... FOR UPDATE` でロック → 引当の作成と `stocks.allocated` の加算 → 受注明細の `allocated_quantity` の更新 → 受注の状態更新 → 監査ログ |
| 受注の取消 | 有効な引当を取得して `stocks.allocated` を減算 → 引当を `released` に → 受注を `cancelled` に → 監査ログ |
| 入荷 | 在庫行をロック(なければ作成)→ `on_hand` の加算 → 入荷の記録 |
| 出荷確定 | 出荷明細の倉庫と商品の在庫行を商品 ID の昇順、倉庫 ID の昇順でロック(デッドロックを避ける)→ `on_hand` と `allocated` を同時に減算 → 対応する有効な引当を、引当の数量がちょうど出荷数量なら `shipped` に、多ければ引当の数量を減らして `active` のまま残す → 受注明細の `shipped_quantity` の更新 → 受注の状態更新 → 監査ログ |
| 締め | 締め期間と重なる `closed` が無いことを確認 → 対象期間の `shipped` の出荷明細 1 行につき請求明細 1 行(数量は出荷数量)を作り、取引先ごとに請求をまとめる → 請求番号を採番 → 締めを `closed` に → 監査ログ(`closing.executed` と請求ごとの `invoice.issued`) |

複数の在庫行をロックする操作は、行の順番を固定してデッドロックを避ける。

## 締め済み期間の保護

`closed` の締めがある期間に、受注日・出荷日が入る操作(受注の作成・確認・取消、出荷の作成・確定)は拒否する。判定は締めテーブルを同じトランザクションで確認する。

## 税の計算

1. 明細ごとに `amount = unit_price * quantity`。
2. 税率ごとに `amount` を合計し、`tax = floor(合計 * tax_rate / 100)`。
3. `subtotal = 全税率の合計`、`total = subtotal + 全税率の tax の合計`。

受注の確認時と出荷確定時の金額は、明細の単価と数量から計算し直さず、保存した値を使う。
