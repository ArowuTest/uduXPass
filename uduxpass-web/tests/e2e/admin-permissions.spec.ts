import { expect, test, type Page } from "@playwright/test";

async function portal(page: Page, permissions: string[], role = "support") {
  const requests: string[] = [];
  await page.route("**/v1/admin/**", route => {
    const path = new URL(route.request().url()).pathname;
    requests.push(path);
    const data = path.endsWith("/refresh") ? { access_token: "staff-fixture" }
      : path.endsWith("/me") ? { id: "staff", role, permissions }
      : path.endsWith("/orders") ? { orders: [{
        id: "order", code: "QA123", status: "pending", total_amount: 200,
        customer_email: "buyer@example.test", created_at: "2026-12-01T00:00:00Z",
      }] } : {};
    return route.fulfill({ json: { success: true, data } });
  });
  return requests;
}

test("order viewer sees no restricted links or payment actions", async ({ page }) => {
  await portal(page, ["order_view"]);
  await page.goto("/admin/orders");
  const row = page.getByRole("row").filter({ hasText: "QA123" });
  await row.getByRole("button").click();
  await expect(page.getByText("Order QA123")).toBeVisible();
  await expect(page.getByRole("link", { name: "Settings" })).toHaveCount(0);
  await expect(page.getByRole("button", { name: /Confirm Payment|Cancel|Export CSV/ })).toHaveCount(0);
});

test("empty grants block direct staff reads but preserve personal security", async ({ page }) => {
  const requests = await portal(page, [], "admin");
  await page.goto("/admin/users");
  await expect(page.getByText("No sections assigned")).toBeVisible();
  expect(requests).not.toContain("/v1/admin/admin-users");
  await expect(page.getByRole("button", { name: "Logout" })).toBeVisible();
  await page.getByRole("link", { name: "Account security" }).click();
  await expect(page.getByText("Two-Factor Authentication")).toBeVisible();
  await expect(page.getByText("Platform Settings")).toHaveCount(0);
  expect(requests).not.toContain("/v1/admin/settings");
});

test("support lands on orders and can cancel without confirming payment", async ({ page }) => {
  const requests = await portal(page, ["order_view", "order_cancel"]);
  await page.goto("/admin/dashboard");
  await expect(page).toHaveURL(/\/admin\/orders$/);
  await page.getByRole("row").filter({ hasText: "QA123" }).getByRole("button").click();
  await expect(page.getByRole("button", { name: "Cancel", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "Confirm Payment" })).toHaveCount(0);
  expect(requests).not.toContain("/v1/admin/analytics/dashboard");
});

test("permission removal on focus removes order data", async ({ page }) => {
  await portal(page, ["order_view"]);
  await page.goto("/admin/orders");
  await expect(page.getByText("QA123")).toBeVisible();
  await page.route("**/v1/admin/auth/me", route => route.fulfill({
    json: { data: { id: "staff", role: "support", permissions: [] } },
  }));
  await page.evaluate(() => window.dispatchEvent(new Event("focus")));
  await expect(page.getByText("No sections assigned")).toBeVisible();
  await expect(page.getByText("QA123")).toHaveCount(0);
});

test("missing permissions prevent loading a protected page", async ({ page }) => {
  const requests = await portal(page, ["order_view"]);
  await page.route("**/v1/admin/auth/me", route => route.fulfill({ json: { data: { role: "admin" } } }));
  await page.goto("/admin/orders");
  await expect(page.getByText(/could not verify your access/)).toBeVisible();
  expect(requests).not.toContain("/v1/admin/orders");
});

test("scanner viewer can inspect staff without creating accounts", async ({ page }) => {
  await portal(page, ["scanner_view"], "event_manager");
  await page.goto("/admin/scanners");
  await expect(page.getByRole("link", { name: "Scanners", exact: true })).toBeVisible();
  await expect(page.getByRole("button", { name: "New Scanner" })).toHaveCount(0);
  await expect(page.getByRole("link", { name: "Free Tickets" })).toHaveCount(0);
});

test("super admin retains financial controls", async ({ page }) => {
  await portal(page, [], "super_admin");
  await page.goto("/admin/orders");
  await page.getByRole("row").filter({ hasText: "QA123" }).getByRole("button").click();
  await expect(page.getByRole("button", { name: "Confirm Payment" })).toBeVisible();
  await expect(page.getByRole("link", { name: "Settings" })).toBeVisible();
});

for (const scanner of [false, true]) {
  const resource = scanner ? "scanner-users" : "admin-users";
  test(resource + " shows later accounts and rejects inconsistent pages", async ({ page }) => {
    await portal(page, [], "super_admin");
    let broken = true;
    await page.route("**/v1/admin/" + resource + "**", route => {
      const query = new URL(route.request().url()).searchParams;
      const current = Number(query.get("page"));
      const inactive = query.get("status") === "inactive";
      const total = inactive ? 1 : 101;
      const rows = Array.from({ length: current === 1 && !inactive ? 100 : 1 }, (_, i) => {
        const id = inactive ? "archived" : String(current === 2 && !broken ? 101 : i + 1);
        return {
          id, username: "gate" + id, email: "member" + id + "@example.test",
          first_name: "Member", last_name: id, is_active: !inactive,
          status: inactive ? "inactive" : "active", role: scanner ? "scanner_operator" : "analyst",
          created_at: "2026-12-01T00:00:00Z", permissions_explicit: true,
          effective_permissions: scanner ? ["scan_tickets"] : [],
        };
      });
      return route.fulfill({ json: { success: true, data: {
        [scanner ? "scannerUsers" : "adminUsers"]: rows,
        pagination: { page: current, limit: 100, total },
      } } });
    });
    await page.goto(scanner ? "/admin/scanners" : "/admin/users");
    await expect(page.getByText(/Could not load the complete/)).toBeVisible();
    await expect(page.getByText("member1@example.test")).toHaveCount(0);
    broken = false;
    await page.getByRole("button", { name: scanner ? "Retry" : "Refresh", exact: true }).click();
    const search = page.getByPlaceholder(/^Search (users|by name)/);
    await search.fill("member101@");
    if (scanner) {
      await page.getByRole("button", { name: "Review access for gate101" }).click();
      await expect(page.getByText("scan tickets", { exact: true })).toBeVisible();
      await expect(page.getByText("No events assigned")).toBeVisible();
      await search.clear();
      await page.locator("select").filter({ hasText: "Inactive (review only)" }).selectOption("inactive");
      const archived = page.getByRole("row").filter({ hasText: "gatearchived" });
      await expect(archived.getByText("Read only")).toBeVisible();
      await expect(archived.getByRole("button")).toHaveCount(1);
    } else {
      await page.getByTitle("View", { exact: true }).click();
      await expect(page.getByText("No permissions granted")).toBeVisible();
    }
  });
}
