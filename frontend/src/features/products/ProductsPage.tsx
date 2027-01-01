import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { reasonLabel, toErrorState, type ErrorState, type Me } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import { formatYen } from '../../lib/format';
import {
  createProduct,
  listProducts,
  updateProduct,
  type Product,
  type ProductStatus,
  type TaxRate,
} from './api';

const STATUS_LABELS: Record<ProductStatus, string> = {
  active: '有効',
  disabled: '無効',
};

const TAX_RATE_LABELS: Record<TaxRate, string> = {
  10: '標準 10%',
  8: '軽減 8%',
};

const FIELD_LABELS: Record<string, string> = {
  code: 'コード',
  name: '名前',
  unit: '単位',
  list_price: '標準単価',
  tax_rate: '税区分',
  status: '状態',
};

type FieldName = 'code' | 'name' | 'unit' | 'list_price' | 'tax_rate' | 'status';

type FieldErrors = Partial<Record<FieldName, string>>;

const FIELD_NAMES: FieldName[] = ['code', 'name', 'unit', 'list_price', 'tax_rate', 'status'];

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

function parseNonNegativeInt(value: string): number | null {
  if (!/^\d+$/.test(value.trim())) return null;
  return Number(value.trim());
}

// 商品の新規登録フォーム。admin のみ表示する。
function ProductCreateForm({ onCreated }: { onCreated: (product: Product) => void }) {
  const [code, setCode] = useState('');
  const [name, setName] = useState('');
  const [unit, setUnit] = useState('');
  const [listPrice, setListPrice] = useState('');
  const [taxRate, setTaxRate] = useState<TaxRate>(10);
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
    const trimmedCode = code.trim();
    const trimmedName = name.trim();
    const trimmedUnit = unit.trim();
    if (!trimmedCode) errors.code = 'コードを入力してください';
    if (!trimmedName) errors.name = '名前を入力してください';
    if (!trimmedUnit) errors.unit = '単位を入力してください';
    const price = parseNonNegativeInt(listPrice);
    if (price === null) errors.list_price = '0 以上の整数を入力してください';
    setFieldErrors(errors);
    if (Object.keys(errors).length > 0 || price === null) return;

    setSubmitting(true);
    try {
      const created = await createProduct({
        code: trimmedCode,
        name: trimmedName,
        unit: trimmedUnit,
        list_price: price,
        tax_rate: taxRate,
      });
      setCode('');
      setName('');
      setUnit('');
      setListPrice('');
      setTaxRate(10);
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
      <h3 id={`${baseId}-heading`}>商品を登録</h3>
      <p className="hint">商品のコード・名前・単位・標準単価・税区分を登録します。</p>
      <form className="invite-form" onSubmit={handleSubmit} noValidate>
        <div className="form-field">
          <label htmlFor={`${baseId}-code`}>コード</label>
          <input
            id={`${baseId}-code`}
            type="text"
            name="code"
            autoComplete="off"
            placeholder="P0001"
            value={code}
            onChange={(e) => {
              setCode(e.target.value);
              clearFieldError('code');
            }}
            aria-invalid={fieldErrors.code ? true : undefined}
            aria-describedby={fieldErrors.code ? `${baseId}-code-error` : undefined}
          />
          {fieldErrors.code && (
            <p id={`${baseId}-code-error`} className="error field-error">
              {fieldErrors.code}
            </p>
          )}
        </div>
        <div className="form-field">
          <label htmlFor={`${baseId}-name`}>名前</label>
          <input
            id={`${baseId}-name`}
            type="text"
            name="name"
            autoComplete="off"
            placeholder="ボールペン 黒"
            value={name}
            onChange={(e) => {
              setName(e.target.value);
              clearFieldError('name');
            }}
            aria-invalid={fieldErrors.name ? true : undefined}
            aria-describedby={fieldErrors.name ? `${baseId}-name-error` : undefined}
          />
          {fieldErrors.name && (
            <p id={`${baseId}-name-error`} className="error field-error">
              {fieldErrors.name}
            </p>
          )}
        </div>
        <div className="form-field">
          <label htmlFor={`${baseId}-unit`}>単位</label>
          <input
            id={`${baseId}-unit`}
            type="text"
            name="unit"
            autoComplete="off"
            placeholder="本"
            value={unit}
            onChange={(e) => {
              setUnit(e.target.value);
              clearFieldError('unit');
            }}
            aria-invalid={fieldErrors.unit ? true : undefined}
            aria-describedby={fieldErrors.unit ? `${baseId}-unit-error` : undefined}
          />
          {fieldErrors.unit && (
            <p id={`${baseId}-unit-error`} className="error field-error">
              {fieldErrors.unit}
            </p>
          )}
        </div>
        <div className="form-field">
          <label htmlFor={`${baseId}-price`}>標準単価</label>
          <input
            id={`${baseId}-price`}
            type="number"
            name="list_price"
            min={0}
            value={listPrice}
            onChange={(e) => {
              setListPrice(e.target.value);
              clearFieldError('list_price');
            }}
            aria-invalid={fieldErrors.list_price ? true : undefined}
            aria-describedby={fieldErrors.list_price ? `${baseId}-price-error` : undefined}
          />
          {fieldErrors.list_price && (
            <p id={`${baseId}-price-error`} className="error field-error">
              {fieldErrors.list_price}
            </p>
          )}
        </div>
        <div className="form-field">
          <label htmlFor={`${baseId}-tax`}>税区分</label>
          <select
            id={`${baseId}-tax`}
            name="tax_rate"
            value={String(taxRate)}
            onChange={(e) => {
              setTaxRate(Number(e.target.value) as TaxRate);
              clearFieldError('tax_rate');
            }}
            aria-invalid={fieldErrors.tax_rate ? true : undefined}
          >
            <option value="10">{TAX_RATE_LABELS[10]}</option>
            <option value="8">{TAX_RATE_LABELS[8]}</option>
          </select>
        </div>
        <button
          type="submit"
          className="primary"
          disabled={submitting}
          aria-busy={submitting || undefined}
        >
          {submitting ? '登録中…' : '登録する'}
        </button>
      </form>
      {submitError && <ErrorNotice error={submitError} className="error field-error" />}
    </section>
  );
}

interface ProductRowProps {
  product: Product;
  canEdit: boolean;
  onUpdated: (product: Product) => void;
  onMessage: (message: string) => void;
}

// 商品 1 行分。admin は行の中で編集できる。
function ProductRow({ product, canEdit, onUpdated, onMessage }: ProductRowProps) {
  const [editing, setEditing] = useState(false);
  const [name, setName] = useState(product.name);
  const [unit, setUnit] = useState(product.unit);
  const [listPrice, setListPrice] = useState(String(product.list_price));
  const [taxRate, setTaxRate] = useState<TaxRate>(product.tax_rate);
  const [status, setStatus] = useState<ProductStatus>(product.status);
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({});
  const [rowError, setRowError] = useState<ErrorState | null>(null);
  const [saving, setSaving] = useState(false);
  const baseId = useId();

  function startEditing() {
    setName(product.name);
    setUnit(product.unit);
    setListPrice(String(product.list_price));
    setTaxRate(product.tax_rate);
    setStatus(product.status);
    setFieldErrors({});
    setRowError(null);
    setEditing(true);
  }

  async function handleSave() {
    setRowError(null);
    const errors: FieldErrors = {};
    const trimmedName = name.trim();
    const trimmedUnit = unit.trim();
    if (!trimmedName) errors.name = '名前を入力してください';
    if (!trimmedUnit) errors.unit = '単位を入力してください';
    const price = parseNonNegativeInt(listPrice);
    if (price === null) errors.list_price = '0 以上の整数を入力してください';
    setFieldErrors(errors);
    if (Object.keys(errors).length > 0 || price === null) return;

    setSaving(true);
    try {
      const updated = await updateProduct(product.id, {
        name: trimmedName,
        unit: trimmedUnit,
        list_price: price,
        tax_rate: taxRate,
        status,
      });
      onUpdated(updated);
      onMessage(`${updated.code} ${updated.name} を更新しました`);
      setEditing(false);
    } catch (e: unknown) {
      const state = toErrorState(e);
      const byField = fieldErrorsFrom(state);
      setFieldErrors(byField);
      setRowError(Object.keys(byField).length > 0 ? null : state);
    } finally {
      setSaving(false);
    }
  }

  if (editing) {
    return (
      <tr>
        <td data-label="コード" className="mono">
          {product.code}
        </td>
        <td data-label="名前">
          <input
            type="text"
            aria-label={`${product.code} の名前`}
            value={name}
            onChange={(e) => {
              setName(e.target.value);
              setFieldErrors((prev) => ({ ...prev, name: undefined }));
            }}
            aria-invalid={fieldErrors.name ? true : undefined}
            aria-describedby={fieldErrors.name ? `${baseId}-name-error` : undefined}
          />
          {fieldErrors.name && (
            <p id={`${baseId}-name-error`} className="error field-error">
              {fieldErrors.name}
            </p>
          )}
        </td>
        <td data-label="単位">
          <input
            type="text"
            aria-label={`${product.code} の単位`}
            value={unit}
            onChange={(e) => {
              setUnit(e.target.value);
              setFieldErrors((prev) => ({ ...prev, unit: undefined }));
            }}
            aria-invalid={fieldErrors.unit ? true : undefined}
            aria-describedby={fieldErrors.unit ? `${baseId}-unit-error` : undefined}
          />
          {fieldErrors.unit && (
            <p id={`${baseId}-unit-error`} className="error field-error">
              {fieldErrors.unit}
            </p>
          )}
        </td>
        <td data-label="標準単価">
          <input
            type="number"
            min={0}
            aria-label={`${product.code} の標準単価`}
            value={listPrice}
            onChange={(e) => {
              setListPrice(e.target.value);
              setFieldErrors((prev) => ({ ...prev, list_price: undefined }));
            }}
            aria-invalid={fieldErrors.list_price ? true : undefined}
            aria-describedby={fieldErrors.list_price ? `${baseId}-price-error` : undefined}
          />
          {fieldErrors.list_price && (
            <p id={`${baseId}-price-error`} className="error field-error">
              {fieldErrors.list_price}
            </p>
          )}
        </td>
        <td data-label="税区分">
          <select
            aria-label={`${product.code} の税区分`}
            value={String(taxRate)}
            onChange={(e) => setTaxRate(Number(e.target.value) as TaxRate)}
          >
            <option value="10">{TAX_RATE_LABELS[10]}</option>
            <option value="8">{TAX_RATE_LABELS[8]}</option>
          </select>
        </td>
        <td data-label="状態">
          <select
            aria-label={`${product.code} の状態`}
            value={status}
            onChange={(e) => setStatus(e.target.value as ProductStatus)}
          >
            <option value="active">{STATUS_LABELS.active}</option>
            <option value="disabled">{STATUS_LABELS.disabled}</option>
          </select>
        </td>
        <td data-label="操作" className="actions-cell">
          <div className="status-cell">
            <button
              type="button"
              className="primary"
              onClick={() => {
                void handleSave();
              }}
              disabled={saving}
              aria-busy={saving || undefined}
            >
              {saving ? '保存中…' : '保存'}
            </button>
            <button
              type="button"
              className="secondary"
              onClick={() => setEditing(false)}
              disabled={saving}
            >
              キャンセル
            </button>
          </div>
          {rowError && (
            <ErrorNotice error={rowError} className="error field-error" fieldLabels={FIELD_LABELS} />
          )}
        </td>
      </tr>
    );
  }

  return (
    <tr>
      <td data-label="コード" className="mono">
        {product.code}
      </td>
      <td data-label="名前">{product.name}</td>
      <td data-label="単位">{product.unit}</td>
      <td data-label="標準単価">{formatYen(product.list_price)}</td>
      <td data-label="税区分">{TAX_RATE_LABELS[product.tax_rate]}</td>
      <td data-label="状態">
        <span className={`status-badge status-${product.status}`}>
          {STATUS_LABELS[product.status]}
        </span>
      </td>
      <td data-label="操作" className="actions-cell">
        {canEdit && (
          <button type="button" className="secondary" onClick={startEditing}>
            編集
          </button>
        )}
      </td>
    </tr>
  );
}

// 商品一覧ページ。全ロールが閲覧でき、admin だけ登録と編集ができる。
export function ProductsPage({ me }: { me: Me }) {
  const canEdit = me.role === 'admin';
  const [products, setProducts] = useState<Product[] | null>(null);
  const [nextCursor, setNextCursor] = useState<string | null>(null);
  const [listError, setListError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [loadingMore, setLoadingMore] = useState(false);
  const [statusMessage, setStatusMessage] = useState('');
  const headingRef = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    let cancelled = false;
    setProducts(null);
    setListError(null);
    listProducts()
      .then((list) => {
        if (cancelled) return;
        setProducts(list.items);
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
      const list = await listProducts({ cursor: nextCursor });
      setProducts((prev) => [...(prev ?? []), ...list.items]);
      setNextCursor(list.next_cursor);
    } catch (e: unknown) {
      setListError(toErrorState(e));
    } finally {
      setLoadingMore(false);
    }
  }

  function replaceProduct(updated: Product) {
    setProducts((prev) => (prev ?? []).map((p) => (p.id === updated.id ? updated : p)));
  }

  function handleCreated(product: Product) {
    setStatusMessage(`${product.code} ${product.name} を登録しました`);
    reload();
  }

  return (
    <section aria-busy={products === null && !listError}>
      <div className="section-heading">
        <h2 ref={headingRef} tabIndex={-1}>
          商品
        </h2>
        {products !== null && <span className="list-count">{products.length} 件</span>}
      </div>
      <p className="role-description">商品の一覧です。標準単価と税区分を確認できます。</p>
      {canEdit && <ProductCreateForm onCreated={handleCreated} />}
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
      {products === null ? (
        !listError && <p role="status">読み込み中…</p>
      ) : products.length === 0 ? (
        <div className="empty-state">
          <p>登録されている商品がまだありません</p>
          <p className="empty-hint">
            {canEdit
              ? '上の「商品を登録」フォームから商品を登録できます'
              : '管理者が登録すると、ここに表示されます'}
          </p>
        </div>
      ) : (
        <>
          <div className="table-wrapper">
            <table>
              <caption className="visually-hidden">商品一覧</caption>
              <thead>
                <tr>
                  <th scope="col">コード</th>
                  <th scope="col">名前</th>
                  <th scope="col">単位</th>
                  <th scope="col">標準単価</th>
                  <th scope="col">税区分</th>
                  <th scope="col">状態</th>
                  <th scope="col">操作</th>
                </tr>
              </thead>
              <tbody>
                {products.map((product) => (
                  <ProductRow
                    key={product.id}
                    product={product}
                    canEdit={canEdit}
                    onUpdated={replaceProduct}
                    onMessage={(message) => setStatusMessage(message)}
                  />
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
