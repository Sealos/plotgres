import type { Page } from "@playwright/test";

import { expectAccessible } from "../accessibility.ts";
import { metadata } from "../environment.ts";
import { expect, screenshot, test } from "../fixtures.ts";
import { type Library, unique } from "../library.ts";
import { connect } from "../sample.ts";

/**
 * Purchases of the last 14 months up to today, in a schema of their own: the sample ends before today, so none of its months
 * is still going on. Fewer customers come back the longer ago they came first.
 */
async function purchases() {
  const { client, ...database } = await connect(metadata.login);
  const schema = unique("cohorts").replace(" ", "_");
  await client.query(`
    CREATE SCHEMA ${schema}; GRANT USAGE ON SCHEMA ${schema} TO reader;
    CREATE TABLE ${schema}.purchases (id integer GENERATED ALWAYS AS IDENTITY PRIMARY KEY, customer_id integer, bought_at timestamptz, country text);
    INSERT INTO ${schema}.purchases (customer_id, bought_at, country)
      SELECT began * 1000 + person,
        least(date_trunc('month', now(), 'UTC') + (later - began) * interval '1 month' + person % 27 * interval '1 day' + interval '9 hours', now() - interval '1 minute'),
        CASE WHEN person % 3 = 0 THEN 'Italy' ELSE 'Norway' END
      FROM generate_series(0, 13) AS began, generate_series(0, 13) AS later, generate_series(1, 60 + (began * 37) % 45) AS person
      WHERE later <= began AND (later = 0 OR (person * 7 + later * 13 + began * 5) % 100 < 58 - later * 3);
    INSERT INTO ${schema}.purchases (customer_id, bought_at) VALUES (NULL, now()), (1, NULL);
    GRANT SELECT ON ${schema}.purchases TO reader`);
  return {
    schema,
    [Symbol.asyncDispose]: async () => {
      await client.query(`DROP SCHEMA ${schema} CASCADE`);
      await database[Symbol.asyncDispose]();
    },
  };
}

const definition = (schema: string, filters: object[] = []) => ({
  source: { alias: "purchases", schema, table: "purchases" },
  columns: [],
  filters,
  cohort: {
    who: { alias: "purchases", column: "customer_id" },
    time: { alias: "purchases", column: "bought_at" },
    period: "month",
    periods: 12,
  },
});
const drawn = { visualization: { type: "cohort", series: [{ column: "percent", label: "" }] } };

/** What an answer of cohorts has once it is on the screen. */
const cohorts = (page: Page) =>
  page.getByRole("table").filter({ has: page.getByRole("rowheader", { name: "Average" }) });
const cells = async (page: Page, row: number) =>
  cohorts(page).getByRole("row").nth(row).getByRole("cell").allInnerTexts();

/** How many people came first in one month, and how many of them again a number of months later, from SQL that a person wrote. */
async function counted(
  library: Library,
  connection: { id: string },
  schema: string,
  ago: number,
  later: number,
  condition = "true",
) {
  const month = (months: number) => `date_trunc('month', now()) - ${String(months)} * interval '1 month'`;
  const text = await library.export(
    connection,
    `
    WITH firsts AS (SELECT customer_id, min(bought_at) AS first FROM ${schema}.purchases WHERE customer_id IS NOT NULL AND ${condition} GROUP BY 1)
    SELECT count(*), count(*) FILTER (WHERE EXISTS (SELECT FROM ${schema}.purchases p WHERE p.customer_id = f.customer_id AND ${condition}
      AND bought_at >= ${month(ago - later)} AND bought_at < ${month(ago - later - 1)}))
    FROM firsts f WHERE first >= ${month(ago)} AND first < ${month(ago - 1)}`,
  );
  return (text.trim().split("\r\n")[1] ?? "").split(",").map(Number) as [size: number, came: number];
}
const percent = ([size, came]: [number, number]) => `${String(Math.round((came / size) * 1000) / 10)}%`;

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("asks who comes back, without SQL, and saves it", async ({ page, library }) => {
    await using shop = await purchases();
    const connection = await library.connection({ default_access: "sql" });
    await page.goto(`/questions/build?connection=${connection.id}`);
    await page.getByRole("combobox", { name: "Search tables" }).fill(shop.schema);
    await page.getByRole("option", { name: /^purchases/ }).click();
    await page.getByRole("button", { name: "Show cohorts" }).click();
    await expect(page.getByRole("combobox", { name: "Who" })).toBeFocused();
    for (const [name, chosen] of [
      ["Who", "customer_id"],
      ["When they came", "bought_at"],
    ] as const) {
      await expect(
        page.getByRole("combobox", { name }).getByRole("option", { name: chosen, selected: true }),
      ).toBeAttached();
    }

    // The oldest cohort is above, and began 11 months ago. The last cell of each is this month.
    await expect(cohorts(page).getByRole("row")).toHaveCount(14);
    const [size, came] = await counted(library, connection, shop.schema, 11, 1);
    const oldest = await cells(page, 1);
    expect(oldest.slice(0, 3)).toEqual([String(size), "100%", percent([size, came])]);
    expect(oldest.at(-1)).toMatch(/, this month is not over yet$/);
    expect((await cells(page, 12)).slice(2).join("")).toBe("");
    await expect(
      page.getByText("Pale numbers are of a month that is not over yet. The averages leave them out."),
    ).toBeVisible();
    await expect(page.getByRole("button", { name: /Drill down/ })).toHaveCount(0);
    await screenshot(page, "cohorts-builder");

    await page.getByRole("combobox", { name: "Show" }).selectOption("Number of people");
    await expect(cohorts(page).getByRole("row").nth(1).getByRole("cell").nth(2)).toHaveText(String(came));
    await screenshot(page, "cohorts-numbers");
    await page.getByRole("combobox", { name: "Each" }).selectOption("week");
    await expect(page.getByRole("columnheader", { name: /First week/ })).toBeVisible();
    await page.getByRole("combobox", { name: "Each" }).selectOption("month");
    await expect(page.getByRole("columnheader", { name: /First month/ })).toBeVisible();
    await expectAccessible(page, async () => {
      await expect(
        page
          .getByRole("combobox", { name: "Who" })
          .or(page.getByRole("button", { name: "Change the question" }))
          .or(cohorts(page))
          .first(),
      ).toBeVisible();
    });

    await page.getByRole("tab", { name: "SQL" }).click();
    await expect(page.getByText("WITH visits AS")).toBeVisible();
    await page.getByRole("button", { name: "Save", exact: true }).click();
    const name = unique("Retention (cohorts)");
    await page.getByRole("textbox", { name: "Name" }).fill(name);
    await page.getByRole("button", { name: "Save question" }).click();
    await expect(page).toHaveURL(/\/questions\/[\da-f-]{36}$/);
    await page.reload();
    await expect(cohorts(page).getByRole("row").nth(1).getByRole("cell").nth(2)).toHaveText(String(came));

    // The rows come back without them.
    await page.getByRole("button", { name: "Remove cohorts" }).click();
    await expect(page.getByRole("grid")).toBeVisible();
    await expect(page.getByRole("button", { name: "Show cohorts" })).toBeVisible();
  });

  test("goes on in SQL with the same drawing, and as a line for each cohort", async ({ page, library }) => {
    await using shop = await purchases();
    const connection = await library.connection({ default_access: "sql" });
    const question = await library.built(connection, definition(shop.schema), { name: unique("Customers"), ...drawn });
    await page.goto(`/questions/${question.id}`);
    await expect(cohorts(page)).toBeVisible();
    const before = await cells(page, 3);
    await page.getByRole("radio", { name: "Line chart" }).check({ force: true });
    await expect(page.getByRole("img", { name: /^Line chart/ })).toBeVisible();
    await expect(page.getByText("Showing the newest 8 of 12 cohorts. The table has them all.")).toBeVisible();
    await expect(page.getByRole("radio", { name: "Pie chart" })).toHaveCount(0);
    await screenshot(page, "cohorts-lines");
    // The same person is in several months, so a point leads to no rows and to no comparison.
    await expect(page.getByRole("application")).toHaveAccessibleName(
      "Parts of the chart. The arrow keys go through them.",
    );
    await page.getByRole("radio", { name: "Cohorts" }).check({ force: true });
    await expect(cohorts(page)).toBeVisible();
    await page.getByRole("tab", { name: "SQL" }).click();
    await page.getByRole("button", { name: "Continue in SQL" }).click();
    await expect(page).toHaveURL(/\/questions\/new/);
    await page.getByRole("button", { name: "Run", exact: true }).click();
    await page.getByRole("tab", { name: "Chart" }).click();
    await expect(cohorts(page)).toBeVisible();
    // Only the builder knows that the periods are months.
    expect((await cells(page, 3)).map((text) => text.replace("this period", "this month"))).toEqual(before);
  });

  test("lines of cohorts on a dashboard lead to no rows and to no comparison", async ({ page, library }) => {
    await using shop = await purchases();
    const connection = await library.connection({ default_access: "explore" });
    const dashboard = await library.dashboard([
      {
        question: await library.built(connection, definition(shop.schema), {
          name: "Drawn as lines",
          visualization: {
            type: "line",
            x_column: "periods_later",
            group_column: "cohort",
            series: [{ column: "percent", label: "" }],
          },
        }),
        width: 12,
        height: 6,
      },
    ]);
    await page.goto(`/dashboards/${dashboard.id}`);
    await page.getByRole("region", { name: "Drawn as lines" }).getByRole("application").focus();
    await page.keyboard.press("ArrowRight");
    await page.keyboard.press("Enter");
    const menu = page.getByRole("menu", { name: /^Drill down/ });
    await expect(
      menu.getByText("This question shows retention (cohorts). There is no drill-down for that yet."),
    ).toBeVisible();
    await expect(menu.getByRole("menuitem")).toHaveCount(0);
    await page.keyboard.press("Escape");
    await expect(menu).toHaveCount(0);
  });

  test("filters of a dashboard choose cohorts by time, and people by everything else", async ({ page, library }) => {
    await using shop = await purchases();
    const connection = await library.connection({ default_access: "sql" });
    const field = (column: string) => ({ alias: "purchases", column });
    const question = await library.built(
      connection,
      definition(shop.schema, [
        { ...field("bought_at"), operator: "in_period", parameter: "days" },
        { ...field("country"), operator: "equals", parameter: "land" },
      ]),
      {
        name: "Customers who come back",
        ...drawn,
        parameters: [
          { name: "days", label: "Days", type: "period", default_value: null, required: false },
          { name: "land", label: "Country", type: "text", default_value: null, required: false },
        ],
      },
    );
    const dashboard = await library.dashboard(
      [
        {
          question,
          width: 12,
          height: 9,
          mappings: [
            { parameter: "days", filter: "days" },
            { parameter: "land", filter: "land" },
          ],
        },
      ],
      {
        name: unique("Customers"),
        filters: [
          { name: "days", label: "Days", type: "period", default_value: null },
          { name: "land", label: "Country", type: "text", default_value: null },
        ],
      },
    );
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(cohorts(page).getByRole("row")).toHaveCount(14);
    await screenshot(page, "cohorts-dashboard");
    await expectAccessible(page, async () => {
      await expect(cohorts(page)).toBeVisible();
    });
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(cohorts(page)).toBeVisible();
    await screenshot(page, "cohorts-phone");
    await page.setViewportSize({ width: 1280, height: 800 });

    // The month before the last one. Its cohort is the same as without the filter.
    const whole = await cells(page, 11);
    const start = new Date();
    start.setUTCMonth(start.getUTCMonth() - 1, 1);
    const day = start.toISOString().slice(0, 7);
    await page.goto(`/dashboards/${dashboard.id}?days=${day}-01..${day}-05`);
    await expect(cohorts(page).getByRole("row")).toHaveCount(3);
    expect(await cells(page, 1)).toEqual(whole.filter((text) => text !== ""));

    await page.goto(`/dashboards/${dashboard.id}?land=Italy`);
    await expect(cohorts(page).getByRole("row")).toHaveCount(14);
    const italian = await counted(library, connection, shop.schema, 11, 2, "country = 'Italy'");
    expect((await cells(page, 1)).slice(0, 4)).toEqual([
      String(italian[0]),
      "100%",
      expect.any(String),
      percent(italian),
    ]);
  });
});
