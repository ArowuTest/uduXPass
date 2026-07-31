export interface CheckoutItem {
  tier_id: string;
  quantity: number;
}

export interface PendingCheckoutRecord {
  version: 1;
  orderId: string;
  eventId: string;
  fingerprint: string;
  expiresAt: number;
  savedAt: number;
}

const STORAGE_PREFIX = "uduxpass:pending-checkout:";
const MAX_FUTURE_HOLD_MS = 60 * 60 * 1000;

export function normalizeCheckoutItems(items: CheckoutItem[]): CheckoutItem[] {
  return items
    .filter((item) => typeof item.tier_id === "string" && item.tier_id.trim() !== "")
    .map((item) => ({
      tier_id: item.tier_id.trim(),
      quantity: Number.isInteger(item.quantity) ? item.quantity : Number(item.quantity),
    }))
    .filter((item) => Number.isInteger(item.quantity) && item.quantity > 0 && item.quantity <= 100)
    .sort((a, b) => a.tier_id.localeCompare(b.tier_id));
}

export function checkoutFingerprint(eventId: string, items: CheckoutItem[]): string {
  const normalized = normalizeCheckoutItems(items);
  return `${eventId.trim()}|${normalized.map((item) => `${item.tier_id}:${item.quantity}`).join(",")}`;
}

function storageKey(fingerprint: string): string {
  // encodeURIComponent keeps tier/event identifiers from altering the key namespace.
  return `${STORAGE_PREFIX}${encodeURIComponent(fingerprint)}`;
}

export function writePendingCheckout(
  storage: Storage,
  input: Omit<PendingCheckoutRecord, "version" | "savedAt">,
  now = Date.now(),
): void {
  if (!input.orderId || !input.eventId || !input.fingerprint) return;
  if (!Number.isFinite(input.expiresAt) || input.expiresAt <= now) return;

  const record: PendingCheckoutRecord = {
    version: 1,
    orderId: input.orderId,
    eventId: input.eventId,
    fingerprint: input.fingerprint,
    expiresAt: input.expiresAt,
    savedAt: now,
  };
  storage.setItem(storageKey(input.fingerprint), JSON.stringify(record));
}

export function readPendingCheckout(
  storage: Storage,
  eventId: string,
  items: CheckoutItem[],
  now = Date.now(),
): PendingCheckoutRecord | null {
  const fingerprint = checkoutFingerprint(eventId, items);
  const key = storageKey(fingerprint);
  const raw = storage.getItem(key);
  if (!raw) return null;

  try {
    const candidate = JSON.parse(raw) as Partial<PendingCheckoutRecord>;
    const valid =
      candidate.version === 1 &&
      typeof candidate.orderId === "string" && candidate.orderId.length > 0 &&
      candidate.eventId === eventId &&
      candidate.fingerprint === fingerprint &&
      typeof candidate.expiresAt === "number" &&
      Number.isFinite(candidate.expiresAt) &&
      candidate.expiresAt > now &&
      // Reject corrupted records that could suppress fresh checkout for an
      // unreasonable period. The actual server expiry is still authoritative.
      candidate.expiresAt <= now + MAX_FUTURE_HOLD_MS;

    if (!valid) {
      storage.removeItem(key);
      return null;
    }
    return candidate as PendingCheckoutRecord;
  } catch {
    storage.removeItem(key);
    return null;
  }
}

export function clearPendingCheckout(
  storage: Storage,
  eventId: string,
  items: CheckoutItem[],
): void {
  storage.removeItem(storageKey(checkoutFingerprint(eventId, items)));
}

interface ServerOrderLine {
  ticket_tier_id?: string;
  tier_id?: string;
  quantity?: number;
}

export interface ResumableOrderSnapshot {
  id: string;
  status: string;
  eventId: string;
  expiresAt: number;
  totalAmount: number | null;
  bookingFee: number;
  lines: CheckoutItem[];
}

/**
 * Convert the different create/get order response shapes into one strict,
 * client-side snapshot. Returning null means the response cannot be trusted
 * for checkout resume; it does not mean the order is absent server-side.
 */
export function parseResumableOrder(payload: unknown): ResumableOrderSnapshot | null {
  if (!payload || typeof payload !== "object") return null;
  const top = payload as Record<string, unknown>;
  const nested = top.order && typeof top.order === "object"
    ? top.order as Record<string, unknown>
    : top;

  const id = String(top.id ?? top.order_id ?? nested.id ?? "");
  const status = String(top.status ?? nested.status ?? "");
  const eventId = String(top.event_id ?? nested.event_id ?? "");
  const expiresRaw = top.expires_at ?? nested.expires_at;
  const expiresAt = typeof expiresRaw === "number"
    ? expiresRaw
    : typeof expiresRaw === "string"
      ? new Date(expiresRaw).getTime()
      : Number.NaN;

  const rawLines = Array.isArray(top.order_lines)
    ? top.order_lines
    : Array.isArray(nested.order_lines)
      ? nested.order_lines
      : [];
  const lines = normalizeCheckoutItems((rawLines as ServerOrderLine[]).map((line) => ({
    tier_id: String(line.ticket_tier_id ?? line.tier_id ?? ""),
    quantity: Number(line.quantity ?? 0),
  })));

  const totalRaw = top.total_amount ?? nested.total_amount;
  const totalAmount = typeof totalRaw === "number"
    ? totalRaw
    : typeof totalRaw === "string" && Number.isFinite(Number(totalRaw))
      ? Number(totalRaw)
      : null;
  const feeRaw = top.booking_fee ?? nested.booking_fee;
  const bookingFee = typeof feeRaw === "number"
    ? feeRaw
    : typeof feeRaw === "string" && Number.isFinite(Number(feeRaw))
      ? Number(feeRaw)
      : 0;

  if (!id || !status || !eventId || !Number.isFinite(expiresAt)) return null;
  return { id, status, eventId, expiresAt, totalAmount, bookingFee, lines };
}

export function orderMatchesCheckout(
  order: ResumableOrderSnapshot,
  eventId: string,
  items: CheckoutItem[],
  now = Date.now(),
): boolean {
  return order.status === "pending" &&
    order.eventId === eventId &&
    order.expiresAt > now &&
    checkoutFingerprint(order.eventId, order.lines) === checkoutFingerprint(eventId, items);
}
