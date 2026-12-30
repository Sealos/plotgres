// What is different below a path. `make e2e E2E_PATH=/analytics` runs any other test there too, and each of them fails if a
// page asks for something outside of the path, see path.ts.
import { path, url } from "../environment.ts";
import { expect, test } from "../fixtures.ts";
import { unique } from "../library.ts";

test.skip(path === "", "Plotgres is at the root of its host");
test.use({ role: "administrator" });

const { origin } = new URL(url);

test("everything has the path", async ({ context, page, library }) => {
  const connection = await library.connection();
  const question = await library.question(connection, "select 'IT' as country, 7 as orders", {
    name: unique("Orders"),
  });
  const dashboard = await library.dashboard([{ question }]);

  await test.step("the address without the slash at the end", async () => {
    await page.goto(url);
    await expect(page).toHaveURL(`${url}/dashboards`);
  });

  await test.step("links, going back and loading a page again", async () => {
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(page.getByRole("region", { name: question.name }).getByRole("gridcell", { name: "IT" })).toBeVisible();
    await page.getByRole("navigation", { name: "Main" }).getByRole("link", { name: "Questions" }).click();
    await expect(page).toHaveURL(`${url}/questions`);
    await page.goBack();
    await expect(page).toHaveURL(`${url}/dashboards/${dashboard.id}`);
    await page.reload();
    await expect(page.getByRole("region", { name: question.name }).getByRole("gridcell", { name: "IT" })).toBeVisible();
    for (const link of await page.getByRole("link").all()) {
      const address = (await link.getAttribute("href")) ?? "";
      expect(address, "a link of the page").toMatch(new RegExp(`^(${path}/|#|https?://)`));
    }
  });

  await test.step("the cookie and the storage of the browser", async () => {
    const cookies = (await context.cookies(`${url}/api`)).filter(({ name }) => name.includes("plotgres"));
    expect(cookies.map((cookie) => cookie.path)).toEqual([path]);
    expect(await context.cookies(origin)).toEqual([]);
    const names = await page.evaluate(() => [...Object.keys(localStorage), ...Object.keys(sessionStorage)]);
    expect(names.length).toBeGreaterThan(0);
    expect(names.filter((name) => !name.startsWith(`plotgres:${path}:`))).toEqual([]);
  });

  await test.step("a theme is there before the app is", async () => {
    await page.evaluate((name) => {
      localStorage.setItem(name, "dark");
    }, `plotgres:${path}:theme`);
    await page.reload({ waitUntil: "commit" });
    await expect.poll(() => page.evaluate(() => document.documentElement.dataset.theme)).toBe("dark");
  });
});

test("nothing is outside of the path but the health checks and the descriptions for applications", async ({
  request,
}) => {
  const status = async (address: string) => (await request.get(origin + address, { maxRedirects: 0 })).status();
  for (const address of [
    "/",
    "/dashboards",
    "/api/account",
    "/embed",
    "/icon.svg",
    `${path}x/`,
    "/.well-known/oauth-authorization-server",
  ]) {
    expect(await status(address), address).toBe(404);
  }
  for (const address of ["/healthz", "/readyz", `${path}/healthz`, `${path}/`]) {
    expect(await status(address), address).toBe(200);
  }
  expect((await request.get(origin + path, { maxRedirects: 0 })).headers().location).toBe(`${path}/`);
});
