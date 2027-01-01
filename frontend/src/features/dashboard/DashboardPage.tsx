import { ROLE_LABELS, type Me } from '../../api/client';

interface DashboardPageProps {
  me: Me;
}

// 段階 0 のダッシュボード。集計は段階 2 で追加するので、ここでは置き場所だけを示す。
export function DashboardPage({ me }: DashboardPageProps) {
  const displayName = me.display_name || me.email;
  return (
    <section aria-labelledby="dashboard-heading">
      <h2 id="dashboard-heading" tabIndex={-1}>
        ダッシュボード
      </h2>
      <p className="lead">
        ようこそ、{displayName} さん（{ROLE_LABELS[me.role]}）
      </p>
      <div className="summary-cards" aria-label="集計の予定">
        <article className="summary-card">
          <h3>本日の出荷</h3>
          <p className="summary-placeholder">段階 2 で追加予定</p>
        </article>
        <article className="summary-card">
          <h3>未引当の受注</h3>
          <p className="summary-placeholder">段階 2 で追加予定</p>
        </article>
        <article className="summary-card">
          <h3>与信超過の取引先</h3>
          <p className="summary-placeholder">段階 2 で追加予定</p>
        </article>
        <article className="summary-card">
          <h3>在庫不足の商品</h3>
          <p className="summary-placeholder">段階 2 で追加予定</p>
        </article>
      </div>
      <p className="hint">
        集計は段階 2 で追加します。取引先・商品・在庫・受注・出荷の画面は段階 1 で追加します。
      </p>
    </section>
  );
}
