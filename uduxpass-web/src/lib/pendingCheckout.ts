export interface CheckoutItem {
  tier_id: string;
  quantity: number;
}

export interface CheckoutBeneficiary {
  self: boolean;
  email?: string;
}

export interface CheckoutBeneficiaryLine extends CheckoutItem {
  beneficiaries: CheckoutBeneficiary[];
}

// The server computes the same canonical SHA-256 from its normalized
// OrderLines, so a browser cannot resume a hold for different recipients
// just because the Event, tiers and quantities look identical.
export async function checkoutBeneficiaryFingerprint(lines: CheckoutBeneficiaryLine[]): Promise<string> {
  const normalized = [...lines].sort((a,b) => a.tier_id.localeCompare(b.tier_id));
  const source = normalized.map(line =>
    `${line.tier_id}:${line.quantity}:${line.beneficiaries.map(ref =>
      ref.self ? "self|" : `email:${(ref.email ?? "").trim().toLowerCase()}|`
    ).join("")};`
  ).join("");
  if (!globalThis.crypto?.subtle) {
    throw new Error("Secure browser identity validation is unavailable.");
  }
  const digest = await globalThis.crypto.subtle.digest("SHA-256", new TextEncoder().encode(source));
  return Array.from(new Uint8Array(digest), b => b.toString(16).padStart(2,"0")).join("");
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
  const quantities = new Map<string, number>();
  for (const item of items) {
    if (typeof item.tier_id !== "string" || item.tier_id.trim() === "") continue;
    const tierId = item.tier_id.trim();
    const quantity = Number(item.quantity);
    if (!Number.isInteger(quantity) || quantity <= 0 || quantity > 100) continue;
    quantities.set(tierId, (quantities.get(tierId) ?? 0) + quantity);
  }

  return [...quantities.entries()]
    .filter(([, quantity]) => quantity <= 100)
    .map(([tier_id, quantity]) => ({ tier_id, quantity }))
    .sort((a, b) => a.tier_id.localeCompare(b.tier_id));
}

export function checkoutFingerprint(eventId: string, items: CheckoutItem[]): string {
  const normalized = normalizeCheckoutItems(items);
  return `${eventId.trim()}|${normalized.map((item) => `${item.tier_id}:${item.quantity}`).join(",")}`;
}

function storageKey(fingerprint: string): string {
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
  unit_price?: unknown;
  ticket_tier_id?: string;
  tier_id?: string;
  quantity?: number;
}

export interface ReservedPrice {
  currency: string;
  total: number;
  fee: number;
  subtotal: number;
  tierTotals: Map<string, number>;
}

function minorUnits(value: unknown): number | null {
  if (typeof value !== "number" && !(typeof value === "string" && /^\d+(?:\.\d+)?$/.test(value))) return null;
  const amount = Number(value);
  const minor = Math.round((amount + Number.EPSILON) * 100);
  return amount >= 0 && Number.isSafeInteger(minor) ? minor : null;
}

export function formatCurrency(amount: number, currency = "NGN") {
  return new Intl.NumberFormat("en-NG", {
    style: "currency", currency, minimumFractionDigits: Number.isInteger(amount) ? 0 : 2, maximumFractionDigits: 2,
  }).format(amount);
}

// The redirect carries only a comparison value. The server prices every
// reservation from the locked tiers, never from the URL or this snapshot.
export function checkoutQuote(
  items: CheckoutItem[],
  tiers: { id: string; price: number; currency?: string }[],
  currency = "NGN",
) {
  if (!items.length || !/^[A-Z]{3}$/.test(currency)) return null;
  const prices: Record<string, number> = {};
  const token = [currency];
  for (const item of normalizeCheckoutItems(items)) {
    const tier = tiers.find(t => t.id === item.tier_id);
    if (!tier || (tier.currency && tier.currency !== currency)) return null;
    const unit = minorUnits(tier.price);
    if (unit === null) return null;
    prices[tier.id] = unit;
    token.push(String(unit));
  }
  if (token.length !== items.length + 1) return null;
  return { token: token.join("."), expected: { currency, unit_prices_minor: prices } };
}

// A hold can outlive a catalogue change. Never reconstruct its fee from live prices.
function reservedPrice(raw: ServerOrderLine[], currency: unknown, total: unknown, fee: unknown): ReservedPrice | null {
  const totalMinor = minorUnits(total);
  const feeMinor = minorUnits(fee);
  if (typeof currency !== "string" || !/^[A-Z]{3}$/.test(currency) ||
      totalMinor === null || feeMinor === null || !raw.length) return null;
  const tierTotals = new Map<string, number>();
  let subtotal = 0;
  for (const line of raw) {
    const tier = line.ticket_tier_id ?? line.tier_id;
    const unit = minorUnits(line.unit_price);
    const count = Number(line.quantity);
    if (!tier || unit === null || !Number.isSafeInteger(count) || count <= 0) return null;
    const amount = unit * count;
    subtotal += amount;
    if (!Number.isSafeInteger(subtotal)) return null;
    tierTotals.set(tier, (tierTotals.get(tier) ?? 0) + amount);
  }
  if (subtotal + feeMinor !== totalMinor) return null;
  return { currency, total: totalMinor / 100, fee: feeMinor / 100, subtotal: subtotal / 100, tierTotals };
}

export function sameReservedPrice(a: ReservedPrice, b: ReservedPrice): boolean {
  return a.currency === b.currency && a.total === b.total && a.fee === b.fee &&
    a.tierTotals.size === b.tierTotals.size &&
    [...a.tierTotals].every(([tier, amount]) => b.tierTotals.get(tier) === amount);
}

export interface ResumableOrderSnapshot {
  price?: ReservedPrice | null;
  beneficiaryFingerprint?: string | null;
  id: string;
  status: string;
  eventId: string;
  expiresAt: number;
  totalAmount: number | null;
  bookingFee: number;
  lines: CheckoutItem[];
}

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

  if (!id || !status || !eventId || !Number.isFinite(expiresAt) || lines.length === 0) return null;
  const metadata = nested.meta_info && typeof nested.meta_info === "object"
    ? nested.meta_info as Record<string, unknown>
    : null;
  const beneficiaryFingerprint = typeof metadata?.beneficiary_input_fingerprint === "string"
    ? metadata.beneficiary_input_fingerprint
    : null;
  const price = reservedPrice(rawLines, nested.currency ?? top.currency, totalRaw, feeRaw);
  return { id, status, eventId, expiresAt, totalAmount, bookingFee, lines, beneficiaryFingerprint, price };
}

export function orderMatchesCheckout(
  order: ResumableOrderSnapshot,
  eventId: string,
  items: CheckoutItem[],
  now = Date.now(),
  expectedBeneficiaryFingerprint?: string,
): boolean {
  return (!expectedBeneficiaryFingerprint ||
    order.beneficiaryFingerprint === expectedBeneficiaryFingerprint) &&
    order.status === "pending" &&
    order.eventId === eventId &&
    order.expiresAt > now &&
    checkoutFingerprint(order.eventId, order.lines) === checkoutFingerprint(eventId, items);
}

// Browser custody for a reservation request whose response may be lost.
// No bearer tokens or attendee email addresses are stored here.
export interface ReservationAttempt {
  version: 1;
  key: string;
  beneficiaryFingerprint: string;
  orderId?: string;
}

export function reservationStorageKey(actor: string, cart: string): string {
  return "uduxpass:reservation:v1:" + encodeURIComponent(actor) + ":" + encodeURIComponent(cart);
}

export function readReservationAttempt(storage: Storage, actor: string, cart: string): ReservationAttempt | null {
  const raw = storage.getItem(reservationStorageKey(actor, cart));
  if (raw === null) return null;
  // Corrupt custody is not equivalent to no previous request.
  let value: Partial<ReservationAttempt> | null;
  try { value = JSON.parse(raw); } catch { throw new Error("RESERVATION_CUSTODY_INVALID"); }
  if (!value || value.version !== 1 || typeof value.key !== "string" ||
      !/^[A-Za-z0-9_-]{16,128}$/.test(value.key) ||
      typeof value.beneficiaryFingerprint !== "string" ||
      !/^[a-f0-9]{64}$/.test(value.beneficiaryFingerprint) ||
      (value.orderId !== undefined && (typeof value.orderId !== "string" || !value.orderId))) {
    throw new Error("RESERVATION_CUSTODY_INVALID");
  }
  return value as ReservationAttempt;
}

export function writeReservationAttempt(storage: Storage, actor: string, cart: string, attempt: ReservationAttempt): void {
  storage.setItem(reservationStorageKey(actor, cart), JSON.stringify(attempt));
}

export function clearReservationAttempt(storage: Storage, actor: string, cart: string, key: string): void {
  if (readReservationAttempt(storage, actor, cart)?.key === key) {
    storage.removeItem(reservationStorageKey(actor, cart));
  }
}

// The token claim is used only to prevent a client-side cross-account retry.
// The backend still authenticates and authorizes every request.
export function buyerTokenActor(token: string | null): string | null {
  try {
    if (!token) return null;
    const part = token.split(".")[1].replace(/-/g, "+").replace(/_/g, "/");
    const claims = JSON.parse(atob(part));
    return typeof claims.user_id === "string" && claims.user_id ? claims.user_id : null;
  } catch { return null; }
}

export function reservationMatches(order: ResumableOrderSnapshot, eventId: string, items: CheckoutItem[], beneficiary: string): boolean {
  return order.eventId === eventId &&
    checkoutFingerprint(order.eventId, order.lines) === checkoutFingerprint(eventId, items) &&
    order.beneficiaryFingerprint === beneficiary;
}
