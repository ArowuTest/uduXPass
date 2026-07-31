import { expect, test } from "@playwright/test";

import {
  checkoutFingerprint,
  normalizeCheckoutItems,
  orderMatchesCheckout,
  parseResumableOrder,
  readPendingCheckout,
  writePendingCheckout,
} from "../../src/lib/pendingCheckout";

class MemoryStorage implements Storage {
  private readonly values = new Map<string, string>();

  get length() { return this.values.size; }
  clear() { this.values.clear(); }
  getItem(key: string) { return this.values.get(key) ?? null; }
  key(index: number) { return [...this.values.keys()][index] ?? null; }
  removeItem(key: string) { this.values.delete(key); }
  setItem(key: string, value: string) { this.values.set(key, value); }
}

test.describe("pending checkout reservation safety", () => {
  test("canonicalizes item order and duplicate tier lines", () => {
    const normalized = normalizeCheckoutItems([
      { tier_id: "vip", quantity: 1 },
      { tier_id: "ga", quantity: 2 },
      { tier_id: "vip", quantity: 2 },
    ]);

    expect(normalized).toEqual([
      { tier_id: "ga", quantity: 2 },
      { tier_id: "vip", quantity: 3 },
    ]);
    expect(checkoutFingerprint("event-1", normalized)).toBe(
      checkoutFingerprint("event-1", [
        { tier_id: "vip", quantity: 3 },
        { tier_id: "ga", quantity: 2 },
      ]),
    );
  });

  test("restores only a matching, unexpired local record", () => {
    const storage = new MemoryStorage();
    const now = Date.UTC(2026, 6, 31, 12, 0, 0);
    const items = [{ tier_id: "ga", quantity: 2 }];
    const fingerprint = checkoutFingerprint("event-1", items);

    writePendingCheckout(storage, {
      orderId: "order-1",
      eventId: "event-1",
      fingerprint,
      expiresAt: now + 10 * 60_000,
    }, now);

    expect(readPendingCheckout(storage, "event-1", items, now)?.orderId).toBe("order-1");
    expect(readPendingCheckout(storage, "event-1", items, now + 11 * 60_000)).toBeNull();
  });

  test("requires the authoritative order to match event, lines, status and expiry", () => {
    const now = Date.UTC(2026, 6, 31, 12, 0, 0);
    const parsed = parseResumableOrder({
      id: "order-1",
      order: {
        id: "order-1",
        event_id: "event-1",
        status: "pending",
        expires_at: new Date(now + 600_000).toISOString(),
        total_amount: 300,
        booking_fee: 15,
      },
      order_lines: [
        { ticket_tier_id: "vip", quantity: 1 },
        { ticket_tier_id: "ga", quantity: 2 },
      ],
    });

    expect(parsed).not.toBeNull();
    expect(orderMatchesCheckout(parsed!, "event-1", [
      { tier_id: "ga", quantity: 2 },
      { tier_id: "vip", quantity: 1 },
    ], now)).toBe(true);
    expect(orderMatchesCheckout(parsed!, "event-2", parsed!.lines, now)).toBe(false);
    expect(orderMatchesCheckout({ ...parsed!, status: "paid" }, "event-1", parsed!.lines, now)).toBe(false);
    expect(orderMatchesCheckout({ ...parsed!, expiresAt: now - 1 }, "event-1", parsed!.lines, now)).toBe(false);
  });

  test("rejects malformed server responses instead of creating a false resume", () => {
    expect(parseResumableOrder({ id: "order-1", status: "pending" })).toBeNull();
    expect(parseResumableOrder({
      id: "order-1",
      status: "pending",
      event_id: "event-1",
      expires_at: "not-a-date",
      order_lines: [{ ticket_tier_id: "ga", quantity: 1 }],
    })).toBeNull();
  });
});
