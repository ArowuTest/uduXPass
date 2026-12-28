import { expect, test } from "@playwright/test";

test("temporary admin password ends at a clean sign-in", async ({ page }) => {
  const changes: string[] = [];
  await page.route("**/v1/admin/**", async route => {
    const path = new URL(route.request().url()).pathname;
    if (path.endsWith("/auth/login")) {
      return route.fulfill({ json: { data: {
        access_token: "staff-fixture", admin: { first_name: "Temporary", must_change_password: true },
      } } });
    }
    if (path.endsWith("/auth/change-password")) {
      changes.push(route.request().headers().authorization);
      return route.fulfill({ json: { success: true } });
    }
    return route.fulfill({ status: 401, json: {} });
  });
  await page.goto("/admin/login");
  await page.getByLabel("Email").fill("staff@example.test");
  await page.getByLabel("Password").fill("Temporary!314159");
  await page.getByRole("button", { name: "Sign In" }).click();
  await expect(page).toHaveURL(/\/admin\/change-password$/);
  await page.getByLabel("Current (temporary) password").fill("Temporary!314159");
  await page.getByLabel("New password", { exact: true }).fill("Replacement!314159");
  await page.getByLabel("Confirm new password").fill("Replacement!314159");
  await page.getByRole("button", { name: "Set Password" }).click();
  await expect(page).toHaveURL(/\/admin\/login\?passwordChanged=1$/);
  await expect(page.getByLabel("Password")).toHaveValue("");
  expect(changes).toEqual(["Bearer staff-fixture"]);
  expect((await page.context().cookies()).some(c => c.name === "admin_name")).toBe(false);
});
