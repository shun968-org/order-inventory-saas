import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest';
import { act, render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { http, HttpResponse } from 'msw';
import { App } from './App';
import { server } from './test/server';

const ADMIN_ME = {
  id: 'u-admin',
  tenant_id: 't1',
  email: 'admin@example.com',
  role: 'admin',
};

const SALES_ME = {
  id: 'u-sales',
  tenant_id: 't1',
  email: 'sales@example.com',
  role: 'sales',
};

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
beforeEach(() => window.history.replaceState(null, '', '/'));
afterEach(() => {
  server.resetHandlers();
  window.history.replaceState(null, '', '/');
});
afterAll(() => server.close());

describe('App', () => {
  it('/api/v1/me の応答を待つ間は role="status" で読み込み中を出す', async () => {
    // Arrange
    let resolveMe!: (response: Response) => void;
    const mePromise = new Promise<Response>((resolve) => {
      resolveMe = resolve;
    });
    server.use(http.get('/api/v1/me', () => mePromise));
    render(<App />);

    // Act
    const loading = screen.getByRole('status');

    // Assert
    expect(loading).toHaveTextContent('読み込み中…');
    await act(async () => {
      resolveMe(HttpResponse.json(ADMIN_ME));
    });
    expect(await screen.findByRole('heading', { name: 'ダッシュボード' })).toBeInTheDocument();
  });

  it('401 のときはログインが必要ですと再読み込みボタンを出す', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/me', () =>
        HttpResponse.json(
          { error: { code: 'unauthenticated', message: 'ログインが必要です', details: [] } },
          { status: 401 },
        ),
      ),
    );

    // Act
    render(<App />);

    // Assert
    expect(await screen.findByRole('heading', { name: 'ログインが必要です' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: '再読み込み' })).toBeInTheDocument();
    expect(screen.queryByRole('navigation', { name: 'メインメニュー' })).not.toBeInTheDocument();
  });

  it('403 のときは未登録のアカウントであることを管理者への依頼つきで出す', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/me', () =>
        HttpResponse.json(
          { error: { code: 'forbidden', message: '権限がありません', details: [] } },
          { status: 403 },
        ),
      ),
    );

    // Act
    render(<App />);

    // Assert
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'このアカウントはまだ登録されていません。管理者に登録を依頼してください',
    );
  });

  it('admin でログインするとダッシュボードにユーザー情報とユーザー管理のナビを出す', async () => {
    // Arrange
    server.use(http.get('/api/v1/me', () => HttpResponse.json(ADMIN_ME)));

    // Act
    render(<App />);

    // Assert
    expect(await screen.findByRole('heading', { name: 'ダッシュボード' })).toBeInTheDocument();
    expect(screen.getByText(/ようこそ、admin@example\.com さん（管理者）/)).toBeInTheDocument();
    expect(screen.getByText('本日の出荷')).toBeInTheDocument();
    expect(screen.getByText('未引当の受注')).toBeInTheDocument();
    const banner = screen.getByRole('banner');
    expect(within(banner).getByText('admin@example.com')).toBeInTheDocument();
    expect(within(banner).getByRole('link', { name: 'ユーザー管理' })).toHaveAttribute(
      'href',
      '/users',
    );
  });

  it('最初のフォーカス可能要素は本文へスキップで、main を指す', async () => {
    // Arrange
    const user = userEvent.setup();
    server.use(http.get('/api/v1/me', () => HttpResponse.json(ADMIN_ME)));
    render(<App />);
    await screen.findByRole('heading', { name: 'ダッシュボード' });

    // Act
    await user.tab();

    // Assert
    const skip = screen.getByRole('link', { name: '本文へスキップ' });
    expect(skip).toHaveFocus();
    expect(skip).toHaveAttribute('href', '#main');
    expect(screen.getByRole('main')).toHaveAttribute('id', 'main');
  });

  it('非 admin のナビにはユーザー管理を出さない', async () => {
    // Arrange
    server.use(http.get('/api/v1/me', () => HttpResponse.json(SALES_ME)));

    // Act
    render(<App />);

    // Assert
    const nav = await screen.findByRole('navigation', { name: 'メインメニュー' });
    expect(within(nav).getByRole('link', { name: 'ダッシュボード' })).toBeInTheDocument();
    expect(within(nav).queryByRole('link', { name: 'ユーザー管理' })).not.toBeInTheDocument();
  });

  it('非 admin が /users を直接開くと権限がない旨とダッシュボードへのリンクを出す', async () => {
    // Arrange
    window.history.replaceState(null, '', '/users');
    server.use(http.get('/api/v1/me', () => HttpResponse.json(SALES_ME)));

    // Act
    render(<App />);

    // Assert
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'このページを表示する権限がありません',
    );
    expect(screen.getByRole('link', { name: 'ダッシュボードへ戻る' })).toHaveAttribute('href', '/');
  });

  it('admin が /users を開くとユーザー一覧を表示する', async () => {
    // Arrange
    window.history.replaceState(null, '', '/users');
    server.use(
      http.get('/api/v1/me', () => HttpResponse.json(ADMIN_ME)),
      http.get('/api/v1/users', () =>
        HttpResponse.json({
          items: [
            {
              id: 'u-sales',
              tenant_id: 't1',
              email: 'sales@example.com',
              display_name: '山田 太郎',
              role: 'sales',
              status: 'active',
              last_login_at: null,
              created_at: '2027-01-01T00:00:00Z',
              updated_at: '2027-01-01T00:00:00Z',
            },
          ],
          next_cursor: null,
        }),
      ),
    );

    // Act
    render(<App />);

    // Assert
    expect(await screen.findByText('sales@example.com')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'ユーザー管理' })).toBeInTheDocument();
  });

  it('存在しないパスはページが見つかりませんを出す', async () => {
    // Arrange
    window.history.replaceState(null, '', '/unknown');
    server.use(http.get('/api/v1/me', () => HttpResponse.json(ADMIN_ME)));

    // Act
    render(<App />);

    // Assert
    expect(
      await screen.findByRole('heading', { name: 'ページが見つかりません' }),
    ).toBeInTheDocument();
  });
});
