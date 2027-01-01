# API

Go の API が JSON を返す。フロントエンドは React の SPA で、同じオリジンの `/api` を呼ぶ。

## 共通の決まり

- パスの先頭は `/api/v1`。
- リクエストとレスポンスは JSON(UTF-8)。日付は `YYYY-MM-DD`、日時は RFC 3339。
- ID は UUID の文字列。金額と数量は整数。
- 一覧は `limit`(1〜100、既定 20)と `cursor` でページを送る。レスポンスは `{ "items": [...], "next_cursor": "..." | null }`。
- 絞り込みと並び順はクエリで指定する(`?status=confirmed&sort=ordered_on,desc`)。
- エラーは HTTP のステータスと次の形で返す。

```json
{
  "error": {
    "code": "credit_limit_exceeded",
    "message": "与信限度額を超えるため確認できません",
    "details": [{ "field": "total", "reason": "credit_limit", "limit": 1000000, "current": 900000, "requested": 250000 }]
  }
}
```

- 状態の更新は `PATCH`、状態遷移の操作は動詞のパス(`/confirm`、`/cancel`、`/ship`)にする。遷移の操作は冪等でないので、同じ操作の二重送信は 409 で拒否する。

## 認証と権限

- ログインは ALB の OIDC(Google)で行う。API は ALB が付ける `x-amzn-oidc-data` のヘッダからユーザーのメールを取り出し、`users` の `active` なユーザーと照合する。
- 段階 0 の API は `x-amzn-oidc-data` のペイロードの email を使い、署名は検証しない。ALB を通らない経路を作らず、本番に出す前に既存の構成の検証器(署名と signer の確認)を入れる。
- テナントはユーザーの所属から決める。リクエストでテナントを指定させない。
- ロールの確認は `internal/auth` で行い、ハンドラは「誰が」「何を」するかだけを書く。許可しないロールは 403 を返す。
- 権限の対応は [domain-model.md](domain-model.md) のロールと権限の表に従う。

## エンドポイント

### 自分とユーザー

| メソッド | パス | ロール | 内容 |
| --- | --- | --- | --- |
| GET | `/me` | 全員 | 自分の情報(テナント、ロール) |
| GET | `/users` | admin | ユーザー一覧 |
| POST | `/users` | admin | ユーザーを招待する(メール送信) |
| PATCH | `/users/{id}` | admin | 表示名、ロール、状態の変更 |

### マスタ

| メソッド | パス | ロール | 内容 |
| --- | --- | --- | --- |
| GET / POST | `/customers` | 全員 / admin・sales | 取引先の一覧と作成 |
| GET / PATCH | `/customers/{id}` | 全員 / admin・sales | 取引先の詳細(取引先別単価 `prices` を含む)と更新 |
| PUT | `/customers/{id}/prices` | admin・sales | 取引先別単価を `{ "items": [{ "product_id", "unit_price" }] }` の一覧で置き換える |
| GET / POST | `/products` | 全員 / admin | 商品の一覧と作成 |
| GET / PATCH | `/products/{id}` | 全員 / admin | 商品の詳細と更新 |
| GET / POST | `/warehouses` | 全員 / admin | 倉庫の一覧と作成 |
| PATCH | `/warehouses/{id}` | admin | 倉庫の更新 |

### 在庫

| メソッド | パス | ロール | 内容 |
| --- | --- | --- | --- |
| GET | `/stocks` | 全員 | 在庫の一覧(`warehouse_id`、`product_id`、`available_lt` で絞る) |
| GET | `/stocks/{warehouse_id}/{product_id}` | 全員 | 在庫の詳細(有効な引当の内訳つき) |
| GET / POST | `/goods-receipts` | 全員 / admin・warehouse | 入荷の一覧と登録 |
| GET / POST | `/stock-adjustments` | 全員 / admin・warehouse | 棚卸調整の一覧と登録 |

### 受注

| メソッド | パス | ロール | 内容 |
| --- | --- | --- | --- |
| GET | `/sales-orders` | admin・sales | 受注の一覧(`status`、`customer_id`、`ordered_on_from`、`ordered_on_to`) |
| POST | `/sales-orders` | admin・sales | 受注の作成(`draft`) |
| GET | `/sales-orders/{id}` | admin・sales | 受注の詳細(明細、引当、出荷の要約) |
| PATCH | `/sales-orders/{id}` | admin・sales | `draft` の受注の更新 |
| POST | `/sales-orders/{id}/confirm` | admin・sales | 与信チェックと引当を行い `confirmed` にする |
| POST | `/sales-orders/{id}/cancel` | admin・sales | 出荷前の受注を取り消す |
| POST | `/sales-orders/import` | admin・sales | 発注 CSV を取り込む(下記) |

受注の作成:

```json
POST /api/v1/sales-orders
{
  "customer_id": "…",
  "ordered_on": "2027-01-05",
  "requested_ship_on": "2027-01-10",
  "lines": [
    { "product_id": "…", "quantity": 10 }
  ]
}
```

単価は指定させず、API が R1 に従って決める。`unit_price` を指定できるのは管理者だけで、その場合も監査ログに残す。

受注の確認のレスポンスには、引当てきれなかった数量を含める。

```json
{
  "id": "…",
  "status": "confirmed",
  "lines": [
    { "product_id": "…", "quantity": 10, "allocated_quantity": 7, "backordered_quantity": 3 }
  ]
}
```

発注 CSV の取り込み:

- `Content-Type: multipart/form-data` でフィールド名 `file` のファイルを送る。文字コードは UTF-8、1 行目はヘッダー `customer_code,ordered_on,requested_ship_on,product_code,quantity`。
- `requested_ship_on` は空でよい。それ以外は必須。
- 同じ `customer_code`・`ordered_on`・`requested_ship_on` の行を 1 つの受注にまとめる(連続していなくてもよい)。
- 検証は全行に対して行い、1 行でも誤りがあれば何も登録せず、行番号と理由を返す(200 で `{ "imported": 0, "errors": [...] }`)。行番号はヘッダーを 1 行目として数える。
- 誤りがなければ受注を `draft` で作る。確認は画面から行う。応答は `{ "imported": 受注の件数, "errors": [] }`。

```json
{
  "imported": 0,
  "errors": [
    { "row": 3, "field": "product_code", "reason": "not_found" },
    { "row": 4, "field": "quantity", "reason": "invalid" }
  ]
}
```

与信限度額を超える受注の確認(`credit_limit_exceeded`)の details:

```json
{
  "error": {
    "code": "credit_limit_exceeded",
    "message": "与信限度額を超えるため確認できません",
    "details": [
      { "field": "total", "reason": "credit_limit", "limit": 1000000, "current": 900000, "requested": 250000 }
    ]
  }
}
```

### 出荷

| メソッド | パス | ロール | 内容 |
| --- | --- | --- | --- |
| GET | `/shipments` | admin・warehouse | 出荷の一覧(`status`、`shipped_on_from`、`shipped_on_to`) |
| POST | `/shipments` | admin・warehouse | 受注から出荷の下書きを作る(引当済の数量が上限) |
| GET | `/shipments/{id}` | admin・warehouse | 出荷の詳細(ピッキングリストの内容) |
| PATCH | `/shipments/{id}` | admin・warehouse | 下書きの数量の変更 |
| POST | `/shipments/{id}/ship` | admin・warehouse | 出荷を確定する |

### 締めと請求

| メソッド | パス | ロール | 内容 |
| --- | --- | --- | --- |
| GET | `/closings` | admin | 締めの一覧(新しい順) |
| POST | `/closings` | admin | 期間を指定して締めを実行する(同期処理) |
| GET | `/invoices` | admin・sales | 請求の一覧(`customer_id`、`period`、`status`) |
| GET | `/invoices/{id}` | admin・sales | 請求の詳細(明細、対象の受注) |
| GET | `/invoices/{id}/pdf` | admin・sales | 請求書 PDF(`application/pdf`) |
| GET | `/invoices/export.csv` | admin・sales | 会計連携用の CSV |

締め:

```json
POST /api/v1/closings
{ "period_start": "2027-01-01", "period_end": "2027-01-31" }
```

- 締め済み(`closed`)の期間と 1 日でも重なる期間は実行できない(409 `invalid_transition`)。
- 対象期間に `shipped_on` がある `shipped` の出荷を取引先ごとに集計し、取引先ごとに請求(`issued`)を作る。出荷が無い取引先には請求を作らない。
- 請求番号は `INV-YYYYMM-0001`(YYYYMM は `period_end` の年月)。
- 応答は締め 1 件。

```json
{
  "id": "…", "period_start": "2027-01-01", "period_end": "2027-01-31",
  "status": "closed", "executed_by": "…", "executed_at": "…",
  "invoices": [{ "id": "…", "invoice_no": "INV-202701-0001", "customer_id": "…", "customer_code": "C-001", "customer_name": "テスト商事", "total": 1125 }],
  "created_at": "…"
}
```

請求:

```json
{
  "id": "…", "invoice_no": "INV-202701-0001",
  "customer_id": "…", "customer_code": "C-001", "customer_name": "テスト商事",
  "closing_id": "…", "period_start": "2027-01-01", "period_end": "2027-01-31",
  "subtotal": 1030, "tax": 95, "total": 1125, "status": "issued",
  "lines": [{ "id": "…", "sales_order_id": "…", "order_no": "SO-202701-0001", "product_id": "…", "product_code": "P-001", "product_name": "ボルト", "quantity": 7, "unit_price": 90, "tax_rate": 10, "amount": 630 }],
  "pdf_generated_at": null, "created_at": "…", "updated_at": "…"
}
```

- 一覧の要素は `lines` を含めない。`period` は `YYYY-MM`(例: `2027-01`。`period_start` から `period_end` までがその月の 1 日〜末日の請求に当たるものを絞る)。一覧は `created_at DESC, id DESC`。
- PDF の応答は `Content-Type: application/pdf`、`Content-Disposition: attachment; filename="INV-202701-0001.pdf"`。生成時に `pdf_generated_at` を記録し、監査ログ `invoice.pdf_generated` を残す。
- `export.csv` は `Content-Type: text/csv; charset=utf-8`。1 行目はヘッダー `invoice_no,customer_code,customer_name,period_start,period_end,tax_rate,taxable_amount,tax_amount,total`。請求ごと・税率ごとに 1 行(`taxable_amount` はその税率の税抜合計、`tax_amount` はその税率の消費税、`total` はその税率の税込合計)。並びは `invoice_no` 順。絞り込みは `/invoices` と同じクエリ(`customer_id`、`period`、`status`)を使える。

### その他

| メソッド | パス | ロール | 内容 |
| --- | --- | --- | --- |
| GET | `/dashboard/summary` | 全員 | 本日の出荷、未引当の受注、与信超過の取引先、在庫不足の商品 |
| GET | `/audit-logs` | admin | 監査ログの一覧(`entity_type`、`entity_id`、`from`、`to`) |

ダッシュボードの集計(`GET /api/v1/dashboard/summary`):

```json
{
  "today_shipments": 2,
  "unallocated_orders": 1,
  "credit_exceeded_customers": 0,
  "low_stock_products": 3
}
```

- `today_shipments`: `shipped_on` が今日(UTC)の出荷の件数(状態は問わない)。
- `unallocated_orders`: `confirmed` で、明細に `quantity > allocated_quantity` の行がある受注の件数。
- `credit_exceeded_customers`: 未回収残高(`issued` の請求の `total` の合計)が与信限度額を超える取引先の件数。
- `low_stock_products`: 利用可能在庫(`on_hand - allocated`)が 0 以下の在庫行を持つ商品の件数(重複を除く)。

監査ログの `from` / `to` は `YYYY-MM-DD`。`from` の 0 時(UTC)以上、`to` の翌日 0 時(UTC)未満で絞る。

## エラーコード

| コード | HTTP | 意味 |
| --- | --- | --- |
| `unauthenticated` | 401 | ログインしていない(メールを取り出せない) |
| `forbidden` | 403 | ロールに権限がない、ユーザーが未登録、またはユーザーが無効 |
| `not_found` | 404 | 存在しない、または他テナントのデータ |
| `validation_failed` | 400 | 入力の誤り |
| `already_exists` | 409 | 同じ一意の値(メールなど)がすでにある |
| `credit_limit_exceeded` | 422 | 与信限度額を超える |
| `invalid_transition` | 409 | その状態からは遷移できない(締め済み、出荷済み、自分自身の変更、最後の管理者の変更など) |
| `insufficient_allocation` | 422 | 引当済を超える出荷 |
| `conflict` | 409 | 同時更新、二重送信 |
