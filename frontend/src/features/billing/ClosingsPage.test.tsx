import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router';
import type { Me } from '../../api/client';
import { server } from '../../test/server';
import type { Closing } from './api';
import { ClosingsPage } from './ClosingsPage';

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

const CLOSING: Closing = {
  id: 'cl-1',
  period_start: '2026-12-01',
  period_end: '2026-12-31',
  status: 'closed',
  executed_by: 'u-admin',
  executed_at: '2027-01-01T01:00:00Z',
  invoices: [
    {
      id: 'inv-1',
      invoice_no: 'INV-202612-0001',
      customer_id: 'c-1',
      customer_code: 'C001',
      customer_name: '株式会社サンプル商事',
      total: 1125,
    },
    {
      id: 'inv-2',
      invoice_no: 'INV-202612-0002',
      customer_id: 'c-2',
      customer_code: 'C002',
      customer_name: 'テスト物産',
      total: 2200,
    },
  ],
  created_at: '2027-01-01T01:00:00Z',
};

function renderPage(me: Me = ADMIN_ME) {
  return render(
    <MemoryRouter>
      <ClosingsPage me={me} />
    </MemoryRouter>,
  );
}

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('ClosingsPage', () => {
  it('締めの履歴に期間・実行日時・請求の要約と内訳を表示する', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/closings', () => HttpResponse.json({ items: [CLOSING], next_cursor: null })),
    );

    // Act
    renderPage();

    // Assert
    const row = (await screen.findByText('2026-12-01 〜 2026-12-31')).closest('tr')!;
    expect(within(row).getByText(/2027\/01\/01/)).toBeInTheDocument();
    const summaryLink = within(row).getByRole('link', {
      name: /請求 2 件（合計 ¥3,325）/,
    });
    expect(summaryLink).toHaveAttribute('href', '/invoices?period=2026-12');
    expect(within(row).getByText('請求の内訳を開く')).toBeInTheDocument();
    expect(within(row).getByRole('link', { name: 'INV-202612-0001' })).toHaveAttribute(
      'href',
      '/invoices/inv-1',
    );
  });

  it('確認ダイアログを挟んで締めを実行し、成功したら件数と合計を通知して一覧を再取得する', async () => {
    // Arrange
    const user = userEvent.setup();
    const posted: unknown[] = [];
    let listCalls = 0;
    server.use(
      http.get('/api/v1/closings', () => {
        listCalls += 1;
        return HttpResponse.json({
          items: listCalls === 1 ? [] : [CLOSING],
          next_cursor: null,
        });
      }),
      http.post('/api/v1/closings', async ({ request }) => {
        posted.push(await request.json());
        return HttpResponse.json(CLOSING);
      }),
    );
    renderPage();
    expect(await screen.findByText('締めの履歴がまだありません')).toBeInTheDocument();
    fireEvent.change(screen.getByLabelText('期間(開始日)'), { target: { value: '2026-12-01' } });
    fireEvent.change(screen.getByLabelText('期間(終了日)'), { target: { value: '2026-12-31' } });

    // Act
    await user.click(screen.getByRole('button', { name: '締めを実行' }));
    const dialog = screen.getByRole('dialog');
    expect(dialog).toHaveTextContent('2026-12-01 〜 2026-12-31');
    await user.click(within(dialog).getByRole('button', { name: '実行する' }));

    // Assert
    const message = await screen.findByText(
      '2026-12-01 〜 2026-12-31 の締めを実行しました。請求 2 件（合計 ¥3,325）を作成しました',
    );
    expect(message).toHaveAttribute('role', 'status');
    expect(posted).toEqual([{ period_start: '2026-12-01', period_end: '2026-12-31' }]);
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(await screen.findByRole('link', { name: /請求 2 件（合計 ¥3,325）/ })).toBeInTheDocument();
    expect(listCalls).toBe(2);
  });

  it('確認ダイアログでやめるを押すと実行しない', async () => {
    // Arrange
    const user = userEvent.setup();
    let posted = false;
    server.use(
      http.get('/api/v1/closings', () => HttpResponse.json({ items: [], next_cursor: null })),
      http.post('/api/v1/closings', () => {
        posted = true;
        return HttpResponse.json(CLOSING);
      }),
    );
    renderPage();
    await screen.findByText('締めの履歴がまだありません');

    // Act
    await user.click(screen.getByRole('button', { name: '締めを実行' }));
    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'やめる' }));

    // Assert
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(posted).toBe(false);
  });

  it('締め済みの期間で 409 が返ったらエラーを表示する', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/closings', () => HttpResponse.json({ items: [], next_cursor: null })),
      http.post('/api/v1/closings', () =>
        HttpResponse.json(
          {
            error: {
              code: 'invalid_transition',
              message: '締め済みの期間と重なっています',
              details: [],
            },
          },
          { status: 409 },
        ),
      ),
    );
    renderPage();
    await screen.findByText('締めの履歴がまだありません');

    // Act
    await user.click(screen.getByRole('button', { name: '締めを実行' }));
    await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '実行する' }));

    // Assert
    expect(await screen.findByRole('alert')).toHaveTextContent('締め済みの期間と重なっています');
  });

  it('sales には権限がない旨を出す', () => {
    // Arrange & Act
    renderPage(SALES_ME);

    // Assert
    expect(screen.getByRole('alert')).toHaveTextContent('このページを表示する権限がありません');
  });
});
