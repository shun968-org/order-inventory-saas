// 受注画面で使う状態や項目の日本語名。
import type { AllocationStatus, SalesOrderStatus, ShipmentStatus } from './api';

export const ORDER_STATUS_LABELS: Record<SalesOrderStatus, string> = {
  draft: '下書き',
  confirmed: '確認済み',
  partially_shipped: '一部出荷',
  shipped: '出荷済み',
  cancelled: '取消',
};

export const ALLOCATION_STATUS_LABELS: Record<AllocationStatus, string> = {
  active: '有効',
  released: '解除済',
  shipped: '出荷済',
};

export const SHIPMENT_STATUS_LABELS: Record<ShipmentStatus, string> = {
  draft: '下書き',
  shipped: '出荷済み',
};

export const ORDER_STATUS_OPTIONS: SalesOrderStatus[] = [
  'draft',
  'confirmed',
  'partially_shipped',
  'shipped',
  'cancelled',
];

// エラーの details の field を日本語の項目名に直す対応表。
export const SALES_ORDER_FIELD_LABELS: Record<string, string> = {
  customer_id: '取引先',
  ordered_on: '受注日',
  requested_ship_on: '出荷希望日',
  lines: '明細',
  product_id: '商品',
  quantity: '数量',
  unit_price: '単価',
};

// 発注 CSV 取り込みの誤りで使う field の日本語名。
export const IMPORT_FIELD_LABELS: Record<string, string> = {
  file: 'ファイル',
  customer_code: '取引先コード',
  ordered_on: '受注日',
  requested_ship_on: '出荷希望日',
  product_code: '商品コード',
  quantity: '数量',
};

// CSV 取り込みの field 名を日本語に直す。受注の項目名の対応表にも無ければ field をそのまま返す。
export function importFieldLabel(field: string): string {
  return IMPORT_FIELD_LABELS[field] ?? SALES_ORDER_FIELD_LABELS[field] ?? field;
}
