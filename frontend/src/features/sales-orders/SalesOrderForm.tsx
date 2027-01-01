import { useEffect, useId, useState, type FormEvent } from 'react';
import { toErrorState, type ErrorState, type Me } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import { formatYen, todayIso } from '../../lib/format';
import {
  listCustomerOptions,
  listProductOptions,
  type CustomerOption,
  type ProductOption,
  type SalesOrderInput,
  type SalesOrderLineInput,
} from './api';
import { SALES_ORDER_FIELD_LABELS } from './labels';

// フォーム上の明細 1 行。数値は入力途中の空文字を持てるよう文字列で持つ。
interface LineDraft {
  key: number;
  productId: string;
  quantity: string;
  unitPrice: string;
}

export interface SalesOrderFormInitial {
  customer_id: string;
  ordered_on: string;
  requested_ship_on: string | null;
  lines: { product_id: string; quantity: number; unit_price: number }[];
}

interface SalesOrderFormProps {
  me: Me;
  // 初期値。編集のときは既存の受注を渡す。
  initial?: SalesOrderFormInitial;
  submitLabel: string;
  onSubmit: (input: SalesOrderInput) => Promise<void>;
}

let nextLineKey = 1;

function newLine(): LineDraft {
  return { key: nextLineKey++, productId: '', quantity: '1', unitPrice: '' };
}

// 受注明細の入力フォーム。新規作成と下書きの編集で共用する。
export function SalesOrderForm({ me, initial, submitLabel, onSubmit }: SalesOrderFormProps) {
  const isAdmin = me.role === 'admin';
  const [customers, setCustomers] = useState<CustomerOption[] | null>(null);
  const [products, setProducts] = useState<ProductOption[] | null>(null);
  const [optionsError, setOptionsError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);

  const [customerId, setCustomerId] = useState(initial?.customer_id ?? '');
  const [orderedOn, setOrderedOn] = useState(initial?.ordered_on ?? todayIso());
  const [requestedShipOn, setRequestedShipOn] = useState(initial?.requested_ship_on ?? '');
  const [lines, setLines] = useState<LineDraft[]>(() =>
    initial && initial.lines.length > 0
      ? initial.lines.map((line) => ({
          key: nextLineKey++,
          productId: line.product_id,
          quantity: String(line.quantity),
          unitPrice: String(line.unit_price),
        }))
      : [newLine()],
  );
  const [fieldErrors, setFieldErrors] = useState<Record<string, string>>({});
  const [submitError, setSubmitError] = useState<ErrorState | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const baseId = useId();
  const formErrorId = `${baseId}-error`;

  // 取引先と商品の選択肢を読み込む。
  useEffect(() => {
    let cancelled = false;
    setCustomers(null);
    setProducts(null);
    setOptionsError(null);
    Promise.all([listCustomerOptions(), listProductOptions()])
      .then(([customerList, productList]) => {
        if (cancelled) return;
        setCustomers(customerList.items);
        setProducts(productList.items);
      })
      .catch((e: unknown) => {
        if (cancelled) return;
        setOptionsError(toErrorState(e));
      });
    return () => {
      cancelled = true;
    };
  }, [reloadKey]);

  function updateLine(key: number, patch: Partial<LineDraft>) {
    setLines((prev) => prev.map((line) => (line.key === key ? { ...line, ...patch } : line)));
  }

  function removeLine(key: number) {
    setLines((prev) => prev.filter((line) => line.key !== key));
  }

  // admin が入力した単価と数量から税抜の合計を計算する(目安)。
  const estimate = lines.reduce((sum, line) => {
    const price = Number(line.unitPrice);
    const quantity = Number(line.quantity);
    if (!Number.isFinite(price) || price < 0) return sum;
    if (!Number.isFinite(quantity) || quantity < 0) return sum;
    return sum + price * quantity;
  }, 0);

  function validate(): Record<string, string> {
    const errors: Record<string, string> = {};
    if (!customerId) {
      errors.customer_id = '取引先を選択してください';
    }
    if (!orderedOn) {
      errors.ordered_on = '受注日を入力してください';
    }
    if (lines.length === 0) {
      errors.lines = '明細を 1 行以上入力してください';
    }
    for (const line of lines) {
      if (!line.productId) {
        errors[`line-${line.key}-product`] = '商品を選択してください';
      }
      const quantity = Number(line.quantity);
      if (!line.quantity || !Number.isInteger(quantity) || quantity < 1) {
        errors[`line-${line.key}-quantity`] = '1 以上の整数を入力してください';
      }
      if (isAdmin && line.unitPrice !== '') {
        const price = Number(line.unitPrice);
        if (!Number.isInteger(price) || price < 0) {
          errors[`line-${line.key}-unit_price`] = '0 以上の整数を入力してください';
        }
      }
    }
    return errors;
  }

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSubmitError(null);
    const errors = validate();
    setFieldErrors(errors);
    if (Object.keys(errors).length > 0) return;

    const lineInputs: SalesOrderLineInput[] = lines.map((line) => {
      const input: SalesOrderLineInput = {
        product_id: line.productId,
        quantity: Number(line.quantity),
      };
      // 単価は admin が入力したときだけ送る。空なら API が R1 で決める。
      if (isAdmin && line.unitPrice !== '') {
        input.unit_price = Number(line.unitPrice);
      }
      return input;
    });
    const input: SalesOrderInput = {
      customer_id: customerId,
      ordered_on: orderedOn,
      requested_ship_on: requestedShipOn || null,
      lines: lineInputs,
    };

    setSubmitting(true);
    try {
      await onSubmit(input);
    } catch (e: unknown) {
      setSubmitError(toErrorState(e));
    } finally {
      setSubmitting(false);
    }
  }

  if (optionsError) {
    return (
      <div className="error-block">
        <ErrorNotice error={optionsError} fieldLabels={SALES_ORDER_FIELD_LABELS} />
        <button type="button" className="secondary" onClick={() => setReloadKey((k) => k + 1)}>
          再試行
        </button>
      </div>
    );
  }

  if (customers === null || products === null) {
    return <p role="status">読み込み中…</p>;
  }

  const customerIdFieldId = `${baseId}-customer`;
  const orderedOnFieldId = `${baseId}-ordered-on`;
  const shipOnFieldId = `${baseId}-ship-on`;

  return (
    <form className="panel order-form" onSubmit={handleSubmit} noValidate>
      <div className="form-row">
        <div className="form-field">
          <label htmlFor={customerIdFieldId}>取引先</label>
          <select
            id={customerIdFieldId}
            name="customer_id"
            value={customerId}
            onChange={(e) => {
              setCustomerId(e.target.value);
              setFieldErrors((prev) => ({ ...prev, customer_id: '' }));
            }}
            aria-invalid={fieldErrors.customer_id ? true : undefined}
            aria-describedby={fieldErrors.customer_id ? `${customerIdFieldId}-error` : undefined}
          >
            <option value="">選択してください</option>
            {customers.map((c) => (
              <option key={c.id} value={c.id}>
                {c.code} {c.name}
              </option>
            ))}
          </select>
          {fieldErrors.customer_id && (
            <p id={`${customerIdFieldId}-error`} className="error field-error">
              {fieldErrors.customer_id}
            </p>
          )}
        </div>
        <div className="form-field">
          <label htmlFor={orderedOnFieldId}>受注日</label>
          <input
            id={orderedOnFieldId}
            type="date"
            name="ordered_on"
            value={orderedOn}
            onChange={(e) => {
              setOrderedOn(e.target.value);
              setFieldErrors((prev) => ({ ...prev, ordered_on: '' }));
            }}
            aria-invalid={fieldErrors.ordered_on ? true : undefined}
            aria-describedby={fieldErrors.ordered_on ? `${orderedOnFieldId}-error` : undefined}
          />
          {fieldErrors.ordered_on && (
            <p id={`${orderedOnFieldId}-error`} className="error field-error">
              {fieldErrors.ordered_on}
            </p>
          )}
        </div>
        <div className="form-field">
          <label htmlFor={shipOnFieldId}>出荷希望日(任意)</label>
          <input
            id={shipOnFieldId}
            type="date"
            name="requested_ship_on"
            value={requestedShipOn}
            onChange={(e) => setRequestedShipOn(e.target.value)}
          />
        </div>
      </div>

      <fieldset className="line-fieldset">
        <legend>明細</legend>
        {fieldErrors.lines && <p className="error field-error">{fieldErrors.lines}</p>}
        {lines.map((line, index) => {
          const productErrorId = `${baseId}-line-${line.key}-product-error`;
          const quantityErrorId = `${baseId}-line-${line.key}-quantity-error`;
          const priceErrorId = `${baseId}-line-${line.key}-unit-price-error`;
          return (
            <div className="line-row" key={line.key}>
              <div className="form-field">
                <label htmlFor={`${baseId}-line-${line.key}-product`}>
                  明細 {index + 1} の商品
                </label>
                <select
                  id={`${baseId}-line-${line.key}-product`}
                  value={line.productId}
                  onChange={(e) => {
                    updateLine(line.key, { productId: e.target.value });
                    setFieldErrors((prev) => ({ ...prev, [`line-${line.key}-product`]: '' }));
                  }}
                  aria-invalid={fieldErrors[`line-${line.key}-product`] ? true : undefined}
                  aria-describedby={
                    fieldErrors[`line-${line.key}-product`] ? productErrorId : undefined
                  }
                >
                  <option value="">選択してください</option>
                  {products.map((p) => (
                    <option key={p.id} value={p.id}>
                      {p.code} {p.name}
                    </option>
                  ))}
                </select>
                {fieldErrors[`line-${line.key}-product`] && (
                  <p id={productErrorId} className="error field-error">
                    {fieldErrors[`line-${line.key}-product`]}
                  </p>
                )}
              </div>
              <div className="form-field quantity-field">
                <label htmlFor={`${baseId}-line-${line.key}-quantity`}>
                  明細 {index + 1} の数量
                </label>
                <input
                  id={`${baseId}-line-${line.key}-quantity`}
                  type="number"
                  min={1}
                  step={1}
                  inputMode="numeric"
                  value={line.quantity}
                  onChange={(e) => {
                    updateLine(line.key, { quantity: e.target.value });
                    setFieldErrors((prev) => ({ ...prev, [`line-${line.key}-quantity`]: '' }));
                  }}
                  aria-invalid={fieldErrors[`line-${line.key}-quantity`] ? true : undefined}
                  aria-describedby={
                    fieldErrors[`line-${line.key}-quantity`] ? quantityErrorId : undefined
                  }
                />
                {fieldErrors[`line-${line.key}-quantity`] && (
                  <p id={quantityErrorId} className="error field-error">
                    {fieldErrors[`line-${line.key}-quantity`]}
                  </p>
                )}
              </div>
              {isAdmin && (
                <div className="form-field quantity-field">
                  <label htmlFor={`${baseId}-line-${line.key}-unit-price`}>
                    明細 {index + 1} の単価(任意)
                  </label>
                  <input
                    id={`${baseId}-line-${line.key}-unit-price`}
                    type="number"
                    min={0}
                    step={1}
                    inputMode="numeric"
                    value={line.unitPrice}
                    onChange={(e) => {
                      updateLine(line.key, { unitPrice: e.target.value });
                      setFieldErrors((prev) => ({
                        ...prev,
                        [`line-${line.key}-unit_price`]: '',
                      }));
                    }}
                    aria-invalid={fieldErrors[`line-${line.key}-unit_price`] ? true : undefined}
                    aria-describedby={
                      fieldErrors[`line-${line.key}-unit_price`] ? priceErrorId : undefined
                    }
                  />
                  {fieldErrors[`line-${line.key}-unit_price`] && (
                    <p id={priceErrorId} className="error field-error">
                      {fieldErrors[`line-${line.key}-unit_price`]}
                    </p>
                  )}
                </div>
              )}
              <button
                type="button"
                className="secondary"
                onClick={() => removeLine(line.key)}
                disabled={lines.length === 1}
                aria-label={`明細 ${index + 1} を削除`}
              >
                削除
              </button>
            </div>
          );
        })}
        <div className="line-actions">
          <button
            type="button"
            className="secondary"
            onClick={() => setLines((prev) => [...prev, newLine()])}
          >
            行を追加
          </button>
        </div>
      </fieldset>

      {isAdmin ? (
        <p className="estimate" aria-live="polite">
          合計の目安(税抜): {formatYen(estimate)}
          <span className="hint"> 単価を空欄にした明細は登録時に決まります。税は登録時に計算されます。</span>
        </p>
      ) : (
        <p className="hint">
          単価は登録時に決まります。合計金額は登録後の詳細画面で確認できます。
        </p>
      )}

      {submitError && (
        <ErrorNotice
          id={formErrorId}
          error={submitError}
          className="error field-error"
          fieldLabels={SALES_ORDER_FIELD_LABELS}
        />
      )}

      <div className="form-actions">
        <button
          type="submit"
          className="primary"
          disabled={submitting}
          aria-busy={submitting || undefined}
        >
          {submitting ? '送信中…' : submitLabel}
        </button>
      </div>
    </form>
  );
}
