// 在庫・入荷・棚卸調整の API 呼び出し。
import { request } from '../../api/client';

export interface Stock {
  warehouse_id: string;
  warehouse_code: string;
  warehouse_name: string;
  product_id: string;
  product_code: string;
  product_name: string;
  unit: string;
  on_hand: number;
  allocated: number;
  available: number;
}

export interface StockAllocation {
  id: string;
  sales_order_id: string;
  order_no: string;
  quantity: number;
  created_at: string;
}

export interface StockDetail extends Stock {
  allocations: StockAllocation[];
}

export interface StockList {
  items: Stock[];
  next_cursor: string | null;
}

export interface GoodsReceipt {
  id: string;
  warehouse_id: string;
  product_id: string;
  quantity: number;
  received_on: string;
  note: string;
  created_by: string;
  created_at: string;
}

export interface GoodsReceiptList {
  items: GoodsReceipt[];
  next_cursor: string | null;
}

export interface CreateGoodsReceiptInput {
  warehouse_id: string;
  product_id: string;
  quantity: number;
  received_on: string;
  note: string;
}

export interface StockAdjustment {
  id: string;
  warehouse_id: string;
  product_id: string;
  on_hand_before: number;
  on_hand_after: number;
  reason: string;
  created_by: string;
  created_at: string;
}

export interface StockAdjustmentList {
  items: StockAdjustment[];
  next_cursor: string | null;
}

export interface CreateStockAdjustmentInput {
  warehouse_id: string;
  product_id: string;
  on_hand_after: number;
  reason: string;
}

// 絞り込みのセレクトで使う倉庫・商品の最小情報。
export interface WarehouseOption {
  id: string;
  code: string;
  name: string;
}

export interface ProductOption {
  id: string;
  code: string;
  name: string;
  unit: string;
}

function withQuery(path: string, params: Record<string, string | number | undefined>): string {
  const query = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value !== undefined && value !== '') query.set(key, String(value));
  }
  const suffix = query.toString() ? `?${query.toString()}` : '';
  return `${path}${suffix}`;
}

export function listStocks(params?: {
  warehouse_id?: string;
  product_id?: string;
  available_lt?: number;
  limit?: number;
  cursor?: string;
}): Promise<StockList> {
  return request<StockList>(
    withQuery('/stocks', {
      warehouse_id: params?.warehouse_id,
      product_id: params?.product_id,
      available_lt: params?.available_lt,
      limit: params?.limit,
      cursor: params?.cursor,
    }),
  );
}

export function getStock(warehouseId: string, productId: string): Promise<StockDetail> {
  return request<StockDetail>(
    `/stocks/${encodeURIComponent(warehouseId)}/${encodeURIComponent(productId)}`,
  );
}

export function listGoodsReceipts(params?: {
  warehouse_id?: string;
  product_id?: string;
  limit?: number;
  cursor?: string;
}): Promise<GoodsReceiptList> {
  return request<GoodsReceiptList>(
    withQuery('/goods-receipts', {
      warehouse_id: params?.warehouse_id,
      product_id: params?.product_id,
      limit: params?.limit,
      cursor: params?.cursor,
    }),
  );
}

export function createGoodsReceipt(input: CreateGoodsReceiptInput): Promise<GoodsReceipt> {
  return request<GoodsReceipt>('/goods-receipts', {
    method: 'POST',
    body: JSON.stringify(input),
  });
}

export function listStockAdjustments(params?: {
  warehouse_id?: string;
  product_id?: string;
  limit?: number;
  cursor?: string;
}): Promise<StockAdjustmentList> {
  return request<StockAdjustmentList>(
    withQuery('/stock-adjustments', {
      warehouse_id: params?.warehouse_id,
      product_id: params?.product_id,
      limit: params?.limit,
      cursor: params?.cursor,
    }),
  );
}

export function createStockAdjustment(
  input: CreateStockAdjustmentInput,
): Promise<StockAdjustment> {
  return request<StockAdjustment>('/stock-adjustments', {
    method: 'POST',
    body: JSON.stringify(input),
  });
}

// 倉庫の選択肢(先頭 100 件)。
export async function listWarehouseOptions(): Promise<WarehouseOption[]> {
  const res = await request<{ items: WarehouseOption[]; next_cursor: string | null }>(
    '/warehouses?limit=100',
  );
  return res.items.map((w) => ({ id: w.id, code: w.code, name: w.name }));
}

// 商品の選択肢(先頭 100 件)。
export async function listProductOptions(): Promise<ProductOption[]> {
  const res = await request<{ items: ProductOption[]; next_cursor: string | null }>(
    '/products?limit=100',
  );
  return res.items.map((p) => ({ id: p.id, code: p.code, name: p.name, unit: p.unit }));
}
