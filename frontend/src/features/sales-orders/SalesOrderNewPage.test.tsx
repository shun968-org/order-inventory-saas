import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter, Route, Routes } from 'react-router';
import type { Me } from '../../api/client';
import { todayIso } from '../../lib/format';
import { server } from '../../test/server';
import type { SalesOrder } from './api';
import { SalesOrderNewPage } from './SalesOrderNewPage';

const ADMIN_ME: Me = {
  id: 'u-admin',
  tenant_id: 't1',
  email: 'admin@example.com',
  role: 'admin',
};

const SALES_ME: Me = {
  id: 'u-sales',
  tenant_id: 't1',
  email: 'sales@example.com',
  role: 'sales',
};

const CUSTOMERS = {
  items: [{ id: 'c-1', code: 'C001', name: '株式会社サンプル商事' }],
  next_cursor: null,
};

const PRODUCTS = {
  items: [
    { id: 'p-1', code: 'P001', name: 'ボルト M6', unit: '個', list_price: 500, tax_rate: 10 },
    { id: 'p-2', code: 'P002', name: 'ナット M6', unit: '個', list_price: 300, tax_rate: 10 },
  ],
  next_cursor: null,
};

const CREATED_ORDER: SalesOrder = {
  id: 'so-9',
  order_no: 'SO-202701-0009',
  customer_id: 'c-1',
  customer_code: 'C001',
  customer_name: '株式会社サンプル商事',
  ordered_on: '2027-01-05',
  requested_ship_on: '2027-01-20',
  status: 'draft',
  subtotal: 8000,
  tax: 800,
  total: 8800,
  lines: [],
  allocations: [],
  shipments: [],
  created_at: '2027-01-05T09:00:00Z',
  updated_at: '2027-01-05T09:00:00Z',
};

function renderPage(me: Me = ADMIN_ME) {
  return render(
    <MemoryRouter initialEntries={['/sales-orders/new']}>
      <Routes>
        <Route path="/sales-orders/new" element={<SalesOrderNewPage me={me} />} />
        <Route path="/sales-orders/:id" element={<p>受注詳細へ遷移しました</p>} />
      </Routes>
    </MemoryRouter>,
  );
}

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('SalesOrderNewPage', () => {
  it('admin は単価を入力でき、合計の目安を表示し、作成に成功すると詳細へ遷移する', async () => {
    // Arrange
    const user = userEvent.setup();
    const posted: unknown[] = [];
    server.use(
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/products', () => HttpResponse.json(PRODUCTS)),
      http.post('/api/v1/sales-orders', async ({ request }) => {
        posted.push(await request.json());
        return HttpResponse.json(CREATED_ORDER, { status: 201 });
      }),
    );
    renderPage(ADMIN_ME);
    await screen.findByLabelText('取引先');

    // Act
    expect(screen.getByLabelText('受注日')).toHaveValue(todayIso());
    await user.selectOptions(screen.getByLabelText('取引先'), 'c-1');
    fireEvent.change(screen.getByLabelText('出荷希望日(任意)'), {
      target: { value: '2027-01-20' },
    });
    await user.selectOptions(screen.getByLabelText('明細 1 の商品'), 'p-1');
    await user.clear(screen.getByLabelText('明細 1 の数量'));
    await user.type(screen.getByLabelText('明細 1 の数量'), '10');
    await user.type(screen.getByLabelText('明細 1 の単価(任意)'), '800');
    await user.click(screen.getByRole('button', { name: '行を追加' }));
    await user.selectOptions(screen.getByLabelText('明細 2 の商品'), 'p-2');
    await user.clear(screen.getByLabelText('明細 2 の数量'));
    await user.type(screen.getByLabelText('明細 2 の数量'), '2');
    expect(screen.getByText(/合計の目安\(税抜\): ¥8,000/)).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: '作成する' }));

    // Assert
    expect(await screen.findByText('受注詳細へ遷移しました')).toBeInTheDocument();
    expect(posted).toEqual([
      {
        customer_id: 'c-1',
        ordered_on: todayIso(),
        requested_ship_on: '2027-01-20',
        lines: [
          { product_id: 'p-1', quantity: 10, unit_price: 800 },
          { product_id: 'p-2', quantity: 2 },
        ],
      },
    ]);
  });

  it('sales には単価欄を出さず、単価は登録時に決まる旨を添える', async () => {
    // Arrange
    const user = userEvent.setup();
    const posted: unknown[] = [];
    server.use(
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/products', () => HttpResponse.json(PRODUCTS)),
      http.post('/api/v1/sales-orders', async ({ request }) => {
        posted.push(await request.json());
        return HttpResponse.json(CREATED_ORDER, { status: 201 });
      }),
    );
    renderPage(SALES_ME);
    await screen.findByLabelText('取引先');

    // Act
    expect(screen.queryByLabelText(/単価/)).not.toBeInTheDocument();
    expect(screen.getByText(/単価は登録時に決まります/)).toBeInTheDocument();
    await user.selectOptions(screen.getByLabelText('取引先'), 'c-1');
    await user.selectOptions(screen.getByLabelText('明細 1 の商品'), 'p-1');
    await user.click(screen.getByRole('button', { name: '作成する' }));

    // Assert
    expect(await screen.findByText('受注詳細へ遷移しました')).toBeInTheDocument();
    expect(posted).toEqual([
      {
        customer_id: 'c-1',
        ordered_on: todayIso(),
        requested_ship_on: null,
        lines: [{ product_id: 'p-1', quantity: 1 }],
      },
    ]);
  });

  it('取引先や商品が未選択なら項目ごとの誤りを出して送信しない', async () => {
    // Arrange
    const user = userEvent.setup();
    let posted = false;
    server.use(
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/products', () => HttpResponse.json(PRODUCTS)),
      http.post('/api/v1/sales-orders', () => {
        posted = true;
        return HttpResponse.json(CREATED_ORDER, { status: 201 });
      }),
    );
    renderPage(ADMIN_ME);
    await screen.findByLabelText('取引先');

    // Act
    await user.click(screen.getByRole('button', { name: '作成する' }));

    // Assert
    expect(screen.getByText('取引先を選択してください')).toBeInTheDocument();
    expect(screen.getByText('商品を選択してください')).toBeInTheDocument();
    expect(screen.getByLabelText('取引先')).toHaveAttribute('aria-invalid', 'true');
    expect(posted).toBe(false);
  });

  it('作成で validation_failed が返ったら API の details を表示する', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/products', () => HttpResponse.json(PRODUCTS)),
      http.post('/api/v1/sales-orders', () =>
        HttpResponse.json(
          {
            error: {
              code: 'validation_failed',
              message: '入力内容に誤りがあります',
              details: [{ field: 'quantity', reason: 'positive' }],
            },
          },
          { status: 400 },
        ),
      ),
    );
    renderPage(ADMIN_ME);
    await screen.findByLabelText('取引先');

    // Act
    await user.selectOptions(screen.getByLabelText('取引先'), 'c-1');
    await user.selectOptions(screen.getByLabelText('明細 1 の商品'), 'p-1');
    await user.click(screen.getByRole('button', { name: '作成する' }));

    // Assert
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('入力内容に誤りがあります');
    expect(alert).toHaveTextContent('数量: 1 以上の数を入力してください');
  });
});
