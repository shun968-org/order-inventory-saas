// 画面で共通に使う表示の整形。

// 金額を「¥1,234」の形にする。
export function formatYen(amount: number): string {
  return `¥${amount.toLocaleString('ja-JP')}`;
}

// 数量を「10 個」の形にする。単位が無ければ数だけ。
export function formatQuantity(quantity: number, unit?: string): string {
  const n = quantity.toLocaleString('ja-JP');
  return unit ? `${n} ${unit}` : n;
}

// 今日の日付を YYYY-MM-DD(ローカル時刻)で返す。日付の入力欄の既定値に使う。
export function todayIso(): string {
  const now = new Date();
  const y = String(now.getFullYear()).padStart(4, '0');
  const m = String(now.getMonth() + 1).padStart(2, '0');
  const d = String(now.getDate()).padStart(2, '0');
  return `${y}-${m}-${d}`;
}

// 日時(RFC 3339)を「2027/01/01 10:00」の形にする。空なら「—」。
export function formatDateTime(iso: string | null | undefined): string {
  if (!iso) return '—';
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return date.toLocaleString('ja-JP', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
  });
}
