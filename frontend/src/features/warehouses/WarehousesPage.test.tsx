import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import type { Me } from '../../api/client';
import { server } from '../../test/server';
import type { Warehouse } from './api';
import { WarehousesPage } from './WarehousesPage';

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

const WAREHOUSE_1: Warehouse = {
  id: 'w1',
  code: 'W0001',
  name: '東京倉庫',
  status: 'active',
  created_at: '2026-12-01T00:00:00Z',
  updated_at: '2026-12-01T00:00:00Z',
};

const WAREHOUSE_2: Warehouse = {
  id: 'w2',
  code: 'W0002',
  name: '大阪倉庫',
  status: 'disabled',
  created_at: '2026-12-02T00:00:00Z',
  updated_at: '2026-12-02T00:00:00Z',
};

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('WarehousesPage', () => {
  it('倉庫一覧にコード・名前・状態を表示する', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/warehouses', () =>
        HttpResponse.json({ items: [WAREHOUSE_1, WAREHOUSE_2], next_cursor: null }),
      ),
    );

    // Act
    render(<WarehousesPage me={ADMIN_ME} />);

    // Assert
    const row = (await screen.findByText('東京倉庫')).closest('tr')!;
    expect(within(row).getByText('W0001')).toBeInTheDocument();
    expect(within(row).getByText('有効')).toBeInTheDocument();
    const row2 = screen.getByText('大阪倉庫').closest('tr')!;
    expect(within(row2).getByText('無効')).toBeInTheDocument();
  });

  it('warehouse には登録フォームも編集ボタンも出さない', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/warehouses', () =>
        HttpResponse.json({ items: [WAREHOUSE_1], next_cursor: null }),
      ),
    );

    // Act
    render(<WarehousesPage me={WAREHOUSE_ME} />);

    // Assert
    expect(await screen.findByText('東京倉庫')).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: '倉庫を登録' })).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '編集' })).not.toBeInTheDocument();
  });

  it('admin は倉庫を登録でき、POST のあと一覧を再取得して通知を出す', async () => {
    // Arrange
    const user = userEvent.setup();
    const posted: unknown[] = [];
    let created = false;
    server.use(
      http.get('/api/v1/warehouses', () =>
        HttpResponse.json({
          items: created ? [WAREHOUSE_1, WAREHOUSE_2] : [WAREHOUSE_1],
          next_cursor: null,
        }),
      ),
      http.post('/api/v1/warehouses', async ({ request }) => {
        posted.push(await request.json());
        created = true;
        return HttpResponse.json(WAREHOUSE_2, { status: 201 });
      }),
    );
    render(<WarehousesPage me={ADMIN_ME} />);
    await screen.findByText('東京倉庫');

    // Act
    await user.type(screen.getByLabelText('コード'), 'W0002');
    await user.type(screen.getByLabelText('名前'), '大阪倉庫');
    await user.click(screen.getByRole('button', { name: '登録する' }));

    // Assert
    expect(await screen.findByText('W0002 大阪倉庫 を登録しました')).toBeInTheDocument();
    expect(posted).toEqual([{ code: 'W0002', name: '大阪倉庫' }]);
    expect(await screen.findByText('大阪倉庫')).toBeInTheDocument();
  });

  it('行の名前と状態を編集して保存すると PATCH する', async () => {
    // Arrange
    const user = userEvent.setup();
    const patched: unknown[] = [];
    server.use(
      http.get('/api/v1/warehouses', () =>
        HttpResponse.json({ items: [WAREHOUSE_1], next_cursor: null }),
      ),
      http.patch('/api/v1/warehouses/w1', async ({ request }) => {
        patched.push(await request.json());
        return HttpResponse.json({ ...WAREHOUSE_1, name: '東京第一倉庫', status: 'disabled' });
      }),
    );
    render(<WarehousesPage me={ADMIN_ME} />);
    await screen.findByText('東京倉庫');

    // Act
    await user.click(screen.getByRole('button', { name: '編集' }));
    const nameInput = screen.getByLabelText('W0001 の名前');
    await user.clear(nameInput);
    await user.type(nameInput, '東京第一倉庫');
    await user.selectOptions(screen.getByLabelText('W0001 の状態'), 'disabled');
    await user.click(screen.getByRole('button', { name: '保存' }));

    // Assert
    expect(await screen.findByText('W0001 東京第一倉庫 を更新しました')).toBeInTheDocument();
    expect(patched).toEqual([{ name: '東京第一倉庫', status: 'disabled' }]);
    const row = screen.getByText('東京第一倉庫').closest('tr')!;
    expect(within(row).getByText('無効')).toBeInTheDocument();
  });

  it('一覧の取得に失敗したらエラーを出し、再試行で読み込み直せる', async () => {
    // Arrange
    const user = userEvent.setup();
    let calls = 0;
    server.use(
      http.get('/api/v1/warehouses', () => {
        calls += 1;
        if (calls === 1) {
          return HttpResponse.json(
            { error: { code: 'internal', message: 'サーバーでエラーが発生しました', details: [] } },
            { status: 500 },
          );
        }
        return HttpResponse.json({ items: [WAREHOUSE_1], next_cursor: null });
      }),
    );
    render(<WarehousesPage me={ADMIN_ME} />);

    // Act
    expect(await screen.findByRole('alert')).toHaveTextContent('サーバーでエラーが発生しました');
    await user.click(screen.getByRole('button', { name: '再試行' }));

    // Assert
    expect(await screen.findByText('東京倉庫')).toBeInTheDocument();
  });
});
