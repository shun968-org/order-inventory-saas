import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import { http, HttpResponse } from 'msw';
import { MemoryRouter, Route, Routes } from 'react-router';
import type { Me } from '../../api/client';
import { server } from '../../test/server';
import type { Invoice } from './api';
import { InvoiceDetailPage } from './InvoiceDetailPage';

const SALES_ME: Me = {
  id: 'u-sales',
  tenant_id: 't1',
  email: 'sales@example.com',
  role: 'sales',
};

const INVOICE: Invoice = {
  id: 'inv-1',
  invoice_no: 'INV-202701-0001',
  customer_id: 'c-1',
  customer_code: 'C001',
  customer_name: '株式会社サンプル商事',
  closing_id: 'cl-1',
  period_start: '2027-01-01',
  period_end: '2027-01-31',
  subtotal: 11050,
  tax: 1084,
  total: 12134,
  status: 'issued',
  lines: [
    {
      id: 'l-1',
      sales_order_id: 'so-1',
      order_no: 'SO-202701-0001',
      product_id: 'p-1',
      product_code: 'P001',
      product_name: 'ボルト M6',
      quantity: 10,
      unit_price: 1000,
      tax_rate: 10,
      amount: 10000,
    },
    {
      id: 'l-2',
      sales_order_id: 'so-1',
      order_no: 'SO-202701-0001',
      product_id: 'p-2',
      product_code: 'P002',
      product_name: 'お茶 500ml',
      quantity: 10,
      unit_price: 105,
      tax_rate: 8,
      amount: 1050,
    },
  ],
  pdf_generated_at: null,
  created_at: '2027-02-01T00:00:00Z',
  updated_at: '2027-02-01T00:00:00Z',
};

function renderPage() {
  return render(
    <MemoryRouter initialEntries={['/invoices/inv-1']}>
      <Routes>
        <Route path="/invoices/:id" element={<InvoiceDetailPage me={SALES_ME} />} />
      </Routes>
    </MemoryRouter>,
  );
}

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('InvoiceDetailPage', () => {
  it('請求の基本情報・金額・PDF ダウンロードリンクを表示する', async () => {
    // Arrange
    server.use(http.get('/api/v1/invoices/inv-1', () => HttpResponse.json(INVOICE)));

    // Act
    renderPage();

    // Assert
    expect((await screen.findAllByText('INV-202701-0001')).length).toBeGreaterThan(0);
    expect(screen.getByText('C001 株式会社サンプル商事')).toBeInTheDocument();
    expect(screen.getByText('2027-01-01 〜 2027-01-31')).toBeInTheDocument();
    expect(screen.getByText('発行済')).toBeInTheDocument();
    expect(screen.getByText('¥11,050')).toBeInTheDocument();
    expect(screen.getByText('¥1,084')).toBeInTheDocument();
    expect(screen.getByText('¥12,134')).toBeInTheDocument();
    const pdf = screen.getByRole('link', { name: 'PDF ダウンロード' });
    expect(pdf).toHaveAttribute('href', '/api/v1/invoices/inv-1/pdf');
    expect(pdf).toHaveAttribute('download');
  });

  it('明細の表と税率ごとの税の内訳を表示する', async () => {
    // Arrange
    server.use(http.get('/api/v1/invoices/inv-1', () => HttpResponse.json(INVOICE)));

    // Act
    renderPage();

    // Assert
    const boltRow = (await screen.findByText('ボルト M6')).closest('tr')!;
    expect(within(boltRow).getByText('SO-202701-0001')).toBeInTheDocument();
    expect(within(boltRow).getByText('P001')).toBeInTheDocument();
    expect(within(boltRow).getByText('10')).toBeInTheDocument();
    expect(within(boltRow).getByText('¥1,000')).toBeInTheDocument();
    expect(within(boltRow).getByText('10%')).toBeInTheDocument();
    expect(within(boltRow).getByText('¥10,000')).toBeInTheDocument();

    const taxTable = screen.getByRole('table', { name: '税率ごとの税の内訳' });
    const rate10Row = within(taxTable).getByText('10%').closest('tr')!;
    expect(within(rate10Row).getByText('¥10,000')).toBeInTheDocument();
    expect(within(rate10Row).getByText('¥1,000')).toBeInTheDocument();
    const rate8Row = within(taxTable).getByText('8%').closest('tr')!;
    // 8% の税は 1050 × 0.08 = 84(切り捨て)。
    expect(within(rate8Row).getByText('¥1,050')).toBeInTheDocument();
    expect(within(rate8Row).getByText('¥84')).toBeInTheDocument();
  });

  it('取得に失敗したらエラーを表示する', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/invoices/inv-1', () =>
        HttpResponse.json(
          { error: { code: 'not_found', message: '見つかりません', details: [] } },
          { status: 404 },
        ),
      ),
    );

    // Act
    renderPage();

    // Assert
    expect(await screen.findByRole('alert')).toHaveTextContent('見つかりません');
    expect(screen.getByRole('link', { name: '請求一覧へ戻る' })).toHaveAttribute('href', '/invoices');
  });
});
