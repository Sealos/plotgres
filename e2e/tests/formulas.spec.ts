import { readFile } from "node:fs/promises";

import type { Page } from "@playwright/test";

import { expectAccessible } from "../accessibility.ts";
import { expect, screenshot, test } from "../fixtures.ts";
import { type Library, listed, unique } from "../library.ts";

const panel = (page: Page) => page.getByRole("region", { name: "Question", exact: true });

/** Chooses something from the list behind a button, with the keyboard. */
async function add(page: Page, button: string, text: string) {
  await page.getByRole("button", { name: button }).press("Enter");
  const search = page.getByRole("combobox", { name: button });
  await expect(search).toBeFocused();
  await search.fill(text);
  await search.press("Enter");
  await expect(search).toBeHidden();
}

async function exported(page: Page) {
  const downloading = page.waitForEvent("download");
  await page.getByRole("button", { name: "Export as CSV" }).click();
  return (await readFile(await (await downloading).path(), "utf8")).split("\r\n").slice(1);
}

const written = async (library: Library, connection: { id: string }, sql: string) =>
  (await library.export(connection, sql)).split("\r\n").slice(1);

async function startWith(page: Page, connection: { id: string }, name: string) {
  await page.goto(`/questions/build?connection=${connection.id}`);
  const search = page.getByRole("combobox", { name: "Search tables" });
  await expect(search).toBeFocused();
  await search.fill(name);
  await page.getByRole("option", { name: new RegExp(`^${name}`) }).click();
  await expect(page.getByText(/ rows? in /)).toBeVisible();
}

async function save(page: Page, name: string) {
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await page.getByRole("textbox", { name: "Name" }).fill(name);
  await page.getByRole("button", { name: "Save question" }).click();
  await expect(page).toHaveURL(/\/questions\/[\da-f-]{36}$/);
}

test.describe("someone who does not write SQL", () => {
  test.use({ role: "editor" });

  test("calculates between columns, joins filters with or, and asks about the answer", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "explore" });
    const [first, second] = [unique("Revenue by product"), unique("Best products")];
    await startWith(page, connection, "order_lines");
    await expect(panel(page).getByRole("heading", { name: "Formulas" })).toHaveCount(0);

    await test.step("a price times a quantity, with the keyboard", async () => {
      await add(page, "Add a calculation", "New formula");
      await expect(page.getByRole("combobox", { name: "Value 1" })).toBeFocused();
      await expect(panel(page).getByRole("button", { name: /^quantity_times_unit_price/ })).toBeVisible();
      await page.getByRole("button", { name: "Another value" }).press("Enter");
      await page.getByRole("textbox", { name: "Number of value 3" }).fill("1.19");
      await page.getByRole("textbox", { name: "Name", exact: true }).fill("gross");
      await expect(page.getByRole("columnheader", { name: /^Sum of gross/ })).toBeVisible();
      await screenshot(page, "formula");
      await add(page, "Add a group", "product_id");
      await expect(page.getByRole("columnheader", { name: /^product_id/ })).toBeVisible();
    });

    await test.step("one filter or another", async () => {
      await add(page, "Add a filter", "quantity");
      await page.getByRole("combobox", { name: "Condition" }).selectOption("greater_or_equal");
      await page.getByRole("textbox", { name: "Value", exact: true }).fill("3");
      await add(page, "Or another filter", "gross");
      await page.getByRole("combobox", { name: "Condition" }).selectOption("greater");
      await page.getByRole("textbox", { name: "Value", exact: true }).fill("500");
      await add(page, "Add a filter", "line_number");
      await page.getByRole("combobox", { name: "Condition" }).selectOption("less_or_equal");
      await page.getByRole("textbox", { name: "Value", exact: true }).fill("1");
      await expect(page.getByRole("group", { name: "Filters joined with or" }).getByRole("listitem")).toHaveCount(2);
      await page.getByRole("tab", { name: "SQL" }).click();
      await expect(page.getByRole("group", { name: "SQL" })).toContainText(
        "(quantity >= 3 OR quantity * unit_price * 1.19 > 500)\n  AND line_number <= 1",
      );
      await screenshot(page, "filters-with-or");
      await page.getByRole("tab", { name: "Table" }).click();
      expect((await exported(page)).toSorted()).toEqual(
        (
          await written(
            library,
            connection,
            `
        select product_id, sum(quantity * unit_price * 1.19) from order_lines
        where (quantity >= 3 or quantity * unit_price * 1.19 > 500) and line_number = 1 group by 1`,
          )
        ).toSorted(),
      );
      await page.getByRole("combobox", { name: "Rows have to match" }).selectOption("any");
      await expect(page.getByRole("group", { name: "Filters joined with and" })).toBeVisible();
      await page.getByRole("combobox", { name: "Rows have to match" }).selectOption("all");
      await save(page, first);
    });

    await test.step("another question starts from it", async () => {
      await startWith(page, connection, first);
      await expect(panel(page).getByText("question", { exact: true })).toBeVisible();
      await page.getByRole("button", { name: "Add a table" }).click();
      await page.getByRole("option", { name: /^products at most one for each row/ }).click();
      await expect(page.getByRole("columnheader", { name: /^sku/ })).toBeVisible();
      await add(page, "Add a calculation", "sum_gross");
      await add(page, "Add a group", "category");
      await expect(page.getByText(/^\d+ rows in/)).toBeVisible();
      await page.getByRole("tab", { name: "SQL" }).click();
      await expect(page.getByRole("group", { name: "SQL" })).toContainText("FROM (\n    SELECT\n      product_id,");
      await expect(page.getByRole("group", { name: "SQL" })).toContainText(/GROUP BY 1\nORDER BY/);
      await screenshot(page, "question-as-source");
      await page.getByRole("tab", { name: "Table" }).click();
      expect((await exported(page)).toSorted()).toEqual(
        (
          await written(
            library,
            connection,
            `
        select p.category, sum(l.quantity * l.unit_price * 1.19) from order_lines l join products p on p.id = l.product_id
        where (l.quantity >= 3 or l.quantity * l.unit_price * 1.19 > 500) and l.line_number = 1 group by 1`,
          )
        ).toSorted(),
      );
      await save(page, second);
    });

    await test.step("whoever changes the first one learns of the second", async () => {
      await page.goto(listed("questions", first));
      await page.getByRole("table", { name: "Questions" }).getByRole("link", { name: first }).click();
      await expect(page.getByText(/ rows? in /)).toBeVisible();
      await page.getByRole("button", { name: /^Remove Sum of gross/ }).click();
      await expect(
        page.getByText(`1 question reads the result of this one, by the names of its columns: ${second}.`),
      ).toBeVisible();
    });
  });

  test("is told when the other question cannot be used, and learns nothing of a private one", async ({
    page,
    library,
    browserErrors,
  }) => {
    const connection = await library.connection({ default_access: "explore" });
    const orders = { alias: "orders", schema: "public", table: "orders" };
    const count = { source: orders, columns: [{ aggregate: "count" }] };
    const source = await library.built(connection, count);
    const secret = await library.built(connection, count, { name: unique("Secret plans"), folder_id: "personal" });
    const reader = await library.built(connection, {
      source: { alias: "s", question_id: source.id },
      columns: [{ alias: "s", column: "count" }],
    });
    await library.send("POST", "/api/library/archive", { items: [{ kind: "question", id: source.id }] });
    browserErrors.expect(/status of 422/);
    await page.goto(`/questions/${reader.id}`);
    await expect(
      panel(page).getByText("The question that is read here does not exist, or you cannot see it.").first(),
    ).toBeVisible();
    await page.getByRole("button", { name: "Change the table" }).click();
    await page.getByRole("combobox", { name: "Search tables" }).fill("Secret plans");
    await expect(page.getByText(/^Nothing has/)).toBeVisible();
    await expect(page.getByText(secret.name)).toHaveCount(0);
  });
});

test.describe("on a phone", () => {
  test.use({ role: "editor", viewport: { width: 390, height: 844 }, hasTouch: true });

  test("formulas and groups of filters fit, and everybody can use them", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "explore" });
    const lines = { alias: "order_lines", schema: "public", table: "order_lines" };
    const field = (column: string) => ({ alias: "order_lines", column });
    const question = await library.built(connection, {
      source: lines,
      formulas: [
        {
          name: "gross",
          operands: [
            field("quantity"),
            { operator: "times", ...field("unit_price") },
            { operator: "times", number: "1.19" },
          ],
        },
      ],
      columns: [field("product_id"), { formula: "gross", aggregate: "sum" }],
      filters: [
        { ...field("quantity"), operator: "greater", operands: ["3"], group: 1 },
        { formula: "gross", operator: "greater", operands: ["500"], group: 1 },
        { ...field("line_number"), operator: "equals", operands: ["1"] },
      ],
    });
    await page.goto(`/questions/${question.id}`);
    await page.getByRole("button", { name: "Change" }).click();
    await panel(page)
      .getByRole("button", { name: /^gross = / })
      .click();
    await expect(page.getByRole("combobox", { name: "Value 2", exact: true })).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
    await screenshot(page, "formula-phone");
    await expectAccessible(page, async () => {
      await expect(page.getByRole("combobox", { name: "Value 2", exact: true })).toBeVisible();
    });
    await panel(page)
      .getByRole("button", { name: /^gross is more than 500/ })
      .click();
    await screenshot(page, "filters-with-or-phone");
    await expectAccessible(page, async () => {
      await expect(page.getByRole("combobox", { name: "Condition" })).toBeVisible();
    });
  });
});
