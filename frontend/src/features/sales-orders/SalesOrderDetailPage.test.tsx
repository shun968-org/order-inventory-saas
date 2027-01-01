import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter, Route, Routes } from 'react-router';
import type { Me } from '../../api/client';
import { server } from '../../test/server';
import type { SalesOrder } from './api';
import { SalesOrderDetailPage } from './SalesOrderDetailPage';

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
    { id: 'p-1', code: 'P001', name: 'ボルト M6', unit: '個', list_price: 1000, tax_rate: 10 },
  ],
  next_cursor: null,
};

const BASE_ORDER: SalesOrder = {
  id: 'so-1',
  order_no: 'SO-202701-0001',
  customer_id: 'c-1',
  customer_code: 'C001',
  customer_name: '株式会社サンプル商事',
  ordered_on: '2027-01-05',
  requested_ship_on: '2027-01-10',
  status: 'draft',
  subtotal: 10000,
  tax: 1000,
  total: 11000,
  lines: [
    {
      id: 'l-1',
      line_no: 1,
      product_id: 'p-1',
      product_code: 'P001',
      product_name: 'ボルト M6',
      unit: '個',
      quantity: 10,
      unit_price: 1000,
      tax_rate: 10,
      amount: 10000,
      allocated_quantity: 0,
      shipped_quantity: 0,
      backordered_quantity: 0,
    },
  ],
  allocations: [],
  shipments: [],
  created_at: '2027-01-05T09:00:00Z',
  updated_at: '2027-01-05T09:00:00Z',
};

const CONFIRMED_ORDER: SalesOrder = {
  ...BASE_ORDER,
  status: 'confirmed',
  lines: [
    {
      ...BASE_ORDER.lines[0],
      allocated_quantity: 7,
      backordered_quantity: 3,
    },
  ],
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
  ],
};

function renderPage(me: Me = ADMIN_ME) {
  return render(
    <MemoryRouter initialEntries={['/sales-orders/so-1']}>
      <Routes>
        <Route path="/sales-orders/:id" element={<SalesOrderDetailPage me={me} />} />
      </Routes>
    </MemoryRouter>,
  );
}

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('SalesOrderDetailPage', () => {
  it('下書きの受注で基本情報・明細・操作ボタン・編集フォームを表示する', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/sales-orders/so-1', () => HttpResponse.json(BASE_ORDER)),
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/products', () => HttpResponse.json(PRODUCTS)),
    );

    // Act
    renderPage();

    // Assert
    expect(await screen.findByText('SO-202701-0001')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: '受注詳細' })).toBeInTheDocument();
    const lineRow = screen.getByText('ボルト M6', { selector: 'td' }).closest('tr')!;
    expect(within(lineRow).getByText('10 個')).toBeInTheDocument();
    expect(within(lineRow).getByText('¥1,000')).toBeInTheDocument();
    expect(within(lineRow).getByText('10%')).toBeInTheDocument();
    expect(within(lineRow).getByText('¥10,000')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '確認する' })).toBeEnabled();
    expect(screen.getByRole('button', { name: '取消' })).toBeEnabled();
    expect(await screen.findByLabelText('明細 1 の商品')).toHaveValue('p-1');
    expect(screen.getByLabelText('明細 1 の単価(任意)')).toHaveValue(1000);
  });

  it('確認済みの受注は確認ボタンを押せず理由を添え、取消は押せる', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/sales-orders/so-1', () => HttpResponse.json(CONFIRMED_ORDER)),
    );

    // Act
    renderPage();

    // Assert
    expect(await screen.findByRole('heading', { name: '引当の内訳' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '確認する' })).toBeDisabled();
    expect(screen.getByText('すでに確認済みです')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '取消' })).toBeEnabled();
    expect(screen.queryByLabelText('明細 1 の商品')).not.toBeInTheDocument();
  });

  it('確認で未引当があるときはその数量を role="status" で知らせる', async () => {
    // Arrange
    const user = userEvent.setup();
    let confirmCalls = 0;
    server.use(
      http.get('/api/v1/sales-orders/so-1', () => HttpResponse.json(BASE_ORDER)),
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/products', () => HttpResponse.json(PRODUCTS)),
      http.post('/api/v1/sales-orders/so-1/confirm', () => {
        confirmCalls += 1;
        return HttpResponse.json(CONFIRMED_ORDER);
      }),
    );
    renderPage();
    const confirmButton = await screen.findByRole('button', { name: '確認する' });
    await screen.findByLabelText('明細 1 の商品');

    // Act
    await user.click(confirmButton);

    // Assert
    expect(await screen.findByRole('status')).toHaveTextContent(
      '確認しました。3 個は在庫不足のため未引当です',
    );
    expect(confirmCalls).toBe(1);
    expect(screen.getByRole('button', { name: '確認する' })).toBeDisabled();
    expect(screen.getByRole('button', { name: '取消' })).toBeEnabled();
    expect(screen.getByText('W001 東京倉庫')).toBeInTheDocument();
  });

  it('確認で 409 invalid_transition が返ったらエラーを表示する', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/sales-orders/so-1', () => HttpResponse.json(BASE_ORDER)),
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/products', () => HttpResponse.json(PRODUCTS)),
      http.post('/api/v1/sales-orders/so-1/confirm', () =>
        HttpResponse.json(
          {
            error: {
              code: 'invalid_transition',
              message: 'この状態からは確認できません',
              details: [{ field: 'status', reason: 'invalid_transition' }],
            },
          },
          { status: 409 },
        ),
      ),
    );
    renderPage();
    const confirmButton = await screen.findByRole('button', { name: '確認する' });
    await screen.findByLabelText('明細 1 の商品');

    // Act
    await user.click(confirmButton);

    // Assert
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('この状態からは確認できません');
    expect(alert).toHaveTextContent('status: この状態からは変更できません');
  });

  it('確認で 422 credit_limit_exceeded が返ったら限度額・未回収残高・今回の金額を出し、下書きのまま再試行できる', async () => {
    // Arrange
    const user = userEvent.setup();
    let confirmCalls = 0;
    server.use(
      http.get('/api/v1/sales-orders/so-1', () => HttpResponse.json(BASE_ORDER)),
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/products', () => HttpResponse.json(PRODUCTS)),
      http.post('/api/v1/sales-orders/so-1/confirm', () => {
        confirmCalls += 1;
        return HttpResponse.json(
          {
            error: {
              code: 'credit_limit_exceeded',
              message: '与信限度額を超えるため確認できません',
              details: [
                {
                  field: 'total',
                  reason: 'credit_limit',
                  limit: 1000000,
                  current: 900000,
                  requested: 250000,
                },
              ],
            },
          },
          { status: 422 },
        );
      }),
    );
    renderPage();
    const confirmButton = await screen.findByRole('button', { name: '確認する' });
    await screen.findByLabelText('明細 1 の商品');

    // Act
    await user.click(confirmButton);

    // Assert
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('与信限度額を超えるため確認できません');
    expect(alert).toHaveTextContent('与信限度額 ¥1,000,000');
    expect(alert).toHaveTextContent('未回収残高 ¥900,000');
    expect(alert).toHaveTextContent('今回の受注 ¥250,000');
    expect(confirmCalls).toBe(1);
    // 受注は下書きのままで、確認ボタンを再試行できる。
    expect(screen.getAllByText('下書き').length).toBeGreaterThan(0);
    expect(screen.getByRole('button', { name: '確認する' })).toBeEnabled();
  });

  it('取消は確認ダイアログを挟み、やめるで何も送らず、取り消すで POST して取消になる', async () => {
    // Arrange
    const user = userEvent.setup();
    let cancelCalls = 0;
    server.use(
      http.get('/api/v1/sales-orders/so-1', () => HttpResponse.json(CONFIRMED_ORDER)),
      http.post('/api/v1/sales-orders/so-1/cancel', () => {
        cancelCalls += 1;
        return HttpResponse.json({ ...CONFIRMED_ORDER, status: 'cancelled' });
      }),
    );
    renderPage();
    await screen.findByRole('heading', { name: '引当の内訳' });

    // Act
    await user.click(screen.getByRole('button', { name: '取消' }));

    // Assert
    const dialog = screen.getByRole('dialog');
    expect(dialog).toHaveTextContent('本当に取り消しますか');
    await user.click(within(dialog).getByRole('button', { name: 'やめる' }));
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(cancelCalls).toBe(0);

    // Act
    await user.click(screen.getByRole('button', { name: '取消' }));
    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '取り消す' }));

    // Assert
    expect(await screen.findByRole('status')).toHaveTextContent('受注を取り消しました');
    expect(cancelCalls).toBe(1);
    expect(screen.getByRole('button', { name: '確認する' })).toBeDisabled();
    expect(screen.getByRole('button', { name: '取消' })).toBeDisabled();
    expect(screen.getByText('取り消し済みです')).toBeInTheDocument();
  });

  it('出荷の一覧は admin にだけ詳細リンクを出し、sales には番号と状態だけを出す', async () => {
    // Arrange
    const shippedOrder: SalesOrder = {
      ...CONFIRMED_ORDER,
      status: 'partially_shipped',
      shipments: [
        { id: 'sh-1', shipment_no: 'SH-202701-0001', status: 'shipped', shipped_on: '2027-01-06' },
      ],
    };
    server.use(
      http.get('/api/v1/sales-orders/so-1', () => HttpResponse.json(shippedOrder)),
    );

    // Act
    const { unmount } = renderPage(ADMIN_ME);

    // Assert
    const adminLink = await screen.findByRole('link', { name: 'SH-202701-0001' });
    expect(adminLink).toHaveAttribute('href', '/shipments/sh-1');
    expect(screen.getByText('出荷済み')).toBeInTheDocument();
    unmount();

    // Act
    renderPage(SALES_ME);

    // Assert
    expect(await screen.findByText('SH-202701-0001')).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: 'SH-202701-0001' })).not.toBeInTheDocument();
  });

  it('下書きを編集して保存すると PATCH し、成功を通知する', async () => {
    // Arrange
    const user = userEvent.setup();
    const patched: unknown[] = [];
    server.use(
      http.get('/api/v1/sales-orders/so-1', () => HttpResponse.json(BASE_ORDER)),
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/products', () => HttpResponse.json(PRODUCTS)),
      http.patch('/api/v1/sales-orders/so-1', async ({ request }) => {
        patched.push(await request.json());
        return HttpResponse.json({
          ...BASE_ORDER,
          lines: [{ ...BASE_ORDER.lines[0], quantity: 5, amount: 5000 }],
        });
      }),
    );
    renderPage();
    const quantityInput = await screen.findByLabelText('明細 1 の数量');

    // Act
    await user.clear(quantityInput);
    await user.type(quantityInput, '5');
    await user.click(screen.getByRole('button', { name: '変更を保存' }));

    // Assert
    expect(await screen.findByRole('status')).toHaveTextContent('受注を更新しました');
    expect(patched).toEqual([
      {
        customer_id: 'c-1',
        ordered_on: '2027-01-05',
        requested_ship_on: '2027-01-10',
        lines: [{ product_id: 'p-1', quantity: 5, unit_price: 1000 }],
      },
    ]);
  });
});
