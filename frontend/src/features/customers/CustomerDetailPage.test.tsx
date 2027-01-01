import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter, Route, Routes } from 'react-router';
import type { Me } from '../../api/client';
import { server } from '../../test/server';
import type { Customer } from './api';
import { CustomerDetailPage } from './CustomerDetailPage';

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

const CUSTOMER: Customer = {
  id: 'c1',
  code: 'C0001',
  name: '株式会社サンプル商事',
  billing_address: '東京都千代田区 1-1-1',
  closing_day: 20,
  payment_terms_days: 30,
  credit_limit: 1000000,
  status: 'active',
  prices: [{ product_id: 'p1', unit_price: 800 }],
  created_at: '2026-12-01T00:00:00Z',
  updated_at: '2026-12-01T00:00:00Z',
};

const PRODUCTS = [
  { id: 'p1', code: 'P0001', name: 'ボールペン 黒', unit: '本', list_price: 100, tax_rate: 10 },
  { id: 'p2', code: 'P0002', name: 'ノート A5', unit: '冊', list_price: 200, tax_rate: 10 },
];

function renderPage(me: Me) {
  return render(
    <MemoryRouter initialEntries={['/customers/c1']}>
      <Routes>
        <Route path="/customers/:id" element={<CustomerDetailPage me={me} />} />
      </Routes>
    </MemoryRouter>,
  );
}

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('CustomerDetailPage', () => {
  it('基本情報と取引先別単価を表示し、admin は編集フォームを使える', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/customers/c1', () => HttpResponse.json(CUSTOMER)),
      http.get('/api/v1/products', () => HttpResponse.json({ items: PRODUCTS, next_cursor: null })),
    );

    // Act
    renderPage(ADMIN_ME);

    // Assert
    expect(await screen.findByRole('heading', { name: '取引先: 株式会社サンプル商事' })).toBeInTheDocument();
    expect(screen.getByText('東京都千代田区 1-1-1')).toBeInTheDocument();
    expect(screen.getByText('¥1,000,000')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: '基本情報を編集' })).toBeInTheDocument();
    expect(await screen.findByRole('heading', { name: '取引先別単価' })).toBeInTheDocument();
    expect(await screen.findByRole('combobox', { name: '単価 1 の商品' })).toHaveValue('p1');
    expect(screen.getByRole('spinbutton', { name: '単価 1 の金額' })).toHaveValue(800);
  });

  it('warehouse には編集フォームも単価の保存ボタンも出さない', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/customers/c1', () => HttpResponse.json(CUSTOMER)),
    );

    // Act
    renderPage(WAREHOUSE_ME);

    // Assert
    expect(await screen.findByText('東京都千代田区 1-1-1')).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: '基本情報を編集' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '単価を保存' })).not.toBeInTheDocument();
    expect(screen.getByText('¥800')).toBeInTheDocument();
  });

  it('基本情報を編集して保存すると PATCH し、通知を出す', async () => {
    // Arrange
    const user = userEvent.setup();
    const patched: unknown[] = [];
    server.use(
      http.get('/api/v1/customers/c1', () => HttpResponse.json(CUSTOMER)),
      http.get('/api/v1/products', () => HttpResponse.json({ items: PRODUCTS, next_cursor: null })),
      http.patch('/api/v1/customers/c1', async ({ request }) => {
        patched.push(await request.json());
        return HttpResponse.json({ ...CUSTOMER, name: '株式会社サンプル商事 新', credit_limit: 2000000 });
      }),
    );
    renderPage(ADMIN_ME);
    await screen.findByRole('heading', { name: '取引先: 株式会社サンプル商事' });

    // Act
    const nameInput = screen.getByLabelText('名前');
    await user.clear(nameInput);
    await user.type(nameInput, '株式会社サンプル商事 新');
    const creditInput = screen.getByLabelText('与信限度額');
    await user.clear(creditInput);
    await user.type(creditInput, '2000000');
    await user.click(screen.getByRole('button', { name: '変更を保存' }));

    // Assert
    expect(await screen.findByText('C0001 株式会社サンプル商事 新 の基本情報を保存しました')).toBeInTheDocument();
    expect(patched).toEqual([
      {
        name: '株式会社サンプル商事 新',
        billing_address: '東京都千代田区 1-1-1',
        closing_day: 20,
        payment_terms_days: 30,
        credit_limit: 2000000,
      },
    ]);
  });

  it('取引先別単価の行を追加・削除して一括保存すると PUT する', async () => {
    // Arrange
    const user = userEvent.setup();
    const put: unknown[] = [];
    server.use(
      http.get('/api/v1/customers/c1', () => HttpResponse.json(CUSTOMER)),
      http.get('/api/v1/products', () => HttpResponse.json({ items: PRODUCTS, next_cursor: null })),
      http.put('/api/v1/customers/c1/prices', async ({ request }) => {
        const body = (await request.json()) as { items: { product_id: string; unit_price: number }[] };
        put.push(body);
        return HttpResponse.json(body);
      }),
    );
    renderPage(ADMIN_ME);
    await screen.findByRole('combobox', { name: '単価 1 の商品' });

    // Act
    await user.click(screen.getByRole('button', { name: '行を追加' }));
    await user.selectOptions(screen.getByRole('combobox', { name: '単価 2 の商品' }), 'p2');
    await user.type(screen.getByRole('spinbutton', { name: '単価 2 の金額' }), '1200');
    await user.click(screen.getByRole('button', { name: '単価を保存' }));

    // Assert
    expect(await screen.findByText('C0001 の取引先別単価を保存しました')).toBeInTheDocument();
    expect(put).toEqual([
      {
        items: [
          { product_id: 'p1', unit_price: 800 },
          { product_id: 'p2', unit_price: 1200 },
        ],
      },
    ]);

    // Act: 2 行目を削除して保存し直す
    await user.click(screen.getByRole('button', { name: '単価 2 を削除' }));
    await user.click(screen.getByRole('button', { name: '単価を保存' }));

    // Assert
    await waitFor(() => expect(put).toHaveLength(2));
    expect(put[1]).toEqual({ items: [{ product_id: 'p1', unit_price: 800 }] });
  });

  it('読み込みに失敗したらエラーを出し、再試行で読み込み直せる', async () => {
    // Arrange
    const user = userEvent.setup();
    let calls = 0;
    server.use(
      http.get('/api/v1/customers/c1', () => {
        calls += 1;
        if (calls === 1) {
          return HttpResponse.json(
            { error: { code: 'internal', message: 'サーバーでエラーが発生しました', details: [] } },
            { status: 500 },
          );
        }
        return HttpResponse.json(CUSTOMER);
      }),
      http.get('/api/v1/products', () => HttpResponse.json({ items: PRODUCTS, next_cursor: null })),
    );
    renderPage(WAREHOUSE_ME);

    // Act
    expect(await screen.findByRole('alert')).toHaveTextContent('サーバーでエラーが発生しました');
    await user.click(screen.getByRole('button', { name: '再試行' }));

    // Assert
    expect(await screen.findByText('東京都千代田区 1-1-1')).toBeInTheDocument();
  });
});
