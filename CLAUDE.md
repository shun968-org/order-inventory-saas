# リポジトリのルール

## 引き継ぎ

- セッションを始めるときは [docs/handoff.md](docs/handoff.md) を読む。現在の状態(段階 0〜2 完了、段階 3 未着手)、動かし方、既知の残課題、次にやることをまとめている。
- 設計の詳細は [docs/README.md](docs/README.md) の順に読む。

## 秘密・利用者固有の値

- 利用者固有の値(ドメイン、個人メール、アカウント ID など)をドキュメント・ソース・設定例に書かない。サンプルは `example.com` や `<ドメイン>` のようなプレースホルダにする。
- `.env` は git 管理に含めない(`.env.example` だけを置く)。履歴にも残さない。
- 本番 DB の中身をログや別の保存先に残さない。
- `compose.yaml` の値(パスワードなど)はローカル専用の固定値である。本番の構成には流用しない。

## コミット・PR・ブランチ

git flow でブランチを管理する。

| ブランチ | 役割 | ルール |
| --- | --- | --- |
| `main` | 本番 | 直コミット禁止。`staging` からの PR でのみ更新する |
| `staging` | 結合・検証 | 直コミット禁止。`feat/*`・`fix/*`・`chore/*`・`docs/*` からの PR でのみ更新する |
| `feat/<topic>` | 機能追加 | `staging` から分岐し、`staging` へ PR を出す |
| `fix/<topic>` | `staging` 向けの修正 | `staging` から分岐し、`staging` へ PR を出す |
| `chore/<topic>`・`docs/<topic>` | 基盤・ドキュメントの変更 | `staging` から分岐し、`staging` へ PR を出す |
| `hotfix/<topic>` | 本番の緊急修正 | `main` から分岐し、`main` へ PR を出す。マージ後に `staging` へも取り込む |

- `main` と `staging` は GitHub のブランチ保護で直 push を禁止している(管理者も対象)。
- 機能の PR は `staging` へ出し、squash merge する。リリースは `staging` から `main` へ PR を出し、merge commit で取り込む。
- マージ後に head ブランチは削除する。
- コミットメッセージは Conventional Commits の件名のみ(`feat:`、`fix:`、`docs:`、`chore:` など)。本文・`Refs`・`Co-Authored-By` などのトレーラーは付けない。
- PR の本文に `🤖 Generated with Claude Code` などのツール由来の文言を入れない。過去のものからも消す。

## ドキュメント・ADR

- ドキュメントは日本語で書く。
- 設計判断は ADR(`docs/adr/`)に記録し、`scripts/check-adr-format.sh` を通す。採用済み ADR のコンテキストと決定は書き換えず、結果に追記する。
- 構成を変えたら、関連するドキュメント(`README.md`、`docs/local-development.md`、`docs/roadmap.md` など)も合わせて更新する。

## アーキテクチャ

- Go の API(`backend/`)は業務ごとのパッケージに分ける。層(handler / service / repository)でパッケージを切らない。
- パッケージの依存は内向き。import してよい組は次の表のとおりで、業務パッケージ同士は互いを呼ばない。

  | パッケージ | import してよい同じモジュール内のパッケージ |
  | --- | --- |
  | `internal/platform` | なし |
  | `internal/audit` | `internal/platform` |
  | `internal/tenant` | `internal/audit`、`internal/platform` |
  | `internal/user` | `internal/audit`、`internal/platform` |
  | `internal/customer` | `internal/audit`、`internal/platform` |
  | `internal/product` | `internal/audit`、`internal/platform` |
  | `internal/inventory` | `internal/audit`、`internal/platform` |
  | `internal/order` | `internal/audit`、`internal/platform` |
  | `internal/shipping` | `internal/audit`、`internal/platform` |
  | `internal/billing` | `internal/audit`、`internal/platform` |
  | `internal/dashboard` | `internal/platform` |
  | `internal/notify` | `internal/platform` |
  | `internal/auth` | `internal/user` |
  | `internal/bootstrap` | `internal/audit`、`internal/tenant`、`internal/user` |
  | `internal/httpapi` | `internal/audit`、`internal/auth`、`internal/billing`、`internal/customer`、`internal/dashboard`、`internal/inventory`、`internal/order`、`internal/platform`、`internal/product`、`internal/shipping`、`internal/user` |
  | `cmd/api` | `internal/audit`、`internal/auth`、`internal/billing`、`internal/bootstrap`、`internal/customer`、`internal/dashboard`、`internal/httpapi`、`internal/inventory`、`internal/order`、`internal/platform`、`internal/product`、`internal/shipping`、`internal/tenant`、`internal/user` |
  | `cmd/notify` | `internal/notify`、`internal/platform` |

- 業務をまたぐ処理(受注の確認で在庫を引当てるなど)は、`httpapi` または専用の業務パッケージに置く。
- 受注の確認(引当)や出荷確定(在庫の減少)のように複数のテーブルを 1 つのトランザクションで更新する操作は、その操作を持つ業務パッケージの保存先(`Store` の Postgres 実装)が `platform.DB.WithTenant` の中でまとめて行う。業務パッケージ同士は import しない。
- 新しい業務パッケージが共通で使う型(`platform.Actor`)とエラー(`platform.ErrNotFound` など)は `internal/platform` に置く。各パッケージのエラーは `fmt.Errorf("...: %w", platform.ErrXxx)` で包み、HTTP 層は `errors.Is` で判定する。
- インターフェースは境界(DB、メール、PDF、時計)だけに置く。層ごとにインターフェースを作らない。
- Web(`frontend/`)は feature ごとに分ける(`src/features/<業務>/`)。feature 同士は互いを import しない。`src/api/` は通信の共通部分だけ、`src/components/` は複数の画面で使う部品だけを置く。`src/test/` はテストの土台だけを置く。
- この決まりは `scripts/check-go-layering.sh` と `scripts/check-web-layering.sh` で検査する。`lefthook.yml` により、コミット前に自動で走る(`lefthook install` で有効になる)。CI(`.github/workflows/checks.yml`)でも同じ検査を走らせる。

## テスト・実行環境

- テストは TDD で書き、AAA パターン、モックで疎結合にする。
- 手元に Go のツールチェーンがないので、Go のテストは Docker で回す(`docker run --rm -v "$PWD":/src -w /src -v go-mod-cache:/go/pkg/mod golang:1.27-bookworm go test ./...`)。`backend/` で実行する。
- Postgres を使う統合テストは `TEST_DATABASE_DSN` を渡すと動き、渡さないときはスキップする。手順は `docs/local-development.md` にある。
- Web のテストは `frontend/` で `npm test` を実行する(Vitest)。
