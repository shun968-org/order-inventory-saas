# 引き継ぎ(2027-01-01 時点)

新しいセッションを始めるときに、最初に読むためのまとめ。
決まりごとは [CLAUDE.md](../CLAUDE.md)、設計は [docs/README.md](README.md) の順に読む。

## このリポジトリ

- `shun968-org/order-inventory-saas`(Public)。BtoB 受発注・在庫管理 SaaS。
- 旧 `worker` リポジトリの `order-inventory-saas/` から履歴ごと移した。旧ディレクトリは参照しない。
- ブランチ運用は git flow([CLAUDE.md](../CLAUDE.md) の「コミット・PR・ブランチ」)。
  `main` と `staging` は直 push 禁止(管理者も対象)。作業は `staging` から `feat/*`・`fix/*`・`chore/*`・`docs/*` を切り、`staging` へ PR(squash merge)。
  リリースは `staging` → `main` へ PR(merge commit)。本番の緊急修正は `main` から `hotfix/*`。

## 現在の状態

- **段階 0(基盤)、段階 1(MVP: マスタ・在庫・受注・出荷)、段階 2(発注 CSV・与信・請求・締め・通知)は完了**(2027-01-01)。
- **段階 3 は未着手**([roadmap.md](roadmap.md))。
- バックエンド: Go 1.27、業務ごとのパッケージ(`internal/` 配下)、Postgres は pgx、HTTP は標準の `net/http`。
- フロントエンド: React 19 + TypeScript + Vite + react-router。feature ごとに分割。
- DB マイグレーション: `backend/internal/platform/migrations/0001`〜`0003`(起動時に自動適用)。
- テスト: バックエンドは単体 + Postgres 統合(`TEST_DATABASE_DSN` があるときだけ統合テストが動く)、フロントエンドは Vitest + Testing Library + MSW。
- CI: `.github/workflows/checks.yml`(ADR 書式・Go/Web の依存検査、Go テスト(Postgres サービス付き)、フロントのテストとビルド)。

## 動かし方・テスト

手順の詳細は [local-development.md](local-development.md)。要点だけ:

```sh
# 起動(Postgres、API、Web、Mailpit)。ほかの開発環境とポートがぶつかるときは .env で DB_PORT / API_PORT / WEB_PORT / MAILPIT_UI_PORT / MAILPIT_SMTP_PORT を変える
cp .env.example .env
docker compose up --build

# メール通知を 1 回実行(出荷遅延と与信超過。ローカルは Mailpit に届き http://localhost:8025 で見られる)
docker compose run --rm notify
```

- ローカルの認証は `AUTH_DEV_EMAIL`(既定 `admin@example.com`)。`x-amzn-oidc-data` ヘッダに JWT の形で `{"email": "..."}` を入れると、そのメールのユーザーとして扱われる(署名は検証しない。ロールの確認に使える)。
- Go のテスト(ホストに Go が無いので Docker で回す):

```sh
cd backend
docker run --rm -v "$PWD":/src -w /src -v go-mod-cache:/go/pkg/mod \
  golang:1.27-bookworm go test ./...
```

- Postgres 統合テスト: 一時的に `postgres:18-alpine` を docker network 上に立て、`TEST_DATABASE_DSN` を渡して `go test ./... -count=1` を実行する(既存のテストは `pg_advisory_lock(727001)` で直列化している)。終了後にコンテナとネットワークを削除する。
- フロントエンド: `cd frontend && npm test -- --run && npm run build`
- 依存の検査: `scripts/check-adr-format.sh docs/adr/*.md`、`scripts/check-go-layering.sh`、`scripts/check-web-layering.sh`

## アーキテクチャの要点

- パッケージの依存の向きと、新規パッケージを足すときの手順は [CLAUDE.md](../CLAUDE.md) の「アーキテクチャ」。
  パッケージを足したら `scripts/check-go-layering.sh` の許可表と `CLAUDE.md` の表を更新する。
- テナント分離: `platform.DB.WithTenant` が渡す `platform.TenantTx` は、引数の先頭に `tenant_id` を `$1` として自動で差し込む。SQL は必ず `tenant_id = $1` を書く。
- 共通のエラーと `platform.Actor` は `internal/platform`。業務パッケージのエラーは `fmt.Errorf("...: %w", platform.ErrXxx)` で包み、HTTP 層は `errors.Is` / `errors.As` で状態コードに変える。
- 監査ログは `audit.InsertTx` を変更と同じトランザクションで呼ぶ。
- 業務をまたぐ更新(受注確認の引当、出荷確定の在庫減、締め、与信の残高参照など)は、その操作を持つパッケージの PostgresStore が `WithTenant` の中でまとめて行う。業務パッケージ同士は import しない。
- フロントエンド: ルートは `src/App.tsx`、メニューとロール別の出し分けは `src/components/Header.tsx`、画面は `src/features/<業務>/`。feature 同士は import しない。共通の通信は `src/api/client.ts`、表示の整形は `src/lib/format.ts`。
- 請求書 PDF: `internal/billing/pdf.go`(go-pdf/fpdf + IPAexGothic を embed。フォントとライセンスは `internal/billing/fonts/`)。
- ロール: `admin` / `sales` / `warehouse`。権限の表は [domain-model.md](domain-model.md) と `internal/auth/policy.go` の両方を合わせる。

## 実装済みの業務ルールの要点

- R1 単価の決定(明細指定(admin のみ) > 取引先別単価 > 標準単価)、R2 税計算(税率ごとに合計して 1 円未満切り捨て)。
- R3 与信チェック: 受注の確認時に「未回収残高(`invoices` の `status='issued'` の `total` 合計)+ 今回の税込合計 <= 与信限度額」。超過は 422 `credit_limit_exceeded`(details に limit / current / requested)。引当も状態変更も行わない。
- R4/R5 引当: 有効な倉庫を倉庫コード昇順に見て、在庫行を `SELECT ... FOR UPDATE` でロックして引当てる。足りない分はバックオーダー。同時確認でも合計が実在庫を超えないことを統合テストで確認済み。
- R6 出荷確定: 在庫行を商品 ID 昇順・倉庫 ID 昇順でロックし、`on_hand` と `allocated` を同時に減らす。部分出荷では引当の数量を減らして `active` のまま残す(2 回に分けて出荷できる)。
- R7 取消: 下書きを含む出荷が 1 件でもあれば取消不可(409)。
- R8 締め: 対象期間の `shipped` の出荷明細 1 行につき請求明細 1 行(数量は出荷数量)。締め済みの期間と重なる締めは 409。締め済み期間の受注・出荷の作成・変更・確認・確定・取消は 409。請求番号は `INV-YYYYMM-0001`(YYYYMM は `period_end`)。
- 発注 CSV: 同じ `customer_code`・`ordered_on`・`requested_ship_on` の行を 1 受注にまとめる。1 行でも誤りがあれば何も登録せず `errors` を返す(200)。
- 通知: `cmd/notify` が全テナントを走査し、出荷遅延(`requested_ship_on` < 今日で未出荷の明細がある受注)と与信超過(未回収残高 > 与信限度額)を、そのテナントの有効な admin にメールする。

## 既知の残課題・注意点(段階 3 の前に知っておくこと)

- **OIDC の署名検証が未実装**: API は `x-amzn-oidc-data` のペイロードの email をそのまま使う。ALB を通らない経路を作らないこと。本番に出す前に、既存の `observability-security-stack` の検証器(署名と signer の確認)を入れる。`docs/api.md` と `docs/local-development.md` にも明記している。
- **入金消込が無い**: `invoices.status='paid'` はまだ使われない。未回収残高は `issued` の `total` 合計。段階 3 で入金消込を入れるときは、与信チェック(受注の PostgresStore の Confirm)とダッシュボード・通知の未回収残高の計算も合わせる。
- **本番の infra/ は未作成**: Terraform は無い。既存の `observability-security-stack` の構成(ECS Fargate、RDS、OIDC の ALB、OpenTelemetry)を流用する想定(ADR-0003)。メールは本番は SES、ローカルは Mailpit。
- **通知の定期実行が未定**: 今は `docker compose run --rm notify`(コンテナの `/notify`)を手で 1 回実行するだけ。ECS Scheduled Task などに載せるのは未着手。
- **発注 CSV の細部**: 行番号は csv.Reader のレコード番号(空行があると物理行番号とずれる)。1 受注あたりの明細 100 件上限は Import には適用していない。数量の理由コードは 空=required / 非整数・0 以下=invalid。
- **フロントエンドの細部**: `src/App.test.tsx` の MSW のオプションが `onUnhandledFrame`(正しくは `onUnhandledRequest`)のまま。テストは通っているが、直すと `/dashboard/summary` のハンドラー追加が要る。段階 2 で追加した一部のクラス(`summary-value`、`summary-link`、`invoice-status-*`)は `styles.css` に未定義(既存クラスで最低限の見た目は出る)。
- **取引先ポータルは未着手**: 現在の `users` はテナント内の社員だけ。取引先ユーザーのログインを足すときは、`users.email` が全体で一意である前提(data-model.md)と、ロールの設計を見直す必要がある。ADR を起こしてから始める。
- **テストの準備データ**: 各パッケージの Postgres 統合テストは同じ DB を TRUNCATE するので `pg_advisory_lock(727001)` で直列化している。新しい統合テストも同じやり方に合わせる。
- **スモークスクリプトは未コミット**: 段階 1・2 の通し確認は一時的な Python スクリプトで行った(リポジトリには無い)。繰り返し使うなら `scripts/` に置くとよい。

## 次にやること(段階 3 のたたき台)

[roadmap.md](roadmap.md) の段階 3。着手するときに、先に完了条件を roadmap.md へ追記する。

1. **入金消込**: 請求への入金の紐付け(部分入金を含むか決める)、未回収残高の更新、与信チェック・ダッシュボード・通知への反映、`invoices.status='paid'` への遷移、監査ログ、画面。
2. **取引先ポータル**: 取引先ユーザーのログインと発注・受注状況の確認。認証(ALB の OIDC をそのまま使うか)、ロール、テナント分離の考え方の変更が大きいので ADR を先に書く。
3. **AI 検索(RAG)**: 受注・取引先・商品の自然文検索。権限の範囲(テナントとロール)だけで検索する。埋め込みと保存先(Postgres の pgvector など)の選定を ADR に。
4. **数量割引などの単価ルール**: R1 の優先順位を更新し、受注明細への適用と監査ログを足す。

進め方:

- 独立した作業はサブエージェントに分担させて並行に進める(速くなるなら必ず分担する)。
- 変更は `staging` から `feat/*` を切って PR、まとまったら `staging` → `main` の PR。
- コミットは Conventional Commits の件名のみ。本文・トレーラー・PR へのツール由来の文言は入れない。
- 設計を変えたら該当するドキュメント(`domain-model.md`、`data-model.md`、`api.md`、`screens.md`)と ADR も合わせて更新する。
