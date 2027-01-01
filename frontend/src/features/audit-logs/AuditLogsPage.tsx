import { useEffect, useId, useState } from 'react';
import { useSearchParams } from 'react-router';
import { toErrorState, type ErrorState, type Me } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import { formatDateTime } from '../../lib/format';
import {
  ENTITY_TYPE_LABELS,
  ENTITY_TYPE_OPTIONS,
  listAuditLogs,
  type AuditLog,
} from './api';

// 変更前後を JSON に整形する。値が無いときは null のまま扱う。
function formatJson(value: unknown): string {
  if (value === null || value === undefined) return '';
  try {
    return JSON.stringify(value, null, 2);
  } catch {
    return String(value);
  }
}

// 監査ログ。admin 専用。
export function AuditLogsPage({ me }: { me: Me }) {
  if (me.role !== 'admin') {
    return (
      <section>
        <h2 tabIndex={-1}>監査ログ</h2>
        <p role="alert" className="error">
          このページを表示する権限がありません
        </p>
      </section>
    );
  }
  return <AuditLogList />;
}

function AuditLogList() {
  const [searchParams, setSearchParams] = useSearchParams();
  const entityType = searchParams.get('entity_type') ?? '';
  const entityId = searchParams.get('entity_id') ?? '';
  const from = searchParams.get('from') ?? '';
  const to = searchParams.get('to') ?? '';

  const [logs, setLogs] = useState<AuditLog[] | null>(null);
  const [nextCursor, setNextCursor] = useState<string | null>(null);
  const [listError, setListError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [loadingMore, setLoadingMore] = useState(false);
  const baseId = useId();

  useEffect(() => {
    let cancelled = false;
    setLogs(null);
    setListError(null);
    listAuditLogs({
      entity_type: entityType || undefined,
      entity_id: entityId || undefined,
      from: from || undefined,
      to: to || undefined,
      limit: 20,
    })
      .then((list) => {
        if (cancelled) return;
        setLogs(list.items);
        setNextCursor(list.next_cursor);
      })
      .catch((e: unknown) => {
        if (cancelled) return;
        setListError(toErrorState(e));
      });
    return () => {
      cancelled = true;
    };
  }, [entityType, entityId, from, to, reloadKey]);

  function updateFilter(key: string, value: string) {
    const next = new URLSearchParams(searchParams);
    if (value) {
      next.set(key, value);
    } else {
      next.delete(key);
    }
    setSearchParams(next, { replace: true });
  }

  async function loadMore() {
    if (!nextCursor || loadingMore) return;
    setLoadingMore(true);
    try {
      const list = await listAuditLogs({
        entity_type: entityType || undefined,
        entity_id: entityId || undefined,
        from: from || undefined,
        to: to || undefined,
        limit: 20,
        cursor: nextCursor,
      });
      setLogs((prev) => [...(prev ?? []), ...list.items]);
      setNextCursor(list.next_cursor);
    } catch (e: unknown) {
      setListError(toErrorState(e));
    } finally {
      setLoadingMore(false);
    }
  }

  const hasFilter = Boolean(entityType || entityId || from || to);

  return (
    <section aria-busy={logs === null && !listError}>
      <div className="section-heading">
        <h2 tabIndex={-1}>監査ログ</h2>
        {logs !== null && <span className="list-count">{logs.length} 件</span>}
      </div>

      <div className="filter-panel invite-section">
        <div className="filter-row">
          <div className="form-field">
            <label htmlFor={`${baseId}-entity-type`}>対象の種類</label>
            <select
              id={`${baseId}-entity-type`}
              value={entityType}
              onChange={(e) => updateFilter('entity_type', e.target.value)}
            >
              <option value="">すべて</option>
              {ENTITY_TYPE_OPTIONS.map((t) => (
                <option key={t} value={t}>
                  {ENTITY_TYPE_LABELS[t]}
                </option>
              ))}
            </select>
          </div>
          <div className="form-field">
            <label htmlFor={`${baseId}-entity-id`}>対象 ID</label>
            <input
              id={`${baseId}-entity-id`}
              type="text"
              value={entityId}
              onChange={(e) => updateFilter('entity_id', e.target.value.trim())}
            />
          </div>
          <div className="form-field">
            <label htmlFor={`${baseId}-from`}>期間(開始日)</label>
            <input
              id={`${baseId}-from`}
              type="date"
              value={from}
              onChange={(e) => updateFilter('from', e.target.value)}
            />
          </div>
          <div className="form-field">
            <label htmlFor={`${baseId}-to`}>期間(終了日)</label>
            <input
              id={`${baseId}-to`}
              type="date"
              value={to}
              onChange={(e) => updateFilter('to', e.target.value)}
            />
          </div>
        </div>
        {hasFilter && (
          <button
            type="button"
            className="secondary"
            onClick={() => setSearchParams(new URLSearchParams(), { replace: true })}
          >
            絞り込みを解除
          </button>
        )}
      </div>

      {listError && (
        <div className="error-block">
          <ErrorNotice error={listError} />
          <button type="button" className="secondary" onClick={() => setReloadKey((k) => k + 1)}>
            再試行
          </button>
        </div>
      )}
      {logs === null ? (
        !listError && <p role="status">読み込み中…</p>
      ) : logs.length === 0 ? (
        <div className="empty-state">
          <p>{hasFilter ? '条件に合う監査ログがありません' : '監査ログがまだありません'}</p>
          <p className="empty-hint">
            {hasFilter
              ? '絞り込みの条件を変えるか、解除してください'
              : '操作を行うと、ここに履歴が残ります'}
          </p>
        </div>
      ) : (
        <>
          <div className="table-wrapper">
            <table>
              <caption className="visually-hidden">監査ログ一覧</caption>
              <thead>
                <tr>
                  <th scope="col">日時</th>
                  <th scope="col">操作者</th>
                  <th scope="col">操作</th>
                  <th scope="col">対象の種類</th>
                  <th scope="col">対象 ID</th>
                  <th scope="col">変更前後</th>
                </tr>
              </thead>
              <tbody>
                {logs.map((log) => {
                  const before = formatJson(log.before);
                  const after = formatJson(log.after);
                  return (
                    <tr key={log.id}>
                      <td data-label="日時">{formatDateTime(log.created_at)}</td>
                      <td data-label="操作者" className="mono">
                        {log.actor_user_id || 'システム'}
                      </td>
                      <td data-label="操作" className="mono">
                        {log.action}
                      </td>
                      <td data-label="対象の種類">
                        {ENTITY_TYPE_LABELS[log.entity_type] ?? log.entity_type}
                      </td>
                      <td data-label="対象 ID" className="mono">
                        {log.entity_id}
                      </td>
                      <td data-label="変更前後">
                        {before === '' && after === '' ? (
                          '—'
                        ) : (
                          <details>
                            <summary>変更前後を開く</summary>
                            {before !== '' && (
                              <>
                                <p>変更前</p>
                                <pre>{before}</pre>
                              </>
                            )}
                            {after !== '' && (
                              <>
                                <p>変更後</p>
                                <pre>{after}</pre>
                              </>
                            )}
                          </details>
                        )}
                      </td>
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
