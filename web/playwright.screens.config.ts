// Plugin screens in a real browser (Epic 62 story 62.04): `pnpm e2e:screens`. Vite serves the
// web app on :5179; the test answers every /api call itself (a fixture plugin's screen, its
// actions and their undo), so no home runs. English and Arabic, by keyboard alone.
import { defineConfig, devices } from "@playwright/test";

export default defineConfig({
  testDir: "e2e/screens",
  testMatch: ["**/*.ui.spec.ts"],
  outputDir: "test-results/screens",
  timeout: 60_000,
  expect: { timeout: 10_000 },
  retries: process.env.CI ? 1 : 0,
  workers: 1,
  reporter: process.env.CI
    ? [["github"], ["html", { outputFolder: "test-results/screens-report", open: "never" }]]
    : "list",
  use: {
    baseURL: "http://localhost:5179",
    trace: "retain-on-failure",
    viewport: { width: 1280, height: 800 },
  },
  projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
  webServer: {
    command: "pnpm exec vite --port 5179 --strictPort",
    url: "http://localhost:5179",
    reuseExistingServer: !process.env.CI,
    timeout: 120_000,
  },
});
