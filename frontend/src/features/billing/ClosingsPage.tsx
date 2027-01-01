import { useEffect, useId, useState, type FormEvent } from 'react';
import { Link } from 'react-router';
import { toErrorState, type ErrorState, type Me } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import { formatDateTime, formatYen, todayIso } from '../../lib/format';
import { createClosing, listClosings, type Closing } from './api';
import { INVOICE_FIELD_LABELS } from './labels';

// 先月の 1 日と末日を YYYY-MM-DD で返す。締めの期間の既定値に使う。
function lastMonthRange(): { start: string; end: string } {
  const [y, m] = todayIso().split('-').map(Number);
  const first = new Date(y, m - 2, 1);
  const last = new Date(y, m - 1, 0);
  const fmt = (d: Date) =>
    `${String(d.getFullYear()).padStart(4, '0')}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`;
  return { start: fmt(first), end: fmt(last) };
}

// 月次締め。admin 専用。
export function ClosingsPage({ me }: { me: Me }) {
  if (me.role !== 'admin') {
    return (
      <section>
        <h2 tabIndex={-1}>月次締め</h2>
        <p role="alert" className="error">
          このページを表示する権限がありません
        </p>
      </section>
    );
  }
  return <ClosingManagement />;
}

function ClosingManagement() {
  const defaultRange = lastMonthRange();
  const [periodStart, setPeriodStart] = useState(defaultRange.start);
  const [periodEnd, setPeriodEnd] = useState(defaultRange.end);
  const [confirming, setConfirming] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [submitError, setSubmitError] = useState<ErrorState | null>(null);
  const [statusMessage, setStatusMessage] = useState('');

  const [closings, setClosings] = useState<Closing[] | null>(null);
  const [nextCursor, setNextCursor] = useState<string | null>(null);
  const [listError, setListError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [loadingMore, setLoadingMore] = useState(false);
  const baseId = useId();
  const dialogTitleId = `${baseId}-dialog-title`;

  useEffect(() => {
    let cancelled = false;
    setClosings(null);
    setListError(null);
    listClosings({ limit: 20 })
      .then((list) => {
        if (cancelled) return;
        setClosings(list.items);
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

  async function loadMore() {
    if (!nextCursor || loadingMore) return;
    setLoadingMore(true);
    try {
      const list = await listClosings({ limit: 20, cursor: nextCursor });
      setClosings((prev) => [...(prev ?? []), ...list.items]);
      setNextCursor(list.next_cursor);
    } catch (e: unknown) {
      setListError(toErrorState(e));
    } finally {
      setLoadingMore(false);
    }
  }

  function handleSubmit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    setSubmitError(null);
    setStatusMessage('');
    setConfirming(true);
  }

  async function handleExecute() {
    setSubmitting(true);
    setSubmitError(null);
    try {
      const closing = await createClosing({
        period_start: periodStart,
        period_end: periodEnd,
      });
      const invoices = closing.invoices ?? [];
      const total = invoices.reduce((sum, inv) => sum + inv.total, 0);
      setConfirming(false);
      setStatusMessage(
        `${closing.period_start} 〜 ${closing.period_end} の締めを実行しました。請求 ${invoices.length} 件（合計 ${formatYen(total)}）を作成しました`,
      );
      setReloadKey((k) => k + 1);
    } catch (e: unknown) {
      setConfirming(false);
      setSubmitError(toErrorState(e));
    } finally {
      setSubmitting(false);
    }
  }

  return (
    <section>
      <div className="section-heading">
        <h2 tabIndex={-1}>月次締め</h2>
        {closings !== null && <span className="list-count">{closings.length} 件</span>}
      </div>
      <p className="role-description">
        対象期間に出荷済みの出荷を取引先ごとに集計して請求を作成します。
      </p>

      <section className="panel invite-section" aria-labelledby={`${baseId}-execute`}>
        <h3 id={`${baseId}-execute`}>締めを実行</h3>
        <form className="invite-form" onSubmit={handleSubmit}>
          <div className="form-row">
            <div className="form-field">
              <label htmlFor={`${baseId}-start`}>期間(開始日)</label>
              <input
                id={`${baseId}-start`}
                type="date"
                value={periodStart}
                onChange={(e) => setPeriodStart(e.target.value)}
              />
            </div>
            <div className="form-field">
              <label htmlFor={`${baseId}-end`}>期間(終了日)</label>
              <input
                id={`${baseId}-end`}
                type="date"
                value={periodEnd}
                onChange={(e) => setPeriodEnd(e.target.value)}
              />
            </div>
          </div>
          <div className="form-actions">
            <button
              type="submit"
              className="primary"
              disabled={submitting || !periodStart || !periodEnd}
            >
              締めを実行
            </button>
          </div>
        </form>
      </section>

      {statusMessage && (
        <p role="status" aria-live="polite" className="status-message">
          {statusMessage}
        </p>
      )}
      {submitError && (
        <div className="error-block">
          <ErrorNotice error={submitError} fieldLabels={INVOICE_FIELD_LABELS} />
        </div>
      )}

      {confirming && (
        <div
          role="dialog"
          aria-modal="true"
          aria-labelledby={dialogTitleId}
          className="confirm-dialog invite-section"
        >
          <h3 id={dialogTitleId}>この期間で締めを実行しますか</h3>
          <p>
            {periodStart} 〜 {periodEnd} の出荷を集計して請求を作成します。実行後はこの期間の受注・出荷を変更できません。
          </p>
          <div className="error-actions">
            <button
              type="button"
              className="secondary"
              onClick={() => setConfirming(false)}
              disabled={submitting}
            >
              やめる
            </button>
            <button
              type="button"
              className="primary"
              onClick={() => {
                void handleExecute();
              }}
              disabled={submitting}
              aria-busy={submitting || undefined}
            >
              {submitting ? '実行中…' : '実行する'}
            </button>
          </div>
        </div>
      )}

      <section aria-labelledby={`${baseId}-history`}>
        <h3 id={`${baseId}-history`}>締めの履歴</h3>
        {listError && (
          <div className="error-block">
            <ErrorNotice error={listError} fieldLabels={INVOICE_FIELD_LABELS} />
            <button
              type="button"
              className="secondary"
              onClick={() => setReloadKey((k) => k + 1)}
            >
              再試行
            </button>
          </div>
        )}
        {closings === null ? (
          !listError && <p role="status">読み込み中…</p>
        ) : closings.length === 0 ? (
          <div className="empty-state">
            <p>締めの履歴がまだありません</p>
            <p className="empty-hint">上のフォームから月次締めを実行できます</p>
          </div>
        ) : (
          <>
            <div className="table-wrapper">
              <table>
                <caption className="visually-hidden">締めの履歴</caption>
                <thead>
                  <tr>
                    <th scope="col">期間</th>
                    <th scope="col">実行日時</th>
                    <th scope="col">作成された請求</th>
                    <th scope="col">詳細</th>
                  </tr>
                </thead>
                <tbody>
                  {closings.map((closing) => (
                    <ClosingRow key={closing.id} closing={closing} />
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
    </section>
  );
}

function ClosingRow({ closing }: { closing: Closing }) {
  const invoices = closing.invoices ?? [];
  const total = invoices.reduce((sum, inv) => sum + inv.total, 0);
  const periodMonth = closing.period_end.slice(0, 7);

  return (
    <>
      <tr>
        <td data-label="期間">
          {closing.period_start} 〜 {closing.period_end}
        </td>
        <td data-label="実行日時">{formatDateTime(closing.executed_at)}</td>
        <td data-label="作成された請求">
          <Link to={`/invoices?period=${encodeURIComponent(periodMonth)}`}>
            請求 {invoices.length} 件（合計 {formatYen(total)}）
          </Link>
        </td>
        <td data-label="詳細">
          <details>
            <summary>請求の内訳を開く</summary>
            {invoices.length === 0 ? (
              <p>作成された請求はありません</p>
            ) : (
              <ul>
                {invoices.map((invoice) => (
                  <li key={invoice.id}>
                    <Link to={`/invoices/${invoice.id}`}>{invoice.invoice_no}</Link>{' '}
                    {invoice.customer_name} {formatYen(invoice.total)}
                  </li>
                ))}
              </ul>
            )}
          </details>
        </td>
      </tr>
    </>
  );
}
