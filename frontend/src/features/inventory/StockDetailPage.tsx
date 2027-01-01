import { useEffect, useRef, useState } from 'react';
import { Link, useParams } from 'react-router';
import { toErrorState, type ErrorState, type Me } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import { formatDateTime, formatQuantity } from '../../lib/format';
import { getStock, type StockDetail } from './api';

// 在庫詳細ページ。全ロールが閲覧できる。有効な引当の内訳と入荷・棚卸調整へのリンクを出す。
export function StockDetailPage({ me: _me }: { me: Me }) {
  const { warehouseId, productId } = useParams<{ warehouseId: string; productId: string }>();
  const [stock, setStock] = useState<StockDetail | null>(null);
  const [loadError, setLoadError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const headingRef = useRef<HTMLHeadingElement>(null);

  useEffect(() => {
    if (!warehouseId || !productId) return;
    let cancelled = false;
    setStock(null);
    setLoadError(null);
    getStock(warehouseId, productId)
      .then((data) => {
        if (cancelled) return;
        setStock(data);
      })
      .catch((e: unknown) => {
        if (cancelled) return;
        setLoadError(toErrorState(e));
      });
    return () => {
      cancelled = true;
    };
  }, [warehouseId, productId, reloadKey]);

  if (!warehouseId || !productId) {
    return (
      <section>
        <h2 tabIndex={-1}>在庫詳細</h2>
        <p role="alert" className="error">
          倉庫と商品が指定されていません
        </p>
        <p>
          <Link to="/stocks">在庫一覧へ戻る</Link>
        </p>
      </section>
    );
  }

  return (
    <section aria-busy={stock === null && !loadError}>
      <div className="section-heading">
        <h2 ref={headingRef} tabIndex={-1}>
          {stock ? `在庫詳細: ${stock.product_name}` : '在庫詳細'}
        </h2>
        <Link to="/stocks">在庫一覧へ戻る</Link>
      </div>
      {loadError && (
        <div className="error-block">
          <ErrorNotice error={loadError} />
          <button
            type="button"
            className="secondary"
            onClick={() => setReloadKey((key) => key + 1)}
          >
            再試行
          </button>
        </div>
      )}
      {stock === null ? (
        !loadError && <p role="status">読み込み中…</p>
      ) : (
        <>
          <div className="table-wrapper">
            <table>
              <caption className="visually-hidden">在庫の数値</caption>
              <tbody>
                <tr>
                  <th scope="row">倉庫</th>
                  <td>
                    <span className="mono">{stock.warehouse_code}</span> {stock.warehouse_name}
                  </td>
                </tr>
                <tr>
                  <th scope="row">商品</th>
                  <td>
                    <span className="mono">{stock.product_code}</span> {stock.product_name}
                  </td>
                </tr>
                <tr>
                  <th scope="row">単位</th>
                  <td>{stock.unit}</td>
                </tr>
                <tr>
                  <th scope="row">実在庫</th>
                  <td>{formatQuantity(stock.on_hand, stock.unit)}</td>
                </tr>
                <tr>
                  <th scope="row">引当済</th>
                  <td>{formatQuantity(stock.allocated, stock.unit)}</td>
                </tr>
                <tr>
                  <th scope="row">利用可能</th>
                  <td className={stock.available === 0 ? 'error' : undefined}>
                    {stock.available === 0 ? (
                      <strong>{formatQuantity(stock.available, stock.unit)}</strong>
                    ) : (
                      formatQuantity(stock.available, stock.unit)
                    )}
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
          <p className="error-actions">
            <Link to="/goods-receipts">入荷を登録</Link>
            <Link to="/stock-adjustments">棚卸調整を登録</Link>
          </p>
          <h3>有効な引当の内訳</h3>
          {stock.allocations.length === 0 ? (
            <p className="empty-hint">有効な引当はありません</p>
          ) : (
            <div className="table-wrapper">
              <table>
                <caption className="visually-hidden">有効な引当の内訳</caption>
                <thead>
                  <tr>
                    <th scope="col">受注番号</th>
                    <th scope="col">数量</th>
                    <th scope="col">作成日時</th>
                  </tr>
                </thead>
                <tbody>
                  {stock.allocations.map((allocation) => (
                    <tr key={allocation.id}>
                      <td data-label="受注番号" className="mono">
                        {allocation.order_no}
                      </td>
                      <td data-label="数量">{formatQuantity(allocation.quantity, stock.unit)}</td>
                      <td data-label="作成日時">{formatDateTime(allocation.created_at)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </>
      )}
    </section>
  );
}
