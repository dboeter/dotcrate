import { defineConfig, devices } from "@playwright/test";

// Each flow starts its own dotcrate-ui (e2e/dotcrate.ts), so there is no web
// server here and flows run one at a time.
export default defineConfig({
  testDir: "e2e",
  workers: 1,
  fullyParallel: false,
  forbidOnly: !!process.env.CI,
  timeout: 30_000,
  reporter: process.env.CI ? [["list"], ["html", { open: "never" }]] : "list",
  globalSetup: "./e2e/global-setup.ts",
  use: { ...devices["Desktop Chrome"], trace: "retain-on-failure" },
});
