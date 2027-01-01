// ログイン中のユーザの API 呼び出し。
import { request, type Me } from '../../api/client';

export type { Me } from '../../api/client';

export function getMe(): Promise<Me> {
  return request<Me>('/me');
}
