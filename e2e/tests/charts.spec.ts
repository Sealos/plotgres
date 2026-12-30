import type { Page } from "@playwright/test";

import { expect, screenshot, test } from "../fixtures.ts";
import { unique } from "../library.ts";

const card = (page: Page, name: string) => page.getByRole("region", { name, exact: true });
const settings = (page: Page) => page.getByRole("form", { name: "Chart settings" });

const sales = "select month, category, revenue from monthly_sales where month >= '2026-01-01' order by month, category";
const visualization = (type: string, x: string | null, column: string, changes: object = {}) => ({
  visualization: { type, x_column: x, show_legend: true, series: [{ column, label: "" }], ...changes },
});

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("a chart is grouped, gets its settings and keeps them", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "sql" });
    const lines = `select date_trunc('month', ordered_at)::date as month, category, quantity * unit_price as revenue
      from orders join order_lines on order_id = orders.id join products on products.id = product_id
      where ordered_at >= '2026-01-01' order by orders.id, line_number`;
    const question = await library.question(connection, lines, visualization("bar", "month", "revenue"));
    await page.goto(`/questions/${question.id}`);

    await settings(page).getByLabel("Group by").selectOption("category");
    await expect(page.getByText(/rows have the same "month" and "category"/)).toBeVisible();
    await settings(page).getByLabel("Combine rows").selectOption("Average");
    await expect(page.getByText(/are averages of several rows/)).toBeVisible();
    await settings(page).getByLabel("Combine rows").selectOption("Add up");
    await settings(page).getByLabel("Stacked").check();

    await settings(page).getByText("Axes", { exact: true }).click();
    await settings(page).getByLabel("Vertical title").fill("Revenue in euros");
    await settings(page).getByText("Numbers and dates", { exact: true }).click();
    await settings(page).getByLabel("Numbers", { exact: true }).selectOption("compact");
    await settings(page).getByLabel("Dates").selectOption("month");
    const drawing = page.getByRole("img", { name: /^Bar chart of .+, .+ by month, with 6 points/ });
    await expect(drawing).toBeVisible();
    await screenshot(page, "chart-settings");
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByText("Not saved")).toBeHidden();

    await page.reload();
    await expect(drawing).toBeVisible();
    await expect(settings(page).getByLabel("Combine rows")).toHaveValue("sum");
    await settings(page).getByText("Axes", { exact: true }).click();
    await expect(settings(page).getByLabel("Vertical title")).toHaveValue("Revenue in euros");
  });

  test("a chart keeps its room in a narrow window, and is suggested again when its columns are gone", async ({
    page,
    library,
  }) => {
    const connection = await library.connection({ default_access: "sql" });
    const question = await library.question(
      connection,
      `select month, category as product, revenue as gone from (${sales}) s`,
      visualization("line", "month", "revenue"),
    );
    await page.goto(`/questions/${question.id}`);
    // The result has other columns than the chart, so it opens as a table.
    await expect(page.getByRole("grid")).toBeVisible();
    await page.getByRole("tab", { name: "Chart" }).click();
    await expect(settings(page)).toBeVisible();
    await screenshot(page, "chart-suggest-again");
    await page.setViewportSize({ width: 780, height: 700 });
    await expect(settings(page)).toBeHidden();
    await page.getByRole("button", { name: "Suggest a new chart" }).click();
    const drawing = page.getByRole("img", { name: /^Line chart/ });
    await expect(drawing).toBeVisible();
    expect((await drawing.boundingBox())?.width).toBeGreaterThan(300);
    await screenshot(page, "chart-narrow-window");
    await page.getByRole("button", { name: "Chart settings" }).click();
    await expect(settings(page)).toBeVisible();
    await expect(drawing).toBeHidden();
    await screenshot(page, "chart-narrow-window-settings");
    await page.getByRole("button", { name: "Show the chart" }).click();
    await expect(drawing).toBeVisible();
    // With some more room, both fit, and the page remembers what somebody wants.
    await page.setViewportSize({ width: 960, height: 700 });
    await expect(settings(page)).toBeHidden();
    await page.getByRole("button", { name: "Chart settings" }).click();
    await expect(settings(page)).toBeVisible();
    await expect(drawing).toBeVisible();
    await page.getByRole("button", { name: "Hide the settings" }).click();
    await expect(settings(page)).toBeHidden();
  });

  test("bars have a line on a second axis and goals", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "sql" });
    const question = await library.question(
      connection,
      `select month, sum(revenue) as revenue, round(sum(revenue) / sum(sum(revenue)) over (), 3) as share, 100000 as plan
      from monthly_sales where month >= '2026-01-01' group by month order by month`,
      {
        name: unique("Shares"),
        visualization: {
          type: "bar",
          x_column: "month",
          show_legend: true,
          series: [
            { column: "revenue", label: "" },
            { column: "share", label: "" },
          ],
        },
      },
    );
    await page.goto(`/questions/${question.id}`);
    await settings(page).getByText("Lines and second axis", { exact: true }).click();
    await settings(page).getByLabel("Draw share as").selectOption("right");
    await expect(settings(page).getByText(/^Both axes have the same unit/)).toBeVisible();
    await settings(page).getByLabel("Numbers on the right").selectOption("percent");
    await expect(settings(page).getByText(/^Both axes have the same unit/)).toBeHidden();
    await settings(page).getByText("Goals and limits", { exact: true }).click();
    await settings(page).getByRole("button", { name: "Add a goal" }).click();
    await settings(page).getByLabel("Name of goal").fill("Target");
    await settings(page).getByLabel("Value of goal").fill("150000");
    await settings(page).getByRole("button", { name: "Add another goal" }).click();
    await settings(page).getByLabel("Number of goal 2").selectOption("plan");
    const name =
      /^Bar chart of revenue, share \(a line on the right axis\) by month, with 6 points\..* Target: 150,000\. plan: 100,000\.$/;
    await expect(page.getByRole("img", { name })).toBeVisible();
    await screenshot(page, "second-axis-settings");
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByText("Not saved")).toBeHidden();
    await page.reload();
    await expect(page.getByRole("img", { name })).toBeVisible();
    await expect(settings(page).getByLabel("Title of the right axis")).toBeVisible();

    const dashboard = await library.dashboard([
      { question, width: 6, height: 5 },
      { question, title: "Small", x: 6, width: 3, height: 3 },
    ]);
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(page.getByRole("img", { name })).toHaveCount(2);
    await screenshot(page, "second-axis-cards");
    // The small one has no room for all columns, and only those in view are in the page.
    await card(page, question.name).getByRole("button", { name: "Show as table" }).click();
    await expect(card(page, question.name).getByRole("columnheader", { name: /Target/ })).toBeVisible();
  });

  test("a question that was built is grouped by a column, whatever its heading is", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "explore" });
    const definition = {
      source: { alias: "sales", schema: "public", table: "monthly_sales" },
      columns: [
        { alias: "sales", column: "month" },
        { alias: "sales", column: "category" },
        { alias: "sales", column: "revenue", aggregate: "sum", label: "Revenue" },
      ],
    };
    const question = await library.built(connection, definition, visualization("line", "month", "Revenue"));
    await page.goto(`/questions/${question.id}`);
    await settings(page).getByLabel("Group by").selectOption("category");
    const drawing = page.getByRole("img", { name: /^Line chart of .+, .+ by month, with \d+ points/ });
    await expect(drawing).toBeVisible();

    await page.getByRole("button", { name: /^category/ }).click();
    await page.getByLabel("Heading (optional)").fill("Department");
    await expect(settings(page).getByLabel("Group by")).toHaveValue("Department");
    await expect(drawing).toBeVisible();
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByText("Not saved")).toBeHidden();
    await page.reload();
    await expect(settings(page).getByLabel("Group by")).toHaveValue("Department");
    await expect(drawing).toBeVisible();
  });

  test("a number alone starts as a card", async ({ page, library }) => {
    const question = await library.question(
      await library.connection({ default_access: "sql" }),
      "select sum(revenue) as revenue from monthly_sales",
      { name: unique("Revenue") },
    );
    await page.goto(`/questions/${question.id}`);
    await page.getByRole("tab", { name: "Chart" }).click();
    await expect(settings(page).getByRole("radio", { name: "KPI card" })).toBeChecked();
    await settings(page).getByText("Numbers", { exact: true }).first().click();
    await settings(page).getByLabel("Before").fill("€");
    await settings(page).getByLabel("Decimals").fill("0");
    await expect(page.getByText(/^€\d{1,3}(,\d{3})+$/)).toBeVisible();
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByText("Not saved")).toBeHidden();
    await page.reload();
    await expect(page.getByText(/^€\d{1,3}(,\d{3})+$/)).toBeVisible();
  });
});

test.describe("as a viewer", () => {
  test.use({ role: "viewer" });

  test("cards and pivot tables have exact numbers, and do not load the charts", async ({ page, library }) => {
    const connection = await library.connection();
    // The sums are those of PostgreSQL, so that the browser has to agree.
    const [total, pivot] = [
      await library.question(
        connection,
        "select count(distinct session_id) as sessions, 9007199254740993 as before from events",
        {
          name: unique("Sessions"),
          ...visualization("kpi", null, "before", { compare_column: "sessions" }),
        },
      ),
      await library.question(
        connection,
        "select kind, session_id % 2 as half, session_id from events order by id limit 1000",
        {
          name: unique("Pivot"),
          ...visualization("pivot", "kind", "session_id", { group_column: "half", combine: "sum", show_totals: true }),
        },
      ),
    ];
    const sum = await library.question(
      connection,
      "select sum(session_id)::text as total from (select session_id from events order by id limit 1000) as first",
      { name: unique("Sum") },
    );
    const dashboard = await library.dashboard([
      { question: total },
      { question: pivot, x: 6 },
      { question: sum, y: 4 },
    ]);
    const scripts: string[] = [];
    page.on("request", (request) => {
      scripts.push(request.url());
    });
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(card(page, total.name).getByText("9,007,199,254,740,993", { exact: true })).toBeVisible();
    const expected = BigInt(
      (await card(page, sum.name).getByRole("gridcell").first().textContent()) ?? "",
    ).toLocaleString("en-US");
    await expect(card(page, pivot.name).getByRole("row").last().getByRole("cell").last()).toHaveText(expected);
    expect(scripts.filter((url) => url.includes("ChartCanvas"))).toEqual([]);

    // The rows behind it, as PostgreSQL wrote them.
    await card(page, pivot.name).getByRole("button", { name: "Show as table" }).click();
    await expect(card(page, pivot.name).getByRole("grid")).toBeVisible();
    await card(page, pivot.name).getByRole("button", { name: "Show as pivot table" }).click();
    await expect(card(page, pivot.name).getByRole("table")).toBeVisible();
  });

  test("a pivot table of a cut result has no totals, and says why", async ({ page, library }) => {
    const connection = await library.connection({ row_limit: 10 });
    const question = await library.question(connection, sales, {
      name: unique("Sales"),
      ...visualization("pivot", "month", "revenue", { group_column: "category", combine: "sum", show_totals: true }),
    });
    const dashboard = await library.dashboard([{ question, width: 8, height: 5 }]);
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(card(page, question.name).getByText("There are no totals, because rows are missing.")).toBeVisible();
    await expect(card(page, question.name).getByText("Drawn from the first 10 rows, more exist")).toBeVisible();
    await expect(card(page, question.name).getByRole("rowheader", { name: "Total" })).toHaveCount(0);
  });

  test("every new kind of card fits a dashboard", async ({ page, library }) => {
    const connection = await library.connection();
    const grouped = { group_column: "category", combine: "sum", date_style: "month" };
    const add = (name: string, sql: string, changes: object) =>
      library.question(connection, sql, { name: unique(name), ...changes });
    const compared = `select sum(revenue) filter (where month = '2026-06-01') as june, sum(revenue) filter (where month = '2026-05-01') as may from monthly_sales`;
    const questions = [
      await add(
        "June",
        compared,
        visualization("kpi", null, "june", { compare_column: "may", number_prefix: "€", decimals: 0 }),
      ),
      await add("Lines", sales, visualization("line", "month", "revenue", { ...grouped, number_prefix: "€" })),
      await add(
        "Bars",
        sales,
        visualization("bar", "month", "revenue", {
          ...grouped,
          stacked: true,
          show_labels: true,
          number_style: "compact",
        }),
      ),
      await add(
        "Pivot",
        sales,
        visualization("pivot", "month", "revenue", { ...grouped, show_totals: true, decimals: 0 }),
      ),
    ];
    const places = [
      { width: 3, height: 5 },
      { x: 3, width: 9, height: 5 },
      { y: 5, width: 6, height: 6 },
      { x: 6, y: 5, width: 6, height: 6 },
    ];
    const dashboard = await library.dashboard(questions.map((question, index) => ({ question, ...places[index] })));
    await page.goto(`/dashboards/${dashboard.id}`);
    for (const { name } of questions) {
      await expect(card(page, name).getByRole("button", { name: "Show as table" })).toBeVisible();
    }
    await expect(page.getByRole("img", { name: /^(Line|Bar) chart/ })).toHaveCount(2);
    await screenshot(page, "dashboard-charts");
  });

  test.describe("with a German browser", () => {
    test.use({ locale: "de-DE" });

    test("numbers and dates are written the German way", async ({ page, library }) => {
      const question = await library.question(
        await library.connection(),
        "select date '2026-03-01' as day, 1234567.5 as total",
        {
          name: unique("German"),
          ...visualization("pivot", "day", "total"),
        },
      );
      await page.goto(`/questions/${question.id}`);
      await expect(page.getByRole("rowheader", { name: "1. März 2026" })).toBeVisible();
      await expect(page.getByRole("cell", { name: "1.234.567,5" })).toBeVisible();
    });
  });
});
