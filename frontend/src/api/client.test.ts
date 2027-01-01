import { afterAll, afterEach, beforeAll, describe, expect, it, vi } from 'vitest';
import { http, HttpResponse } from 'msw';
import {
  ApiError,
  NetworkError,
  REQUEST_TIMEOUT_MS,
  TimeoutError,
  errorMessage,
  reasonLabel,
  request,
  toErrorState,
} from './client';
import { server } from '../test/server';

beforeAll(() => server.listen({ onUnhandledFrame: 'error' }));
afterEach(() => {
  server.resetHandlers();
  vi.useRealTimers();
});
afterAll(() => server.close());

describe('api クライアント', () => {
  it('エラー応答の JSON を status・code・message・details に解釈して ApiError を投げる', async () => {
    // Arrange
    server.use(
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

    // Act
    const promise = request('/users', {
      method: 'POST',
      body: JSON.stringify({ email: 'bad' }),
    });

    // Assert
    await expect(promise).rejects.toBeInstanceOf(ApiError);
    await expect(promise).rejects.toMatchObject({
      status: 400,
      code: 'validation_failed',
      message: '入力内容に誤りがあります',
      details: [{ field: 'email', reason: 'invalid_format' }],
    });
  });

  it('details のないエラー応答でも details を空配列にする', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/users', () =>
        HttpResponse.json(
          { error: { code: 'forbidden', message: '権限がありません' } },
          { status: 403 },
        ),
      ),
    );

    // Act
    const promise = request('/users');

    // Assert
    await expect(promise).rejects.toMatchObject({
      status: 403,
      code: 'forbidden',
      message: '権限がありません',
      details: [],
    });
  });

  it('Content-Type が JSON でないエラー応答は本文を表示せず既定のメッセージにする', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/users', () =>
        new HttpResponse('<html><body>502 Bad Gateway</body></html>', {
          status: 502,
          headers: { 'Content-Type': 'text/html' },
        }),
      ),
    );

    // Act
    const promise = request('/users');

    // Assert
    await expect(promise).rejects.toMatchObject({
      status: 502,
      code: 'internal',
      message: 'サーバーでエラーが発生しました',
      details: [],
    });
  });

  it('Content-Type が JSON でも壊れた本文なら既定のメッセージにする', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/users', () =>
        new HttpResponse('not json', {
          status: 500,
          headers: { 'Content-Type': 'application/json' },
        }),
      ),
    );

    // Act
    const promise = request('/users');

    // Assert
    await expect(promise).rejects.toMatchObject({
      status: 500,
      code: 'internal',
      message: 'サーバーでエラーが発生しました',
    });
  });

  it('message のない 401 はコード unauthenticated とログインのメッセージにする', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/me', () =>
        HttpResponse.json({ error: { code: 'unauthenticated' } }, { status: 401 }),
      ),
    );

    // Act
    const promise = request('/me');

    // Assert
    await expect(promise).rejects.toMatchObject({
      status: 401,
      code: 'unauthenticated',
      message: 'ログインが必要です',
    });
  });

  it('204 No Content では undefined を返す', async () => {
    // Arrange
    server.use(
      http.delete('/api/v1/users/1', () => new HttpResponse(null, { status: 204 })),
    );

    // Act
    const result = await request('/users/1', { method: 'DELETE' });

    // Assert
    expect(result).toBeUndefined();
  });

  it('成功応答は JSON を返す', async () => {
    // Arrange
    server.use(
      http.get('/api/v1/me', () =>
        HttpResponse.json({
          id: 'u1',
          tenant_id: 't1',
          email: 'admin@example.com',
          role: 'admin',
        }),
      ),
    );

    // Act
    const result = await request<{ email: string }>('/me');

    // Assert
    expect(result.email).toBe('admin@example.com');
  });

  it('応答がないときはタイムアウトして TimeoutError を投げる', async () => {
    // Arrange
    vi.useFakeTimers();
    server.use(
      http.get('/api/v1/users', async () => {
        await new Promise(() => {});
        return HttpResponse.json({ items: [], next_cursor: null });
      }),
    );

    // Act
    const promise = request('/users');
    const assertion = expect(promise).rejects.toBeInstanceOf(TimeoutError);
    await vi.advanceTimersByTimeAsync(REQUEST_TIMEOUT_MS);

    // Assert
    await assertion;
  });

  it('通信できないときは NetworkError を投げる', async () => {
    // Arrange
    server.use(http.get('/api/v1/users', () => HttpResponse.error()));

    // Act
    const promise = request('/users');

    // Assert
    await expect(promise).rejects.toBeInstanceOf(NetworkError);
  });

  it('errorMessage はエラーの種類に応じたメッセージを返す', () => {
    // Arrange
    const apiError = new ApiError(400, 'validation_failed', '入力内容に誤りがあります');
    const unauthorized = new ApiError(401, 'unauthenticated', '認証が必要です');
    const timeout = new TimeoutError();
    const network = new NetworkError();
    const other = new Error('unknown');

    // Act
    const results = [
      errorMessage(apiError),
      errorMessage(unauthorized),
      errorMessage(timeout),
      errorMessage(network),
      errorMessage(other),
    ];

    // Assert
    expect(results).toEqual([
      '入力内容に誤りがあります',
      'ログインが必要です',
      '応答がありません。再試行してください',
      'ネットワークに接続できません。接続を確認して再試行してください',
      '通信に失敗しました',
    ]);
  });

  it('toErrorState はステータス・コード・メッセージ・詳細をまとめる', () => {
    // Arrange
    const apiError = new ApiError(409, 'invalid_transition', '最後の管理者は変更できません', [
      { field: 'role', reason: 'last_admin' },
    ]);

    // Act
    const state = toErrorState(apiError);

    // Assert
    expect(state).toEqual({
      status: 409,
      code: 'invalid_transition',
      message: '最後の管理者は変更できません',
      details: [{ field: 'role', reason: 'last_admin' }],
    });
  });

  it('reasonLabel は対応表の reason を日本語にし、未知の reason はそのまま返す', () => {
    // Act
    const known = reasonLabel('required');
    const unknown = reasonLabel('custom_reason');
    const empty = reasonLabel(undefined);

    // Assert
    expect(known).toBe('入力してください');
    expect(unknown).toBe('custom_reason');
    expect(empty).toBe('入力内容を確認してください');
  });
});
