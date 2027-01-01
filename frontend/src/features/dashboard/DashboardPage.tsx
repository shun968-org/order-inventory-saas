import { useEffect, useState } from 'react';
import { Link } from 'react-router';
import { ROLE_LABELS, toErrorState, type ErrorState, type Me } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import { getDashboardSummary, type DashboardSummary } from './api';

interface DashboardPageProps {
  me: Me;
}

// 集計カード 1 枚分。件数と、権限のある画面へのリンクを添える。
function SummaryCard({
  title,
  value,
  unit,
  link,
}: {
  title: string;
  value: number | undefined;
  unit: string;
  link?: { to: string; label: string };
}) {
  return (
    <article className="summary-card">
      <h3>{title}</h3>
      <p className="summary-value">
        {value === undefined ? '—' : `${value.toLocaleString('ja-JP')} ${unit}`}
      </p>
      {link && (
        <p className="summary-link">
          <Link to={link.to}>{link.label}</Link>
        </p>
      )}
    </article>
  );
}

// ダッシュボード。全ロールが見るので、ロールに応じてリンク先を出し分ける。
export function DashboardPage({ me }: DashboardPageProps) {
  const displayName = me.display_name || me.email;
  const [summary, setSummary] = useState<DashboardSummary | null>(null);
  const [error, setError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);

  useEffect(() => {
    let cancelled = false;
    setSummary(null);
    setError(null);
    getDashboardSummary()
      .then((data) => {
        if (cancelled) return;
        setSummary(data);
      })
      .catch((e: unknown) => {
        if (cancelled) return;
        setError(toErrorState(e));
      });
    return () => {
      cancelled = true;
    };
  }, [reloadKey]);

  // 権限のない画面へのリンクは出さない。
  const canSeeSalesOrders = me.role === 'admin' || me.role === 'sales';
  const canSeeShipments = me.role === 'admin' || me.role === 'warehouse';
  const canSeeCustomers = me.role === 'admin' || me.role === 'sales';
  const canSeeStocks = true;

  return (
    <section aria-labelledby="dashboard-heading">
      <h2 id="dashboard-heading" tabIndex={-1}>
        ダッシュボード
      </h2>
      <p className="lead">
        ようこそ、{displayName} さん（{ROLE_LABELS[me.role]}）
      </p>
      {error && (
        <div className="error-block">
          <ErrorNotice error={error} />
          <button type="button" className="secondary" onClick={() => setReloadKey((k) => k + 1)}>
            再試行
          </button>
        </div>
      )}
      {summary === null && !error && <p role="status">読み込み中…</p>}
      <div className="summary-cards" aria-label="集計">
        <SummaryCard
          title="本日の出荷"
          value={summary?.today_shipments}
          unit="件"
          link={
            summary && canSeeShipments
              ? { to: '/shipments', label: '出荷一覧を見る' }
              : undefined
          }
        />
        <SummaryCard
          title="未引当の受注"
          value={summary?.unallocated_orders}
          unit="件"
          link={
            summary && canSeeSalesOrders
              ? { to: '/sales-orders?status=confirmed', label: '受注一覧を見る' }
              : undefined
          }
        />
        <SummaryCard
          title="与信超過の取引先"
          value={summary?.credit_exceeded_customers}
          unit="社"
          link={
            summary && canSeeCustomers
              ? { to: '/customers', label: '取引先一覧を見る' }
              : undefined
          }
        />
        <SummaryCard
          title="在庫不足の商品"
          value={summary?.low_stock_products}
          unit="件"
          link={
            summary && canSeeStocks ? { to: '/stocks', label: '在庫一覧を見る' } : undefined
          }
        />
      </div>
    </section>
  );
}
