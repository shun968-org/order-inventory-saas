import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { fireEvent, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { MemoryRouter } from 'react-router';
import type { Me } from '../../api/client';
import { server } from '../../test/server';
import type { AuditLog } from './api';
import { AuditLogsPage } from './AuditLogsPage';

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

const LOG_1: AuditLog = {
  id: 'a-1',
  actor_user_id: 'u-admin',
  action: 'sales_order.confirmed',
  entity_type: 'sales_order',
  entity_id: 'so-1',
  before: { status: 'draft' },
  after: { status: 'confirmed' },
  created_at: '2027-01-01T01:00:00Z',
};

const LOG_2: AuditLog = {
  id: 'a-2',
  actor_user_id: '',
  action: 'closing.executed',
  entity_type: 'closing',
  entity_id: 'cl-1',
  before: null,
  after: { status: 'closed' },
  created_at: '2027-01-02T01:00:00Z',
};

function renderPage(me: Me = ADMIN_ME, entry = '/audit-logs') {
  return render(
    <MemoryRouter initialEntries={[entry]}>
      <AuditLogsPage me={me} />
    </MemoryRouter>,
  );
}

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('AuditLogsPage', () => {
  it('監査ログの日時・操作者・操作・対象と変更前後を表示する', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/audit-logs', () =>
        HttpResponse.json({ items: [LOG_1, LOG_2], next_cursor: null }),
      ),
    );

    // Act
    renderPage();

    // Assert
    const row1 = (await screen.findByText('sales_order.confirmed')).closest('tr')!;
    expect(within(row1).getByText('u-admin')).toBeInTheDocument();
    expect(within(row1).getByText('受注')).toBeInTheDocument();
    expect(within(row1).getByText('so-1')).toBeInTheDocument();
    expect(within(row1).getByText('変更前後を開く')).toBeInTheDocument();
    expect(within(row1).getByText(/"status": "draft"/)).toBeInTheDocument();
    expect(within(row1).getByText(/"status": "confirmed"/)).toBeInTheDocument();

    const row2 = screen.getByText('closing.executed').closest('tr')!;
    expect(within(row2).getByText('システム')).toBeInTheDocument();
    expect(within(row2).getByText('締め')).toBeInTheDocument();
    expect(within(row2).queryByText('変更前')).not.toBeInTheDocument();
  });

  it('絞り込みを URL クエリに反映し、API に条件を渡す', async () => {
    // Arrange
    const user = userEvent.setup();
    const requested: URL[] = [];
    server.use(
      http.get('/api/v1/audit-logs', ({ request }) => {
        requested.push(new URL(request.url));
        return HttpResponse.json({ items: [LOG_1], next_cursor: null });
      }),
    );
    renderPage(ADMIN_ME);
    await screen.findByText('sales_order.confirmed');

    // Act
    await user.selectOptions(screen.getByLabelText('対象の種類'), 'sales_order');
    await user.type(screen.getByLabelText('対象 ID'), 'so-1');
    fireEvent.change(screen.getByLabelText('期間(開始日)'), { target: { value: '2027-01-01' } });
    fireEvent.change(screen.getByLabelText('期間(終了日)'), { target: { value: '2027-01-31' } });

    // Assert
    await screen.findByText('sales_order.confirmed');
    const last = requested[requested.length - 1];
    expect(last.searchParams.get('entity_type')).toBe('sales_order');
    expect(last.searchParams.get('entity_id')).toBe('so-1');
    expect(last.searchParams.get('from')).toBe('2027-01-01');
    expect(last.searchParams.get('to')).toBe('2027-01-31');
  });

  it('続きを読み込むで次のページを追加する', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/audit-logs', ({ request }) => {
        const cursor = new URL(request.url).searchParams.get('cursor');
        if (cursor === 'next-1') {
          return HttpResponse.json({ items: [LOG_2], next_cursor: null });
        }
        return HttpResponse.json({ items: [LOG_1], next_cursor: 'next-1' });
      }),
    );
    renderPage();
    await screen.findByText('sales_order.confirmed');

    // Act
    await user.click(screen.getByRole('button', { name: '続きを読み込む' }));

    // Assert
    expect(await screen.findByText('closing.executed')).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '続きを読み込む' })).not.toBeInTheDocument();
  });

  it('sales には権限がない旨を出す', () => {
    // Arrange & Act
    renderPage(SALES_ME);

    // Assert
    expect(screen.getByRole('alert')).toHaveTextContent('このページを表示する権限がありません');
  });
});
