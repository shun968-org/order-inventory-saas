import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router';
import type { Me } from '../../api/client';
import { server } from '../../test/server';
import type { Invoice } from './api';
import { InvoicesPage } from './InvoicesPage';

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

const INVOICE_1: Invoice = {
  id: 'inv-1',
  invoice_no: 'INV-202701-0001',
  customer_id: 'c-1',
  customer_code: 'C001',
  customer_name: '株式会社サンプル商事',
  closing_id: 'cl-1',
  period_start: '2027-01-01',
  period_end: '2027-01-31',
  subtotal: 1030,
  tax: 95,
  total: 1125,
  status: 'issued',
  pdf_generated_at: null,
  created_at: '2027-02-01T00:00:00Z',
  updated_at: '2027-02-01T00:00:00Z',
};

const CUSTOMERS = {
  items: [{ id: 'c-1', code: 'C001', name: '株式会社サンプル商事' }],
  next_cursor: null,
};

function renderPage(me: Me, entry = '/invoices') {
  return render(
    <MemoryRouter initialEntries={[entry]}>
      <InvoicesPage me={me} />
    </MemoryRouter>,
  );
}

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('InvoicesPage', () => {
  it('請求一覧に番号・取引先・期間・金額・状態と詳細リンクを表示する', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/invoices', () =>
        HttpResponse.json({ items: [INVOICE_1], next_cursor: null }),
      ),
    );

    // Act
    renderPage(ADMIN_ME);

    // Assert
    const row = (await screen.findByText('INV-202701-0001')).closest('tr')!;
    expect(within(row).getByText('株式会社サンプル商事')).toBeInTheDocument();
    expect(within(row).getByText('2027-01-01 〜 2027-01-31')).toBeInTheDocument();
    expect(within(row).getByText('¥1,030')).toBeInTheDocument();
    expect(within(row).getByText('¥95')).toBeInTheDocument();
    expect(within(row).getByText('¥1,125')).toBeInTheDocument();
    expect(within(row).getByText('発行済')).toBeInTheDocument();
    expect(within(row).getByRole('link', { name: '請求 INV-202701-0001 の詳細' })).toHaveAttribute(
      'href',
      '/invoices/inv-1',
    );
  });

  it('絞り込みを URL クエリに反映し、API と CSV リンクに同じ条件を付ける', async () => {
    // Arrange
    const user = userEvent.setup();
    const requested: URL[] = [];
    server.use(
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/invoices', ({ request }) => {
        requested.push(new URL(request.url));
        return HttpResponse.json({ items: [INVOICE_1], next_cursor: null });
      }),
    );
    renderPage(ADMIN_ME, '/invoices');
    await screen.findByText('INV-202701-0001');
    await screen.findByRole('option', { name: 'C001 株式会社サンプル商事' });

    // Act
    await user.selectOptions(screen.getByLabelText('取引先'), 'c-1');
    fireEvent.change(screen.getByLabelText('期間(YYYY-MM)'), { target: { value: '2027-01' } });
    await user.selectOptions(screen.getByLabelText('状態'), 'paid');

    // Assert
    await screen.findByText('INV-202701-0001');
    const last = requested[requested.length - 1];
    expect(last.searchParams.get('customer_id')).toBe('c-1');
    expect(last.searchParams.get('period')).toBe('2027-01');
    expect(last.searchParams.get('status')).toBe('paid');
    expect(screen.getByRole('link', { name: 'CSV 出力' })).toHaveAttribute(
      'href',
      '/api/v1/invoices/export.csv?customer_id=c-1&period=2027-01&status=paid',
    );
  });

  it('続きを読み込むで次のページを追加する', async () => {
    // Arrange
    const user = userEvent.setup();
    const INVOICE_2 = { ...INVOICE_1, id: 'inv-2', invoice_no: 'INV-202701-0002' };
    server.use(
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/invoices', ({ request }) => {
        const cursor = new URL(request.url).searchParams.get('cursor');
        if (cursor === 'next-1') {
          return HttpResponse.json({ items: [INVOICE_2], next_cursor: null });
        }
        return HttpResponse.json({ items: [INVOICE_1], next_cursor: 'next-1' });
      }),
    );
    renderPage(SALES_ME);
    await screen.findByText('INV-202701-0001');

    // Act
    await user.click(screen.getByRole('button', { name: '続きを読み込む' }));

    // Assert
    expect(await screen.findByText('INV-202701-0002')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '続きを読み込む' })).not.toBeInTheDocument();
  });

  it('請求が無いときは空の案内を出し、sales には締めへのリンクを出さない', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/customers', () => HttpResponse.json(CUSTOMERS)),
      http.get('/api/v1/invoices', () => HttpResponse.json({ items: [], next_cursor: null })),
    );

    // Act
    renderPage(SALES_ME);

    // Assert
    expect(await screen.findByText('請求がまだありません')).toBeInTheDocument();
    expect(screen.queryByRole('link', { name: '月次締め' })).not.toBeInTheDocument();
  });

  it('warehouse には権限がない旨を出す', () => {
    // Arrange & Act
    renderPage(WAREHOUSE_ME);

    // Assert
    expect(screen.getByRole('alert')).toHaveTextContent('このページを表示する権限がありません');
  });
});
