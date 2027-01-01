// 請求まわりの表示ラベル。
import type { InvoiceStatus } from './api';

export const INVOICE_STATUS_LABELS: Record<InvoiceStatus, string> = {
  issued: '発行済',
  paid: '支払済',
};

export const INVOICE_STATUS_OPTIONS: InvoiceStatus[] = ['issued', 'paid'];

export const INVOICE_FIELD_LABELS: Record<string, string> = {
  period_start: '開始日',
  period_end: '終了日',
  period: '期間',
  customer_id: '取引先',
  status: '状態',
};
