import { useEffect, useState } from 'react';
import { Link, useParams } from 'react-router';
import { toErrorState, type ErrorState, type Me } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import { formatDateTime, formatQuantity, formatYen } from '../../lib/format';
import { getInvoice, type Invoice, type InvoiceLine } from './api';
import { INVOICE_FIELD_LABELS, INVOICE_STATUS_LABELS } from './labels';

// 税率ごとの小計と消費税。消費税は税率ごとに合計してから計算し、1 円未満は切り捨てる。
interface TaxGroup {
  taxRate: number;
  taxable: number;
  tax: number;
  total: number;
}

function taxGroups(lines: InvoiceLine[]): TaxGroup[] {
  const byRate = new Map<number, number>();
  for (const line of lines) {
    byRate.set(line.tax_rate, (byRate.get(line.tax_rate) ?? 0) + line.amount);
  }
  return [...byRate.entries()]
    .sort((a, b) => b[0] - a[0])
    .map(([taxRate, taxable]) => {
      const tax = Math.floor((taxable * taxRate) / 100);
      return { taxRate, taxable, tax, total: taxable + tax };
    });
}

// 請求詳細。明細と税率ごとの税の内訳を出す。
export function InvoiceDetailPage({ me }: { me: Me }) {
  if (me.role !== 'admin' && me.role !== 'sales') {
    return (
      <section>
        <h2 tabIndex={-1}>請求詳細</h2>
        <p role="alert" className="error">
          このページを表示する権限がありません
        </p>
      </section>
    );
  }
  return <InvoiceDetail />;
}

function InvoiceDetail() {
  const { id } = useParams<{ id: string }>();
  const [invoice, setInvoice] = useState<Invoice | null>(null);
  const [error, setError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);

  useEffect(() => {
    if (!id) return;
    let cancelled = false;
    setInvoice(null);
    setError(null);
    getInvoice(id)
      .then((data) => {
        if (!cancelled) setInvoice(data);
      })
      .catch((e: unknown) => {
        if (!cancelled) setError(toErrorState(e));
      });
    return () => {
      cancelled = true;
    };
  }, [id, reloadKey]);

  if (error) {
    return (
      <section>
        <div className="section-heading">
          <h2 tabIndex={-1}>請求詳細</h2>
        </div>
        <div className="error-block">
          <ErrorNotice error={error} fieldLabels={INVOICE_FIELD_LABELS} />
          <button type="button" className="secondary" onClick={() => setReloadKey((k) => k + 1)}>
            再試行
          </button>
        </div>
        <p>
          <Link to="/invoices">請求一覧へ戻る</Link>
        </p>
      </section>
    );
  }

  if (invoice === null) {
    return (
      <section aria-busy="true">
        <div className="section-heading">
          <h2 tabIndex={-1}>請求詳細</h2>
        </div>
        <p role="status">読み込み中…</p>
      </section>
    );
  }

  const lines = invoice.lines ?? [];
  const groups = taxGroups(lines);
  const pdfHref = `/api/v1/invoices/${encodeURIComponent(invoice.id)}/pdf`;

  return (
    <section>
      <div className="section-heading">
        <h2 tabIndex={-1}>請求詳細</h2>
        <span className="list-count">{invoice.invoice_no}</span>
      </div>
      <p className="lead">
        <Link to="/invoices">請求一覧へ戻る</Link>
      </p>

      <div className="panel">
        <dl className="detail-list">
          <dt>請求番号</dt>
          <dd className="mono">{invoice.invoice_no}</dd>
          <dt>取引先</dt>
          <dd>
            {invoice.customer_code} {invoice.customer_name}
          </dd>
          <dt>期間</dt>
          <dd>
            {invoice.period_start} 〜 {invoice.period_end}
          </dd>
          <dt>状態</dt>
          <dd>
            <span className={`status-badge invoice-status-${invoice.status}`}>
              {INVOICE_STATUS_LABELS[invoice.status]}
            </span>
          </dd>
          <dt>税抜合計</dt>
          <dd>{formatYen(invoice.subtotal)}</dd>
          <dt>消費税</dt>
          <dd>{formatYen(invoice.tax)}</dd>
          <dt>税込合計</dt>
          <dd>{formatYen(invoice.total)}</dd>
          <dt>PDF 生成日時</dt>
          <dd>{formatDateTime(invoice.pdf_generated_at)}</dd>
        </dl>
        <p>
          <a href={pdfHref} download>
            PDF ダウンロード
          </a>
        </p>
      </div>

      <section aria-labelledby="invoice-lines-heading">
        <h3 id="invoice-lines-heading">明細</h3>
        {lines.length === 0 ? (
          <div className="empty-state">
            <p>明細がありません</p>
          </div>
        ) : (
          <div className="table-wrapper">
            <table>
              <caption className="visually-hidden">請求明細</caption>
              <thead>
                <tr>
                  <th scope="col">受注番号</th>
                  <th scope="col">商品コード</th>
                  <th scope="col">商品名</th>
                  <th scope="col">数量</th>
                  <th scope="col">単価</th>
                  <th scope="col">税率</th>
                  <th scope="col">金額</th>
                </tr>
              </thead>
              <tbody>
                {lines.map((line) => (
                  <tr key={line.id}>
                    <td data-label="受注番号" className="mono">
                      {line.order_no}
                    </td>
                    <td data-label="商品コード" className="mono">
                      {line.product_code}
                    </td>
                    <td data-label="商品名">{line.product_name}</td>
                    <td data-label="数量">{formatQuantity(line.quantity)}</td>
                    <td data-label="単価">{formatYen(line.unit_price)}</td>
                    <td data-label="税率">{line.tax_rate}%</td>
                    <td data-label="金額">{formatYen(line.amount)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <section aria-labelledby="invoice-tax-heading">
        <h3 id="invoice-tax-heading">税の内訳</h3>
        {groups.length === 0 ? (
          <div className="empty-state">
            <p>税の内訳がありません</p>
          </div>
        ) : (
          <div className="table-wrapper">
            <table>
              <caption className="visually-hidden">税率ごとの税の内訳</caption>
              <thead>
                <tr>
                  <th scope="col">税率</th>
                  <th scope="col">課税対象額</th>
                  <th scope="col">消費税</th>
                  <th scope="col">税込合計</th>
                </tr>
              </thead>
              <tbody>
                {groups.map((group) => (
                  <tr key={group.taxRate}>
                    <td data-label="税率">{group.taxRate}%</td>
                    <td data-label="課税対象額">{formatYen(group.taxable)}</td>
                    <td data-label="消費税">{formatYen(group.tax)}</td>
                    <td data-label="税込合計">{formatYen(group.total)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </section>
  );
}
