import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { Link } from 'react-router';
import { reasonLabel, toErrorState, type ErrorState, type Me } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import { formatYen } from '../../lib/format';
import {
  createCustomer,
  listCustomers,
  updateCustomer,
  type Customer,
  type CustomerStatus,
} from './api';

const STATUS_LABELS: Record<CustomerStatus, string> = {
  active: '有効',
  disabled: '無効',
};

const FIELD_LABELS: Record<string, string> = {
  code: 'コード',
  name: '名前',
  billing_address: '請求先住所',
  closing_day: '締め日',
  payment_terms_days: '支払サイト日数',
  credit_limit: '与信限度額',
  status: '状態',
};

type FieldName =
  | 'code'
  | 'name'
  | 'billing_address'
  | 'closing_day'
  | 'payment_terms_days'
  | 'credit_limit';

type FieldErrors = Partial<Record<FieldName, string>>;

const FIELD_NAMES: FieldName[] = [
  'code',
  'name',
  'billing_address',
  'closing_day',
  'payment_terms_days',
  'credit_limit',
];

// エラー状態の details を項目ごとのメッセージに分ける。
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

// 整数の入力を確かめる。空・数でない・負の数は誤り。
function parseNonNegativeInt(value: string): number | null {
  if (!/^\d+$/.test(value.trim())) return null;
  return Number(value.trim());
}

interface CustomerFormProps {
  onCreated: (customer: Customer) => void;
}

// 取引先の新規登録フォーム。admin・sales のみ表示する。
function CustomerCreateForm({ onCreated }: CustomerFormProps) {
  const [code, setCode] = useState('');
  const [name, setName] = useState('');
  const [billingAddress, setBillingAddress] = useState('');
  const [closingDay, setClosingDay] = useState('20');
  const [paymentTermsDays, setPaymentTermsDays] = useState('30');
  const [creditLimit, setCreditLimit] = useState('0');
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({});
  const [submitError, setSubmitError] = useState<ErrorState | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const baseId = useId();
  const headingId = `${baseId}-heading`;
  const submitErrorId = `${baseId}-submit-error`;

  function clearFieldError(field: FieldName) {
    setFieldErrors((prev) => ({ ...prev, [field]: undefined }));
  }

  function validate(): { errors: FieldErrors; values?: Record<FieldName, number | string> } {
    const errors: FieldErrors = {};
    const trimmedCode = code.trim();
    const trimmedName = name.trim();
    const trimmedAddress = billingAddress.trim();
    if (!trimmedCode) errors.code = 'コードを入力してください';
    if (!trimmedName) errors.name = '名前を入力してください';
    if (!trimmedAddress) errors.billing_address = '請求先住所を入力してください';

    const closing = parseNonNegativeInt(closingDay);
    if (closing === null) {
      errors.closing_day = '1〜31 の整数を入力してください';
    } else if (closing < 1 || closing > 31) {
      errors.closing_day = '1〜31 の整数を入力してください';
    }

    const terms = parseNonNegativeInt(paymentTermsDays);
    if (terms === null) {
      errors.payment_terms_days = '0 以上の整数を入力してください';
    }

    const limit = parseNonNegativeInt(creditLimit);
    if (limit === null) {
      errors.credit_limit = '0 以上の整数を入力してください';
    }

    if (Object.keys(errors).length > 0 || closing === null || terms === null || limit === null) {
      return { errors };
    }
    return {
      errors,
      values: {
        code: trimmedCode,
        name: trimmedName,
        billing_address: trimmedAddress,
        closing_day: closing,
        payment_terms_days: terms,
        credit_limit: limit,
      },
    };
  }

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSubmitError(null);
    const { errors, values } = validate();
    setFieldErrors(errors);
    if (!values) return;

    setSubmitting(true);
    try {
      const created = await createCustomer({
        code: values.code as string,
        name: values.name as string,
        billing_address: values.billing_address as string,
        closing_day: values.closing_day as number,
        payment_terms_days: values.payment_terms_days as number,
        credit_limit: values.credit_limit as number,
      });
      setCode('');
      setName('');
      setBillingAddress('');
      setClosingDay('20');
      setPaymentTermsDays('30');
      setCreditLimit('0');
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
    <section className="invite-section" aria-labelledby={headingId}>
      <h3 id={headingId}>取引先を登録</h3>
      <p className="hint">取引先の基本情報を登録します。取引先別単価は登録後の詳細画面で設定できます。</p>
      <form className="invite-form" onSubmit={handleSubmit} noValidate>
        <div className="form-field">
          <label htmlFor={`${baseId}-code`}>コード</label>
          <input
            id={`${baseId}-code`}
            type="text"
            name="code"
            autoComplete="off"
            placeholder="C0001"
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
            placeholder="株式会社サンプル"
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
            placeholder="東京都千代田区 1-1-1"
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
          {submitting ? '登録中…' : '登録する'}
        </button>
      </form>
      {submitError && (
        <ErrorNotice id={submitErrorId} error={submitError} className="error field-error" />
      )}
    </section>
  );
}

interface CustomerRowProps {
  customer: Customer;
  canEdit: boolean;
  onUpdated: (customer: Customer) => void;
  onMessage: (message: string) => void;
}

// 取引先 1 行分。admin・sales は状態を切り替えられる。
function CustomerRow({ customer, canEdit, onUpdated, onMessage }: CustomerRowProps) {
  const [busy, setBusy] = useState(false);
  const [rowError, setRowError] = useState<ErrorState | null>(null);
  const errorId = useId();
  const nextStatus: CustomerStatus = customer.status === 'active' ? 'disabled' : 'active';

  async function handleStatusToggle() {
    setRowError(null);
    setBusy(true);
    try {
      const updated = await updateCustomer(customer.id, { status: nextStatus });
      onUpdated(updated);
      onMessage(
        nextStatus === 'disabled'
          ? `${customer.code} ${customer.name} を無効にしました`
          : `${customer.code} ${customer.name} を有効にしました`,
      );
    } catch (e: unknown) {
      setRowError(toErrorState(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <tr>
      <td data-label="コード" className="mono">
        {customer.code}
      </td>
      <td data-label="名前">
        <Link to={`/customers/${encodeURIComponent(customer.id)}`}>{customer.name}</Link>
      </td>
      <td data-label="与信限度額">{formatYen(customer.credit_limit)}</td>
      <td data-label="締め日">毎月 {customer.closing_day} 日</td>
      <td data-label="状態">
        {canEdit ? (
          <div className="status-cell">
            <span className={`status-badge status-${customer.status}`}>
              {STATUS_LABELS[customer.status]}
            </span>
            <button
              type="button"
              className="secondary"
              aria-label={`${customer.code} の状態を${STATUS_LABELS[nextStatus]}にする`}
              onClick={() => {
                void handleStatusToggle();
              }}
              disabled={busy}
              aria-busy={busy || undefined}
              aria-describedby={rowError ? errorId : undefined}
            >
              {nextStatus === 'disabled' ? '無効化' : '有効化'}
            </button>
          </div>
        ) : (
          <span className={`status-badge status-${customer.status}`}>
            {STATUS_LABELS[customer.status]}
          </span>
        )}
      </td>
      <td data-label="操作" className="actions-cell">
        <Link to={`/customers/${encodeURIComponent(customer.id)}`}>詳細</Link>
        {rowError && (
          <ErrorNotice
            id={errorId}
            error={rowError}
            className="error field-error"
            fieldLabels={FIELD_LABELS}
          />
        )}
      </td>
    </tr>
  );
}

// 取引先一覧ページ。全ロールが閲覧でき、admin・sales だけ登録と状態変更ができる。
export function CustomersPage({ me }: { me: Me }) {
  const canEdit = me.role === 'admin' || me.role === 'sales';
  const [customers, setCustomers] = useState<Customer[] | null>(null);
  const [nextCursor, setNextCursor] = useState<string | null>(null);
  const [listError, setListError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [loadingMore, setLoadingMore] = useState(false);
  const [statusMessage, setStatusMessage] = useState('');
  const headingRef = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    let cancelled = false;
    setCustomers(null);
    setListError(null);
    listCustomers()
      .then((list) => {
        if (cancelled) return;
        setCustomers(list.items);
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
      const list = await listCustomers({ cursor: nextCursor });
      setCustomers((prev) => [...(prev ?? []), ...list.items]);
      setNextCursor(list.next_cursor);
    } catch (e: unknown) {
      setListError(toErrorState(e));
    } finally {
      setLoadingMore(false);
    }
  }

  function replaceCustomer(updated: Customer) {
    setCustomers((prev) => (prev ?? []).map((c) => (c.id === updated.id ? updated : c)));
  }

  function handleCreated(customer: Customer) {
    setStatusMessage(`${customer.code} ${customer.name} を登録しました`);
    reload();
  }

  return (
    <section aria-busy={customers === null && !listError}>
      <div className="section-heading">
        <h2 ref={headingRef} tabIndex={-1}>
          取引先
        </h2>
        {customers !== null && <span className="list-count">{customers.length} 件</span>}
      </div>
      <p className="role-description">
        取引先の一覧です。与信限度額・締め日・状態を確認できます。
      </p>
      {canEdit && <CustomerCreateForm onCreated={handleCreated} />}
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
      {customers === null ? (
        !listError && <p role="status">読み込み中…</p>
      ) : customers.length === 0 ? (
        <div className="empty-state">
          <p>登録されている取引先がまだありません</p>
          <p className="empty-hint">
            {canEdit
              ? '上の「取引先を登録」フォームから取引先を登録できます'
              : '管理者または営業が登録すると、ここに表示されます'}
          </p>
        </div>
      ) : (
        <>
          <div className="table-wrapper">
            <table>
              <caption className="visually-hidden">取引先一覧</caption>
              <thead>
                <tr>
                  <th scope="col">コード</th>
                  <th scope="col">名前</th>
                  <th scope="col">与信限度額</th>
                  <th scope="col">締め日</th>
                  <th scope="col">状態</th>
                  <th scope="col">操作</th>
                </tr>
              </thead>
              <tbody>
                {customers.map((customer) => (
                  <CustomerRow
                    key={customer.id}
                    customer={customer}
                    canEdit={canEdit}
                    onUpdated={replaceCustomer}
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
