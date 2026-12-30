// Takes the pictures that the demo shows while it loads, from the demo itself: the dashboard that opens first, light and
// dark. `make demo` runs it last, so they always fit the demo beside them, but their data ends on the day of the build. It
// needs Google Chrome, or another Chromium in CHROME.
import { existsSync, readFileSync, statSync, writeFileSync } from "node:fs";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { extname, join } from "node:path";
import { setTimeout } from "node:timers/promises";

import { withPage } from "./browser.ts";

const root = join(import.meta.dirname, "../../web/demo/dist");
const base = "/demo/";
const language = "en-US";
/** What index.html says too. */
const [width, height, scale] = [1200, 780, 2];
const figure = "Revenue last month";
const charts = ["Revenue by month", "Revenue by country"];
const types: Record<string, string> = {
  ".css": "text/css",
  ".html": "text/html",
  ".js": "text/javascript",
  ".svg": "image/svg+xml",
};

const server = createServer((request, response) => {
  const { pathname } = new URL(request.url ?? "/", "http://localhost");
  const file = join(root, pathname === base ? "index.html" : pathname.slice(base.length));
  if (!pathname.startsWith(base) || !existsSync(file) || !statSync(file).isFile()) {
    response.writeHead(404).end();
    return;
  }
  response
    .writeHead(200, { "Content-Type": types[extname(file)] ?? "application/octet-stream" })
    .end(readFileSync(file));
});
await new Promise<void>((resolve) => server.listen(0, "127.0.0.1", resolve));

try {
  await withPage(async (page) => {
    await page.resize(width, height, scale);
    await page.setTheme("light", true);
    // Numbers and dates are written as in the language of the browser, which is that of the computer otherwise.
    await page.send("Emulation.setUserAgentOverride", {
      userAgent: await page.evaluate<string>("navigator.userAgent"),
      acceptLanguage: language,
    });
    await page.open(`http://127.0.0.1:${(server.address() as AddressInfo).port}${base}`);
    const drawn = charts.map((name) => `section[aria-label="${name}"] :is([role=img], [aria-label^="Bar chart"])`);
    const deadline = Date.now() + 90_000;
    while (
      !(await page.evaluate<boolean>(
        `${JSON.stringify(drawn)}.every((chart) => document.querySelector(chart) !== null) && /€\\d/.test(document.querySelector(${JSON.stringify(`section[aria-label="${figure}"]`)})?.innerText)`,
      ))
    ) {
      if (Date.now() > deadline) {
        throw new Error(
          `The first dashboard of the demo does not have its figure and charts. The page says:\n${await page.evaluate<string>("document.body.innerText")}`,
        );
      }
      await setTimeout(200);
    }
    // The note above the app is about the demo, not about Plotgres.
    await page.evaluate(`{
      document.querySelector("#demo-note").hidden = true;
      document.documentElement.style.setProperty("--demo-note", "0rem");
    }`);
    for (const theme of ["light", "dark"] as const) {
      await page.setTheme(theme, true);
      await setTimeout(1500); // For what is drawn on a canvas.
      const { data } = await page.send<{ data: string }>("Page.captureScreenshot", { format: "webp", quality: 70 });
      writeFileSync(join(root, `preview-${theme}.webp`), Buffer.from(data, "base64"));
      console.log(`preview-${theme}.webp`, `${Math.round((data.length * 3) / 4096)} KiB`);
    }
  });
} finally {
  server.close();
  server.closeAllConnections();
}
