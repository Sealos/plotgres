import { expect, screenshot, test } from "../fixtures.ts";
import { unique } from "../library.ts";

test.use({ role: "editor" });

test("a question is compared with an earlier version and restored", async ({ page, library }) => {
  const connection = await library.connection({ default_access: "sql" });
  const question = await library.question(connection, "select 1 as n,\n  'old' as word\nfrom generate_series(1, 3)");
  await library.send("PUT", `/api/questions/${question.id}`, {
    connection_id: connection.id,
    name: `${question.name} new`,
    description: "Changed",
    kind: "sql",
    sql: "select 1 as n,\n  'new' as word\nfrom generate_series(1, 3)\nlimit 2",
    parameters: [],
    visualization: { type: "table" },
    version: 1,
  });
  await library.dashboard([{ question }]);
  await page.goto(`/questions/${question.id}`);
  await page.getByRole("button", { name: "More for this question" }).click();
  await page.getByRole("menuitem", { name: "Version history" }).click();
  const dialog = page.getByRole("dialog", { name: "Version history of" }); // It has the present name, which changes.
  await expect(dialog.getByRole("heading", { name: `${question.name} new` })).toBeVisible();
  await expect(dialog.getByText("SQL changed: 2 lines added, 1 removed")).toBeVisible();
  await expect(dialog.getByText("Created")).toBeVisible();
  await screenshot(page, "versions-question");

  await dialog.getByRole("button", { name: "Compare version 1" }).click();
  const lines = dialog.getByRole("region", { name: "Changed lines of the SQL" });
  await expect(lines.getByText("'old' as word")).toBeVisible();
  await expect(lines.getByText("limit 2")).toBeVisible();
  await screenshot(page, "versions-lines");

  await dialog.getByRole("button", { name: "Restore version 1" }).click();
  const confirm = page.getByRole("alertdialog");
  await expect(confirm.getByText("1 dashboard shows this question")).toBeVisible();
  await confirm.getByRole("button", { name: "Restore" }).click();
  await expect(dialog.getByText("restored from version 1")).toBeVisible();
  await dialog.getByRole("button", { name: "Close" }).click();
  await expect(page.getByRole("heading", { level: 1, name: question.name, exact: true })).toBeVisible();
  await expect(page.getByRole("gridcell", { name: "old" }).first()).toBeVisible();
});

test("a dashboard gets a card back", async ({ page, library }) => {
  const connection = await library.connection({ default_access: "sql" });
  const hidden = await library.connection({ default_access: "none" });
  const [kept, secret] = [
    await library.question(connection, "select 5 as five"),
    await library.question(hidden, "select 6"),
  ];
  const board = await library.dashboard([
    { question: kept, title: "Five" },
    { question: secret, title: "Six", y: 4 },
  ]);
  const name = unique("Renamed");
  await library.send("PUT", `/api/dashboards/${board.id}`, {
    name,
    description: "",
    refresh_seconds: null,
    cards: [],
    version: 1,
  });
  await page.goto(`/dashboards/${board.id}`);
  await page.getByRole("button", { name: "More for this dashboard" }).click();
  await page.getByRole("menuitem", { name: "Version history" }).click();
  const dialog = page.getByRole("dialog", { name: "Version history of" });
  await expect(dialog.getByText("Card “Five” removed")).toBeVisible();
  await expect(dialog.getByText("A card that you cannot see removed")).toBeVisible();
  await expect(dialog.getByText("Six")).toHaveCount(0);
  await dialog.getByRole("button", { name: "Restore version 1" }).click();
  await expect(page.getByRole("alertdialog").getByText("A card that you cannot see")).toBeVisible();
  await screenshot(page, "versions-restore");
  await page.getByRole("alertdialog").getByRole("button", { name: "Restore" }).click();
  await expect(dialog.getByText("Restored, but without this:")).toBeVisible();
  await dialog.getByRole("button", { name: "Close" }).click();
  await expect(page.getByRole("heading", { level: 1, name: board.name })).toBeVisible();
  await expect(page.getByRole("region", { name: "Five" })).toBeVisible();
});
