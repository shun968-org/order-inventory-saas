import { useEffect, useId, useRef, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { toErrorState, type ErrorState, type Me } from '../../api/client';
import { ErrorNotice } from '../../components/ErrorNotice';
import { formatQuantity } from '../../lib/format';
import {
  listProductOptions,
  listStocks,
  listWarehouseOptions,
  type ProductOption,
  type Stock,
  type WarehouseOption,
} from './api';

// 在庫一覧ページ。全ロールが閲覧できる。絞り込みの条件は URL のクエリに持つ。
export function StocksPage({ me: _me }: { me: Me }) {
  const [searchParams, setSearchParams] = useSearchParams();
  const warehouseId = searchParams.get('warehouse_id') ?? '';
  const productId = searchParams.get('product_id') ?? '';

  const [warehouses, setWarehouses] = useState<WarehouseOption[] | null>(null);
  const [products, setProducts] = useState<ProductOption[] | null>(null);
  const [optionsError, setOptionsError] = useState<ErrorState | null>(null);
  const [optionsReloadKey, setOptionsReloadKey] = useState(0);

  const [stocks, setStocks] = useState<Stock[] | null>(null);
  const [nextCursor, setNextCursor] = useState<string | null>(null);
  const [listError, setListError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);
  const [loadingMore, setLoadingMore] = useState(false);
  const headingRef = useRef<HTMLHeadingElement>(null);
  const baseId = useId();

  useEffect(() => {
    let cancelled = false;
    setOptionsError(null);
    Promise.all([listWarehouseOptions(), listProductOptions()])
      .then(([warehouseItems, productItems]) => {
        if (cancelled) return;
        setWarehouses(warehouseItems);
        setProducts(productItems);
      })
      .catch((e: unknown) => {
        if (cancelled) return;
        setOptionsError(toErrorState(e));
      });
    return () => {
      cancelled = true;
    };
  }, [optionsReloadKey]);

  useEffect(() => {
    let cancelled = false;
    setStocks(null);
    setListError(null);
    listStocks({
      warehouse_id: warehouseId || undefined,
      product_id: productId || undefined,
    })
      .then((list) => {
        if (cancelled) return;
        setStocks(list.items);
        setNextCursor(list.next_cursor);
      })
      .catch((e: unknown) => {
        if (cancelled) return;
        setListError(toErrorState(e));
      });
    return () => {
      cancelled = true;
    };
  }, [warehouseId, productId, reloadKey]);

  function updateFilter(key: 'warehouse_id' | 'product_id', value: string) {
    const next = new URLSearchParams(searchParams);
    if (value) {
      next.set(key, value);
    } else {
      next.delete(key);
    }
    setSearchParams(next, { replace: true });
  }

  function reload() {
    setReloadKey((key) => key + 1);
  }

  async function loadMore() {
    if (!nextCursor || loadingMore) return;
    setLoadingMore(true);
    try {
      const list = await listStocks({
        warehouse_id: warehouseId || undefined,
        product_id: productId || undefined,
        cursor: nextCursor,
      });
      setStocks((prev) => [...(prev ?? []), ...list.items]);
      setNextCursor(list.next_cursor);
    } catch (e: unknown) {
      setListError(toErrorState(e));
    } finally {
      setLoadingMore(false);
    }
  }

  return (
    <section aria-busy={stocks === null && !listError}>
      <div className="section-heading">
        <h2 ref={headingRef} tabIndex={-1}>
          在庫一覧
        </h2>
        {stocks !== null && <span className="list-count">{stocks.length} 件</span>}
      </div>
      <p className="role-description">
        倉庫・商品で絞り込み、実在庫・引当済・利用可能を確認できます。利用可能が 0 の行は赤字で示します。
      </p>
      {optionsError && (
        <div className="error-block">
          <ErrorNotice error={optionsError} />
          <button
            type="button"
            className="secondary"
            onClick={() => setOptionsReloadKey((key) => key + 1)}
          >
            再試行
          </button>
        </div>
      )}
      <form className="invite-form" aria-label="在庫の絞り込み" onSubmit={(e) => e.preventDefault()}>
        <div className="form-field">
          <label htmlFor={`${baseId}-warehouse`}>倉庫</label>
          <select
            id={`${baseId}-warehouse`}
            value={warehouseId}
            onChange={(e) => updateFilter('warehouse_id', e.target.value)}
          >
            <option value="">すべての倉庫</option>
            {(warehouses ?? []).map((w) => (
              <option key={w.id} value={w.id}>
                {w.code} {w.name}
              </option>
            ))}
          </select>
        </div>
        <div className="form-field">
          <label htmlFor={`${baseId}-product`}>商品</label>
          <select
            id={`${baseId}-product`}
            value={productId}
            onChange={(e) => updateFilter('product_id', e.target.value)}
          >
            <option value="">すべての商品</option>
            {(products ?? []).map((p) => (
              <option key={p.id} value={p.id}>
                {p.code} {p.name}
              </option>
            ))}
          </select>
        </div>
      </form>
      {listError && (
        <div className="error-block">
          <ErrorNotice error={listError} />
          <button type="button" className="secondary" onClick={reload}>
            再試行
          </button>
        </div>
      )}
      {stocks === null ? (
        !listError && <p role="status">読み込み中…</p>
      ) : stocks.length === 0 ? (
        <div className="empty-state">
          <p>条件に合う在庫がありません</p>
          <p className="empty-hint">
            絞り込みを変えるか、入荷・棚卸調整の画面から在庫を登録できます
          </p>
          <p>
            <Link to="/goods-receipts">入荷へ</Link>
            {' / '}
            <Link to="/stock-adjustments">棚卸調整へ</Link>
          </p>
        </div>
      ) : (
        <>
          <div className="table-wrapper">
            <table>
              <caption className="visually-hidden">在庫一覧</caption>
              <thead>
                <tr>
                  <th scope="col">倉庫</th>
                  <th scope="col">商品</th>
                  <th scope="col">単位</th>
                  <th scope="col">実在庫</th>
                  <th scope="col">引当済</th>
                  <th scope="col">利用可能</th>
                  <th scope="col">操作</th>
                </tr>
              </thead>
              <tbody>
                {stocks.map((stock) => {
                  const short = stock.available === 0;
                  return (
                    <tr key={`${stock.warehouse_id}-${stock.product_id}`}>
                      <td data-label="倉庫">
                        <span className="mono">{stock.warehouse_code}</span> {stock.warehouse_name}
                      </td>
                      <td data-label="商品">
                        <span className="mono">{stock.product_code}</span> {stock.product_name}
                      </td>
                      <td data-label="単位">{stock.unit}</td>
                      <td data-label="実在庫">{formatQuantity(stock.on_hand, stock.unit)}</td>
                      <td data-label="引当済">{formatQuantity(stock.allocated, stock.unit)}</td>
                      <td data-label="利用可能" className={short ? 'error' : undefined}>
                        {short ? (
                          <strong>{formatQuantity(stock.available, stock.unit)}</strong>
                        ) : (
                          formatQuantity(stock.available, stock.unit)
                        )}
                      </td>
                      <td data-label="操作" className="actions-cell">
                        <Link
                          to={`/stocks/${encodeURIComponent(stock.warehouse_id)}/${encodeURIComponent(stock.product_id)}`}
                        >
                          詳細
                        </Link>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
          {nextCursor && (
            <div className="load-more">
              <button
                type="button"
                className="secondary"
                onClick={() => {
                  void loadMore();
                }}
                disabled={loadingMore}
                aria-busy={loadingMore || undefined}
              >
                {loadingMore ? '読み込み中…' : '続きを読み込む'}
              </button>
            </div>
          )}
        </>
      )}
    </section>
  );
}
