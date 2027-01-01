import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router';
import type { Me } from '../../api/client';
import { server } from '../../test/server';
import type { StockAdjustment } from './api';
import { StockAdjustmentsPage } from './StockAdjustmentsPage';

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

const ADJUSTMENT: StockAdjustment = {
  id: 's1',
  warehouse_id: 'w1',
  product_id: 'p1',
  on_hand_before: 20,
  on_hand_after: 18,
  reason: '棚卸差異',
  created_by: 'u-wh',
  created_at: '2027-01-02T10:00:00Z',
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
    <MemoryRouter initialEntries={['/stock-adjustments']}>
      <StockAdjustmentsPage me={me} />
    </MemoryRouter>,
  );
}

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('StockAdjustmentsPage', () => {
  it('sales は履歴を閲覧できるが登録フォームは出ない', async () => {
    // Arrange
    server.use(
      ...mockOptions(),
      http.get('/api/v1/stock-adjustments', () =>
        HttpResponse.json({ items: [ADJUSTMENT], next_cursor: null }),
      ),
    );

    // Act
    renderPage(SALES_ME);

    // Assert
    const row = (await screen.findByText('棚卸差異')).closest('tr')!;
    expect(within(row).getByText('W0001 東京倉庫')).toBeInTheDocument();
    expect(within(row).getByText('P0001 ボールペン 黒')).toBeInTheDocument();
    expect(within(row).getByText('20 本')).toBeInTheDocument();
    expect(within(row).getByText('18 本')).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: '棚卸調整を登録' })).not.toBeInTheDocument();
  });

  it('warehouse はフォームから調整を登録でき、POST 後に通知と一覧更新がある', async () => {
    // Arrange
    const user = userEvent.setup();
    const posted: unknown[] = [];
    let created = false;
    server.use(
      ...mockOptions(),
      http.get('/api/v1/stock-adjustments', () =>
        HttpResponse.json({
          items: created ? [ADJUSTMENT] : [],
          next_cursor: null,
        }),
      ),
      http.post('/api/v1/stock-adjustments', async ({ request }) => {
        posted.push(await request.json());
        created = true;
        return HttpResponse.json(ADJUSTMENT, { status: 201 });
      }),
    );
    renderPage(WAREHOUSE_ME);
    expect(await screen.findByText('棚卸調整の履歴がまだありません')).toBeInTheDocument();
    await screen.findByRole('option', { name: 'W0001 東京倉庫' });

    // Act
    await user.selectOptions(screen.getByLabelText('倉庫'), 'w1');
    await user.selectOptions(screen.getByLabelText('商品'), 'p1');
    await user.type(screen.getByLabelText('調整後の実在庫'), '18');
    await user.type(screen.getByLabelText('理由'), '棚卸差異');
    await user.click(screen.getByRole('button', { name: '棚卸調整を登録する' }));

    // Assert
    expect(
      await screen.findByText(
        'W0001 東京倉庫 の P0001 ボールペン 黒 の実在庫を 20 から 18 に調整しました',
      ),
    ).toBeInTheDocument();
    expect(posted).toEqual([
      { warehouse_id: 'w1', product_id: 'p1', on_hand_after: 18, reason: '棚卸差異' },
    ]);
    expect(await screen.findByText('棚卸差異')).toBeInTheDocument();
    expect(screen.getByLabelText('理由')).toHaveValue('');
  });

  it('登録で validation_failed が返ると該当項目の下に理由を出す', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      ...mockOptions(),
      http.get('/api/v1/stock-adjustments', () =>
        HttpResponse.json({ items: [], next_cursor: null }),
      ),
      http.post('/api/v1/stock-adjustments', () =>
        HttpResponse.json(
          {
            error: {
              code: 'validation_failed',
              message: '入力内容に誤りがあります',
              details: [{ field: 'reason', reason: 'too_long' }],
            },
          },
          { status: 400 },
        ),
      ),
    );
    renderPage(ADMIN_ME);
    await screen.findByText('棚卸調整の履歴がまだありません');
    await screen.findByRole('option', { name: 'W0001 東京倉庫' });

    // Act
    await user.selectOptions(screen.getByLabelText('倉庫'), 'w1');
    await user.selectOptions(screen.getByLabelText('商品'), 'p1');
    await user.type(screen.getByLabelText('調整後の実在庫'), '10');
    await user.type(screen.getByLabelText('理由'), '長い理由');
    await user.click(screen.getByRole('button', { name: '棚卸調整を登録する' }));

    // Assert
    expect(await screen.findByText('長すぎます')).toBeInTheDocument();
    expect(screen.getByLabelText('理由')).toHaveAttribute('aria-invalid', 'true');
  });
});
