// ログイン中のユーザを取得するフック。
import { useCallback, useEffect, useState } from 'react';
import { toErrorState, type ErrorState } from '../../api/client';
import { getMe, type Me } from './api';

export interface UseMeResult {
  me: Me | null;
  error: ErrorState | null;
  reload: () => void;
}

// 初回・再試行で取得し、別タブから戻ったとき(window の focus)も取り直す。
// ロールが変わっていれば、ナビや権限のない操作をすぐ追従させる。
// 権限がなくなっていた(403)ときは、古い me を残さずエラーにする。
export function useMe(): UseMeResult {
  const [me, setMe] = useState<Me | null>(null);
  const [error, setError] = useState<ErrorState | null>(null);
  const [reloadKey, setReloadKey] = useState(0);

  useEffect(() => {
    let cancelled = false;
    setMe(null);
    setError(null);
    function load() {
      getMe()
        .then((user) => {
          if (cancelled) return;
          setMe(user);
          setError(null);
        })
        .catch((e: unknown) => {
          if (cancelled) return;
          setMe(null);
          setError(toErrorState(e));
        });
    }
    load();
    window.addEventListener('focus', load);
    return () => {
      cancelled = true;
      window.removeEventListener('focus', load);
    };
  }, [reloadKey]);

  const reload = useCallback(() => setReloadKey((key) => key + 1), []);

  return { me, error, reload };
}
