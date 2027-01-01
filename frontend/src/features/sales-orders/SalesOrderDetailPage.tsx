import { useEffect, useId, useState } from 'react';
import { Link, useParams } from 'react-router';
import { toErrorState, type ErrorState, type Me } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import { formatDateTime, formatQuantity, formatYen } from '../../lib/format';
import {
  cancelSalesOrder,
  confirmSalesOrder,
  getSalesOrder,
  updateSalesOrder,
  type SalesOrder,
  type SalesOrderInput,
} from './api';
import {
  ALLOCATION_STATUS_LABELS,
  ORDER_STATUS_LABELS,
  SALES_ORDER_FIELD_LABELS,
  SHIPMENT_STATUS_LABELS,
} from './labels';
import { SalesOrderForm } from './SalesOrderForm';

// 与信超過エラーの details から限度額・未回収残高・今回の金額を取り出す。
// 該当する details が無いエラーは null を返し、通常のエラー表示にする。
function findCreditLimit(
  error: ErrorState | null,
): { limit: number; current: number; requested: number } | null {
  if (!error || error.code !== 'credit_limit_exceeded') return null;
  for (const detail of error.details) {
    const { limit, current, requested } = detail;
    if (
      typeof limit === 'number' &&
      typeof current === 'number' &&
      typeof requested === 'number'
    ) {
      return { limit, current, requested };
    }
  }
  return null;
}

// 受注詳細。基本情報、明細、引当の内訳、出荷の一覧、状態に応じた操作を出す。
export function SalesOrderDetailPage({ me }: { me: Me }) {
  const { id } = useParams<{ id: string }>();
  const [order, setOrder] = useState<SalesOrder | null>(null);
  const [loadError, setLoadError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [actionError, setActionError] = useState<ErrorState | null>(null);
  const [statusMessage, setStatusMessage] = useState('');
  const [busy, setBusy] = useState<'confirm' | 'cancel' | null>(null);
  const [confirmingCancel, setConfirmingCancel] = useState(false);
  const dialogId = useId();
  const dialogTitleId = `${dialogId}-title`;

  useEffect(() => {
    if (!id) return;
    let cancelled = false;
    setOrder(null);
    setLoadError(null);
    getSalesOrder(id)
      .then((detail) => {
        if (!cancelled) setOrder(detail);
      })
      .catch((e: unknown) => {
        if (!cancelled) setLoadError(toErrorState(e));
      });
    return () => {
      cancelled = true;
    };
  }, [id, reloadKey]);

  if (loadError) {
    return (
      <section>
        <h2 tabIndex={-1}>受注詳細</h2>
        <div className="error-block">
          <ErrorNotice error={loadError} fieldLabels={SALES_ORDER_FIELD_LABELS} />
          <button type="button" className="secondary" onClick={() => setReloadKey((k) => k + 1)}>
            再試行
          </button>
        </div>
        <p>
          <Link to="/sales-orders">受注一覧へ戻る</Link>
        </p>
      </section>
    );
  }

  if (order === null) {
    return (
      <section aria-busy="true">
        <h2 tabIndex={-1}>受注詳細</h2>
        <p role="status">読み込み中…</p>
      </section>
    );
  }

  const isDraft = order.status === 'draft';
  const canConfirm = isDraft;
  const canCancel = order.status === 'draft' || order.status === 'confirmed';

  function confirmDisabledReason(): string {
    switch (order!.status) {
      case 'confirmed':
        return 'すでに確認済みです';
      case 'partially_shipped':
        return '出荷が始まっているため確認できません';
      case 'shipped':
        return '出荷済みのため確認できません';
      case 'cancelled':
        return '取り消し済みのため確認できません';
      default:
        return '';
    }
  }

  function cancelDisabledReason(): string {
    switch (order!.status) {
      case 'partially_shipped':
        return '出荷が始まっているため取り消せません';
      case 'shipped':
        return '出荷済みのため取り消せません';
      case 'cancelled':
        return '取り消し済みです';
      default:
        return '';
    }
  }

  async function handleConfirm() {
    setActionError(null);
    setStatusMessage('');
    setBusy('confirm');
    try {
      const updated = await confirmSalesOrder(order!.id);
      setOrder(updated);
      const backordered = updated.lines.reduce((sum, line) => sum + line.backordered_quantity, 0);
      if (backordered > 0) {
        setStatusMessage(
          `確認しました。${backordered.toLocaleString('ja-JP')} 個は在庫不足のため未引当です`,
        );
      } else {
        setStatusMessage('確認しました');
      }
    } catch (e: unknown) {
      setActionError(toErrorState(e));
    } finally {
      setBusy(null);
    }
  }

  async function handleCancel() {
    setActionError(null);
    setStatusMessage('');
    setBusy('cancel');
    try {
      const updated = await cancelSalesOrder(order!.id);
      setOrder(updated);
      setConfirmingCancel(false);
      setStatusMessage('受注を取り消しました');
    } catch (e: unknown) {
      setActionError(toErrorState(e));
      setConfirmingCancel(false);
    } finally {
      setBusy(null);
    }
  }

  async function handleUpdate(input: SalesOrderInput) {
    setActionError(null);
    setStatusMessage('');
    const updated = await updateSalesOrder(order!.id, input);
    setOrder(updated);
    setStatusMessage('受注を更新しました');
  }

  const productNames = new Map(order.lines.map((line) => [line.product_id, line.product_name]));
  const creditLimit = findCreditLimit(actionError);

  return (
    <section>
      <div className="section-heading">
        <h2 tabIndex={-1}>受注詳細</h2>
        <span className={`status-badge order-status-${order.status}`}>
          {ORDER_STATUS_LABELS[order.status]}
        </span>
      </div>
      <p className="lead">
        <Link to="/sales-orders">受注一覧へ戻る</Link>
      </p>

      {statusMessage && (
        <p role="status" aria-live="polite" className="status-message">
          {statusMessage}
        </p>
      )}
      {actionError && (
        <div className="error-block">
          {creditLimit ? (
            <div role="alert" className="error">
              <p className="error-message">{actionError.message}</p>
              <ul className="error-details">
                <li>与信限度額 {formatYen(creditLimit.limit)}</li>
                <li>未回収残高 {formatYen(creditLimit.current)}</li>
                <li>今回の受注 {formatYen(creditLimit.requested)}</li>
              </ul>
            </div>
          ) : (
            <ErrorNotice error={actionError} fieldLabels={SALES_ORDER_FIELD_LABELS} />
          )}
        </div>
      )}

      <div className="panel invite-section">
        <h3>基本情報</h3>
        <dl className="detail-list">
          <div>
            <dt>受注番号</dt>
            <dd className="mono">{order.order_no}</dd>
          </div>
          <div>
            <dt>取引先</dt>
            <dd>
              {order.customer_code} {order.customer_name}
            </dd>
          </div>
          <div>
            <dt>受注日</dt>
            <dd>{order.ordered_on}</dd>
          </div>
          <div>
            <dt>出荷希望日</dt>
            <dd>{order.requested_ship_on ?? '—'}</dd>
          </div>
          <div>
            <dt>状態</dt>
            <dd>{ORDER_STATUS_LABELS[order.status]}</dd>
          </div>
          <div>
            <dt>小計</dt>
            <dd>{formatYen(order.subtotal)}</dd>
          </div>
          <div>
            <dt>消費税</dt>
            <dd>{formatYen(order.tax)}</dd>
          </div>
          <div>
            <dt>合計</dt>
            <dd>{formatYen(order.total)}</dd>
          </div>
          <div>
            <dt>作成日時</dt>
            <dd>{formatDateTime(order.created_at)}</dd>
          </div>
          <div>
            <dt>更新日時</dt>
            <dd>{formatDateTime(order.updated_at)}</dd>
          </div>
        </dl>
      </div>

      <section aria-labelledby={`${dialogId}-lines`}>
        <h3 id={`${dialogId}-lines`}>明細</h3>
        <div className="table-wrapper">
          <table>
            <caption className="visually-hidden">受注明細</caption>
            <thead>
              <tr>
                <th scope="col">商品</th>
                <th scope="col">数量</th>
                <th scope="col">単価</th>
                <th scope="col">税率</th>
                <th scope="col">金額</th>
                <th scope="col">引当済</th>
                <th scope="col">出荷済</th>
                <th scope="col">未引当</th>
              </tr>
            </thead>
            <tbody>
              {order.lines.map((line) => (
                <tr key={line.id}>
                  <td data-label="商品">
                    <span className="mono">{line.product_code}</span> {line.product_name}
                  </td>
                  <td data-label="数量">{formatQuantity(line.quantity, line.unit)}</td>
                  <td data-label="単価">{formatYen(line.unit_price)}</td>
                  <td data-label="税率">{line.tax_rate}%</td>
                  <td data-label="金額">{formatYen(line.amount)}</td>
                  <td data-label="引当済">
                    {formatQuantity(line.allocated_quantity, line.unit)}
                  </td>
                  <td data-label="出荷済">{formatQuantity(line.shipped_quantity, line.unit)}</td>
                  <td data-label="未引当">
                    {line.backordered_quantity > 0 ? (
                      <strong className="error">
                        {formatQuantity(line.backordered_quantity, line.unit)}
                      </strong>
                    ) : (
                      formatQuantity(line.backordered_quantity, line.unit)
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </section>

      <section aria-labelledby={`${dialogId}-allocations`}>
        <h3 id={`${dialogId}-allocations`}>引当の内訳</h3>
        {order.allocations.length === 0 ? (
          <p className="hint">まだ引当はありません。受注を確認すると在庫が引当てられます。</p>
        ) : (
          <div className="table-wrapper">
            <table>
              <caption className="visually-hidden">引当の内訳</caption>
              <thead>
                <tr>
                  <th scope="col">商品</th>
                  <th scope="col">倉庫</th>
                  <th scope="col">数量</th>
                  <th scope="col">状態</th>
                </tr>
              </thead>
              <tbody>
                {order.allocations.map((allocation) => (
                  <tr key={allocation.id}>
                    <td data-label="商品">
                      {productNames.get(allocation.product_id) ?? allocation.product_id}
                    </td>
                    <td data-label="倉庫">
                      {allocation.warehouse_code} {allocation.warehouse_name}
                    </td>
                    <td data-label="数量">{formatQuantity(allocation.quantity)}</td>
                    <td data-label="状態">{ALLOCATION_STATUS_LABELS[allocation.status]}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <section aria-labelledby={`${dialogId}-shipments`}>
        <h3 id={`${dialogId}-shipments`}>出荷</h3>
        {order.shipments.length === 0 ? (
          <p className="hint">この受注の出荷はまだありません。</p>
        ) : (
          <div className="table-wrapper">
            <table>
              <caption className="visually-hidden">出荷の一覧</caption>
              <thead>
                <tr>
                  <th scope="col">出荷番号</th>
                  <th scope="col">出荷日</th>
                  <th scope="col">状態</th>
                </tr>
              </thead>
              <tbody>
                {order.shipments.map((shipment) => (
                  <tr key={shipment.id}>
                    <td data-label="出荷番号" className="mono">
                      {/* 出荷画面は warehouse と admin だけが見られるため、リンクは admin にだけ出す。 */}
                      {me.role === 'admin' ? (
                        <Link to={`/shipments/${shipment.id}`}>{shipment.shipment_no}</Link>
                      ) : (
                        shipment.shipment_no
                      )}
                    </td>
                    <td data-label="出荷日">{shipment.shipped_on}</td>
                    <td data-label="状態">{SHIPMENT_STATUS_LABELS[shipment.status]}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      <section aria-labelledby={`${dialogId}-actions`} className="panel invite-section">
        <h3 id={`${dialogId}-actions`}>操作</h3>
        <div className="form-actions">
          <button
            type="button"
            className="primary"
            onClick={() => {
              void handleConfirm();
            }}
            disabled={!canConfirm || busy !== null}
            aria-busy={busy === 'confirm' || undefined}
          >
            {busy === 'confirm' ? '確認中…' : '確認する'}
          </button>
          <button
            type="button"
            className="secondary"
            onClick={() => setConfirmingCancel(true)}
            disabled={!canCancel || busy !== null}
          >
            取消
          </button>
        </div>
        {!canConfirm && <p className="reason">{confirmDisabledReason()}</p>}
        {!canCancel && <p className="reason">{cancelDisabledReason()}</p>}
        {canConfirm && (
          <p className="hint">確認すると与信チェックと在庫の引当を行います。</p>
        )}
      </section>

      {confirmingCancel && (
        <div
          role="dialog"
          aria-modal="true"
          aria-labelledby={dialogTitleId}
          className="confirm-dialog invite-section"
        >
          <h3 id={dialogTitleId}>受注を取り消しますか</h3>
          <p>本当に取り消しますか。取り消すと元に戻せません。</p>
          <div className="error-actions">
            <button
              type="button"
              className="secondary"
              onClick={() => setConfirmingCancel(false)}
              disabled={busy !== null}
            >
              やめる
            </button>
            <button
              type="button"
              className="primary"
              onClick={() => {
                void handleCancel();
              }}
              disabled={busy !== null}
              aria-busy={busy === 'cancel' || undefined}
            >
              {busy === 'cancel' ? '取消中…' : '取り消す'}
            </button>
          </div>
        </div>
      )}

      {isDraft && (
        <section aria-labelledby={`${dialogId}-edit`}>
          <h3 id={`${dialogId}-edit`}>下書きを編集</h3>
          <SalesOrderForm
            me={me}
            submitLabel="変更を保存"
            initial={{
              customer_id: order.customer_id,
              ordered_on: order.ordered_on,
              requested_ship_on: order.requested_ship_on,
              lines: order.lines.map((line) => ({
                product_id: line.product_id,
                quantity: line.quantity,
                unit_price: line.unit_price,
              })),
            }}
            onSubmit={handleUpdate}
          />
        </section>
      )}
    </section>
  );
}
