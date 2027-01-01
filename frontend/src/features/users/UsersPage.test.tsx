import { afterAll, afterEach, beforeAll, describe, expect, it } from 'vitest';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import type { Me } from '../../api/client';
import { server } from '../../test/server';
import type { User } from './api';
import { UsersPage } from './UsersPage';

const ADMIN_ME: Me = {
  id: 'u-admin',
  tenant_id: 't1',
  email: 'admin@example.com',
  role: 'admin',
};

const ADMIN_USER: User = {
  id: 'u-admin',
  tenant_id: 't1',
  email: 'admin@example.com',
  display_name: '管理者 花子',
  role: 'admin',
  status: 'active',
  last_login_at: '2027-01-01T09:00:00Z',
  created_at: '2026-12-01T00:00:00Z',
  updated_at: '2027-01-01T00:00:00Z',
};

const SALES_USER: User = {
  id: 'u-sales',
  tenant_id: 't1',
  email: 'sales@example.com',
  display_name: '山田 太郎',
  role: 'sales',
  status: 'active',
  last_login_at: null,
  created_at: '2026-12-02T00:00:00Z',
  updated_at: '2026-12-02T00:00:00Z',
};

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => server.resetHandlers());
afterAll(() => server.close());

describe('UsersPage', () => {
  it('ユーザー一覧にメール・表示名・ロール・状態を表示し、自分自身は変更できない', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/users', () =>
        HttpResponse.json({ items: [ADMIN_USER, SALES_USER], next_cursor: null }),
      ),
    );

    // Act
    render(<UsersPage me={ADMIN_ME} />);

    // Assert
    const salesRow = (await screen.findByText('sales@example.com')).closest('tr')!;
    expect(within(salesRow).getByText('山田 太郎')).toBeInTheDocument();
    expect(within(salesRow).getByText('営業', { selector: '.role-badge' })).toBeInTheDocument();
    expect(within(salesRow).getByText('有効')).toBeInTheDocument();
    const adminRow = screen.getByText('管理者 花子').closest('tr')!;
    expect(within(adminRow).getByText('自分自身は変更できません')).toBeInTheDocument();
    expect(
      within(adminRow).getByRole('combobox', { name: 'admin@example.com のロールを変更' }),
    ).toBeDisabled();
    expect(
      within(adminRow).getByRole('button', { name: 'admin@example.com の状態を無効にする' }),
    ).toBeDisabled();
  });

  it('一覧が空のときは招待フォームへの案内を出す', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/users', () => HttpResponse.json({ items: [], next_cursor: null })),
    );

    // Act
    render(<UsersPage me={ADMIN_ME} />);

    // Assert
    expect(await screen.findByText('登録されているユーザーがまだいません')).toBeInTheDocument();
    expect(screen.getByText(/「ユーザーを招待」フォームからユーザーを招待できます/)).toBeInTheDocument();
  });

  it('一覧の取得に失敗したらエラーを出し、再試行で読み込み直せる', async () => {
    // Arrange
    const user = userEvent.setup();
    let calls = 0;
    server.use(
      http.get('/api/v1/users', () => {
        calls += 1;
        if (calls === 1) {
          return HttpResponse.json(
            { error: { code: 'internal', message: 'サーバーでエラーが発生しました', details: [] } },
            { status: 500 },
          );
        }
        return HttpResponse.json({ items: [SALES_USER], next_cursor: null });
      }),
    );
    render(<UsersPage me={ADMIN_ME} />);

    // Act
    expect(await screen.findByRole('alert')).toHaveTextContent('サーバーでエラーが発生しました');
    await user.click(screen.getByRole('button', { name: '再試行' }));

    // Assert
    expect(await screen.findByText('sales@example.com')).toBeInTheDocument();
    expect(screen.queryByRole('alert')).not.toBeInTheDocument();
  });

  it('招待フォームを送ると POST し、成功で一覧を再取得して通知を出す', async () => {
    // Arrange
    const user = userEvent.setup();
    const posted: unknown[] = [];
    let created = false;
    server.use(
      http.get('/api/v1/users', () =>
        HttpResponse.json({
          items: created ? [ADMIN_USER, SALES_USER] : [ADMIN_USER],
          next_cursor: null,
        }),
      ),
      http.post('/api/v1/users', async ({ request }) => {
        posted.push(await request.json());
        created = true;
        return HttpResponse.json(SALES_USER, { status: 201 });
      }),
    );
    render(<UsersPage me={ADMIN_ME} />);
    await screen.findByText('admin@example.com');

    // Act
    await user.type(screen.getByLabelText('メールアドレス'), 'sales@example.com');
    await user.type(screen.getByLabelText('表示名'), '山田 太郎');
    await user.selectOptions(screen.getByLabelText('ロール'), 'sales');
    await user.click(screen.getByRole('button', { name: '招待する' }));

    // Assert
    expect(await screen.findByText('sales@example.com を招待しました')).toBeInTheDocument();
    expect(posted).toEqual([
      { email: 'sales@example.com', display_name: '山田 太郎', role: 'sales' },
    ]);
    expect(await screen.findByText('sales@example.com')).toBeInTheDocument();
    expect(screen.getByLabelText('メールアドレス')).toHaveValue('');
    expect(screen.getByLabelText('表示名')).toHaveValue('');
  });

  it('招待フォームの入力が空のときは項目ごとの誤りを出して送信しない', async () => {
    // Arrange
    const user = userEvent.setup();
    let posted = false;
    server.use(
      http.get('/api/v1/users', () => HttpResponse.json({ items: [], next_cursor: null })),
      http.post('/api/v1/users', () => {
        posted = true;
        return HttpResponse.json(SALES_USER, { status: 201 });
      }),
    );
    render(<UsersPage me={ADMIN_ME} />);
    await screen.findByText('登録されているユーザーがまだいません');

    // Act
    await user.click(screen.getByRole('button', { name: '招待する' }));

    // Assert
    expect(screen.getByText('メールアドレスを入力してください')).toBeInTheDocument();
    expect(screen.getByText('表示名を入力してください')).toBeInTheDocument();
    expect(screen.getByLabelText('メールアドレス')).toHaveAttribute('aria-invalid', 'true');
    expect(posted).toBe(false);
  });

  it('招待でサーバーが validation_failed を返すと該当項目の下に理由を出す', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/users', () => HttpResponse.json({ items: [], next_cursor: null })),
      http.post('/api/v1/users', () =>
        HttpResponse.json(
          {
            error: {
              code: 'validation_failed',
              message: '入力内容に誤りがあります',
              details: [{ field: 'email', reason: 'invalid_format' }],
            },
          },
          { status: 400 },
        ),
      ),
    );
    render(<UsersPage me={ADMIN_ME} />);
    await screen.findByText('登録されているユーザーがまだいません');

    // Act
    await user.type(screen.getByLabelText('メールアドレス'), 'sales@example.com');
    await user.type(screen.getByLabelText('表示名'), '山田 太郎');
    await user.click(screen.getByRole('button', { name: '招待する' }));

    // Assert
    expect(await screen.findByText('形式が正しくありません')).toBeInTheDocument();
    const emailInput = screen.getByLabelText('メールアドレス');
    expect(emailInput).toHaveAttribute('aria-invalid', 'true');
    expect(emailInput.getAttribute('aria-describedby')).toBeTruthy();
  });

  it('招待で 409 already_exists のときはフォームの下にエラーを出す', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/users', () => HttpResponse.json({ items: [], next_cursor: null })),
      http.post('/api/v1/users', () =>
        HttpResponse.json(
          {
            error: {
              code: 'already_exists',
              message: 'このメールアドレスはすでに登録されています',
              details: [],
            },
          },
          { status: 409 },
        ),
      ),
    );
    render(<UsersPage me={ADMIN_ME} />);
    await screen.findByText('登録されているユーザーがまだいません');

    // Act
    await user.type(screen.getByLabelText('メールアドレス'), 'sales@example.com');
    await user.type(screen.getByLabelText('表示名'), '山田 太郎');
    await user.click(screen.getByRole('button', { name: '招待する' }));

    // Assert
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'このメールアドレスはすでに登録されています',
    );
  });

  it('行のロールを変更すると PATCH し、一覧の表示と通知を更新する', async () => {
    // Arrange
    const user = userEvent.setup();
    const patched: unknown[] = [];
    server.use(
      http.get('/api/v1/users', () =>
        HttpResponse.json({ items: [ADMIN_USER, SALES_USER], next_cursor: null }),
      ),
      http.patch('/api/v1/users/u-sales', async ({ request }) => {
        patched.push(await request.json());
        return HttpResponse.json({ ...SALES_USER, role: 'warehouse' });
      }),
    );
    render(<UsersPage me={ADMIN_ME} />);
    const select = await screen.findByRole('combobox', {
      name: 'sales@example.com のロールを変更',
    });

    // Act
    await user.selectOptions(select, 'warehouse');

    // Assert
    expect(await screen.findByText('sales@example.com のロールを「倉庫」に変更しました')).toBeInTheDocument();
    expect(patched).toEqual([{ role: 'warehouse' }]);
    const row = screen.getByText('sales@example.com').closest('tr')!;
    expect(within(row).getByText('倉庫', { selector: '.role-badge' })).toBeInTheDocument();
  });

  it('無効化ボタンを押すと PATCH で status を disabled にし、有効化ボタンに変わる', async () => {
    // Arrange
    const user = userEvent.setup();
    const patched: unknown[] = [];
    server.use(
      http.get('/api/v1/users', () =>
        HttpResponse.json({ items: [ADMIN_USER, SALES_USER], next_cursor: null }),
      ),
      http.patch('/api/v1/users/u-sales', async ({ request }) => {
        patched.push(await request.json());
        return HttpResponse.json({ ...SALES_USER, status: 'disabled' });
      }),
    );
    render(<UsersPage me={ADMIN_ME} />);
    const toggle = await screen.findByRole('button', {
      name: 'sales@example.com の状態を無効にする',
    });

    // Act
    await user.click(toggle);

    // Assert
    expect(await screen.findByText('sales@example.com を無効にしました')).toBeInTheDocument();
    expect(patched).toEqual([{ status: 'disabled' }]);
    const row = screen.getByText('sales@example.com').closest('tr')!;
    expect(within(row).getByText('無効')).toHaveClass('status-badge');
    expect(
      within(row).getByRole('button', { name: 'sales@example.com の状態を有効にする' }),
    ).toHaveTextContent('有効化');
  });

  it('ロール変更で 409 invalid_transition のときは行にエラーを表示する', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/users', () =>
        HttpResponse.json({ items: [ADMIN_USER, SALES_USER], next_cursor: null }),
      ),
      http.patch('/api/v1/users/u-sales', () =>
        HttpResponse.json(
          {
            error: {
              code: 'invalid_transition',
              message: '最後の管理者は変更できません',
              details: [{ field: 'role', reason: 'last_admin' }],
            },
          },
          { status: 409 },
        ),
      ),
    );
    render(<UsersPage me={ADMIN_ME} />);
    const select = await screen.findByRole('combobox', {
      name: 'sales@example.com のロールを変更',
    });

    // Act
    await user.selectOptions(select, 'admin');

    // Assert
    const alert = await screen.findByRole('alert');
    expect(alert).toHaveTextContent('最後の管理者は変更できません');
    expect(alert).toHaveTextContent('ロール: 最後の管理者は変更できません');
    const row = screen.getByText('sales@example.com').closest('tr')!;
    expect(within(row).getByText('営業', { selector: '.role-badge' })).toBeInTheDocument();
  });

  it('非 admin が開いたときは権限がない旨を出す', () => {
    // Arrange
    const salesMe: Me = {
      id: 'u-sales',
      tenant_id: 't1',
      email: 'sales@example.com',
      role: 'sales',
    };

    // Act
    render(<UsersPage me={salesMe} />);

    // Assert
    expect(screen.getByRole('alert')).toHaveTextContent('このページを表示する権限がありません');
  });

  it('続きのページがあるときは続きを読み込むで追加できる', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(
      http.get('/api/v1/users', ({ request }) => {
        const cursor = new URL(request.url).searchParams.get('cursor');
        if (cursor === 'u-sales') {
          return HttpResponse.json({
            items: [
              {
                ...SALES_USER,
                id: 'u-wh',
                email: 'warehouse@example.com',
                display_name: '佐藤 次郎',
                role: 'warehouse',
              },
            ],
            next_cursor: null,
          });
        }
        return HttpResponse.json({ items: [ADMIN_USER, SALES_USER], next_cursor: 'u-sales' });
      }),
    );
    render(<UsersPage me={ADMIN_ME} />);
    await screen.findByText('sales@example.com');

    // Act
    await user.click(screen.getByRole('button', { name: '続きを読み込む' }));

    // Assert
    expect(await screen.findByText('warehouse@example.com')).toBeInTheDocument();
    await waitFor(() =>
      expect(screen.queryByRole('button', { name: '続きを読み込む' })).not.toBeInTheDocument(),
    );
  });
});
