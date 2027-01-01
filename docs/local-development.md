# ローカル開発環境

手元の PC で API と Web のフロントエンドを動かし、業務の流れとロールごとの動きを確かめるための手順である。
構成の判断は [ADR-0003](adr/0003-adopt-go-react-postgres-oidc.md) に記録した。

## 前提

- Docker と Docker Compose
- 任意: Node.js 26 と npm(フロントエンドだけを npm で動かすとき)
- 任意: Go 1.27(API だけを手元で動かすとき)

## ディレクトリ構成

| パス | 内容 |
| --- | --- |
| `compose.yaml` | ローカル開発用の docker compose(Postgres、API、Web、Mailpit、通知コマンド `notify`) |
| `.env.example` | ローカル開発用の環境変数の例(`AUTH_DEV_EMAIL`、`INITIAL_ADMIN_EMAIL`、`INITIAL_TENANT_NAME`、`MAIL_FROM`) |
| `backend/` | Go の API。起動は `cmd/api`、メール通知のコマンドは `cmd/notify`、業務は `internal/` のパッケージ、マイグレーション(`internal/platform/migrations/*.sql`)を含む |
| `frontend/` | React + Vite の SPA。本番は nginx のコンテナで配る |

## 起動手順

リポジトリのルートで、`.env` を用意してから起動する。`.env` は git にコミットしない。

```sh
cp .env.example .env
# 必要なら .env を書き換える(既定のままでも動く)
docker compose up --build
```

- ブラウザで http://localhost:3000 を開く。Web の nginx が `/api/` を API(`http://api:8080`)にプロキシする。
- ローカルでは OIDC のログインを置き換え、`AUTH_DEV_EMAIL`(既定は `admin@example.com`)のユーザーとして認証されたものとして扱う。ローカル専用の仕組みであり、本番の構成には設定しない。
- `INITIAL_ADMIN_EMAIL`(既定は `admin@example.com`)のユーザーが、テナント `INITIAL_TENANT_NAME`(既定は `デモテナント`)の admin として、テナントとユーザーが空のときだけ作られる。
- `users` が空でないと初期管理者は作られない。作り直すときは `docker compose down -v` で DB のボリュームを消してから起動する。
- Go のコードやマイグレーションを変えたあとは、`--build` を付けて作り直す。
- 時刻はすべて UTC で扱う(`compose.yaml` でも `TZ=UTC` を設定している)。
- ほかの開発環境がポート 5432・8080・3000・8025・1025 を使っているときは、`.env` で `DB_PORT`・`API_PORT`・`WEB_PORT`・`MAILPIT_UI_PORT`・`MAILPIT_SMTP_PORT` を変える(ホスト側のポートだけが変わり、コンテナ同士の通信は変わらない)。
- メール通知の確認は「メール通知」の節を見る。

## curl での動作確認

API(http://localhost:8080)を直接叩くときも、`AUTH_DEV_EMAIL` のユーザーとして扱われる。

```sh
# ヘルスチェック(認証なしで 200)
curl -i http://localhost:8080/healthz

# 自分の情報(テナント、ロール)
curl -sS http://localhost:8080/api/v1/me

# ユーザー一覧(admin のみ)
curl -sS http://localhost:8080/api/v1/users
```

Web の nginx を通した確認もできる。

```sh
curl -sS http://localhost:3000/api/v1/me
curl -i http://localhost:3000/healthz
```

## メール通知

段階 2 のメール通知は、出荷遅延と与信超過を、そのテナントの有効な管理者にメールで知らせる。
送信は API ではなく、通知コマンド(`cmd/notify`)を 1 回実行して行う。

ローカルでは、API も通知コマンドも SMTP で Mailpit(compose の `mailpit` サービス)に送る。
届いたメールはブラウザで http://localhost:8025 を開くと見られる。
Mailpit はローカル専用のメールサーバーで、外には送らない。本番は Amazon SES を使う。

通知コマンドはプロファイル `tools` を付けているので、通常の `docker compose up` では起動しない。
先に `docker compose up` しておいてから、次で 1 回実行する。

```sh
docker compose run --rm notify
```

- 送信元は `MAIL_FROM`(既定は `noreply@example.link`)、SMTP の接続先は `SMTP_ADDR`(`mailpit:1025`)。
- 対象のデータ(出荷予定日を過ぎた未出荷の受注、与信限度額を超えた取引先)がなければ、メールは送られない。

## DB への接続

DB は compose の `db` サービスで動き、Postgres のポート 5432 をホストに公開している。

| 項目 | 値 |
| --- | --- |
| ホスト | `localhost` |
| ポート | `5432` |
| データベース | `order_inventory` |
| ユーザー | `postgres` |
| パスワード | `postgres` |
| SSL | 無効(`sslmode=disable`) |

## マイグレーション

マイグレーションは `backend/internal/platform/migrations/*.sql` を API のバイナリに埋め込み(embed)、起動時にファイル名順に適用する。
適用済みのマイグレーションは `schema_migrations` に記録され、再適用されない。
スキーマを変えるときは新しいファイル(例: `0002_xxx.sql`)を追加し、適用済みのファイルは書き換えない。

## テストの実行

### Go

Go は Docker の `golang:1.27-bookworm` イメージで実行する。`backend/` で次を実行する。

```sh
cd backend
docker run --rm -v "$PWD":/src -w /src -v go-mod-cache:/go/pkg/mod \
  golang:1.27-bookworm go test ./...
```

Postgres を使う統合テストは、`TEST_DATABASE_DSN` を渡すと動く。渡さないときはスキップされる。
テスト用の DB を用意して渡す。compose の `db` を使うときは、Docker のコンテナからホストの Postgres に届くよう `host.docker.internal` を指定する。

```sh
# compose の DB とは別にテスト用の Postgres を起動する例
docker run -d --name order-inventory-test-db \
  -e POSTGRES_DB=order_inventory_test \
  -e POSTGRES_USER=postgres \
  -e POSTGRES_PASSWORD=postgres \
  -p 5433:5432 postgres:18-alpine

cd backend
docker run --rm -v "$PWD":/src -w /src -v go-mod-cache:/go/pkg/mod \
  -e TEST_DATABASE_DSN='postgres://postgres:postgres@host.docker.internal:5433/order_inventory_test?sslmode=disable' \
  golang:1.27-bookworm go test ./...
```

### Web

```sh
cd frontend
npm ci
npm test -- --run
npm run build
```

Vitest で実行し、カバレッジは lcov で `frontend/coverage/lcov.info` に出す。

## フロントだけ npm で動かす

Web のコードを変えながら確かめるときは、Vite の開発サーバーを使う。API は compose で動かしておく。

```sh
cd frontend
npm ci
npm run dev
```

- http://localhost:5173 で開く。
- `/api` へのリクエストは `http://localhost:8080`(compose の API)にプロキシされる。

## 本番との違い

| 項目 | 本番 | ローカル |
| --- | --- | --- |
| 認証 | ALB の OIDC(Google)。本番に出す前に、既存の構成の検証器(署名と `signer` の確認)を API に追加する | `x-amzn-oidc-data` ヘッダがないので、`AUTH_DEV_EMAIL` のユーザーとして扱う |
| DB 接続 | Secrets Manager からパスワードを取得して RDS に接続する | `DATABASE_DSN` で Postgres に直接接続する |
| 配信 | ALB がパスで `/` を Web、`/api` を API に振り分ける | nginx が `/api/` を `http://api:8080` にプロキシする |
| 初期 admin | 本番の構成で指定する | `INITIAL_ADMIN_EMAIL`(`.env`)。テナントとユーザーが空のときだけ作る |
| メール送信 | Amazon SES に送る | SMTP で Mailpit(`mailpit:1025`)に送り、http://localhost:8025 で見る |

## 注意

- `AUTH_DEV_EMAIL` はローカル専用である。本番の構成には設定しない。設定すると、ALB を通らないリクエストが誰でもその email として通る。
- 段階 0 の API は `x-amzn-oidc-data` の署名を検証しない(ペイロードの email をそのまま使う)。API に外から直接届く経路を作らない。本番に出す前に検証器を追加する。
- `.env` は git にコミットしない(`.gitignore` に入っている)。
- 認証情報やパスワードを git に書かない。`compose.yaml` の値はローカル専用の固定値である。
