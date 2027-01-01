# order-inventory-saas

BtoB の受発注と在庫管理を扱う、マルチテナントの業務 SaaS。
発注を受けてから在庫を引き当て、出荷し、月次で締めて請求書を出すまでを 1 つのアプリで扱う。

フリーランス案件でよく求められる構成(Go の API、React の SPA、Postgres、OIDC のログイン、ロールによる権限、排他制御、CSV 入出力、帳票、監査ログ)を、実在する業務の流れの中で一通り使うことを目的にしている。

## 読む順

1. [docs/theme.md](docs/theme.md) — テーマの選定理由と、募集の調査結果
2. [docs/domain-model.md](docs/domain-model.md) — 用語、ロール、業務の流れ、ルール
3. [docs/data-model.md](docs/data-model.md) — テーブル設計、制約、トランザクション
4. [docs/api.md](docs/api.md) — API の決まりとエンドポイント
5. [docs/screens.md](docs/screens.md) — 画面一覧と画面ごとの要素
6. [docs/roadmap.md](docs/roadmap.md) — 段階分け
7. [docs/adr/](docs/adr/) — 設計判断の記録(ADR)
8. [docs/handoff.md](docs/handoff.md) — 引き継ぎ(現在の状態、残課題、次にやること)

ドキュメントの一覧は [docs/README.md](docs/README.md) にある。

## ディレクトリ構成(予定)

| パス | 内容 |
| --- | --- |
| `docs/` | 設計書と ADR |
| `backend/` | Go の API(業務ごとのパッケージ構成) |
| `frontend/` | React の SPA(feature ごとの構成) |
| `compose.yaml` | ローカル開発用の docker compose(Postgres、API、Web、Mailpit、通知コマンド `notify`) |
| `infra/` | 本番の構成(Terraform)。既存の構成を流用する |

段階 0(基盤)、段階 1(MVP: マスタ、在庫、受注、出荷)、段階 2(発注 CSV、与信、請求、締め、通知)は実装済み。次は [docs/roadmap.md](docs/roadmap.md) の段階 3(取引先ポータル、入金消込、AI 検索)。

## ローカルで動かす

Docker と Docker Compose があれば、Postgres、API、Web、メール確認用の Mailpit をまとめて起動できる。

```sh
cp .env.example .env
docker compose up --build
```

ブラウザで http://localhost:3000 を開く。ローカルでは `AUTH_DEV_EMAIL`(既定は `admin@example.com`)のユーザーとして扱われ、`INITIAL_ADMIN_EMAIL` の初期管理者が作られる。
メール通知は `docker compose run --rm notify` で 1 回実行し、届いたメールは Mailpit(http://localhost:8025)で見る。
環境変数の意味、curl での動作確認、テストの回し方は [docs/local-development.md](docs/local-development.md) にある。
