import { useId, useState, type FormEvent } from 'react';
import { Link } from 'react-router';
import { reasonLabel, toErrorState, type ErrorState, type Me } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import { importSalesOrders, type ImportResult } from './api';
import {
  IMPORT_FIELD_LABELS,
  SALES_ORDER_FIELD_LABELS,
  importFieldLabel,
} from './labels';

// 発注 CSV 取り込み。admin・sales だけが使える。
export function SalesOrderImportPage({ me }: { me: Me }) {
  if (me.role !== 'admin' && me.role !== 'sales') {
    return (
      <section>
        <h2 tabIndex={-1}>発注 CSV 取り込み</h2>
        <p role="alert" className="error">
          このページを表示する権限がありません
        </p>
      </section>
    );
  }
  return <SalesOrderImport />;
}

function SalesOrderImport() {
  const fileId = useId();
  const [file, setFile] = useState<File | null>(null);
  const [busy, setBusy] = useState(false);
  const [result, setResult] = useState<ImportResult | null>(null);
  const [error, setError] = useState<ErrorState | null>(null);

  async function handleSubmit(event: FormEvent) {
    event.preventDefault();
    if (!file || busy) return;
    setBusy(true);
    setResult(null);
    setError(null);
    try {
      const imported = await importSalesOrders(file);
      setResult(imported);
    } catch (e: unknown) {
      setError(toErrorState(e));
    } finally {
      setBusy(false);
    }
  }

  return (
    <section>
      <h2 tabIndex={-1}>発注 CSV 取り込み</h2>
      <p className="lead">
        <Link to="/sales-orders">受注一覧へ戻る</Link>
      </p>

      <div className="panel invite-section">
        <h3>CSV の形式</h3>
        <ul className="hint">
          <li>
            文字コードは UTF-8、1 行目のヘッダーは{' '}
            <code>customer_code,ordered_on,requested_ship_on,product_code,quantity</code>{' '}
            です。
          </li>
          <li>
            <code>requested_ship_on</code>(出荷希望日)は空にできます。それ以外の列は必須です。
          </li>
          <li>
            同じ <code>customer_code</code>・<code>ordered_on</code>・
            <code>requested_ship_on</code> の行は 1 つの受注にまとまります(行が連続していなくても
            かまいません)。
          </li>
          <li>
            誤りがある行が 1 行でもあると、1 件も登録されません。行番号はヘッダーを 1 行目として
            数えます。
          </li>
          <li>取り込んだ受注は下書きになります。確認は受注詳細の画面から行います。</li>
        </ul>
      </div>

      <form className="panel invite-section" onSubmit={(e) => void handleSubmit(e)}>
        <div className="form-field">
          <label htmlFor={fileId}>発注 CSV ファイル</label>
          <input
            id={fileId}
            type="file"
            accept=".csv,text/csv"
            onChange={(e) => {
              setFile(e.target.files?.[0] ?? null);
              setResult(null);
              setError(null);
            }}
          />
        </div>
        <div className="form-actions">
          <button
            type="submit"
            className="primary"
            disabled={!file || busy}
            aria-busy={busy || undefined}
          >
            {busy ? '取り込み中…' : '取り込む'}
          </button>
        </div>
      </form>

      {error && (
        <div className="error-block">
          <ErrorNotice
            error={error}
            fieldLabels={{ ...SALES_ORDER_FIELD_LABELS, ...IMPORT_FIELD_LABELS }}
          />
        </div>
      )}

      {result && result.errors.length === 0 && (
        <div role="status" className="status-message">
          <p>{result.imported} 件の受注を取り込みました</p>
          {result.imported === 0 && <p className="hint">登録された受注はありません。</p>}
          <p>
            <Link to="/sales-orders">受注一覧を見る</Link>
          </p>
        </div>
      )}

      {result && result.errors.length > 0 && (
        <div role="alert" className="error-block">
          <p className="error-message">CSV に誤りがあるため、受注は登録されませんでした</p>
          <div className="table-wrapper">
            <table>
              <caption className="visually-hidden">取り込みエラー</caption>
              <thead>
                <tr>
                  <th scope="col">行</th>
                  <th scope="col">項目</th>
                  <th scope="col">理由</th>
                </tr>
              </thead>
              <tbody>
                {result.errors.map((item, index) => (
                  <tr key={`${item.row}-${item.field}-${index}`}>
                    <td data-label="行">{item.row}</td>
                    <td data-label="項目">{importFieldLabel(item.field)}</td>
                    <td data-label="理由">{reasonLabel(item.reason)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </section>
  );
}
