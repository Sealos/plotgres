import { defineConfig } from "@playwright/test";

import { prefix, url } from "./environment.ts";
import type { Options } from "./fixtures.ts";

const ci = Boolean(process.env.CI);

export default defineConfig<Options>({
  testDir: "tests",
  outputDir: `test-results/${prefix}/failures`,
  fullyParallel: true,
  workers: 4,
  forbidOnly: ci,
  // A test that passes only the second time is reported as flaky.
  retries: ci ? 1 : 0,
  reporter: [
    ci ? ["github"] : ["list"],
    ["html", { open: "never", outputFolder: `test-results/${prefix}/report` }],
    ...(process.env.E2E_TIMES ? [["./times.ts"] as const] : []),
  ],
  projects: [
    // Sets Plotgres up in the browser, once, before every other test.
    { name: "first run", testMatch: "first-run.ts" },
    { name: "tests", testMatch: "**/*.spec.ts", dependencies: ["first run"] },
  ],
  use: {
    baseURL: url,
    // CI has Playwright's own Chromium. Elsewhere the installed Chrome avoids a download.
    ...(ci ? {} : { channel: "chrome" }),
    locale: "en-US",
    timezoneId: "UTC",
    // A menu slides into its place. On a slow computer, Playwright scrolls the page to press an item that still moves,
    // and the menu closes.
    contextOptions: { reducedMotion: "reduce" },
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
  },
});
