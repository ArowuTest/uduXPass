"use client";

export interface CursorPaginationState {
  page: number;
  canPrevious: boolean;
  canNext: boolean;
  previous: () => void;
  next: () => void;
}

export default function CursorPagination({ state, loading = false }: { state: CursorPaginationState; loading?: boolean }) {
  const button = "px-3 py-1.5 rounded-lg text-xs font-semibold border disabled:opacity-40 disabled:cursor-not-allowed";
  const style = { borderColor: "rgba(255,255,255,0.1)", color: "#94a3b8" };
  return (
    <div className="flex items-center justify-between gap-3 pt-4 mt-2">
      <p className="text-xs" style={{ color: "#64748b" }}>Page {state.page}</p>
      <div className="flex items-center gap-2">
        <button className={button} style={style} disabled={loading || !state.canPrevious} onClick={state.previous}>← Previous</button>
        <button className={button} style={style} disabled={loading || !state.canNext} onClick={state.next}>Next →</button>
      </div>
    </div>
  );
}
