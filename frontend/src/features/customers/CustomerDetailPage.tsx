import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { Link, useParams } from 'react-router';
import { reasonLabel, toErrorState, type ErrorState, type Me } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import { formatDateTime, formatYen } from '../../lib/format';
import {
  getCustomer,
  listProductOptions,
  putCustomerPrices,
  updateCustomer,
  type Customer,
  type CustomerPrice,
  type CustomerStatus,
  type ProductOption,
} from './api';

const STATUS_LABELS: Record<CustomerStatus, string> = {
  active: '有効',
  disabled: '無効',
};

const FIELD_LABELS: Record<string, string> = {
  name: '名前',
  billing_address: '請求先住所',
  closing_day: '締め日',
  payment_terms_days: '支払サイト日数',
  credit_limit: '与信限度額',
  product_id: '商品',
  unit_price: '単価',
};

type FieldName = 'name' | 'billing_address' | 'closing_day' | 'payment_terms_days' | 'credit_limit';

type FieldErrors = Partial<Record<FieldName, string>>;

function parseNonNegativeInt(value: string): number | null {
  if (!/^\d+$/.test(value.trim())) return null;
  return Number(value.trim());
}

function fieldErrorsFrom(error: ErrorState): FieldErrors {
  const result: FieldErrors = {};
  for (const detail of error.details) {
    const field = detail.field;
    if (field && field in FIELD_LABELS && field !== 'product_id' && field !== 'unit_price') {
      result[field as FieldName] = reasonLabel(detail.reason);
    }
  }
  return result;
}

interface EditFormProps {
  customer: Customer;
  onSaved: (customer: Customer) => void;
  onMessage: (message: string) => void;
}

// 取引先の基本情報の編集フォーム。admin・sales のみ表示する。
function CustomerEditForm({ customer, onSaved, onMessage }: EditFormProps) {
  const [name, setName] = useState(customer.name);
  const [billingAddress, setBillingAddress] = useState(customer.billing_address);
  const [closingDay, setClosingDay] = useState(String(customer.closing_day));
  const [paymentTermsDays, setPaymentTermsDays] = useState(String(customer.payment_terms_days));
  const [creditLimit, setCreditLimit] = useState(String(customer.credit_limit));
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
    const trimmedName = name.trim();
    const trimmedAddress = billingAddress.trim();
    if (!trimmedName) errors.name = '名前を入力してください';
    if (!trimmedAddress) errors.billing_address = '請求先住所を入力してください';
    const closing = parseNonNegativeInt(closingDay);
    if (closing === null || closing < 1 || closing > 31) {
      errors.closing_day = '1〜31 の整数を入力してください';
    }
    const terms = parseNonNegativeInt(paymentTermsDays);
    if (terms === null) errors.payment_terms_days = '0 以上の整数を入力してください';
    const limit = parseNonNegativeInt(creditLimit);
    if (limit === null) errors.credit_limit = '0 以上の整数を入力してください';
    setFieldErrors(errors);
    if (Object.keys(errors).length > 0 || closing === null || terms === null || limit === null) {
      return;
    }

    setSubmitting(true);
    try {
      const updated = await updateCustomer(customer.id, {
        name: trimmedName,
        billing_address: trimmedAddress,
        closing_day: closing,
        payment_terms_days: terms,
        credit_limit: limit,
      });
      setFieldErrors({});
      onSaved(updated);
      onMessage(`${updated.code} ${updated.name} の基本情報を保存しました`);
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
      <h3 id={`${baseId}-heading`}>基本情報を編集</h3>
      <form className="invite-form" onSubmit={handleSubmit} noValidate>
        <div className="form-field">
          <label htmlFor={`${baseId}-name`}>名前</label>
          <input
            id={`${baseId}-name`}
            type="text"
            name="name"
            autoComplete="off"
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
          <label htmlFor={`${baseId}-address`}>請求先住所</label>
          <input
            id={`${baseId}-address`}
            type="text"
            name="billing_address"
            autoComplete="off"
            value={billingAddress}
            onChange={(e) => {
              setBillingAddress(e.target.value);
              clearFieldError('billing_address');
            }}
            aria-invalid={fieldErrors.billing_address ? true : undefined}
            aria-describedby={
              fieldErrors.billing_address ? `${baseId}-address-error` : undefined
            }
          />
          {fieldErrors.billing_address && (
            <p id={`${baseId}-address-error`} className="error field-error">
              {fieldErrors.billing_address}
            </p>
          )}
        </div>
        <div className="form-field">
          <label htmlFor={`${baseId}-closing-day`}>締め日</label>
          <input
            id={`${baseId}-closing-day`}
            type="number"
            name="closing_day"
            min={1}
            max={31}
            value={closingDay}
            onChange={(e) => {
              setClosingDay(e.target.value);
              clearFieldError('closing_day');
            }}
            aria-invalid={fieldErrors.closing_day ? true : undefined}
            aria-describedby={fieldErrors.closing_day ? `${baseId}-closing-error` : undefined}
          />
          {fieldErrors.closing_day && (
            <p id={`${baseId}-closing-error`} className="error field-error">
              {fieldErrors.closing_day}
            </p>
          )}
        </div>
        <div className="form-field">
          <label htmlFor={`${baseId}-terms`}>支払サイト日数</label>
          <input
            id={`${baseId}-terms`}
            type="number"
            name="payment_terms_days"
            min={0}
            value={paymentTermsDays}
            onChange={(e) => {
              setPaymentTermsDays(e.target.value);
              clearFieldError('payment_terms_days');
            }}
            aria-invalid={fieldErrors.payment_terms_days ? true : undefined}
            aria-describedby={fieldErrors.payment_terms_days ? `${baseId}-terms-error` : undefined}
          />
          {fieldErrors.payment_terms_days && (
            <p id={`${baseId}-terms-error`} className="error field-error">
              {fieldErrors.payment_terms_days}
            </p>
          )}
        </div>
        <div className="form-field">
          <label htmlFor={`${baseId}-credit`}>与信限度額</label>
          <input
            id={`${baseId}-credit`}
            type="number"
            name="credit_limit"
            min={0}
            value={creditLimit}
            onChange={(e) => {
              setCreditLimit(e.target.value);
              clearFieldError('credit_limit');
            }}
            aria-invalid={fieldErrors.credit_limit ? true : undefined}
            aria-describedby={fieldErrors.credit_limit ? `${baseId}-credit-error` : undefined}
          />
          {fieldErrors.credit_limit && (
            <p id={`${baseId}-credit-error`} className="error field-error">
              {fieldErrors.credit_limit}
            </p>
          )}
        </div>
        <button
          type="submit"
          className="primary"
          disabled={submitting}
          aria-busy={submitting || undefined}
        >
          {submitting ? '保存中…' : '変更を保存'}
        </button>
      </form>
      {submitError && <ErrorNotice error={submitError} className="error field-error" />}
    </section>
  );
}

interface PriceRow {
  key: string;
  product_id: string;
  unit_price: string;
}

interface PricesEditorProps {
  customer: Customer;
  onSaved: (prices: CustomerPrice[]) => void;
  onMessage: (message: string) => void;
}

// 取引先別単価の編集。行の追加・削除をして一括で保存する。
function CustomerPricesEditor({ customer, onSaved, onMessage }: PricesEditorProps) {
  const [products, setProducts] = useState<ProductOption[] | null>(null);
  const [productsError, setProductsError] = useState<ErrorState | null>(null);
  const [productsReloadKey, setProductsReloadKey] = useState(0);
  const [rows, setRows] = useState<PriceRow[]>(() =>
    (customer.prices ?? []).map((p, index) => ({
      key: `row-${index}-${p.product_id}`,
      product_id: p.product_id,
      unit_price: String(p.unit_price),
    })),
  );
  const [nextKey, setNextKey] = useState(0);
  const [submitError, setSubmitError] = useState<ErrorState | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const baseId = useId();

  useEffect(() => {
    let cancelled = false;
    setProducts(null);
    setProductsError(null);
    listProductOptions()
      .then((items) => {
        if (cancelled) return;
        setProducts(items);
      })
      .catch((e: unknown) => {
        if (cancelled) return;
        setProductsError(toErrorState(e));
      });
    return () => {
      cancelled = true;
    };
  }, [productsReloadKey]);

  function addRow() {
    setRows((prev) => [...prev, { key: `new-${nextKey}`, product_id: '', unit_price: '' }]);
    setNextKey((k) => k + 1);
  }

  function removeRow(key: string) {
    setRows((prev) => prev.filter((row) => row.key !== key));
  }

  function updateRow(key: string, patch: Partial<PriceRow>) {
    setRows((prev) => prev.map((row) => (row.key === key ? { ...row, ...patch } : row)));
  }

  async function handleSave() {
    setSubmitError(null);
    const items: CustomerPrice[] = [];
    const seen = new Set<string>();
    for (let i = 0; i < rows.length; i += 1) {
      const row = rows[i];
      if (!row.product_id) {
        setSubmitError({
          status: null,
          code: null,
          message: '入力内容を確認してください',
          details: [{ field: `単価 ${i + 1}`, reason: '商品を選択してください' }],
        });
        return;
      }
      const price = parseNonNegativeInt(row.unit_price);
      if (price === null) {
        setSubmitError({
          status: null,
          code: null,
          message: '入力内容を確認してください',
          details: [{ field: `単価 ${i + 1}`, reason: '0 以上の整数を入力してください' }],
        });
        return;
      }
      if (seen.has(row.product_id)) {
        setSubmitError({
          status: null,
          code: null,
          message: '入力内容を確認してください',
          details: [{ field: `単価 ${i + 1}`, reason: '同じ商品が重複しています' }],
        });
        return;
      }
      seen.add(row.product_id);
      items.push({ product_id: row.product_id, unit_price: price });
    }

    setSubmitting(true);
    try {
      const res = await putCustomerPrices(customer.id, items);
      setRows(
        res.items.map((p, index) => ({
          key: `saved-${index}-${p.product_id}`,
          product_id: p.product_id,
          unit_price: String(p.unit_price),
        })),
      );
      onSaved(res.items);
      onMessage(`${customer.code} の取引先別単価を保存しました`);
    } catch (e: unknown) {
      setSubmitError(toErrorState(e));
    } finally {
      setSubmitting(false);
    }
  }

  function productName(productId: string): string {
    const found = products?.find((p) => p.id === productId);
    return found ? `${found.code} ${found.name}` : productId;
  }

  return (
    <section className="invite-section" aria-labelledby={`${baseId}-heading`}>
      <h3 id={`${baseId}-heading`}>取引先別単価</h3>
      <p className="hint">商品ごとに、この取引先だけに適用する単価を設定します。</p>
      {productsError && (
        <div className="error-block">
          <ErrorNotice error={productsError} />
          <button
            type="button"
            className="secondary"
            onClick={() => setProductsReloadKey((key) => key + 1)}
          >
            再試行
          </button>
        </div>
      )}
      {products === null && !productsError && <p role="status">読み込み中…</p>}
      {products !== null && (
        <>
          {rows.length === 0 ? (
            <p className="empty-hint">取引先別単価はまだ設定されていません</p>
          ) : (
            <div className="table-wrapper">
              <table>
                <caption className="visually-hidden">取引先別単価</caption>
                <thead>
                  <tr>
                    <th scope="col">商品</th>
                    <th scope="col">単価</th>
                    <th scope="col">操作</th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((row, index) => (
                    <tr key={row.key}>
                      <td data-label="商品">
                        <select
                          aria-label={`単価 ${index + 1} の商品`}
                          value={row.product_id}
                          onChange={(e) => updateRow(row.key, { product_id: e.target.value })}
                        >
                          <option value="">商品を選択</option>
                          {row.product_id &&
                            !products.some((p) => p.id === row.product_id) && (
                              <option value={row.product_id}>{row.product_id}</option>
                            )}
                          {products.map((p) => (
                            <option key={p.id} value={p.id}>
                              {p.code} {p.name}
                            </option>
                          ))}
                        </select>
                        {row.product_id && (
                          <span className="reason"> {productName(row.product_id)}</span>
                        )}
                      </td>
                      <td data-label="単価">
                        <input
                          type="number"
                          min={0}
                          aria-label={`単価 ${index + 1} の金額`}
                          value={row.unit_price}
                          onChange={(e) => updateRow(row.key, { unit_price: e.target.value })}
                        />
                      </td>
                      <td data-label="操作">
                        <button
                          type="button"
                          className="secondary"
                          aria-label={`単価 ${index + 1} を削除`}
                          onClick={() => removeRow(row.key)}
                        >
                          削除
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <div className="error-actions">
            <button type="button" className="secondary" onClick={addRow}>
              行を追加
            </button>
            <button
              type="button"
              className="primary"
              onClick={() => {
                void handleSave();
              }}
              disabled={submitting}
              aria-busy={submitting || undefined}
            >
              {submitting ? '保存中…' : '単価を保存'}
            </button>
          </div>
        </>
      )}
      {submitError && <ErrorNotice error={submitError} className="error field-error" />}
    </section>
  );
}

// 取引先詳細ページ。全ロールが閲覧でき、admin・sales は基本情報と単価を編集できる。
export function CustomerDetailPage({ me }: { me: Me }) {
  const { id } = useParams<{ id: string }>();
  const canEdit = me.role === 'admin' || me.role === 'sales';
  const [customer, setCustomer] = useState<Customer | null>(null);
  const [loadError, setLoadError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [statusMessage, setStatusMessage] = useState('');
  const headingRef = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    if (!id) return;
    let cancelled = false;
    setCustomer(null);
    setLoadError(null);
    getCustomer(id)
      .then((data) => {
        if (cancelled) return;
        setCustomer(data);
      })
      .catch((e: unknown) => {
        if (cancelled) return;
        setLoadError(toErrorState(e));
      });
    return () => {
      cancelled = true;
    };
  }, [id, reloadKey]);

  if (!id) {
    return (
      <section>
        <h2 tabIndex={-1}>取引先詳細</h2>
        <p role="alert" className="error">
          取引先が指定されていません
        </p>
        <p>
          <Link to="/customers">取引先一覧へ戻る</Link>
        </p>
      </section>
    );
  }

  return (
    <section aria-busy={customer === null && !loadError}>
      <div className="section-heading">
        <h2 ref={headingRef} tabIndex={-1}>
          {customer ? `取引先: ${customer.name}` : '取引先詳細'}
        </h2>
        <Link to="/customers">取引先一覧へ戻る</Link>
      </div>
      {loadError && (
        <div className="error-block">
          <ErrorNotice error={loadError} fieldLabels={FIELD_LABELS} />
          <button
            type="button"
            className="secondary"
            onClick={() => setReloadKey((key) => key + 1)}
          >
            再試行
          </button>
        </div>
      )}
      {customer === null ? (
        !loadError && <p role="status">読み込み中…</p>
      ) : (
        <>
          {statusMessage && (
            <p role="status" aria-live="polite" className="status-message">
              {statusMessage}
            </p>
          )}
          <div className="table-wrapper">
            <table>
              <caption className="visually-hidden">取引先の基本情報</caption>
              <tbody>
                <tr>
                  <th scope="row">コード</th>
                  <td className="mono">{customer.code}</td>
                </tr>
                <tr>
                  <th scope="row">名前</th>
                  <td>{customer.name}</td>
                </tr>
                <tr>
                  <th scope="row">請求先住所</th>
                  <td>{customer.billing_address}</td>
                </tr>
                <tr>
                  <th scope="row">締め日</th>
                  <td>毎月 {customer.closing_day} 日</td>
                </tr>
                <tr>
                  <th scope="row">支払サイト日数</th>
                  <td>{customer.payment_terms_days} 日</td>
                </tr>
                <tr>
                  <th scope="row">与信限度額</th>
                  <td>{formatYen(customer.credit_limit)}</td>
                </tr>
                <tr>
                  <th scope="row">状態</th>
                  <td>
                    <span className={`status-badge status-${customer.status}`}>
                      {STATUS_LABELS[customer.status]}
                    </span>
                  </td>
                </tr>
                <tr>
                  <th scope="row">更新日時</th>
                  <td>{formatDateTime(customer.updated_at)}</td>
                </tr>
              </tbody>
            </table>
          </div>
          {canEdit ? (
            <>
              <CustomerEditForm
                key={customer.id}
                customer={customer}
                onSaved={(updated) =>
                  setCustomer((prev) => ({ ...updated, prices: prev?.prices }))
                }
                onMessage={(message) => setStatusMessage(message)}
              />
              <CustomerPricesEditor
                key={`prices-${customer.id}`}
                customer={customer}
                onSaved={(prices) =>
                  setCustomer((prev) => (prev ? { ...prev, prices } : prev))
                }
                onMessage={(message) => setStatusMessage(message)}
              />
            </>
          ) : (
            <>
              <h3>取引先別単価</h3>
              {(customer.prices ?? []).length === 0 ? (
                <p className="empty-hint">取引先別単価は設定されていません</p>
              ) : (
                <div className="table-wrapper">
                  <table>
                    <caption className="visually-hidden">取引先別単価</caption>
                    <thead>
                      <tr>
                        <th scope="col">商品</th>
                        <th scope="col">単価</th>
                      </tr>
                    </thead>
                    <tbody>
                      {(customer.prices ?? []).map((price) => (
                        <tr key={price.product_id}>
                          <td className="mono">{price.product_id}</td>
                          <td>{formatYen(price.unit_price)}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </>
          )}
        </>
      )}
    </section>
  );
}
