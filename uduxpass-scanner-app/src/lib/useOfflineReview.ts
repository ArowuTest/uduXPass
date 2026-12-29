import { useCallback, useEffect, useRef, useState } from 'react';
import { getOfflineReview } from './offlineDB';

export function useOfflineReview(scannerId?: string) {
  const [review, setReview] = useState<Awaited<ReturnType<typeof getOfflineReview>> | null>(null);
  const [error, setError] = useState(false);
  const request = useRef(0);
  const refresh = useCallback(async () => {
    const id = ++request.current;
    if (!scannerId) return;
    try {
      const result = await getOfflineReview(scannerId);
      if (id === request.current) {
        setError(false);
        setReview(result);
      }
      return result;
    } catch {
      if (id === request.current) {
        setError(true);
        setReview(null);
      }
    }
  }, [scannerId]);

  useEffect(() => {
    const update = () => { void refresh(); };
    setReview(null);
    update();
    window.addEventListener('scanner:sync-complete', update);
    window.addEventListener('focus', update);
    return () => {
      request.current++;
      window.removeEventListener('scanner:sync-complete', update);
      window.removeEventListener('focus', update);
    };
  }, [refresh]);

  return { review, error, refresh };
}
