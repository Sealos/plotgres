import type { Page } from "@playwright/test";

import { expectAccessible } from "../accessibility.ts";
import { expect, screenshot, test } from "../fixtures.ts";
import { chart, type Library, unique } from "../library.ts";

const card = (page: Page, name: string) => page.getByRole("region", { name, exact: true });
const orders = { alias: "orders", schema: "public", table: "orders" };
const customers = {
  type: "inner",
  left_alias: "orders",
  alias: "customers",
  schema: "public",
  table: "customers",
  left_columns: ["customer_id"],
  right_columns: ["id"],
};
const lines = {
  type: "inner",
  left_alias: "orders",
  alias: "lines",
  schema: "public",
  table: "order_lines",
  left_columns: ["id"],
  right_columns: ["order_id"],
};
const country = { alias: "customers", column: "country" };
const ofCountry = { ...country, operator: "equals", parameter: "land" };
const land = { name: "land", label: "Country", type: "text", default_value: null };

const steps =
  "select * from (values (1, 'Visited', 2000), (2, 'Basket', 500), (3, 'Paid', 400)) as t (n, step, people) order by n";
const gauge = {
  visualization: {
    type: "gauge",
    series: [{ column: "score", label: "Score" }],
    y_min: 0,
    y_max: 100,
    goals: [{ label: "Goal", value: 90, column: null, right_axis: false }],
    ranges: [
      { from: 0, label: "Low", color: "red" },
      { from: 50, label: "Good", color: "green" },
    ],
  },
};
const spread = {
  source: orders,
  joins: [customers, lines],
  columns: [country],
  filters: [ofCountry],
  box: { alias: "lines", column: "unit_price" },
};
const byCountry = {
  source: orders,
  joins: [customers],
  columns: [country, { aggregate: "count" }],
  filters: [ofCountry],
};

/** A dashboard with a card of each of the kinds, of which the last two are built without SQL and follow a filter. */
async function fourKinds(library: Library, changes: object = {}) {
  const connection = await library.connection({ default_access: "explore" });
  const parameters = [{ ...land, required: false }];
  const mappings = [{ parameter: "land", filter: "land" }];
  const dashboard = await library.dashboard(
    [
      {
        title: "Steps",
        question: await library.question(connection, steps, {
          name: unique("Steps"),
          ...chart("funnel", "step", "people"),
        }),
        width: 6,
        height: 5,
      },
      {
        title: "Score",
        question: await library.question(connection, "select 72 as score", { name: unique("Score"), ...gauge }),
        x: 6,
        width: 6,
        height: 5,
      },
      {
        title: "Totals",
        question: await library.built(connection, spread, {
          name: unique("Totals"),
          parameters,
          visualization: { type: "boxplot", x_column: "country", series: [] },
        }),
        y: 5,
        width: 6,
        height: 7,
        mappings,
      },
      {
        title: "Where",
        question: await library.built(connection, byCountry, {
          name: unique("Where"),
          parameters,
          ...chart("regions", "country", "count"),
        }),
        x: 6,
        y: 5,
        width: 6,
        height: 7,
        mappings,
        click: { kind: "filter", values: [{ column: "country", filter: "land" }] },
      },
    ],
    { name: unique("New kinds"), filters: [land], ...changes },
  );
  return { connection, dashboard };
}

async function expectAll(page: Page) {
  await expect(card(page, "Steps").getByText("20% of the first step, 80% of the step before")).toBeVisible();
  await expect(card(page, "Score").getByText("Good: 50 to 100").first()).toBeVisible();
  await expect(
    card(page, "Totals").getByRole("group", { name: "Box plot, Median of unit price by country" }),
  ).toBeVisible();
  await expect(card(page, "Where").getByRole("application", { name: /places/ })).toBeVisible();
}

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("follows changes to their total with a waterfall, and turns the total off", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "sql" });
    const sql =
      "select * from (values ('Sales', 1200.10), ('Refunds', -1500.00), ('Unknown', null), ('Grant', 500.20)) as t (step, amount)";
    const question = await library.question(connection, sql, {
      name: unique("Profit"),
      ...chart("bar", "step", "amount"),
    });
    await page.goto(`/questions/${question.id}`);
    await page
      .getByRole("form", { name: "Chart settings" })
      .getByRole("radio", { name: "Waterfall chart" })
      .check({ force: true });
    const drawing = page.getByRole("img", {
      name: "Waterfall chart of amount by step, with 4 steps. Sales: +1,200.10, running total 1,200.10. Refunds: -1,500.00, running total -299.90. Unknown: no value, running total -299.90. Grant: +500.20, running total 200.30. Total: 200.30.",
    });
    await expect(drawing).toBeVisible();
    await expect(page.getByRole("list", { name: "Colours" }).getByRole("listitem")).toHaveText(["Up", "Down", "Total"]);
    await expect(page.getByText("1 step without a value is not shown.")).toBeVisible();
    const parts = page.getByRole("application", { name: /Parts of the chart/ });
    await parts.focus();
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("ArrowRight");
    await expect(parts.getByRole("status")).toHaveText("Refunds: -1,500.00, running total -299.90");
    await page.keyboard.press("End");
    await expect(parts.getByRole("status")).toHaveText("Total: 200.30");
    await screenshot(page, "waterfall");
    await page.getByRole("checkbox", { name: "Total at the end" }).uncheck();
    await expect(page.getByRole("img", { name: /Grant: \+500\.20, running total 200\.30\.$/ })).toBeVisible();
  });

  test("asks how values spread, without SQL, and saves it", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "sql" });
    await page.goto(`/questions/build?connection=${connection.id}`);
    await page.getByRole("combobox", { name: "Search tables" }).fill("products");
    await page.getByRole("option", { name: /^products/ }).click();
    await page.getByRole("button", { name: "Add box plot" }).click();
    await expect(page.getByRole("combobox", { name: "Values of" })).toBeFocused();
    await page.getByRole("combobox", { name: "Values of" }).selectOption("price");
    await page.getByRole("combobox", { name: "A box for each" }).selectOption("category");
    const boxes = page.getByRole("group", { name: "Box plot, Median of price by category" });
    const answer = await library.export(connection, "select category, count(*) from products group by 1 order by 1");
    const counts = answer
      .trim()
      .split("\r\n")
      .slice(1)
      .map((line) => line.split(","));
    await expect(boxes.getByRole("listitem")).toHaveCount(counts.length);
    for (const [index, [category = "", count = ""]] of counts.entries()) {
      await expect(boxes.getByRole("listitem").nth(index)).toContainText(
        new RegExp(`^${category}Median .* ${Number(count).toLocaleString("en")} values?$`),
      );
    }
    await screenshot(page, "boxes-builder");
    await expectAccessible(page, async () => {
      await expect(
        page
          .getByRole("combobox", { name: "Values of" })
          .or(page.getByRole("button", { name: "Change the question" }))
          .or(boxes)
          .first(),
      ).toBeVisible();
    });

    await page.getByRole("tab", { name: "SQL" }).click();
    await expect(page.getByText("percentile_cont").first()).toBeVisible();
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await page.getByRole("textbox", { name: "Name" }).fill(unique("How prices spread"));
    await page.getByRole("button", { name: "Save question" }).click();
    await expect(page).toHaveURL(/\/questions\/[\da-f-]{36}$/);
    await page.reload();
    await expect(boxes.getByRole("listitem")).toHaveCount(counts.length);
    await page.getByRole("button", { name: "Remove box plot" }).click();
    await expect(page.getByRole("grid")).toBeVisible();
  });

  test("asks how often values occur, without SQL, and leads to the rows of a group", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "sql" });
    await page.goto(`/questions/build?connection=${connection.id}`);
    await page.getByRole("combobox", { name: "Search tables" }).fill("products");
    await page.getByRole("option", { name: /^products/ }).click();
    await page.getByRole("button", { name: "Add histogram" }).click();
    await expect(page.getByRole("combobox", { name: "Values of" })).toBeFocused();
    await page.getByRole("combobox", { name: "Values of" }).selectOption("price");
    await expect(page.getByRole("img", { name: /^Histogram of price, with \d+ groups from / })).toBeVisible();
    await page.getByRole("combobox", { name: "Groups" }).selectOption("Of this width");
    await page.getByRole("textbox", { name: "Width of each group" }).fill("-3");
    await expect(page.getByText("A number above zero, such as 10 or 0.5.")).toBeVisible();
    await page.getByRole("textbox", { name: "Width of each group" }).fill("25");
    const [, from = "", count = ""] = (
      await library.export(
        connection,
        "select (floor(min(price) / 25) * 25)::int, count(*) filter (where price < floor((select min(price) from products) / 25) * 25 + 25) from products",
      )
    )
      .trim()
      .split("\r\n")
      .join(",")
      .split(",")
      .slice(1);
    const first = `${from} to ${String(Number(from) + 25)}`;
    const drawn = page.getByRole("img", { name: new RegExp(`^Histogram of price, with \\d+ groups from ${first}`) });
    await expect(drawn).toBeVisible();
    await screenshot(page, "histogram-builder");
    await expectAccessible(page, async () => {
      await expect(
        page
          .getByRole("combobox", { name: "Values of" })
          .or(page.getByRole("button", { name: "Change the question" }))
          .or(drawn)
          .first(),
      ).toBeVisible();
    });

    await page.getByRole("button", { name: "Save", exact: true }).click();
    await page.getByRole("textbox", { name: "Name" }).fill(unique("How often prices occur"));
    await page.getByRole("button", { name: "Save question" }).click();
    await expect(page).toHaveURL(/\/questions\/[\da-f-]{36}$/);
    const id = page.url().split("/").at(-1) ?? "";
    const dashboard = await library.dashboard(
      [{ question: { id, name: "Often" }, title: "Often", width: 12, height: 6 }],
      { name: unique("Prices") },
    );
    await page.goto(`/dashboards/${dashboard.id}`);
    const parts = card(page, "Often").getByRole("application", { name: /^Parts of the chart/ });
    await parts.press("Home");
    await expect(card(page, "Often").getByRole("status").filter({ hasText: first })).toBeAttached();
    await parts.press("Enter");
    await page.getByRole("menuitem", { name: "Show the rows behind it" }).click();
    await expect(
      page.getByRole("dialog", { name: /^The rows behind / }).getByText(new RegExp(`^${count} rows?`)),
    ).toBeVisible();
  });

  test("draws flows as a Sankey diagram, and leads to the rows of one", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "sql" });
    const question = await library.built(
      connection,
      {
        source: orders,
        joins: [customers],
        columns: [country, { alias: "orders", column: "status" }, { aggregate: "count" }],
      },
      {
        name: unique("Flows"),
        visualization: {
          type: "bar",
          x_column: "country",
          group_column: "status",
          combine: "sum",
          series: [{ column: "count", label: "" }],
        },
      },
    );
    await page.goto(`/questions/${question.id}`);
    await page.getByRole("radio", { name: "Sankey diagram" }).check({ force: true });
    await expect(page.getByRole("combobox", { name: "From" })).toHaveValue("country");
    await expect(page.getByRole("combobox", { name: "To", exact: true })).toHaveValue("status");
    const drawn = page.getByRole("img", { name: /^Sankey diagram of .+, from .+ to .+, with \d+ names and \d+ flows/ });
    await expect(drawn).toBeVisible();
    await expectAccessible(page, async () => {
      await expect(drawn.or(page.getByRole("button", { name: "Show the chart" })).first()).toBeVisible();
    });
    // From and To trade places if one of them is chosen for the other.
    await page.getByRole("combobox", { name: "From" }).selectOption("status");
    await expect(page.getByRole("combobox", { name: "To", exact: true })).toHaveValue("country");
    await page.getByRole("combobox", { name: "From" }).selectOption("country");
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByText("Not saved")).toBeHidden();

    const dashboard = await library.dashboard([{ question, title: "Flows", width: 12, height: 8 }], {
      name: unique("Flows"),
    });
    await page.goto(`/dashboards/${dashboard.id}`);
    const diagram = card(page, "Flows").getByRole("application", { name: /^Sankey diagram/ });
    await diagram.press("Home");
    await diagram.press("ArrowRight");
    const said = card(page, "Flows")
      .getByRole("status")
      .filter({ hasText: / to .*: [\d,]+, .*% of / });
    await expect(said).toBeAttached();
    const [, count = ""] = /: ([\d,]+), /.exec((await said.textContent()) ?? "") ?? [];
    await screenshot(page, "sankey-dashboard");
    await diagram.press("Enter");
    await page.getByRole("menuitem", { name: "Show the rows behind it" }).click();
    await expect(
      page.getByRole("dialog", { name: /^The rows behind / }).getByText(new RegExp(`^${count} rows?`)),
    ).toBeVisible();
    await page.keyboard.press("Escape");
    await page.setViewportSize({ width: 390, height: 844 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    await screenshot(page, "sankey-phone");
  });
  test("divides a total into areas, and leads into them with the keyboard", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "sql" });
    const sql =
      "select * from (values ('Bicycles', 'City bikes', 482), ('Bicycles', 'Racing bikes', 391), ('Clothing', 'Jackets', 213), ('Clothing', 'Gloves', 98), ('Clothing', 'Gloves', 2), ('Returns', 'Jackets', -40)) as t (category, product, sold)";
    const question = await library.question(connection, sql, {
      name: unique("Sold"),
      ...chart("bar", "category", "sold"),
    });
    await page.goto(`/questions/${question.id}`);
    await page.getByRole("radio", { name: "Treemap" }).check({ force: true });
    await page.getByRole("combobox", { name: "Split by" }).selectOption("product");
    await expect(
      page.getByRole("img", {
        name: /^Treemap of sold by category and product, 1,186 in total: Bicycles 873 \(73\.6%\), Clothing 313 \(26\.4%\)\.$/,
      }),
    ).toBeVisible();
    await expect(page.getByText("1 row is not shown because it is negative.")).toBeVisible();
    await expect(page.getByText("1 part adds up several rows.")).toBeVisible();
    const parts = page.getByRole("application", { name: /^Parts of the chart/ });
    await parts.press("ArrowRight");
    await parts.press("ArrowRight");
    await parts.press("ArrowDown");
    await parts.press("ArrowRight");
    await expect(
      page.getByRole("status").filter({ hasText: "Clothing, Gloves: 100, 8.4% of the total, 31.9% of Clothing" }),
    ).toBeAttached();
    await screenshot(page, "treemap");
    await expectAccessible(page, async () => {
      await expect(
        page
          .getByRole("radio", { name: "Treemap" })
          .or(page.getByRole("button", { name: "Chart settings" }))
          .first(),
      ).toBeVisible();
    });

    // SQL does not say which rows are behind an area, and the query builder does.
    const summary = {
      source: orders,
      joins: [customers],
      columns: [country, { alias: "orders", column: "status" }, { aggregate: "count" }],
    };
    const built = await library.built(connection, summary, {
      name: unique("Orders"),
      visualization: {
        type: "treemap",
        x_column: "country",
        group_column: "status",
        series: [{ column: "count", label: "" }],
      },
    });
    const dashboard = await library.dashboard([{ question: built, title: "Orders", width: 12, height: 7 }], {
      name: unique("Areas"),
    });
    await page.goto(`/dashboards/${dashboard.id}`);
    const areas = card(page, "Orders").getByRole("application", { name: /^Parts of the chart/ });
    await areas.press("ArrowRight");
    await areas.press("ArrowDown");
    await areas.press("Enter");
    await page.getByRole("menuitem", { name: "Show the rows behind it" }).click();
    await expect(page.getByRole("dialog", { name: /^The rows behind / }).getByText(/^[\d,]+ rows/)).toBeVisible();
  });

  test("shows what a total is made of in rings, and saves them", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "sql" });
    const sql =
      "select * from (values ('Europe', 'Germany', 'Phone', 90), ('Europe', 'Germany', 'Computer', 60), ('Europe', 'Italy', 'Phone', 50), ('Asia', 'India', 'Phone', 25), ('Asia', 'Japan', null, 25)) as t (continent, country, device, visits)";
    const question = await library.question(connection, sql, {
      name: unique("Visits"),
      ...chart("pie", "continent", "visits"),
    });
    await page.goto(`/questions/${question.id}`);
    await page.getByRole("radio", { name: "Sunburst" }).check({ force: true });
    await expect(page.getByRole("combobox", { name: "Second ring" })).toHaveValue("country");
    await page.getByRole("combobox", { name: "Third ring" }).selectOption("device");
    await expect(
      page.getByRole("img", {
        name: "Sunburst of visits by continent, country and device, 250 in total: Europe 200 (80%), Asia 50 (20%).",
      }),
    ).toBeVisible();
    const parts = page.getByRole("application", { name: /^Parts of the chart/ });
    await parts.press("End");
    await parts.press("ArrowDown");
    await parts.press("ArrowRight");
    await parts.press("ArrowDown");
    await expect(
      page.getByRole("status").filter({ hasText: "Asia, Japan, NULL: 25, 10% of the total, 100% of Japan" }),
    ).toBeAttached();
    await screenshot(page, "sunburst");
    await expectAccessible(page, async () => {
      await expect(
        page
          .getByRole("radio", { name: "Sunburst" })
          .or(page.getByRole("button", { name: "Chart settings" }))
          .first(),
      ).toBeVisible();
    });
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByText("Not saved")).toBeHidden();
    await page.reload();
    await expect(page.getByRole("img", { name: /^Sunburst of visits by continent, country and device/ })).toBeVisible();
  });

  test("chooses the ranges of a gauge for SQL, and finds them again", async ({ page, library }) => {
    const question = await library.question(await library.connection({ default_access: "sql" }), "select 30 as score", {
      name: unique("Score"),
      visualization: { type: "kpi", series: [{ column: "score", label: "" }] },
    });
    await page.goto(`/questions/${question.id}`);
    const settings = page.getByRole("form", { name: "Chart settings" });
    await settings.getByRole("radio", { name: "Gauge" }).check({ force: true });
    await settings.getByLabel("Highest").fill("60");
    await settings.getByText("Ranges", { exact: true }).click();
    await settings.getByRole("button", { name: "Add a range" }).click();
    await settings.getByLabel("Name of range 1").fill("Quiet");
    await settings.getByRole("button", { name: "Add another range" }).click();
    await settings.getByLabel("Start of range 2").fill("25");
    await settings.getByLabel("Name of range 2").fill("Busy");
    await expect(page.getByText("Busy: 25 to 60").first()).toBeVisible();
    await screenshot(page, "gauge-settings");
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByText("Not saved")).toBeHidden();
    await page.reload();
    await expect(page.getByText("Busy: 25 to 60").first()).toBeVisible();
    await expect(settings.getByLabel("Start of range 2")).toHaveValue("25");
  });

  test("a click leads on where it says something, also with the keyboard", async ({ page, library }) => {
    const { connection, dashboard } = await fourKinds(library);
    await page.goto(`/dashboards/${dashboard.id}`);
    await expectAll(page);
    await card(page, "Totals")
      .getByRole("button", { name: /^DE: median .* Drill down$/ })
      .press("Enter");
    const menu = page.getByRole("menu", { name: "Drill down into DE" });
    await expect(menu.getByRole("menuitem").first()).toBeFocused();
    await screenshot(page, "boxes-next-steps");
    const [, count = ""] = (
      await library.export(
        connection,
        "select count(*) from orders join customers on customers.id = customer_id join order_lines on order_id = orders.id where country = 'DE'",
      )
    )
      .trim()
      .split("\n");
    await menu.getByRole("menuitem", { name: "Show the rows behind it" }).click();
    await expect(
      page
        .getByRole("dialog", { name: /^The rows behind / })
        .getByText(new RegExp(`^${Number(count) > 1000 ? "1,000" : count.trim()} rows`)),
    ).toBeVisible();
    await page.getByRole("dialog").getByRole("button", { name: "Close" }).last().click();
    // SQL does not say which rows are behind a step.
    await expect(card(page, "Steps").getByRole("button", { name: /Drill down/ })).toHaveCount(0);

    // A country filters the page.
    const map = card(page, "Where");
    await map.getByRole("button", { name: "Go through the places" }).press("Enter");
    const chosen = await map.getByRole("definition").first().innerText();
    await map.getByRole("button", { name: /^Filter/ }).press("Enter");
    await expect(page).toHaveURL(new RegExp(`land=${encodeURIComponent(chosen).replace(/%20/g, "(%20|\\+)")}`));
    await expect(card(page, "Totals").getByRole("listitem")).toHaveCount(1);
  });
});

test.describe("as a viewer", () => {
  test.use({ role: "viewer" });

  test("a dashboard with funnels, gauges, boxes and regions works on every screen", async ({ page, library }) => {
    const { dashboard } = await fourKinds(library);
    await page.goto(`/dashboards/${dashboard.id}`);
    await expectAll(page);
    await screenshot(page, "kinds-dashboard");
    await expectAccessible(page, async () => {
      await expectAll(page);
    });
    await page.setViewportSize({ width: 390, height: 844 });
    await expectAll(page);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    await screenshot(page, "kinds-phone");
    await card(page, "Where").scrollIntoViewIfNeeded();
    await screenshot(page, "kinds-phone-map");
  });

  test("countries are loaded only for a map of them, and what is none is named", async ({ page, library }) => {
    const connection = await library.connection();
    const plain = await library.dashboard(
      [
        {
          question: await library.question(connection, steps, {
            name: unique("Steps"),
            ...chart("funnel", "step", "people"),
          }),
          title: "Steps",
          width: 6,
        },
      ],
      { name: unique("Plain") },
    );
    const asked: string[] = [];
    page.on("request", (request) => {
      asked.push(request.url());
    });
    await page.goto(`/dashboards/${plain.id}`);
    await expect(card(page, "Steps").getByText("80% of the step before")).toBeVisible();
    expect(
      asked.filter((url) =>
        ["countries", "outlines", "MapCanvas", "/Gauge-", "/Boxes-"].some((part) => url.includes(part)),
      ),
    ).toEqual([]);

    const sql = "select * from (values ('DE', 5), ('France', 3), ('Atlantis', 2)) as t (country, orders)";
    const map = await library.dashboard(
      [
        {
          question: await library.question(connection, sql, {
            name: unique("Where"),
            ...chart("regions", "country", "orders"),
          }),
          title: "Where",
          width: 12,
          height: 7,
        },
      ],
      { name: unique("World") },
    );
    await page.goto(`/dashboards/${map.id}`);
    await expect(card(page, "Where").getByRole("application", { name: /2 places/ })).toBeVisible();
    await expect(card(page, "Where").getByText('no country is called "Atlantis"')).toBeVisible();
    expect(asked.some((url) => url.includes("/countries-"))).toBe(true);
    const host = new URL(page.url()).host;
    expect(asked.filter((url) => /^https?:/.test(url) && new URL(url).host !== host)).toEqual([]);
  });
});
