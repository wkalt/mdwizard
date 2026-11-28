import { defineConfig } from "@playwright/test";

// The browser tests drive the real binary (../mdwizard, built by "make
// build") with the system's Chrome. Nothing is downloaded.
export default defineConfig({
  testDir: "e2e",
  fullyParallel: true,
  forbidOnly: true,
  reporter: [["list"]],
  timeout: 30_000,
  expect: { timeout: 7_000 },
  use: {
    channel: "chrome",
    headless: true,
    viewport: { width: 1400, height: 900 },
    trace: "retain-on-failure",
  },
  outputDir: "test-results",
});
