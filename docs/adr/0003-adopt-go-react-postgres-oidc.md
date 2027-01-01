# ADR-0003: 構成は Go の API、React の SPA、Postgres、OIDC とする

- ステータス: 採用
- 日付: 2027-01-01
- 関連: [theme.md](../theme.md)、[api.md](../api.md)

## コンテキスト

フリーランス案件でよく見る構成に寄せて、アプリの構成を決める。
[theme.md](../theme.md) の調査では、Go 案件の多くが TypeScript のフロントエンド、AWS、Postgres を組み合わせていた。
また、このリポジトリの既存の設計(業務ごとのパッケージ、feature ごとの分割、依存の向きの検査)を踏襲したい。

## 決定

**API は Go、フロントエンドは React + TypeScript の SPA、DB は PostgreSQL、ログインは OIDC(Google)とする。アプリは `backend/` と `frontend/` に分けて置き、`examples/` の下には置かない。**

- バックエンドは業務ごとのパッケージ(`internal/tenant`、`internal/customer`、`internal/product`、`internal/inventory`、`internal/order`、`internal/shipping`、`internal/billing`、`internal/audit`、`internal/auth`、`internal/httpapi`、`internal/platform`)に分け、層(handler / service / repository)では切らない。
- フロントエンドは feature ごと(`src/features/<業務>/`)に分け、feature 同士は互いを import しない。
- インターフェースは境界(DB、メール、PDF、時計)だけに置く。
- 依存の向きは検査のスクリプトで確かめる。

## 結果

- 業務パッケージ同士は互いを呼ばず、組み合わせは `httpapi` が行う。業務をまたぐ処理(受注の確認で在庫を引当てるなど)は、`httpapi` または専用の業務パッケージに置く。
- 排他制御とトランザクションは Postgres の機能で行う([ADR-0002](0002-guard-stock-with-transactions-and-row-locks.md))。
- テナントの境界はアプリケーション層で守る([ADR-0001](0001-multi-tenant-with-tenant-id-column.md))。
- 監視とインフラの構成は既存の `observability-security-stack` の構成(ECS Fargate、RDS、OpenTelemetry、OIDC の ALB)を流用し、この ADR では決めない。
