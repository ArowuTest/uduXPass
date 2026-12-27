import { expect, test } from "@playwright/test";

const orderId = "7a4f4b57-ea89-4f78-a739-8d233894a701";
const own = { id: "ticket-for-me", tier_name: "Standard", serial_number: "SELF-1", price: 1000 };

for (const scenario of [
  { name: "all tickets assigned to others", count: 2, visible: [], complete: true },
  { name: "mixed attendees", count: 2, visible: [own], complete: true },
  { name: "self only", count: 1, visible: [own], complete: true },
  { name: "incomplete issuance", count: 2, visible: [own], complete: false },
  { name: "no tickets issued", count: 1, visible: [], complete: false },
  { name: "payment unresolved", count: 1, visible: [own], complete: true, unresolved: true },
  { name: "payment pending", count: 1, visible: [own], complete: true, pending: true },
]) {
  test("order receipt - " + scenario.name, async ({ page }) => {
    await page.route("**/v1/auth/refresh", route => route.fulfill({ json: { data: { access_token: "fixture" } } }));
    await page.route("**/v1/orders/" + orderId, route => route.fulfill({ json: { data: {
      id: orderId, code: "TEST-RECEIPT", event_name: "Receipt test", event_date: "2030-09-10T12:00:00Z",
      event_venue: "Test hall", total_amount: scenario.count * 1000, payment_method: "card",
      order: { status: scenario.pending ? "pending" : "paid" }, tickets: scenario.visible,
      order_lines: [{ quantity: scenario.count }],
      issuance: { quantity: scenario.count, complete: scenario.complete },
      payment_recovery: scenario.unresolved ? [{ resolution_required: true }] : [],
    } } }));
    await page.goto("/orders/" + orderId);
    const links = page.locator('a[href^="/tickets/"]');
    if (!scenario.complete || scenario.pending || scenario.unresolved) {
      await expect(page.getByRole("heading", {name:"Payment confirmation not complete"})).toBeVisible();
      await expect(links).toHaveCount(0);
      return;
    }
    await expect(page.getByText("Booking Confirmed", { exact: true })).toBeVisible();
    await expect(links).toHaveCount(scenario.visible.length);
    if (scenario.visible.length) await expect(links.first()).toHaveAttribute("href", "/tickets/" + own.id);
    else await expect(page.getByRole("button", {name: "View My Tickets"})).toHaveCount(0);
    if (scenario.count > scenario.visible.length) {
      await expect(page.getByText(/assigned to other attendees/i)).toBeVisible();
    }
    await expect(page.getByText(/has been emailed|check your email for a copy/i)).toHaveCount(0);
  });
}
