import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { File as NodeFile } from 'node:buffer';
import { MemoryRouter, Route, Routes } from 'react-router';
import type { Me } from '../../api/client';
import { server } from '../../test/server';
import { SalesOrderImportPage } from './SalesOrderImportPage';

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

function makeCsvFile(
  name = 'orders.csv',
  content = 'customer_code,ordered_on\nC001,2027-01-05\n',
): File {
  // MSW 経由で送るときに jsdom の Blob は Vitest がバイト列を読めないため、Node の File を使う。
  // 型はテストで使う DOM の File に合わせる。
  return new NodeFile([content], name, { type: 'text/csv' }) as unknown as File;
}

function renderPage(me: Me = ADMIN_ME) {
  return render(
    <MemoryRouter initialEntries={['/sales-orders/import']}>
      <Routes>
        <Route path="/sales-orders/import" element={<SalesOrderImportPage me={me} />} />
      </Routes>
    </MemoryRouter>,
  );
}

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('SalesOrderImportPage', () => {
  it('ファイル未選択のときは取り込むボタンを押せず、選択すると押せる', async () => {
    // Arrange
    const user = userEvent.setup();
    renderPage();
    const button = screen.getByRole('button', { name: '取り込む' });
    expect(button).toBeDisabled();

    // Act
    await user.upload(screen.getByLabelText('発注 CSV ファイル'), makeCsvFile());

    // Assert
    expect(button).toBeEnabled();
  });

  it('取り込みに成功すると件数を role="status" で知らせ、受注一覧へのリンクを出す', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.post('/api/v1/sales-orders/import', () =>
        HttpResponse.json({ imported: 2, errors: [] }),
      ),
    );
    renderPage();
    await user.upload(screen.getByLabelText('発注 CSV ファイル'), makeCsvFile());

    // Act
    await user.click(screen.getByRole('button', { name: '取り込む' }));

    // Assert
    const status = await screen.findByRole('status');
    expect(status).toHaveTextContent('2 件の受注を取り込みました');
    const link = within(status).getByRole('link', { name: '受注一覧を見る' });
    expect(link).toHaveAttribute('href', '/sales-orders');
  });

  it('誤りが空で 0 件のときも結果を表示する', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.post('/api/v1/sales-orders/import', () =>
        HttpResponse.json({ imported: 0, errors: [] }),
      ),
    );
    renderPage();
    await user.upload(screen.getByLabelText('発注 CSV ファイル'), makeCsvFile());

    // Act
    await user.click(screen.getByRole('button', { name: '取り込む' }));

    // Assert
    expect(await screen.findByRole('status')).toHaveTextContent('0 件の受注を取り込みました');
  });

  it('CSV に誤りがあるときは role="alert" に行番号・項目・理由の表を出す', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.post('/api/v1/sales-orders/import', () =>
        HttpResponse.json({
          imported: 0,
          errors: [
            { row: 3, field: 'product_code', reason: 'not_found' },
            { row: 4, field: 'quantity', reason: 'out_of_range' },
          ],
        }),
      ),
    );
    renderPage();
    await user.upload(screen.getByLabelText('発注 CSV ファイル'), makeCsvFile());

    // Act
    await user.click(screen.getByRole('button', { name: '取り込む' }));

    // Assert
    const alert = await screen.findByRole('alert');
    const rows = within(alert).getAllByRole('row');
    // 1 行目はヘッダー行
    expect(rows).toHaveLength(3);
    expect(within(rows[1]).getByText('3')).toBeInTheDocument();
    expect(within(rows[1]).getByText('商品コード')).toBeInTheDocument();
    expect(within(rows[1]).getByText('見つかりません')).toBeInTheDocument();
    expect(within(rows[2]).getByText('4')).toBeInTheDocument();
    expect(within(rows[2]).getByText('数量')).toBeInTheDocument();
    expect(within(rows[2]).getByText('範囲外の値です')).toBeInTheDocument();
  });

  it('400 のエラー応答は role="alert" にメッセージと details を出す', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.post('/api/v1/sales-orders/import', () =>
        HttpResponse.json(
          {
            error: {
              code: 'validation_failed',
              message: 'ファイルを選択してください',
              details: [{ field: 'file', reason: 'required' }],
            },
          },
          { status: 400 },
        ),
      ),
    );
    renderPage();
    await user.upload(screen.getByLabelText('発注 CSV ファイル'), makeCsvFile());

    // Act
    await user.click(screen.getByRole('button', { name: '取り込む' }));

    // Assert
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('ファイルを選択してください');
    expect(alert).toHaveTextContent('ファイル: 入力してください');
  });

  it('選択したファイルを multipart/form-data の file フィールドで送る', async () => {
    // Arrange
    const user = userEvent.setup();
    const csv = 'customer_code,ordered_on,requested_ship_on,product_code,quantity\nC001,2027-01-05,,P001,10\n';
    const fetchMock = vi.fn(async () => ({
      ok: true,
      status: 200,
      json: async () => ({ imported: 1, errors: [] }),
    }));
    vi.stubGlobal('fetch', fetchMock);
    renderPage();
    // jsdom の File をそのままフォームに載せて内容まで確認する。
    const file = new File([csv], 'orders.csv', { type: 'text/csv' });
    await user.upload(screen.getByLabelText('発注 CSV ファイル'), file);

    try {
      // Act
      await user.click(screen.getByRole('button', { name: '取り込む' }));

      // Assert
      expect(await screen.findByRole('status')).toHaveTextContent('1 件の受注を取り込みました');
      expect(fetchMock).toHaveBeenCalledTimes(1);
      const [url, init] = fetchMock.mock.calls[0] as unknown as [string, RequestInit];
      expect(url).toBe('/api/v1/sales-orders/import');
      expect(init.method).toBe('POST');
      // Content-Type はブラウザが境界付きで付けるため、ここでは指定しない。
      expect(init.headers).not.toHaveProperty('Content-Type');
      expect(init.body).toBeInstanceOf(FormData);
      const entry = (init.body as FormData).get('file');
      expect(entry).toBeInstanceOf(File);
      expect((entry as File).name).toBe('orders.csv');
      expect(await (entry as File).text()).toBe(csv);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it('warehouse ロールが開いたときは権限がない旨を出す', () => {
    // Arrange & Act
    renderPage(WAREHOUSE_ME);

    // Assert
    expect(screen.getByRole('alert')).toHaveTextContent('このページを表示する権限がありません');
  });
});
