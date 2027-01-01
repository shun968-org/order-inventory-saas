import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter, Route, Routes } from 'react-router';
import type { Me } from '../../api/client';
import { formatDateTime } from '../../lib/format';
import { server } from '../../test/server';
import type { StockDetail } from './api';
import { StockDetailPage } from './StockDetailPage';

const WAREHOUSE_ME: Me = {
  id: 'u-wh',
  tenant_id: 't1',
  email: 'warehouse@example.com',
  role: 'warehouse',
};

const STOCK_DETAIL: StockDetail = {
  warehouse_id: 'w1',
  warehouse_code: 'W0001',
  warehouse_name: '東京倉庫',
  product_id: 'p1',
  product_code: 'P0001',
  product_name: 'ボールペン 黒',
  unit: '本',
  on_hand: 10,
  allocated: 4,
  available: 6,
  allocations: [
    {
      id: 'a1',
      sales_order_id: 'so1',
      order_no: 'SO-2027-0001',
      quantity: 4,
      created_at: '2027-01-01T09:30:00Z',
    },
  ],
};

function renderPage() {
  return render(
    <MemoryRouter initialEntries={['/stocks/w1/p1']}>
      <Routes>
        <Route path="/stocks/:warehouseId/:productId" element={<StockDetailPage me={WAREHOUSE_ME} />} />
      </Routes>
    </MemoryRouter>,
  );
}

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('StockDetailPage', () => {
  it('在庫の数値と有効な引当の内訳、入荷・棚卸調整へのリンクを表示する', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/stocks/w1/p1', () => HttpResponse.json(STOCK_DETAIL)),
    );

    // Act
    renderPage();

    // Assert
    expect(await screen.findByRole('heading', { name: '在庫詳細: ボールペン 黒' })).toBeInTheDocument();
    expect(screen.getByText('10 本')).toBeInTheDocument();
    expect(screen.getByText('6 本')).toBeInTheDocument();
    // 引当済の合計と引当の内訳の両方に 4 本 が出る
    expect(screen.getAllByText('4 本')).toHaveLength(2);
    const allocationRow = screen.getByText('SO-2027-0001').closest('tr')!;
    expect(within(allocationRow).getByText('4 本')).toBeInTheDocument();
    expect(
      within(allocationRow).getByText(formatDateTime(STOCK_DETAIL.allocations[0].created_at)),
    ).toBeInTheDocument();
    expect(screen.getByRole('link', { name: '入荷を登録' })).toHaveAttribute('href', '/goods-receipts');
    expect(screen.getByRole('link', { name: '棚卸調整を登録' })).toHaveAttribute(
      'href',
      '/stock-adjustments',
    );
  });

  it('引当がないときはその旨を出す', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/stocks/w1/p1', () =>
        HttpResponse.json({ ...STOCK_DETAIL, allocated: 0, available: 10, allocations: [] }),
      ),
    );

    // Act
    renderPage();

    // Assert
    expect(await screen.findByText('有効な引当はありません')).toBeInTheDocument();
  });

  it('読み込みに失敗したらエラーを出し、再試行で読み込み直せる', async () => {
    // Arrange
    const user = userEvent.setup();
    let calls = 0;
    server.use(
      http.get('/api/v1/stocks/w1/p1', () => {
        calls += 1;
        if (calls === 1) {
          return HttpResponse.json(
            { error: { code: 'not_found', message: '在庫が見つかりません', details: [] } },
            { status: 404 },
          );
        }
        return HttpResponse.json(STOCK_DETAIL);
      }),
    );
    renderPage();

    // Act
    expect(await screen.findByRole('alert')).toHaveTextContent('在庫が見つかりません');
    await user.click(screen.getByRole('button', { name: '再試行' }));

    // Assert
    expect(await screen.findByText('SO-2027-0001')).toBeInTheDocument();
  });
});
