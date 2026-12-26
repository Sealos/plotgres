import { expect, type Page, test } from "@playwright/test";

const demo = "/plotgres/demo/";
const opened = (page: Page) => expect(page.getByRole("heading", { name: "Coffee and tea", exact: true, level: 1 })).toBeVisible();
const picture = (page: Page) => page.getByRole("img", { name: /^Preview of the first dashboard/ });
const isLarge = (url: string) => /\/(?:server|postgres|postgresFiles|initdb)-[\w-]+\.gz$/.test(new URL(url).pathname);

/** The large files that anything in the browser asks the website for. */
function watchFiles(page: Page): string[] {
  const asked: string[] = [];
  page.context().on("request", (request) => {
    if (isLarge(request.url())) {
      asked.push(request.url());
    }
  });
  return asked;
}

/** Chrome tells it, others do not, and none lets a test choose it. */
const tellConnection = (page: Page, connection: object) =>
  page.addInitScript((told) => { Object.defineProperty(Navigator.prototype, "connection", { configurable: true, get: () => told }); }, connection);

const cacheName = "plotgres-demo-files";

for (const theme of ["light", "dark"] as const) {
  test(`a picture shows what is coming, and nothing moves: ${theme}`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: theme });
    let goOn: (() => void) | undefined;
    const waits = new Promise<void>((resolve) => { goOn = resolve; });
    await page.context().route((url) => isLarge(url.href), async (route) => {
      await waits;
      await route.continue();
    });
    await page.context().route(/\/preview-/, async (route) => {
      await new Promise((resolve) => setTimeout(resolve, 500));
      await route.continue();
    });
    const pictures: string[] = [];
    page.on("request", (request) => {
      if (request.url().includes("/preview-")) {
        pictures.push(new URL(request.url()).pathname);
      }
    });
    await page.goto(demo, { waitUntil: "commit" });
    const progress = page.getByRole("progressbar");
    await expect(progress).toBeVisible();
    const before = [await progress.boundingBox(), await picture(page).boundingBox()];
    await expect.poll(() => picture(page).evaluate((image: HTMLImageElement) => image.complete && image.naturalWidth)).toBe(2400);
    expect([await progress.boundingBox(), await picture(page).boundingBox()]).toEqual(before);
    expect(pictures).toEqual([`/plotgres/demo/preview-${theme}.webp`]);
    goOn?.();
    await opened(page);
    await expect(picture(page)).toBeHidden();
  });
}

test("the large files stay in the browser, and those of an older demo do not", async ({ page }) => {
  const asked = watchFiles(page);
  await page.goto("/plotgres/");
  await page.evaluate(async (name) => { await (await caches.open(name)).put("/plotgres/demo/assets/server-old.gz", new Response("old")); }, cacheName);
  await page.goto(demo);
  await opened(page);
  expect(new Set(asked).size).toBe(4);
  const kept = () => page.evaluate(async (name) => (await (await caches.open(name)).keys()).map(({ url }) => url).sort(), cacheName);
  await expect.poll(kept).toEqual([...new Set(asked)].sort());
  asked.length = 0;
  // Whoever has the files is not asked about them.
  await tellConnection(page, { saveData: true });
  await page.goto(demo);
  await opened(page);
  expect(asked).toEqual([]);
});

test("a broken copy of a file is not used twice", async ({ page }) => {
  await page.goto(demo);
  await opened(page);
  await page.evaluate(async (name) => {
    const cache = await caches.open(name);
    const server = (await cache.keys()).find(({ url }) => url.includes("/server-"));
    await cache.put(server ?? "", new Response("broken"));
  }, cacheName);
  await page.goto(demo);
  await page.getByRole("button", { name: "Try again" }).click();
  await opened(page);
});

for (const { told, connection, why } of [
  { told: "to save data", connection: { saveData: true, effectiveType: "4g", downlink: 10 }, why: "Your browser is set to save data." },
  { told: "that the connection is slow", connection: { saveData: false, effectiveType: "3g", downlink: 0.7 }, why: /^Your connection seems to be slow/ },
]) {
  test(`says how much it loads first, if the browser says ${told}`, async ({ page }) => {
    const asked = watchFiles(page);
    await page.setViewportSize({ width: 390, height: 844 });
    await tellConnection(page, connection);
    await page.goto(demo);
    await expect(page.getByText(/^The demo loads about 1\d MB$/)).toBeVisible();
    await expect(page.getByText(why)).toBeVisible();
    await expect(page.getByRole("link", { name: "See pictures instead" })).toHaveAttribute("href", /\/plotgres\/#interface$/);
    await expect(page.getByRole("button", { name: "Start again from the beginning" })).toBeHidden();
    await expect(page.getByRole("progressbar")).toBeHidden();
    await expect(picture(page)).toBeVisible();
    expect(asked).toEqual([]);
    await page.getByRole("button", { name: "Load the demo" }).click();
    await expect(page.getByRole("button", { name: "Load the demo" })).toBeHidden();
    await opened(page);
  });
}

for (const [name, connection] of Object.entries({
  "says nothing": undefined,
  "has a fast line that was not used yet": { saveData: false, effectiveType: "4g", downlink: 1.45 },
  "has a fast line that answers late": { saveData: false, effectiveType: "3g", downlink: 10 },
})) {
  test(`loads at once if the browser ${name}`, async ({ page }) => {
    await tellConnection(page, connection as unknown as object);
    await page.goto(demo);
    await expect(page.getByRole("button", { name: "Load the demo" })).toBeHidden();
    await opened(page);
  });
}
