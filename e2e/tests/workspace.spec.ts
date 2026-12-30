import { readFile } from "node:fs/promises";

import type { Locator, Page } from "@playwright/test";

import { sample } from "../environment.ts";
import { expect, screenshot, test } from "../fixtures.ts";
import { chart, unique } from "../library.ts";
import { connect } from "../sample.ts";

test.use({ role: "administrator" });

const editorOf = (page: Page) => page.getByRole("textbox", { name: /^SQL of/ });

/** Replaces the SQL in the editor. */
async function write(page: Page, sql: string) {
  await editorOf(page).click();
  await page.keyboard.press("ControlOrMeta+a");
  await page.keyboard.insertText(sql);
}
const run = (page: Page) => page.getByRole("button", { name: "Run", exact: true }).click();

async function startOn(page: Page, connection: { id: string }) {
  await page.goto(`/questions/new?connection=${connection.id}`);
  await expect(editorOf(page)).toBeFocused();
}

test("an error points to its place in the SQL", async ({ page, library }) => {
  await startOn(page, await library.connection());
  await write(page, "select id\nfrom ordrs");
  await run(page);
  const result = page.getByRole("region", { name: "Result" });
  await expect(result.getByText('relation "ordrs" does not exist')).toBeVisible();
  await screenshot(page, "workspace-error");
  await page.getByRole("button", { name: "Go to the error" }).click();
  await expect(editorOf(page)).toBeFocused();
  // The cursor is at the wrong name.
  await page.keyboard.press("ControlOrMeta+Shift+ArrowRight");
  await page.keyboard.insertText("orders");
  await page.keyboard.press("ControlOrMeta+Enter");
  await expect(page.getByText(/^20,000 rows in/)).toBeVisible();
});

test("the values of a column are suggested while its string is written", async ({ page, library }) => {
  const connection = await library.connection();
  await startOn(page, connection);
  const editor = editorOf(page);
  const list = page.getByRole("listbox");
  // The schema has to be there.
  await expect(page.getByRole("treeitem", { name: /^orders/ })).toBeVisible();

  // An enum keeps its order, and nobody has to ask for the list.
  await editor.click();
  await page.keyboard.type("select count(*) from orders where status = '");
  await expect(list.getByRole("option")).toHaveText([
    "pending",
    "paid",
    "shipped",
    "delivered",
    "returned",
    "cancelled",
  ]);
  await expect(page.getByText("Allowed by the type public.order_status")).toBeVisible();
  await screenshot(page, "workspace-values");
  await page.keyboard.type("ret");
  await expect(list.getByRole("option")).toHaveText(["returned"]);
  await page.keyboard.press("Tab");
  await expect(editor).toHaveText(/where status = 'returned'$/);

  // The countries are only in the data.
  await write(page, "");
  await page.keyboard.type("select count(*) from customers c where c.country in ('");
  await expect(page.getByText(/^One of the most common values/)).toBeVisible();
  await expect(list.getByRole("option").first()).toHaveAttribute("aria-selected", "true");
  await screenshot(page, "workspace-common-values");
  await page.keyboard.press("Escape");

  // Nothing opens where people write what they want.
  await write(page, "");
  const asked = page.waitForResponse((response) => response.url().endsWith("/column-values"));
  await page.keyboard.type("select * from customers where email = 'a");
  expect(await (await asked).json()).toEqual({ values: [] });
  await expect(list).toBeHidden();
});

test("the message after saving covers neither the chart nor the buttons, and goes away", async ({ page, library }) => {
  const question = await library.question(
    await library.connection(),
    "select 'n' || n as name, n from generate_series(1, 5) as n",
    chart("bar", "name", "n"),
  );
  await page.goto(`/questions/${question.id}`);
  const drawing = page.getByRole("list", { name: /^Bar chart/ });
  await expect(drawing).toBeVisible();
  await editorOf(page).click();
  await page.keyboard.press("ControlOrMeta+End");
  await page.keyboard.insertText(" -- all");
  const save = page.getByRole("button", { name: "Save", exact: true });
  await save.click();
  const message = page.getByRole("button", { name: "Dismiss" });
  await expect(message).toBeVisible();
  await expect(page.getByText(`${question.name} was saved.`).first()).toBeVisible();
  const boxOf = async (target: Locator) => {
    const box = await target.boundingBox();
    if (box === null) {
      throw new Error("It is not on the screen");
    }
    return box;
  };
  const covering = await boxOf(message);
  expect(covering.y + covering.height).toBeLessThan((await boxOf(drawing)).y);
  expect(covering.x + covering.width).toBeLessThan((await boxOf(save)).x);
  // Opening a dialog gives it no more time.
  await page.getByRole("button", { name: "Recent queries", exact: true }).click();
  await expect(page.getByRole("dialog")).toBeVisible();
  await expect(message).toBeHidden({ timeout: 6500 });
});

test("cancelling a query stops it in PostgreSQL", async ({ page, library }) => {
  await using database = await connect(sample.reader);
  const marker = unique("cancel").replace(" ", "_");
  const active = async () => {
    const { rows } = await database.client.query<{ count: number }>(
      "SELECT count(*)::int FROM pg_stat_activity WHERE state = 'active' AND pid <> pg_backend_pid() AND query LIKE $1",
      [`%${marker}%`],
    );
    return rows[0]?.count;
  };
  await startOn(page, await library.connection());
  await write(page, `select pg_sleep(60) as ${marker}`);
  await run(page);
  await expect.poll(active).toBe(1);
  await page.getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByText(/^Cancelled after/)).toBeVisible();
  await expect.poll(active).toBe(0);

  // PostgreSQL can be done a moment before the history has the outcome.
  await expect
    .poll(async () => {
      const { executions } = await library.send<{ executions: { sql: string | null; status: string }[] }>(
        "GET",
        "/api/executions",
      );
      return executions.find(({ sql }) => sql?.includes(marker))?.status;
    })
    .toBe("canceled");
  await page.getByRole("button", { name: "Recent queries", exact: true }).click();
  await expect(page.getByRole("listitem").filter({ hasText: marker })).toContainText("Cancelled");
});

test("a result with 100,000 rows can be used at once", async ({ page, library }) => {
  await startOn(page, await library.connection());
  await write(page, "select id, session_id, kind, occurred_at from events order by id limit 100000");
  await run(page);
  await expect(page.getByText(/^100,000 rows in/)).toBeVisible();
  await page.getByRole("gridcell").first().click();
  const started = Date.now();
  await page.keyboard.press("ControlOrMeta+End");
  await expect(page.getByRole("rowheader", { name: "100000" })).toBeVisible();
  expect(Date.now() - started).toBeLessThan(2000);
  // Only what is in view is in the page.
  expect(await page.getByRole("row").count()).toBeLessThan(100);
  await screenshot(page, "workspace-table");
});

test("parameters, the plan and the export belong to the same query", async ({ page, library }) => {
  await startOn(page, await library.connection());
  await write(page, "select id, status from orders where id <= {{most}} order by id");
  await page.getByRole("button", { name: "Parameters" }).click();
  await page.getByLabel("Type").selectOption("Whole number");
  await page.getByLabel("Required").check();
  await page.getByRole("button", { name: "Done" }).click();
  await run(page);
  await expect(page.getByText("Enter a value.")).toBeVisible();
  await page.getByLabel("most").fill("3");
  await page.getByLabel("most").press("Enter");
  await expect(page.getByText(/^3 rows in/)).toBeVisible();

  await page.getByRole("button", { name: "Explain" }).click();
  await page.getByRole("menuitem", { name: /^Explain Shows/ }).click();
  await expect(page.getByText("Estimates only. The query did not run.")).toBeVisible();
  await expect(page.getByRole("table", { name: "Steps of the plan" })).toContainText("orders");
  await page.getByRole("button", { name: "Explain" }).click();
  await page.getByRole("menuitem", { name: /ANALYZE/ }).click();
  await expect(page.getByText("Measured with ANALYZE, which ran the query.")).toBeVisible();
  await screenshot(page, "workspace-plan");
  // The result is still there.
  await page.getByRole("tab", { name: "Table" }).click();
  await expect(page.getByText(/^3 rows in/)).toBeVisible();

  const downloading = page.waitForEvent("download");
  await page.getByRole("button", { name: "Export as CSV" }).click();
  const download = await downloading;
  expect(download.suggestedFilename()).toBe("result.csv");
  expect((await readFile(await download.path(), "utf8")).split("\r\n").map((line) => line.split(",")[0])).toEqual([
    "id",
    "1",
    "2",
    "3",
    "",
  ]);
});

test("rows are marked or gone once the screen is about something else", async ({ page, library }) => {
  const connection = await library.connection();
  const other = await library.connection();
  const question = await library.question(connection, "select 1 as first");
  await page.goto(`/questions/${question.id}`);
  await expect(page.getByRole("gridcell", { name: "1" })).toBeVisible();
  await write(page, "select 2 as mine");
  await expect(page.getByText("Rows of an earlier query")).toBeVisible();
  await run(page);
  await expect(page.getByRole("gridcell", { name: "2" })).toBeVisible();
  await expect(page.getByText("Rows of an earlier query")).toBeHidden();
  await page.getByRole("button", { name: "More for this question" }).click();
  await page.getByRole("menuitem", { name: "Discard changes" }).click();
  await expect(page.getByText("Rows of an earlier query")).toBeVisible();
  await screenshot(page, "question-earlier-rows");
  await page.getByLabel("Connection", { exact: true }).selectOption(other.name);
  await expect(page.getByText("No result yet")).toBeVisible();
});

test("ANALYZE cannot change data, even if the role may", async ({ page, library }) => {
  await startOn(page, await library.connection({ username: sample.writer.user, password: sample.writer.password }));
  await write(page, "delete from orders");
  await page.getByRole("button", { name: "Explain" }).click();
  await page.getByRole("menuitem", { name: /ANALYZE/ }).click();
  await expect(page.getByRole("region", { name: "Result" })).toContainText("read-only transaction");
});

test("unsaved SQL survives a reload, and saving over someone else's version is a choice", async ({
  page,
  library,
  browserErrors,
}) => {
  browserErrors.expect(/status of 409/);
  const connection = await library.connection();
  const question = await library.question(connection, "select 1 as first");
  await page.goto(`/questions/${question.id}`);
  await expect(page.getByText(/^1 row in/)).toBeVisible();
  await write(page, "select 2 as mine");
  await expect(page.getByText("Not saved")).toBeVisible();
  await page.reload();
  await expect(editorOf(page)).toContainText("select 2 as mine");

  const stored = await library.send<{ version: number }>("GET", `/api/questions/${question.id}`);
  await library.send("PUT", `/api/questions/${question.id}`, {
    connection_id: connection.id,
    name: question.name,
    description: "",
    kind: "sql",
    sql: "select 3 as theirs",
    parameters: [],
    visualization: { type: "table" },
    version: stored.version,
  });
  await page.getByRole("button", { name: "Save", exact: true }).click();
  const dialog = page.getByRole("alertdialog", { name: "Someone else saved a newer version" });
  await dialog.getByText("SQL of the newer version").click();
  await expect(dialog.getByText("select 3 as theirs")).toBeVisible();
  await screenshot(page, "question-conflict");
  await dialog.getByRole("button", { name: "Save mine as a new question" }).click();
  await expect(page.getByRole("heading", { name: `${question.name} (copy)` })).toBeVisible();
  await expect(editorOf(page)).toContainText("select 2 as mine");
  await page.goto(`/questions/${question.id}`);
  await expect(editorOf(page)).toContainText("select 3 as theirs");

  await page.getByRole("button", { name: "More for this question" }).click();
  await page.getByRole("menuitem", { name: "Delete" }).click();
  await page.getByRole("button", { name: "Delete question" }).click();
  await expect(page).toHaveURL(/\/questions$/);
  await expect(page.getByRole("link", { name: question.name, exact: true })).toHaveCount(0);
});

test("unsaved SQL of a question that someone deleted becomes a new question", async ({
  page,
  library,
  browserErrors,
}) => {
  browserErrors.expect(/status of 404/);
  const question = await library.question(await library.connection(), "select 1 as first");
  await page.goto(`/questions/${question.id}`);
  await expect(page.getByText(/^1 row in/)).toBeVisible();
  await write(page, "select 2 as mine");
  await expect(page.getByText("Not saved")).toBeVisible();
  await library.send("DELETE", `/api/questions/${question.id}`);
  await page.reload();
  await expect(page.getByRole("heading", { name: "Not found" })).toBeVisible();
  await screenshot(page, "question-deleted");
  await page.getByRole("link", { name: "Questions", exact: true }).click();
  await page
    .getByRole("region", { name: `Your unsaved SQL of ${question.name}` })
    .getByRole("link", { name: "Continue as a new question" })
    .click();
  await expect(editorOf(page)).toContainText("select 2 as mine");
  await page.getByRole("button", { name: "Save", exact: true }).click();
  await page.getByRole("button", { name: "Save question" }).click();
  await expect(page).toHaveURL(/\/questions\/[\da-f-]{36}$/);
  expect(
    await page.evaluate(() => Object.keys(sessionStorage).filter((key) => key.startsWith("plotgres.draft"))),
  ).toEqual([]);
});

test.describe("with reduced motion", () => {
  test.use({ contextOptions: { reducedMotion: "reduce" } });

  test("each series of a chart has its own colour", async ({ page, library }) => {
    const question = await library.question(
      await library.connection(),
      "select x, x + 3 as a, x + 6 as b, x + 9 as c from generate_series(1, 5) as x",
      chart("bar", "x", "a", "b", "c"),
    );
    await page.goto(`/questions/${question.id}`);
    const drawing = page.getByRole("img", { name: /^Bar chart of a, b, c/ });
    await expect(drawing).toBeVisible();
    const colours = () =>
      drawing.evaluate((element) => {
        const canvas = element.querySelector("canvas");
        const pixels = canvas?.getContext("2d")?.getImageData(0, 0, canvas.width, canvas.height).data ?? [];
        const counts = new Map<string, number>();
        for (let index = 0; index < pixels.length; index += 4) {
          const [red = 0, green = 0, blue = 0, opacity = 0] = pixels.slice(index, index + 4);
          // Without the greys of the axes and the text.
          if (opacity === 255 && Math.max(red, green, blue) - Math.min(red, green, blue) > 60) {
            const colour = [red, green, blue].join(" ");
            counts.set(colour, (counts.get(colour) ?? 0) + 1);
          }
        }
        return [...counts.values()].filter((count) => count > 500).length;
      });
    await expect.poll(colours).toBe(3);
  });
});
