import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter, Route, Routes } from 'react-router';
import type { Me } from '../../api/client';
import { formatDateTime } from '../../lib/format';
import { server } from '../../test/server';
import type { Shipment } from './api';
import { ShipmentDetailPage } from './ShipmentDetailPage';

const WAREHOUSE_ME: Me = {
  id: 'u-wh',
  tenant_id: 't1',
  email: 'warehouse@example.com',
  role: 'warehouse',
};

const DRAFT_SHIPMENT: Shipment = {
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
  lines: [
    {
      id: 'sl-1',
      sales_order_line_id: 'l-1',
      warehouse_id: 'w-1',
      warehouse_code: 'W001',
      warehouse_name: '東京倉庫',
      product_id: 'p-1',
      product_code: 'P001',
      product_name: 'ボルト M6',
      unit: '個',
      quantity: 2,
    },
    {
      id: 'sl-2',
      sales_order_line_id: 'l-2',
      warehouse_id: 'w-1',
      warehouse_code: 'W001',
      warehouse_name: '東京倉庫',
      product_id: 'p-1',
      product_code: 'P001',
      product_name: 'ボルト M6',
      unit: '個',
      quantity: 3,
    },
    {
      id: 'sl-3',
      sales_order_line_id: 'l-3',
      warehouse_id: 'w-1',
      warehouse_code: 'W001',
      warehouse_name: '東京倉庫',
      product_id: 'p-2',
      product_code: 'P002',
      product_name: 'ナット M6',
      unit: '個',
      quantity: 10,
    },
    {
      id: 'sl-4',
      sales_order_line_id: 'l-4',
      warehouse_id: 'w-2',
      warehouse_code: 'W002',
      warehouse_name: '大阪倉庫',
      product_id: 'p-1',
      product_code: 'P001',
      product_name: 'ボルト M6',
      unit: '個',
      quantity: 4,
    },
  ],
};

const SHIPPED_SHIPMENT: Shipment = {
  ...DRAFT_SHIPMENT,
  status: 'shipped',
  shipped_by: 'warehouse@example.com',
  shipped_at: '2027-01-06T10:30:00Z',
  updated_at: '2027-01-06T10:35:00Z',
};

function renderPage() {
  return render(
    <MemoryRouter initialEntries={['/shipments/sh-1']}>
      <Routes>
        <Route path="/shipments/:id" element={<ShipmentDetailPage me={WAREHOUSE_ME} />} />
      </Routes>
    </MemoryRouter>,
  );
}

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('ShipmentDetailPage', () => {
  it('ピッキングリストを倉庫ごとにまとめ、同じ商品の数量を合計して表示する', async () => {
    // Arrange
    server.use(http.get('/api/v1/shipments/sh-1', () => HttpResponse.json(DRAFT_SHIPMENT)));

    // Act
    renderPage();

    // Assert
    expect(await screen.findByText('SH-202701-0001')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: '出荷詳細' })).toBeInTheDocument();
    expect(screen.getByText('SO-202701-0001')).toBeInTheDocument();
    const tokyo = screen.getByRole('heading', { name: 'W001 東京倉庫' }).closest('div')!;
    const tokyoRows = within(tokyo).getAllByRole('row').slice(1);
    expect(tokyoRows).toHaveLength(2);
    expect(tokyoRows[0]).toHaveTextContent('ボルト M6');
    expect(tokyoRows[0]).toHaveTextContent('5 個');
    expect(tokyoRows[1]).toHaveTextContent('ナット M6');
    expect(tokyoRows[1]).toHaveTextContent('10 個');
    const osakaGroup = screen.getByRole('heading', { name: 'W002 大阪倉庫' }).closest('div')!;
    expect(within(osakaGroup).getByText('ボルト M6')).toBeInTheDocument();
    expect(within(osakaGroup).getByText('4 個')).toBeInTheDocument();
  });

  it('出荷確定は確認ダイアログを挟み、確定すると POST して確定済みの表示になる', async () => {
    // Arrange
    const user = userEvent.setup();
    let shipCalls = 0;
    server.use(
      http.get('/api/v1/shipments/sh-1', () => HttpResponse.json(DRAFT_SHIPMENT)),
      http.post('/api/v1/shipments/sh-1/ship', () => {
        shipCalls += 1;
        return HttpResponse.json(SHIPPED_SHIPMENT);
      }),
    );
    renderPage();
    await screen.findByRole('heading', { name: 'W001 東京倉庫' });

    // Act
    await user.click(screen.getByRole('button', { name: '出荷確定' }));

    // Assert
    const dialog = screen.getByRole('dialog');
    expect(dialog).toHaveTextContent('本当に出荷を確定しますか');
    await user.click(within(dialog).getByRole('button', { name: 'やめる' }));
    expect(shipCalls).toBe(0);

    // Act
    await user.click(screen.getByRole('button', { name: '出荷確定' }));
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: '出荷を確定する' }),
    );

    // Assert
    expect(await screen.findByRole('status')).toHaveTextContent('出荷を確定しました');
    expect(shipCalls).toBe(1);
    expect(screen.getByText('この出荷は確定済みです。数量は変更できません。')).toBeInTheDocument();
    expect(screen.getByText(formatDateTime('2027-01-06T10:30:00Z'))).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '出荷確定' })).not.toBeInTheDocument();
  });

  it('下書きの数量を変えて保存すると PATCH し、成功を通知する', async () => {
    // Arrange
    const user = userEvent.setup();
    const patched: unknown[] = [];
    server.use(
      http.get('/api/v1/shipments/sh-1', () => HttpResponse.json(DRAFT_SHIPMENT)),
      http.patch('/api/v1/shipments/sh-1', async ({ request }) => {
        patched.push(await request.json());
        return HttpResponse.json({
          ...DRAFT_SHIPMENT,
          updated_at: '2027-01-06T09:05:00Z',
          lines: DRAFT_SHIPMENT.lines.map((line) =>
            line.id === 'sl-1' ? { ...line, quantity: 1 } : line,
          ),
        });
      }),
    );
    renderPage();
    const quantityInput = await screen.findByLabelText('明細 1 の数量(ボルト M6 / 東京倉庫)');

    // Act
    await user.clear(quantityInput);
    await user.type(quantityInput, '1');
    await user.click(screen.getByRole('button', { name: '数量を保存' }));

    // Assert
    expect(await screen.findByRole('status')).toHaveTextContent('出荷数量を保存しました');
    expect(patched).toEqual([
      {
        lines: [
          { sales_order_line_id: 'l-1', warehouse_id: 'w-1', quantity: 1 },
          { sales_order_line_id: 'l-2', warehouse_id: 'w-1', quantity: 3 },
          { sales_order_line_id: 'l-3', warehouse_id: 'w-1', quantity: 10 },
          { sales_order_line_id: 'l-4', warehouse_id: 'w-2', quantity: 4 },
        ],
      },
    ]);
  });

  it('出荷確定で 422 insufficient_allocation が返ったらエラーを表示する', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/shipments/sh-1', () => HttpResponse.json(DRAFT_SHIPMENT)),
      http.post('/api/v1/shipments/sh-1/ship', () =>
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
    await screen.findByRole('heading', { name: 'W001 東京倉庫' });

    // Act
    await user.click(screen.getByRole('button', { name: '出荷確定' }));
    await user.click(
      within(screen.getByRole('dialog')).getByRole('button', { name: '出荷を確定する' }),
    );

    // Assert
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('引当済の数量を超える出荷はできません');
    expect(alert).toHaveTextContent('数量: 数量が足りません');
    expect(screen.getByRole('button', { name: '出荷確定' })).toBeEnabled();
  });

  it('確定済みの出荷は出荷日時と出荷者を表示し、数量の変更フォームを出さない', async () => {
    // Arrange
    server.use(http.get('/api/v1/shipments/sh-1', () => HttpResponse.json(SHIPPED_SHIPMENT)));

    // Act
    renderPage();

    // Assert
    expect(await screen.findByText('この出荷は確定済みです。数量は変更できません。')).toBeInTheDocument();
    expect(screen.getByText('出荷確定済み')).toBeInTheDocument();
    expect(screen.getByText(formatDateTime('2027-01-06T10:30:00Z'))).toBeInTheDocument();
    expect(screen.getByText('warehouse@example.com')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '数量を保存' })).not.toBeInTheDocument();
  });
});
