// 監査ログの API 呼び出しと型。
import { request } from '../../api/client';

export interface AuditLog {
  id: string;
  actor_user_id: string;
  action: string;
  entity_type: string;
  entity_id: string;
  before: unknown;
  after: unknown;
  created_at: string;
}

export interface AuditLogList {
  items: AuditLog[];
  next_cursor: string | null;
}

export interface AuditLogListParams {
  entity_type?: string;
  entity_id?: string;
  from?: string;
  to?: string;
  limit?: number;
  cursor?: string;
}

export function listAuditLogs(params: AuditLogListParams): Promise<AuditLogList> {
  const query = new URLSearchParams();
  if (params.entity_type) query.set('entity_type', params.entity_type);
  if (params.entity_id) query.set('entity_id', params.entity_id);
  if (params.from) query.set('from', params.from);
  if (params.to) query.set('to', params.to);
  if (params.limit !== undefined) query.set('limit', String(params.limit));
  if (params.cursor) query.set('cursor', params.cursor);
  const s = query.toString();
  return request<AuditLogList>(`/audit-logs${s ? `?${s}` : ''}`);
}

// 対象の種類の一覧。絞り込みのセレクトに使う。
export const ENTITY_TYPE_OPTIONS = [
  'tenant',
  'user',
  'customer',
  'customer_prices',
  'product',
  'warehouse',
  'stock',
  'sales_order',
  'shipment',
  'closing',
  'invoice',
] as const;

export const ENTITY_TYPE_LABELS: Record<string, string> = {
  tenant: 'テナント',
  user: 'ユーザー',
  customer: '取引先',
  customer_prices: '取引先別単価',
  product: '商品',
  warehouse: '倉庫',
  stock: '在庫',
  sales_order: '受注',
  shipment: '出荷',
  closing: '締め',
  invoice: '請求',
};
