import type { ReactNode } from 'react';
import { Link } from 'react-router';
import type { Role } from '../api/client';

interface RequireRolesProps {
  role: Role;
  allow: Role[];
  children: ReactNode;
}

// ロールが許可されていない画面を直接開いたときの表示。ダッシュボードへ戻す。
export function RequireRoles({ role, allow, children }: RequireRolesProps) {
  if (!allow.includes(role)) {
    return (
      <section>
        <h2 tabIndex={-1}>アクセスできません</h2>
        <p role="alert" className="error">
          このページを表示する権限がありません
        </p>
        <p>
          <Link to="/">ダッシュボードへ戻る</Link>
        </p>
      </section>
    );
  }
  return <>{children}</>;
}
