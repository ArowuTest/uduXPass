import { useEffect, useRef, useState } from "react";

export interface GrantSummary {
  role: string;
  permissions_explicit: boolean;
  effective_permissions: string[];
}

export function AccountGrants({ account }: { account: GrantSummary }) {
  const grants = account.effective_permissions;
  if (account.role === "super_admin") return <p className="text-sm text-amber-300">Full access by super admin role</p>;
  if (!Array.isArray(grants)) return <p role="alert">Permission details unavailable</p>;
  return (
    <section className="space-y-2 py-2 text-sm text-slate-200">
      <h4 className="font-semibold">{account.permissions_explicit ? "Account permissions" : "Role defaults"}</h4>
      {grants.length === 0 ? <p>No permissions granted</p> : (
        <ul className="flex flex-wrap gap-2">
          {grants.map(grant => <li className="rounded bg-slate-800 px-2 py-1 text-xs" key={grant}>{grant.replaceAll("_", " ")}</li>)}
        </ul>
      )}
    </section>
  );
}

type RosterPage<T> = {
  rows: T[];
  pagination: { page: number; limit: number; total: number };
};

// The portal filters and counts locally. Publish only complete, consistent pages.
export function useStaffRoster<T extends { id: string }>(readPage: (page: number, limit: number) => Promise<RosterPage<T>>) {
  const [rows, setRows] = useState<T[]>([]);
  const [loading, setLoading] = useState(true);
  const [failed, setFailed] = useState(false);
  const generation = useRef(0);
  useEffect(() => () => { generation.current++; }, []);

  async function reload() {
    const current = ++generation.current;
    setLoading(true);
    setFailed(false);
    const result: T[] = [];
    const ids = new Set<string>();
    const limit = 100;
    let total: number | undefined;
    try {
      for (let page = 1; ; page++) {
        const { rows, pagination } = await readPage(page, limit);
        if (generation.current !== current) return;
        total ??= pagination.total;
        if (!Number.isSafeInteger(total) || total < 0 || pagination.page !== page ||
          pagination.limit !== limit || pagination.total !== total || !Array.isArray(rows) ||
          rows.length !== Math.min(limit, total - result.length)) throw new Error("Incomplete roster");
        for (const row of rows) {
          if (!row.id || ids.has(row.id)) throw new Error("Invalid or duplicate account");
          ids.add(row.id);
          result.push(row);
        }
        if (result.length === total) break;
      }
      setRows(result);
    } catch {
      if (generation.current === current) {
        setRows([]);
        setFailed(true);
      }
    } finally {
      if (generation.current === current) setLoading(false);
    }
  }
  return { rows, setRows, loading, failed, reload };
}
