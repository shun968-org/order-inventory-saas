// ユーザー管理の API 呼び出し。
import { request, type Role } from '../../api/client';

export type UserStatus = 'active' | 'disabled';

export interface User {
  id: string;
  tenant_id: string;
  email: string;
  display_name: string;
  role: Role;
  status: UserStatus;
  last_login_at: string | null;
  created_at: string;
  updated_at: string;
}

export interface UserList {
  items: User[];
  next_cursor: string | null;
}

export interface InviteUserInput {
  email: string;
  display_name: string;
  role: Role;
}

export interface UpdateUserInput {
  display_name?: string;
  role?: Role;
  status?: UserStatus;
}

export function listUsers(params?: { limit?: number; cursor?: string }): Promise<UserList> {
  const query = new URLSearchParams();
  if (params?.limit !== undefined) query.set('limit', String(params.limit));
  if (params?.cursor) query.set('cursor', params.cursor);
  const suffix = query.toString() ? `?${query.toString()}` : '';
  return request<UserList>(`/users${suffix}`);
}

export function createUser(input: InviteUserInput): Promise<User> {
  return request<User>('/users', {
    method: 'POST',
    body: JSON.stringify(input),
  });
}

export function updateUser(id: string, input: UpdateUserInput): Promise<User> {
  return request<User>(`/users/${encodeURIComponent(id)}`, {
    method: 'PATCH',
    body: JSON.stringify(input),
  });
}
