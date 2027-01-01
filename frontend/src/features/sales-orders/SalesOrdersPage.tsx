import { useEffect, useId, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { toErrorState, type ErrorState, type Me } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import { formatYen } from '../../lib/format';
import {
  listCustomerOptions,
  listSalesOrders,
  type CustomerOption,
  type SalesOrderSummary,
} from './api';
import {
  ORDER_STATUS_LABELS,
  ORDER_STATUS_OPTIONS,
  SALES_ORDER_FIELD_LABELS,
} from './labels';

// 受注一覧。絞り込みの条件は URL のクエリに持たせ、再読み込みや共有でも同じ表示にする。
export function SalesOrdersPage({ me }: { me: Me }) {
  if (me.role !== 'admin' && me.role !== 'sales') {
    return (
      <section>
        <h2 tabIndex={-1}>受注一覧</h2>
        <p role="alert" className="error">
          このページを表示する権限がありません
        </p>
      </section>
    );
  }
  return <SalesOrderList />;
}

function SalesOrderList() {
  const [searchParams, setSearchParams] = useSearchParams();
  const status = searchParams.get('status') ?? '';
  const customerId = searchParams.get('customer_id') ?? '';
  const orderedFrom = searchParams.get('ordered_on_from') ?? '';
  const orderedTo = searchParams.get('ordered_on_to') ?? '';

  const [customers, setCustomers] = useState<CustomerOption[]>([]);
  const [orders, setOrders] = useState<SalesOrderSummary[] | null>(null);
  const [nextCursor, setNextCursor] = useState<string | null>(null);
  const [listError, setListError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [loadingMore, setLoadingMore] = useState(false);
  const baseId = useId();

  // 取引先の選択肢。失敗しても一覧の表示は続ける。
  useEffect(() => {
    let cancelled = false;
    listCustomerOptions()
      .then((list) => {
        if (!cancelled) setCustomers(list.items);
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
    setOrders(null);
    setListError(null);
    listSalesOrders({
      status: status || undefined,
      customer_id: customerId || undefined,
      ordered_on_from: orderedFrom || undefined,
      ordered_on_to: orderedTo || undefined,
      limit: 20,
    })
      .then((list) => {
        if (cancelled) return;
        setOrders(list.items);
        setNextCursor(list.next_cursor);
      })
      .catch((e: unknown) => {
        if (cancelled) return;
        setListError(toErrorState(e));
      });
    return () => {
      cancelled = true;
    };
  }, [status, customerId, orderedFrom, orderedTo, reloadKey]);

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
      const list = await listSalesOrders({
        status: status || undefined,
        customer_id: customerId || undefined,
        ordered_on_from: orderedFrom || undefined,
        ordered_on_to: orderedTo || undefined,
        limit: 20,
        cursor: nextCursor,
      });
      setOrders((prev) => [...(prev ?? []), ...list.items]);
      setNextCursor(list.next_cursor);
    } catch (e: unknown) {
      setListError(toErrorState(e));
    } finally {
      setLoadingMore(false);
    }
  }

  const hasFilter = Boolean(status || customerId || orderedFrom || orderedTo);

  return (
    <section aria-busy={orders === null && !listError}>
      <div className="section-heading">
        <h2 tabIndex={-1}>受注一覧</h2>
        {orders !== null && <span className="list-count">{orders.length} 件</span>}
      </div>
      <p className="lead">
        <Link to="/sales-orders/new">受注を新規作成</Link>
        {' / '}
        <Link to="/sales-orders/import">CSV 取り込み</Link>
      </p>

      <div className="filter-panel invite-section">
        <div className="filter-row">
          <div className="form-field">
            <label htmlFor={`${baseId}-status`}>状態</label>
            <select
              id={`${baseId}-status`}
              value={status}
              onChange={(e) => updateFilter('status', e.target.value)}
            >
              <option value="">すべて</option>
              {ORDER_STATUS_OPTIONS.map((s) => (
                <option key={s} value={s}>
                  {ORDER_STATUS_LABELS[s]}
                </option>
              ))}
            </select>
          </div>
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
            <label htmlFor={`${baseId}-from`}>受注日(開始)</label>
            <input
              id={`${baseId}-from`}
              type="date"
              value={orderedFrom}
              onChange={(e) => updateFilter('ordered_on_from', e.target.value)}
            />
          </div>
          <div className="form-field">
            <label htmlFor={`${baseId}-to`}>受注日(終了)</label>
            <input
              id={`${baseId}-to`}
              type="date"
              value={orderedTo}
              onChange={(e) => updateFilter('ordered_on_to', e.target.value)}
            />
          </div>
        </div>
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

      {listError && (
        <div className="error-block">
          <ErrorNotice error={listError} fieldLabels={SALES_ORDER_FIELD_LABELS} />
          <button type="button" className="secondary" onClick={() => setReloadKey((k) => k + 1)}>
            再試行
          </button>
        </div>
      )}
      {orders === null ? (
        !listError && <p role="status">読み込み中…</p>
      ) : orders.length === 0 ? (
        <div className="empty-state">
          <p>{hasFilter ? '条件に合う受注がありません' : '受注がまだありません'}</p>
          <p className="empty-hint">
            {hasFilter ? (
              <button
                type="button"
                className="secondary"
                onClick={() => setSearchParams(new URLSearchParams(), { replace: true })}
              >
                絞り込みを解除する
              </button>
            ) : (
              <>
                <Link to="/sales-orders/new">受注を新規作成</Link> から作成できます
              </>
            )}
          </p>
        </div>
      ) : (
        <>
          <div className="table-wrapper">
            <table>
              <caption className="visually-hidden">受注一覧</caption>
              <thead>
                <tr>
                  <th scope="col">受注番号</th>
                  <th scope="col">取引先</th>
                  <th scope="col">受注日</th>
                  <th scope="col">出荷希望日</th>
                  <th scope="col">状態</th>
                  <th scope="col">合計</th>
                </tr>
              </thead>
              <tbody>
                {orders.map((order) => (
                  <tr key={order.id}>
                    <td data-label="受注番号" className="mono">
                      <Link to={`/sales-orders/${order.id}`}>{order.order_no}</Link>
                    </td>
                    <td data-label="取引先">{order.customer_name}</td>
                    <td data-label="受注日">{order.ordered_on}</td>
                    <td data-label="出荷希望日">{order.requested_ship_on ?? '—'}</td>
                    <td data-label="状態">
                      <span className={`status-badge order-status-${order.status}`}>
                        {ORDER_STATUS_LABELS[order.status]}
                      </span>
                    </td>
                    <td data-label="合計">{formatYen(order.total)}</td>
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
