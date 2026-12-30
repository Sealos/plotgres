import { readFile } from "node:fs/promises";

import type { BrowserContextOptions, Page } from "@playwright/test";

import { accounts, path, url } from "../environment.ts";
import { expect, signedOut, signIn, test } from "../fixtures.ts";
import { chart, type CardOptions, type Library, unique } from "../library.ts";
import { squeezed } from "../pdf.ts";
import { allText, pageOf, savedPdf, timesPrinted, watchPrinting } from "../printing.ts";

const choosePrint = async (page: Page, menu = "More for this dashboard") => {
  await page.getByRole("button", { name: menu }).click();
  // A menu that just opened still gets its place.
  await expect(page.getByRole("menuitem").first()).toBeFocused();
  await page.getByRole("menuitem", { name: "Print or save as PDF" }).click();
};

const months = `select date_trunc('month', day)::date as month, round(800 + 40 * n + 90 * sin(n))::int as orders, round(500 + 22 * n)::int as returns
  from generate_series('2025-01-01'::date, '2026-12-01', '1 month') with ordinality as days (day, n)`;
const kinds = {
  kpi: [
    "select 48210 as revenue",
    { visualization: { type: "kpi", series: [{ column: "revenue", label: "Revenue" }] } },
  ],
  figures: ["select 12 as open, 340 as sent, 7 as late", {}],
  line: [months, chart("line", "month", "orders", "returns")],
  bar: [
    "select * from (values ('Garden chairs', 120), ('Lamps', 80), ('Tables with a long name', 64), ('Cushions', 20)) as t (product, sold)",
    chart("bar", "product", "sold"),
  ],
  columns: [
    "select 'Depot ' || chr(64 + n) as depot, n * 10 as parcels, 90 - n * 8 as letters from generate_series(1, 7) as n",
    chart("bar", "depot", "parcels", "letters"),
  ],
  area: [months, { visualization: { ...chart("area", "month", "orders", "returns").visualization, stacked: true } }],
  pie: [
    "select * from (values ('Italy', 50), ('Sweden', 30), ('Portugal', 20)) as t (country, share)",
    chart("pie", "country", "share"),
  ],
  scatter: ["select n * 3 as size, n * n as price from generate_series(1, 40) as n", chart("scatter", "size", "price")],
  map: [
    "select * from (values ('Amsterdam', 52.37, 4.9), ('Berlin', 52.52, 13.4), ('Bologna', 44.49, 11.34)) as t (city, lat, lng)",
    {
      visualization: {
        type: "map",
        latitude_column: "lat",
        longitude_column: "lng",
        series: [{ column: "city", label: "" }],
      },
    },
  ],
  pivot: [
    "select 'Region ' || r as region, 'Quarter ' || q as quarter, r * 1000 + q as amount from generate_series(1, 5) as r, generate_series(1, 30) as q",
    {
      visualization: {
        type: "pivot",
        x_column: "region",
        group_column: "quarter",
        combine: "sum",
        series: [{ column: "amount", label: "" }],
      },
    },
  ],
  cohort: [
    `select ('2026-01-01'::date + c * interval '1 month')::date as cohort, 1000 - 10 * c as people_in_cohort, l as periods_later, (1000 - 10 * c) / (l + 1) as people, round(100.0 / (l + 1), 1) as percent, true as is_over
     from generate_series(0, 5) as c, generate_series(0, 5) as l where c + l < 6`,
    { visualization: { type: "cohort", series: [{ column: "percent", label: "" }] } },
  ],
  funnel: [
    "select * from (values ('Visited the shop', 2000), ('Filled a basket', 500), ('Paid', 400)) as t (step, people)",
    chart("funnel", "step", "people"),
  ],
  gauge: [
    "select 72 as score",
    {
      visualization: {
        type: "gauge",
        series: [{ column: "score", label: "Score of the week" }],
        y_min: 0,
        y_max: 100,
        ranges: [
          { from: 0, label: "Low", color: "red" },
          { from: 50, label: "Fine", color: "green" },
        ],
      },
    },
  ],
  boxplot: [
    "select 'Shop ' || n as shop, n as low, n * 10 as q1, n * 14 as median, n * 20 as q3, n * 30 as high, array[n * 40, n * 41] as outliers, 2 as outlier_count, 300 as value_count from generate_series(1, 4) as n",
    { visualization: { type: "boxplot", x_column: "shop", series: [] } },
  ],
  histogram: [
    "select n * 10 as bin_from, n * 10 + 10 as bin_to, 40 - (n - 5) * (n - 5) as value_count from generate_series(0, 9) as n",
    { visualization: { type: "histogram", series: [] } },
  ],
  sankey: [
    "select * from (values ('Search', 'Home', 420), ('Newsletter', 'Home', 90), ('Home', 'Shop', 380), ('Shop', 'Paid', 120), ('Shop', 'Home', 40)) as t (page, next, visits)",
    {
      visualization: {
        type: "sankey",
        x_column: "page",
        group_column: "next",
        series: [{ column: "visits", label: "" }],
      },
    },
  ],
  treemap: [
    "select * from (values ('Bicycles', 'City bikes', 482), ('Bicycles', 'Racing bikes', 391), ('Clothing', 'Jackets', 213), ('Clothing', 'Gloves', 98), ('Clothing', 'Socks', 3)) as t (category, product, sold)",
    { visualization: { ...chart("treemap", "category", "sold").visualization, group_column: "product" } },
  ],
  waterfall: [
    "select * from (values ('Sales', 5200), ('Refunds', -800), ('Costs', -2900), ('Grants', 400)) as t (step, amount)",
    { visualization: { ...chart("waterfall", "step", "amount").visualization, show_totals: true } },
  ],
  sunburst: [
    "select * from (values ('Europe', 'Germany', 'Phone', 90), ('Europe', 'Germany', 'Computer', 60), ('Europe', 'Italy', 'Phone', 42), ('Asia', 'India', 'Phone', 24), ('Asia', 'Japan', null, 1)) as t (continent, country, device, visits)",
    {
      visualization: {
        ...chart("sunburst", "continent", "visits").visualization,
        group_column: "country",
        level_columns: ["device"],
      },
    },
  ],
  regions: [
    "select * from (values ('DE', 420), ('France', 310), ('Italy', 280), ('MT', 12)) as t (country, parcels)",
    chart("regions", "country", "parcels"),
  ],
  table: [
    "select 'Customer ' || lpad(n::text, 4, '0') as customer, 'Street ' || n as street, n * 7 as orders, 'secret ' || n as code from generate_series(1, 300) as n",
    {
      visualization: {
        type: "table",
        columns: [{ column: "code", hidden: true }].map((column) => ({
          label: "",
          width: null,
          number_style: "auto",
          decimals: null,
          number_prefix: "",
          number_suffix: "",
          date_style: "auto",
          colors: [],
          link: null,
          ...column,
        })),
      },
    },
  ],
} as const;

type Kind = keyof typeof kinds;
const names: Record<Kind, string> = {
  kpi: "Revenue so far",
  figures: "Parcels",
  line: "Orders by month",
  bar: "Products",
  columns: "Depots",
  area: "Orders and returns",
  pie: "Countries",
  scatter: "Size and price",
  map: "Shops",
  pivot: "Amounts",
  cohort: "Retention (cohorts)",
  funnel: "Steps to buy",
  gauge: "How we do",
  boxplot: "Spread of totals",
  histogram: "How often",
  waterfall: "From sales to profit",
  treemap: "What we sell",
  sankey: "Paths",
  sunburst: "Where visits come from",
  regions: "Where parcels go",
  table: "Customers",
};

/** A dashboard with a card of every kind, in the places that people give them. */
async function everyKind(library: Library, changes: object = {}) {
  const connection = await library.connection();
  const card = async (kind: Kind, place: CardOptions): Promise<CardOptions> => {
    const [sql, options] = kinds[kind];
    return {
      ...place,
      title: names[kind],
      question: await library.question(connection, sql, { name: unique(kind), ...options }),
    };
  };
  return library.dashboard(
    [
      { body: "Numbers of our **shops**, for the meeting.", title: "About", x: 0, y: 0, width: 4, height: 2 },
      await card("kpi", { x: 4, y: 0, width: 3, height: 2 }),
      await card("figures", { x: 7, y: 0, width: 5, height: 2 }),
      await card("line", { x: 0, y: 2, width: 12, height: 5 }),
      await card("bar", { x: 0, y: 7, width: 6, height: 5 }),
      await card("pie", { x: 6, y: 7, width: 6, height: 5 }),
      await card("area", { x: 0, y: 12, width: 6, height: 5 }),
      await card("scatter", { x: 6, y: 12, width: 6, height: 5 }),
      await card("columns", { x: 0, y: 34, width: 6, height: 5 }),
      await card("map", { x: 0, y: 17, width: 6, height: 6 }),
      await card("cohort", { x: 6, y: 17, width: 6, height: 6 }),
      await card("pivot", { x: 0, y: 23, width: 12, height: 5 }),
      await card("table", { x: 0, y: 28, width: 12, height: 6 }),
      await card("funnel", { x: 6, y: 34, width: 6, height: 5 }),
      await card("gauge", { x: 0, y: 39, width: 4, height: 5 }),
      await card("boxplot", { x: 4, y: 39, width: 8, height: 5 }),
      await card("histogram", { x: 0, y: 50, width: 12, height: 5 }),
      await card("sunburst", { x: 0, y: 71, width: 12, height: 6 }),
      await card("regions", { x: 0, y: 44, width: 12, height: 6 }),
      await card("waterfall", { x: 0, y: 55, width: 12, height: 5 }),
      await card("treemap", { x: 0, y: 60, width: 12, height: 6 }),
      await card("sankey", { x: 0, y: 66, width: 12, height: 5 }),
    ],
    changes,
  );
}

test.describe("as a viewer", () => {
  test.use({ role: "viewer" });

  test("a dashboard with every kind of card is whole on paper, and the screen stays as it was", async ({
    page,
    library,
  }) => {
    const folder = await library.send<{ id: string }>("POST", "/api/folders", { name: unique("Printing") });
    await library.send("POST", "/api/events", { name: "New shop in Bari", day: "2026-03-12", folder_id: folder.id });
    const dashboard = await everyKind(library, { name: unique("Shops"), folder_id: folder.id });
    await watchPrinting(page);
    await page.emulateMedia({ colorScheme: "dark" });
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(page.getByRole("button", { name: /New shop in Bari/ }).first()).toBeVisible();
    // What somebody switched off stays so on paper.
    await page
      .getByRole("region", { name: names.pie })
      .getByRole("button", { name: /Portugal/ })
      .click();
    for (const text of ["Customer 0001", "Region 5", "Natural Earth"]) {
      await expect(page.getByText(text, { exact: true }).first()).toBeVisible();
    }
    const before = await page.getByRole("main").ariaSnapshot();
    await choosePrint(page);
    await expect.poll(() => timesPrinted(page)).toBe(1);
    const pages = await savedPdf(page);
    const text = allText(pages);

    expect(pages[0]?.text).toContain(squeezed(dashboard.name));
    expect(pages[0]?.text).toMatch(/Asof\w{3}\d{1,2},20\d\d,\d\d:\d\d/);
    for (const name of Object.values(names)) {
      expect(text, name).toContain(squeezed(name));
    }
    // Depot G is the last bar. The right side is the first thing that a chart of the screen lost.
    for (const part of [
      "Numbers of our shops, for the meeting.",
      "48,210",
      "340",
      "Depot A",
      "Depot G",
      "Tables with a long name",
      "Italy",
      "New shop in Bari",
      "Natural Earth",
      "Average",
      "Region 5",
      "Customer 0032",
      "20% of the first step, 80% of the step before",
      "Fine: 50 to 100",
      "Half from 40 to 80, whiskers from 4 to 120, 2 outliers, 300 values",
      "DE: 420 · France: 310 · Italy: 280 · MT: 12",
    ]) {
      expect(text, part).toContain(squeezed(part));
    }
    expect(text).not.toContain("Portugal");
    expect(text).toMatch(/Onlythefirst32of300rowsarehere\./);
    expect(text).toMatch(/Onlythefirst\d+of30columnsarehere\./);
    // Hidden columns, the navigation and the buttons are not there.
    for (const part of ["secret", "code", "Refresh", "Print or save"]) {
      expect(text, part).not.toContain(squeezed(part));
    }
    // A card is on the page of its title.
    expect(pageOf(pages, "Customer 0001")).toBe(pageOf(pages, "Customer 0032"));
    expect(pageOf(pages, "Region 1")).toBe(pageOf(pages, "Region 5"));

    await page.keyboard.press("Escape");
    await expect.poll(() => page.getByRole("main").ariaSnapshot()).toBe(before);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  });

  test("the menu of the browser prints the same as the one of the dashboard", async ({ page, library }) => {
    const dashboard = await everyKind(library, { name: unique("Shops") });
    await watchPrinting(page);
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(page.getByRole("application", { name: /3 places/ })).toBeVisible();
    await expect(page.getByRole("img", { name: /line chart/i }).first()).toBeVisible();
    await expect(page.getByText("Natural Earth").first()).toBeVisible();
    // It tells the page only that it prints now, and waits for nothing.
    const direct = allText(await savedPdf(page));
    await page.keyboard.press("Escape");
    await page.keyboard.press("ControlOrMeta+p");
    await expect.poll(() => timesPrinted(page)).toBe(1);
    const prepared = allText(await savedPdf(page));
    expect(prepared).toContain("DepotG");
    expect(direct.replace(/\d\d:\d\d/, "")).toBe(prepared.replace(/\d\d:\d\d/, ""));
  });

  test("paper of any size has everything", async ({ page, library }) => {
    const dashboard = await everyKind(library);
    await watchPrinting(page);
    await page.goto(`/dashboards/${dashboard.id}`);
    await choosePrint(page);
    await expect.poll(() => timesPrinted(page)).toBe(1);
    for (const options of [{ format: "Letter" }, { format: "A4", landscape: true }, { format: "A5" }] as const) {
      const text = allText(await savedPdf(page, options));
      for (const part of ["Depot G", "Sweden", "Customer 0032", "Region 5", "Average", "Natural Earth"]) {
        expect(text, `${part} on ${JSON.stringify(options)}`).toContain(squeezed(part));
      }
      // The sheet is there until somebody uses the page again. Some browsers read it a second time for other paper.
      await page.evaluate(() => {
        window.dispatchEvent(new Event("focus"));
      });
    }
  });

  test("paper is the same for a mouse, for a finger and with larger letters in the browser", async ({
    browser,
    library,
    sessionOf,
  }) => {
    // It prints eight sheets, two for each of four devices.
    test.slow();
    const dashboard = await everyKind(library);
    const rows = await library.question(
      await library.connection(),
      "select n, 'Customer ' || n as customer from generate_series(1, 700) as n",
      { name: unique("Rows") },
    );
    /** How high the sheets of a dashboard and of a question are, with the texts of the question. */
    const sheets = async (options: BrowserContextOptions, letters = "") => {
      const context = await browser.newContext({
        baseURL: url,
        storageState: await sessionOf("viewer"),
        locale: "en-US",
        timezoneId: "UTC",
        viewport: { width: 1280, height: 800 },
        ...options,
      });
      const page = await context.newPage();
      await watchPrinting(page);
      const sheetOf = async (path: string, last: string) => {
        await page.goto(path);
        if (letters !== "") {
          await page.addStyleTag({ content: `html { font-size: ${letters}; }` });
        }
        await expect(page.getByText(last, { exact: true }).first()).toBeVisible();
        await page.keyboard.press("ControlOrMeta+p");
        await expect.poll(() => timesPrinted(page)).toBe(1);
        return page.evaluate(() => {
          const sheet = document.querySelector("[data-sheet-of-paper]");
          return {
            height: Math.round(sheet?.getBoundingClientRect().height ?? 0),
            rows: sheet?.querySelectorAll("tbody tr").length,
            isCoarse: matchMedia("(pointer: coarse)").matches,
          };
        });
      };
      const found = {
        dashboard: await sheetOf(`/dashboards/${dashboard.id}`, "Customer 0001"),
        question: await sheetOf(`/questions/${rows.id}`, "Customer 1"),
      };
      await context.close();
      return found;
    };
    const mouse = await sheets({});
    expect(mouse.question.rows).toBe(500);
    const finger = await sheets({ hasTouch: true, isMobile: true });
    expect(finger.dashboard.isCoarse).toBe(true);
    const heights = ({ dashboard: one, question: two }: typeof mouse) => [one.height, one.rows, two.height, two.rows];
    expect(heights(finger)).toEqual(heights(mouse));
    expect(heights(await sheets({}, "125%"))).toEqual(heights(mouse));
    expect(heights(await sheets({}, "150%"))).toEqual(heights(mouse));
  });

  test("long values are whole on paper, and no column goes for them", async ({ page, library }) => {
    const connection = await library.connection();
    const [uuid, office, email] = [
      "7f1c2a34-9b1d-4e0f-8a55-0d9c1b2e3f4a",
      "Санкт-Петербургское отделение",
      "a.very.long.address.of.somebody@example.com",
    ];
    const story = "Every word of this story counts. ".repeat(8).trim();
    const all = await library.question(
      connection,
      `select '${uuid}'::uuid as id, '${office}' as office, '${email}' as email, null::text as fax, null::text as pager, null::text as telex, 1234 as amount from generate_series(1, 3)`,
      { name: "Offices" },
    );
    const ids = await library.question(connection, `select '${uuid}'::uuid as id, 5678 as amount`, { name: "Ids" });
    const emails = await library.question(connection, `select '${email}' as email, 9012 as amount`, { name: "Emails" });
    const stories = await library.question(
      connection,
      `select n, '${story}' as story from generate_series(1, 40) as n`,
      { name: "Stories" },
    );
    const dashboard = await library.dashboard(
      [
        { question: all, width: 12 },
        { question: ids, y: 4, width: 6 },
        { question: emails, x: 6, y: 4, width: 6 },
        { question: stories, y: 8, width: 12, height: 8 },
      ],
      { name: unique("Long") },
    );
    await watchPrinting(page);
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(page.getByRole("region", { name: "Stories" }).getByRole("gridcell").first()).toBeVisible();
    await choosePrint(page);
    await expect.poll(() => timesPrinted(page)).toBe(1);
    const headings = (name: string) =>
      page.getByRole("table", { name, includeHidden: true }).getByRole("columnheader", { includeHidden: true });
    await expect(headings("Offices")).toHaveText(["id", "office", "email", "fax", "pager", "telex", "amount"]);
    // These two share a line.
    const tops = await Promise.all(
      ["Ids", "Emails"].map((name) =>
        headings(name)
          .first()
          .evaluate((heading) => heading.getBoundingClientRect().top),
      ),
    );
    expect(tops[0]).toBe(tops[1]);
    for (const format of ["A4", "A5"] as const) {
      const pages = await savedPdf(page, { format });
      const text = allText(pages);
      for (const [part, times] of [
        [uuid, 4],
        [office, 3],
        [email, 4],
        ["1,234", 0],
        ["1234", 3],
        ["5678", 1],
        ["9012", 1],
      ] as const) {
        expect(text.split(squeezed(part)).length - 1, `${part} on ${format}`).toBe(times);
      }
      expect(text).toContain(squeezed(story));
      if (format === "A4") {
        // As many rows as fit with several lines each, and not a table that goes on.
        const [, shown = ""] = /Onlythefirst(\d+)of40rowsarehere/.exec(text) ?? [];
        expect(Number(shown)).toBeGreaterThan(5);
        expect(Number(shown)).toBeLessThan(32);
        expect(pageOf(pages, `${shown} ${story}`)).toBe(pageOf(pages, `1 ${story}`));
      }
    }
  });

  test("nothing is beyond the right side of narrow paper", async ({ page, library }) => {
    const connection = await library.connection();
    // Both fill the width of A4 to the last column.
    const wide = await library.question(
      connection,
      `select ${Array.from({ length: 12 }, (_, index) => `${String(index + 1)} * 111111 as amount_${String(index + 1)}`).join(", ")}, 'x' as last from generate_series(1, 5)`,
      { name: "Wide" },
    );
    const [sql, options] = kinds.pivot;
    const pivot = await library.question(connection, sql, { name: "Quarters", ...options });
    // Its headings are wider than its numbers, and break into two lines.
    const byMonth = await library.question(
      connection,
      "select 'Region ' || r as region, to_char('2025-01-01'::date + q * interval '1 month', 'Mon YYYY') as month, r * 900 + q * 37 as amount from generate_series(1, 5) as r, generate_series(0, 19) as q order by q, r",
      {
        name: "Months",
        visualization: {
          type: "pivot",
          x_column: "region",
          group_column: "month",
          combine: "sum",
          series: [{ column: "amount", label: "" }],
        },
      },
    );
    // Two long texts leave room for a number beside them.
    const texts = await library.question(
      connection,
      `select '${"WIDE LETTER ".repeat(5)}' as first, '${"MANY WORDS ".repeat(5)}' as second, 1234 as amount`,
      { name: "Texts" },
    );
    // A name without spaces takes no room from the numbers.
    const long = `https://example.com/${"a".repeat(150)}`;
    const named = await library.question(
      connection,
      `select '${long}' as place, 'Q' || q as quarter, q * 1000 as amount from generate_series(1, 6) as q`,
      {
        name: "Long names",
        visualization: {
          type: "pivot",
          x_column: "place",
          group_column: "quarter",
          combine: "sum",
          series: [{ column: "amount", label: "" }],
        },
      },
    );
    const figures = await library.question(
      connection,
      "select 123456789 as average_revenue_of_a_customer_in_italy, 987654321 as average_revenue_of_a_customer_in_sweden, 555555555 as average_revenue_of_a_customer_in_portugal",
      { name: "Averages" },
    );
    const number = await library.question(connection, "select 1234567890 as revenue", {
      name: "Revenue",
      visualization: { type: "kpi", series: [{ column: "revenue", label: "" }] },
    });
    const dashboard = await library.dashboard(
      [
        { question: wide, width: 12 },
        { question: pivot, y: 4, width: 12 },
        { question: byMonth, y: 12, width: 12 },
        { question: named, y: 16, width: 12 },
        { question: texts, y: 20, width: 12 },
        { question: figures, y: 8, width: 9 },
        { question: number, x: 9, y: 8, width: 3 },
      ],
      { name: unique("Narrow") },
    );
    await watchPrinting(page);
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(page.getByRole("rowheader", { name: "Region 5" })).toHaveCount(2);
    await choosePrint(page);
    await expect.poll(() => timesPrinted(page)).toBe(1);
    // The sheet comes after the page.
    await expect(
      page
        .getByRole("table", { includeHidden: true })
        .filter({ hasText: long })
        .last()
        .getByRole("columnheader", { includeHidden: true })
        .filter({ hasText: /^Q\d$/ }),
    ).toHaveCount(6);
    await expect(
      page
        .getByRole("table", { name: "Texts", includeHidden: true })
        .getByRole("columnheader", { includeHidden: true }),
    ).toHaveText(["first", "second", "amount"]);
    await page.emulateMedia({ media: "print" });
    // The inside of A4 and of A5 with the usual margins, of A4 as WebKit has it, of A4 with margins of 6 cm, and of a small receipt.
    for (const width of [704, 659, 471, 340, 260]) {
      await page.setViewportSize({ width, height: 900 });
      const found = await page.evaluate(() => {
        const sheet = document.querySelector("[data-sheet-of-paper]");
        const right = sheet?.getBoundingClientRect().right ?? 0;
        const cells = [...(sheet?.querySelectorAll("td, th, dt, dd, h2, p") ?? [])];
        return {
          count: cells.length,
          /** Numbers of tables that go on in a second line. */
          broken: [...(sheet?.querySelectorAll("td") ?? [])].filter((cell) => {
            if (!/^[\d,]+$/.test(cell.textContent)) {
              return false;
            }
            const range = document.createRange();
            range.selectNodeContents(cell);
            return new Set([...range.getClientRects()].map(({ top }) => Math.round(top))).size > 1;
          }).length,
          hidden: cells
            .filter((cell) => cell.getBoundingClientRect().right > right + 1 || cell.scrollWidth > cell.clientWidth + 1)
            .map((cell) => cell.textContent),
        };
      });
      if (width >= 659) {
        expect(found.broken, `on ${String(width)} pixels`).toBe(0);
      }
      expect(found.count).toBeGreaterThan(60);
      expect(found.hidden, `on ${String(width)} pixels`).toEqual([]);
    }
    await page.emulateMedia({ media: null });
    const narrow = allText(
      await savedPdf(page, { margin: { top: "12mm", bottom: "12mm", left: "60mm", right: "60mm" } }),
    );
    for (const part of ["amount_1", "average_revenue_of_a_customer_in_portugal", "1,234,567,890", "Region 5"]) {
      expect(narrow, part).toContain(squeezed(part));
    }
  });

  test("it waits for every answer, and says which card has none", async ({ page, library }) => {
    const connection = await library.connection();
    const filtered = { parameters: [{ name: "city", label: "", type: "text", default_value: null, required: false }] };
    const mappings = [{ parameter: "city", filter: "city" }];
    const slow = await library.question(connection, "select 'late ' || coalesce({{city}}, 'everywhere') as answer", {
      name: "Slow",
      ...filtered,
    });
    const broken = await library.question(connection, "select 1 / 0 as nothing", { name: "Broken" });
    const other = await library.question(connection, "select 'never asked for' as answer", { name: "Elsewhere" });
    const dashboard = await library.dashboard(
      [
        { question: slow, tab: "Today", width: 6, mappings },
        { question: broken, tab: "Today", x: 6, width: 6 },
        { question: other, tab: "Later" },
      ],
      {
        name: unique("Waiting"),
        tabs: [{ name: "Today" }, { name: "Later" }],
        filters: [{ name: "city", label: "City", type: "text", default_value: null }],
      },
    );
    /** Each answer of the slow card waits here until the test has seen what the page says meanwhile. */
    let release = () => {
      /* Nothing waits yet. */
    };
    let held = new Promise<void>((resolve) => {
      release = resolve;
    });
    await page.route(`**/cards/${dashboard.cards[0]?.id ?? ""}/run`, async (route) => {
      await held;
      await route.continue();
    });
    await watchPrinting(page);
    await page.goto(`/dashboards/${dashboard.id}?city=Bari`);
    await expect(
      page.getByRole("region", { name: "Broken" }).getByText("The query failed", { exact: true }),
    ).toBeVisible();
    await page.keyboard.press("ControlOrMeta+p");
    const waiting = page.getByText("Waiting for 1 result before printing.");
    await expect(waiting).toBeVisible();
    await page.getByRole("button", { name: "Cancel", exact: true }).last().click();
    await expect(waiting).toBeHidden();
    expect(await timesPrinted(page)).toBe(0);

    await page.keyboard.press("ControlOrMeta+p");
    await expect(waiting).toBeVisible();
    release();
    await expect.poll(() => timesPrinted(page)).toBe(1);
    const text = allText(await savedPdf(page));
    for (const part of [
      dashboard.name,
      "Today",
      "City: Bari",
      "late Bari",
      "This card has no result.",
      "failed because of a value",
    ]) {
      expect(text, part).toContain(squeezed(part));
    }
    expect(text).not.toContain(squeezed("never asked for"));

    // Whoever cannot wait gets a note in place of the numbers, and never those of other values.
    held = new Promise<void>((resolve) => {
      release = resolve;
    });
    await page.getByRole("textbox", { name: "City" }).fill("Lucca");
    await page.keyboard.press("Enter");
    await choosePrint(page);
    await page.getByRole("button", { name: "Print without it" }).click();
    await expect.poll(() => timesPrinted(page)).toBe(2);
    const early = allText(await savedPdf(page));
    expect(early).toContain("City:Lucca");
    expect(early).toContain(squeezed("This card had no result yet when it was printed."));
    expect(early).not.toContain("lateBari");
    release();
  });

  test("a question prints its table over several pages, and its chart", async ({ page, library }) => {
    const connection = await library.connection();
    const [sql, options] = kinds.table;
    const table = await library.question(connection, `${sql} where n >= {{from}}`, {
      name: unique("Customers"),
      ...options,
      parameters: [{ name: "from", label: "From", type: "integer", default_value: "101", required: true }],
    });
    await watchPrinting(page);
    await page.goto(`/questions/${table.id}`);
    await expect(page.getByRole("gridcell", { name: "Customer 0101" })).toBeVisible();
    await choosePrint(page, "More for this question");
    await expect.poll(() => timesPrinted(page)).toBe(1);
    const pages = await savedPdf(page);
    expect(pages.length).toBeGreaterThan(3);
    expect(pages[0]?.text).toContain(squeezed(`${table.name}From: 101As of`));
    expect(allText(pages)).toContain("Customer0300");
    expect(allText(pages)).not.toContain("secret");
    // Each page has the headings.
    expect(pages.filter(({ text }) => text.includes("customerstreetorders"))).toHaveLength(pages.length);

    const line = await library.question(connection, kinds.columns[0], { name: unique("Depots"), ...kinds.columns[1] });
    await page.goto(`/questions/${line.id}`);
    await expect(page.getByRole("img", { name: /bar chart/i })).toBeVisible();
    await page.keyboard.press("ControlOrMeta+p");
    await expect.poll(() => timesPrinted(page)).toBe(1);
    expect(allText(await savedPdf(page))).toMatch(/DepotA.*DepotG/);
  });

  test("a chart becomes a picture in the colours of the screen, and a table does not", async ({ page, library }) => {
    const dashboard = await everyKind(library);
    await page.emulateMedia({ colorScheme: "dark" });
    await page.goto(`/dashboards/${dashboard.id}`);
    const button = (kind: Kind) =>
      page.getByRole("region", { name: names[kind], exact: true }).getByRole("button", { name: "Save as a picture" });
    await expect(button("line")).toHaveCount(1);
    await expect(page.getByRole("region", { name: names.table }).getByRole("gridcell").first()).toBeVisible();
    await expect(page.getByRole("rowheader", { name: "Region 5" })).toBeVisible();
    for (const kind of ["table", "pivot", "cohort", "figures"] as const) {
      await expect(button(kind)).toHaveCount(0);
    }
    /** Presses the button, and looks at some pixels of the file. */
    const save = async (kind: Kind) => {
      const download = page.waitForEvent("download");
      await button(kind).click();
      const file = await download;
      const path = test.info().outputPath(file.suggestedFilename());
      await file.saveAs(path);
      const data = (await readFile(path)).toString("base64");
      const seen = await page.evaluate(async (source) => {
        const image = new Image();
        image.src = `data:image/png;base64,${source}`;
        await image.decode();
        const canvas = Object.assign(document.createElement("canvas"), { width: image.width, height: image.height });
        const context = canvas.getContext("2d");
        context?.drawImage(image, 0, 0);
        const { data: pixels } = context?.getImageData(0, 0, image.width, image.height) ?? { data: [] };
        /** How many pixels of a part differ from the corner. */
        const drawn = (fromY: number, toY: number) => {
          let count = 0;
          for (let at = Math.round(fromY) * image.width * 4; at < Math.round(toY) * image.width * 4; at += 4) {
            count +=
              Math.abs((pixels[at] ?? 0) - (pixels[0] ?? 0)) + Math.abs((pixels[at + 2] ?? 0) - (pixels[2] ?? 0)) > 30
                ? 1
                : 0;
          }
          return count;
        };
        return {
          width: image.width,
          height: image.height,
          ground: pixels[0] ?? 0,
          title: drawn(48, 100),
          below: drawn(image.height * 0.6, image.height * 0.85),
        };
      }, data);
      return { name: file.suggestedFilename(), ...seen };
    };
    for (const kind of [
      "line",
      "bar",
      "pie",
      "scatter",
      "map",
      "kpi",
      "funnel",
      "gauge",
      "boxplot",
      "histogram",
      "waterfall",
      "treemap",
      "sankey",
      "sunburst",
      "regions",
    ] as const) {
      const picture = await save(kind);
      expect(picture, kind).toMatchObject({ name: `${names[kind]}.png`, width: 1920 });
      expect(picture.ground, kind).toBeLessThan(80);
      expect(picture.title, kind).toBeGreaterThan(500);
      // The lower part has something too, so nothing is cut.
      expect(picture.below, kind).toBeGreaterThan(500);
      if (!["bar", "kpi", "funnel", "gauge", "boxplot"].includes(kind)) {
        expect(picture.height, kind).toBeGreaterThan(900);
      }
    }
    await page.emulateMedia({ colorScheme: "light" });
    expect((await save("line")).ground).toBe(255);
  });

  test("streets below a map are on paper and in the picture", async ({ page, library }) => {
    const [sql, options] = kinds.map;
    const dashboard = await library.dashboard([
      {
        question: await library.question(await library.connection(), sql, { name: unique("Shops"), ...options }),
        title: "Shops",
        width: 12,
        height: 6,
      },
    ]);
    // One orange pixel stands for the streets.
    const tile = Buffer.from(
      "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8n8HwHwAFgAJ/Yt8dUgAAAABJRU5ErkJggg==",
      "base64",
    );
    await page.route("**/api/map", (route) =>
      route.fulfill({ json: { tiles_url: `${path}/streets/{z}/{x}/{y}.png`, attribution: "Streets of Example" } }),
    );
    await page.route("**/streets/**", (route) => route.fulfill({ body: tile, contentType: "image/png" }));
    await watchPrinting(page);
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(page.getByText("Streets of Example")).toBeVisible();
    await choosePrint(page);
    await expect.poll(() => timesPrinted(page)).toBe(1);
    expect(allText(await savedPdf(page))).toContain(squeezed("Streets of Example"));
    expect((await readFile(test.info().outputPath("print.pdf"))).toString("latin1")).toContain("/Subtype /Image");
    await page.keyboard.press("Escape");

    const outlines = page.waitForResponse(/outlines/, { timeout: 2000 }).then(
      () => true,
      () => false,
    );
    const download = page.waitForEvent("download");
    await page.getByRole("button", { name: "Save as a picture" }).click();
    expect((await download).suggestedFilename()).toBe("Shops.png");
    expect(await outlines).toBe(false);
  });
});

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("paper keeps the order of a table, also after somebody looked at the rows behind a cell", async ({
    page,
    library,
  }) => {
    const connection = await library.connection({ default_access: "explore" });
    const orders = {
      source: { alias: "orders", schema: "public", table: "orders" },
      columns: [{ alias: "orders", column: "status" }, { aggregate: "count" }],
    };
    const dashboard = await library.dashboard([
      { question: await library.built(connection, orders, { name: "Orders by status" }), width: 12, height: 6 },
    ]);
    await watchPrinting(page);
    await page.goto(`/dashboards/${dashboard.id}`);
    const table = page.getByRole("region", { name: "Orders by status" });
    const first = table.getByRole("gridcell").first();
    const heading = table.getByRole("columnheader").first();
    await heading.click();
    await expect(heading).toHaveAttribute("aria-sort", "ascending");
    await heading.click();
    await expect(heading).toHaveAttribute("aria-sort", "descending");
    const statuses = [
      await first.innerText(),
      await table.getByRole("row").nth(2).getByRole("gridcell").first().innerText(),
    ];
    await first.click();
    await table.getByRole("button", { name: "Drill down" }).click();
    await expect(page.getByRole("menuitem").first()).toBeFocused();
    await page.getByRole("menuitem", { name: "Show the rows behind it" }).click();
    const rows = page.getByRole("dialog", { name: /^The rows behind / });
    await expect(rows.getByRole("gridcell").first()).toBeVisible();
    await rows.getByRole("button", { name: "Close" }).last().click();
    await choosePrint(page);
    await expect.poll(() => timesPrinted(page)).toBe(1);
    const text = allText(await savedPdf(page));
    expect(text.indexOf(squeezed(statuses[0] ?? ""))).toBeGreaterThan(0);
    expect(text.indexOf(squeezed(statuses[0] ?? ""))).toBeLessThan(text.indexOf(squeezed(statuses[1] ?? "")));
  });
});

test("whoever sees Plotgres as somebody else gets the page with the bar, and no sheet", async ({
  browser,
  library,
}) => {
  const question = await library.question(await library.connection(), "select 48210 as revenue", {
    name: unique("Revenue"),
  });
  const dashboard = await library.dashboard([{ question, title: "Revenue" }]);
  const person = await library.user("viewer");
  // A session of its own, because a look is a state of a session.
  await using context = await browser.newContext({
    baseURL: url,
    storageState: signedOut,
    locale: "en-US",
    timezoneId: "UTC",
  });
  await signIn(context.request, accounts.administrator);
  expect((await context.request.post("/api/look", { data: { user_id: person.id } })).status()).toBe(201);
  const page = await context.newPage();
  await page.goto(`/dashboards/${dashboard.id}`);
  await expect(page.getByText("48,210")).toBeVisible();
  await page.getByRole("button", { name: "More for this dashboard" }).click();
  await expect(page.getByRole("menuitem").first()).toBeFocused();
  await expect(page.getByRole("menuitem", { name: "Print or save as PDF" })).toBeHidden();
  await page.keyboard.press("Escape");
  const text = allText(await savedPdf(page));
  expect(text).toContain(squeezed(`As ${person.name}`));
  expect(text).toContain("48,210");
  expect(await page.evaluate(() => document.querySelector("[data-sheet-of-paper]") === null)).toBe(true);
});
