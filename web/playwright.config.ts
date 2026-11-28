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
  // The performance tests measure latency, so they run after everything
  // else has finished and one at a time.
  projects: [
    { name: "main", testIgnore: /perf\.spec\.ts/ },
    { name: "perf", testMatch: /perf\.spec\.ts/, dependencies: ["main"], fullyParallel: false },
  ],
});
