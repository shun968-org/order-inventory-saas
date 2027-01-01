import { Link, useNavigate } from 'react-router';
import type { Me } from '../../api/client';
import { createSalesOrder, type SalesOrderInput } from './api';
import { SalesOrderForm } from './SalesOrderForm';

// 受注の新規作成。作成に成功したら詳細画面へ移る。
export function SalesOrderNewPage({ me }: { me: Me }) {
  const navigate = useNavigate();

  async function handleSubmit(input: SalesOrderInput) {
    const created = await createSalesOrder(input);
    navigate(`/sales-orders/${created.id}`);
  }

  return (
    <section>
      <div className="section-heading">
        <h2 tabIndex={-1}>受注の新規作成</h2>
      </div>
      <p className="lead">
        <Link to="/sales-orders">受注一覧へ戻る</Link>
      </p>
      <p className="hint">
        作成した受注は下書きになります。内容を確認してから「確認する」で与信チェックと引当を行います。
      </p>
      <SalesOrderForm me={me} submitLabel="作成する" onSubmit={handleSubmit} />
    </section>
  );
}
