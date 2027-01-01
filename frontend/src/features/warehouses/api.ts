// 倉庫の API 呼び出し。
import { request } from '../../api/client';

export type WarehouseStatus = 'active' | 'disabled';

export interface Warehouse {
  id: string;
  code: string;
  name: string;
  status: WarehouseStatus;
  created_at: string;
  updated_at: string;
}

export interface WarehouseList {
  items: Warehouse[];
  next_cursor: string | null;
}

export interface CreateWarehouseInput {
  code: string;
  name: string;
}

export interface UpdateWarehouseInput {
  name?: string;
  status?: WarehouseStatus;
}

export function listWarehouses(params?: {
  limit?: number;
  cursor?: string;
}): Promise<WarehouseList> {
  const query = new URLSearchParams();
  if (params?.limit !== undefined) query.set('limit', String(params.limit));
  if (params?.cursor) query.set('cursor', params.cursor);
  const suffix = query.toString() ? `?${query.toString()}` : '';
  return request<WarehouseList>(`/warehouses${suffix}`);
}

export function createWarehouse(input: CreateWarehouseInput): Promise<Warehouse> {
  return request<Warehouse>('/warehouses', {
    method: 'POST',
    body: JSON.stringify(input),
  });
}

export function updateWarehouse(id: string, input: UpdateWarehouseInput): Promise<Warehouse> {
  return request<Warehouse>(`/warehouses/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    body: JSON.stringify(input),
  });
}
