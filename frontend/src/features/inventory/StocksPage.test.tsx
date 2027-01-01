import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router';
import type { Me } from '../../api/client';
import { server } from '../../test/server';
import type { Stock } from './api';
import { StocksPage } from './StocksPage';

const SALES_ME: Me = {
  id: 'u-sales',
  tenant_id: 't1',
  email: 'sales@example.com',
  role: 'sales',
};

const WAREHOUSES = [{ id: 'w1', code: 'W0001', name: '東京倉庫' }];
const PRODUCTS = [
  { id: 'p1', code: 'P0001', name: 'ボールペン 黒', unit: '本' },
  { id: 'p2', code: 'P0002', name: 'ノート A5', unit: '冊' },
];

const STOCK_1: Stock = {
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
};

const STOCK_2: Stock = {
  warehouse_id: 'w1',
  warehouse_code: 'W0001',
  warehouse_name: '東京倉庫',
  product_id: 'p2',
  product_code: 'P0002',
  product_name: 'ノート A5',
  unit: '冊',
  on_hand: 5,
  allocated: 5,
  available: 0,
};

function mockOptions() {
  return [
    http.get('/api/v1/warehouses', () =>
      HttpResponse.json({ items: WAREHOUSES, next_cursor: null }),
    ),
    http.get('/api/v1/products', () => HttpResponse.json({ items: PRODUCTS, next_cursor: null })),
  ];
}

function renderPage() {
  return render(
    <MemoryRouter initialEntries={['/stocks']}>
      <StocksPage me={SALES_ME} />
    </MemoryRouter>,
  );
}

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('StocksPage', () => {
  it('在庫の表に倉庫・商品・単位・実在庫・引当済・利用可能と詳細リンクを表示し、利用可能 0 の行を強調する', async () => {
    // Arrange
    server.use(
      ...mockOptions(),
      http.get('/api/v1/stocks', () =>
        HttpResponse.json({ items: [STOCK_1, STOCK_2], next_cursor: null }),
      ),
    );

    // Act
    renderPage();

    // Assert
    const row = (await screen.findByText('ボールペン 黒')).closest('tr')!;
    expect(within(row).getByText('W0001')).toBeInTheDocument();
    expect(within(row).getByText('10 本')).toBeInTheDocument();
    expect(within(row).getByText('4 本')).toBeInTheDocument();
    expect(within(row).getByText('6 本')).toBeInTheDocument();
    expect(within(row).getByRole('link', { name: '詳細' })).toHaveAttribute(
      'href',
      '/stocks/w1/p1',
    );
    const shortRow = screen.getByText('ノート A5').closest('tr')!;
    const availableCell = within(shortRow).getByText('0 冊', { selector: 'strong' }).closest('td')!;
    expect(availableCell).toHaveClass('error');
  });

  it('倉庫を選ぶと warehouse_id を付けて再取得し、URL のクエリに反映する', async () => {
    // Arrange
    const user = userEvent.setup();
    const requestedWarehouseIds: (string | null)[] = [];
    server.use(
      ...mockOptions(),
      http.get('/api/v1/stocks', ({ request }) => {
        const warehouseId = new URL(request.url).searchParams.get('warehouse_id');
        requestedWarehouseIds.push(warehouseId);
        return HttpResponse.json({
          items: warehouseId === 'w1' ? [STOCK_1] : [STOCK_1, STOCK_2],
          next_cursor: null,
        });
      }),
    );
    renderPage();
    await screen.findByText('ノート A5');
    await screen.findByRole('option', { name: 'W0001 東京倉庫' });

    // Act
    await user.selectOptions(screen.getByLabelText('倉庫'), 'w1');

    // Assert
    await waitFor(() => expect(requestedWarehouseIds).toEqual([null, 'w1']));
    await waitFor(() => expect(screen.queryByText('ノート A5')).not.toBeInTheDocument());
    expect(screen.getByText('ボールペン 黒')).toBeInTheDocument();
  });

  it('続きのページがあるときは続きを読み込むで追加できる', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      ...mockOptions(),
      http.get('/api/v1/stocks', ({ request }) => {
        const cursor = new URL(request.url).searchParams.get('cursor');
        if (cursor === 'c1') {
          return HttpResponse.json({ items: [STOCK_2], next_cursor: null });
        }
        return HttpResponse.json({ items: [STOCK_1], next_cursor: 'c1' });
      }),
    );
    renderPage();
    await screen.findByText('ボールペン 黒');

    // Act
    await user.click(screen.getByRole('button', { name: '続きを読み込む' }));

    // Assert
    expect(await screen.findByText('ノート A5')).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: '続きを読み込む' })).not.toBeInTheDocument(),
    );
  });

  it('在庫が空のときは絞り込みの変更や入荷・棚卸調整への案内を出す', async () => {
    // Arrange
    server.use(
      ...mockOptions(),
      http.get('/api/v1/stocks', () => HttpResponse.json({ items: [], next_cursor: null })),
    );

    // Act
    renderPage();

    // Assert
    expect(await screen.findByText('条件に合う在庫がありません')).toBeInTheDocument();
    expect(screen.getByRole('link', { name: '入荷へ' })).toHaveAttribute('href', '/goods-receipts');
    expect(screen.getByRole('link', { name: '棚卸調整へ' })).toHaveAttribute(
      'href',
      '/stock-adjustments',
    );
  });
});
