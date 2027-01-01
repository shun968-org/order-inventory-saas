import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter, Route, Routes, useLocation } from 'react-router';
import type { Me } from '../../api/client';
import { server } from '../../test/server';
import type { SalesOrderSummary } from './api';
import { SalesOrdersPage } from './SalesOrdersPage';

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

const CUSTOMERS = {
  items: [{ id: 'c-1', code: 'C001', name: '株式会社サンプル商事' }],
  next_cursor: null,
};

const ORDER_SUMMARY: SalesOrderSummary = {
  id: 'so-1',
  order_no: 'SO-202701-0001',
  customer_id: 'c-1',
  customer_code: 'C001',
  customer_name: '株式会社サンプル商事',
  ordered_on: '2027-01-05',
  requested_ship_on: '2027-01-10',
  status: 'confirmed',
  subtotal: 10000,
  tax: 1000,
  total: 11000,
  created_at: '2027-01-05T09:00:00Z',
  updated_at: '2027-01-05T09:00:00Z',
};

function LocationDisplay() {
  const location = useLocation();
  return <div data-testid="location">{location.search}</div>;
}

function renderPage(me: Me = ADMIN_ME, initialEntry = '/sales-orders') {
  return render(
    <MemoryRouter initialEntries={[initialEntry]}>
      <Routes>
        <Route
          path="/sales-orders"
          element={
            <>
              <SalesOrdersPage me={me} />
              <LocationDisplay />
            </>
          }
        />
      </Routes>
    </MemoryRouter>,
  );
}

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('SalesOrdersPage', () => {
  it('受注一覧に受注番号・取引先・受注日・出荷希望日・状態・合計と詳細リンクを表示する', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/sales-orders', () =>
        HttpResponse.json({ items: [ORDER_SUMMARY], next_cursor: null }),
      ),
    );

    // Act
    renderPage();

    // Assert
    const row = (await screen.findByText('SO-202701-0001')).closest('tr')!;
    expect(within(row).getByText('株式会社サンプル商事')).toBeInTheDocument();
    expect(within(row).getByText('2027-01-05')).toBeInTheDocument();
    expect(within(row).getByText('2027-01-10')).toBeInTheDocument();
    expect(within(row).getByText('確認済み')).toBeInTheDocument();
    expect(within(row).getByText('¥11,000')).toBeInTheDocument();
    expect(within(row).getByRole('link', { name: 'SO-202701-0001' })).toHaveAttribute(
      'href',
      '/sales-orders/so-1',
    );
    expect(screen.getByRole('link', { name: '受注を新規作成' })).toHaveAttribute(
      'href',
      '/sales-orders/new',
    );
    expect(screen.getByRole('link', { name: 'CSV 取り込み' })).toHaveAttribute(
      'href',
      '/sales-orders/import',
    );
  });

  it('URL のクエリを絞り込みの初期値に使い、その条件で API を呼ぶ', async () => {
    // Arrange
    const requestedUrls: string[] = [];
    server.use(
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/sales-orders', ({ request }) => {
        requestedUrls.push(request.url);
        return HttpResponse.json({ items: [ORDER_SUMMARY], next_cursor: null });
      }),
    );

    // Act
    renderPage(
      SALES_ME,
      '/sales-orders?status=confirmed&customer_id=c-1&ordered_on_from=2027-01-01&ordered_on_to=2027-01-31',
    );

    // Assert
    expect(await screen.findByText('SO-202701-0001')).toBeInTheDocument();
    expect(screen.getByLabelText('状態')).toHaveValue('confirmed');
    expect(screen.getByLabelText('取引先')).toHaveValue('c-1');
    expect(screen.getByLabelText('受注日(開始)')).toHaveValue('2027-01-01');
    expect(screen.getByLabelText('受注日(終了)')).toHaveValue('2027-01-31');
    const url = new URL(requestedUrls[0]);
    expect(url.searchParams.get('status')).toBe('confirmed');
    expect(url.searchParams.get('customer_id')).toBe('c-1');
    expect(url.searchParams.get('ordered_on_from')).toBe('2027-01-01');
    expect(url.searchParams.get('ordered_on_to')).toBe('2027-01-31');
  });

  it('絞り込みを変えると URL のクエリを更新し、新しい条件で取得し直す', async () => {
    // Arrange
    const user = userEvent.setup();
    const requestedUrls: string[] = [];
    server.use(
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/sales-orders', ({ request }) => {
        requestedUrls.push(request.url);
        return HttpResponse.json({ items: [ORDER_SUMMARY], next_cursor: null });
      }),
    );
    renderPage();
    await screen.findByText('SO-202701-0001');

    // Act
    await user.selectOptions(screen.getByLabelText('状態'), 'draft');

    // Assert
    expect(await screen.findByTestId('location')).toHaveTextContent('?status=draft');
    await waitFor(() => {
      const last = new URL(requestedUrls[requestedUrls.length - 1]);
      expect(last.searchParams.get('status')).toBe('draft');
    });
  });

  it('一覧が空のときは新規作成への案内を出す', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/sales-orders', () =>
        HttpResponse.json({ items: [], next_cursor: null }),
      ),
    );

    // Act
    renderPage();

    // Assert
    expect(await screen.findByText('受注がまだありません')).toBeInTheDocument();
    expect(screen.getAllByRole('link', { name: '受注を新規作成' }).length).toBeGreaterThan(0);
  });

  it('一覧の取得に失敗したらエラーを出し、再試行で読み込み直せる', async () => {
    // Arrange
    const user = userEvent.setup();
    let calls = 0;
    server.use(
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/sales-orders', () => {
        calls += 1;
        if (calls === 1) {
          return HttpResponse.json(
            { error: { code: 'internal', message: 'サーバーでエラーが発生しました', details: [] } },
            { status: 500 },
          );
        }
        return HttpResponse.json({ items: [ORDER_SUMMARY], next_cursor: null });
      }),
    );
    renderPage();

    // Act
    expect(await screen.findByRole('alert')).toHaveTextContent('サーバーでエラーが発生しました');
    await user.click(screen.getByRole('button', { name: '再試行' }));

    // Assert
    expect(await screen.findByText('SO-202701-0001')).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('続きのページがあるときは続きを読み込むで追加できる', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/sales-orders', ({ request }) => {
        const cursor = new URL(request.url).searchParams.get('cursor');
        if (cursor === 'so-1') {
          return HttpResponse.json({
            items: [
              {
                ...ORDER_SUMMARY,
                id: 'so-2',
                order_no: 'SO-202701-0002',
                status: 'draft',
              },
            ],
            next_cursor: null,
          });
        }
        return HttpResponse.json({ items: [ORDER_SUMMARY], next_cursor: 'so-1' });
      }),
    );
    renderPage();
    await screen.findByText('SO-202701-0001');

    // Act
    await user.click(screen.getByRole('button', { name: '続きを読み込む' }));

    // Assert
    expect(await screen.findByText('SO-202701-0002')).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: '続きを読み込む' })).not.toBeInTheDocument(),
    );
  });

  it('warehouse ロールが開いたときは権限がない旨を出す', () => {
    // Arrange & Act
    renderPage(WAREHOUSE_ME);

    // Assert
    expect(screen.getByRole('alert')).toHaveTextContent('このページを表示する権限がありません');
  });
});
