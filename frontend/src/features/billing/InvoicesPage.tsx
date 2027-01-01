import { useEffect, useId, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { toErrorState, type ErrorState, type Me } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import { formatYen } from '../../lib/format';
import {
  invoiceQueryString,
  listCustomerOptions,
  listInvoices,
  type CustomerOption,
  type Invoice,
} from './api';
import {
  INVOICE_FIELD_LABELS,
  INVOICE_STATUS_LABELS,
  INVOICE_STATUS_OPTIONS,
} from './labels';

// 請求一覧。絞り込みは URL のクエリに持たせる。
export function InvoicesPage({ me }: { me: Me }) {
  if (me.role !== 'admin' && me.role !== 'sales') {
    return (
      <section>
        <h2 tabIndex={-1}>請求一覧</h2>
        <p role="alert" className="error">
          このページを表示する権限がありません
        </p>
      </section>
    );
  }
  return <InvoiceList me={me} />;
}

function InvoiceList({ me }: { me: Me }) {
  const [searchParams, setSearchParams] = useSearchParams();
  const customerId = searchParams.get('customer_id') ?? '';
  const period = searchParams.get('period') ?? '';
  const status = searchParams.get('status') ?? '';

  const [customers, setCustomers] = useState<CustomerOption[]>([]);
  const [invoices, setInvoices] = useState<Invoice[] | null>(null);
  const [nextCursor, setNextCursor] = useState<string | null>(null);
  const [listError, setListError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [loadingMore, setLoadingMore] = useState(false);
  const baseId = useId();

  // 取引先の選択肢。失敗しても一覧の表示は続ける。
  useEffect(() => {
    let cancelled = false;
    listCustomerOptions()
      .then((items) => {
        if (!cancelled) setCustomers(items);
      })
      .catch(() => {
        // 選択肢が取れないときは取引先の絞り込みを空のままにする。
      });
    return () => {
      cancelled = true;
    };
  }, []);

  // 絞り込みが変わったら先頭ページから取得し直す。
  useEffect(() => {
    let cancelled = false;
    setInvoices(null);
    setListError(null);
    listInvoices({
      customer_id: customerId || undefined,
      period: period || undefined,
      status: status || undefined,
      limit: 20,
    })
      .then((list) => {
        if (cancelled) return;
        setInvoices(list.items);
        setNextCursor(list.next_cursor);
      })
      .catch((e: unknown) => {
        if (cancelled) return;
        setListError(toErrorState(e));
      });
    return () => {
      cancelled = true;
    };
  }, [customerId, period, status, reloadKey]);

  function updateFilter(key: string, value: string) {
    const next = new URLSearchParams(searchParams);
    if (value) {
      next.set(key, value);
    } else {
      next.delete(key);
    }
    setSearchParams(next, { replace: true });
  }

  async function loadMore() {
    if (!nextCursor || loadingMore) return;
    setLoadingMore(true);
    try {
      const list = await listInvoices({
        customer_id: customerId || undefined,
        period: period || undefined,
        status: status || undefined,
        limit: 20,
        cursor: nextCursor,
      });
      setInvoices((prev) => [...(prev ?? []), ...list.items]);
      setNextCursor(list.next_cursor);
    } catch (e: unknown) {
      setListError(toErrorState(e));
    } finally {
      setLoadingMore(false);
    }
  }

  const hasFilter = Boolean(customerId || period || status);
  const csvHref = `/api/v1/invoices/export.csv${invoiceQueryString({
    customer_id: customerId || undefined,
    period: period || undefined,
    status: status || undefined,
  })}`;

  return (
    <section aria-busy={invoices === null && !listError}>
      <div className="section-heading">
        <h2 tabIndex={-1}>請求一覧</h2>
        {invoices !== null && <span className="list-count">{invoices.length} 件</span>}
      </div>

      <div className="filter-panel invite-section">
        <div className="filter-row">
          <div className="form-field">
            <label htmlFor={`${baseId}-customer`}>取引先</label>
            <select
              id={`${baseId}-customer`}
              value={customerId}
              onChange={(e) => updateFilter('customer_id', e.target.value)}
            >
              <option value="">すべて</option>
              {customers.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.code} {c.name}
                </option>
              ))}
            </select>
          </div>
          <div className="form-field">
            <label htmlFor={`${baseId}-period`}>期間(YYYY-MM)</label>
            <input
              id={`${baseId}-period`}
              type="text"
              inputMode="numeric"
              placeholder="2027-01"
              value={period}
              onChange={(e) => updateFilter('period', e.target.value.trim())}
            />
          </div>
          <div className="form-field">
            <label htmlFor={`${baseId}-status`}>状態</label>
            <select
              id={`${baseId}-status`}
              value={status}
              onChange={(e) => updateFilter('status', e.target.value)}
            >
              <option value="">すべて</option>
              {INVOICE_STATUS_OPTIONS.map((s) => (
                <option key={s} value={s}>
                  {INVOICE_STATUS_LABELS[s]}
                </option>
              ))}
            </select>
          </div>
        </div>
        <div className="form-actions">
          <a href={csvHref} download>
            CSV 出力
          </a>
          {hasFilter && (
            <button
              type="button"
              className="secondary"
              onClick={() => setSearchParams(new URLSearchParams(), { replace: true })}
            >
              絞り込みを解除
            </button>
          )}
        </div>
      </div>

      {listError && (
        <div className="error-block">
          <ErrorNotice error={listError} fieldLabels={INVOICE_FIELD_LABELS} />
          <button type="button" className="secondary" onClick={() => setReloadKey((k) => k + 1)}>
            再試行
          </button>
        </div>
      )}
      {invoices === null ? (
        !listError && <p role="status">読み込み中…</p>
      ) : invoices.length === 0 ? (
        <div className="empty-state">
          <p>{hasFilter ? '条件に合う請求がありません' : '請求がまだありません'}</p>
          <p className="empty-hint">
            {hasFilter ? (
              <button
                type="button"
                className="secondary"
                onClick={() => setSearchParams(new URLSearchParams(), { replace: true })}
              >
                絞り込みを解除する
              </button>
            ) : me.role === 'admin' ? (
              <>
                <Link to="/closings">月次締め</Link> を実行すると請求が作成されます
              </>
            ) : (
              '管理者が月次締めを実行すると請求が作成されます'
            )}
          </p>
        </div>
      ) : (
        <>
          <div className="table-wrapper">
            <table>
              <caption className="visually-hidden">請求一覧</caption>
              <thead>
                <tr>
                  <th scope="col">請求番号</th>
                  <th scope="col">取引先</th>
                  <th scope="col">期間</th>
                  <th scope="col">税抜</th>
                  <th scope="col">税</th>
                  <th scope="col">税込</th>
                  <th scope="col">状態</th>
                  <th scope="col">詳細</th>
                </tr>
              </thead>
              <tbody>
                {invoices.map((invoice) => (
                  <tr key={invoice.id}>
                    <td data-label="請求番号" className="mono">
                      {invoice.invoice_no}
                    </td>
                    <td data-label="取引先">{invoice.customer_name}</td>
                    <td data-label="期間">
                      {invoice.period_start} 〜 {invoice.period_end}
                    </td>
                    <td data-label="税抜">{formatYen(invoice.subtotal)}</td>
                    <td data-label="税">{formatYen(invoice.tax)}</td>
                    <td data-label="税込">{formatYen(invoice.total)}</td>
                    <td data-label="状態">
                      <span className={`status-badge invoice-status-${invoice.status}`}>
                        {INVOICE_STATUS_LABELS[invoice.status]}
                      </span>
                    </td>
                    <td data-label="詳細">
                      <Link
                        to={`/invoices/${invoice.id}`}
                        aria-label={`請求 ${invoice.invoice_no} の詳細`}
                      >
                        詳細
                      </Link>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {nextCursor && (
            <div className="load-more">
              <button
                type="button"
                className="secondary"
                onClick={() => {
                  void loadMore();
                }}
                disabled={loadingMore}
                aria-busy={loadingMore || undefined}
              >
                {loadingMore ? '読み込み中…' : '続きを読み込む'}
              </button>
            </div>
          )}
        </>
      )}
    </section>
  );
}
