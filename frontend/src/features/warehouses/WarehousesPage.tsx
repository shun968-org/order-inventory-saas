import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import { reasonLabel, toErrorState, type ErrorState, type Me } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import {
  createWarehouse,
  listWarehouses,
  updateWarehouse,
  type Warehouse,
  type WarehouseStatus,
} from './api';

const STATUS_LABELS: Record<WarehouseStatus, string> = {
  active: '有効',
  disabled: '無効',
};

const FIELD_LABELS: Record<string, string> = {
  code: 'コード',
  name: '名前',
  status: '状態',
};

type FieldName = 'code' | 'name' | 'status';

type FieldErrors = Partial<Record<FieldName, string>>;

const FIELD_NAMES: FieldName[] = ['code', 'name', 'status'];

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

// 倉庫の新規登録フォーム。admin のみ表示する。
function WarehouseCreateForm({ onCreated }: { onCreated: (warehouse: Warehouse) => void }) {
  const [code, setCode] = useState('');
  const [name, setName] = useState('');
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({});
  const [submitError, setSubmitError] = useState<ErrorState | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const baseId = useId();

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSubmitError(null);
    const errors: FieldErrors = {};
    const trimmedCode = code.trim();
    const trimmedName = name.trim();
    if (!trimmedCode) errors.code = 'コードを入力してください';
    if (!trimmedName) errors.name = '名前を入力してください';
    setFieldErrors(errors);
    if (Object.keys(errors).length > 0) return;

    setSubmitting(true);
    try {
      const created = await createWarehouse({ code: trimmedCode, name: trimmedName });
      setCode('');
      setName('');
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
      <h3 id={`${baseId}-heading`}>倉庫を登録</h3>
      <p className="hint">倉庫のコードと名前を登録します。</p>
      <form className="invite-form" onSubmit={handleSubmit} noValidate>
        <div className="form-field">
          <label htmlFor={`${baseId}-code`}>コード</label>
          <input
            id={`${baseId}-code`}
            type="text"
            name="code"
            autoComplete="off"
            placeholder="W0001"
            value={code}
            onChange={(e) => {
              setCode(e.target.value);
              setFieldErrors((prev) => ({ ...prev, code: undefined }));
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
            placeholder="東京倉庫"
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

interface WarehouseRowProps {
  warehouse: Warehouse;
  canEdit: boolean;
  onUpdated: (warehouse: Warehouse) => void;
  onMessage: (message: string) => void;
}

// 倉庫 1 行分。admin は名前と状態を変更できる。
function WarehouseRow({ warehouse, canEdit, onUpdated, onMessage }: WarehouseRowProps) {
  const [editing, setEditing] = useState(false);
  const [name, setName] = useState(warehouse.name);
  const [status, setStatus] = useState<WarehouseStatus>(warehouse.status);
  const [nameError, setNameError] = useState<string | undefined>(undefined);
  const [rowError, setRowError] = useState<ErrorState | null>(null);
  const [saving, setSaving] = useState(false);
  const baseId = useId();

  function startEditing() {
    setName(warehouse.name);
    setStatus(warehouse.status);
    setNameError(undefined);
    setRowError(null);
    setEditing(true);
  }

  async function handleSave() {
    setRowError(null);
    const trimmedName = name.trim();
    if (!trimmedName) {
      setNameError('名前を入力してください');
      return;
    }
    setNameError(undefined);
    setSaving(true);
    try {
      const updated = await updateWarehouse(warehouse.id, { name: trimmedName, status });
      onUpdated(updated);
      onMessage(`${updated.code} ${updated.name} を更新しました`);
      setEditing(false);
    } catch (e: unknown) {
      const state = toErrorState(e);
      const byField = fieldErrorsFrom(state);
      if (byField.name) setNameError(byField.name);
      if (byField.status) setNameError(byField.status);
      setRowError(Object.keys(byField).length > 0 ? null : state);
    } finally {
      setSaving(false);
    }
  }

  if (editing) {
    return (
      <tr>
        <td data-label="コード" className="mono">
          {warehouse.code}
        </td>
        <td data-label="名前">
          <input
            type="text"
            aria-label={`${warehouse.code} の名前`}
            value={name}
            onChange={(e) => {
              setName(e.target.value);
              setNameError(undefined);
            }}
            aria-invalid={nameError ? true : undefined}
            aria-describedby={nameError ? `${baseId}-name-error` : undefined}
          />
          {nameError && (
            <p id={`${baseId}-name-error`} className="error field-error">
              {nameError}
            </p>
          )}
        </td>
        <td data-label="状態">
          <select
            aria-label={`${warehouse.code} の状態`}
            value={status}
            onChange={(e) => setStatus(e.target.value as WarehouseStatus)}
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
        {warehouse.code}
      </td>
      <td data-label="名前">{warehouse.name}</td>
      <td data-label="状態">
        <span className={`status-badge status-${warehouse.status}`}>
          {STATUS_LABELS[warehouse.status]}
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

// 倉庫一覧ページ。全ロールが閲覧でき、admin だけ登録と編集ができる。
export function WarehousesPage({ me }: { me: Me }) {
  const canEdit = me.role === 'admin';
  const [warehouses, setWarehouses] = useState<Warehouse[] | null>(null);
  const [nextCursor, setNextCursor] = useState<string | null>(null);
  const [listError, setListError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [loadingMore, setLoadingMore] = useState(false);
  const [statusMessage, setStatusMessage] = useState('');
  const headingRef = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    let cancelled = false;
    setWarehouses(null);
    setListError(null);
    listWarehouses()
      .then((list) => {
        if (cancelled) return;
        setWarehouses(list.items);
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
      const list = await listWarehouses({ cursor: nextCursor });
      setWarehouses((prev) => [...(prev ?? []), ...list.items]);
      setNextCursor(list.next_cursor);
    } catch (e: unknown) {
      setListError(toErrorState(e));
    } finally {
      setLoadingMore(false);
    }
  }

  function replaceWarehouse(updated: Warehouse) {
    setWarehouses((prev) => (prev ?? []).map((w) => (w.id === updated.id ? updated : w)));
  }

  function handleCreated(warehouse: Warehouse) {
    setStatusMessage(`${warehouse.code} ${warehouse.name} を登録しました`);
    reload();
  }

  return (
    <section aria-busy={warehouses === null && !listError}>
      <div className="section-heading">
        <h2 ref={headingRef} tabIndex={-1}>
          倉庫
        </h2>
        {warehouses !== null && <span className="list-count">{warehouses.length} 件</span>}
      </div>
      <p className="role-description">倉庫の一覧です。状態を確認できます。</p>
      {canEdit && <WarehouseCreateForm onCreated={handleCreated} />}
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
      {warehouses === null ? (
        !listError && <p role="status">読み込み中…</p>
      ) : warehouses.length === 0 ? (
        <div className="empty-state">
          <p>登録されている倉庫がまだありません</p>
          <p className="empty-hint">
            {canEdit
              ? '上の「倉庫を登録」フォームから倉庫を登録できます'
              : '管理者が登録すると、ここに表示されます'}
          </p>
        </div>
      ) : (
        <>
          <div className="table-wrapper">
            <table>
              <caption className="visually-hidden">倉庫一覧</caption>
              <thead>
                <tr>
                  <th scope="col">コード</th>
                  <th scope="col">名前</th>
                  <th scope="col">状態</th>
                  <th scope="col">操作</th>
                </tr>
              </thead>
              <tbody>
                {warehouses.map((warehouse) => (
                  <WarehouseRow
                    key={warehouse.id}
                    warehouse={warehouse}
                    canEdit={canEdit}
                    onUpdated={replaceWarehouse}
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
