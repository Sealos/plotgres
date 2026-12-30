import { spawn } from "node:child_process";
import { mkdtemp, readFile, rm, writeFile } from "node:fs/promises";
import { createServer } from "node:http";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";

import type { Browser, Page } from "@playwright/test";

import { expectAccessible } from "../accessibility.ts";
import { accounts, url } from "../environment.ts";
import { expect, screenshot, signedOut, signIn, test } from "../fixtures.ts";
import { chart, type Library, unique } from "../library.ts";
import { squeezed } from "../pdf.ts";
import { elsewhere } from "../people.ts";
import { allText, savedPdf, timesPrinted, watchPrinting } from "../printing.ts";

/** A page of another website, with this content. */
async function otherSite(content: () => string) {
  const server = createServer((_, response) => {
    response.setHeader("Content-Type", "text/html; charset=utf-8");
    response.end(
      `<!doctype html><title>Intranet</title><body style="margin: 20px; font-family: sans-serif"><h1>Our intranet</h1>${content()}</body>`,
    );
  });
  await new Promise<void>((resolve) => {
    server.listen(0, "127.0.0.1", resolve);
  });
  const origin = `http://127.0.0.1:${String((server.address() as AddressInfo).port)}`;
  return {
    origin,
    close: () =>
      new Promise((resolve) => {
        server.close(resolve);
        server.closeAllConnections();
      }),
  };
}

/** What an editor made to share: a chart, a table and a text, with a filter. */
async function sales(library: Library) {
  const connection = await library.connection();
  const months = await library.question(
    connection,
    "select month, sum(revenue) as revenue from monthly_sales group by month order by month limit 12",
    {
      name: "Revenue by month",
      visualization: {
        ...chart("line", "month", "revenue").visualization,
        goals: [{ label: "Target", value: 100_000 }],
      },
    },
  );
  const cities = await library.question(
    connection,
    "select country, count(*) as customers from customers where country = coalesce({{country}}, country) group by 1 order by 2 desc, 1 limit 5",
    {
      name: "Customers by country",
      parameters: [{ name: "country", label: "", type: "text", default_value: null, required: false }],
    },
  );
  const dashboard = await library.dashboard(
    [
      { question: months, width: 8, height: 6 },
      { body: "Only paid orders count.", title: "About these numbers", x: 8, width: 4, height: 6 },
      { question: cities, y: 6, width: 12, height: 5, mappings: [{ parameter: "country", filter: "country" }] },
    ],
    {
      name: unique("Sales"),
      description: "For our partners",
      filters: [{ name: "country", label: "Country", type: "text", default_value: null }],
    },
  );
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

const stranger = (browser: Browser) =>
  browser.newContext({ baseURL: url, storageState: signedOut, locale: "en-US", timezoneId: "UTC" });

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
    await expect(page.getByRole("button", { name: "Create public link" })).toHaveCount(0);

    await page
      .getByRole("region", { name: "Anyone with a public link" })
      .getByRole("link", { name: "settings" })
      .click();
    const settings = page.getByRole("region", { name: "Public links" });
    await settings.getByLabel("Allow public links").check();
    await settings.getByLabel("Sites that may show dashboards in a frame").fill("https://intranet.example.com/path");
    await settings.getByRole("button", { name: "Save" }).click();
    await expect(settings.getByText("Each site must be an address")).toBeVisible();
    await settings.getByLabel("Sites that may show dashboards in a frame").fill("https://intranet.example.com");
    await settings.getByRole("button", { name: "Save" }).click();
    await expect(page.getByRole("status").getByText("Saved. Public links are allowed.")).toBeVisible();
    await settings.scrollIntoViewIfNeeded();
    await screenshot(page, "sharing-settings");
  });
});

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("visitors and other sites get funnels, gauges, boxes, regions, treemaps and sunbursts, and no other columns", async ({
    page,
    library,
  }) => {
    let frame = "";
    const site = await otherSite(() => frame);
    try {
      await library.send("PUT", "/api/sharing", { enabled: true, embed_origins: [site.origin] });
      const connection = await library.connection();
      const question = (sql: string, visualization: object) =>
        library.question(connection, sql, { name: unique("Kind"), visualization });
      const dashboard = await library.dashboard(
        [
          {
            title: "Steps",
            question: await question(
              "select 'Visited' as step, 200 as people, 'secret' as note union all select 'Paid', 50, 'secret' order by 2 desc",
              chart("funnel", "step", "people").visualization,
            ),
            width: 6,
            height: 4,
          },
          {
            title: "Score",
            question: await question("select 72 as score, 'secret' as note", {
              type: "gauge",
              series: [{ column: "score", label: "" }],
              y_max: 100,
              ranges: [{ from: 50, label: "Good", color: "green" }],
            }),
            x: 6,
            width: 6,
            height: 4,
          },
          {
            title: "Totals",
            question: await question(
              "select 'Rome' as shop, 'secret' as note, 1 as low, 2 as q1, 3 as median, 4 as q3, 5 as high, array[9] as outliers, 1 as outlier_count, 70 as value_count",
              { type: "boxplot", x_column: "shop", series: [] },
            ),
            y: 4,
            width: 6,
            height: 5,
          },
          {
            title: "Where",
            question: await question(
              "select 'IT' as country, 5 as orders, 'secret' as note",
              chart("regions", "country", "orders").visualization,
            ),
            x: 6,
            y: 4,
            width: 6,
            height: 5,
          },
          {
            title: "Areas",
            question: await question("select 'North' as region, 'Hats' as product, 5 as orders, 'secret' as note", {
              ...chart("treemap", "region", "orders").visualization,
              group_column: "product",
            }),
            y: 9,
            width: 6,
            height: 5,
          },
          {
            title: "Rings",
            question: await question(
              "select 'North' as region, 'Hats' as product, 'Web' as channel, 5 as orders, 'secret' as note",
              {
                ...chart("sunburst", "region", "orders").visualization,
                group_column: "product",
                level_columns: ["channel"],
              },
            ),
            x: 6,
            y: 9,
            width: 6,
            height: 5,
          },
        ],
        { name: unique("Kinds") },
      );
      await page.goto(`/dashboards/${dashboard.id}`);
      await page.getByRole("button", { name: "Share" }).click();
      await page.getByRole("dialog").getByRole("button", { name: "Create public link" }).click();
      const address = await page.getByRole("dialog").getByLabel("Public link", { exact: true }).inputValue();
      frame = `<iframe src="${address.replace("/shared#", "/embed#")}" title="Kinds" style="width: 100%; height: 900px"></iframe>`;
      await page.goto(site.origin);
      const inside = page.frameLocator("iframe");
      await expect(card(inside, "Steps").getByText("25% of the first step")).toBeVisible();
      await expect(card(inside, "Score").getByText("Good: 50 to 100").first()).toBeVisible();
      await expect(
        card(inside, "Totals").getByText("Half from 2 to 4, whiskers from 1 to 5, 1 outlier, 70 values"),
      ).toBeVisible();
      await expect(card(inside, "Where").getByRole("application", { name: /1 place/ })).toBeVisible();
      await expect(card(inside, "Areas").getByText("Hats")).toBeVisible();
      await expect(
        card(inside, "Rings").getByRole("img", {
          name: "Sunburst of orders by region, product and channel, 5 in total: North 5 (100%).",
        }),
      ).toBeVisible();
      await screenshot(page, "shared-kinds");
      const headers = { "Plotgres-Link": address.split("#")[1] ?? "" };
      const { version, cards } = (await (await page.request.get("/api/public/dashboard", { headers })).json()) as {
        version: number;
        cards: { key: string }[];
      };
      expect(cards).toHaveLength(6);
      for (const { key } of cards) {
        const rows = await (
          await page.request.post(`/api/public/cards/${key}/run`, { headers, data: { version, filters: {} } })
        ).text();
        expect(rows).toContain("row_count");
        expect(rows).not.toMatch(/secret|note/);
      }
    } finally {
      await site.close();
    }
  });

  test("someone without an account sees a shared dashboard until the link is revoked", async ({
    page,
    browser,
    library,
    browserErrors,
  }) => {
    browserErrors.expect(/status of 404/);
    await library.send("PUT", "/api/sharing", { enabled: true, embed_origins: ["https://intranet.example.com"] });
    const { dashboard } = await sales(library);
    await page.goto(`/dashboards/${dashboard.id}`);
    await page.getByRole("button", { name: "Share" }).click();
    const dialog = page.getByRole("dialog");
    await screenshot(page, "sharing-dialog-new");
    await dialog.getByRole("button", { name: "Create public link" }).click();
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
      sent.push(
        request
          .allHeaders()
          .then(({ referer, cookie }) => ({ url: request.url().replace(/#.*/, ""), referer, cookie })),
      );
    });
    await visitor.goto(address);
    await expect(visitor.getByRole("heading", { name: dashboard.name })).toBeVisible();
    await expect(card(visitor, "Revenue by month").getByRole("img", { name: /Target: 100,000/ })).toBeVisible();
    await expect(card(visitor, "Customers by country").getByRole("gridcell").first()).toBeVisible();
    await expect(visitor.getByRole("navigation")).toHaveCount(0);
    await expect(visitor.getByRole("link")).toHaveCount(0);
    await screenshot(visitor, "shared");
    await expectAccessible(visitor, async () => {
      await expect(card(visitor, "Revenue by month").getByRole("img")).toBeVisible();
    });
    // The token is in no address that a server or a proxy writes down, and the app stays away.
    const requests = await Promise.all(sent);
    expect(requests.length).toBeGreaterThan(5);
    expect(
      requests.filter(
        ({ url: requested, referer, cookie }) =>
          requested.includes(token) || (referer ?? "") !== "" || cookie !== undefined,
      ),
    ).toEqual([]);
    expect(
      requests.filter(({ url: requested }) =>
        /CodeEditor|DashboardEditor|DashboardPage|BuilderQuestion|\/assets\/index/.test(requested),
      ),
    ).toEqual([]);

    await visitor.getByLabel(/^Country/).fill("IT");
    await visitor.getByRole("button", { name: "Apply" }).click();
    await expect(
      card(visitor, "Customers by country").getByRole("gridcell", { name: "IT", exact: true }),
    ).toBeVisible();
    await expect(visitor).toHaveURL(new RegExp(`/shared#${token}\\?country=IT$`));
    await visitor.setViewportSize({ width: 390, height: 844 });
    await screenshot(visitor, "shared-phone");
    expect(await visitor.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);

    await page
      .getByRole("dialog")
      .getByRole("button", { name: /^Revoke the link/ })
      .click();
    await page.getByRole("button", { name: "Revoke link" }).click();
    await expect(page.getByText("The link does not work any more.").first()).toBeVisible();
    await visitor.reload();
    await expect(visitor.getByRole("heading", { name: "This link does not work" })).toBeVisible();
    await screenshot(visitor, "shared-gone");
    await context.close();
  });

  test("visitors see only the events that somebody read and chose", async ({ page, browser, library }) => {
    await library.send("PUT", "/api/sharing", { enabled: true, embed_origins: [] });
    const { dashboard } = await sales(library);
    const folder = await library.send<{ id: string }>("POST", "/api/folders", { name: unique("Partners") });
    await library.send("POST", "/api/library/move", {
      items: [{ kind: "dashboard", id: dashboard.id }],
      folder_id: folder.id,
    });
    const [launch, later] = [unique("New shop"), unique("Later")];
    await library.send("POST", "/api/events", {
      name: launch,
      day: "2024-10-10",
      description: "With a new checkout",
      folder_id: folder.id,
    });
    await page.goto(`/dashboards/${dashboard.id}`);
    await page.getByRole("button", { name: "Share" }).click();
    const dialog = page.getByRole("dialog");
    const make = async () => {
      await dialog.getByRole("button", { name: "Create public link" }).click();
      const address = await dialog.getByLabel("Public link", { exact: true }).inputValue();
      await dialog.getByRole("button", { name: "Create another link" }).click();
      return address;
    };
    const plain = await make();
    await dialog.getByLabel("Visitors may see events").check();
    await expect(dialog.getByRole("list", { name: "Events that visitors see" })).toContainText(
      `${launch}, With a new checkout`,
    );
    await screenshot(page, "events-sharing");
    const chosen = await make();
    await library.send("POST", "/api/events", { name: later, day: "2024-11-10", folder_id: folder.id });

    const context = await stranger(browser);
    const visitor = await context.newPage();
    await watchPrinting(visitor);
    const printed = async () => {
      await visitor.getByRole("button", { name: "Print or save as PDF" }).click();
      await expect.poll(() => timesPrinted(visitor)).toBe(1);
      return allText(await savedPdf(visitor));
    };
    await visitor.goto(plain);
    await expect(card(visitor, "Revenue by month").getByRole("img")).toBeVisible();
    await expect(visitor.getByRole("toolbar", { name: "Events" })).toHaveCount(0);
    const without = await printed();
    expect(without).toContain(squeezed("Revenue by month"));
    expect(without).toContain(squeezed("Only paid orders count."));
    expect(without).not.toContain(squeezed(launch));
    await visitor.goto("about:blank");
    await visitor.goto(chosen);
    await expect(visitor.getByRole("toolbar", { name: "Events" }).getByRole("button")).toHaveCount(1);
    await expect(visitor.getByRole("toolbar", { name: "Events" }).getByRole("button")).toHaveAccessibleName(
      `Oct 10, 2024: ${launch}, With a new checkout`,
    );
    const text = await printed();
    expect(text).toContain(squeezed(`Oct 10, 2024: ${launch}, With a new checkout`));
    expect(text).not.toContain(squeezed(later));
    await expectAccessible(visitor, async () => {
      await expect(visitor.getByRole("toolbar", { name: "Events" })).toBeVisible();
    });
    await context.close();
  });

  test("a filter that takes only the values of its list keeps its default unless the link shows the list", async ({
    page,
    browser,
    library,
  }) => {
    await library.send("PUT", "/api/sharing", { enabled: true });
    const connection = await library.connection({ default_access: "sql" });
    const cities = await library.question(
      connection,
      "select country, count(*) as customers from customers where country = {{country}} group by 1",
      {
        name: "Customers",
        parameters: [{ name: "country", label: "", type: "text", default_value: null, required: true }],
      },
    );
    const dashboard = await library.dashboard(
      [{ question: cities, width: 12, mappings: [{ parameter: "country", filter: "country" }] }],
      {
        name: unique("Customers"),
        filters: [
          {
            name: "country",
            label: "Country",
            type: "text",
            default_value: "IT",
            choices: {
              from: "column",
              only: true,
              connection_id: connection.id,
              schema: "public",
              table: "customers",
              value_column: "country",
            },
          },
        ],
      },
    );
    await page.goto(`/dashboards/${dashboard.id}`);
    await page.getByRole("button", { name: "Share" }).click();
    const dialog = page.getByRole("dialog");
    await expect(dialog.getByText("Visitors cannot change this filter: Country.")).toBeVisible();
    await screenshot(page, "sharing-dialog-strict-list");
    const share = async () => {
      await dialog.getByRole("button", { name: "Create public link" }).click();
      return dialog.getByLabel("Public link", { exact: true }).inputValue();
    };
    const context = await stranger(browser);
    const visitor = await context.newPage();
    // A value in the address is as good as none.
    await visitor.goto(`${await share()}?country=FR`);
    await expect(visitor.getByRole("region", { name: "Fixed filters" })).toContainText("Country");
    await expect(card(visitor, "Customers").getByRole("gridcell", { name: "IT", exact: true })).toBeVisible();
    await expect(visitor.getByRole("button", { name: "Apply" })).toHaveCount(0);
    await screenshot(visitor, "shared-fixed-filter");
    await expectAccessible(visitor, async () => {
      await expect(card(visitor, "Customers").getByRole("gridcell", { name: "IT", exact: true })).toBeVisible();
    });

    await dialog.getByRole("button", { name: "Create another link" }).click();
    await dialog.getByLabel("Visitors may see the lists of the filters").check();
    const open = await context.newPage();
    await open.goto(`${await share()}?country=FR`);
    await expect(card(open, "Customers").getByRole("gridcell", { name: "FR", exact: true })).toBeVisible();
    await expect(open.getByRole("button", { name: "Apply" })).toBeVisible();
    await context.close();
  });

  test("a key figure says that there are others, and not how many or from when it is", async ({
    page,
    library,
    browser,
  }) => {
    const connection = await library.connection({ default_access: "sql" });
    const monthly = (order: string) =>
      `select date_trunc('month', ordered_at)::date as month, count(*) as orders from orders group by 1 order by 1 ${order}`;
    const kpi = { visualization: { type: "kpi", series: [{ column: "orders", label: "" }] } };
    const dashboard = await library.dashboard(
      [
        {
          question: await library.question(connection, monthly("asc"), { name: unique("Oldest"), ...kpi }),
          title: "Oldest first",
          width: 3,
          height: 2,
        },
        {
          question: await library.question(connection, monthly("desc"), { name: unique("Newest"), ...kpi }),
          title: "Newest first",
          x: 3,
          width: 3,
          height: 2,
        },
      ],
      { name: unique("Key figures") },
    );
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(card(page, "Oldest first").getByText("Jul 2024, the oldest of 24 months")).toBeVisible();

    await library.send("PUT", "/api/sharing", { enabled: true });
    const { token } = await library.send<{ token: string }>("POST", `/api/dashboards/${dashboard.id}/share-links`, {});
    await using somebody = await elsewhere(browser);
    await somebody.page.goto(`/shared#${token}`);
    await expect(card(somebody.page, "Oldest first").getByText("The oldest of several values")).toBeInViewport({
      ratio: 1,
    });
    await expect(
      card(somebody.page, "Newest first")
        .getByRole("paragraph")
        .filter({ hasText: /^[\d,]+$/ }),
    ).toBeVisible();
    await expect(card(somebody.page, "Newest first").getByText(/several|latest/)).toHaveCount(0);
    await expect(somebody.page.getByText(/2024|2026|24 months/)).toHaveCount(0);
    // Not only is nothing more on the page: nothing more is sent.
    const headers = { "Plotgres-Link": token };
    const shown = (await (await somebody.page.request.get("/api/public/dashboard", { headers })).json()) as {
      version: number;
      cards: { key: string; title: string }[];
    };
    const last = await Promise.all(
      ["Oldest first", "Newest first"].map(async (title) => {
        const key = shown.cards.find((each) => each.title === title)?.key ?? "";
        const answer = await (
          await somebody.page.request.post(`/api/public/cards/${key}/run`, {
            headers,
            data: { version: shown.version, filters: {} },
          })
        ).text();
        return JSON.parse(answer.trim().split("\n").at(-1) ?? "") as unknown;
      }),
    );
    expect(last).toEqual([
      { row_count: 1, truncated: false, first_row: { place: "oldest" } },
      { row_count: 1, truncated: false },
    ]);
    await screenshot(somebody.page, "shared-key-figures");
  });

  test("a click filters the page of a visitor, and does nothing else there", async ({ browser, library }) => {
    const connection = await library.connection({ default_access: "explore" });
    const lands = await library.question(
      connection,
      "select country, count(*) as customers from customers where true [[ and country = {{land}} ]] group by 1 order by 2 desc limit 5",
      {
        name: "Customers by country",
        parameters: [{ name: "land", label: "Country", type: "text", default_value: null, required: false }],
        ...chart("bar", "country", "customers"),
      },
    );
    const kinds = await library.built(
      connection,
      {
        source: { alias: "orders", schema: "public", table: "orders" },
        columns: [{ alias: "orders", column: "status" }, { aggregate: "count" }],
      },
      { name: "Orders by status", ...chart("bar", "status", "count") },
    );
    const dashboard = await library.dashboard(
      [
        {
          question: lands,
          height: 5,
          mappings: [{ parameter: "land", filter: "land" }],
          click: { kind: "filter", values: [{ column: "country", filter: "land" }] },
        },
        { question: kinds, x: 6, height: 5 },
      ],
      { filters: [{ name: "land", label: "Country", type: "text", default_value: null }] },
    );
    await library.send("PUT", "/api/sharing", { enabled: true });
    const { token } = await library.send<{ token: string }>("POST", `/api/dashboards/${dashboard.id}/share-links`, {});
    await using somebody = await elsewhere(browser);
    const visitor = somebody.page;
    await visitor.goto(`/shared#${token}`);
    const card = visitor.getByRole("region", { name: "Customers by country" });
    await expect(visitor.getByRole("region", { name: "Orders by status" }).getByRole("listitem").first()).toBeVisible();
    await expect(
      visitor.getByRole("region", { name: "Orders by status" }).getByRole("button", { name: /\. / }),
    ).toHaveCount(0);
    await card.getByRole("button", { name: /^IT: .*\. Filter by this$/ }).focus();
    await visitor.keyboard.press("Enter");
    await expect(visitor).toHaveURL(new RegExp(`/shared#${token}\\?land=IT$`));
    await expect(card.getByRole("listitem")).toHaveCount(1);
    await expect(card.getByRole("button", { name: /^IT: .*\. Filter by this$/ })).toBeFocused();
    await expect(visitor.getByText("Filtered by IT. Select it again to remove the filter.")).toBeAttached();
    await expect(visitor.getByRole("menu")).toHaveCount(0);
    await screenshot(visitor, "shared-click");
  });

  test("tabs and formatted texts through a public link, which the owner of the dashboard revokes", async ({
    page,
    browser,
    library,
    browserErrors,
  }) => {
    browserErrors.expect(/status of 404/);
    await library.send("PUT", "/api/sharing", { enabled: true });
    const question = await library.question(await library.connection(), "select 7 as seven");
    // The administrator makes a link for the dashboard of the editor.
    const mine = (await (
      await page.request.post("/api/dashboards", {
        data: {
          name: unique("Tabs"),
          tabs: [{ name: "Numbers" }, { name: "About" }],
          cards: [
            {
              kind: "question",
              question_id: question.id,
              title: "Seven",
              tab: "Numbers",
              x: 0,
              y: 0,
              width: 6,
              height: 4,
            },
            {
              kind: "text",
              title: "",
              body: "# About\nSee **our** [handbook](https://example.com/handbook).\n\n- one\n- two",
              tab: "About",
              x: 0,
              y: 0,
              width: 6,
              height: 4,
            },
          ],
        },
      })
    ).json()) as { id: string; name: string };
    const { token } = await library.send<{ token: string }>("POST", `/api/dashboards/${mine.id}/share-links`, {});

    const context = await stranger(browser);
    const visitor = await context.newPage();
    await visitor.goto(`/shared#${token}`);
    await expect(card(visitor, "Seven").getByText("7", { exact: true })).toBeVisible();
    await visitor.getByRole("tab", { name: "Numbers" }).focus();
    await visitor.keyboard.press("ArrowRight");
    await expect(visitor.getByRole("heading", { name: "About" })).toBeVisible();
    const link = visitor.getByRole("link", { name: "handbook" });
    await expect(link).toHaveAttribute("rel", "noopener noreferrer");
    await screenshot(visitor, "shared-tabs");
    await visitor.reload();
    await expect(link).toBeVisible();
    await expectAccessible(visitor, async () => {
      await expect(link).toBeVisible();
    });

    await page.goto(`/dashboards/${mine.id}`);
    await page.getByRole("button", { name: "Share" }).click();
    await page
      .getByRole("dialog")
      .getByRole("button", { name: /^Revoke the link/ })
      .click();
    await expect(page.getByRole("alertdialog")).toContainText("made it.");
    await page.getByRole("button", { name: "Revoke link" }).click();
    await expect(page.getByText("The link does not work any more.").first()).toBeVisible();
    await visitor.reload();
    await expect(visitor.getByRole("heading", { name: "This link does not work" })).toBeVisible();
    await context.close();
  });

  test("visitors see a table with its settings, without what is hidden and without links into Plotgres", async ({
    browser,
    library,
  }) => {
    await library.send("PUT", "/api/sharing", { enabled: true });
    const { connection, dashboard: target } = await sales(library);
    const column = (name: string, changes: object = {}) => ({ column: name, ...changes });
    const question = await library.question(
      connection,
      "select id, name, email, country, id * 100.5 as total from customers order by id limit 10",
      {
        visualization: {
          type: "table",
          columns: [
            column("total", {
              label: "Total",
              number_prefix: "€",
              decimals: 2,
              colors: [{ operator: "less", value: "500", color: "red" }],
            }),
            column("name", { link: { kind: "url", url: "https://crm.example/customers/{{id}}" } }),
            column("country", {
              link: {
                kind: "dashboard",
                dashboard_id: target.id,
                filters: [{ filter_id: target.filters[0]?.id, column: "country" }],
              },
            }),
            column("email", { hidden: true }),
            column("id", { hidden: true }),
          ],
        },
      },
    );
    const dashboard = await library.dashboard([{ question, title: "Customers", width: 12, height: 6 }], {
      name: unique("Customers"),
    });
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
    const rows = await context.request.post(`/api/public/cards/${cards[0]?.key ?? ""}/run`, {
      headers,
      data: { version, filters: {} },
    });
    const all = `${await shown.text()}\n${await rows.text()}`;
    expect(all).toContain("€");
    expect(all).not.toContain(target.id);
    expect(all).not.toContain("@");
    await screenshot(visitor, "table-shared");
    await context.close();
  });

  test("a public link stops while its dashboard is private or in the archive, and works again afterwards", async ({
    page,
    browser,
    library,
    browserErrors,
  }) => {
    browserErrors.expect(/status of 404/);
    await library.send("PUT", "/api/sharing", { enabled: true });
    const { dashboard } = await sales(library);
    await page.goto(`/dashboards/${dashboard.id}`);
    await page.getByRole("button", { name: "Share" }).click();
    await page.getByRole("dialog").getByRole("button", { name: "Create public link" }).click();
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

/** A dashboard whose questions join tables and read a view, on a connection that editors can explore. */
async function joined(library: Library, more: readonly string[] = []) {
  await library.send("PUT", "/api/sharing", { enabled: true });
  // Links that other tests left count for every connection to this database.
  const { links } = await library.send<{ links: { id: string }[] }>("GET", "/api/share-links");
  await Promise.all(links.map(({ id }) => library.send("DELETE", `/api/share-links/${id}`)));
  const connection = await library.connection({ default_access: "sql" });
  const orders = await library.question(
    connection,
    "select o.id, c.name from orders o left join customers c on c.id = o.customer_id order by o.id limit 5",
    { name: "Newest orders" },
  );
  const months = await library.question(
    connection,
    "select month, sum(revenue) as revenue from monthly_sales group by month order by month limit 12",
    {
      name: "Revenue by month",
      visualization: {
        ...chart("line", "month", "revenue").visualization,
        goals: [{ label: "Target", value: 100_000 }],
      },
    },
  );
  const others = await Promise.all(more.map((sql) => library.question(connection, sql, { name: "Something else" })));
  const dashboard = await library.dashboard(
    [
      { question: orders, width: 6, height: 5 },
      { question: months, x: 6, width: 6, height: 5 },
      ...others.map((question, index) => ({ question, y: 5 + index * 4 })),
    ],
    { name: unique("Partners") },
  );
  return { connection, dashboard };
}

test.describe("with an editor who explores the database", () => {
  test.use({ role: "editor" });

  test("the tables of a public link are listed before it is made, and marked until it ends", async ({
    page,
    library,
  }) => {
    const { connection, dashboard } = await joined(library);
    const marked = (name: string) =>
      page.getByRole("treeitem", { name: new RegExp(`^${name}\\b.*, used by a public link`) });
    await page.goto(`/dashboards/${dashboard.id}`);
    await page.getByRole("button", { name: "Share" }).click();
    const dialog = page.getByRole("dialog");
    const tables = dialog.getByRole("list", { name: `Tables of ${connection.name}` });
    await expect(tables.getByText("customers", { exact: true })).toBeVisible();
    // What the materialized view was made of.
    await expect(tables.getByText("order_lines", { exact: true })).toBeVisible();
    await tables.scrollIntoViewIfNeeded();
    await screenshot(page, "public-tables-dialog");
    await dialog.getByLabel("Show", { exact: true }).selectOption({ label: "Only Newest orders" });
    await expect(tables.getByRole("listitem")).toHaveText(["customers", "orders"]);
    await dialog.getByRole("button", { name: "Create public link" }).click();
    await expect(dialog.getByLabel("Public link", { exact: true })).toBeVisible();

    await page.goto(`/questions/new?connection=${connection.id}`);
    await expect(marked("orders")).toBeVisible();
    await expect(marked("customers")).toBeVisible();
    await expect(page.getByRole("treeitem", { name: /^products/ })).not.toContainText("public link");
    await marked("orders").click();
    const places = page.getByRole("list", { name: "Public links that use this table" });
    await expect(places).toContainText(`Newest orders on ${dashboard.name}`);
    await screenshot(page, "public-tables-tree");
    await page.getByRole("button", { name: /^2 tables used by public links/ }).click();
    await expect(page.getByRole("treeitem", { name: /^products/ })).toHaveCount(0);
    await screenshot(page, "public-tables-filter");
    await page.getByRole("button", { name: /^2 tables used by public links/ }).click();
    // A schema that is closed keeps it, also with the keyboard.
    await page.getByRole("tree", { name: "Tables and columns" }).focus();
    await page.keyboard.press("Home");
    await page.keyboard.press("ArrowLeft");
    await expect(page.getByRole("treeitem", { name: /^public/ })).toContainText("has tables used by public links");
    await page.keyboard.press("ArrowRight");
    await marked("orders").click();
    await places.getByRole("link", { name: dashboard.name }).click();
    await expect(page).toHaveURL(new RegExp(`/dashboards/${dashboard.id}`));

    await page.goto(`/questions/build?connection=${connection.id}`);
    await expect(page.getByRole("option", { name: /^customers.*, used by a public link/ })).toBeVisible();
    await screenshot(page, "public-tables-builder");
    await page.getByRole("option", { name: /^customers/ }).click();
    await expect(
      page.getByRole("region", { name: "Question" }).getByText(", used by a public link").first(),
    ).toBeAttached();

    const { links } = await library.send<{ links: { id: string }[] }>(
      "GET",
      `/api/dashboards/${dashboard.id}/share-links`,
    );
    await library.send("DELETE", `/api/share-links/${links[0]?.id ?? ""}`);
    await page.goto(`/connections/${connection.id}`);
    await expect(page.getByRole("treeitem", { name: /^orders/ })).toBeVisible();
    await expect(page.getByRole("tree")).not.toContainText("public link");
  });

  test("the tables of the lists of filters are listed once visitors may see these, and then marked", async ({
    page,
    library,
  }) => {
    const { connection } = await joined(library);
    const question = await library.question(
      connection,
      "select id, status from orders [[ where status::text = {{status}} ]] limit 5",
      {
        name: "Orders",
        parameters: [{ name: "status", label: "", type: "text", default_value: null, required: false }],
      },
    );
    const dashboard = await library.dashboard([{ question, mappings: [{ parameter: "status", filter: "product" }] }], {
      name: unique("Partners"),
      filters: [
        {
          name: "product",
          label: "Product",
          type: "text",
          default_value: null,
          choices: {
            from: "column",
            connection_id: connection.id,
            schema: "public",
            table: "products",
            value_column: "name",
          },
        },
      ],
    });
    await page.goto(`/dashboards/${dashboard.id}`);
    await page.getByRole("button", { name: "Share" }).click();
    const dialog = page.getByRole("dialog");
    const tables = dialog.getByRole("list", { name: `Tables of ${connection.name}` }).getByRole("listitem");
    await expect(tables).toHaveText(["orders"]);
    await dialog.getByLabel("Visitors may see the lists of the filters").check();
    await expect(tables).toHaveText(["orders", "products"]);
    await screenshot(page, "public-tables-lists");
    await dialog.getByRole("button", { name: "Create public link" }).click();
    await expect(dialog.getByLabel("Public link", { exact: true })).toBeVisible();
    await page.goto(`/questions/new?connection=${connection.id}`);
    await page.getByRole("treeitem", { name: /^products\b.*, used by a public link/ }).click();
    await expect(page.getByRole("list", { name: "Public links that use this table" })).toHaveText(
      `The list of the filter “Product” on ${dashboard.name}`,
    );
  });

  test("the button of a line stays at its end", async ({ page, library }) => {
    const { connection, dashboard } = await joined(library);
    await library.send("POST", `/api/dashboards/${dashboard.id}/share-links`, {});
    // PostgreSQL has no estimate for a view, and the sample has only one that has.
    await page.route(`**/api/connections/${connection.id}/schema`, async (route) => {
      const response = await route.fetch();
      await route.fulfill({ response, body: (await response.text()).replaceAll(/"estimated_rows":\d+,/g, "") });
    });
    await page.goto(`/questions/new?connection=${connection.id}`);
    const row = page.getByRole("treeitem", { name: /^monthly_sales\b.*, used by a public link/ });
    await row.hover();
    const [line, button] = await Promise.all([row.boundingBox(), row.getByTitle("Insert the name").boundingBox()]);
    expect((line?.x ?? 0) + (line?.width ?? 0) - (button?.x ?? 0) - (button?.width ?? 0)).toBeLessThan(4);
  });

  test("tables have a question mark if Plotgres cannot tell, and the screen can be used by everyone", async ({
    page,
    library,
  }) => {
    const { connection, dashboard } = await joined(library, ["select count(*) from pg_stats"]);
    await library.send("POST", `/api/dashboards/${dashboard.id}/share-links`, {});
    await page.goto(`/connections/${connection.id}`);
    const products = page.getByRole("treeitem", { name: /^events/ });
    await expect(products).toContainText("may be used by a public link");
    await page.getByText("Public links may use other tables too").click();
    await expect(page.getByRole("list", { name: "What Plotgres cannot tell" })).toContainText(
      `Something else on ${dashboard.name} reads the statistics of PostgreSQL`,
    );
    await screenshot(page, "public-tables-unknown");
    await page.getByRole("treeitem", { name: /^orders/ }).click();
    await expectAccessible(page, async () => {
      await expect(page.getByRole("list", { name: "Public links that use this table" })).toBeVisible();
    });
    await page.setViewportSize({ width: 390, height: 844 });
    await screenshot(page, "public-tables-phone");
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
  });
});

test.describe("with the settings", () => {
  test.use({ role: "administrator" });

  test("an administrator sees the tables of each link", async ({ page, library }) => {
    const { connection, dashboard } = await joined(library);
    await library.send("POST", `/api/dashboards/${dashboard.id}/share-links`, {});
    await page.goto("/settings");
    const link = page
      .getByRole("region", { name: "Public links" })
      .getByRole("row")
      .filter({ hasText: dashboard.name });
    await link.getByText(/^Tables/).click();
    await expect(link.getByRole("list", { name: `Tables of ${connection.name}` })).toContainText("customers");
    await link.scrollIntoViewIfNeeded();
    await screenshot(page, "public-tables-settings");
    await expectAccessible(page, async () => {
      await expect(link.getByRole("list", { name: `Tables of ${connection.name}` })).toBeVisible();
    });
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
  const code = (
    path: string,
  ) => `<iframe src="${url}${path}#${token}" title="Sales" width="100%" height="200" style="border: 0"></iframe>
    <script>
      messages = [];
      addEventListener("message", ({ origin, source, data }) => {
        messages.push({ origin, data });
        if (origin !== "${new URL(url).origin}" || data?.type !== "plotgres:height") return;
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
  const heights = () =>
    page.evaluate(
      () => (window as unknown as { messages: { origin: string; data: { type: string; height: number } }[] }).messages,
    );
  await expect.poll(async () => (await heights()).at(-1)?.data.height ?? 0).toBeGreaterThan(700);
  const last = (await heights()).at(-1);
  expect(last).toEqual({ origin: new URL(url).origin, data: { type: "plotgres:height", height: last?.data.height } });
  const box = await page.getByTitle("Sales").boundingBox();
  expect(Math.round(box?.height ?? 0)).toBe(last?.data.height);
  // Nothing in it scrolls, and it gets smaller again.
  expect(await inFrame(page, () => document.documentElement.scrollHeight - document.documentElement.clientHeight)).toBe(
    0,
  );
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
  const { token } = await library.send<{ token: string }>("POST", `/api/dashboards/${dashboard.id}/share-links`, {
    card_id: dashboard.cards[0]?.id,
  });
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

test("visitors print what they see and nothing more, also inside of another site", async ({
  page,
  browser,
  library,
}) => {
  const connection = await library.connection({ name: unique("Private connection") });
  const secret = {
    column: "salary",
    label: "",
    hidden: true,
    width: null,
    number_style: "auto",
    decimals: null,
    number_prefix: "",
    number_suffix: "",
    date_style: "auto",
    colors: [],
    link: null,
  };
  const people = await library.question(
    connection,
    "select 'Person ' || n as person, 'Bari' as city, n * 1111 as salary from generate_series(1, 60) as n where 'Bari' = coalesce({{city}}, 'Bari')",
    {
      name: unique("Private question"),
      description: "Nobody outside may read this",
      visualization: { type: "table", columns: [secret] },
      parameters: [{ name: "city", label: "", type: "text", default_value: null, required: false }],
    },
  );
  const dashboard = await library.dashboard(
    [
      {
        question: people,
        title: "Our people",
        width: 12,
        height: 5,
        mappings: [{ parameter: "city", filter: "city" }],
      },
    ],
    { name: unique("Team"), filters: [{ name: "city", label: "City", type: "text", default_value: null }] },
  );
  let content = "";
  const site = await otherSite(() => content);
  await library.send("PUT", "/api/sharing", { enabled: true, embed_origins: [site.origin] });
  const { token } = await library.send<{ token: string }>("POST", `/api/dashboards/${dashboard.id}/share-links`, {});

  const context = await stranger(browser);
  const visitor = await context.newPage();
  await watchPrinting(visitor);
  await visitor.goto(`/shared#${token}`);
  await visitor.getByRole("textbox", { name: "City" }).fill("Bari");
  await visitor.getByRole("button", { name: "Apply" }).click();
  await expect(card(visitor, "Our people").getByRole("gridcell").first()).toBeVisible();
  await visitor.getByRole("heading", { level: 1 }).click();
  await visitor.keyboard.press("ControlOrMeta+p");
  await expect.poll(() => timesPrinted(visitor)).toBe(1);
  // With what the browser itself writes at the edges of the paper, such as the address.
  const text = allText(await savedPdf(visitor, { displayHeaderFooter: true }));
  for (const part of [
    dashboard.name,
    "City: Bari",
    "Our people",
    "Person 32",
    "Only the first 32 of 60 rows are here.",
  ]) {
    expect(text, part).toContain(squeezed(part));
  }
  for (const part of ["salary", "1111", "Private", "Nobody outside", token]) {
    expect(text, part).not.toContain(squeezed(part));
  }
  // The address is back, so the page can be loaded again.
  expect(visitor.url()).toContain(`#${token}?city=Bari`);
  await context.close();

  // The site gets no part of it: the frame prints itself.
  await watchPrinting(page);
  content = `<iframe src="${url}/embed#${token}" title="Team" width="100%" height="500" style="border: 0"></iframe>`;
  await page.goto(site.origin);
  const frame = page.frameLocator("iframe");
  await expect(card(frame, "Our people").getByRole("gridcell").first()).toBeVisible();
  await frame.getByRole("button", { name: "Print or save as PDF" }).click();
  await expect.poll(() => inFrame(page, () => (window as unknown as { printed: number }).printed)).toBe(1);
  expect(await timesPrinted(page)).toBe(0);
  const sheet = await inFrame(page, () => document.querySelector("[data-sheet-of-paper]")?.textContent ?? "");
  expect(sheet).toContain("Person 32");
  // The site has a heading of its own, and the frame does not show this name either.
  expect(sheet).not.toContain(dashboard.name);
  expect(await inFrame(page, () => document.title)).toBe("Dashboard");
  expect(sheet).not.toMatch(/salary|1111|Private|Nobody outside/);
  await site.close();
});

/** The first block of code in this language in the guide, as it stands there. */
async function exampleIn(guide: string, language: string): Promise<string> {
  const text = await readFile(new URL(`../../docs/${guide}`, import.meta.url), "utf8");
  const [, code] = new RegExp(`\`\`\`${language}\\n([\\s\\S]*?)\n\`\`\``).exec(text) ?? [];
  if (code === undefined) {
    throw new Error(`${guide} has no example in ${language}`);
  }
  return code;
}

/** Runs the site of the guide. Only its environment is ours. */
async function portal(settings: Readonly<Record<string, string>>) {
  const folder = await mkdtemp(join(tmpdir(), "plotgres-portal-"));
  await writeFile(join(folder, "portal.mjs"), await exampleIn("embedding.md", "js"));
  const free = await otherSite(() => "");
  await free.close();
  const process = spawn("node", [join(folder, "portal.mjs")], {
    env: { PATH: globalThis.process.env.PATH, PORT: new URL(free.origin).port, PLOTGRES_URL: url, ...settings },
    stdio: "inherit",
  });
  return {
    origin: `http://localhost:${new URL(free.origin).port}`,
    close: async () => {
      process.kill();
      await rm(folder, { recursive: true });
    },
  };
}

test.describe("inside of a site with signed tokens", () => {
  test.use({ role: "administrator" });

  test.afterAll(async ({ playwright, sessionOf }) => {
    const request = await playwright.request.newContext({
      baseURL: url,
      storageState: await sessionOf("administrator"),
    });
    await request.put("/api/embedding", { data: { enabled: false } });
    await request.dispose();
  });

  test("the site of the guide shows each customer their own rows", async ({
    page,
    browser,
    library,
    browserErrors,
  }) => {
    browserErrors.expect(/status of (?:401|404)|frame-ancestors|Framing/);
    const connection = await library.connection();
    const integer = (name: string) => ({ name, label: "", type: "integer", default_value: null, required: false });
    const text = (name: string) => ({ name, label: "", type: "text", default_value: null, required: false });
    const orders = await library.question(
      connection,
      "select 'Customer ' || customer_id as customer, status, count(*) as orders from orders where customer_id = {{customer}} [[ and status = {{status}} ]] group by 1, 2 order by 2",
      {
        name: "My orders",
        parameters: [integer("customer"), text("status")],
      },
    );
    const mappings = [
      { parameter: "customer", filter: "customer" },
      { parameter: "status", filter: "status" },
    ];
    const dashboard = await library.dashboard([{ question: orders, width: 12, height: 5, mappings }], {
      name: unique("Portal"),
      filters: [
        { name: "customer", label: "Customer", type: "integer", default_value: null },
        { name: "status", label: "Status", type: "text", default_value: null },
      ],
    });

    await page.goto("/settings#embedding");
    const settings = page.getByRole("region", { name: "Embedded dashboards" });
    await settings.getByLabel("Allow other sites to show dashboards with signed tokens").check();
    await settings.getByRole("button", { name: "Save" }).click();
    await expect(page.getByText("Saved. Other sites can show dashboards with a token.").first()).toBeVisible();
    await settings.getByRole("button", { name: "New key" }).click();
    const dialog = page.getByRole("dialog");
    const name = unique("Portal");
    await dialog.getByLabel("Name").fill(name);
    await dialog.getByRole("textbox", { name: "Your password in Plotgres" }).fill(accounts.administrator.password);
    await dialog.getByRole("button", { name: "Create key" }).click();
    const secret = await dialog.getByLabel("Secret").inputValue();
    const key = await dialog.getByLabel("Identifier").inputValue();
    expect(secret).toMatch(/^plotgres_embed_[\w-]{43}$/);
    await screenshot(page, "embedding-key");
    await dialog.getByRole("button", { name: "Done" }).click();

    await page.goto(`/dashboards/${dashboard.id}`);
    await page.getByRole("button", { name: "Share" }).click();
    const share = page.getByRole("dialog").getByRole("region", { name: "People who sign in at another site" });
    await share.getByLabel("Filter Customer").selectOption("signed");
    await share.getByLabel("Filter Status").selectOption("open");
    await share.scrollIntoViewIfNeeded();
    await screenshot(page, "embedding-choices");
    await share.getByRole("button", { name: "Allow other sites to show it" }).click();
    const embed = await share.getByLabel("Identifier for the token").inputValue();
    await share.scrollIntoViewIfNeeded();
    await screenshot(page, "embedding-dialog");
    await page.setViewportSize({ width: 390, height: 844 });
    await share.scrollIntoViewIfNeeded();
    await screenshot(page, "embedding-dialog-phone");
    await page.setViewportSize({ width: 1280, height: 720 });
    await expectAccessible(page, async () => {
      await expect(share.getByLabel("Identifier for the token")).toBeVisible();
    });

    const site = await portal({ EMBED_KEY_ID: key, EMBED_SECRET: secret, EMBED_ID: embed });
    try {
      await library.send("PUT", "/api/sharing", { enabled: false, embed_origins: [site.origin] });
      // Any address, also before somebody signed in.
      await expect(async () => {
        for (const path of ["//", "/%", "//[", "/?%", "/sign-in?as=toString"]) {
          expect((await fetch(`${site.origin}${path}`)).status).toBe(401);
        }
      }).toPass();
      const visit = async (customer: string) => {
        const context = await browser.newContext({ storageState: signedOut, locale: "en-US", timezoneId: "UTC" });
        const visitor = await context.newPage();
        await expect(async () => {
          await visitor.goto(`${site.origin}/sign-in?as=${customer}`);
        }).toPass();
        return visitor;
      };
      const [ada, bo] = [await visit("ada"), await visit("bo")];
      const table = (visitor: Page) => visitor.frameLocator("iframe").getByRole("region", { name: "My orders" });
      await expect(table(ada).getByRole("gridcell", { name: "Customer 42" }).first()).toBeVisible();
      await expect(table(bo).getByRole("gridcell", { name: "Customer 43" }).first()).toBeVisible();
      await expect(table(ada).getByRole("gridcell", { name: "Customer 43" })).toHaveCount(0);
      // What decides whose rows it is cannot be seen, and the frame is as high as its content.
      const inside = ada.frameLocator("iframe");
      await expect(inside.getByLabel(/^Status/)).toBeVisible();
      await expect(inside.getByLabel(/^Customer/)).toHaveCount(0);
      await expect.poll(async () => (await ada.getByTitle("Your orders").boundingBox())?.height).not.toBe(600);
      await screenshot(ada, "embedded");
      await ada.setViewportSize({ width: 390, height: 844 });
      await screenshot(ada, "embedded-phone");
      expect(await inFrame(ada, () => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);

      // A site that is not in the list shows nothing, and no other page can be shown.
      const token = (await ada.request.get(`${site.origin}/token`)).text();
      const stranger = await otherSite(() => `<iframe src="${url}/embed/signed#x"></iframe>`);
      const refused = await ada.context().newPage();
      await refused.goto(stranger.origin);
      await expect(refused.frameLocator("iframe").getByText("This dashboard is not available")).toHaveCount(0);
      await stranger.close();
      expect(
        (await ada.request.get(`${url}/dashboards/${dashboard.id}`)).headers()["content-security-policy"],
      ).toContain("frame-ancestors 'none'");

      // Without the key, nothing works any more.
      await library.send("DELETE", `/api/embedding/keys/${key}`);
      const late = await ada.request.get(`${url}/api/embed/dashboard`, { headers: { "Plotgres-Embed": await token } });
      expect(late.status()).toBe(404);
      await ada.reload();
      await expect(inside.getByText("This dashboard is not available")).toBeVisible();
      await screenshot(ada, "embedded-gone");
    } finally {
      await site.close();
    }
  });
});
