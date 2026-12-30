import type { Page } from "@playwright/test";

import { expectAccessible } from "../accessibility.ts";
import { expect, screenshot, test } from "../fixtures.ts";
import { chart, type Library, unique } from "../library.ts";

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
const monthly = {
  source: orders,
  joins: [customers],
  columns: [{ alias: "orders", column: "ordered_at", time_bucket: "month" }, { aggregate: "count" }],
  sorts: [{ column: 0 }],
  filters: [{ alias: "orders", column: "status", operator: "in", parameter: "states" }],
};
const states = { name: "states", label: "States", type: "text", default_value: null, multiple: true, required: false };

async function sales(library: Library, level: "explore" | "view" = "explore", numbers: Record<string, unknown> = {}) {
  const connection = await library.connection({ default_access: level });
  const question = await library.built(connection, monthly, {
    name: "Orders by month",
    parameters: [states],
    visualization: { ...chart("line", "ordered_at_month", "count").visualization, ...numbers },
  });
  const dashboard = await library.dashboard(
    [{ question, width: 12, height: 6, mappings: [{ parameter: "states", filter: "state" }] }],
    {
      name: unique("Shop"),
      filters: [{ name: "state", label: "State", type: "text", default_value: null, multiple: true }],
    },
  );
  return { connection, dashboard };
}

/** Goes to the last month with the keyboard, and asks what changed. */
async function ask(page: Page) {
  const parts = page.getByRole("region", { name: "Orders by month", exact: true }).getByRole("application");
  await parts.focus();
  await page.keyboard.press("ArrowRight");
  await page.keyboard.press("End");
  await page.keyboard.press("Enter");
  const item = page
    .getByRole("menu", { name: "Drill down into Jun 2026" })
    .getByRole("menuitem", { name: "What changed?" });
  await expect(item).toBeVisible();
  await screenshot(page, "changed-menu");
  await page.keyboard.press("ArrowDown");
  await expect(item).toBeFocused();
  await page.keyboard.press("Enter");
  return page.getByRole("dialog", { name: "What changed in Jun 2026?" });
}

/** What SQL says of two months, with the filter of the dashboard. */
async function counted(library: Library, connection: { id: string; name: string }, by: string, before: string) {
  const during = (month: string) => `ordered_at >= '${month}' and ordered_at < '${month}'::date + interval '1 month'`;
  const lines = (
    await library.export(
      connection,
      `
    select ${by}, count(*) filter (where ${during(before)}), count(*) filter (where ${during("2026-06-01")})
    from orders join customers on customers.id = customer_id
    where status in ('delivered', 'returned') and (${during(before)} or ${during("2026-06-01")}) group by 1`,
    )
  )
    .trim()
    .split("\n")
    .slice(1);
  return lines
    .map((line) => line.split(","))
    .map(([value = "", then = "0", now = "0"]) => ({ value, before: Number(then), now: Number(now) }));
}

const written = (value: number) => value.toLocaleString("en");
const signed = (value: number) =>
  `${value < 0 ? "−" : value > 0 ? "+" : ""}${written(Math.abs(value))} ${value < 0 ? "down" : value > 0 ? "up" : "same"}`;

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("a month is compared with the one before, by a few columns, with the filter of the dashboard", async ({
    page,
    library,
  }) => {
    const { connection, dashboard } = await sales(library);
    await page.goto(`/dashboards/${dashboard.id}?state=delivered&state=returned`);
    const dialog = await ask(page);
    await dialog.getByRole("tab", { name: "By country" }).click();
    const table = dialog.getByRole("table", { name: "Change by country" });
    const total = (all: { before: number; now: number }[]) =>
      all.reduce((sum, { before, now }) => ({ before: sum.before + before, now: sum.now + now }), {
        before: 0,
        now: 0,
      });
    const check = async (before: string, name: string) => {
      const all = await counted(library, connection, "country", before);
      const together = total(all);
      await expect(table.getByRole("row", { name: /^Total/ })).toHaveText(
        new RegExp(
          `^Total${written(together.before)}${written(together.now)}${signed(together.now - together.before).replace("+", "\\+")}$`,
        ),
      );
      await expect(table.getByRole("columnheader", { name })).toBeVisible();
      const [largest] = all.sort((a, b) => Math.abs(b.now - b.before) - Math.abs(a.now - a.before));
      const [first] = await table.getByRole("rowgroup").nth(1).getByRole("row").all();
      expect(first).toBeDefined();
      if (first !== undefined && largest !== undefined) {
        // Two values can have changed by as much.
        await expect(first).toContainText(written(Math.abs(largest.now - largest.before)));
      }
      return all;
    };
    const all = await check("2026-05-01", "May 2026");
    await expect(dialog.getByText("This shows where the numbers changed, not why.")).toBeVisible();
    await screenshot(page, "changed-country");

    const button = table.getByRole("button", { name: /show the rows of .*, Jun 2026$/ }).first();
    const [, count = "", value = ""] =
      /^([\d,]+): show the rows of (.*), Jun 2026$/.exec((await button.getAttribute("aria-label")) ?? "") ?? [];
    expect(all.find((each) => each.value === value)?.now).toBe(Number(count.replace(",", "")));
    await button.click();
    const rows = page.getByRole("dialog", { name: `The rows behind ${value}, Jun 2026` });
    await expect(rows.getByText(new RegExp(`^${count} rows?, `))).toBeVisible();
    await rows.getByRole("button", { name: "Close" }).last().click();
    await expect(button).toBeFocused();

    await dialog.getByLabel("Compare with").selectOption({ label: "Apr 2026" });
    await check("2026-04-01", "Apr 2026");
    await dialog.getByRole("button", { name: "Show all periods by country" }).click();
    await expect(page).toHaveURL(/\/questions\/build\?/);
    await expect(page.getByRole("img", { name: /^Stacked bar chart|^Bar chart/ })).toBeVisible();
    await screenshot(page, "changed-over-time");
  });

  test("another column can be chosen, and everybody can use the comparison", async ({ page, library }) => {
    const { dashboard } = await sales(library);
    await page.goto(`/dashboards/${dashboard.id}`);
    let dialog = await ask(page);
    await expect(dialog.getByRole("table")).toBeVisible();
    await dialog.getByLabel("Compare by").selectOption({ label: "customer id" });
    await expect(dialog.getByRole("tab", { name: "By customer id" })).toHaveAttribute("aria-selected", "true");
    await expect(dialog.getByRole("rowheader", { name: /^[\d,]+ others$/ })).toBeVisible();
    await screenshot(page, "changed-others");
    await expectAccessible(page, async () => {
      if ((await dialog.count()) === 0) {
        dialog = await ask(page);
      }
      await expect(dialog.getByRole("table")).toBeVisible();
    });
  });

  test("it fits a phone", async ({ page, library }) => {
    await page.setViewportSize({ width: 390, height: 844 });
    // As wide as an amount of money with thousands and cents.
    const { dashboard } = await sales(library, "explore", { number_prefix: "€10,", decimals: 2 });
    await page.goto(`/dashboards/${dashboard.id}`);
    const dialog = await ask(page);
    const table = dialog.getByRole("table");
    await expect(table).toBeVisible();
    const box = await table.boundingBox();
    expect((box?.x ?? 0) + (box?.width ?? 999)).toBeLessThanOrEqual(390);
    // Only the padding of a button stands out, so that its number is below the others.
    expect(await table.evaluate((all) => all.scrollWidth - all.clientWidth)).toBeLessThanOrEqual(4);
    const sideways = await dialog.evaluate(
      (all) =>
        [all, ...all.querySelectorAll("*")].filter(
          (each) =>
            /auto|scroll/.test(getComputedStyle(each).overflowX) &&
            each.scrollWidth > each.clientWidth &&
            each.contains(all.querySelector("table")),
        ).length,
    );
    expect(sideways).toBe(0);
    // The names are not broken between their letters to make room for the numbers.
    for (const name of await table.getByRole("rowheader").all()) {
      expect((await name.boundingBox())?.height).toBeLessThan(40);
    }
    await screenshot(page, "changed-phone");
  });
});

test.describe("as a viewer", () => {
  test.use({ role: "viewer" });

  test("nothing is offered", async ({ page, library }) => {
    const { dashboard } = await sales(library, "view");
    await page.goto(`/dashboards/${dashboard.id}`);
    const card = page.getByRole("region", { name: "Orders by month", exact: true });
    await expect(card.getByRole("img")).toBeVisible();
    await expect(card.getByRole("application")).toHaveAccessibleName(
      "Parts of the chart. The arrow keys go through them.",
    );
  });
});
