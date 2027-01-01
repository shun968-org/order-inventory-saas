// 商品の API 呼び出し。
import { request } from '../../api/client';

export type ProductStatus = 'active' | 'disabled';
export type TaxRate = 10 | 8;

export interface Product {
  id: string;
  code: string;
  name: string;
  unit: string;
  list_price: number;
  tax_rate: TaxRate;
  status: ProductStatus;
  created_at: string;
  updated_at: string;
}

export interface ProductList {
  items: Product[];
  next_cursor: string | null;
}

export interface CreateProductInput {
  code: string;
  name: string;
  unit: string;
  list_price: number;
  tax_rate: TaxRate;
}

export interface UpdateProductInput {
  code?: string;
  name?: string;
  unit?: string;
  list_price?: number;
  tax_rate?: TaxRate;
  status?: ProductStatus;
}

export function listProducts(params?: {
  limit?: number;
  cursor?: string;
}): Promise<ProductList> {
  const query = new URLSearchParams();
  if (params?.limit !== undefined) query.set('limit', String(params.limit));
  if (params?.cursor) query.set('cursor', params.cursor);
  const suffix = query.toString() ? `?${query.toString()}` : '';
  return request<ProductList>(`/products${suffix}`);
}

export function createProduct(input: CreateProductInput): Promise<Product> {
  return request<Product>('/products', {
    method: 'POST',
    body: JSON.stringify(input),
  });
}

export function updateProduct(id: string, input: UpdateProductInput): Promise<Product> {
  return request<Product>(`/products/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    body: JSON.stringify(input),
  });
}
