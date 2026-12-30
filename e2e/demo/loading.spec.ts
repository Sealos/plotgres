import { expect, type Page, test } from "@playwright/test";

const demo = "/demo/";
const opened = (page: Page) =>
  expect(page.getByRole("heading", { name: "Coffee and tea", exact: true, level: 1 })).toBeVisible();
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
  page.addInitScript((told) => {
    Object.defineProperty(Navigator.prototype, "connection", { configurable: true, get: () => told });
  }, connection);

const cacheName = "plotgres-demo-files";

for (const theme of ["light", "dark"] as const) {
  test(`a picture shows what is coming, and nothing moves: ${theme}`, async ({ page }) => {
    await page.emulateMedia({ colorScheme: theme });
    let goOn: (() => void) | undefined;
    const waits = new Promise<void>((resolve) => {
      goOn = resolve;
    });
    await page.context().route(
      (url) => isLarge(url.href),
      async (route) => {
        await waits;
        await route.continue();
      },
    );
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
    await expect
      .poll(() => picture(page).evaluate((image: HTMLImageElement) => image.complete && image.naturalWidth))
      .toBe(2400);
    expect([await progress.boundingBox(), await picture(page).boundingBox()]).toEqual(before);
    expect(pictures).toEqual([`/demo/preview-${theme}.webp`]);
    goOn?.();
    await opened(page);
    await expect(picture(page)).toBeHidden();
  });
}

test("the large files stay in the browser, and those of an older demo do not", async ({ page }) => {
  const asked = watchFiles(page);
  await page.goto("/");
  await page.evaluate(async (name) => {
    await (await caches.open(name)).put("/demo/assets/server-old.gz", new Response("old"));
  }, cacheName);
  await page.goto(demo);
  await opened(page);
  expect(new Set(asked).size).toBe(4);
  const kept = () =>
    page.evaluate(async (name) => (await (await caches.open(name)).keys()).map(({ url }) => url).sort(), cacheName);
  await expect.poll(kept).toEqual([...new Set(asked)].sort());
  asked.length = 0;
  // Whoever has the files is not asked about them.
  await tellConnection(page, { saveData: true });
  await page.goto(demo);
  await opened(page);
  expect(asked).toEqual([]);
});

/** PGlite reads the files of PostgreSQL much later than the browser loads them. */
for (const { file, content } of [
  { file: "server", content: "broken" },
  { file: "postgresFiles", content: "<!doctype html>" },
]) {
  test(`a broken copy is not used twice: ${file}`, async ({ page }) => {
    await page.goto(demo);
    await opened(page);
    await page.evaluate(
      async ([name, part, text]) => {
        const cache = await caches.open(name);
        const request = (await cache.keys()).find(({ url }) => url.includes(`/${part}-`));
        await cache.put(request ?? "", new Response(text));
      },
      [cacheName, file, content] as const,
    );
    await page.goto(demo);
    await page.getByRole("button", { name: "Try again" }).click();
    await opened(page);
  });
}

// The size differs a little between computers that build the demo, because they compress differently.
for (const { told, connection, why } of [
  {
    told: "to save data",
    connection: { saveData: true, effectiveType: "4g", downlink: 10 },
    why: /^It loads about 1[3-6] MB\. Your browser is set to save data\.$/,
  },
  {
    told: "that the connection is slow",
    connection: { saveData: false, effectiveType: "3g", downlink: 0.7 },
    why: /^It loads about 1[3-6] MB\. Your connection seems to be slow, so this can take minutes\.$/,
  },
]) {
  test(`says how much it loads first, if the browser says ${told}`, async ({ page }) => {
    const asked = watchFiles(page);
    await page.setViewportSize({ width: 390, height: 844 });
    await tellConnection(page, connection);
    await page.goto(demo);
    await expect(page.getByRole("status").filter({ hasText: why })).toBeVisible();
    await expect(page.getByRole("button", { name: "Load the demo" })).toBeFocused();
    await expect(page.getByRole("button", { name: "Load the demo" })).toHaveAccessibleDescription(why);
    await expect(page.getByRole("link", { name: "See pictures instead" })).toHaveAttribute("href", /\/#interface$/);
    await expect(page.getByRole("button", { name: "Start again from the beginning" })).toBeHidden();
    await expect(page.getByRole("progressbar")).toBeHidden();
    await expect(picture(page)).toBeVisible();
    expect(asked).toEqual([]);
    await page.getByRole("button", { name: "Load the demo" }).click();
    await expect(page.getByRole("button", { name: "Load the demo" })).toBeHidden();
    await expect(page.getByRole("heading", { name: "Plotgres, in your browser" })).toBeFocused();
    await opened(page);
  });
}

test("the size it asks about is that of what is missing", async ({ page }) => {
  await page.goto(demo);
  await opened(page);
  await page.evaluate(async (name) => {
    const cache = await caches.open(name);
    for (const request of (await cache.keys()).filter(({ url }) => !url.includes("/server-"))) {
      await cache.delete(request);
    }
  }, cacheName);
  await tellConnection(page, { saveData: true });
  await page.goto(demo);
  await expect(page.getByRole("status").filter({ hasText: /It loads about [5-7] MB\./ })).toBeVisible();
});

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

test("it starts if the browser does not even let it ask for kept files", async ({ page }) => {
  // The worker loads the files, and no script of a test runs in it before its own.
  await page.context().route(/\/server\.worker-[^/]*\.js$/, async (route) => {
    const answer = await route.fetch();
    await route.fulfill({
      response: answer,
      body: `Object.defineProperty(globalThis, "caches", { get() { throw new DOMException("Blocked", "SecurityError"); } });\n${await answer.text()}`,
    });
  });
  await page.goto(demo);
  await opened(page);
});

test("starting again after a failure gets new files, and from the note it keeps them", async ({ page }) => {
  const kept = () => page.evaluate(async (name) => (await (await caches.open(name)).keys()).length, cacheName);
  await page.goto(demo);
  await opened(page);
  await expect.poll(kept).toBe(4);
  const asked = watchFiles(page);
  await page.getByRole("button", { name: "Start again" }).click();
  const again = page.waitForEvent("load");
  await page.getByRole("dialog").getByRole("button", { name: "Start again" }).click();
  await again;
  await opened(page);
  expect(asked).toEqual([]);

  await page.context().route(/\/server\.worker-[^/]*\.js$/, (route) => route.fulfill({ status: 500 }));
  await page.goto(demo);
  const reset = page.getByRole("button", { name: "Start again from the beginning" });
  await expect(reset).toBeVisible();
  await page.context().unrouteAll();
  expect(await kept()).toBe(4);
  await reset.click();
  await opened(page);
  expect(new Set(asked).size).toBe(4);
});

test("no picture stays if the demo cannot start", async ({ page, browser }) => {
  await page.route(/\/demo\/assets\/index-[^/]*\.js$/, (route) => route.abort());
  await page.goto(demo);
  await expect(page.getByText("The demo could not be loaded. Reload the page to try again.")).toBeVisible();
  await expect(picture(page)).toBeHidden();

  const context = await browser.newContext({ javaScriptEnabled: false });
  const without = await context.newPage();
  await without.goto(new URL(demo, page.url()).href);
  await expect(without.getByRole("heading", { name: "Plotgres, in your browser" })).toBeVisible();
  await expect(picture(without)).toBeHidden();
  await context.close();
});

test("the preview of a report has pictures of its charts", async ({ page }) => {
  await page.goto(demo);
  await opened(page);
  await page.getByRole("button", { name: "More for this dashboard" }).click();
  await page.getByRole("menuitem", { name: "Reports" }).click();
  await page.getByRole("button", { name: "New report" }).click();
  const dialog = page.getByRole("dialog", { name: "Reports" });
  await dialog.getByLabel("Name", { exact: true }).fill("Monday numbers");
  await dialog.getByRole("button", { name: "Preview" }).click();
  const drawn = page
    .getByRole("dialog", { name: "Preview" })
    .frameLocator('iframe[title="Email"]')
    .getByRole("img", { name: /^Revenue by month\./ });
  await expect(drawn).toBeVisible();
  await expect.poll(() => drawn.evaluate((image: HTMLImageElement) => image.naturalWidth)).toBeGreaterThan(300);
});
