import { useEffect, useId, useState, type FormEvent } from 'react';
import { Link, useParams } from 'react-router';
import { toErrorState, type ErrorState, type Me } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import { formatDateTime, formatQuantity } from '../../lib/format';
import {
  getShipment,
  shipShipment,
  updateShipment,
  type Shipment,
  type ShipmentLine,
  type ShipmentLineInput,
} from './api';
import { SHIPMENT_FIELD_LABELS, SHIPMENT_STATUS_LABELS } from './labels';

// 倉庫ごとにまとめたピッキングリストの 1 商品。
interface PickedProduct {
  productId: string;
  productCode: string;
  productName: string;
  unit: string;
  quantity: number;
}

interface WarehouseGroup {
  warehouseId: string;
  warehouseCode: string;
  warehouseName: string;
  products: PickedProduct[];
}

// 出荷明細を倉庫ごとにまとめ、同じ倉庫の同じ商品は数量を合計する。
function groupByWarehouse(lines: ShipmentLine[]): WarehouseGroup[] {
  const groups = new Map<string, WarehouseGroup>();
  for (const line of lines) {
    let group = groups.get(line.warehouse_id);
    if (!group) {
      group = {
        warehouseId: line.warehouse_id,
        warehouseCode: line.warehouse_code,
        warehouseName: line.warehouse_name,
        products: [],
      };
      groups.set(line.warehouse_id, group);
    }
    const existing = group.products.find((p) => p.productId === line.product_id);
    if (existing) {
      existing.quantity += line.quantity;
    } else {
      group.products.push({
        productId: line.product_id,
        productCode: line.product_code,
        productName: line.product_name,
        unit: line.unit,
        quantity: line.quantity,
      });
    }
  }
  return [...groups.values()];
}

// 出荷詳細とピッキングリスト。下書きのときは数量の変更と出荷確定ができる。
export function ShipmentDetailPage(_props: { me: Me }) {
  const { id } = useParams<{ id: string }>();
  const [shipment, setShipment] = useState<Shipment | null>(null);
  const [loadError, setLoadError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [actionError, setActionError] = useState<ErrorState | null>(null);
  const [statusMessage, setStatusMessage] = useState('');
  const [shipping, setShipping] = useState(false);
  const [confirmingShip, setConfirmingShip] = useState(false);
  const dialogId = useId();
  const dialogTitleId = `${dialogId}-title`;

  useEffect(() => {
    if (!id) return;
    let cancelled = false;
    setShipment(null);
    setLoadError(null);
    getShipment(id)
      .then((detail) => {
        if (!cancelled) setShipment(detail);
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
        <h2 tabIndex={-1}>出荷詳細</h2>
        <div className="error-block">
          <ErrorNotice error={loadError} fieldLabels={SHIPMENT_FIELD_LABELS} />
          <button type="button" className="secondary" onClick={() => setReloadKey((k) => k + 1)}>
            再試行
          </button>
        </div>
        <p>
          <Link to="/shipments">出荷一覧へ戻る</Link>
        </p>
      </section>
    );
  }

  if (shipment === null) {
    return (
      <section aria-busy="true">
        <h2 tabIndex={-1}>出荷詳細</h2>
        <p role="status">読み込み中…</p>
      </section>
    );
  }

  const isDraft = shipment.status === 'draft';
  const groups = groupByWarehouse(shipment.lines);

  async function handleSaveLines(lines: ShipmentLineInput[]) {
    setActionError(null);
    setStatusMessage('');
    const updated = await updateShipment(shipment!.id, { lines });
    setShipment(updated);
    setStatusMessage('出荷数量を保存しました');
  }

  async function handleShip() {
    setActionError(null);
    setStatusMessage('');
    setShipping(true);
    try {
      const updated = await shipShipment(shipment!.id);
      setShipment(updated);
      setConfirmingShip(false);
      setStatusMessage('出荷を確定しました');
    } catch (e: unknown) {
      setActionError(toErrorState(e));
      setConfirmingShip(false);
    } finally {
      setShipping(false);
    }
  }

  return (
    <section>
      <div className="section-heading">
        <h2 tabIndex={-1}>出荷詳細</h2>
        <span className={`status-badge shipment-status-${shipment.status}`}>
          {SHIPMENT_STATUS_LABELS[shipment.status]}
        </span>
      </div>
      <p className="lead">
        <Link to="/shipments">出荷一覧へ戻る</Link>
      </p>

      {statusMessage && (
        <p role="status" aria-live="polite" className="status-message">
          {statusMessage}
        </p>
      )}
      {actionError && (
        <div className="error-block">
          <ErrorNotice error={actionError} fieldLabels={SHIPMENT_FIELD_LABELS} />
        </div>
      )}

      <div className="panel invite-section">
        <h3>基本情報</h3>
        <dl className="detail-list">
          <div>
            <dt>出荷番号</dt>
            <dd className="mono">{shipment.shipment_no}</dd>
          </div>
          <div>
            <dt>受注番号</dt>
            <dd className="mono">{shipment.order_no}</dd>
          </div>
          <div>
            <dt>取引先</dt>
            <dd>
              {shipment.customer_code} {shipment.customer_name}
            </dd>
          </div>
          <div>
            <dt>出荷日</dt>
            <dd>{shipment.shipped_on}</dd>
          </div>
          <div>
            <dt>状態</dt>
            <dd>{SHIPMENT_STATUS_LABELS[shipment.status]}</dd>
          </div>
          <div>
            <dt>作成日時</dt>
            <dd>{formatDateTime(shipment.created_at)}</dd>
          </div>
          <div>
            <dt>更新日時</dt>
            <dd>{formatDateTime(shipment.updated_at)}</dd>
          </div>
        </dl>
      </div>

      <section aria-labelledby={`${dialogId}-picking`}>
        <h3 id={`${dialogId}-picking`}>ピッキングリスト(倉庫別)</h3>
        {groups.map((group) => (
          <div key={group.warehouseId} className="picking-group">
            <h4>
              {group.warehouseCode} {group.warehouseName}
            </h4>
            <div className="table-wrapper">
              <table>
                <caption className="visually-hidden">
                  {group.warehouseName} のピッキングリスト
                </caption>
                <thead>
                  <tr>
                    <th scope="col">商品</th>
                    <th scope="col">数量</th>
                  </tr>
                </thead>
                <tbody>
                  {group.products.map((product) => (
                    <tr key={product.productId}>
                      <td data-label="商品">
                        <span className="mono">{product.productCode}</span> {product.productName}
                      </td>
                      <td data-label="数量">{formatQuantity(product.quantity, product.unit)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        ))}
      </section>

      {isDraft ? (
        <section aria-labelledby={`${dialogId}-draft`} className="panel invite-section">
          <h3 id={`${dialogId}-draft`}>数量の変更と出荷確定</h3>
          <p className="hint">
            数量を変えたら「数量を保存」してから「出荷確定」を行ってください。
          </p>
          <ShipmentLinesEditor
            key={`${shipment.id}-${shipment.updated_at}`}
            lines={shipment.lines}
            onSave={handleSaveLines}
          />
          <div className="form-actions">
            <button
              type="button"
              className="primary"
              onClick={() => setConfirmingShip(true)}
              disabled={shipping}
              aria-busy={shipping || undefined}
            >
              出荷確定
            </button>
          </div>
        </section>
      ) : (
        <section aria-labelledby={`${dialogId}-shipped`} className="panel invite-section">
          <h3 id={`${dialogId}-shipped`}>出荷確定済み</h3>
          <p>この出荷は確定済みです。数量は変更できません。</p>
          <dl className="detail-list">
            <div>
              <dt>出荷日時</dt>
              <dd>{formatDateTime(shipment.shipped_at)}</dd>
            </div>
            <div>
              <dt>出荷者</dt>
              <dd>{shipment.shipped_by ?? '—'}</dd>
            </div>
          </dl>
        </section>
      )}

      {confirmingShip && (
        <div
          role="dialog"
          aria-modal="true"
          aria-labelledby={dialogTitleId}
          className="confirm-dialog invite-section"
        >
          <h3 id={dialogTitleId}>出荷を確定しますか</h3>
          <p>本当に出荷を確定しますか。確定すると在庫が減り、元に戻せません。</p>
          <div className="error-actions">
            <button
              type="button"
              className="secondary"
              onClick={() => setConfirmingShip(false)}
              disabled={shipping}
            >
              やめる
            </button>
            <button
              type="button"
              className="primary"
              onClick={() => {
                void handleShip();
              }}
              disabled={shipping}
              aria-busy={shipping || undefined}
            >
              {shipping ? '確定中…' : '出荷を確定する'}
            </button>
          </div>
        </div>
      )}
    </section>
  );
}

interface ShipmentLinesEditorProps {
  lines: ShipmentLine[];
  onSave: (lines: ShipmentLineInput[]) => Promise<void>;
}

// 下書きの数量を明細ごとに変えるフォーム。
function ShipmentLinesEditor({ lines, onSave }: ShipmentLinesEditorProps) {
  const baseId = useId();
  const [quantities, setQuantities] = useState<Record<string, string>>(() => {
    const initial: Record<string, string> = {};
    for (const line of lines) initial[line.id] = String(line.quantity);
    return initial;
  });
  const [error, setError] = useState('');
  const [submitError, setSubmitError] = useState<ErrorState | null>(null);
  const [saving, setSaving] = useState(false);

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setError('');
    setSubmitError(null);
    const input: ShipmentLineInput[] = [];
    for (const line of lines) {
      const raw = quantities[line.id] ?? '';
      const quantity = Number(raw);
      if (!raw || !Number.isInteger(quantity) || quantity < 1) {
        setError('数量は 1 以上の整数で入力してください');
        return;
      }
      input.push({
        sales_order_line_id: line.sales_order_line_id,
        warehouse_id: line.warehouse_id,
        quantity,
      });
    }
    setSaving(true);
    try {
      await onSave(input);
    } catch (e: unknown) {
      setSubmitError(toErrorState(e));
    } finally {
      setSaving(false);
    }
  }

  return (
    <form onSubmit={handleSubmit} noValidate>
      <div className="table-wrapper">
        <table>
          <caption className="visually-hidden">出荷数量の変更</caption>
          <thead>
            <tr>
              <th scope="col">商品</th>
              <th scope="col">倉庫</th>
              <th scope="col">数量</th>
            </tr>
          </thead>
          <tbody>
            {lines.map((line, index) => (
              <tr key={line.id}>
                <td data-label="商品">
                  <span className="mono">{line.product_code}</span> {line.product_name}
                </td>
                <td data-label="倉庫">
                  {line.warehouse_code} {line.warehouse_name}
                </td>
                <td data-label="数量">
                  <input
                    id={`${baseId}-qty-${line.id}`}
                    type="number"
                    min={1}
                    step={1}
                    inputMode="numeric"
                    aria-label={`明細 ${index + 1} の数量(${line.product_name} / ${line.warehouse_name})`}
                    value={quantities[line.id] ?? ''}
                    onChange={(e) =>
                      setQuantities((prev) => ({ ...prev, [line.id]: e.target.value }))
                    }
                    aria-invalid={error ? true : undefined}
                  />
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      {error && (
        <p role="alert" className="error field-error">
          {error}
        </p>
      )}
      {submitError && <ErrorNotice error={submitError} fieldLabels={SHIPMENT_FIELD_LABELS} />}
      <div className="form-actions">
        <button
          type="submit"
          className="secondary"
          disabled={saving}
          aria-busy={saving || undefined}
        >
          {saving ? '保存中…' : '数量を保存'}
        </button>
      </div>
    </form>
  );
}
