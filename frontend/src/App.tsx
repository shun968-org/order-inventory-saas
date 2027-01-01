import type { ReactNode } from 'react';
import { BrowserRouter, Link, Route, Routes } from 'react-router';
import { ErrorNotice } from './components/ErrorNotice';
import { Header } from './components/Header';
import { RequireRoles } from './components/RequireRoles';
import { AuditLogsPage } from './features/audit-logs/AuditLogsPage';
import { useMe } from './features/auth/useMe';
import { ClosingsPage } from './features/billing/ClosingsPage';
import { InvoiceDetailPage } from './features/billing/InvoiceDetailPage';
import { InvoicesPage } from './features/billing/InvoicesPage';
import { CustomerDetailPage } from './features/customers/CustomerDetailPage';
import { CustomersPage } from './features/customers/CustomersPage';
import { DashboardPage } from './features/dashboard/DashboardPage';
import { GoodsReceiptsPage } from './features/inventory/GoodsReceiptsPage';
import { StockAdjustmentsPage } from './features/inventory/StockAdjustmentsPage';
import { StockDetailPage } from './features/inventory/StockDetailPage';
import { StocksPage } from './features/inventory/StocksPage';
import { ProductsPage } from './features/products/ProductsPage';
import { SalesOrderDetailPage } from './features/sales-orders/SalesOrderDetailPage';
import { SalesOrderImportPage } from './features/sales-orders/SalesOrderImportPage';
import { SalesOrderNewPage } from './features/sales-orders/SalesOrderNewPage';
import { SalesOrdersPage } from './features/sales-orders/SalesOrdersPage';
import { ShipmentDetailPage } from './features/shipments/ShipmentDetailPage';
import { ShipmentsPage } from './features/shipments/ShipmentsPage';
import { UsersPage } from './features/users/UsersPage';
import { WarehousesPage } from './features/warehouses/WarehousesPage';

const APP_NAME = '受発注・在庫管理';

// 読み込み中・ログイン前・未登録のときに共通で使う枠。
function StandaloneLayout({ children }: { children: ReactNode }) {
  return (
    <>
      <a className="skip-link" href="#main">
        本文へスキップ
      </a>
      <main id="main" className="app-main">
        <h1>{APP_NAME}</h1>
        {children}
      </main>
    </>
  );
}

// 存在しないパスの表示。
function NotFoundPage() {
  return (
    <section>
      <h2 tabIndex={-1}>ページが見つかりません</h2>
      <p>URL が正しいか確認してください。</p>
      <p>
        <Link to="/">ダッシュボードへ戻る</Link>
      </p>
    </section>
  );
}

// アプリ全体。/api/v1/me でログイン中のユーザーを取得し、結果に応じて画面を出し分ける。
export function App() {
  const { me, error, reload } = useMe();

  if (error) {
    if (error.status === 401) {
      return (
        <StandaloneLayout>
          <h2 tabIndex={-1}>ログインが必要です</h2>
          <p>ログインしてから、もう一度お試しください。</p>
          <div className="error-actions">
            <button type="button" className="secondary" onClick={() => window.location.reload()}>
              再読み込み
            </button>
          </div>
        </StandaloneLayout>
      );
    }
    if (error.status === 403) {
      return (
        <StandaloneLayout>
          <h2 tabIndex={-1}>アカウントが未登録です</h2>
          <p role="alert" className="error">
            このアカウントはまだ登録されていません。管理者に登録を依頼してください
          </p>
        </StandaloneLayout>
      );
    }
    return (
      <StandaloneLayout>
        <h2 tabIndex={-1}>読み込みに失敗しました</h2>
        <ErrorNotice error={error} />
        <div className="error-actions">
          <button type="button" className="secondary" onClick={reload}>
            再試行
          </button>
          <a href="/logout">ログアウト</a>
        </div>
      </StandaloneLayout>
    );
  }

  if (me === null) {
    return (
      <>
        <a className="skip-link" href="#main">
          本文へスキップ
        </a>
        <main id="main" className="app-main" aria-busy="true">
          <p role="status">読み込み中…</p>
        </main>
      </>
    );
  }

  const ALL = ['admin', 'sales', 'warehouse'] as const;
  const SALES = ['admin', 'sales'] as const;
  const WAREHOUSE = ['admin', 'warehouse'] as const;

  return (
    <BrowserRouter>
      <a className="skip-link" href="#main">
        本文へスキップ
      </a>
      <Header me={me} />
      <main id="main" className="app-content">
        <Routes>
          <Route path="/" element={<DashboardPage me={me} />} />
          <Route
            path="/customers"
            element={
              <RequireRoles role={me.role} allow={[...ALL]}>
                <CustomersPage me={me} />
              </RequireRoles>
            }
          />
          <Route
            path="/customers/:id"
            element={
              <RequireRoles role={me.role} allow={[...ALL]}>
                <CustomerDetailPage me={me} />
              </RequireRoles>
            }
          />
          <Route
            path="/products"
            element={
              <RequireRoles role={me.role} allow={[...ALL]}>
                <ProductsPage me={me} />
              </RequireRoles>
            }
          />
          <Route
            path="/warehouses"
            element={
              <RequireRoles role={me.role} allow={[...ALL]}>
                <WarehousesPage me={me} />
              </RequireRoles>
            }
          />
          <Route
            path="/stocks"
            element={
              <RequireRoles role={me.role} allow={[...ALL]}>
                <StocksPage me={me} />
              </RequireRoles>
            }
          />
          <Route
            path="/stocks/:warehouseId/:productId"
            element={
              <RequireRoles role={me.role} allow={[...ALL]}>
                <StockDetailPage me={me} />
              </RequireRoles>
            }
          />
          <Route
            path="/goods-receipts"
            element={
              <RequireRoles role={me.role} allow={[...ALL]}>
                <GoodsReceiptsPage me={me} />
              </RequireRoles>
            }
          />
          <Route
            path="/stock-adjustments"
            element={
              <RequireRoles role={me.role} allow={[...ALL]}>
                <StockAdjustmentsPage me={me} />
              </RequireRoles>
            }
          />
          <Route
            path="/sales-orders"
            element={
              <RequireRoles role={me.role} allow={[...SALES]}>
                <SalesOrdersPage me={me} />
              </RequireRoles>
            }
          />
          <Route
            path="/sales-orders/new"
            element={
              <RequireRoles role={me.role} allow={[...SALES]}>
                <SalesOrderNewPage me={me} />
              </RequireRoles>
            }
          />
          <Route
            path="/sales-orders/import"
            element={
              <RequireRoles role={me.role} allow={[...SALES]}>
                <SalesOrderImportPage me={me} />
              </RequireRoles>
            }
          />
          <Route
            path="/sales-orders/:id"
            element={
              <RequireRoles role={me.role} allow={[...SALES]}>
                <SalesOrderDetailPage me={me} />
              </RequireRoles>
            }
          />
          <Route
            path="/shipments"
            element={
              <RequireRoles role={me.role} allow={[...WAREHOUSE]}>
                <ShipmentsPage me={me} />
              </RequireRoles>
            }
          />
          <Route
            path="/shipments/:id"
            element={
              <RequireRoles role={me.role} allow={[...WAREHOUSE]}>
                <ShipmentDetailPage me={me} />
              </RequireRoles>
            }
          />
          <Route
            path="/invoices"
            element={
              <RequireRoles role={me.role} allow={[...SALES]}>
                <InvoicesPage me={me} />
              </RequireRoles>
            }
          />
          <Route
            path="/invoices/:id"
            element={
              <RequireRoles role={me.role} allow={[...SALES]}>
                <InvoiceDetailPage me={me} />
              </RequireRoles>
            }
          />
          <Route
            path="/closings"
            element={
              <RequireRoles role={me.role} allow={['admin']}>
                <ClosingsPage me={me} />
              </RequireRoles>
            }
          />
          <Route
            path="/audit-logs"
            element={
              <RequireRoles role={me.role} allow={['admin']}>
                <AuditLogsPage me={me} />
              </RequireRoles>
            }
          />
          <Route
            path="/users"
            element={
              <RequireRoles role={me.role} allow={['admin']}>
                <UsersPage me={me} />
              </RequireRoles>
            }
          />
          <Route path="*" element={<NotFoundPage />} />
        </Routes>
      </main>
    </BrowserRouter>
  );
}
