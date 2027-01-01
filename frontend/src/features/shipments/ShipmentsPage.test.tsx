import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import type { Me } from '../../api/client';
import { server } from '../../test/server';
import type { SalesOrderForShipment, ShipmentSummary } from './api';
import { ShipmentsPage } from './ShipmentsPage';

const ADMIN_ME: Me = {
  id: 'u-admin',
  tenant_id: 't1',
  email: 'admin@example.com',
  role: 'admin',
};

const WAREHOUSE_ME: Me = {
  id: 'u-wh',
  tenant_id: 't1',
  email: 'warehouse@example.com',
  role: 'warehouse',
};

const SALES_ME: Me = {
  id: 'u-sales',
  tenant_id: 't1',
  email: 'sales@example.com',
  role: 'sales',
};

const SHIPMENT_SUMMARY: ShipmentSummary = {
  id: 'sh-1',
  shipment_no: 'SH-202701-0001',
  sales_order_id: 'so-1',
  order_no: 'SO-202701-0001',
  customer_id: 'c-1',
  customer_code: 'C001',
  customer_name: '株式会社サンプル商事',
  shipped_on: '2027-01-06',
  status: 'draft',
  created_by: 'u-wh',
  shipped_by: null,
  shipped_at: null,
  created_at: '2027-01-06T09:00:00Z',
  updated_at: '2027-01-06T09:00:00Z',
};

const ORDER_FOR_SHIPMENT: SalesOrderForShipment = {
  id: 'so-1',
  order_no: 'SO-202701-0001',
  customer_code: 'C001',
  customer_name: '株式会社サンプル商事',
  status: 'confirmed',
  lines: [{ id: 'l-1', product_code: 'P001', product_name: 'ボルト M6', unit: '個' }],
  allocations: [
    {
      id: 'a-1',
      sales_order_line_id: 'l-1',
      warehouse_id: 'w-1',
      warehouse_code: 'W001',
      warehouse_name: '東京倉庫',
      product_id: 'p-1',
      quantity: 7,
      status: 'active',
    },
    {
      id: 'a-2',
      sales_order_line_id: 'l-1',
      warehouse_id: 'w-2',
      warehouse_code: 'W002',
      warehouse_name: '大阪倉庫',
      product_id: 'p-1',
      quantity: 3,
      status: 'released',
    },
  ],
};

function LocationDisplay() {
  const location = useLocation();
  return <div data-testid="location">{location.search}</div>;
}

function renderPage(me: Me = WAREHOUSE_ME, initialEntry = '/shipments') {
  return render(
    <MemoryRouter initialEntries={[initialEntry]}>
      <Routes>
        <Route
          path="/shipments"
          element={
            <>
              <ShipmentsPage me={me} />
              <LocationDisplay />
            </>
          }
        />
        <Route path="/shipments/:id" element={<p>出荷詳細へ遷移しました</p>} />
      </Routes>
    </MemoryRouter>,
  );
}

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('ShipmentsPage', () => {
  it('出荷一覧に番号・受注番号・取引先・出荷日・状態と詳細リンクを表示する', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/shipments', () =>
        HttpResponse.json({ items: [SHIPMENT_SUMMARY], next_cursor: null }),
      ),
    );

    // Act
    renderPage();

    // Assert
    const row = (await screen.findByText('SH-202701-0001')).closest('tr')!;
    expect(within(row).getByText('SO-202701-0001')).toBeInTheDocument();
    expect(within(row).getByText('株式会社サンプル商事')).toBeInTheDocument();
    expect(within(row).getByText('2027-01-06')).toBeInTheDocument();
    expect(within(row).getByText('下書き')).toBeInTheDocument();
    expect(within(row).getByRole('link', { name: 'SH-202701-0001' })).toHaveAttribute(
      'href',
      '/shipments/sh-1',
    );
  });

  it('URL の状態で絞り込み、変更するとクエリを更新して取得し直す', async () => {
    // Arrange
    const user = userEvent.setup();
    const requestedUrls: string[] = [];
    server.use(
      http.get('/api/v1/shipments', ({ request }) => {
        requestedUrls.push(request.url);
        return HttpResponse.json({ items: [SHIPMENT_SUMMARY], next_cursor: null });
      }),
    );
    renderPage(ADMIN_ME, '/shipments?status=shipped');

    // Assert
    expect(await screen.findByText('SH-202701-0001')).toBeInTheDocument();
    expect(screen.getByLabelText('状態')).toHaveValue('shipped');
    expect(new URL(requestedUrls[0]).searchParams.get('status')).toBe('shipped');

    // Act
    await user.selectOptions(screen.getByLabelText('状態'), 'draft');

    // Assert
    expect(await screen.findByTestId('location')).toHaveTextContent('?status=draft');
    await waitFor(() => {
      const last = new URL(requestedUrls[requestedUrls.length - 1]);
      expect(last.searchParams.get('status')).toBe('draft');
    });
  });

  it('一覧が空のときは受注から出荷を作る案内を出す', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/shipments', () =>
        HttpResponse.json({ items: [], next_cursor: null }),
      ),
    );

    // Act
    renderPage();

    // Assert
    expect(await screen.findByText('出荷がまだありません')).toBeInTheDocument();
    expect(screen.getByText(/「受注から出荷を作る」から/)).toBeInTheDocument();
  });

  it('受注を読み込むと有効な引当だけを表示し、出荷を作成すると POST して詳細へ遷移する', async () => {
    // Arrange
    const user = userEvent.setup();
    const posted: unknown[] = [];
    server.use(
      http.get('/api/v1/shipments', () =>
        HttpResponse.json({ items: [], next_cursor: null }),
      ),
      http.get('/api/v1/sales-orders/so-1', () => HttpResponse.json(ORDER_FOR_SHIPMENT)),
      http.post('/api/v1/shipments', async ({ request }) => {
        posted.push(await request.json());
        return HttpResponse.json({ ...SHIPMENT_SUMMARY, id: 'sh-9' }, { status: 201 });
      }),
    );
    renderPage();
    await screen.findByText('出荷がまだありません');

    // Act
    await user.type(screen.getByLabelText('受注 ID'), 'so-1');
    await user.click(screen.getByRole('button', { name: '受注を読み込む' }));
    expect(await screen.findByText(/SO-202701-0001/)).toBeInTheDocument();
    expect(screen.getByText('W001 東京倉庫')).toBeInTheDocument();
    expect(screen.queryByText('W002 大阪倉庫')).not.toBeInTheDocument();
    expect(screen.getByLabelText('ボルト M6(東京倉庫) の出荷数量')).toHaveValue(7);
    await user.click(screen.getByRole('button', { name: '出荷を作成する' }));

    // Assert
    expect(await screen.findByText('出荷詳細へ遷移しました')).toBeInTheDocument();
    expect(posted).toHaveLength(1);
    expect(posted[0]).toMatchObject({
      sales_order_id: 'so-1',
      lines: [{ sales_order_line_id: 'l-1', warehouse_id: 'w-1', quantity: 7 }],
    });
  });

  it('受注が見つからないときは 404 のメッセージを出す', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/shipments', () =>
        HttpResponse.json({ items: [], next_cursor: null }),
      ),
      http.get('/api/v1/sales-orders/missing', () =>
        HttpResponse.json(
          { error: { code: 'not_found', message: '見つかりません', details: [] } },
          { status: 404 },
        ),
      ),
    );
    renderPage();
    await screen.findByText('出荷がまだありません');

    // Act
    await user.type(screen.getByLabelText('受注 ID'), 'missing');
    await user.click(screen.getByRole('button', { name: '受注を読み込む' }));

    // Assert
    expect(await screen.findByRole('alert')).toHaveTextContent('受注が見つかりません');
  });

  it('下書きの受注からは出荷を作れない旨を出す', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/shipments', () =>
        HttpResponse.json({ items: [], next_cursor: null }),
      ),
      http.get('/api/v1/sales-orders/so-1', () =>
        HttpResponse.json({ ...ORDER_FOR_SHIPMENT, status: 'draft' }),
      ),
    );
    renderPage();
    await screen.findByText('出荷がまだありません');

    // Act
    await user.type(screen.getByLabelText('受注 ID'), 'so-1');
    await user.click(screen.getByRole('button', { name: '受注を読み込む' }));

    // Assert
    expect(await screen.findByText('確認済みの受注だけから出荷を作れます')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '出荷を作成する' })).not.toBeInTheDocument();
  });

  it('出荷の作成で 422 insufficient_allocation が返ったらエラーを表示する', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/shipments', () =>
        HttpResponse.json({ items: [], next_cursor: null }),
      ),
      http.get('/api/v1/sales-orders/so-1', () => HttpResponse.json(ORDER_FOR_SHIPMENT)),
      http.post('/api/v1/shipments', () =>
        HttpResponse.json(
          {
            error: {
              code: 'insufficient_allocation',
              message: '引当済の数量を超える出荷はできません',
              details: [{ field: 'quantity', reason: 'insufficient' }],
            },
          },
          { status: 422 },
        ),
      ),
    );
    renderPage();
    await screen.findByText('出荷がまだありません');

    // Act
    await user.type(screen.getByLabelText('受注 ID'), 'so-1');
    await user.click(screen.getByRole('button', { name: '受注を読み込む' }));
    await screen.findByLabelText('ボルト M6(東京倉庫) の出荷数量');
    await user.click(screen.getByRole('button', { name: '出荷を作成する' }));

    // Assert
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('引当済の数量を超える出荷はできません');
    expect(alert).toHaveTextContent('数量: 数量が足りません');
  });

  it('sales ロールが開いたときは権限がない旨を出す', () => {
    // Arrange & Act
    renderPage(SALES_ME);

    // Assert
    expect(screen.getByRole('alert')).toHaveTextContent('このページを表示する権限がありません');
  });
});
