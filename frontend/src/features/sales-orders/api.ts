// 受注の API 呼び出しと型。
import { request } from '../../api/client';

export type SalesOrderStatus =
  | 'draft'
  | 'confirmed'
  | 'partially_shipped'
  | 'shipped'
  | 'cancelled';

export type AllocationStatus = 'active' | 'released' | 'shipped';

export type ShipmentStatus = 'draft' | 'shipped';

// 一覧に載る受注の要約(明細・引当・出荷は含まない)。
export interface SalesOrderSummary {
  id: string;
  order_no: string;
  customer_id: string;
  customer_code: string;
  customer_name: string;
  ordered_on: string;
  requested_ship_on: string | null;
  status: SalesOrderStatus;
  subtotal: number;
  tax: number;
  total: number;
  created_at: string;
  updated_at: string;
}

export interface SalesOrderLine {
  id: string;
  line_no: number;
  product_id: string;
  product_code: string;
  product_name: string;
  unit: string;
  quantity: number;
  unit_price: number;
  tax_rate: number;
  amount: number;
  allocated_quantity: number;
  shipped_quantity: number;
  backordered_quantity: number;
}

export interface SalesOrderAllocation {
  id: string;
  sales_order_line_id: string;
  warehouse_id: string;
  warehouse_code: string;
  warehouse_name: string;
  product_id: string;
  quantity: number;
  status: AllocationStatus;
}

export interface SalesOrderShipment {
  id: string;
  shipment_no: string;
  status: ShipmentStatus;
  shipped_on: string;
}

// 受注の詳細。
export interface SalesOrder extends SalesOrderSummary {
  lines: SalesOrderLine[];
  allocations: SalesOrderAllocation[];
  shipments: SalesOrderShipment[];
}

export interface SalesOrderList {
  items: SalesOrderSummary[];
  next_cursor: string | null;
}

export interface SalesOrderListParams {
  status?: string;
  customer_id?: string;
  ordered_on_from?: string;
  ordered_on_to?: string;
  limit?: number;
  cursor?: string;
}

// 明細の入力。unit_price は admin だけが指定できる。
export interface SalesOrderLineInput {
  product_id: string;
  quantity: number;
  unit_price?: number;
}

export interface SalesOrderInput {
  customer_id: string;
  ordered_on: string;
  requested_ship_on?: string | null;
  lines: SalesOrderLineInput[];
}

// セレクトの選択肢に使う取引先。
export interface CustomerOption {
  id: string;
  code: string;
  name: string;
}

// セレクトの選択肢に使う商品。
export interface ProductOption {
  id: string;
  code: string;
  name: string;
  unit?: string;
  list_price?: number;
  tax_rate?: number;
}

interface OptionList<T> {
  items: T[];
  next_cursor: string | null;
}

export function listSalesOrders(params: SalesOrderListParams = {}): Promise<SalesOrderList> {
  const query = new URLSearchParams();
  if (params.status) query.set('status', params.status);
  if (params.customer_id) query.set('customer_id', params.customer_id);
  if (params.ordered_on_from) query.set('ordered_on_from', params.ordered_on_from);
  if (params.ordered_on_to) query.set('ordered_on_to', params.ordered_on_to);
  if (params.limit !== undefined) query.set('limit', String(params.limit));
  if (params.cursor) query.set('cursor', params.cursor);
  const suffix = query.toString() ? `?${query.toString()}` : '';
  return request<SalesOrderList>(`/sales-orders${suffix}`);
}

export function getSalesOrder(id: string): Promise<SalesOrder> {
  return request<SalesOrder>(`/sales-orders/${encodeURIComponent(id)}`);
}

export function createSalesOrder(input: SalesOrderInput): Promise<SalesOrder> {
  return request<SalesOrder>('/sales-orders', {
    method: 'POST',
    body: JSON.stringify(input),
  });
}

export function updateSalesOrder(id: string, input: SalesOrderInput): Promise<SalesOrder> {
  return request<SalesOrder>(`/sales-orders/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    body: JSON.stringify(input),
  });
}

export function confirmSalesOrder(id: string): Promise<SalesOrder> {
  return request<SalesOrder>(`/sales-orders/${encodeURIComponent(id)}/confirm`, {
    method: 'POST',
  });
}

export function cancelSalesOrder(id: string): Promise<SalesOrder> {
  return request<SalesOrder>(`/sales-orders/${encodeURIComponent(id)}/cancel`, {
    method: 'POST',
  });
}

export function listCustomerOptions(): Promise<OptionList<CustomerOption>> {
  return request<OptionList<CustomerOption>>('/customers?limit=100');
}

export function listProductOptions(): Promise<OptionList<ProductOption>> {
  return request<OptionList<ProductOption>>('/products?limit=100');
}
