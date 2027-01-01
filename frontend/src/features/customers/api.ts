// 取引先の API 呼び出し。
import { request } from '../../api/client';

export type CustomerStatus = 'active' | 'disabled';

export interface CustomerPrice {
  product_id: string;
  unit_price: number;
}

export interface Customer {
  id: string;
  code: string;
  name: string;
  billing_address: string;
  closing_day: number;
  payment_terms_days: number;
  credit_limit: number;
  status: CustomerStatus;
  prices?: CustomerPrice[];
  created_at: string;
  updated_at: string;
}

export interface CustomerList {
  items: Customer[];
  next_cursor: string | null;
}

export interface CreateCustomerInput {
  code: string;
  name: string;
  billing_address: string;
  closing_day: number;
  payment_terms_days: number;
  credit_limit: number;
}

export interface UpdateCustomerInput {
  code?: string;
  name?: string;
  billing_address?: string;
  closing_day?: number;
  payment_terms_days?: number;
  credit_limit?: number;
  status?: CustomerStatus;
}

// 取引先別単価の編集で選ぶ商品の最小情報。
export interface ProductOption {
  id: string;
  code: string;
  name: string;
}

export function listCustomers(params?: {
  limit?: number;
  cursor?: string;
}): Promise<CustomerList> {
  const query = new URLSearchParams();
  if (params?.limit !== undefined) query.set('limit', String(params.limit));
  if (params?.cursor) query.set('cursor', params.cursor);
  const suffix = query.toString() ? `?${query.toString()}` : '';
  return request<CustomerList>(`/customers${suffix}`);
}

export function getCustomer(id: string): Promise<Customer> {
  return request<Customer>(`/customers/${encodeURIComponent(id)}`);
}

export function createCustomer(input: CreateCustomerInput): Promise<Customer> {
  return request<Customer>('/customers', {
    method: 'POST',
    body: JSON.stringify(input),
  });
}

export function updateCustomer(id: string, input: UpdateCustomerInput): Promise<Customer> {
  return request<Customer>(`/customers/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    body: JSON.stringify(input),
  });
}

export function putCustomerPrices(
  id: string,
  items: CustomerPrice[],
): Promise<{ items: CustomerPrice[] }> {
  return request<{ items: CustomerPrice[] }>(`/customers/${encodeURIComponent(id)}/prices`, {
    method: 'PUT',
    body: JSON.stringify({ items }),
  });
}

// 取引先別単価で選ぶ商品の一覧(先頭 100 件)。
export async function listProductOptions(): Promise<ProductOption[]> {
  const res = await request<{
    items: { id: string; code: string; name: string }[];
    next_cursor: string | null;
  }>('/products?limit=100');
  return res.items.map((p) => ({ id: p.id, code: p.code, name: p.name }));
}
