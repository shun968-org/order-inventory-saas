import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import type { Me } from '../../api/client';
import { server } from '../../test/server';
import type { Product } from './api';
import { ProductsPage } from './ProductsPage';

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

const PRODUCT_1: Product = {
  id: 'p1',
  code: 'P0001',
  name: 'ボールペン 黒',
  unit: '本',
  list_price: 120,
  tax_rate: 10,
  status: 'active',
  created_at: '2026-12-01T00:00:00Z',
  updated_at: '2026-12-01T00:00:00Z',
};

const PRODUCT_2: Product = {
  id: 'p2',
  code: 'P0002',
  name: 'お茶 500ml',
  unit: '本',
  list_price: 150,
  tax_rate: 8,
  status: 'disabled',
  created_at: '2026-12-02T00:00:00Z',
  updated_at: '2026-12-02T00:00:00Z',
};

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('ProductsPage', () => {
  it('商品一覧にコード・名前・単位・標準単価・税区分・状態を表示する', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/products', () =>
        HttpResponse.json({ items: [PRODUCT_1, PRODUCT_2], next_cursor: null }),
      ),
    );

    // Act
    render(<ProductsPage me={ADMIN_ME} />);

    // Assert
    const row = (await screen.findByText('ボールペン 黒')).closest('tr')!;
    expect(within(row).getByText('P0001')).toBeInTheDocument();
    expect(within(row).getByText('本')).toBeInTheDocument();
    expect(within(row).getByText('¥120')).toBeInTheDocument();
    expect(within(row).getByText('標準 10%')).toBeInTheDocument();
    expect(within(row).getByText('有効')).toBeInTheDocument();
    const row2 = screen.getByText('お茶 500ml').closest('tr')!;
    expect(within(row2).getByText('軽減 8%')).toBeInTheDocument();
    expect(within(row2).getByText('無効')).toBeInTheDocument();
  });

  it('sales には登録フォームも編集ボタンも出さない', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/products', () =>
        HttpResponse.json({ items: [PRODUCT_1], next_cursor: null }),
      ),
    );

    // Act
    render(<ProductsPage me={SALES_ME} />);

    // Assert
    expect(await screen.findByText('ボールペン 黒')).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: '商品を登録' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '編集' })).not.toBeInTheDocument();
  });

  it('admin は商品を登録でき、POST のあと一覧を再取得して通知を出す', async () => {
    // Arrange
    const user = userEvent.setup();
    const posted: unknown[] = [];
    let created = false;
    server.use(
      http.get('/api/v1/products', () =>
        HttpResponse.json({
          items: created ? [PRODUCT_1, PRODUCT_2] : [PRODUCT_1],
          next_cursor: null,
        }),
      ),
      http.post('/api/v1/products', async ({ request }) => {
        posted.push(await request.json());
        created = true;
        return HttpResponse.json(PRODUCT_2, { status: 201 });
      }),
    );
    render(<ProductsPage me={ADMIN_ME} />);
    await screen.findByText('ボールペン 黒');

    // Act
    await user.type(screen.getByLabelText('コード'), 'P0002');
    await user.type(screen.getByLabelText('名前'), 'お茶 500ml');
    await user.type(screen.getByLabelText('単位'), '本');
    await user.type(screen.getByLabelText('標準単価'), '150');
    await user.selectOptions(screen.getByLabelText('税区分'), '8');
    await user.click(screen.getByRole('button', { name: '登録する' }));

    // Assert
    expect(await screen.findByText('P0002 お茶 500ml を登録しました')).toBeInTheDocument();
    expect(posted).toEqual([
      { code: 'P0002', name: 'お茶 500ml', unit: '本', list_price: 150, tax_rate: 8 },
    ]);
    expect(await screen.findByText('お茶 500ml')).toBeInTheDocument();
  });

  it('登録で validation_failed が返ると理由を表示する', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/products', () =>
        HttpResponse.json({ items: [PRODUCT_1], next_cursor: null }),
      ),
      http.post('/api/v1/products', () =>
        HttpResponse.json(
          {
            error: {
              code: 'validation_failed',
              message: '入力内容に誤りがあります',
              details: [{ field: 'code', reason: 'already_exists' }],
            },
          },
          { status: 400 },
        ),
      ),
    );
    render(<ProductsPage me={ADMIN_ME} />);
    await screen.findByText('ボールペン 黒');

    // Act
    await user.type(screen.getByLabelText('コード'), 'P0001');
    await user.type(screen.getByLabelText('名前'), '重複商品');
    await user.type(screen.getByLabelText('単位'), '個');
    await user.type(screen.getByLabelText('標準単価'), '100');
    await user.click(screen.getByRole('button', { name: '登録する' }));

    // Assert
    expect(await screen.findByText('すでに使われています')).toBeInTheDocument();
    expect(screen.getByLabelText('コード')).toHaveAttribute('aria-invalid', 'true');
  });

  it('行を編集して保存すると PATCH し、一覧の表示と通知を更新する', async () => {
    // Arrange
    const user = userEvent.setup();
    const patched: unknown[] = [];
    server.use(
      http.get('/api/v1/products', () =>
        HttpResponse.json({ items: [PRODUCT_1], next_cursor: null }),
      ),
      http.patch('/api/v1/products/p1', async ({ request }) => {
        patched.push(await request.json());
        return HttpResponse.json({
          ...PRODUCT_1,
          name: 'ボールペン 赤',
          list_price: 130,
          tax_rate: 8,
          status: 'disabled',
        });
      }),
    );
    render(<ProductsPage me={ADMIN_ME} />);
    await screen.findByText('ボールペン 黒');

    // Act
    await user.click(screen.getByRole('button', { name: '編集' }));
    const nameInput = screen.getByLabelText('P0001 の名前');
    await user.clear(nameInput);
    await user.type(nameInput, 'ボールペン 赤');
    const priceInput = screen.getByLabelText('P0001 の標準単価');
    await user.clear(priceInput);
    await user.type(priceInput, '130');
    await user.selectOptions(screen.getByLabelText('P0001 の税区分'), '8');
    await user.selectOptions(screen.getByLabelText('P0001 の状態'), 'disabled');
    await user.click(screen.getByRole('button', { name: '保存' }));

    // Assert
    expect(await screen.findByText('P0001 ボールペン 赤 を更新しました')).toBeInTheDocument();
    expect(patched).toEqual([
      { name: 'ボールペン 赤', unit: '本', list_price: 130, tax_rate: 8, status: 'disabled' },
    ]);
    const row = screen.getByText('ボールペン 赤').closest('tr')!;
    expect(within(row).getByText('¥130')).toBeInTheDocument();
    expect(within(row).getByText('軽減 8%')).toBeInTheDocument();
    expect(within(row).getByText('無効')).toBeInTheDocument();
  });

  it('一覧が空のときは次にできる操作の案内を出す', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/products', () => HttpResponse.json({ items: [], next_cursor: null })),
    );

    // Act
    render(<ProductsPage me={ADMIN_ME} />);

    // Assert
    expect(await screen.findByText('登録されている商品がまだありません')).toBeInTheDocument();
    expect(
      screen.getByText('上の「商品を登録」フォームから商品を登録できます'),
    ).toBeInTheDocument();
  });
});
