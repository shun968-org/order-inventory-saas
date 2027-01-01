import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router';
import type { Me } from '../../api/client';
import { server } from '../../test/server';
import type { Customer } from './api';
import { CustomersPage } from './CustomersPage';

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

const CUSTOMER_1: Customer = {
  id: 'c1',
  code: 'C0001',
  name: '株式会社サンプル商事',
  billing_address: '東京都千代田区 1-1-1',
  closing_day: 20,
  payment_terms_days: 30,
  credit_limit: 1000000,
  status: 'active',
  created_at: '2026-12-01T00:00:00Z',
  updated_at: '2026-12-01T00:00:00Z',
};

const CUSTOMER_2: Customer = {
  id: 'c2',
  code: 'C0002',
  name: '株式会社テスト物産',
  billing_address: '大阪府大阪市 2-2-2',
  closing_day: 31,
  payment_terms_days: 45,
  credit_limit: 500000,
  status: 'disabled',
  created_at: '2026-12-02T00:00:00Z',
  updated_at: '2026-12-02T00:00:00Z',
};

function renderPage(me: Me) {
  return render(
    <MemoryRouter>
      <CustomersPage me={me} />
    </MemoryRouter>,
  );
}

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('CustomersPage', () => {
  it('取引先一覧にコード・名前・与信限度額・締め日・状態・詳細リンクを表示する', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/customers', () =>
        HttpResponse.json({ items: [CUSTOMER_1, CUSTOMER_2], next_cursor: null }),
      ),
    );

    // Act
    renderPage(ADMIN_ME);

    // Assert
    const row = (await screen.findByText('株式会社サンプル商事')).closest('tr')!;
    expect(within(row).getByText('C0001')).toBeInTheDocument();
    expect(within(row).getByText('¥1,000,000')).toBeInTheDocument();
    expect(within(row).getByText('毎月 20 日')).toBeInTheDocument();
    expect(within(row).getByText('有効')).toBeInTheDocument();
    const detailLink = within(row).getByRole('link', { name: '詳細' });
    expect(detailLink).toHaveAttribute('href', '/customers/c1');
    const disabledRow = screen.getByText('株式会社テスト物産').closest('tr')!;
    expect(within(disabledRow).getByText('無効')).toBeInTheDocument();
  });

  it('warehouse には登録フォームも状態の切り替えボタンも出さない', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/customers', () =>
        HttpResponse.json({ items: [CUSTOMER_1], next_cursor: null }),
      ),
    );

    // Act
    renderPage(WAREHOUSE_ME);

    // Assert
    expect(await screen.findByText('株式会社サンプル商事')).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: '取引先を登録' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: /の状態を/ })).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: '詳細' })).toHaveAttribute('href', '/customers/c1');
  });

  it('sales は登録フォームから POST し、成功で一覧を再取得して通知を出す', async () => {
    // Arrange
    const user = userEvent.setup();
    const posted: unknown[] = [];
    let created = false;
    server.use(
      http.get('/api/v1/customers', () =>
        HttpResponse.json({
          items: created ? [CUSTOMER_1, CUSTOMER_2] : [CUSTOMER_1],
          next_cursor: null,
        }),
      ),
      http.post('/api/v1/customers', async ({ request }) => {
        posted.push(await request.json());
        created = true;
        return HttpResponse.json(CUSTOMER_2, { status: 201 });
      }),
    );
    renderPage(SALES_ME);
    await screen.findByText('株式会社サンプル商事');

    // Act
    await user.type(screen.getByLabelText('コード'), 'C0002');
    await user.type(screen.getByLabelText('名前'), '株式会社テスト物産');
    await user.type(screen.getByLabelText('請求先住所'), '大阪府大阪市 2-2-2');
    await user.clear(screen.getByLabelText('締め日'));
    await user.type(screen.getByLabelText('締め日'), '31');
    await user.clear(screen.getByLabelText('支払サイト日数'));
    await user.type(screen.getByLabelText('支払サイト日数'), '45');
    await user.clear(screen.getByLabelText('与信限度額'));
    await user.type(screen.getByLabelText('与信限度額'), '500000');
    await user.click(screen.getByRole('button', { name: '登録する' }));

    // Assert
    expect(await screen.findByText('C0002 株式会社テスト物産 を登録しました')).toBeInTheDocument();
    expect(posted).toEqual([
      {
        code: 'C0002',
        name: '株式会社テスト物産',
        billing_address: '大阪府大阪市 2-2-2',
        closing_day: 31,
        payment_terms_days: 45,
        credit_limit: 500000,
      },
    ]);
    expect(await screen.findByText('株式会社テスト物産')).toBeInTheDocument();
    expect(screen.getByLabelText('コード')).toHaveValue('');
  });

  it('登録で validation_failed が返ると該当項目の下に理由を出す', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/customers', () =>
        HttpResponse.json({ items: [CUSTOMER_1], next_cursor: null }),
      ),
      http.post('/api/v1/customers', () =>
        HttpResponse.json(
          {
            error: {
              code: 'validation_failed',
              message: '入力内容に誤りがあります',
              details: [{ field: 'closing_day', reason: 'out_of_range' }],
            },
          },
          { status: 400 },
        ),
      ),
    );
    renderPage(ADMIN_ME);
    await screen.findByText('株式会社サンプル商事');

    // Act
    await user.type(screen.getByLabelText('コード'), 'C0003');
    await user.type(screen.getByLabelText('名前'), '株式会社エラー');
    await user.type(screen.getByLabelText('請求先住所'), '東京都新宿区 3-3-3');
    await user.click(screen.getByRole('button', { name: '登録する' }));

    // Assert
    expect(await screen.findByText('範囲外の値です')).toBeInTheDocument();
    expect(screen.getByLabelText('締め日')).toHaveAttribute('aria-invalid', 'true');
  });

  it('状態を切り替えると PATCH し、表示と通知を更新する', async () => {
    // Arrange
    const user = userEvent.setup();
    const patched: unknown[] = [];
    server.use(
      http.get('/api/v1/customers', () =>
        HttpResponse.json({ items: [CUSTOMER_1], next_cursor: null }),
      ),
      http.patch('/api/v1/customers/c1', async ({ request }) => {
        patched.push(await request.json());
        return HttpResponse.json({ ...CUSTOMER_1, status: 'disabled' });
      }),
    );
    renderPage(ADMIN_ME);
    const toggle = await screen.findByRole('button', {
      name: 'C0001 の状態を無効にする',
    });

    // Act
    await user.click(toggle);

    // Assert
    expect(
      await screen.findByText('C0001 株式会社サンプル商事 を無効にしました'),
    ).toBeInTheDocument();
    expect(patched).toEqual([{ status: 'disabled' }]);
    const row = screen.getByText('C0001').closest('tr')!;
    expect(within(row).getByText('無効')).toHaveClass('status-badge');
    expect(
      within(row).getByRole('button', { name: 'C0001 の状態を有効にする' }),
    ).toHaveTextContent('有効化');
  });

  it('続きのページがあるときは続きを読み込むで追加できる', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/customers', ({ request }) => {
        const cursor = new URL(request.url).searchParams.get('cursor');
        if (cursor === 'c1') {
          return HttpResponse.json({ items: [CUSTOMER_2], next_cursor: null });
        }
        return HttpResponse.json({ items: [CUSTOMER_1], next_cursor: 'c1' });
      }),
    );
    renderPage(ADMIN_ME);
    await screen.findByText('株式会社サンプル商事');

    // Act
    await user.click(screen.getByRole('button', { name: '続きを読み込む' }));

    // Assert
    expect(await screen.findByText('株式会社テスト物産')).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: '続きを読み込む' })).not.toBeInTheDocument(),
    );
  });

  it('一覧が空のときは次にできる操作の案内を出す', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/customers', () => HttpResponse.json({ items: [], next_cursor: null })),
    );

    // Act
    renderPage(ADMIN_ME);

    // Assert
    expect(await screen.findByText('登録されている取引先がまだありません')).toBeInTheDocument();
    expect(
      screen.getByText('上の「取引先を登録」フォームから取引先を登録できます'),
    ).toBeInTheDocument();
  });
});
