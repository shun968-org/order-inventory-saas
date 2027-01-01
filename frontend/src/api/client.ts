// API クライアントの共通部分。API は同じホストの /api/v1 配下にあり、nginx が /api を API に振り分ける。
// 業務ごとの API 呼び出しは src/features/<業務>/api.ts に置く。

export type Role = 'admin' | 'sales' | 'warehouse';

export const ROLE_LABELS: Record<Role, string> = {
  admin: '管理者',
  sales: '営業',
  warehouse: '倉庫',
};

export const ALL_ROLES: Role[] = ['admin', 'sales', 'warehouse'];

// ログイン中のユーザ(GET /api/v1/me の応答)。
// 契約上は表示名を持たないが、返ってきたときは表示に使う。
export interface Me {
  id: string;
  tenant_id: string;
  email: string;
  role: Role;
  display_name?: string;
}

// エラー応答の details の 1 件。field と reason のほか、与信超過の数値など状況に応じた項目が入る。
export interface ErrorDetail {
  field?: string;
  reason?: string;
  [key: string]: unknown;
}

// 画面に表示するエラーの状態。status は 401 / 403 の画面の出し分けに使う。
export interface ErrorState {
  status: number | null;
  code: string | null;
  message: string;
  details: ErrorDetail[];
}

// 応答を待つ上限(ミリ秒)。これを超えたらタイムアウトとして扱う。
export const REQUEST_TIMEOUT_MS = 10000;

export const SESSION_EXPIRED_MESSAGE = 'ログインが必要です';
export const TIMEOUT_MESSAGE = '応答がありません。再試行してください';
export const NETWORK_ERROR_MESSAGE =
  'ネットワークに接続できません。接続を確認して再試行してください';
export const SERVER_ERROR_MESSAGE = 'サーバーでエラーが発生しました';

// エラーコードごとの既定のメッセージ。応答に message がないときに使う。
const CODE_MESSAGES: Record<string, string> = {
  unauthenticated: SESSION_EXPIRED_MESSAGE,
  forbidden: 'この操作を行う権限がありません',
  not_found: '見つかりません',
  validation_failed: '入力内容を確認してください',
  already_exists: 'すでに登録されています',
  invalid_transition: 'この状態からは操作できません',
  insufficient_allocation: '引当済の数量を超える出荷はできません',
  internal: SERVER_ERROR_MESSAGE,
};

// ステータスごとの既定のメッセージ。code も message もないときに使う。
function defaultMessage(status: number): string {
  switch (status) {
    case 400:
      return '入力内容を確認してください';
    case 401:
      return SESSION_EXPIRED_MESSAGE;
    case 403:
      return 'この操作を行う権限がありません';
    case 404:
      return '見つかりません';
    case 409:
      return 'この状態からは操作できません';
    case 422:
      return 'この内容では処理できません';
    default:
      return status >= 500 ? SERVER_ERROR_MESSAGE : `エラーが発生しました (HTTP ${status})`;
  }
}

// details の reason を日本語にする。対応表にない reason はそのまま出す。
const REASON_LABELS: Record<string, string> = {
  required: '入力してください',
  invalid: '形式が正しくありません',
  invalid_format: '形式が正しくありません',
  too_long: '長すぎます',
  too_short: '短すぎます',
  already_exists: 'すでに使われています',
  invalid_role: '正しくないロールです',
  invalid_status: '正しくない状態です',
  invalid_transition: 'この状態からは変更できません',
  last_admin: '最後の管理者は変更できません',
  self_change: '自分自身は変更できません',
  positive: '1 以上の数を入力してください',
  out_of_range: '範囲外の値です',
  duplicate: '重複しています',
  not_found: '見つかりません',
  insufficient: '数量が足りません',
};

export function reasonLabel(reason: string | undefined): string {
  if (!reason) return '入力内容を確認してください';
  return REASON_LABELS[reason] ?? reason;
}

// HTTP ステータスとエラーコード・詳細を持つ API のエラー。
export class ApiError extends Error {
  readonly status: number;
  readonly code: string;
  readonly details: ErrorDetail[];

  constructor(status: number, code: string, message: string, details: ErrorDetail[] = []) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.details = details;
  }
}

// 応答が時間内に返らなかったときのエラー。
export class TimeoutError extends Error {
  constructor() {
    super(TIMEOUT_MESSAGE);
    this.name = 'TimeoutError';
  }
}

// 通信そのものに失敗したときのエラー。
export class NetworkError extends Error {
  constructor() {
    super(NETWORK_ERROR_MESSAGE);
    this.name = 'NetworkError';
  }
}

// エラー応答の本文を { code, message, details } に解釈する。
// Content-Type が JSON でない本文(リバースプロキシの HTML など)や壊れた JSON でも投げずに既定値にする。
async function readErrorBody(response: Response): Promise<{
  code: string;
  message: string;
  details: ErrorDetail[];
}> {
  const fallbackCode = response.status === 401 ? 'unauthenticated' : 'internal';
  const fallback = {
    code: fallbackCode,
    message: defaultMessage(response.status),
    details: [] as ErrorDetail[],
  };
  const contentType = response.headers.get('content-type') ?? '';
  if (!contentType.includes('application/json')) {
    return fallback;
  }
  let body: unknown;
  try {
    body = await response.json();
  } catch {
    return fallback;
  }
  const error =
    typeof body === 'object' && body !== null && 'error' in body
      ? (body as { error?: unknown }).error
      : undefined;
  if (typeof error !== 'object' || error === null) {
    return fallback;
  }
  const raw = error as { code?: unknown; message?: unknown; details?: unknown };
  const code = typeof raw.code === 'string' && raw.code ? raw.code : fallback.code;
  const message =
    typeof raw.message === 'string' && raw.message
      ? raw.message
      : (CODE_MESSAGES[code] ?? fallback.message);
  const details = Array.isArray(raw.details)
    ? raw.details.filter((d): d is ErrorDetail => typeof d === 'object' && d !== null)
    : [];
  return { code, message, details };
}

// /api/v1 配下へ JSON を送受信する。エラーは ApiError / TimeoutError / NetworkError として投げる。
export async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json' };
  if (init?.body !== undefined) {
    headers['Content-Type'] = 'application/json';
  }
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), REQUEST_TIMEOUT_MS);
  let response: Response;
  try {
    response = await fetch(`/api/v1${path}`, { ...init, headers, signal: controller.signal });
  } catch {
    if (controller.signal.aborted) {
      throw new TimeoutError();
    }
    throw new NetworkError();
  } finally {
    clearTimeout(timer);
  }
  if (!response.ok) {
    const { code, message, details } = await readErrorBody(response);
    throw new ApiError(response.status, code, message, details);
  }
  if (response.status === 204) {
    return undefined as T;
  }
  return (await response.json()) as T;
}

// 例外を画面に表示するメッセージに変換する。
export function errorMessage(error: unknown): string {
  if (error instanceof ApiError) {
    if (error.status === 401) {
      return SESSION_EXPIRED_MESSAGE;
    }
    return error.message;
  }
  if (error instanceof TimeoutError || error instanceof NetworkError) {
    return error.message;
  }
  return '通信に失敗しました';
}

// 例外を画面のエラー状態に変換する。
export function toErrorState(error: unknown): ErrorState {
  if (error instanceof ApiError) {
    return {
      status: error.status,
      code: error.code,
      message: errorMessage(error),
      details: error.details,
    };
  }
  return {
    status: null,
    code: null,
    message: errorMessage(error),
    details: [],
  };
}
