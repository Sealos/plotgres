import { accounts, sample } from "../environment.ts";
import { expect, screenshot, test } from "../fixtures.ts";
import { unique } from "../library.ts";

// Everything through the interface, as a person does it the first time.
test("from a database to a dashboard with live data", async ({ page, browserErrors }) => {
  browserErrors.expect(/status of 401/);
  const connection = unique("Shop");
  const question = unique("Orders per month");
  const dashboard = unique("Sales");

  await page.goto("/connections");
  await page.getByLabel("Email").fill(accounts.administrator.email);
  await page.getByLabel("Password", { exact: true }).fill(accounts.administrator.password);
  await page.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(page.getByRole("heading", { name: "Connections", exact: true })).toBeVisible();

  await test.step("connect", async () => {
    await page.getByRole("link", { name: "New connection" }).click();
    await page.getByRole("textbox", { name: "Name" }).fill(connection);
    await page.getByLabel("Host", { exact: true }).fill(sample.host);
    await page.getByRole("textbox", { name: "Database" }).fill(sample.database);
    await page.getByLabel("User", { exact: true }).fill(sample.writer.user);
    await page.getByLabel(/^Password/).fill(sample.writer.password);
    await page.getByLabel("TLS mode").selectOption("require");
    await page.getByRole("button", { name: "Test connection" }).click();
    await expect(page.getByText("This database user can do more than read")).toBeVisible();
    await expect(page.getByText(/writer can change data/)).toBeVisible();
    await screenshot(page, "connection-warning");

    await page.getByLabel("User", { exact: true }).fill(sample.reader.user);
    await page.getByLabel(/^Password/).fill(sample.reader.password);
    await page.getByRole("button", { name: "Test connection" }).click();
    await expect(page.getByText("The connection works")).toBeVisible();
    await expect(page.getByText("This database user can do more than read")).toBeHidden();
    await page.getByRole("button", { name: "Save connection" }).click();
    await expect(page.getByRole("link", { name: connection, exact: true })).toBeVisible();
  });

  await test.step("write a query", async () => {
    await page.getByRole("link", { name: `Write SQL on ${connection}` }).click();
    // The page is there to write, so the cursor is already in the editor.
    const editor = page.getByRole("textbox", { name: "SQL of New question" });
    await expect(editor).toBeFocused();
    await expect(page.getByRole("treeitem", { name: /orders/ }).first()).toBeVisible();
    await page.keyboard.type("select date_trunc('month', ordered_at)::date as month, count(*) as orders from ord");
    await page.getByRole("option", { name: /^orders/ }).click();
    await page.keyboard.type(" group by 1 order by 1");
    await page.keyboard.press("Escape");
    await page.keyboard.press("ControlOrMeta+Enter");
    await expect(page.getByText(/^24 rows in/)).toBeVisible();
    await expect(page.getByRole("gridcell", { name: "2024-07-01" })).toBeVisible();
    await page.getByRole("tab", { name: "Chart" }).click();
    await expect(page.getByRole("img", { name: /^Line chart of orders by month, with 24 points/ })).toBeVisible();
    await screenshot(page, "workspace-chart");
  });

  await test.step("save it", async () => {
    await page.keyboard.press("ControlOrMeta+s");
    await page.getByRole("textbox", { name: "Name" }).fill(question);
    await expect(page.getByLabel("Show it as")).toHaveValue("chart");
    await page.getByRole("button", { name: "Save question" }).click();
    await expect(page).toHaveURL(/\/questions\/[\da-f-]{36}$/);
    await expect(page).toHaveTitle(`${question} - Plotgres`);
  });

  await test.step("put it on a dashboard", async () => {
    await page.getByRole("button", { name: "Create" }).click();
    await page.getByRole("menuitem", { name: "Dashboard" }).click();
    await page.getByRole("textbox", { name: "Name" }).fill(dashboard);
    await page.getByRole("button", { name: "Create dashboard" }).click();
    await page.getByRole("button", { name: "Add question" }).click();
    await page.getByLabel("Search questions").fill(question);
    await page.getByRole("dialog").getByRole("checkbox", { name: question }).check();
    await page.getByRole("button", { name: "Add 1 question" }).click();
    await expect(
      page.getByRole("region", { name: question }).getByRole("img", { name: /with 24 points/ }),
    ).toBeVisible();
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByRole("button", { name: "Refresh" })).toBeVisible();
  });

  await page.reload();
  await expect(page.getByRole("heading", { name: dashboard })).toBeVisible();
  await expect(page.getByRole("region", { name: question }).getByRole("img", { name: /with 24 points/ })).toBeVisible();
});

test.describe("signed in", () => {
  test.use({ role: "administrator" });

  // The whole way of a question with a parameter: written, tried with a value, drawn, saved and put on a dashboard.
  test("a question with a parameter gets to a dashboard", async ({ page, library }) => {
    const question = unique("First orders");
    const dashboard = unique("Orders");
    const connection = await library.connection();
    await page.goto(`/questions/new?connection=${connection.id}`);
    const editor = page.getByRole("textbox", { name: "SQL of New question" });
    await expect(editor).toBeFocused();
    await page.keyboard.insertText(
      "select date '2026-01-01' + id::int as day, customer_id * 2 as doubled from orders where id <= {{most}} order by id",
    );
    await page.getByRole("button", { name: "Parameters" }).click();
    await page.getByLabel("Type").selectOption("Whole number");
    await page.getByLabel("Default").fill("5");
    await page.getByRole("button", { name: "Done" }).click();
    await editor.press("ControlOrMeta+Enter");
    await expect(page.getByText(/^5 rows in/)).toBeVisible();
    await page.getByLabel("most").fill("3");
    await page.getByLabel("most").press("Enter");
    await expect(page.getByText(/^3 rows in/)).toBeVisible();
    await page.getByRole("tab", { name: "Chart" }).click();
    await expect(page.getByRole("img", { name: /with 3 points/ })).toBeVisible();

    await page.keyboard.press("ControlOrMeta+s");
    await page.getByRole("textbox", { name: "Name" }).fill(question);
    await page.getByRole("button", { name: "Save question" }).click();
    await expect(page).toHaveURL(/\/questions\/[\da-f-]{36}/);

    await page.getByRole("button", { name: "Create" }).click();
    await page.getByRole("menuitem", { name: "Dashboard" }).click();
    await page.getByRole("textbox", { name: "Name" }).fill(dashboard);
    await page.getByRole("button", { name: "Create dashboard" }).click();
    await page.getByRole("button", { name: "Add question" }).click();
    await page.getByLabel("Search questions").fill(question);
    await page.getByRole("dialog").getByRole("checkbox", { name: question }).check();
    await page.getByRole("button", { name: "Add 1 question" }).click();
    await page.getByRole("button", { name: "Save", exact: true }).click();
    await expect(page.getByRole("button", { name: "Refresh" })).toBeVisible();
    await page.reload();
    // Nobody gave a value here, so it is the default.
    await expect(
      page.getByRole("region", { name: question }).getByRole("img", { name: /with 5 points/ }),
    ).toBeVisible();
  });
});
