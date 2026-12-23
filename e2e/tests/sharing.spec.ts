import { createServer } from "node:http";
import type { AddressInfo } from "node:net";

import type { Browser, Page } from "@playwright/test";

import { expectAccessible } from "../accessibility.ts";
import { accounts, url } from "../environment.ts";
import { expect, screenshot, signedOut, signIn, test } from "../fixtures.ts";
import { chart, type Library, unique } from "../library.ts";

/** A page of another website, with this content. */
async function otherSite(content: () => string) {
  const server = createServer((_, response) => {
    response.setHeader("Content-Type", "text/html; charset=utf-8");
    response.end(`<!doctype html><title>Intranet</title><body style="margin: 20px; font-family: sans-serif"><h1>Our intranet</h1>${content()}</body>`);
  });
  await new Promise<void>((resolve) => { server.listen(0, "127.0.0.1", resolve); });
  const origin = `http://127.0.0.1:${String((server.address() as AddressInfo).port)}`;
  return { origin, close: () => new Promise((resolve) => { server.close(resolve); server.closeAllConnections(); }) };
}

/** What an editor made to share: a chart, a table and a text, with a filter. */
async function sales(library: Library) {
  const connection = await library.connection();
  const months = await library.question(connection, "select month, sum(revenue) as revenue from monthly_sales group by month order by month limit 12", { name: "Revenue by month", ...chart("line", "month", "revenue") });
  const cities = await library.question(connection, "select country, count(*) as customers from customers where country = coalesce({{country}}, country) group by 1 order by 2 desc, 1 limit 5", {
    name: "Customers by country", parameters: [{ name: "country", label: "", type: "text", default_value: null, required: false }],
  });
  const dashboard = await library.dashboard([
    { question: months, width: 8, height: 6 },
    { body: "Only paid orders count.", title: "About these numbers", x: 8, width: 4, height: 6 },
    { question: cities, y: 6, width: 12, height: 5, mappings: [{ parameter: "country", filter: "country" }] },
  ], { name: unique("Sales"), description: "For our partners", filters: [{ name: "country", label: "Country", type: "text", default_value: null }] });
  return { connection, dashboard };
}

const card = (page: Pick<Page, "getByRole">, name: string) => page.getByRole("region", { name, exact: true });

/** Runs something in the page that another site shows. */
async function inFrame<T>(page: Page, look: () => T): Promise<T> {
  const frame = page.frames()[1];
  if (frame === undefined) {
    throw new Error("the page has no frame");
  }
  return frame.evaluate(look);
}

const stranger = (browser: Browser) => browser.newContext({ baseURL: url, storageState: signedOut, locale: "en-US", timezoneId: "UTC" });

// They change the settings of the whole server, which nothing else in these tests uses.
test.describe.configure({ mode: "serial" });

test.afterAll(async ({ playwright, sessionOf }) => {
  const request = await playwright.request.newContext({ baseURL: url, storageState: await sessionOf("administrator") });
  await request.put("/api/sharing", { data: { enabled: false, embed_origins: [] } });
  await request.dispose();
});

test.describe("as an administrator", () => {
  test.use({ role: "administrator" });

  test("public links are off until they are allowed in the settings", async ({ page, library, browserErrors }) => {
    browserErrors.expect(/status of 422/);
    const { dashboard } = await sales(library);
    await page.goto(`/dashboards/${dashboard.id}`);
    await page.getByRole("button", { name: "Share" }).click();
    await expect(page.getByText("Public links are turned off.")).toBeVisible();
    await expect(page.getByRole("button", { name: "Make public link" })).toHaveCount(0);

    await page.getByRole("dialog").getByRole("link", { name: "settings" }).click();
    const settings = page.getByRole("region", { name: "Public links" });
    await settings.getByLabel("Allow public links").check();
    await settings.getByLabel("Sites that may show them in a frame").fill("https://intranet.example.com/path");
    await settings.getByRole("button", { name: "Save" }).click();
    await expect(settings.getByText("Each site must be an address")).toBeVisible();
    await settings.getByLabel("Sites that may show them in a frame").fill("https://intranet.example.com");
    await settings.getByRole("button", { name: "Save" }).click();
    await expect(page.getByRole("status").getByText("Saved. Public links are allowed.")).toBeVisible();
    await settings.scrollIntoViewIfNeeded();
    await screenshot(page, "sharing-settings");
  });
});

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("someone without an account sees a shared dashboard until the link is withdrawn", async ({ page, browser, library, browserErrors }) => {
    browserErrors.expect(/status of 404/);
    await library.send("PUT", "/api/sharing", { enabled: true, embed_origins: ["https://intranet.example.com"] });
    const { dashboard } = await sales(library);
    await page.goto(`/dashboards/${dashboard.id}`);
    await page.getByRole("button", { name: "Share" }).click();
    const dialog = page.getByRole("dialog");
    await screenshot(page, "sharing-dialog-new");
    await dialog.getByRole("button", { name: "Make public link" }).click();
    const address = await dialog.getByLabel("Public link", { exact: true }).inputValue();
    expect(address).toMatch(/\/shared#[\w-]{43}$/);
    await expect(dialog.getByLabel("Code for another site")).toHaveValue(/<iframe src=/);
    await screenshot(page, "sharing-dialog-link");
    // It is not shown again, so a click outside asks first.
    await page.mouse.click(5, 5);
    await page.getByRole("alertdialog", { name: "Close this?" }).getByRole("button", { name: "Cancel" }).click();
    await expect(dialog.getByLabel("Public link", { exact: true })).toHaveValue(address);
    const token = address.split("#")[1] ?? "";

    const context = await stranger(browser);
    const visitor = await context.newPage();
    const sent: Promise<{ url: string; referer: string | undefined; cookie: string | undefined }>[] = [];
    visitor.on("request", (request) => {
      // Only this has the cookies too.
      sent.push(request.allHeaders().then(({ referer, cookie }) => ({ url: request.url().replace(/#.*/, ""), referer, cookie })));
    });
    await visitor.goto(address);
    await expect(visitor.getByRole("heading", { name: dashboard.name })).toBeVisible();
    await expect(card(visitor, "Revenue by month").getByRole("img")).toBeVisible();
    await expect(card(visitor, "Customers by country").getByRole("gridcell").first()).toBeVisible();
    await expect(visitor.getByRole("navigation")).toHaveCount(0);
    await expect(visitor.getByRole("link")).toHaveCount(0);
    await screenshot(visitor, "shared");
    await expectAccessible(visitor, async () => { await expect(card(visitor, "Revenue by month").getByRole("img")).toBeVisible(); });
    // The token is in no address that a server or a proxy writes down, and the app stays away.
    const requests = await Promise.all(sent);
    expect(requests.length).toBeGreaterThan(5);
    expect(requests.filter(({ url: requested, referer, cookie }) => requested.includes(token) || (referer ?? "") !== "" || cookie !== undefined)).toEqual([]);
    expect(requests.filter(({ url: requested }) => /CodeEditor|DashboardEditor|DashboardPage|BuilderQuestion|\/assets\/index/.test(requested))).toEqual([]);

    await visitor.getByLabel(/^Country/).fill("IT");
    await visitor.getByRole("button", { name: "Apply" }).click();
    await expect(card(visitor, "Customers by country").getByRole("gridcell", { name: "IT", exact: true })).toBeVisible();
    await expect(visitor).toHaveURL(new RegExp(`/shared#${token}\\?country=IT$`));
    await visitor.setViewportSize({ width: 390, height: 844 });
    await screenshot(visitor, "shared-phone");
    expect(await visitor.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);

    await page.getByRole("dialog").getByRole("button", { name: /^Withdraw the link/ }).click();
    await page.getByRole("button", { name: "Withdraw link" }).click();
    await expect(page.getByText("The link does not work any more.").first()).toBeVisible();
    await visitor.reload();
    await expect(visitor.getByRole("heading", { name: "This link does not work" })).toBeVisible();
    await screenshot(visitor, "shared-gone");
    await context.close();
  });

  test("visitors see a table with its settings, without what is hidden and without links into Plotgres", async ({ browser, library }) => {
    await library.send("PUT", "/api/sharing", { enabled: true });
    const { connection, dashboard: target } = await sales(library);
    const column = (name: string, changes: object = {}) => ({ column: name, ...changes });
    const question = await library.question(connection, "select id, name, email, country, id * 100.5 as total from customers order by id limit 10", {
      visualization: { type: "table", columns: [
        column("total", { label: "Total", number_prefix: "€", decimals: 2, colors: [{ operator: "less", value: "500", color: "red" }] }),
        column("name", { link: { kind: "url", url: "https://crm.example/customers/{{id}}" } }),
        column("country", { link: { kind: "dashboard", dashboard_id: target.id, filters: [{ filter_id: target.filters[0]?.id, column: "country" }] } }),
        column("email", { hidden: true }),
        column("id", { hidden: true }),
      ] },
    });
    const dashboard = await library.dashboard([{ question, title: "Customers", width: 12, height: 6 }], { name: unique("Customers") });
    const { token } = await library.send<{ token: string }>("POST", `/api/dashboards/${dashboard.id}/share-links`, {});
    const context = await stranger(browser);
    const visitor = await context.newPage();
    await visitor.goto(`/shared#${token}`);
    await expect(visitor.getByRole("gridcell", { name: "€100.50" })).toBeVisible();
    await expect(visitor.getByRole("columnheader", { name: /^(Total|name|country)/ })).toHaveCount(3);
    await expect(visitor.getByRole("columnheader", { name: /^(id|email)/ })).toHaveCount(0);
    const links = visitor.getByRole("gridcell").getByRole("link");
    await expect(links).toHaveCount(10);
    await expect(links.first()).toHaveAttribute("href", "https://crm.example/customers/1");
    // What the page got, which tests of the server look at more closely.
    const headers = { "Plotgres-Link": token };
    const shown = await context.request.get("/api/public/dashboard", { headers });
    const { version, cards } = (await shown.json()) as { version: number; cards: { key: string }[] };
    const rows = await context.request.post(`/api/public/cards/${cards[0]?.key ?? ""}/run`, { headers, data: { version, filters: {} } });
    const all = `${await shown.text()}\n${await rows.text()}`;
    expect(all).toContain("€");
    expect(all).not.toContain(target.id);
    expect(all).not.toContain("@");
    await screenshot(visitor, "table-shared");
    await context.close();
  });

  test("a public link stops while its dashboard is private or in the archive, and works again afterwards", async ({ page, browser, library, browserErrors }) => {
    browserErrors.expect(/status of 404/);
    await library.send("PUT", "/api/sharing", { enabled: true });
    const { dashboard } = await sales(library);
    await page.goto(`/dashboards/${dashboard.id}`);
    await page.getByRole("button", { name: "Share" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Make public link" }).click();
    const address = await page.getByLabel("Public link", { exact: true }).inputValue();
    const context = await stranger(browser);
    const visitor = await context.newPage();
    const works = visitor.getByRole("heading", { name: dashboard.name });
    const gone = visitor.getByRole("heading", { name: "This link does not work" });
    await visitor.goto(address);
    await expect(works).toBeVisible();

    await page.getByRole("dialog").getByRole("button", { name: "Close" }).click();
    await page.getByRole("button", { name: "More for this dashboard" }).click();
    await page.getByRole("menuitem", { name: "Delete" }).click();
    await expect(page.getByRole("alertdialog")).toContainText("Its public links stop at once");
    await screenshot(page, "archive-public-dashboard");
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete dashboard" }).click();
    await expect(page.getByRole("status").getByText(`${dashboard.name} is in the archive now.`)).toBeVisible();
    await visitor.reload();
    await expect(gone).toBeVisible();

    const item = { items: [{ kind: "dashboard", id: dashboard.id }] };
    await library.send("POST", "/api/library/restore", item);
    await visitor.reload();
    await expect(works).toBeVisible();

    await library.send("POST", "/api/library/move", { ...item, folder_id: "personal" });
    await visitor.reload();
    await expect(gone).toBeVisible();
    await library.send("POST", "/api/library/move", { ...item, folder_id: "00000000-0000-4000-8000-000000000001" });
    await visitor.reload();
    await expect(works).toBeVisible();
    await context.close();
  });
});

test("another site shows a dashboard only if it is listed", async ({ page, library, browserErrors }) => {
  browserErrors.expect(/frame-ancestors/);
  browserErrors.expect(/Content security policy: frame-ancestors/);
  const { dashboard } = await sales(library);
  await library.send("PUT", "/api/sharing", { enabled: true });
  const { token } = await library.send<{ token: string }>("POST", `/api/dashboards/${dashboard.id}/share-links`, {});
  let content = "";
  const [listed, unlisted] = [await otherSite(() => content), await otherSite(() => content)];
  await library.send("PUT", "/api/sharing", { embed_origins: [listed.origin] });

  // The code of the dialog, in the listed site.
  const code = (path: string) => `<iframe src="${url}${path}#${token}" title="Sales" width="100%" height="200" style="border: 0"></iframe>
    <script>
      messages = [];
      addEventListener("message", ({ origin, source, data }) => {
        messages.push({ origin, data });
        if (origin !== "${url}" || data?.type !== "plotgres:height") return;
        for (const frame of document.querySelectorAll("iframe")) {
          if (frame.contentWindow === source) frame.style.height = \`\${data.height}px\`;
        }
      });
    </script>`;
  content = code("/embed?theme=dark");
  // Someone who is signed in at this browser sees the same, and their session is not used.
  await signIn(page.context().request, accounts.viewer);
  const sent: Promise<Record<string, string>>[] = [];
  page.on("request", (request) => {
    if (request.url().includes("/api/public/")) {
      sent.push(request.allHeaders());
    }
  });
  await page.goto(listed.origin);
  const frame = page.frameLocator("iframe");
  await expect(card(frame, "Customers by country").getByRole("gridcell").first()).toBeVisible();
  await expect(card(frame, "Revenue by month").getByRole("img")).toBeVisible();
  expect(await inFrame(page, () => getComputedStyle(document.documentElement).colorScheme)).toBe("dark");
  await expect(frame.getByRole("navigation")).toHaveCount(0);
  const heights = () => page.evaluate(() => (window as unknown as { messages: { origin: string; data: { type: string; height: number } }[] }).messages);
  await expect.poll(async () => (await heights()).at(-1)?.data.height ?? 0).toBeGreaterThan(700);
  const last = (await heights()).at(-1);
  expect(last).toEqual({ origin: url, data: { type: "plotgres:height", height: last?.data.height } });
  const box = await page.getByTitle("Sales").boundingBox();
  expect(Math.round(box?.height ?? 0)).toBe(last?.data.height);
  // Nothing in it scrolls, and it gets smaller again.
  expect(await inFrame(page, () => document.documentElement.scrollHeight - document.documentElement.clientHeight)).toBe(0);
  await screenshot(page, "embedded-dark");
  const headers = await Promise.all(sent);
  expect(headers.map((each) => each["plotgres-link"])).toContain(token);
  expect(headers.filter(({ cookie }) => cookie !== undefined)).toEqual([]);
  await page.setViewportSize({ width: 390, height: 844 });
  await expect.poll(async () => (await heights()).at(-1)?.data.height ?? 0).not.toBe(last?.data.height);
  await page.setViewportSize({ width: 1280, height: 720 });
  await expect.poll(async () => (await heights()).at(-1)?.data.height ?? 0).toBe(last?.data.height);

  const isBlocked = async (origin: string) => {
    await page.goto(origin);
    // Chrome puts a page of its own in the place of one that may not be there.
    await expect.poll(() => page.frames()[1]?.url()).toBe("chrome-error://chromewebdata/");
  };
  await isBlocked(unlisted.origin);
  for (const path of ["/shared", "/", "/dashboards", `/dashboards/${dashboard.id}`]) {
    content = code(path);
    await isBlocked(listed.origin);
  }
  // Taken from the list, it is blocked at once.
  content = code("/embed");
  await library.send("PUT", "/api/sharing", { embed_origins: [] });
  await isBlocked(listed.origin);
  await Promise.all([listed.close(), unlisted.close()]);
});

test("one card of a dashboard is shown alone, in light colours", async ({ page, library }) => {
  const { dashboard } = await sales(library);
  let content = "";
  const site = await otherSite(() => content);
  await library.send("PUT", "/api/sharing", { enabled: true, embed_origins: [site.origin] });
  const { token } = await library.send<{ token: string }>("POST", `/api/dashboards/${dashboard.id}/share-links`, { card_id: dashboard.cards[0]?.id });
  content = `<iframe src="${url}/embed?theme=light#${token}" title="Revenue" width="100%" height="450" style="border: 0"></iframe>`;
  await page.emulateMedia({ colorScheme: "dark" });
  await page.goto(site.origin);
  const frame = page.frameLocator("iframe");
  await expect(frame.getByRole("region")).toHaveCount(1);
  await expect(card(frame, "Revenue by month").getByRole("img")).toBeVisible();
  await expect(frame.getByText("Only paid orders count.")).toHaveCount(0);
  expect(await inFrame(page, () => getComputedStyle(document.documentElement).colorScheme)).toBe("light");
  await screenshot(page, "embedded-card");
  await site.close();
});
