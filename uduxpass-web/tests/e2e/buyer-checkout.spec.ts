import { expect, test } from "@playwright/test";

const eventSlug = process.env.E2E_EVENT_SLUG ?? "davido-timeless-lagos-e2e-test";
const password = "E2eTest!2345";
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

    const runId = `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
    const email = `buyer-e2e-${runId}@uduxpass.test`;
    const requestFailures: string[] = [];
    page.on("requestfailed", (request) => {
      if (request.url().includes("/auth/register")) {
        requestFailures.push(request.failure()?.errorText ?? "unknown request failure");
      }
    });

    await page.goto("/auth/register");
    await page.getByLabel("First Name", { exact: true }).fill("Browser");
    await page.getByLabel("Last Name", { exact: true }).fill("Gate");
    await page.getByLabel("Email Address", { exact: true }).fill(email);
    await page.getByLabel("Password", { exact: true }).fill(password);
    await page.getByLabel("Confirm Password", { exact: true }).fill(password);
    const registerResponsePromise = page
      .waitForResponse((response) => response.url().includes("/auth/register"), { timeout: 30_000 })
      .catch(() => null);
    await page.getByRole("button", { name: "Create Account" }).click();
    const registerResponse = await registerResponsePromise;
    if (registerResponse && !registerResponse.ok()) {
      throw new Error(`Registration API failed with ${registerResponse.status()}: ${await registerResponse.text()}`);
    }
    await expect(page)
      .toHaveURL(/\/dashboard/, { timeout: 30_000 })
      .catch(async (error) => {
        const pageText = await page.locator("body").innerText();
        throw new Error(`${error.message}\nRegister request failures: ${requestFailures.join(", ") || "none"}\nRegister page text:\n${pageText}`);
      });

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
    if (orderResponse && !orderResponse.ok()) {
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
