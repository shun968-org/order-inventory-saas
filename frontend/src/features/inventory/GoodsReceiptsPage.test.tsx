import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router';
import type { Me } from '../../api/client';
import { todayIso } from '../../lib/format';
import { server } from '../../test/server';
import type { GoodsReceipt } from './api';
import { GoodsReceiptsPage } from './GoodsReceiptsPage';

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

const WAREHOUSE_ME: Me = {
  id: 'u-wh',
  tenant_id: 't1',
  email: 'warehouse@example.com',
  role: 'warehouse',
};

const WAREHOUSES = [{ id: 'w1', code: 'W0001', name: '東京倉庫' }];
const PRODUCTS = [{ id: 'p1', code: 'P0001', name: 'ボールペン 黒', unit: '本' }];

const RECEIPT: GoodsReceipt = {
  id: 'g1',
  warehouse_id: 'w1',
  product_id: 'p1',
  quantity: 20,
  received_on: '2027-01-01',
  note: '初回入荷',
  created_by: 'u-admin',
  created_at: '2027-01-01T10:00:00Z',
};

function mockOptions() {
  return [
    http.get('/api/v1/warehouses', () =>
      HttpResponse.json({ items: WAREHOUSES, next_cursor: null }),
    ),
    http.get('/api/v1/products', () => HttpResponse.json({ items: PRODUCTS, next_cursor: null })),
  ];
}

function renderPage(me: Me) {
  return render(
    <MemoryRouter initialEntries={['/goods-receipts']}>
      <GoodsReceiptsPage me={me} />
    </MemoryRouter>,
  );
}

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('GoodsReceiptsPage', () => {
  it('sales は履歴を閲覧できるが登録フォームは出ない', async () => {
    // Arrange
    server.use(
      ...mockOptions(),
      http.get('/api/v1/goods-receipts', () =>
        HttpResponse.json({ items: [RECEIPT], next_cursor: null }),
      ),
    );

    // Act
    renderPage(SALES_ME);

    // Assert
    const row = (await screen.findByText('初回入荷')).closest('tr')!;
    expect(within(row).getByText('2027-01-01')).toBeInTheDocument();
    expect(within(row).getByText('W0001 東京倉庫')).toBeInTheDocument();
    expect(within(row).getByText('P0001 ボールペン 黒')).toBeInTheDocument();
    expect(within(row).getByText('20 本')).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: '入荷を登録' })).not.toBeInTheDocument();
  });

  it('warehouse はフォームから入荷を登録でき、入荷日の既定値は今日で、POST 後に通知と一覧更新がある', async () => {
    // Arrange
    const user = userEvent.setup();
    const posted: unknown[] = [];
    let created = false;
    server.use(
      ...mockOptions(),
      http.get('/api/v1/goods-receipts', () =>
        HttpResponse.json({
          items: created ? [RECEIPT] : [],
          next_cursor: null,
        }),
      ),
      http.post('/api/v1/goods-receipts', async ({ request }) => {
        posted.push(await request.json());
        created = true;
        return HttpResponse.json(RECEIPT, { status: 201 });
      }),
    );
    renderPage(WAREHOUSE_ME);
    expect(await screen.findByText('入荷の履歴がまだありません')).toBeInTheDocument();
    await screen.findByRole('option', { name: 'W0001 東京倉庫' });

    // Assert: 入荷日の既定値は今日
    expect(screen.getByLabelText('入荷日')).toHaveValue(todayIso());

    // Act
    await user.selectOptions(screen.getByLabelText('倉庫'), 'w1');
    await user.selectOptions(screen.getByLabelText('商品'), 'p1');
    await user.type(screen.getByLabelText('数量'), '20');
    await user.type(screen.getByLabelText('備考'), '初回入荷');
    await user.click(screen.getByRole('button', { name: '入荷を登録する' }));

    // Assert
    expect(
      await screen.findByText('W0001 東京倉庫 に P0001 ボールペン 黒 を 20 本 入荷しました'),
    ).toBeInTheDocument();
    expect(posted).toEqual([
      {
        warehouse_id: 'w1',
        product_id: 'p1',
        quantity: 20,
        received_on: todayIso(),
        note: '初回入荷',
      },
    ]);
    expect(await screen.findByText('初回入荷')).toBeInTheDocument();
    expect(screen.getByLabelText('数量')).toHaveValue(null);
  });

  it('登録で validation_failed が返ると該当項目の下に理由を出す', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      ...mockOptions(),
      http.get('/api/v1/goods-receipts', () => HttpResponse.json({ items: [], next_cursor: null })),
      http.post('/api/v1/goods-receipts', () =>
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
    await screen.findByText('入荷の履歴がまだありません');
    await screen.findByRole('option', { name: 'W0001 東京倉庫' });

    // Act
    await user.selectOptions(screen.getByLabelText('倉庫'), 'w1');
    await user.selectOptions(screen.getByLabelText('商品'), 'p1');
    await user.type(screen.getByLabelText('数量'), '5');
    await user.click(screen.getByRole('button', { name: '入荷を登録する' }));

    // Assert
    expect(await screen.findByText('1 以上の数を入力してください')).toBeInTheDocument();
    expect(screen.getByLabelText('数量')).toHaveAttribute('aria-invalid', 'true');
  });

  it('履歴の取得に失敗したらエラーを出し、再試行で読み込み直せる', async () => {
    // Arrange
    const user = userEvent.setup();
    let calls = 0;
    server.use(
      ...mockOptions(),
      http.get('/api/v1/goods-receipts', () => {
        calls += 1;
        if (calls === 1) {
          return HttpResponse.json(
            { error: { code: 'internal', message: 'サーバーでエラーが発生しました', details: [] } },
            { status: 500 },
          );
        }
        return HttpResponse.json({ items: [RECEIPT], next_cursor: null });
      }),
    );
    renderPage(SALES_ME);

    // Act
    expect(await screen.findByRole('alert')).toHaveTextContent('サーバーでエラーが発生しました');
    await user.click(screen.getByRole('button', { name: '再試行' }));

    // Assert
    expect(await screen.findByText('初回入荷')).toBeInTheDocument();
  });
});
