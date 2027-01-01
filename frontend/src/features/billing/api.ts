// 締めと請求の API 呼び出しと型。
import { request } from '../../api/client';

export type InvoiceStatus = 'issued' | 'paid';

export interface ClosingInvoiceSummary {
  id: string;
  invoice_no: string;
  customer_id: string;
  customer_code: string;
  customer_name: string;
  total: number;
}

export interface Closing {
  id: string;
  period_start: string;
  period_end: string;
  status: 'closed';
  executed_by: string;
  executed_at: string;
  invoices?: ClosingInvoiceSummary[];
  created_at: string;
}

export interface ClosingList {
  items: Closing[];
  next_cursor: string | null;
}

export interface InvoiceLine {
  id: string;
  sales_order_id: string;
  order_no: string;
  product_id: string;
  product_code: string;
  product_name: string;
  quantity: number;
  unit_price: number;
  tax_rate: number;
  amount: number;
}

export interface Invoice {
  id: string;
  invoice_no: string;
  customer_id: string;
  customer_code: string;
  customer_name: string;
  closing_id: string;
  period_start: string;
  period_end: string;
  subtotal: number;
  tax: number;
  total: number;
  status: InvoiceStatus;
  lines?: InvoiceLine[];
  pdf_generated_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface InvoiceList {
  items: Invoice[];
  next_cursor: string | null;
}

export interface CustomerOption {
  id: string;
  code: string;
  name: string;
}

export interface InvoiceListParams {
  customer_id?: string;
  period?: string;
  status?: string;
  limit?: number;
  cursor?: string;
}

// 請求一覧の絞り込みをクエリ文字列にする。CSV 出力のリンクでも同じものを使う。
export function invoiceQueryString(params: InvoiceListParams): string {
  const query = new URLSearchParams();
  if (params.customer_id) query.set('customer_id', params.customer_id);
  if (params.period) query.set('period', params.period);
  if (params.status) query.set('status', params.status);
  if (params.limit !== undefined) query.set('limit', String(params.limit));
  if (params.cursor) query.set('cursor', params.cursor);
  const s = query.toString();
  return s ? `?${s}` : '';
}

export function listClosings(params?: {
  limit?: number;
  cursor?: string;
}): Promise<ClosingList> {
  const query = new URLSearchParams();
  if (params?.limit !== undefined) query.set('limit', String(params.limit));
  if (params?.cursor) query.set('cursor', params.cursor);
  const s = query.toString();
  return request<ClosingList>(`/closings${s ? `?${s}` : ''}`);
}

export function createClosing(input: {
  period_start: string;
  period_end: string;
}): Promise<Closing> {
  return request<Closing>('/closings', {
    method: 'POST',
    body: JSON.stringify(input),
  });
}

export function listInvoices(params: InvoiceListParams): Promise<InvoiceList> {
  return request<InvoiceList>(`/invoices${invoiceQueryString(params)}`);
}

export function getInvoice(id: string): Promise<Invoice> {
  return request<Invoice>(`/invoices/${encodeURIComponent(id)}`);
}

// 取引先の絞り込みセレクト用の選択肢(先頭 100 件)。
export async function listCustomerOptions(): Promise<CustomerOption[]> {
  const res = await request<{
    items: { id: string; code: string; name: string }[];
    next_cursor: string | null;
  }>('/customers?limit=100');
  return res.items.map((c) => ({ id: c.id, code: c.code, name: c.name }));
}
