import type { Page } from "@playwright/test";

import { expect, screenshot, test } from "../fixtures.ts";
import { unique } from "../library.ts";

const phone = { width: 390, height: 844 };
const newName = (name: string) => unique(name).replaceAll(" ", "_");

const paste = (page: Page, text: string) => page.getByLabel("Cells", { exact: true }).fill(text);

const goals = "Kunde\tZiel\tSeit\tPLZ\n1\t1.234,50\t24.12.2025\t01067\n2\t900\t1.2.2026\t80331\n3\t\t15.3.2026\t20095";

test.describe("as an editor", () => {
  test.use({ role: "editor" });

  test("cells of a spreadsheet are used like a table, with and without SQL", async ({
    page,
    library,
    browserErrors,
  }) => {
    const connection = await library.connection({ default_access: "sql" });
    const name = newName("goals");
    await page.goto("/lists");
    await page.getByRole("button", { name: "New lookup table" }).click();
    const dialog = page.getByRole("dialog", { name: "New lookup table" });
    await paste(page, goals);
    const preview = dialog.getByRole("region", { name: "Preview" });
    await expect(preview.getByRole("row")).toHaveCount(4);
    // The way of a German spreadsheet is understood, and zeros in front stay.
    await expect(preview.getByRole("row").nth(1)).toContainText(/1\s*1234\.50\s*2025-12-24\s*01067/);
    await expect(dialog.getByLabel("Type of Ziel")).toHaveValue("number");
    await expect(dialog.getByLabel("Type of PLZ")).toHaveValue("text");
    await expect(dialog.getByLabel("Numbers are written")).toHaveValue("comma");
    await dialog.getByLabel("Name", { exact: true }).fill(name);
    await dialog.getByLabel("Connection").selectOption(connection.name);
    await screenshot(page, "lists-new", { fullPage: false });
    await page.setViewportSize(phone);
    await screenshot(page, "lists-new-phone", { fullPage: false });
    await page.setViewportSize({ width: 1280, height: 720 });
    await dialog.getByRole("button", { name: "Save lookup table" }).click();
    await expect(dialog).toBeHidden();
    await page.getByRole("searchbox", { name: "Search lookup tables" }).fill(name);
    await page.getByRole("button", { name, exact: true }).click();
    await expect(page.getByRole("region", { name: `Rows of ${name}` }).getByRole("row")).toHaveCount(4);
    await screenshot(page, "lists-rows", { fullPage: false });
    await page.getByRole("dialog").getByRole("button", { name: "Close" }).click();

    // The editor suggests it, and it is read like a table.
    await page.goto(`/questions/new?connection=${connection.id}`);
    const editor = page.getByRole("textbox", { name: /^SQL of/ });
    await editor.click();
    await page.keyboard.type(`select c.name, g."Ziel" from {{list:${name.slice(0, 9)}`);
    await expect(page.getByRole("option", { name: `${name}}}` })).toBeVisible();
    await screenshot(page, "lists-suggested", { fullPage: false });
    await page.keyboard.press("Enter");
    await page.keyboard.type(' g join customers c on c.id = g."Kunde" order by g."Kunde"');
    await page.keyboard.press("Escape");
    await page.getByRole("button", { name: /^Run/ }).click();
    await expect(page.getByText(/^3 rows in/)).toBeVisible();
    await expect(page.getByRole("grid")).toContainText("1234.50");
    await screenshot(page, "lists-in-sql", { fullPage: false });

    // Without SQL, it filters customers and stands beside them.
    await page.goto(`/questions/build?connection=${connection.id}`);
    await page.getByRole("option", { name: /^customers/ }).click();
    await page.getByRole("button", { name: "Add a filter" }).click();
    await page.getByRole("option", { name: /^id/ }).first().click();
    await page.getByLabel("Condition").selectOption({ label: "is in a list" });
    await page.getByLabel("List", { exact: true }).selectOption(name);
    await expect(page.getByLabel("Column of the list")).toHaveValue("Kunde");
    await expect(page.getByText(/^3 rows in/)).toBeVisible();
    await screenshot(page, "lists-filter", { fullPage: false });
    await page.getByRole("button", { name: "Add a table" }).click();
    await page.getByRole("combobox", { name: "Add a table" }).fill(name);
    await page.getByRole("option", { name: `${name} lookup table` }).click();
    await page.getByLabel("Where customers").selectOption("id");
    await page.getByLabel(`is the same as ${name}`).selectOption("Kunde");
    await expect(page.getByText("At most one for each row of customers.")).toBeVisible();
    await page.getByRole("tab", { name: "SQL" }).click();
    await expect(page.getByRole("tabpanel")).toContainText(`LEFT JOIN {{list:${name}}}`);
    await expect(page.getByRole("tabpanel")).not.toContainText("1234.50");
    await screenshot(page, "lists-joined", { fullPage: false });
    await page.getByRole("button", { name: /^Save/ }).first().click();
    const save = page.getByRole("dialog");
    const question = unique("Customers with goals");
    await save.getByLabel("Name", { exact: true }).fill(question);
    await save.getByRole("button", { name: /^Save/ }).click();
    await expect(page).toHaveURL(/\/questions\/[0-9a-f-]{36}/);

    // It is replaced by pasting again, and deleting it names the question.
    const address = page.url();
    await page.goto("/lists");
    await page.getByRole("searchbox", { name: "Search lookup tables" }).fill(name);
    const act = async (what: string) => {
      await page.getByRole("button", { name: `Actions for ${name}` }).click();
      await page.getByRole("menuitem", { name: what }).click();
    };
    await act("Replace");
    await paste(page, "Kunde\tZiel\n5\t10,5");
    await expect(page.getByText(/Seit, PLZ are not there any more/)).toBeVisible();
    await page.getByRole("button", { name: "Replace lookup table" }).click();
    await expect(page.getByRole("dialog")).toBeHidden();
    await act("Delete");
    await expect(page.getByRole("alertdialog")).toContainText(question);
    await screenshot(page, "lists-delete", { fullPage: false });
    browserErrors.expect(/status of 422/); // Its question does not run without it.
    await page.getByRole("alertdialog").getByRole("button", { name: "Delete lookup table" }).click();
    await expect(page.getByRole("alertdialog")).toBeHidden();
    await page.goto(address);
    await expect(
      page.getByText(new RegExp(`The list ${name} does not exist on this connection`)).first(),
    ).toBeVisible();
  });

  test("what does not fit is named, and a value that can mean two things is asked about", async ({ page, library }) => {
    await library.connection({ default_access: "explore" });
    await page.goto("/lists");
    await page.getByRole("button", { name: "New lookup table" }).click();
    await paste(page, "Ort\tMenge\nBonn\t1.234\nKiel\t2.500");
    await expect(page.getByText(/Row 2, Menge: “1\.234” can mean 1\.234 or 1234/)).toBeVisible();
    await expect(page.getByRole("button", { name: "Save lookup table" })).toBeDisabled();
    await screenshot(page, "lists-unclear", { fullPage: false });
    await page.getByLabel("Numbers are written").selectOption("comma");
    await expect(page.getByRole("region", { name: "Preview" })).toContainText("2500");
    await expect(page.getByRole("button", { name: "Save lookup table" })).toBeEnabled();
    await page.getByLabel("Type of Ort").selectOption("date");
    await expect(page.getByText(/Row 2, Ort: “Bonn” is not a day/)).toBeVisible();
  });

  test("a file is opened, and its list can be private", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "explore" });
    const name = newName("cities");
    await page.goto("/lists");
    await page.getByRole("button", { name: "New lookup table" }).click();
    await page.getByLabel("CSV file").setInputFiles({
      name: "Städte.csv",
      mimeType: "text/csv",
      buffer: Buffer.from('Stadt;Ziel\nKöln;1,5\n"Bad; Ems";2,5\n', "latin1"),
    });
    await expect(page.getByRole("region", { name: "Preview" })).toContainText("Bad; Ems");
    await expect(page.getByLabel("Name", { exact: true })).toHaveValue("stadte");
    await page.getByLabel("Name", { exact: true }).fill(name);
    await page.getByLabel("Connection").selectOption(connection.name);
    await page.getByLabel("Only for me").check();
    await page.getByRole("button", { name: "Save lookup table" }).click();
    await expect(page.getByRole("dialog")).toBeHidden();
    await page.getByRole("searchbox", { name: "Search lookup tables" }).fill(name);
    const row = page.getByRole("row", { name });
    await expect(row).toContainText("Private");
    await screenshot(page, "lists", { fullPage: false });
    await page.setViewportSize(phone);
    await screenshot(page, "lists-phone", { fullPage: false });
  });
});

test.describe("as a viewer", () => {
  test.use({ role: "viewer" });

  test("there are no lists, only what questions make of them", async ({ page, library }) => {
    const connection = await library.connection({ default_access: "view" });
    const name = newName("chosen");
    await library.send("POST", "/api/lists", { connection_id: connection.id, name, text: "id\n1\n2" });
    const question = await library.question(
      connection,
      `select id from customers where id in (select id from {{list:${name}}}) order by id`,
    );
    await page.goto(`/questions/${question.id}`);
    await expect(page.getByText(/^2 rows/)).toBeVisible();
    await expect(page.getByRole("link", { name: "Lookup tables" })).toHaveCount(0);
    expect((await page.request.get("/api/lists")).status()).toBe(403);
  });
});
