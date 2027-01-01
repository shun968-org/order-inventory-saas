import { NavLink } from 'react-router';
import { ROLE_LABELS, type Me, type Role } from '../api/client';

interface HeaderProps {
  me: Me;
}

interface NavItem {
  to: string;
  label: string;
  roles: Role[];
  end?: boolean;
}

// メニューの項目と、その画面を見られるロール(docs/domain-model.md のロールと権限の表)。
const NAV_ITEMS: NavItem[] = [
  { to: '/', label: 'ダッシュボード', roles: ['admin', 'sales', 'warehouse'], end: true },
  { to: '/sales-orders', label: '受注', roles: ['admin', 'sales'] },
  { to: '/shipments', label: '出荷', roles: ['admin', 'warehouse'] },
  { to: '/invoices', label: '請求', roles: ['admin', 'sales'] },
  { to: '/closings', label: '月次締め', roles: ['admin'] },
  { to: '/stocks', label: '在庫', roles: ['admin', 'sales', 'warehouse'] },
  { to: '/goods-receipts', label: '入荷', roles: ['admin', 'sales', 'warehouse'] },
  { to: '/stock-adjustments', label: '棚卸調整', roles: ['admin', 'sales', 'warehouse'] },
  { to: '/customers', label: '取引先', roles: ['admin', 'sales', 'warehouse'] },
  { to: '/products', label: '商品', roles: ['admin', 'sales', 'warehouse'] },
  { to: '/warehouses', label: '倉庫', roles: ['admin', 'sales', 'warehouse'] },
  { to: '/users', label: 'ユーザー管理', roles: ['admin'] },
  { to: '/audit-logs', label: '監査ログ', roles: ['admin'] },
];

// ヘッダー。アプリ名、ログイン中のユーザ情報、ナビゲーションを表示する。
// ロールで見られない画面はメニューに出さない。
export function Header({ me }: HeaderProps) {
  return (
    <header className="app-header">
      <div className="header-inner">
        <h1>受発注・在庫管理</h1>
        <nav className="app-nav" aria-label="メインメニュー">
          {NAV_ITEMS.filter((item) => item.roles.includes(me.role)).map((item) => (
            <NavLink key={item.to} to={item.to} end={item.end}>
              {item.label}
            </NavLink>
          ))}
        </nav>
        <div className="identity-strip">
          <span className="identity-email">{me.email}</span>
          <span className={`role-badge role-${me.role}`}>{ROLE_LABELS[me.role]}</span>
          <a className="logout-link" href="/logout">
            ログアウト
          </a>
        </div>
      </div>
    </header>
  );
}
