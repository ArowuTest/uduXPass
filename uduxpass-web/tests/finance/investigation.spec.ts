import { expect, test } from "@playwright/test";
import { readFileSync } from "node:fs";
test("real admin investigation queue with isolated database fixture", async ({page,request}) => {
  const apiOrigin = new URL(process.env.NEXT_PUBLIC_API_URL ?? "http://localhost:8080");
  const webOrigin = new URL(process.env.E2E_BASE_URL ?? "http://localhost:3000");
  if (process.env.UDUXPASS_E2E_CREATE_TEST_DATA !== "YES" || ![apiOrigin,webOrigin].every(url => ["localhost","127.0.0.1"].includes(url.hostname))) throw new Error("Finance fixture requires isolated loopback services");
  const fixture = readFileSync("../backend/e2e/e2e_test.go","utf8");
  const email = fixture.match(/adminEmail\s*=\s*"([^"]+)"/)![1];
  const seed = fixture.match(/adminPass\s*=\s*"([^"]+)"/)![1];
  const changed = fixture.match(/const newPwd = "([^"]+)"/)![1];
  // Only this isolated local server, never a deployed origin.
  let workingPassword = "";
  for (const password of [changed,seed]) {
    const res = await request.post(new URL("/v1/admin/auth/login",apiOrigin).href,{data:{email,password}});
    if (!res.ok()) continue;
    const data = (await res.json()).data;
    if (data?.admin?.must_change_password) continue;
    workingPassword = password;
    break;
  }
  expect(Boolean(workingPassword)).toBe(true);
  await page.goto("/admin/login?redirect=%2Fadmin%2Fpayments%2Fresolution");
  await page.getByLabel("Email").fill(email);
  await page.getByLabel("Password").fill(workingPassword);
  await page.getByRole("button",{name:"Sign In"}).click();
  await expect(page).toHaveURL(/\/admin\/payments\/resolution/, {timeout:30000});
  const section = page.getByRole("region",{name:"Unconfirmed provider payments"});
  await expect(section).toBeVisible();
  await expect(section.getByRole("row")).toHaveCount(2);
  await expect(section.getByText(/Automatic reconciliation is disabled/)).toBeVisible();
  await expect(section.getByText(/^paystack$/i)).toBeVisible();
  await expect(section.getByRole("cell",{name:"Not checked 0 attempts"})).toBeVisible();
  await expect(section.getByRole("button",{name:"Refund",exact:true})).toHaveCount(0);
  await expect(section.getByRole("button",{name:"Re-grant tickets",exact:true})).toHaveCount(0);
  await section.getByRole("button",{name:"Refresh queue"}).click();
  await expect(section.getByRole("row")).toHaveCount(2);
});
