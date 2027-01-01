import { useEffect, useId, useRef, useState, type FormEvent } from 'react';
import {
  ALL_ROLES,
  ROLE_LABELS,
  reasonLabel,
  toErrorState,
  type ErrorState,
  type Me,
  type Role,
} from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import {
  createUser,
  listUsers,
  updateUser,
  type User,
  type UserStatus,
} from './api';

const STATUS_LABELS: Record<UserStatus, string> = {
  active: '有効',
  disabled: '無効',
};

const FIELD_LABELS: Record<string, string> = {
  email: 'メールアドレス',
  display_name: '表示名',
  role: 'ロール',
};

const EMAIL_PATTERN = /^[^\s@]+@[^\s@]+\.[^\s@]+$/;

// 1 項目ぶんの誤り。サーバーの details を項目ごとにまとめたもの。
type FieldErrors = Partial<Record<'email' | 'display_name' | 'role', string>>;

// エラー状態の details を項目ごとのメッセージに分ける。
function fieldErrorsFrom(error: ErrorState): FieldErrors {
  const result: FieldErrors = {};
  for (const detail of error.details) {
    if (detail.field === 'email' || detail.field === 'display_name' || detail.field === 'role') {
      result[detail.field] = reasonLabel(detail.reason);
    }
  }
  return result;
}

// ユーザー管理ページ。admin 専用で、それ以外には権限がない旨を出す。
export function UsersPage({ me }: { me: Me }) {
  if (me.role !== 'admin') {
    return (
      <section>
        <h2 tabIndex={-1}>ユーザー管理</h2>
        <p role="alert" className="error">
          このページを表示する権限がありません
        </p>
      </section>
    );
  }
  return <UserManagement me={me} />;
}

interface InviteFormProps {
  onInvited: (user: User) => void;
}

// ユーザーの招待フォーム。成功したら一覧を再取得させる。
function InviteForm({ onInvited }: InviteFormProps) {
  const [email, setEmail] = useState('');
  const [displayName, setDisplayName] = useState('');
  const [role, setRole] = useState<Role>('sales');
  const [fieldErrors, setFieldErrors] = useState<FieldErrors>({});
  const [submitError, setSubmitError] = useState<ErrorState | null>(null);
  const [submitting, setSubmitting] = useState(false);
  const baseId = useId();
  const emailId = `${baseId}-email`;
  const displayNameId = `${baseId}-display-name`;
  const roleId = `${baseId}-role`;
  const emailErrorId = `${baseId}-email-error`;
  const displayNameErrorId = `${baseId}-display-name-error`;
  const submitErrorId = `${baseId}-submit-error`;
  const headingId = `${baseId}-heading`;

  function validate(trimmedEmail: string, trimmedName: string): FieldErrors {
    const errors: FieldErrors = {};
    if (!trimmedEmail) {
      errors.email = 'メールアドレスを入力してください';
    } else if (!EMAIL_PATTERN.test(trimmedEmail)) {
      errors.email = 'メールアドレスの形式が正しくありません';
    }
    if (!trimmedName) {
      errors.display_name = '表示名を入力してください';
    }
    return errors;
  }

  async function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSubmitError(null);
    const trimmedEmail = email.trim();
    const trimmedName = displayName.trim();
    const errors = validate(trimmedEmail, trimmedName);
    setFieldErrors(errors);
    if (errors.email || errors.display_name) return;

    setSubmitting(true);
    try {
      const user = await createUser({
        email: trimmedEmail,
        display_name: trimmedName,
        role,
      });
      setEmail('');
      setDisplayName('');
      setRole('sales');
      setFieldErrors({});
      onInvited(user);
    } catch (e: unknown) {
      const state = toErrorState(e);
      const byField = fieldErrorsFrom(state);
      setFieldErrors(byField);
      // 項目ごとに出せないエラー(already_exists など)はフォームの下に出す。
      setSubmitError(Object.keys(byField).length > 0 ? null : state);
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <section className="invite-section" aria-labelledby={headingId}>
      <h3 id={headingId}>ユーザーを招待</h3>
      <p className="hint">
        招待したメールアドレスにログイン用の案内を送ります。相手は Google アカウントでログインします。
      </p>
      <form className="invite-form" onSubmit={handleSubmit} noValidate>
        <div className="form-field">
          <label htmlFor={emailId}>メールアドレス</label>
          <input
            id={emailId}
            type="email"
            name="email"
            autoComplete="off"
            spellCheck={false}
            placeholder="user@example.com"
            value={email}
            onChange={(e) => {
              setEmail(e.target.value);
              setFieldErrors((prev) => ({ ...prev, email: undefined }));
            }}
            aria-invalid={fieldErrors.email ? true : undefined}
            aria-describedby={fieldErrors.email ? emailErrorId : undefined}
          />
          {fieldErrors.email && (
            <p id={emailErrorId} className="error field-error">
              {fieldErrors.email}
            </p>
          )}
        </div>
        <div className="form-field">
          <label htmlFor={displayNameId}>表示名</label>
          <input
            id={displayNameId}
            type="text"
            name="display_name"
            autoComplete="off"
            placeholder="山田 太郎"
            value={displayName}
            onChange={(e) => {
              setDisplayName(e.target.value);
              setFieldErrors((prev) => ({ ...prev, display_name: undefined }));
            }}
            aria-invalid={fieldErrors.display_name ? true : undefined}
            aria-describedby={fieldErrors.display_name ? displayNameErrorId : undefined}
          />
          {fieldErrors.display_name && (
            <p id={displayNameErrorId} className="error field-error">
              {fieldErrors.display_name}
            </p>
          )}
        </div>
        <div className="form-field">
          <label htmlFor={roleId}>ロール</label>
          <select
            id={roleId}
            name="role"
            value={role}
            onChange={(e) => setRole(e.target.value as Role)}
            aria-invalid={fieldErrors.role ? true : undefined}
          >
            {ALL_ROLES.map((r) => (
              <option key={r} value={r}>
                {ROLE_LABELS[r]}
              </option>
            ))}
          </select>
        </div>
        <button
          type="submit"
          className="primary"
          disabled={submitting}
          aria-busy={submitting || undefined}
        >
          {submitting ? '招待中…' : '招待する'}
        </button>
      </form>
      {submitError && (
        <ErrorNotice id={submitErrorId} error={submitError} className="error field-error" />
      )}
    </section>
  );
}

interface UserRowProps {
  user: User;
  isSelf: boolean;
  onUpdated: (user: User) => void;
  onMessage: (message: string) => void;
}

// ユーザー 1 行分。ロールの変更と状態の切り替えができる。自分自身の行は変更できない。
function UserRow({ user, isSelf, onUpdated, onMessage }: UserRowProps) {
  const [busy, setBusy] = useState<'role' | 'status' | null>(null);
  const [rowError, setRowError] = useState<ErrorState | null>(null);
  const errorId = useId();
  const nextStatus: UserStatus = user.status === 'active' ? 'disabled' : 'active';

  async function handleRoleChange(role: Role) {
    setRowError(null);
    setBusy('role');
    try {
      const updated = await updateUser(user.id, { role });
      onUpdated(updated);
      onMessage(`${user.email} のロールを「${ROLE_LABELS[role]}」に変更しました`);
    } catch (e: unknown) {
      setRowError(toErrorState(e));
    } finally {
      setBusy(null);
    }
  }

  async function handleStatusToggle() {
    setRowError(null);
    setBusy('status');
    try {
      const updated = await updateUser(user.id, { status: nextStatus });
      onUpdated(updated);
      onMessage(
        nextStatus === 'disabled'
          ? `${user.email} を無効にしました`
          : `${user.email} を有効にしました`,
      );
    } catch (e: unknown) {
      setRowError(toErrorState(e));
    } finally {
      setBusy(null);
    }
  }

  return (
    <tr>
      <td data-label="メール" className="mono">
        {user.email}
      </td>
      <td data-label="表示名">{user.display_name}</td>
      <td data-label="ロール">
        <div className="role-cell">
          <span className={`role-badge role-${user.role}`}>{ROLE_LABELS[user.role]}</span>
          <select
            aria-label={`${user.email} のロールを変更`}
            value={user.role}
            onChange={(e) => {
              void handleRoleChange(e.target.value as Role);
            }}
            disabled={isSelf || busy !== null}
            aria-busy={busy === 'role' || undefined}
            aria-invalid={rowError ? true : undefined}
            aria-describedby={rowError ? errorId : undefined}
          >
            {ALL_ROLES.map((r) => (
              <option key={r} value={r}>
                {ROLE_LABELS[r]}
              </option>
            ))}
          </select>
        </div>
      </td>
      <td data-label="状態">
        <div className="status-cell">
          <span className={`status-badge status-${user.status}`}>
            {STATUS_LABELS[user.status]}
          </span>
          <button
            type="button"
            className="secondary"
            aria-label={`${user.email} の状態を${STATUS_LABELS[nextStatus]}にする`}
            onClick={() => {
              void handleStatusToggle();
            }}
            disabled={isSelf || busy !== null}
            aria-busy={busy === 'status' || undefined}
            aria-describedby={rowError ? errorId : undefined}
          >
            {nextStatus === 'disabled' ? '無効化' : '有効化'}
          </button>
        </div>
      </td>
      <td data-label="操作" className="actions-cell">
        {isSelf && <span className="reason">自分自身は変更できません</span>}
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

// ユーザー一覧と操作。API の呼び出しと状態の更新をここでまとめる。
function UserManagement({ me }: { me: Me }) {
  const [users, setUsers] = useState<User[] | null>(null);
  const [nextCursor, setNextCursor] = useState<string | null>(null);
  const [listError, setListError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [loadingMore, setLoadingMore] = useState(false);
  const [statusMessage, setStatusMessage] = useState('');
  const headingRef = useRef<HTMLHeadingElement>(null);

  // 初回・再試行・招待の成功で先頭ページを取得し直す。
  useEffect(() => {
    let cancelled = false;
    setUsers(null);
    setListError(null);
    listUsers()
      .then((list) => {
        if (cancelled) return;
        setUsers(list.items);
        setNextCursor(list.next_cursor);
        setListError(null);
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
      const list = await listUsers({ cursor: nextCursor });
      setUsers((prev) => [...(prev ?? []), ...list.items]);
      setNextCursor(list.next_cursor);
    } catch (e: unknown) {
      setListError(toErrorState(e));
    } finally {
      setLoadingMore(false);
    }
  }

  function replaceUser(updated: User) {
    setUsers((prev) => (prev ?? []).map((u) => (u.id === updated.id ? updated : u)));
  }

  function handleInvited(user: User) {
    setStatusMessage(`${user.email} を招待しました`);
    reload();
  }

  return (
    <section aria-busy={users === null && !listError}>
      <div className="section-heading">
        <h2 ref={headingRef} tabIndex={-1}>
          ユーザー管理
        </h2>
        {users !== null && <span className="list-count">{users.length} 件</span>}
      </div>
      <p className="role-description">
        ユーザーの招待、ロールの変更、アカウントの有効化・無効化ができます。
      </p>
      <InviteForm onInvited={handleInvited} />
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
      {users === null ? (
        !listError && <p role="status">読み込み中…</p>
      ) : users.length === 0 ? (
        <div className="empty-state">
          <p>登録されているユーザーがまだいません</p>
          <p className="empty-hint">上の「ユーザーを招待」フォームからユーザーを招待できます</p>
        </div>
      ) : (
        <>
          <div className="table-wrapper">
            <table className="users-table">
              <caption className="visually-hidden">ユーザー一覧</caption>
              <thead>
                <tr>
                  <th scope="col">メール</th>
                  <th scope="col">表示名</th>
                  <th scope="col">ロール</th>
                  <th scope="col">状態</th>
                  <th scope="col">操作</th>
                </tr>
              </thead>
              <tbody>
                {users.map((user) => (
                  <UserRow
                    key={user.id}
                    user={user}
                    isSelf={user.id === me.id}
                    onUpdated={replaceUser}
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
