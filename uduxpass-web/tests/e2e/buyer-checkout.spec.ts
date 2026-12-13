import { expect, test } from "@playwright/test";
import { readFile } from "node:fs/promises";
import { randomInt } from "node:crypto";

const eventSlug = process.env.E2E_EVENT_SLUG ?? "davido-timeless-lagos-e2e-test";
const naira = "\u20A6";

test.describe("buyer checkout browser gate", () => {
  test("event listing renders real prices and never shows a zero-price card", async ({ page }) => {
    await page.goto("/events");

    await expect(page.getByRole("heading", { name: "All Events" })).toBeVisible();
    const bodyText = await page.locator("body").innerText();
    expect(bodyText).not.toMatch(new RegExp(`${naira}0(\\b|$)`));
    expect(bodyText).toMatch(new RegExp(`${naira}(?!0\\b)\\d[\\d,]*`));
  });

  test("event detail supports visible checkout flow through payment method selection", async ({ page }) => {
    test.skip(
      process.env.UDUXPASS_E2E_CREATE_TEST_DATA !== "YES",
      "Set UDUXPASS_E2E_CREATE_TEST_DATA=YES to allow browser E2E to create a test buyer and order hold."
    );

    // Exercise real phone verification using the test-only, permission-restricted
    // SMS capture transport. Never use a real SMS provider or bypass verification.
    const capturePath = process.env.E2E_SMS_CAPTURE;
    if (!capturePath) throw new Error("E2E_SMS_CAPTURE is required for the verified buyer gate");
    const origin = new URL(process.env.E2E_BASE_URL ?? "http://localhost:3000");
    const apiOrigin = new URL(process.env.NEXT_PUBLIC_API_URL ?? "http://localhost:8080");
    if (![origin, apiOrigin].every(url => ["localhost", "127.0.0.1"].includes(url.hostname))) {
      throw new Error("Verified buyer fixture requires isolated loopback services");
    }
    const phone = "080" + randomInt(100000000).toString().padStart(8, "0");
    const normalizedPhone = "234" + phone.slice(1);
    const startedAt = Date.now();
    await page.goto("/auth/verify-otp");
    await page.getByLabel("Phone Number").fill(phone);
    const sendResponse = page.waitForResponse(response =>
      response.url().includes("/auth/phone/initiate") && response.request().method() === "POST");
    await page.getByRole("button", { name: "Send OTP", exact: true }).click();
    expect((await sendResponse).ok()).toBeTruthy();
    await expect(page.getByRole("heading", { name: "Enter your code" })).toBeVisible();

    let otp = "";
    await expect.poll(async () => {
      const raw = await readFile(capturePath, "utf8").catch(() => "");
      for (const line of raw.trim().split("\n").reverse()) {
        try {
          const record = JSON.parse(line);
          if (record.phone !== normalizedPhone || Date.parse(record.captured_at) < startedAt) continue;
          const match = /verification code is (\d{6})/.exec(record.message);
          if (match) { otp = match[1]; return true; }
        } catch { /* Ignore incomplete capture records while the sender appends. */ }
      }
      return false;
    }, { timeout: 15_000, message: "Test OTP was not captured" }).toBe(true);
    const digits = page.locator('input[inputmode="numeric"][maxlength="1"]');
    await expect(digits).toHaveCount(6);
    for (let i = 0; i < 6; i++) await digits.nth(i).fill(otp[i]);
    const verifyResponse = page.waitForResponse(response =>
      response.url().includes("/auth/phone/verify") && response.request().method() === "POST");
    await page.getByRole("button", { name: "Verify & Sign In" }).click();
    expect((await verifyResponse).ok()).toBeTruthy();
    await expect(page).toHaveURL(/\/dashboard/, { timeout: 30_000 });

    await page.goto(`/events/${eventSlug}`);
    await expect(page.getByRole("heading", { name: /uduXPass E2E Lifecycle|Afro Beats|Davido Timeless/i })).toBeVisible();
    await expect(page.getByText("Venue Location")).toBeVisible();
    await expect(page.getByText("Open in Maps")).toBeVisible();
    await expect(page.locator("iframe")).toHaveCount(0);

    await page.getByRole("button", { name: /Increase (General|Regular)/ }).first().click();

    const checkoutCta = page.getByTestId("event-checkout-cta");
    await expect(checkoutCta).toBeVisible();
    await expect(checkoutCta).toBeEnabled();
    await expect(checkoutCta).toContainText("Continue to Checkout");
    await expect(checkoutCta).toContainText(new RegExp(`${naira}(?!0\\b)\\d[\\d,]*`));
    const selectedAmount = (await checkoutCta.innerText()).match(new RegExp(`${naira}\\d[\\d,]*`))?.[0];
    expect(selectedAmount).toBeTruthy();

    const styles = await checkoutCta.evaluate((element) => {
      const computed = window.getComputedStyle(element);
      const box = element.getBoundingClientRect();
      return {
        backgroundColor: computed.backgroundColor,
        color: computed.color,
        height: box.height,
        width: box.width,
      };
    });
    expect(styles.backgroundColor).not.toBe("rgba(0, 0, 0, 0)");
    expect(styles.backgroundColor).not.toBe("transparent");
    expect(styles.width).toBeGreaterThan(220);
    expect(styles.height).toBeGreaterThan(44);

    // Single-step "Review & Pay" checkout: clicking the CTA navigates to /checkout, which
    // reserves the order (and inventory hold) on mount — there is no separate "Continue to
    // Payment" step anymore. Arm the /orders watcher before navigating so we catch the POST.
    const orderResponsePromise = page
      .waitForResponse(
        (response) => response.url().includes("/orders") && response.request().method() === "POST",
        { timeout: 30_000 },
      )
      .catch(() => null);
    await checkoutCta.click();
    await expect(page).toHaveURL(/\/checkout\?event_id=.*items=/, { timeout: 30_000 });
    await expect(page.getByRole("heading", { name: /Review & Pay/i }))
      .toBeVisible({ timeout: 30_000 })
      .catch(async (error) => {
        const pageText = await page.locator("body").innerText();
        throw new Error(`${error.message}\nCheckout page text:\n${pageText}`);
      });
    const orderResponse = await orderResponsePromise;
    if (!orderResponse) throw new Error("Reservation request was not observed");
    if (!orderResponse.ok()) {
      throw new Error(`Order API failed with ${orderResponse.status()}: ${await orderResponse.text()}`);
    }
    await expect(page.getByTestId("pay-now-button")).toBeVisible({ timeout: 30_000 });
    // The Pay button shows the amount actually charged = subtotal + admin booking fee,
    // so it is a valid (non-zero) currency amount and may exceed the pre-fee subtotal.
    // (Asserting the exact pre-fee subtotal here would be wrong now that the fee is applied.)
    await expect(page.getByTestId("pay-now-button"))
      .toContainText(new RegExp(`Pay ${naira}(?!0\\b)\\d[\\d,]*`), { timeout: 30_000 });
    // The pre-fee subtotal is still shown in the payment breakdown.
    await expect(page.getByText(selectedAmount!).first()).toBeVisible();
  });
});
