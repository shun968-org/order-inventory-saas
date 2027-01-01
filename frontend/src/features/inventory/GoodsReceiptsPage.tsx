import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { reasonLabel, toErrorState, type ErrorState, type Me } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import { formatDateTime, formatQuantity, todayIso } from '../../lib/format';
import {
  createGoodsReceipt,
  listGoodsReceipts,
  listProductOptions,
  listWarehouseOptions,
  type GoodsReceipt,
  type ProductOption,
  type WarehouseOption,
} from './api';

const FIELD_LABELS: Record<string, string> = {
  warehouse_id: '倉庫',
  product_id: '商品',
  quantity: '数量',
  received_on: '入荷日',
  note: '備考',
};

type FieldName = 'warehouse_id' | 'product_id' | 'quantity' | 'received_on' | 'note';

type FieldErrors = Partial<Record<FieldName, string>>;

const FIELD_NAMES: FieldName[] = ['warehouse_id', 'product_id', 'quantity', 'received_on', 'note'];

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

interface ReceiptFormProps {
  warehouses: WarehouseOption[];
  products: ProductOption[];
  onCreated: (receipt: GoodsReceipt) => void;
}

// 入荷の登録フォーム。admin・warehouse のみ表示する。
function GoodsReceiptForm({ warehouses, products, onCreated }: ReceiptFormProps) {
  const [warehouseId, setWarehouseId] = useState('');
  const [productId, setProductId] = useState('');
  const [quantity, setQuantity] = useState('');
  const [receivedOn, setReceivedOn] = useState(todayIso());
  const [note, setNote] = useState('');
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
    const qty = /^\d+$/.test(quantity.trim()) ? Number(quantity.trim()) : null;
    if (qty === null || qty < 1) errors.quantity = '1 以上の整数を入力してください';
    if (!receivedOn) errors.received_on = '入荷日を入力してください';
    setFieldErrors(errors);
    if (Object.keys(errors).length > 0 || qty === null) return;

    setSubmitting(true);
    try {
      const created = await createGoodsReceipt({
        warehouse_id: warehouseId,
        product_id: productId,
        quantity: qty,
        received_on: receivedOn,
        note: note.trim(),
      });
      setQuantity('');
      setNote('');
      setReceivedOn(todayIso());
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
      <h3 id={`${baseId}-heading`}>入荷を登録</h3>
      <p className="hint">倉庫・商品・数量・入荷日を入力して登録します。登録すると実在庫が増えます。</p>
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
          <label htmlFor={`${baseId}-quantity`}>数量</label>
          <input
            id={`${baseId}-quantity`}
            type="number"
            name="quantity"
            min={1}
            value={quantity}
            onChange={(e) => {
              setQuantity(e.target.value);
              clearFieldError('quantity');
            }}
            aria-invalid={fieldErrors.quantity ? true : undefined}
            aria-describedby={fieldErrors.quantity ? `${baseId}-quantity-error` : undefined}
          />
          {fieldErrors.quantity && (
            <p id={`${baseId}-quantity-error`} className="error field-error">
              {fieldErrors.quantity}
            </p>
          )}
        </div>
        <div className="form-field">
          <label htmlFor={`${baseId}-received-on`}>入荷日</label>
          <input
            id={`${baseId}-received-on`}
            type="date"
            name="received_on"
            value={receivedOn}
            onChange={(e) => {
              setReceivedOn(e.target.value);
              clearFieldError('received_on');
            }}
            aria-invalid={fieldErrors.received_on ? true : undefined}
            aria-describedby={fieldErrors.received_on ? `${baseId}-received-error` : undefined}
          />
          {fieldErrors.received_on && (
            <p id={`${baseId}-received-error`} className="error field-error">
              {fieldErrors.received_on}
            </p>
          )}
        </div>
        <div className="form-field">
          <label htmlFor={`${baseId}-note`}>備考</label>
          <input
            id={`${baseId}-note`}
            type="text"
            name="note"
            autoComplete="off"
            value={note}
            onChange={(e) => {
              setNote(e.target.value);
              clearFieldError('note');
            }}
            aria-invalid={fieldErrors.note ? true : undefined}
            aria-describedby={fieldErrors.note ? `${baseId}-note-error` : undefined}
          />
          {fieldErrors.note && (
            <p id={`${baseId}-note-error`} className="error field-error">
              {fieldErrors.note}
            </p>
          )}
        </div>
        <button
          type="submit"
          className="primary"
          disabled={submitting}
          aria-busy={submitting || undefined}
        >
          {submitting ? '登録中…' : '入荷を登録する'}
        </button>
      </form>
      {submitError && <ErrorNotice error={submitError} className="error field-error" />}
    </section>
  );
}

// 入荷ページ。全ロールが履歴を閲覧でき、admin・warehouse だけ登録できる。
export function GoodsReceiptsPage({ me }: { me: Me }) {
  const canEdit = me.role === 'admin' || me.role === 'warehouse';
  const [warehouses, setWarehouses] = useState<WarehouseOption[] | null>(null);
  const [products, setProducts] = useState<ProductOption[] | null>(null);
  const [optionsError, setOptionsError] = useState<ErrorState | null>(null);
  const [optionsReloadKey, setOptionsReloadKey] = useState(0);

  const [receipts, setReceipts] = useState<GoodsReceipt[] | null>(null);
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
    setReceipts(null);
    setListError(null);
    listGoodsReceipts()
      .then((list) => {
        if (cancelled) return;
        setReceipts(list.items);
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
      const list = await listGoodsReceipts({ cursor: nextCursor });
      setReceipts((prev) => [...(prev ?? []), ...list.items]);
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

  function handleCreated(receipt: GoodsReceipt) {
    setStatusMessage(
      `${warehouseLabel(receipt.warehouse_id)} に ${productLabel(receipt.product_id)} を ${formatQuantity(receipt.quantity, productUnit(receipt.product_id))} 入荷しました`,
    );
    reload();
  }

  return (
    <section aria-busy={receipts === null && !listError}>
      <div className="section-heading">
        <h2 ref={headingRef} tabIndex={-1}>
          入荷
        </h2>
        {receipts !== null && <span className="list-count">{receipts.length} 件</span>}
      </div>
      <p className="role-description">入荷の登録と履歴です。履歴は新しい順に表示します。</p>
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
        <GoodsReceiptForm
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
      {receipts === null ? (
        !listError && <p role="status">読み込み中…</p>
      ) : receipts.length === 0 ? (
        <div className="empty-state">
          <p>入荷の履歴がまだありません</p>
          <p className="empty-hint">
            {canEdit
              ? '上の「入荷を登録」フォームから入荷を登録できます'
              : '管理者または倉庫担当が入荷を登録すると、ここに表示されます'}
          </p>
        </div>
      ) : (
        <>
          <div className="table-wrapper">
            <table>
              <caption className="visually-hidden">入荷の履歴</caption>
              <thead>
                <tr>
                  <th scope="col">入荷日</th>
                  <th scope="col">倉庫</th>
                  <th scope="col">商品</th>
                  <th scope="col">数量</th>
                  <th scope="col">備考</th>
                  <th scope="col">登録日時</th>
                </tr>
              </thead>
              <tbody>
                {receipts.map((receipt) => (
                  <tr key={receipt.id}>
                    <td data-label="入荷日">{receipt.received_on}</td>
                    <td data-label="倉庫">{warehouseLabel(receipt.warehouse_id)}</td>
                    <td data-label="商品">{productLabel(receipt.product_id)}</td>
                    <td data-label="数量">
                      {formatQuantity(receipt.quantity, productUnit(receipt.product_id))}
                    </td>
                    <td data-label="備考">{receipt.note || '—'}</td>
                    <td data-label="登録日時">{formatDateTime(receipt.created_at)}</td>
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
