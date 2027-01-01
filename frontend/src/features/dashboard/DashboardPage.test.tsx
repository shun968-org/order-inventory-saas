import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router';
import type { Me } from '../../api/client';
import { server } from '../../test/server';
import { DashboardPage } from './DashboardPage';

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

const SUMMARY = {
  today_shipments: 2,
  unallocated_orders: 1,
  credit_exceeded_customers: 3,
  low_stock_products: 4,
};

function renderPage(me: Me) {
  return render(
    <MemoryRouter>
      <DashboardPage me={me} />
    </MemoryRouter>,
  );
}

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('DashboardPage', () => {
  it('集計 API の値を 4 つのカードに表示する', async () => {
    // Arrange
    server.use(http.get('/api/v1/dashboard/summary', () => HttpResponse.json(SUMMARY)));

    // Act
    renderPage(ADMIN_ME);

    // Assert
    expect(await screen.findByText('2 件')).toBeInTheDocument();
    expect(screen.getByText('本日の出荷')).toBeInTheDocument();
    expect(screen.getByText('未引当の受注')).toBeInTheDocument();
    expect(screen.getByText('1 件')).toBeInTheDocument();
    expect(screen.getByText('3 社')).toBeInTheDocument();
    expect(screen.getByText('4 件')).toBeInTheDocument();
    expect(screen.getByText(/ようこそ、admin@example\.com さん（管理者）/)).toBeInTheDocument();
  });

  it('admin には受注・出荷・取引先・在庫へのリンクを出す', async () => {
    // Arrange
    server.use(http.get('/api/v1/dashboard/summary', () => HttpResponse.json(SUMMARY)));

    // Act
    renderPage(ADMIN_ME);

    // Assert
    expect(await screen.findByRole('link', { name: '出荷一覧を見る' })).toHaveAttribute(
      'href',
      '/shipments',
    );
    expect(screen.getByRole('link', { name: '受注一覧を見る' })).toHaveAttribute(
      'href',
      '/sales-orders?status=confirmed',
    );
    expect(screen.getByRole('link', { name: '取引先一覧を見る' })).toHaveAttribute(
      'href',
      '/customers',
    );
    expect(screen.getByRole('link', { name: '在庫一覧を見る' })).toHaveAttribute('href', '/stocks');
  });

  it('warehouse には在庫と出荷のリンクだけを出し、受注・取引先のリンクは出さない', async () => {
    // Arrange
    server.use(http.get('/api/v1/dashboard/summary', () => HttpResponse.json(SUMMARY)));

    // Act
    renderPage(WAREHOUSE_ME);

    // Assert
    expect(await screen.findByRole('link', { name: '在庫一覧を見る' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: '出荷一覧を見る' })).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: '受注一覧を見る' })).not.toBeInTheDocument();
    expect(screen.queryByRole('link', { name: '取引先一覧を見る' })).not.toBeInTheDocument();
  });

  it('sales には出荷一覧のリンクを出さない', async () => {
    // Arrange
    server.use(http.get('/api/v1/dashboard/summary', () => HttpResponse.json(SUMMARY)));

    // Act
    renderPage(SALES_ME);

    // Assert
    expect(await screen.findByRole('link', { name: '受注一覧を見る' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: '取引先一覧を見る' })).toBeInTheDocument();
    expect(screen.getByRole('link', { name: '在庫一覧を見る' })).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: '出荷一覧を見る' })).not.toBeInTheDocument();
  });

  it('集計の取得に失敗したらエラーを出し、再試行で取得し直す', async () => {
    // Arrange
    const user = userEvent.setup();
    let calls = 0;
    server.use(
      http.get('/api/v1/dashboard/summary', () => {
        calls += 1;
        if (calls === 1) {
          return HttpResponse.json(
            { error: { code: 'internal', message: 'サーバーでエラーが発生しました', details: [] } },
            { status: 500 },
          );
        }
        return HttpResponse.json(SUMMARY);
      }),
    );
    renderPage(ADMIN_ME);

    // Act
    expect(await screen.findByRole('alert')).toHaveTextContent('サーバーでエラーが発生しました');
    await user.click(screen.getByRole('button', { name: '再試行' }));

    // Assert
    expect(await screen.findByText('2 件')).toBeInTheDocument();
    expect(calls).toBe(2);
  });
});
