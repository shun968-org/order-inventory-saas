import { setupServer } from 'msw/node';

// テスト用の MSW サーバー。各テストが server.use(...) でハンドラーを差し込む。
export const server = setupServer();
