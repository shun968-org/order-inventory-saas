// ダッシュボードの API 呼び出しと型。
import { request } from '../../api/client';

// ダッシュボードの集計。全ロールが見られる。
export interface DashboardSummary {
  today_shipments: number;
  unallocated_orders: number;
  credit_exceeded_customers: number;
  low_stock_products: number;
}

export function getDashboardSummary(): Promise<DashboardSummary> {
  return request<DashboardSummary>('/dashboard/summary');
}
