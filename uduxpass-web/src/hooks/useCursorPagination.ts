"use client";

import { useCallback, useState } from "react";

export function useCursorPagination() {
  const [history, setHistory] = useState<(string | null)[]>([null]);
  const [index, setIndex] = useState(0);
  const [nextCursor, setNextCursor] = useState<string | null>(null);
  const [hasMore, setHasMore] = useState(false);

  const reset = useCallback(() => {
    setHistory([null]); setIndex(0); setNextCursor(null); setHasMore(false);
  }, []);
  const accept = useCallback((pagination?: { has_more?: boolean; next_cursor?: string }) => {
    setHasMore(Boolean(pagination?.has_more && pagination?.next_cursor));
    setNextCursor(pagination?.next_cursor ?? null);
  }, []);
  const next = useCallback(() => {
    if (!hasMore || !nextCursor) return;
    setHistory(current => [...current.slice(0, index + 1), nextCursor]);
    setIndex(current => current + 1);
  }, [hasMore, index, nextCursor]);
  const previous = useCallback(() => setIndex(current => Math.max(0, current - 1)), []);

  return { cursor: history[index], page: index + 1, canPrevious: index > 0, canNext: hasMore, next, previous, reset, accept };
}
