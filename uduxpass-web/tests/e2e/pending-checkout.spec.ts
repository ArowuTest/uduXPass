import { randomUUID } from "node:crypto";
import { expect, test } from "@playwright/test";

import {
  checkoutFingerprint,
  checkoutBeneficiaryFingerprint,
  normalizeCheckoutItems,
  orderMatchesCheckout,
  parseResumableOrder,
  readPendingCheckout,
  writePendingCheckout,
  buyerTokenActor,
  readReservationAttempt,
  writeReservationAttempt,
  clearReservationAttempt,
  reservationStorageKey,
  reservationMatches,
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

test.describe("verified attendee reservation fingerprint", () => {
  test("matches canonical Go SHA256 and rejects changed beneficiary identity", async () => {
    const allocations = [
      { tier_id: "22222222-2222-4222-8222-222222222222", quantity: 1,
        beneficiaries: [{ self: true }] },
      { tier_id: "11111111-1111-4111-8111-111111111111", quantity: 2,
        beneficiaries: [{ self: true }, { self: false, email: "Guest@Example.COM" }] },
    ];
    const expected = "6eed5b07211cc4543e6a381dd90e21c58787e771ba0050f1fd1127f8f7e7de33";
    const actual = await checkoutBeneficiaryFingerprint(allocations);
    expect(actual).toBe(expected);
    expect(await checkoutBeneficiaryFingerprint([...allocations].reverse())).toBe(expected);
    const other = [
      ...allocations.slice(0, 1),
      { ...allocations[1], beneficiaries: [{ self: true }, { self: false, email: "another@example.com" }] },
    ];
    expect(await checkoutBeneficiaryFingerprint(other)).not.toBe(expected);

    const now=Date.UTC(2026,10,16,6,0);
    const snapshot=parseResumableOrder({
      order:{id:"order-guest", event_id:"event-1",status:"pending",
        expires_at:new Date(now+300_000).toISOString(),
        meta_info:{beneficiary_contract_version:1,beneficiary_input_fingerprint:expected}},
      order_lines:allocations.map(x=>({ticket_tier_id:x.tier_id,quantity:x.quantity})),
    });
    expect(snapshot).not.toBeNull();
    expect(orderMatchesCheckout(snapshot!,"event-1",allocations,now,expected)).toBe(true);
    expect(orderMatchesCheckout(snapshot!,"event-1",allocations,now,
      await checkoutBeneficiaryFingerprint(other))).toBe(false);
  });
});

test.describe("durable web reservation custody", () => {
  const actor = "buyer-a";
  const cart = "event|ga:1";
  const attempt = { version: 1 as const, key: randomUUID(), beneficiaryFingerprint: "a".repeat(64) };
  test("retains the original key before and after an ambiguous response", () => {
    const storage = new MemoryStorage();
    writeReservationAttempt(storage, actor, cart, attempt);
    expect(readReservationAttempt(storage, actor, cart)).toEqual(attempt);
    expect(readReservationAttempt(storage, "buyer-b", cart)).toBeNull();
    expect(readReservationAttempt(storage, actor, "other-cart")).toBeNull();
    writeReservationAttempt(storage, actor, cart, { ...attempt, orderId: "order-1" });
    expect(readReservationAttempt(storage, actor, cart)).toEqual({ ...attempt, orderId: "order-1" });
  });
  test("corruption fails closed and stale clearing cannot delete a replacement key", () => {
    const storage = new MemoryStorage();
    storage.setItem(reservationStorageKey(actor, cart), "{broken");
    expect(() => readReservationAttempt(storage, actor, cart)).toThrow("RESERVATION_CUSTODY_INVALID");
    expect(storage.getItem(reservationStorageKey(actor, cart))).toBe("{broken");
    writeReservationAttempt(storage, actor, cart, attempt);
    clearReservationAttempt(storage, actor, cart, "different-key-123456");
    expect(readReservationAttempt(storage, actor, cart)).toEqual(attempt);
    clearReservationAttempt(storage, actor, cart, attempt.key);
    expect(readReservationAttempt(storage, actor, cart)).toBeNull();
  });
  test("checks account and authoritative attendee identity independently of payable state", () => {
    const token = "header." + Buffer.from(JSON.stringify({user_id: actor})).toString("base64url") + ".signature";
    expect(buyerTokenActor(token)).toBe(actor);
    expect(buyerTokenActor("malformed")).toBeNull();
    const items = [{tier_id:"ga",quantity:1}];
    const snapshot = {id:"order-1",eventId:"event",status:"paid",expiresAt:1,totalAmount:100,bookingFee:0,lines:items,beneficiaryFingerprint:attempt.beneficiaryFingerprint};
    expect(reservationMatches(snapshot,"event",items,attempt.beneficiaryFingerprint)).toBe(true);
    expect(reservationMatches(snapshot,"event",items,"b".repeat(64))).toBe(false);
    expect(orderMatchesCheckout(snapshot,"event",items)).toBe(false);
  });
});
