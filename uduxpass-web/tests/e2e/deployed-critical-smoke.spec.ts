import { expect, type APIRequestContext, type Page, test } from "@playwright/test";

const baseURL = process.env.E2E_BASE_URL ?? "https://uduxpass-web.vercel.app";
const apiURL = (process.env.E2E_API_URL ?? "https://uduxpass-api.onrender.com").replace(/\/$/, "");
const configuredEventSlug = process.env.E2E_EVENT_SLUG ?? "";
const buyerPassword = "E2eTest!2345";
const adminEmail = process.env.E2E_ADMIN_EMAIL ?? "tunde@uduxpass.com";
const adminPassword = process.env.E2E_ADMIN_PASSWORD ?? "Admin@123";

test.describe("deployed critical-path smoke gates", () => {
  test.use({ baseURL });
  test.setTimeout(300_000);

  test.beforeEach(() => {
    test.skip(
      process.env.UDUXPASS_DEPLOYED_E2E !== "YES",
      "Set UDUXPASS_DEPLOYED_E2E=YES to run against the deployed sandbox.",
    );
  });

  test("admin can manage scanner accounts", async ({ page, request }) => {
    const runId = `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
    const username = `ops-${runId.replace(/[^a-z0-9]/gi, "").slice(-12).toLowerCase()}`;
    const selectedEvent = await resolveEvent(request);

    try {
      await loginAdmin(page);
      await page.goto("/admin/scanners");
      await expect(page).toHaveURL(/\/admin\/scanners\/?$/, { timeout: 30_000 });
      await expect(page.getByRole("heading", { name: /Scanner Accounts/i })).toBeVisible({ timeout: 30_000 });
      await expect(page.locator("table")).toBeVisible({ timeout: 30_000 });

      await page.getByRole("button", { name: /New Scanner/i }).click();
      await page.getByLabel("Full Name", { exact: true }).fill(`Ops Gate ${runId.slice(-6)}`);
      await page.getByLabel("Username", { exact: true }).fill(username);
      await page.getByLabel("Password", { exact: true }).fill("Scanner@123");
      await page.getByLabel("Email", { exact: true }).fill(`${username}@example.com`);
      await page.locator("form select").selectOption("scanner_operator");
      await page.getByRole("button", { name: /^Create$/i }).click();
      await expect(page.getByRole("cell", { name: `@${username}` })).toBeVisible({ timeout: 30_000 });

      await page.getByPlaceholder(/Search by name or username/i).fill(username);
      const scannerRow = page.locator("tr").filter({ hasText: `@${username}` }).first();
      await expect(scannerRow).toBeVisible();

      await scannerRow.getByTitle("Assign events").click();
      await page.getByPlaceholder(/Search events/i).fill(selectedEvent.name);
      await page.getByRole("button", { name: new RegExp(escapeRegExp(selectedEvent.name), "i") }).first().click();
      await expect(page.getByText("Assigned").first()).toBeVisible({ timeout: 15_000 });
      await page.getByRole("button", { name: /^Done$/i }).click();

      await scannerRow.getByTitle("Disable").click();
      await expect(scannerRow.getByText(/inactive/i)).toBeVisible({ timeout: 15_000 });
      await scannerRow.getByTitle("Enable").click();
      await expect(scannerRow.getByText(/Active/i)).toBeVisible({ timeout: 15_000 });

      await scannerRow.getByTitle("Delete").click();
      await page.getByTestId("delete-confirm-modal").getByRole("button", { name: /^Delete$/i }).click();
      await expect(page.getByRole("cell", { name: `@${username}` })).toHaveCount(0, { timeout: 30_000 });
    } finally {
      await cleanupScanner(request, username);
    }
  });

  test("Paystack initiation is real and the buyer session survives the return navigation", async ({ page, request }) => {
    const runId = `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
    const email = `uduxpass.e2e.${runId}@gmail.com`;
    const selectedEvent = await resolveEvent(request);

    await page.goto("/auth/register");
    await page.getByLabel("First Name", { exact: true }).fill("Paystack");
    await page.getByLabel("Last Name", { exact: true }).fill("Smoke");
    await page.getByLabel("Email Address", { exact: true }).fill(email);
    await page.getByLabel("Password", { exact: true }).fill(buyerPassword);
    await page.getByLabel("Confirm Password", { exact: true }).fill(buyerPassword);

    const registerResponsePromise = page.waitForResponse((response) =>
      response.url().includes("/auth/register") && response.request().method() === "POST",
    );
    await page.getByRole("button", { name: "Create Account" }).click();
    const registerResponse = await registerResponsePromise;
    await requireOK(registerResponse, "Buyer registration");
    await expect(page).toHaveURL(/\/dashboard/, { timeout: 30_000 });

    await verifyBuyerEmail(request, email);

    await page.goto(`/events/${selectedEvent.slug}`);
    await expect(page.getByRole("heading", { name: selectedEvent.name })).toBeVisible({ timeout: 30_000 });
    const increaseButtons = page.getByRole("button", { name: /Increase/i });
    await expect(increaseButtons.first()).toBeVisible();
    await increaseButtons.first().click();

    const orderResponsePromise = page.waitForResponse((response) => {
      const pathname = new URL(response.url()).pathname;
      return pathname.endsWith("/v1/orders") && response.request().method() === "POST";
    });
    await page.getByTestId("event-checkout-cta").click();
    await expect(page.getByRole("heading", { name: /Review & Pay/i })).toBeVisible({ timeout: 60_000 });
    const orderResponse = await orderResponsePromise;
    await requireOK(orderResponse, "Order creation");
    const orderPayload = await orderResponse.json();
    const orderData = orderPayload?.data?.order ?? orderPayload?.data ?? orderPayload?.order ?? orderPayload;
    const orderId = String(orderData?.id ?? orderData?.order_id ?? "");
    expect(orderId, `Order creation response did not contain an order id: ${JSON.stringify(orderPayload)}`).toBeTruthy();

    // Capture the initiation response via route interception rather than
    // page.waitForResponse + response.json(). On success the client immediately
    // redirects to Paystack, and that cross-origin navigation evicts the response
    // body before a page-tied .json() can read it ("Network.getResponseBody: No
    // resource with given identifier found"). route.fetch() returns an APIResponse
    // whose body Playwright buffers independently of the page, so the redirect can
    // never race us — while the page's request is still fulfilled normally.
    let initiation: { ok: boolean; status: number; url: string; body: string } | null = null;
    await page.route("**/payments/initiate", async (route) => {
      if (route.request().method() !== "POST") {
        await route.continue();
        return;
      }
      const apiResponse = await route.fetch();
      const body = await apiResponse.text();
      initiation = {
        ok: apiResponse.status() >= 200 && apiResponse.status() < 300,
        status: apiResponse.status(),
        url: apiResponse.url(),
        body,
      };
      await route.fulfill({ response: apiResponse });
    });
    await expect(page.getByTestId("pay-now-button")).toContainText(/Pay /, { timeout: 60_000 });
    await page.getByTestId("pay-now-button").click();
    await expect
      .poll(() => (initiation ? "captured" : "pending"), { timeout: 60_000 })
      .toBe("captured");
    await page.unroute("**/payments/initiate");
    const initiated = initiation as unknown as { ok: boolean; status: number; url: string; body: string };
    if (!initiated.ok) {
      throw new Error(`Paystack initiation failed: HTTP ${initiated.status} ${initiated.url}\n${initiated.body}`);
    }
    let paymentPayload: unknown = {};
    try {
      paymentPayload = initiated.body ? JSON.parse(initiated.body) : {};
    } catch {
      paymentPayload = {};
    }
    const payloadRecord = (paymentPayload ?? {}) as Record<string, unknown>;
    const paymentData = (payloadRecord.data ?? payloadRecord) as Record<string, unknown>;
    const authorizationURL = String(paymentData?.authorization_url ?? "");
    const paymentReference = String(paymentData?.payment_reference ?? paymentData?.reference ?? "");

    expect(authorizationURL, `Payment response did not contain an authorization URL: ${JSON.stringify(paymentPayload)}`).toMatch(
      /^https:\/\/(checkout\.paystack\.com|standard\.paystack\.co)\//i,
    );
    expect(paymentReference, "Payment response did not contain a provider reference").toBeTruthy();
    await page.waitForURL(/paystack|checkout|standard/i, { timeout: 60_000 });

    // Exercise the same cross-origin return boundary that previously cleared the
    // buyer session. The provider transaction is intentionally still pending, so
    // the correct result is the recoverable pending screen — never a login redirect
    // and never the session-expired action.
    const returnURL = `${baseURL}/orders/${encodeURIComponent(orderId)}?reference=${encodeURIComponent(paymentReference)}`;
    await page.goto(returnURL, { waitUntil: "domcontentloaded" });
    await expect(page).toHaveURL(new RegExp(`/orders/${escapeRegExp(orderId)}`), { timeout: 30_000 });
    await expect(page).not.toHaveURL(/\/auth\/login/i);
    await expect(page.getByRole("heading", { name: /Payment confirmation not complete/i })).toBeVisible({ timeout: 60_000 });
    await expect(page.getByRole("button", { name: /Sign in and continue/i })).toHaveCount(0);
    await expect(page.getByRole("button", { name: /Open My Orders/i })).toBeVisible();

    await page.getByRole("button", { name: /Open My Orders/i }).click();
    await expect(page).toHaveURL(/\/dashboard/, { timeout: 30_000 });
    await expect(page).not.toHaveURL(/\/auth\/login/i);
  });
});

async function loginAdmin(page: Page) {
  await page.goto("/admin/login");
  if (/\/admin(?:\/dashboard)?\/?$/i.test(page.url())) return;
  await page.getByLabel("Email", { exact: true }).fill(adminEmail);
  await page.getByLabel("Password", { exact: true }).fill(adminPassword);
  const loginResponsePromise = page.waitForResponse((response) =>
    response.url().includes("/v1/admin/auth/login") && response.request().method() === "POST",
  );
  await page.getByRole("button", { name: /Sign In/i }).click();
  const loginResponse = await loginResponsePromise;
  await requireOK(loginResponse, "Admin browser login");
  await expect(page).toHaveURL(/\/admin(?:\/dashboard)?\/?$/, { timeout: 30_000 });
}

async function resolveEvent(request: APIRequestContext) {
  if (configuredEventSlug) {
    const configured = await request.get(`${apiURL}/v1/events/${configuredEventSlug}`);
    if (configured.ok()) {
      const body = await configured.json();
      const event = body.data;
      if (event?.slug && event?.name) return { slug: String(event.slug), name: String(event.name) };
    }
  }

  const response = await request.get(`${apiURL}/v1/events?limit=50`);
  await requireOK(response, "Resolve deployed event");
  const body = await response.json();
  const events = (body.data?.events ?? []) as Array<{
    name?: string;
    slug?: string;
    status?: string;
    min_price?: number;
  }>;
  const isBuyable = (event: (typeof events)[number]) =>
    Boolean(event.slug && event.name && ["published", "on_sale"].includes(event.status ?? "") && (event.min_price ?? 0) > 0);
  const candidate = events.find((event) => isBuyable(event) && /e2e|uat|afro/i.test(`${event.name} ${event.slug}`))
    ?? events.find(isBuyable);

  expect(candidate?.slug, "Unable to find a published paid event for deployed Paystack smoke testing").toBeTruthy();
  expect(candidate?.name, "Unable to find a named published paid event for deployed Paystack smoke testing").toBeTruthy();
  return { slug: candidate!.slug!, name: candidate!.name! };
}

async function adminToken(request: APIRequestContext) {
  const response = await request.post(`${apiURL}/v1/admin/auth/login`, {
    data: { email: adminEmail, password: adminPassword },
  });
  await requireOK(response, "Admin API login");
  const body = await response.json();
  const token = body.access_token ?? body.data?.access_token;
  expect(token, "Admin login did not return an access token").toBeTruthy();
  return String(token);
}

async function verifyBuyerEmail(request: APIRequestContext, email: string) {
  const token = await adminToken(request);
  const usersResponse = await request.get(`${apiURL}/v1/admin/users?search=${encodeURIComponent(email)}&limit=20`, {
    headers: { Authorization: `Bearer ${token}` },
  });
  await requireOK(usersResponse, "Find registered buyer");
  const usersBody = await usersResponse.json();
  const users = usersBody.data?.users ?? usersBody.data ?? [];
  const user = Array.isArray(users) ? users.find((item: { email?: string }) => item.email === email) : undefined;
  expect(user?.id, `Unable to find registered buyer ${email} for email verification`).toBeTruthy();
  const verifyResponse = await request.post(`${apiURL}/v1/admin/users/${user.id}/verify-email`, {
    headers: { Authorization: `Bearer ${token}` },
  });
  await requireOK(verifyResponse, "Verify buyer email");
}

async function cleanupScanner(request: APIRequestContext, username: string) {
  try {
    const token = await adminToken(request);
    const listResponse = await request.get(`${apiURL}/v1/admin/scanner-users?limit=100`, {
      headers: { Authorization: `Bearer ${token}` },
    });
    if (!listResponse.ok()) return;
    const body = await listResponse.json();
    const scanners = body.data?.scannerUsers ?? body.data?.scanners ?? body.data ?? [];
    const scanner = Array.isArray(scanners)
      ? scanners.find((item: { username?: string }) => item.username === username)
      : undefined;
    if (!scanner?.id) return;
    await request.delete(`${apiURL}/v1/admin/scanner-users/${scanner.id}`, {
      headers: { Authorization: `Bearer ${token}` },
    });
  } catch {
    // Best-effort cleanup must not hide the original assertion failure.
  }
}

async function requireOK(
  response: { ok: () => boolean; status: () => number; url: () => string; text: () => Promise<string> },
  operation: string,
) {
  if (response.ok()) return;
  const body = await safeResponseText(response);
  throw new Error(`${operation} failed: HTTP ${response.status()} ${response.url()}\n${body}`);
}

async function safeResponseText(response: { text: () => Promise<string> }) {
  try {
    return await response.text();
  } catch (error) {
    return `Unable to read response body: ${String(error)}`;
  }
}

function escapeRegExp(value: string) {
  return value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}
