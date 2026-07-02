"use client";

import { useState, useMemo } from "react";

/**
 * Client-side pagination for admin list pages. The pages fetch the full list and
 * filter client-side, so search/filter correctly covers ALL rows; this slices the
 * already-filtered rows into pages. The current page is clamped during render, so
 * when a search narrows results below the current page it snaps back into range
 * automatically (no effect / no setState-in-effect).
 */
export function usePagination<T>(items: T[], pageSize = 15) {
  const [rawPage, setPage] = useState(1);
  const totalPages = Math.max(1, Math.ceil(items.length / pageSize));
  const page = Math.min(Math.max(1, rawPage), totalPages);

  const pageItems = useMemo(
    () => items.slice((page - 1) * pageSize, page * pageSize),
    [items, page, pageSize],
  );

  return { page, setPage, totalPages, pageItems, total: items.length, pageSize };
}

export default function AdminPagination({
  page, totalPages, total, pageSize, onPage,
}: {
  page: number; totalPages: number; total: number; pageSize: number; onPage: (p: number) => void;
}) {
  if (total === 0) return null;
  const from = (page - 1) * pageSize + 1;
  const to = Math.min(page * pageSize, total);
  const btn = "px-3 py-1.5 rounded-lg text-xs font-semibold border transition-colors disabled:opacity-40 disabled:cursor-not-allowed";
  const btnStyle: React.CSSProperties = { borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8", background: "transparent" };

  return (
    <div className="flex items-center justify-between gap-3 pt-4 mt-2 flex-wrap">
      <p className="text-xs" style={{ color: "#64748b" }}>
        Showing <span style={{ color: "#94a3b8" }}>{from}–{to}</span> of <span style={{ color: "#94a3b8" }}>{total}</span>
      </p>
      <div className="flex items-center gap-2">
        <button className={btn} style={btnStyle} disabled={page <= 1} onClick={() => onPage(page - 1)}>← Previous</button>
        <span className="text-xs" style={{ color: "#64748b" }}>Page {page} of {totalPages}</span>
        <button className={btn} style={btnStyle} disabled={page >= totalPages} onClick={() => onPage(page + 1)}>Next →</button>
      </div>
    </div>
  );
}
