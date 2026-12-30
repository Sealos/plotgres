import { defineConfig, devices } from "@playwright/test";

// Tests the demo in the built website. `make demo site` builds it, and nothing else has
// to run. DEMO_BROWSERS="chromium firefox webkit" tries other browsers than Chrome.
const ci = Boolean(process.env.CI);
const address = `http://127.0.0.1:${process.env.DEMO_PORT ?? "8091"}`;
const browsers: Record<string, object> = {
  chrome: { ...devices["Desktop Chrome"], channel: "chrome" },
  chromium: devices["Desktop Chrome"],
  firefox: devices["Desktop Firefox"],
  webkit: devices["Desktop Safari"],
};

export default defineConfig({
  testDir: ".",
  outputDir: "../test-results/demo/failures",
  fullyParallel: true,
  // Each test runs a server and two databases of its own.
  workers: ci ? 3 : 2,
  timeout: 90_000,
  // The first start compiles more than 30 MB of WebAssembly.
  expect: { timeout: 30_000 },
  forbidOnly: ci,
  retries: ci ? 1 : 0,
  reporter: ci ? "github" : "list",
  webServer: { command: "node server.ts", url: `${address}/`, reuseExistingServer: !ci },
  projects: (process.env.DEMO_BROWSERS ?? (ci ? "chromium" : "chrome"))
    .split(" ")
    .map((name) => ({ name, use: browsers[name] ?? {} })),
  use: {
    baseURL: address,
    locale: "en-US",
    contextOptions: { reducedMotion: "reduce" },
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
  },
});
