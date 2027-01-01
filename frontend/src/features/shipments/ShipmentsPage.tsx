import { useEffect, useId, useState, type FormEvent } from 'react';
import { Link, useNavigate, useSearchParams } from 'react-router';
import {
  ApiError,
  errorMessage,
  toErrorState,
  type ErrorState,
  type Me,
} from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import { formatQuantity, todayIso } from '../../lib/format';
import {
  createShipment,
  getSalesOrderForShipment,
  listShipments,
  type SalesOrderForShipment,
  type ShipmentLineInput,
  type ShipmentSummary,
} from './api';
import {
  ORDER_STATUS_LABELS,
  SHIPMENT_FIELD_LABELS,
  SHIPMENT_STATUS_LABELS,
  SHIPMENT_STATUS_OPTIONS,
} from './labels';

// 出荷一覧。状態の絞り込みは URL のクエリに持たせる。
export function ShipmentsPage({ me }: { me: Me }) {
  if (me.role !== 'admin' && me.role !== 'warehouse') {
    return (
      <section>
        <h2 tabIndex={-1}>出荷一覧</h2>
        <p role="alert" className="error">
          このページを表示する権限がありません
        </p>
      </section>
    );
  }
  return <ShipmentList />;
}

function ShipmentList() {
  const [searchParams, setSearchParams] = useSearchParams();
  const status = searchParams.get('status') ?? '';

  const [shipments, setShipments] = useState<ShipmentSummary[] | null>(null);
  const [nextCursor, setNextCursor] = useState<string | null>(null);
  const [listError, setListError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [loadingMore, setLoadingMore] = useState(false);
  const baseId = useId();

  useEffect(() => {
    let cancelled = false;
    setShipments(null);
    setListError(null);
    listShipments({ status: status || undefined, limit: 20 })
      .then((list) => {
        if (cancelled) return;
        setShipments(list.items);
        setNextCursor(list.next_cursor);
      })
      .catch((e: unknown) => {
        if (cancelled) return;
        setListError(toErrorState(e));
      });
    return () => {
      cancelled = true;
    };
  }, [status, reloadKey]);

  function updateStatus(value: string) {
    const next = new URLSearchParams(searchParams);
    if (value) {
      next.set('status', value);
    } else {
      next.delete('status');
    }
    setSearchParams(next, { replace: true });
  }

  async function loadMore() {
    if (!nextCursor || loadingMore) return;
    setLoadingMore(true);
    try {
      const list = await listShipments({
        status: status || undefined,
        limit: 20,
        cursor: nextCursor,
      });
      setShipments((prev) => [...(prev ?? []), ...list.items]);
      setNextCursor(list.next_cursor);
    } catch (e: unknown) {
      setListError(toErrorState(e));
    } finally {
      setLoadingMore(false);
    }
  }

  return (
    <section aria-busy={shipments === null && !listError}>
      <div className="section-heading">
        <h2 tabIndex={-1}>出荷一覧</h2>
        {shipments !== null && <span className="list-count">{shipments.length} 件</span>}
      </div>

      <div className="filter-panel invite-section">
        <div className="form-field">
          <label htmlFor={`${baseId}-status`}>状態</label>
          <select
            id={`${baseId}-status`}
            value={status}
            onChange={(e) => updateStatus(e.target.value)}
          >
            <option value="">すべて</option>
            {SHIPMENT_STATUS_OPTIONS.map((s) => (
              <option key={s} value={s}>
                {SHIPMENT_STATUS_LABELS[s]}
              </option>
            ))}
          </select>
        </div>
      </div>

      <CreateShipmentPanel />

      {listError && (
        <div className="error-block">
          <ErrorNotice error={listError} fieldLabels={SHIPMENT_FIELD_LABELS} />
          <button type="button" className="secondary" onClick={() => setReloadKey((k) => k + 1)}>
            再試行
          </button>
        </div>
      )}
      {shipments === null ? (
        !listError && <p role="status">読み込み中…</p>
      ) : shipments.length === 0 ? (
        <div className="empty-state">
          <p>{status ? '条件に合う出荷がありません' : '出荷がまだありません'}</p>
          <p className="empty-hint">
            {status
              ? '状態の絞り込みを「すべて」にすると、ほかの出荷を確認できます'
              : '上の「受注から出荷を作る」から、確認済みの受注をもとに出荷を作成できます'}
          </p>
        </div>
      ) : (
        <>
          <div className="table-wrapper">
            <table>
              <caption className="visually-hidden">出荷一覧</caption>
              <thead>
                <tr>
                  <th scope="col">出荷番号</th>
                  <th scope="col">受注番号</th>
                  <th scope="col">取引先</th>
                  <th scope="col">出荷日</th>
                  <th scope="col">状態</th>
                </tr>
              </thead>
              <tbody>
                {shipments.map((shipment) => (
                  <tr key={shipment.id}>
                    <td data-label="出荷番号" className="mono">
                      <Link to={`/shipments/${shipment.id}`}>{shipment.shipment_no}</Link>
                    </td>
                    <td data-label="受注番号" className="mono">
                      {shipment.order_no}
                    </td>
                    <td data-label="取引先">{shipment.customer_name}</td>
                    <td data-label="出荷日">{shipment.shipped_on}</td>
                    <td data-label="状態">
                      <span className={`status-badge shipment-status-${shipment.status}`}>
                        {SHIPMENT_STATUS_LABELS[shipment.status]}
                      </span>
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

// 受注 ID から受注を引き、有効な引当をもとに下書きの出荷を作る簡易フォーム。
function CreateShipmentPanel() {
  const navigate = useNavigate();
  const baseId = useId();
  const [orderKey, setOrderKey] = useState('');
  const [loadingOrder, setLoadingOrder] = useState(false);
  const [lookupMessage, setLookupMessage] = useState('');
  const [order, setOrder] = useState<SalesOrderForShipment | null>(null);
  const [quantities, setQuantities] = useState<Record<string, string>>({});
  const [shippedOn, setShippedOn] = useState(todayIso());
  const [submitError, setSubmitError] = useState<ErrorState | null>(null);
  const [quantityError, setQuantityError] = useState('');
  const [submitting, setSubmitting] = useState(false);

  async function handleLookup(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setLookupMessage('');
    setSubmitError(null);
    setQuantityError('');
    setOrder(null);
    const key = orderKey.trim();
    if (!key) {
      setLookupMessage('受注 ID を入力してください');
      return;
    }
    setLoadingOrder(true);
    try {
      const found = await getSalesOrderForShipment(key);
      setOrder(found);
      const initial: Record<string, string> = {};
      for (const allocation of found.allocations) {
        if (allocation.status === 'active') {
          initial[allocation.id] = String(allocation.quantity);
        }
      }
      setQuantities(initial);
    } catch (e: unknown) {
      if (e instanceof ApiError && e.status === 404) {
        setLookupMessage('受注が見つかりません。受注 ID を確認してください');
      } else if (e instanceof ApiError && e.status === 403) {
        setLookupMessage('この受注を参照する権限がありません');
      } else {
        setLookupMessage(errorMessage(e));
      }
    } finally {
      setLoadingOrder(false);
    }
  }

  const activeAllocations = order
    ? order.allocations.filter((allocation) => allocation.status === 'active')
    : [];
  const lineById = new Map((order?.lines ?? []).map((line) => [line.id, line]));
  const canCreate =
    order !== null &&
    (order.status === 'confirmed' || order.status === 'partially_shipped') &&
    activeAllocations.length > 0;

  async function handleCreate() {
    if (!order || !canCreate) return;
    setSubmitError(null);
    setQuantityError('');
    const lines: ShipmentLineInput[] = [];
    for (const allocation of activeAllocations) {
      const raw = quantities[allocation.id] ?? '';
      const quantity = Number(raw);
      if (!raw || !Number.isInteger(quantity) || quantity < 1) {
        setQuantityError('出荷数量は 1 以上の整数で入力してください');
        return;
      }
      if (quantity > allocation.quantity) {
        setQuantityError(
          `出荷数量は引当数量(${formatQuantity(allocation.quantity)})以下にしてください`,
        );
        return;
      }
      lines.push({
        sales_order_line_id: allocation.sales_order_line_id,
        warehouse_id: allocation.warehouse_id,
        quantity,
      });
    }
    setSubmitting(true);
    try {
      const created = await createShipment({
        sales_order_id: order.id,
        shipped_on: shippedOn || undefined,
        lines,
      });
      navigate(`/shipments/${created.id}`);
    } catch (e: unknown) {
      setSubmitError(toErrorState(e));
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <section aria-labelledby={`${baseId}-heading`} className="panel invite-section">
      <h3 id={`${baseId}-heading`}>受注から出荷を作る</h3>
      <p className="hint">
        確認済みの受注の ID を入れると、有効な引当から出荷の下書きを作れます。
      </p>
      <form className="invite-form" onSubmit={handleLookup} noValidate>
        <div className="form-field">
          <label htmlFor={`${baseId}-order`}>受注 ID</label>
          <input
            id={`${baseId}-order`}
            type="text"
            value={orderKey}
            onChange={(e) => setOrderKey(e.target.value)}
            autoComplete="off"
            spellCheck={false}
            placeholder="SO-202701-0001"
          />
        </div>
        <button
          type="submit"
          className="secondary"
          disabled={loadingOrder}
          aria-busy={loadingOrder || undefined}
        >
          {loadingOrder ? '読み込み中…' : '受注を読み込む'}
        </button>
      </form>
      {lookupMessage && (
        <p role="alert" className="error field-error">
          {lookupMessage}
        </p>
      )}

      {order && (
        <div className="shipment-create-detail">
          <p>
            受注 <span className="mono">{order.order_no}</span>({order.customer_code}{' '}
            {order.customer_name}) / 状態: {ORDER_STATUS_LABELS[order.status] ?? order.status}
          </p>
          {order.status !== 'confirmed' && order.status !== 'partially_shipped' ? (
            <p className="reason">確認済みの受注だけから出荷を作れます</p>
          ) : activeAllocations.length === 0 ? (
            <p className="reason">出荷できる有効な引当がありません</p>
          ) : (
            <>
              <div className="table-wrapper">
                <table>
                  <caption className="visually-hidden">出荷する引当</caption>
                  <thead>
                    <tr>
                      <th scope="col">商品</th>
                      <th scope="col">倉庫</th>
                      <th scope="col">引当数量</th>
                      <th scope="col">出荷数量</th>
                    </tr>
                  </thead>
                  <tbody>
                    {activeAllocations.map((allocation) => {
                      const line = lineById.get(allocation.sales_order_line_id);
                      return (
                        <tr key={allocation.id}>
                          <td data-label="商品">
                            {line ? `${line.product_code} ${line.product_name}` : allocation.product_id}
                          </td>
                          <td data-label="倉庫">
                            {allocation.warehouse_code} {allocation.warehouse_name}
                          </td>
                          <td data-label="引当数量">
                            {formatQuantity(allocation.quantity, line?.unit)}
                          </td>
                          <td data-label="出荷数量">
                            <input
                              type="number"
                              min={1}
                              max={allocation.quantity}
                              step={1}
                              inputMode="numeric"
                              aria-label={`${line?.product_name ?? '商品'}(${allocation.warehouse_name}) の出荷数量`}
                              value={quantities[allocation.id] ?? ''}
                              onChange={(e) =>
                                setQuantities((prev) => ({
                                  ...prev,
                                  [allocation.id]: e.target.value,
                                }))
                              }
                              aria-invalid={quantityError ? true : undefined}
                            />
                          </td>
                        </tr>
                      );
                    })}
                  </tbody>
                </table>
              </div>
              <div className="form-field">
                <label htmlFor={`${baseId}-shipped-on`}>出荷日</label>
                <input
                  id={`${baseId}-shipped-on`}
                  type="date"
                  value={shippedOn}
                  onChange={(e) => setShippedOn(e.target.value)}
                />
              </div>
              {quantityError && (
                <p role="alert" className="error field-error">
                  {quantityError}
                </p>
              )}
              {submitError && (
                <ErrorNotice error={submitError} fieldLabels={SHIPMENT_FIELD_LABELS} />
              )}
              <div className="form-actions">
                <button
                  type="button"
                  className="primary"
                  onClick={() => {
                    void handleCreate();
                  }}
                  disabled={submitting}
                  aria-busy={submitting || undefined}
                >
                  {submitting ? '作成中…' : '出荷を作成する'}
                </button>
              </div>
            </>
          )}
        </div>
      )}
    </section>
  );
}
