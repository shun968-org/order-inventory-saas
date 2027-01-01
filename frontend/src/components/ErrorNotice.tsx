import { reasonLabel, type ErrorState } from '../api/client';

interface ErrorNoticeProps {
  error: ErrorState;
  id?: string;
  className?: string;
  // field 名を日本語の項目名に直す対応表。ない項目は field 名をそのまま出す。
  fieldLabels?: Record<string, string>;
}

// エラーの表示。message に加えて、API が返した details の項目ごとの理由も出す。
export function ErrorNotice({
  error,
  id,
  className = 'error',
  fieldLabels,
}: ErrorNoticeProps) {
  return (
    <div id={id} role="alert" className={className}>
      <p className="error-message">{error.message}</p>
      {error.details.length > 0 && (
        <ul className="error-details">
          {error.details.map((detail, index) => (
            <li key={`${detail.field ?? ''}-${detail.reason ?? ''}-${index}`}>
              {detail.field ? `${fieldLabels?.[detail.field] ?? detail.field}: ` : ''}
              {reasonLabel(detail.reason)}
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
