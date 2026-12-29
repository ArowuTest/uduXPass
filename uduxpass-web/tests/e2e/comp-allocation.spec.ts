import { expect, test } from "@playwright/test";

test("free allocation respects venue availability and reports each batch outcome", async ({page, baseURL}) => {
  test.skip(!baseURL || !["127.0.0.1", "localhost"].includes(new URL(baseURL).hostname), "Local fixtures only");
  const event = "11111111-1111-4111-8111-111111111111";
  const tier = "33333333-3333-4333-8333-333333333333";
  const phones = ["2348030000001", "2348030000002"];
  const runs = [
    ["failed", "failed"],
    ["skipped_duplicate", "skipped_duplicate"],
    ["issued", "failed"],
    ["issued", "issued"],
  ];
  let posted = 0;
  await page.route("**/v1/**", async route => {
    const req = route.request();
    const path = new URL(req.url()).pathname;
    const respond = (data: unknown) => route.fulfill({json: {success: true, data}});
    if (path === "/v1/admin/auth/refresh") return respond({access_token: "local-fixture"});
    if (path === "/v1/admin/auth/me") return respond({id: "staff", role: "event_manager", permissions: ["event_edit"]});
    if (path === "/v1/admin/events") return respond({events: [{id: event, name: "QA Festival"}]});
    if (path.endsWith("/ticket-tiers")) {
      return respond([{id: tier, name: "Standard", quota: 1000, sold: 0, available: posted === 4 ? 0 : 2}]);
    }
    if (path.endsWith("/comp-tickets")) {
      expect(req.postDataJSON().phone_numbers).toEqual(phones);
      const statuses = runs[posted++];
      const count = (status: string) => statuses.filter(s => s === status).length;
      return respond({
        total: 2, issued: count("issued"), skipped: count("skipped_duplicate"), failed: count("failed"),
        results: statuses.map((status, i) => ({status, phone: phones[i]})),
      });
    }
    return route.abort();
  });
  await page.goto("/admin/comp-tickets");
  await page.getByPlaceholder(/Search event/).click();
  await page.getByRole("button", {name: /QA Festival/}).click();
  await expect(page.locator("select option:checked")).toHaveText("Standard (2 left)");
  await page.locator("textarea").fill("08030000001,+2348030000001;08030000002");
  for (const type of ["error", "info", "warning", "success"]) {
    await page.getByRole("button", {name: /Allocate 2 free/}).click();
    await expect(page.locator('[data-sonner-toast][data-type="' + type + '"]')).toBeVisible();
  }
  await expect(page.locator("select option:checked")).toHaveText("Standard (0 left)");
  expect(posted).toBe(4);
});
