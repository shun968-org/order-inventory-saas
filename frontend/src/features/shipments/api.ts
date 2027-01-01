// 出荷の API 呼び出しと型。
import { request } from '../../api/client';

export type ShipmentStatus = 'draft' | 'shipped';

export interface ShipmentSummary {
  id: string;
  shipment_no: string;
  sales_order_id: string;
  order_no: string;
  customer_id: string;
  customer_code: string;
  customer_name: string;
  shipped_on: string;
  status: ShipmentStatus;
  created_by: string;
  shipped_by: string | null;
  shipped_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface ShipmentLine {
  id: string;
  sales_order_line_id: string;
  warehouse_id: string;
  warehouse_code: string;
  warehouse_name: string;
  product_id: string;
  product_code: string;
  product_name: string;
  unit: string;
  quantity: number;
}

// 出荷の詳細(ピッキングリストの内容を含む)。
export interface Shipment extends ShipmentSummary {
  lines: ShipmentLine[];
}

export interface ShipmentList {
  items: ShipmentSummary[];
  next_cursor: string | null;
}

export interface ShipmentListParams {
  status?: string;
  limit?: number;
  cursor?: string;
}

export interface ShipmentLineInput {
  sales_order_line_id: string;
  warehouse_id: string;
  quantity: number;
}

export interface CreateShipmentInput {
  sales_order_id: string;
  shipped_on?: string;
  lines: ShipmentLineInput[];
}

export interface UpdateShipmentInput {
  lines: ShipmentLineInput[];
}

export function listShipments(params: ShipmentListParams = {}): Promise<ShipmentList> {
  const query = new URLSearchParams();
  if (params.status) query.set('status', params.status);
  if (params.limit !== undefined) query.set('limit', String(params.limit));
  if (params.cursor) query.set('cursor', params.cursor);
  const suffix = query.toString() ? `?${query.toString()}` : '';
  return request<ShipmentList>(`/shipments${suffix}`);
}

export function getShipment(id: string): Promise<Shipment> {
  return request<Shipment>(`/shipments/${encodeURIComponent(id)}`);
}

export function createShipment(input: CreateShipmentInput): Promise<Shipment> {
  return request<Shipment>('/shipments', {
    method: 'POST',
    body: JSON.stringify(input),
  });
}

export function updateShipment(id: string, input: UpdateShipmentInput): Promise<Shipment> {
  return request<Shipment>(`/shipments/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    body: JSON.stringify(input),
  });
}

export function shipShipment(id: string): Promise<Shipment> {
  return request<Shipment>(`/shipments/${encodeURIComponent(id)}/ship`, {
    method: 'POST',
  });
}

// 出荷を作るために受注詳細から引当の内訳を読む。受注 feature とは互いを import しないため、
// 必要な項目だけをここで定義する。
export interface OrderAllocationForShipment {
  id: string;
  sales_order_line_id: string;
  warehouse_id: string;
  warehouse_code: string;
  warehouse_name: string;
  product_id: string;
  quantity: number;
  status: 'active' | 'released' | 'shipped';
}

export interface OrderLineForShipment {
  id: string;
  product_code: string;
  product_name: string;
  unit: string;
}

export interface SalesOrderForShipment {
  id: string;
  order_no: string;
  customer_code: string;
  customer_name: string;
  status: 'draft' | 'confirmed' | 'partially_shipped' | 'shipped' | 'cancelled';
  lines: OrderLineForShipment[];
  allocations: OrderAllocationForShipment[];
}

export function getSalesOrderForShipment(id: string): Promise<SalesOrderForShipment> {
  return request<SalesOrderForShipment>(`/sales-orders/${encodeURIComponent(id)}`);
}
