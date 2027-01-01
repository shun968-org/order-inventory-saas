import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { reasonLabel, toErrorState, type ErrorState, type Me } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import { formatDateTime, formatQuantity } from '../../lib/format';
import {
  createStockAdjustment,
  listProductOptions,
  listStockAdjustments,
  listWarehouseOptions,
  type ProductOption,
  type StockAdjustment,
  type WarehouseOption,
} from './api';

const FIELD_LABELS: Record<string, string> = {
  warehouse_id: '倉庫',
  product_id: '商品',
  on_hand_after: '調整後の実在庫',
  reason: '理由',
};

type FieldName = 'warehouse_id' | 'product_id' | 'on_hand_after' | 'reason';

type FieldErrors = Partial<Record<FieldName, string>>;

const FIELD_NAMES: FieldName[] = ['warehouse_id', 'product_id', 'on_hand_after', 'reason'];

function fieldErrorsFrom(error: ErrorState): FieldErrors {
  const result: FieldErrors = {};
  for (const detail of error.details) {
    const field = detail.field;
    if (field && (FIELD_NAMES as string[]).includes(field)) {
      result[field as FieldName] = reasonLabel(detail.reason);
    }
  }
  return result;
}

interface AdjustmentFormProps {
  warehouses: WarehouseOption[];
  products: ProductOption[];
  onCreated: (adjustment: StockAdjustment) => void;
}

// 棚卸調整の登録フォーム。admin・warehouse のみ表示する。
function StockAdjustmentForm({ warehouses, products, onCreated }: AdjustmentFormProps) {
  const [warehouseId, setWarehouseId] = useState('');
  const [productId, setProductId] = useState('');
  const [onHandAfter, setOnHandAfter] = useState('');
  const [reason, setReason] = useState('');
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({});
  const [submitError, setSubmitError] = useState<ErrorState | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const baseId = useId();

  function clearFieldError(field: FieldName) {
    setFieldErrors((prev) => ({ ...prev, [field]: undefined }));
  }

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSubmitError(null);
    const errors: FieldErrors = {};
    if (!warehouseId) errors.warehouse_id = '倉庫を選択してください';
    if (!productId) errors.product_id = '商品を選択してください';
    const after = /^\d+$/.test(onHandAfter.trim()) ? Number(onHandAfter.trim()) : null;
    if (after === null) errors.on_hand_after = '0 以上の整数を入力してください';
    if (!reason.trim()) errors.reason = '理由を入力してください';
    setFieldErrors(errors);
    if (Object.keys(errors).length > 0 || after === null) return;

    setSubmitting(true);
    try {
      const created = await createStockAdjustment({
        warehouse_id: warehouseId,
        product_id: productId,
        on_hand_after: after,
        reason: reason.trim(),
      });
      setOnHandAfter('');
      setReason('');
      setFieldErrors({});
      onCreated(created);
    } catch (e: unknown) {
      const state = toErrorState(e);
      const byField = fieldErrorsFrom(state);
      setFieldErrors(byField);
      setSubmitError(Object.keys(byField).length > 0 ? null : state);
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <section className="invite-section" aria-labelledby={`${baseId}-heading`}>
      <h3 id={`${baseId}-heading`}>棚卸調整を登録</h3>
      <p className="hint">
        棚卸で数えた実際の在庫数を入力します。実在庫が入力した数に合わせて調整されます。
      </p>
      <form className="invite-form" onSubmit={handleSubmit} noValidate>
        <div className="form-field">
          <label htmlFor={`${baseId}-warehouse`}>倉庫</label>
          <select
            id={`${baseId}-warehouse`}
            name="warehouse_id"
            value={warehouseId}
            onChange={(e) => {
              setWarehouseId(e.target.value);
              clearFieldError('warehouse_id');
            }}
            aria-invalid={fieldErrors.warehouse_id ? true : undefined}
            aria-describedby={fieldErrors.warehouse_id ? `${baseId}-warehouse-error` : undefined}
          >
            <option value="">倉庫を選択</option>
            {warehouses.map((w) => (
              <option key={w.id} value={w.id}>
                {w.code} {w.name}
              </option>
            ))}
          </select>
          {fieldErrors.warehouse_id && (
            <p id={`${baseId}-warehouse-error`} className="error field-error">
              {fieldErrors.warehouse_id}
            </p>
          )}
        </div>
        <div className="form-field">
          <label htmlFor={`${baseId}-product`}>商品</label>
          <select
            id={`${baseId}-product`}
            name="product_id"
            value={productId}
            onChange={(e) => {
              setProductId(e.target.value);
              clearFieldError('product_id');
            }}
            aria-invalid={fieldErrors.product_id ? true : undefined}
            aria-describedby={fieldErrors.product_id ? `${baseId}-product-error` : undefined}
          >
            <option value="">商品を選択</option>
            {products.map((p) => (
              <option key={p.id} value={p.id}>
                {p.code} {p.name}
              </option>
            ))}
          </select>
          {fieldErrors.product_id && (
            <p id={`${baseId}-product-error`} className="error field-error">
              {fieldErrors.product_id}
            </p>
          )}
        </div>
        <div className="form-field">
          <label htmlFor={`${baseId}-after`}>調整後の実在庫</label>
          <input
            id={`${baseId}-after`}
            type="number"
            name="on_hand_after"
            min={0}
            value={onHandAfter}
            onChange={(e) => {
              setOnHandAfter(e.target.value);
              clearFieldError('on_hand_after');
            }}
            aria-invalid={fieldErrors.on_hand_after ? true : undefined}
            aria-describedby={fieldErrors.on_hand_after ? `${baseId}-after-error` : undefined}
          />
          {fieldErrors.on_hand_after && (
            <p id={`${baseId}-after-error`} className="error field-error">
              {fieldErrors.on_hand_after}
            </p>
          )}
        </div>
        <div className="form-field">
          <label htmlFor={`${baseId}-reason`}>理由</label>
          <input
            id={`${baseId}-reason`}
            type="text"
            name="reason"
            autoComplete="off"
            placeholder="棚卸差異"
            value={reason}
            onChange={(e) => {
              setReason(e.target.value);
              clearFieldError('reason');
            }}
            aria-invalid={fieldErrors.reason ? true : undefined}
            aria-describedby={fieldErrors.reason ? `${baseId}-reason-error` : undefined}
          />
          {fieldErrors.reason && (
            <p id={`${baseId}-reason-error`} className="error field-error">
              {fieldErrors.reason}
            </p>
          )}
        </div>
        <button
          type="submit"
          className="primary"
          disabled={submitting}
          aria-busy={submitting || undefined}
        >
          {submitting ? '登録中…' : '棚卸調整を登録する'}
        </button>
      </form>
      {submitError && <ErrorNotice error={submitError} className="error field-error" />}
    </section>
  );
}

// 棚卸調整ページ。全ロールが履歴を閲覧でき、admin・warehouse だけ登録できる。
export function StockAdjustmentsPage({ me }: { me: Me }) {
  const canEdit = me.role === 'admin' || me.role === 'warehouse';
  const [warehouses, setWarehouses] = useState<WarehouseOption[] | null>(null);
  const [products, setProducts] = useState<ProductOption[] | null>(null);
  const [optionsError, setOptionsError] = useState<ErrorState | null>(null);
  const [optionsReloadKey, setOptionsReloadKey] = useState(0);

  const [adjustments, setAdjustments] = useState<StockAdjustment[] | null>(null);
  const [nextCursor, setNextCursor] = useState<string | null>(null);
  const [listError, setListError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [loadingMore, setLoadingMore] = useState(false);
  const [statusMessage, setStatusMessage] = useState('');
  const headingRef = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    let cancelled = false;
    setOptionsError(null);
    Promise.all([listWarehouseOptions(), listProductOptions()])
      .then(([warehouseItems, productItems]) => {
        if (cancelled) return;
        setWarehouses(warehouseItems);
        setProducts(productItems);
      })
      .catch((e: unknown) => {
        if (cancelled) return;
        setOptionsError(toErrorState(e));
      });
    return () => {
      cancelled = true;
    };
  }, [optionsReloadKey]);

  useEffect(() => {
    let cancelled = false;
    setAdjustments(null);
    setListError(null);
    listStockAdjustments()
      .then((list) => {
        if (cancelled) return;
        setAdjustments(list.items);
        setNextCursor(list.next_cursor);
      })
      .catch((e: unknown) => {
        if (cancelled) return;
        setListError(toErrorState(e));
      });
    return () => {
      cancelled = true;
    };
  }, [reloadKey]);

  function reload() {
    setReloadKey((key) => key + 1);
  }

  async function loadMore() {
    if (!nextCursor || loadingMore) return;
    setLoadingMore(true);
    try {
      const list = await listStockAdjustments({ cursor: nextCursor });
      setAdjustments((prev) => [...(prev ?? []), ...list.items]);
      setNextCursor(list.next_cursor);
    } catch (e: unknown) {
      setListError(toErrorState(e));
    } finally {
      setLoadingMore(false);
    }
  }

  function warehouseLabel(id: string): string {
    const found = warehouses?.find((w) => w.id === id);
    return found ? `${found.code} ${found.name}` : id;
  }

  function productLabel(id: string): string {
    const found = products?.find((p) => p.id === id);
    return found ? `${found.code} ${found.name}` : id;
  }

  function productUnit(id: string): string | undefined {
    return products?.find((p) => p.id === id)?.unit;
  }

  function handleCreated(adjustment: StockAdjustment) {
    setStatusMessage(
      `${warehouseLabel(adjustment.warehouse_id)} の ${productLabel(adjustment.product_id)} の実在庫を ${adjustment.on_hand_before} から ${adjustment.on_hand_after} に調整しました`,
    );
    reload();
  }

  return (
    <section aria-busy={adjustments === null && !listError}>
      <div className="section-heading">
        <h2 ref={headingRef} tabIndex={-1}>
          棚卸調整
        </h2>
        {adjustments !== null && <span className="list-count">{adjustments.length} 件</span>}
      </div>
      <p className="role-description">棚卸調整の登録と履歴です。履歴は新しい順に表示します。</p>
      {optionsError && (
        <div className="error-block">
          <ErrorNotice error={optionsError} />
          <button
            type="button"
            className="secondary"
            onClick={() => setOptionsReloadKey((key) => key + 1)}
          >
            再試行
          </button>
        </div>
      )}
      {canEdit && warehouses !== null && products !== null && (
        <StockAdjustmentForm
          warehouses={warehouses}
          products={products}
          onCreated={handleCreated}
        />
      )}
      {statusMessage && (
        <p role="status" aria-live="polite" className="status-message">
          {statusMessage}
        </p>
      )}
      {listError && (
        <div className="error-block">
          <ErrorNotice error={listError} fieldLabels={FIELD_LABELS} />
          <button type="button" className="secondary" onClick={reload}>
            再試行
          </button>
        </div>
      )}
      {adjustments === null ? (
        !listError && <p role="status">読み込み中…</p>
      ) : adjustments.length === 0 ? (
        <div className="empty-state">
          <p>棚卸調整の履歴がまだありません</p>
          <p className="empty-hint">
            {canEdit
              ? '上の「棚卸調整を登録」フォームから調整を登録できます'
              : '管理者または倉庫担当が調整を登録すると、ここに表示されます'}
          </p>
        </div>
      ) : (
        <>
          <div className="table-wrapper">
            <table>
              <caption className="visually-hidden">棚卸調整の履歴</caption>
              <thead>
                <tr>
                  <th scope="col">倉庫</th>
                  <th scope="col">商品</th>
                  <th scope="col">変更前</th>
                  <th scope="col">変更後</th>
                  <th scope="col">理由</th>
                  <th scope="col">登録日時</th>
                </tr>
              </thead>
              <tbody>
                {adjustments.map((adjustment) => {
                  const unit = productUnit(adjustment.product_id);
                  return (
                    <tr key={adjustment.id}>
                      <td data-label="倉庫">{warehouseLabel(adjustment.warehouse_id)}</td>
                      <td data-label="商品">{productLabel(adjustment.product_id)}</td>
                      <td data-label="変更前">
                        {formatQuantity(adjustment.on_hand_before, unit)}
                      </td>
                      <td data-label="変更後">
                        {formatQuantity(adjustment.on_hand_after, unit)}
                      </td>
                      <td data-label="理由">{adjustment.reason}</td>
                      <td data-label="登録日時">{formatDateTime(adjustment.created_at)}</td>
                    </tr>
                  );
                })}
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
