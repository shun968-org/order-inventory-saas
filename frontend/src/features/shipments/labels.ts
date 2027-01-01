// 出荷画面で使う状態や項目の日本語名。
import type { ShipmentStatus } from './api';

export const SHIPMENT_STATUS_LABELS: Record<ShipmentStatus, string> = {
  draft: '下書き',
  shipped: '出荷済み',
};

export const SHIPMENT_STATUS_OPTIONS: ShipmentStatus[] = ['draft', 'shipped'];

// 出荷の作成フォームで受注の状態を出すときの日本語名。
export const ORDER_STATUS_LABELS: Record<string, string> = {
  draft: '下書き',
  confirmed: '確認済み',
  partially_shipped: '一部出荷',
  shipped: '出荷済み',
  cancelled: '取消',
};

// エラーの details の field を日本語の項目名に直す対応表。
export const SHIPMENT_FIELD_LABELS: Record<string, string> = {
  sales_order_id: '受注',
  shipped_on: '出荷日',
  lines: '出荷明細',
  sales_order_line_id: '受注明細',
  warehouse_id: '倉庫',
  quantity: '数量',
};
