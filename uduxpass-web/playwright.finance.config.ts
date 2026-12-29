import { defineConfig, devices } from "@playwright/test";

export default defineConfig({
  testDir: "./tests/finance",
  timeout: 90000,
  workers: 1,
  use: {
    baseURL: "http://localhost:3000",
    trace: "off",
    screenshot: "off",
    video: "off",
  },
  webServer: {
    command: "npm run start:e2e",
    url: "http://localhost:3000",
    reuseExistingServer: false,
    timeout: 120000,
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
});
