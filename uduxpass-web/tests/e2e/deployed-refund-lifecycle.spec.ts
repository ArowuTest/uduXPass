import { expect, type APIRequestContext, type Frame, type Locator, type Page, test } from "@playwright/test";

/**
 * Deployed money-path proof for the admin REFUND flow (Phase 1 + Phase 2).
 *
 * Buys a REAL Paystack test-mode ticket end-to-end, then refunds the order via
 * the admin API and proves the three guarantees the owner asked for:
 *   1. Refund succeeds against a genuinely-captured Paystack transaction.
 *   2. The refunded ticket is truly unscannable — the scanner routes to
 *      /validation-error (voided), never /validation-success (ADMITTED).
 *   3. Capacity is returned to the sellable pool (tier `sold` drops back).
 *
 * Reaching a PAID order requires completing Paystack's hosted checkout, which
 * sits behind Cloudflare bot-detection (blocks CI datacenter IPs). So this spec
 * is opt-in and, unlike the smoke lifecycle, treats the hosted checkout as
 * MANDATORY — there is no captured transaction to refund otherwise. Run it from
 * a non-blocked (residential) environment:
 *   UDUXPASS_DEPLOYED_E2E=YES RUN_HOSTED_CHECKOUT=YES npx playwright test \
 *     tests/e2e/deployed-refund-lifecycle.spec.ts --headed
 */

const baseURL = process.env.E2E_BASE_URL ?? "https://uduxpass-web.vercel.app";
const apiURL = (process.env.E2E_API_URL ?? "https://uduxpass-api.onrender.com").replace(/\/$/, "");
const scannerBaseURL = (process.env.E2E_SCANNER_URL ?? "https://uduxpass-scanner.vercel.app").replace(/\/$/, "");
const configuredEventSlug = process.env.E2E_EVENT_SLUG ?? "";
const password = "E2eTest!2345";
const adminEmail = process.env.E2E_ADMIN_EMAIL ?? "tunde@uduxpass.com";
const adminPassword = process.env.E2E_ADMIN_PASSWORD ?? "Admin@123";
const scannerUsername = process.env.E2E_SCANNER_USERNAME ?? "bisi";
const scannerPassword = process.env.E2E_SCANNER_PASSWORD ?? "Scanner@123";

test.describe("deployed admin refund lifecycle", () => {
  test.use({ baseURL });
  // Generous budget: the real Paystack hosted checkout (behind Cloudflare) can be
  // slow to render/hydrate from a residential browser, and this flow also does a
  // full register → buy → refund → capacity-poll → scanner leg.
  test.setTimeout(600_000);

  test("buyer pays, admin refunds → order refunded, capacity returned, ticket unscannable", async ({ page, request }) => {
    test.skip(
      process.env.UDUXPASS_DEPLOYED_E2E !== "YES",
      "Set UDUXPASS_DEPLOYED_E2E=YES to run against deployed Vercel/Render and Paystack test mode."
    );

    const runId = `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
    const email = `uduxpass.refund.${runId}@gmail.com`;
    const selectedEvent = await resolveEvent(request);

    // Baseline sellable capacity across all tiers, before we buy anything. The
    // public event endpoint exposes `available` (capacity − sold − holds); a
    // purchase drops it by 1 and a refund must restore it.
    const availBefore = await totalAvailable(request, selectedEvent.slug);

    // ── Register + verify a fresh buyer ──────────────────────────────────────
    await page.goto("/auth/register");
    await page.getByLabel("First Name", { exact: true }).fill("Refund");
    await page.getByLabel("Last Name", { exact: true }).fill("Gate");
    await page.getByLabel("Email Address", { exact: true }).fill(email);
    await page.getByLabel("Password", { exact: true }).fill(password);
    await page.getByLabel("Confirm Password", { exact: true }).fill(password);
    const registerResponsePromise = page.waitForResponse((r) =>
      r.url().includes("/auth/register") && r.request().method() === "POST");
    await page.getByRole("button", { name: "Create Account" }).click();
    const registerResponse = await registerResponsePromise;
    if (!registerResponse.ok()) throw new Error(await safeResponseText(registerResponse));
    await expect(page).toHaveURL(/\/dashboard/, { timeout: 30_000 });
    await verifyBuyerEmail(request, email);

    // ── Buy exactly ONE ticket ───────────────────────────────────────────────
    await page.goto(`/events/${selectedEvent.slug}`);
    await expect(page.getByRole("heading", { name: selectedEvent.name })).toBeVisible();
    const increaseButtons = page.getByRole("button", { name: /Increase (General|Regular|VIP|VVIP|Table)/ });
    await increaseButtons.first().click();

    const checkoutCta = page.getByTestId("event-checkout-cta");
    await expect(checkoutCta).toContainText("Continue to Checkout");
    const orderResponsePromise = page.waitForResponse((r) => r.url().includes("/orders") && r.request().method() === "POST");
    await checkoutCta.click();
    await expect(page.getByRole("heading", { name: /Review & Pay/i })).toBeVisible({ timeout: 60_000 });
    const orderResponse = await orderResponsePromise;
    if (!orderResponse.ok()) throw new Error(await safeResponseText(orderResponse));

    const paymentResponsePromise = page.waitForResponse((r) =>
      r.url().includes("/payments/initiate") && r.request().method() === "POST");
    await expect(page.getByTestId("pay-now-button")).toContainText(/Pay /, { timeout: 60_000 });
    await page.getByTestId("pay-now-button").click();
    const paymentResponse = await paymentResponsePromise;
    if (!paymentResponse.ok()) throw new Error(await safeResponseText(paymentResponse));

    // ── Complete the REAL Paystack hosted checkout (mandatory here) ───────────
    await page.waitForURL(/paystack|checkout|standard/i, { timeout: 60_000 });
    await waitForHostedCheckout(page);
    await completePaystackCardPayment(page);
    await waitForReturnToOrder(page);
    await page.waitForLoadState("domcontentloaded", { timeout: 30_000 }).catch(() => undefined);

    const orderId = orderIdFromUrl(page.url());
    expect(orderId, `Expected /orders/:id after Paystack return, got ${page.url()}`).toBeTruthy();

    await expect(page.getByRole("heading", { name: /You're In/i })).toBeVisible({ timeout: 60_000 });
    await expect.poll(async () => page.getByText(/TIX-/).count(), { timeout: 60_000 }).toBeGreaterThanOrEqual(1);

    // Capture the QR token from the ticket detail page (proves a real minted ticket).
    await page.goto("/dashboard");
    await expect(page.getByText(/TIX-/).first()).toBeVisible({ timeout: 60_000 });
    await page.getByRole("link", { name: /TIX-/ }).first().click();
    await expect(page).toHaveURL(/\/tickets\/[0-9a-f-]+/i);
    const qr = page.getByTestId("ticket-qr");
    await expect(qr.locator("svg")).toBeVisible();
    const qrToken = await qr.getAttribute("data-qr-token");
    expect(qrToken, "Ticket QR token missing").toBeTruthy();
    const eventId = decodeTicketEventId(qrToken!);

    // Purchase must have consumed one unit of sellable capacity.
    await expect.poll(async () => totalAvailable(request, selectedEvent.slug), {
      timeout: 30_000, message: "Purchase should reduce available capacity by 1",
    }).toBe(availBefore - 1);

    // ── Admin refunds the order (exercises the new refund endpoint) ───────────
    const token = await adminToken(request);
    const refund = await request.post(`${apiURL}/v1/admin/orders/${orderId}/refund`, {
      headers: { Authorization: `Bearer ${token}` },
      data: { reason: `E2E refund lifecycle ${runId}` },
    });
    expect(refund.ok(), `Refund failed: HTTP ${refund.status()} ${await refund.text()}`).toBe(true);

    // Order is now refunded.
    await expect.poll(async () => {
      const res = await request.get(`${apiURL}/v1/admin/orders/${orderId}`, {
        headers: { Authorization: `Bearer ${token}` },
      });
      if (!res.ok()) return `http_${res.status()}`;
      const body = await res.json();
      return (body.data?.status ?? body.data?.order?.status ?? "unknown") as string;
    }, { timeout: 30_000, message: "Order did not reach refunded status" }).toBe("refunded");

    // Capacity returned: available climbs back to the pre-purchase baseline.
    await expect.poll(async () => totalAvailable(request, selectedEvent.slug), {
      timeout: 30_000,
      message: "Refund should return the ticket's capacity to the sellable pool",
    }).toBe(availBefore);

    // ── The refunded ticket must be UNSCANNABLE ──────────────────────────────
    await prepareScannerForEvent(request, eventId);
    await page.goto(`${scannerBaseURL}/login`);
    await page.getByPlaceholder("e.g. scanner1").fill(scannerUsername);
    await page.getByPlaceholder("Enter your password").fill(scannerPassword);
    await clickVisible(page, /sign in/i);
    await expect(page).toHaveURL(/\/dashboard/, { timeout: 30_000 });
    await clickVisible(page, /Scan Tickets/i);
    await expect(page).toHaveURL(/\/scan/, { timeout: 30_000 });
    await clickVisible(page, /Enter code manually/i);
    await page.getByPlaceholder(/Paste or type the ticket QR code/i).fill(qrToken!);
    await clickVisible(page, /^Validate$/i);

    // Voided ticket → scanner routes to /validation-error, NEVER /validation-success.
    await expect(page).toHaveURL(/\/validation-error/, { timeout: 60_000 });
    await expect(page).not.toHaveURL(/\/validation-success/);
  });
});

// ─────────────────────────── helpers ───────────────────────────

async function totalAvailable(request: APIRequestContext, slug: string): Promise<number> {
  const res = await request.get(`${apiURL}/v1/events/${slug}`);
  expect(res.ok(), await res.text()).toBe(true);
  const body = await res.json();
  const tiers = (body.data?.ticket_tiers ?? body.data?.tiers ?? []) as Array<{ available?: number }>;
  return tiers.reduce((sum, t) => sum + (t.available ?? 0), 0);
}

function orderIdFromUrl(url: string): string | null {
  const m = url.match(/\/orders\/([0-9a-f-]{36})/i);
  return m ? m[1] : null;
}

async function completePaystackCardPayment(page: Page) {
  await clickOptional(page, /card|pay with card/i);
  await fillFirst(page, [/card number/i, /card/i], [
    'input[name="number"]', 'input[name="cardnumber"]', 'input[name="card_number"]',
    'input[name="cardNumber"]', 'input[id="cardNumber"]', 'input[autocomplete="cc-number"]',
    'input[placeholder*="Card"]', 'input[placeholder*="0000"]', 'input[id*="card" i]', 'input[aria-label*="card" i]',
  ], "4084084084084081");
  await fillFirst(page, [/expiry|expiration|mm/i], [
    'input[name="expiry"]', 'input[name="expirydate"]', 'input[autocomplete="cc-exp"]',
    'input[placeholder*="MM"]', 'input[placeholder*="YY"]', 'input[id*="expir" i]', 'input[aria-label*="expir" i]',
  ], "1230");
  await fillFirst(page, [/cvv|cvc/i], [
    'input[name="cvv"]', 'input[name="cvc"]', 'input[autocomplete="cc-csc"]',
    'input[placeholder*="CVV"]', 'input[placeholder*="CVC"]', 'input[id*="cvv" i]', 'input[id*="cvc" i]',
    'input[aria-label*="cvv" i]', 'input[aria-label*="cvc" i]',
  ], "408");
  await fillOptional(page, [/name on card|cardholder|card holder/i], [
    'input[name="cardHolderName"]', 'input[id="cardHolderName"]',
    'input[placeholder*="Name on card" i]', 'input[aria-label*="name" i]',
  ], "Refund Gate");
  await clickFirstButton(page, /pay|complete|authorize|confirm|continue|next|submit/i);
}

async function waitForReturnToOrder(page: Page) {
  const deadline = Date.now() + 120_000;
  while (Date.now() < deadline) {
    if (/\/orders\/[0-9a-f-]+/i.test(page.url())) return;
    // The redirect back from Paystack detaches frames mid-poll; clickOptional
    // swallows those races so the loop keeps re-checking the URL.
    await clickOptional(page, /complete|return|done|back to merchant|go back|continue/i).catch(() => undefined);
    await page.waitForTimeout(1_500);
  }
  throw new Error(`Paystack did not return to the order confirmation page.\n${await paystackDiagnostics(page)}`);
}

async function waitForHostedCheckout(page: Page) {
  await page.waitForLoadState("domcontentloaded", { timeout: 30_000 }).catch(() => undefined);
  await expect.poll(async () => {
    let visibleControlCount = 0;
    let textLength = 0;
    for (const frame of page.frames()) {
      try {
        visibleControlCount += await frame.locator("input, button, [role='button']").count();
        textLength += (await frame.locator("body").innerText({ timeout: 1_000 })).trim().length;
      } catch { /* cross-frame timing races while Paystack hydrates */ }
    }
    return visibleControlCount + textLength;
  }, { timeout: 45_000, message: `Paystack checkout did not render controls.\n${await paystackDiagnostics(page)}` }).toBeGreaterThan(0);
}

async function safeResponseText(response: { text: () => Promise<string> }) {
  try { return await response.text(); } catch (error) { return `Unable to read response body: ${String(error)}`; }
}

async function resolveEvent(request: APIRequestContext) {
  if (configuredEventSlug) {
    const configured = await request.get(`${apiURL}/v1/events/${configuredEventSlug}`);
    if (configured.ok()) {
      const body = await configured.json();
      const event = body.data;
      if (event?.slug && event?.name) return { slug: event.slug as string, name: event.name as string };
    }
  }
  const response = await request.get(`${apiURL}/v1/events?limit=50`);
  expect(response.ok(), await response.text()).toBe(true);
  const body = await response.json();
  const events = (body.data?.events ?? []) as Array<{ name?: string; slug?: string; status?: string; min_price?: number }>;
  const candidate =
    events.find((e) => e.slug && e.name && e.status === "published" && (e.min_price ?? 0) > 0 && /e2e|uat|afro/i.test(`${e.name} ${e.slug}`)) ??
    events.find((e) => e.slug && e.name && e.status === "published" && (e.min_price ?? 0) > 0);
  expect(candidate?.slug, "Unable to find a published paid event for the refund lifecycle").toBeTruthy();
  expect(candidate?.name, "Unable to find a named published paid event for the refund lifecycle").toBeTruthy();
  return { slug: candidate!.slug!, name: candidate!.name! };
}

async function fillFirst(page: Page, roleNames: RegExp[], selectors: string[], value: string) {
  for (const scope of scopes(page)) {
    for (const name of roleNames) {
      const locator = scope.getByRole("textbox", { name });
      const count = Math.min(await locator.count(), 10);
      for (let index = 0; index < count; index++) {
        const candidate = locator.nth(index);
        if (await candidate.isVisible().catch(() => false)) { await fillPaystackInput(candidate, value); return; }
      }
    }
    for (const selector of selectors) {
      const locator = scope.locator(selector);
      const count = Math.min(await locator.count(), 10);
      for (let index = 0; index < count; index++) {
        const candidate = locator.nth(index);
        if (await candidate.isVisible().catch(() => false)) { await fillPaystackInput(candidate, value); return; }
      }
    }
  }
  throw new Error(`Unable to find Paystack field for value ending ${value.slice(-2)}\n${await paystackDiagnostics(page)}`);
}

async function fillPaystackInput(locator: Locator, value: string) {
  await locator.click();
  await locator.fill("");
  await locator.pressSequentially(value, { delay: 25 });
  const expectedDigits = value.replace(/\D/g, "");
  await expect.poll(async () => {
    const current = await locator.inputValue().catch(() => "");
    return expectedDigits ? current.replace(/\D/g, "") : current.trim();
  }, { timeout: 5_000 }).toContain(expectedDigits ? expectedDigits.slice(0, 4) : value.slice(0, 4));
}

async function fillOptional(page: Page, roleNames: RegExp[], selectors: string[], value: string) {
  try { await fillFirst(page, roleNames, selectors, value); }
  catch (error) { if (!String(error).includes("Unable to find Paystack field")) throw error; }
}

async function clickFirstButton(page: Page, name: RegExp) {
  for (const scope of scopes(page)) {
    for (const locator of [
      scope.getByRole("button", { name }),
      scope.locator("button, input[type='submit'], [role='button']").filter({ hasText: name }),
      scope.getByText(name),
    ]) {
      const count = Math.min(await locator.count(), 10);
      for (let index = 0; index < count; index++) {
        const candidate = locator.nth(index);
        if (await candidate.isVisible().catch(() => false)) { await candidate.click(); return; }
      }
    }
  }
  throw new Error(`Unable to find Paystack button matching ${name}\n${await paystackDiagnostics(page)}`);
}

async function clickOptional(page: Page, name: RegExp) {
  for (const scope of scopes(page)) {
    for (const locator of [scope.getByRole("button", { name }), scope.getByText(name)]) {
      // A frame can detach between iterations during the Paystack→merchant
      // redirect; count()/isVisible()/click() then throw. Treat any such error
      // as "nothing to click here" and move on.
      let count = 0;
      try { count = Math.min(await locator.count(), 10); } catch { continue; }
      for (let index = 0; index < count; index++) {
        const candidate = locator.nth(index);
        try {
          if (await candidate.isVisible().catch(() => false)) { await candidate.click(); await page.waitForTimeout(750); return; }
        } catch { /* detached mid-click — keep scanning */ }
      }
    }
  }
}

function scopes(page: Page): Array<Page | Frame> { return [page, ...page.frames()]; }

async function paystackDiagnostics(page: Page) {
  const frames = await Promise.all(page.frames().map(async (frame) => {
    try {
      const controls = await frame.locator("input, button").evaluateAll((nodes) =>
        nodes.slice(0, 30).map((node) => {
          const el = node as HTMLInputElement | HTMLButtonElement;
          return { tag: el.tagName.toLowerCase(), type: el.getAttribute("type"), name: el.getAttribute("name"),
            id: el.getAttribute("id"), placeholder: el.getAttribute("placeholder"),
            aria: el.getAttribute("aria-label"), text: el.textContent?.trim().slice(0, 80) };
        }));
      const text = (await frame.locator("body").innerText({ timeout: 2_000 })).replace(/\s+/g, " ").slice(0, 500);
      return { url: frame.url(), text, controls };
    } catch (error) { return { url: frame.url(), error: String(error) }; }
  }));
  return JSON.stringify({ url: page.url(), frames }, null, 2);
}

async function adminToken(request: APIRequestContext) {
  const response = await request.post(`${apiURL}/v1/admin/auth/login`, { data: { email: adminEmail, password: adminPassword } });
  expect(response.ok(), await response.text()).toBe(true);
  const body = await response.json();
  return body.access_token ?? body.data?.access_token;
}

async function verifyBuyerEmail(request: APIRequestContext, email: string) {
  const token = await adminToken(request);
  const usersResponse = await request.get(`${apiURL}/v1/admin/users?limit=100`, { headers: { Authorization: `Bearer ${token}` } });
  expect(usersResponse.ok(), await usersResponse.text()).toBe(true);
  const usersBody = await usersResponse.json();
  const user = usersBody.data?.users?.find((item: { email?: string }) => item.email === email);
  expect(user?.id, `Unable to find registered buyer ${email} for email verification`).toBeTruthy();
  const verifyResponse = await request.post(`${apiURL}/v1/admin/users/${user.id}/verify-email`, { headers: { Authorization: `Bearer ${token}` } });
  expect(verifyResponse.ok(), await verifyResponse.text()).toBe(true);
}

async function prepareScannerForEvent(request: APIRequestContext, eventId: string) {
  const scannerLogin = await request.post(`${apiURL}/v1/scanner/auth/login`, { data: { username: scannerUsername, password: scannerPassword } });
  expect(scannerLogin.ok(), await scannerLogin.text()).toBe(true);
  const scannerBody = await scannerLogin.json();
  const scannerToken = scannerBody.access_token ?? scannerBody.data?.access_token;
  const scannerId = scannerBody.scanner?.id ?? scannerBody.data?.scanner?.id;
  expect(scannerToken, "Scanner login did not return an access token").toBeTruthy();
  expect(scannerId, "Scanner login did not return a scanner id").toBeTruthy();
  await request.post(`${apiURL}/v1/scanner/session/end`, { headers: { Authorization: `Bearer ${scannerToken}` }, data: {} }).catch(() => undefined);
  const token = await adminToken(request);
  const assign = await request.post(`${apiURL}/v1/admin/scanner-users/${scannerId}/events`, {
    headers: { Authorization: `Bearer ${token}` }, data: { event_id: eventId },
  });
  expect([200, 201, 409].includes(assign.status()), await assign.text()).toBe(true);
  const start = await request.post(`${apiURL}/v1/scanner/session/start`, { headers: { Authorization: `Bearer ${scannerToken}` }, data: { event_id: eventId } });
  expect(start.ok(), await start.text()).toBe(true);
}

async function clickVisible(page: Page, name: RegExp) {
  const deadline = Date.now() + 30_000;
  while (Date.now() < deadline) {
    for (const locator of [page.getByRole("button", { name }), page.getByText(name)]) {
      const count = Math.min(await locator.count(), 10);
      for (let index = 0; index < count; index++) {
        const candidate = locator.nth(index);
        if (await candidate.isVisible().catch(() => false)) { await candidate.click(); return; }
      }
    }
    await page.waitForTimeout(500);
  }
  throw new Error(`Unable to find visible scanner UI control matching ${name}`);
}

function decodeTicketEventId(qrToken: string) {
  const payload = JSON.parse(Buffer.from(qrToken.split(".")[1], "base64url").toString("utf8"));
  return payload.eid;
}
