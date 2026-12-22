// Draws the image that other sites show for a link to the website, and takes the
// screenshots from the component gallery of the app, in both themes. Start the app with `make dev` first, or only its interface with
// `pnpm dev` in web. usage: node scripts/images.ts [address of the app]
import { readFileSync, writeFileSync } from "node:fs";

import { withPage } from "./browser.ts";

const app = process.argv[2] ?? "http://localhost:5173";
const shots = [
  // The other charts of this page have data that is strange on purpose.
  {
    name: "charts",
    path: "/dashboards",
    width: 1200,
    height: 740,
    keep: ["Orders per day", "Orders per day, stacked", "Orders by product", "Price and cost by weight"],
  },
  { name: "table", path: "/gallery/table", width: 925, height: 440 },
];

const icon = readFileSync("../web/public/icon.svg", "utf8").replace(/<rect[^>]*>/, "");
const socialImage = `<!doctype html><style>
  body { margin: 0; display: flex; align-items: center; gap: 64px; box-sizing: border-box; width: 1200px;
    height: 630px; padding: 0 80px; background: #fbe38e; color: #2b2618; font-family: system-ui, sans-serif }
  svg { flex: none; width: 400px; height: 400px }
  h1 { margin: 0 0 20px; font-size: 104px; line-height: 1; letter-spacing: -0.04em }
  p { margin: 0; font-size: 44px; line-height: 1.25; letter-spacing: -0.015em }
</style>${icon}<div><h1>Plotgres</h1><p>Simply PostgreSQL analytics</p></div>`;

await withPage(async (page) => {
  await page.resize(1200, 630);
  await page.open(`data:text/html,${encodeURIComponent(socialImage)}`);
  const social = await page.send<{ data: string }>("Page.captureScreenshot", { format: "png" });
  writeFileSync("public/social.png", Buffer.from(social.data, "base64"));

  for (const theme of ["light", "dark"] as const) {
    await page.setTheme(theme);
    for (const { name, path, width, height, keep } of shots) {
      await page.resize(width, height, 2);
      await page.open(app + path);
      if (keep !== undefined) {
        await page.evaluate(`{
          const keep = ${JSON.stringify(keep)};
          document.querySelectorAll("main section:has(> h2)").forEach((section) => {
            section.style.display = keep.includes(section.querySelector("h2").textContent) ? "" : "none";
          });
        }`);
      }
      // Chooses the test data, which is not part of the app.
      await page.evaluate(`document.querySelector("select[name=size]")?.closest("[class*=row]")?.style.setProperty("display", "none")`);
      // Charts that come into view are drawn with an animation.
      await page.evaluate("new Promise((done) => setTimeout(done, 3000))");
      const { data } = await page.send<{ data: string }>("Page.captureScreenshot", { format: "webp", quality: 80 });
      const file = `src/assets/${name}-${theme}.webp`;
      writeFileSync(file, Buffer.from(data, "base64"));
      console.log(file, `${Math.round((data.length * 3) / 4096)} KiB`);
    }
  }
});
