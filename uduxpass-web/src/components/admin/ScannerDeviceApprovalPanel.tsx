"use client";

import { useStaffAccess } from "@/lib/adminAccess";
import { useCallback, useEffect, useState } from "react";
import { CheckCircle2, ShieldAlert, Smartphone, X } from "lucide-react";
import { adminApi } from "@/api";

type DeviceStatus = "PENDING" | "ACTIVE" | "REVOKED";
interface ScannerDevice {
  id: string;
  scanner_id: string;
  label: string;
  status: DeviceStatus;
  fingerprint: string;
  created_at: string;
  approved_at?: string | null;
  revoked_at?: string | null;
}

interface Props {
  scannerId: string;
  scannerUsername: string;
  onClose: () => void;
}

function formatFailure(error: unknown): string {
  if (typeof error === "object" && error !== null && "response" in error) {
    const response = (error as { response?: { data?: { message?: string }; status?: number } }).response;
    if (response?.status === 403) return "Your Admin account does not have Scanner management permission.";
    if (response?.status === 409) return "This device has changed status. Refresh and review its current state.";
    if (response?.data?.message) return response.data.message;
  }
  return "Scanner device action could not be completed. No approval or revocation was assumed.";
}

const statusStyles: Record<DeviceStatus, string> = {
  PENDING: "text-amber-300 bg-amber-400/10 border-amber-400/30",
  ACTIVE: "text-emerald-300 bg-emerald-400/10 border-emerald-400/30",
  REVOKED: "text-red-300 bg-red-400/10 border-red-400/30",
};

export default function ScannerDeviceApprovalPanel({ scannerId, scannerUsername, onClose }: Props) {
  const access = useStaffAccess();
  const [devices, setDevices] = useState<ScannerDevice[]>([]);
  const [loading, setLoading] = useState(true);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const refresh = useCallback(async () => {
    setLoading(true);
    setError("");
    try {
      const response = await adminApi.getScannerDevices(scannerId);
      const rows = response.data?.data?.devices;
      if (!Array.isArray(rows)) throw new Error("Device list is malformed");
      setDevices(rows);
    } catch (cause) {
      setError(formatFailure(cause));
    } finally {
      setLoading(false);
    }
  }, [scannerId]);

  useEffect(() => { void refresh(); }, [refresh]);

  const changeStatus = async (device: ScannerDevice, next: "ACTIVE" | "REVOKED") => {
    if (busyId) return;
    if (next === "REVOKED" && !window.confirm(
      "Revoke this Scanner device? Existing offline leases will be invalidated and cannot be restored.",
    )) return;
    setBusyId(device.id);
    setError("");
    setNotice("");
    try {
      const response = next === "ACTIVE"
        ? await adminApi.approveScannerDevice(scannerId, device.id)
        : await adminApi.revokeScannerDevice(scannerId, device.id);
      const returned = response.data?.data as Partial<ScannerDevice> | undefined;
      if (returned?.id !== device.id || returned?.status !== next) {
        throw new Error("Server did not confirm the requested device state");
      }
      await refresh();
      setNotice(next === "ACTIVE"
        ? "Device approved. A new signed offline manifest is required before admission."
        : "Device revoked. Outstanding signed offline leases have been fenced.");
    } catch (cause) {
      // Refresh the authoritative server state first, then preserve the
      // action error so it remains visible to the Admin.
      const message = formatFailure(cause);
      await refresh();
      setError(message);
    } finally {
      setBusyId(null);
    }
  };

  return (
    <section className="p-6" aria-label="Scanner device approvals" data-testid="scanner-device-approvals">
      <div className="flex items-start justify-between gap-3 mb-4">
        <div>
          <h2 className="text-lg font-bold text-slate-100 flex items-center gap-2">
            <Smartphone className="w-5 h-5" aria-hidden /> Scanner devices
          </h2>
          <p className="text-xs text-slate-400 mt-1">
            @{scannerUsername} — approve a registered public key before this device can scan offline.
          </p>
        </div>
        <button type="button" aria-label="Close device approvals" onClick={onClose} className="p-1 text-slate-400 hover:text-slate-100">
          <X className="w-5 h-5" />
        </button>
      </div>
      <p className="text-xs text-slate-400 mb-3">
        Online scanning does not require a device approval. Offline admission requires an active device,
        a signed short-lived manifest and final server reconciliation.
      </p>
      {error && <p role="alert" className="mb-3 text-xs text-red-300">{error}</p>}
      {notice && <p role="status" className="mb-3 text-xs text-emerald-300">{notice}</p>}
      <div className="flex justify-end mb-2">
        <button type="button" onClick={() => void refresh()} disabled={loading || !!busyId}
          className="text-xs font-semibold text-amber-300 disabled:opacity-50 hover:underline">
          Refresh devices
        </button>
      </div>
      {loading ? <p role="status" className="text-slate-400 text-sm py-5">Loading registered devices…</p>
        : devices.length === 0 ? <p className="text-slate-400 text-sm py-5">
          No registered devices. The Scanner operator must sign in on their device to register its key.
        </p>
        : <div className="max-h-80 overflow-y-auto space-y-3">
          {devices.map((device) => (
            <article key={device.id} className="rounded-xl border border-white/10 p-3 bg-slate-950/40">
              <div className="flex flex-wrap items-center justify-between gap-2 mb-2">
                <div className="text-sm font-semibold text-slate-100 truncate">
                  {device.label || "Unnamed Scanner device"}
                </div>
                <span className={`text-[11px] px-2 py-0.5 border rounded-full font-semibold ${statusStyles[device.status] ?? "text-slate-300"}`}>
                  {device.status}
                </span>
              </div>
              <div className="text-[11px] text-slate-400">
                Registered {new Date(device.created_at).toLocaleString()}
              </div>
              <div className="text-[11px] font-mono text-slate-400 break-all mt-1" title="SHA-256 device public-key fingerprint">
                Fingerprint: {device.fingerprint || "Not available"}
              </div>
              {device.status === "PENDING" && (
                (access.has("scanner_manage") && (<button type="button" disabled={!!busyId} onClick={() => void changeStatus(device, "ACTIVE")}
                  className="mt-3 inline-flex items-center gap-1 rounded-lg px-3 py-1.5 text-xs font-semibold bg-emerald-600 text-white disabled:opacity-50">
                  <CheckCircle2 className="w-3.5 h-3.5" aria-hidden /> {busyId === device.id ? "Approving…" : "Approve device"}
                </button>))
              )}
              {device.status !== "REVOKED" && (
                (access.has("scanner_manage") && (<button type="button" disabled={!!busyId} onClick={() => void changeStatus(device, "REVOKED")}
                  className="mt-3 ml-2 inline-flex items-center gap-1 rounded-lg px-3 py-1.5 text-xs font-semibold border border-red-400/30 text-red-300 disabled:opacity-50">
                  <ShieldAlert className="w-3.5 h-3.5" aria-hidden /> {busyId === device.id ? "Revoking…" : "Revoke device"}
                </button>))
              )}
            </article>
          ))}
        </div>}
    </section>
  );
}
