import { expectAccessible } from "../accessibility.ts";
import { sample } from "../environment.ts";
import { expect, screenshot, signedOut, signIn, test } from "../fixtures.ts";
import { listed, unique } from "../library.ts";

test.use({ role: "administrator" });

test("editing keeps the password, unless it would go elsewhere", async ({ page, library }) => {
  const connection = await library.connection();
  await page.goto(`/connections/${connection.id}`);
  await expect(page.getByLabel("Name", { exact: true })).toHaveValue(connection.name);
  await page.getByLabel("Name", { exact: true }).fill(`${connection.name} renamed`);
  await page.getByRole("button", { name: "Save connection" }).click();
  await expect(page.getByRole("link", { name: `${connection.name} renamed`, exact: true })).toBeVisible();
  // It still works, so the password is still there.
  await page.getByRole("link", { name: `${connection.name} renamed`, exact: true }).click();
  await page.getByRole("button", { name: "Test connection" }).click();
  await expect(page.getByText("The connection works")).toBeVisible();

  await page.getByLabel("Host", { exact: true }).fill("elsewhere.example");
  await page.getByRole("button", { name: "Save connection" }).click();
  await expect(page.getByText(/^Enter the password again/)).toBeVisible();
  await expect(page.getByLabel(/^Password/)).toBeFocused();
});

test("an administrator gives access, and it applies at once", async ({ page, library, browser, browserErrors }) => {
  browserErrors.expect(/status of 4\d\d/);
  const connection = await library.connection({ default_access: "none" });
  const person = await library.user("editor");
  await page.goto(`/connections/${connection.id}/access`);
  await page.getByLabel("User").selectOption({ label: `${person.name} (${person.email}), editor` });
  await page.getByRole("combobox", { name: "Access", exact: true }).selectOption("Explore");
  await page.getByRole("button", { name: "Give access" }).click();
  await expect(page.getByLabel(`Access of ${person.name}`, { exact: true })).toHaveValue("explore");
  await screenshot(page, "connection-access");
  // Choosing changes nothing yet.
  await page.getByLabel(`Access of ${person.name}`, { exact: true }).selectOption("SQL");
  await page.getByLabel(`Access of ${person.name}`, { exact: true }).selectOption("View");
  await page.getByRole("button", { name: `Change the access of ${person.name}` }).click();
  await expect(page.getByText(`${person.name} now has the access View.`).first()).toBeVisible();
  await page.getByLabel(`Access of ${person.name}`, { exact: true }).selectOption("Explore");
  await page.getByRole("button", { name: `Change the access of ${person.name}` }).click();
  await expect(page.getByRole("button", { name: `Change the access of ${person.name}` })).toBeHidden();

  const context = await browser.newContext({ storageState: signedOut });
  await signIn(context.request, person);
  const theirs = await context.newPage();
  await theirs.goto("/connections");
  await theirs.getByRole("link", { name: connection.name, exact: true }).click();
  await expect(theirs.getByRole("tree")).toContainText("customers");
  // Without the level SQL questions can only be built, and there are no settings either.
  await expect(theirs.getByRole("link", { name: "New question" })).toBeVisible();
  await expect(theirs.getByRole("link", { name: "Write SQL" })).toBeHidden();
  await expect(theirs.getByRole("tab", { name: "Settings" })).toBeHidden();

  await page.getByRole("button", { name: `Remove the access of ${person.name}` }).click();
  await expect(page.getByText("Everyone has the default access.")).toBeVisible();
  await theirs.reload();
  await expect(theirs.getByRole("heading", { name: "Not found" })).toBeVisible();
  await context.close();
});

test("only an administrator learns why an address is refused", async ({ page, library, browser, browserErrors }) => {
  browserErrors.expect(/status of 422/);
  const connection = await library.connection({ host: "0.250.250.254" });
  const question = await library.question(connection, "select 1");
  await page.goto(`/connections/${connection.id}`);
  await page.getByRole("button", { name: "Test connection" }).click();
  await expect(
    page.getByText(/0\.250\.250\.254 is in the reserved network .* set PLOTGRES_ALLOWED_HOSTS to 0\.250\.250\.254\./),
  ).toBeVisible();

  const context = await browser.newContext({ storageState: signedOut });
  await signIn(context.request, await library.user("viewer"));
  const theirs = await context.newPage();
  await theirs.goto(`/questions/${question.id}`);
  await expect(theirs.getByText("Plotgres is not allowed to connect to this host.", { exact: true })).toBeVisible();
  await expect(theirs.getByText("PLOTGRES_ALLOWED_HOSTS")).toBeHidden();
  await context.close();
});

test("a whole address fills in the form, and a failed test says what to do", async ({ page, browserErrors }) => {
  browserErrors.expect(/status of 422/);
  await page.goto("/connections/new");
  await page.getByLabel(/^Address/).fill("postgres://reader:made-up-secret@localhost:1/shop?sslmode=disable");
  await expect(page.getByText("The fields below are filled in.")).toBeVisible();
  await expect(page.getByLabel(/^Address/)).toHaveValue("");
  await expect(page.getByLabel("Host", { exact: true })).toHaveValue("localhost");
  await expect(page.getByLabel(/^Password/)).toHaveValue("made-up-secret");
  await expect(page.getByLabel("TLS mode")).toHaveValue("disable");
  await expect(page.getByLabel("Max rows per result")).toBeHidden();
  await page.getByRole("button", { name: "Test connection" }).click();
  await expect(page.getByText(/enter host\.docker\.internal, or the name of its service/)).toBeVisible();
  await expect(page.getByRole("link", { name: /a-database-on-the-same-machine/ })).toBeVisible();
  await screenshot(page, "connection-advice");

  await page.getByLabel("Host", { exact: true }).fill(sample.host);
  await page.getByLabel("Port", { exact: true }).fill("5432");
  await page.getByLabel(/^Password/).fill(sample.reader.password);
  await page.getByRole("button", { name: "Test connection" }).click();
  await expect(page.getByText("The connection works")).toBeVisible();
});

test("a new connection leads on to a question and to access", async ({ page, library }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await page.goto("/connections/new");
  const name = unique("Guided");
  await page.getByLabel("Name", { exact: true }).fill(name);
  // What matters stays in view at the top of the form, also on a phone.
  const save = page.getByRole("button", { name: "Save connection" });
  await expect(save).toBeInViewport({ ratio: 1 });
  await page.getByLabel("Host", { exact: true }).fill(sample.host);
  await page.getByLabel("Database", { exact: true }).fill(sample.database);
  await page.getByLabel("User", { exact: true }).fill(sample.reader.user);
  await page.getByLabel(/^Password/).fill(sample.reader.password);
  await page.getByLabel("TLS mode").selectOption("require");
  await page.getByRole("button", { name: "Test connection" }).click();
  await expect(page.getByText("The connection works")).toBeInViewport({ ratio: 1 });
  // A mistake in a folded part opens it.
  const limits = page.getByText("Limits", { exact: true });
  await limits.click();
  await page.getByLabel("Open connections").fill("0");
  await limits.click();
  await expect(page.getByLabel("Open connections")).toBeHidden();
  await save.click();
  await expect(page.getByLabel("Open connections")).toBeFocused();
  await page.getByLabel("Open connections").fill("10");
  await page.getByRole("button", { name: "Test connection" }).click();
  await expect(page.getByText("You have changed something since this test.")).toBeHidden();
  await expect(page.getByText("The connection works")).toBeVisible();
  await save.click();

  const next = page.getByRole("region", { name: `${name} is connected` });
  await expect(next.getByRole("heading")).toBeFocused();
  await expect(next).toContainText("Its default access is None");
  await screenshot(page, "connection-next-steps");
  await next.getByRole("link", { name: "Give people access" }).click();
  await expect(page.getByText("Everyone has the default access.")).toBeVisible();
  await page.goBack();
  await next.getByRole("link", { name: "Ask a question" }).click();
  await expect(page).toHaveURL(/\/questions\/build\?connection=/);
  const id = new URL(page.url()).searchParams.get("connection") ?? "";
  // The page still asks about the connection, which goes away.
  await page.goto("about:blank");
  await library.send("DELETE", `/api/connections/${id}`);
});

test("a database user that can change data has a warning, until somebody hides it", async ({ page, library }) => {
  const connection = await library.connection({ username: sample.writer.user, password: sample.writer.password });
  const line = page.getByRole("row", { name: connection.name });
  // Plotgres looks by itself soon after it was saved.
  await expect(async () => {
    await page.goto("/connections");
    await expect(line.getByText("Can change data")).toBeVisible({ timeout: 2000 });
  }).toPass();
  await screenshot(page, "connections-with-warning");
  await page.getByRole("link", { name: connection.name, exact: true }).click();
  await expectAccessible(page, async () => {
    await expect(page.getByText(`${sample.writer.user} can change data.`)).toBeVisible();
  });
  await screenshot(page, "connection-warning");
  await page.getByRole("link", { name: /^Show its rights/ }).click();
  await expect(page.getByRole("region", { name: "More than reading" })).toContainText("Add rows");
  await page.getByRole("button", { name: "Hide warning" }).click();
  await expect(page.getByRole("button", { name: "Show warning" })).toBeVisible();
  await screenshot(page, "connection-warning-hidden");
  await page.getByRole("tab", { name: "Access" }).click();
  await expect(page.getByText("Everyone has the default access.")).toBeVisible();
  await expect(page.getByText("This database user can do more than read")).toBeHidden();
  await page.goto("/connections");
  await expect(line).toBeVisible();
  await expect(line.getByText("Can change data")).toBeHidden();
});

test("lists fit the window with long names", async ({ page, library }) => {
  await library.connection({
    name: unique("Warehouse of the European online shops, read replica in Frankfurt"),
    host: "analytics-replica-2.cluster-ro-c9akciq32.eu-central-1.rds.example.com",
    username: "plotgres_reader_production",
  });
  for (const list of [
    "connections",
    "library",
    "questions",
    "users",
    "users/groups",
    "alerts",
    "reports",
    "events",
    "lists",
  ]) {
    await page.goto(`/${list}`);
    await page.waitForLoadState("networkidle");
    for (const width of [768, 820, 1000, 1120, 1280]) {
      await page.setViewportSize({ width, height: 800 });
      // The page draws itself anew when there is no more room for a column.
      await expect
        .poll(
          () => page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth),
          `${list} at ${String(width)}`,
        )
        .toBeLessThanOrEqual(0);
    }
  }
});

test("questions on several connections can be told apart, also on a tablet", async ({ page, library }) => {
  const name = unique("Twins");
  const connections = [await library.connection(), await library.connection()];
  for (const connection of connections) {
    await library.question(connection, "select 1 as one", { name });
  }
  await page.goto(listed("questions", name));
  const row = page.getByRole("table", { name: "Questions" }).getByRole("row", { name });
  for (const width of [768, 820, 1000, 1100]) {
    await page.setViewportSize({ width, height: 800 });
    for (const connection of connections) {
      await expect(row.getByRole("cell", { name: connection.name })).toBeVisible();
    }
  }
  // Where there is room beside the list of filters, also how it is shown.
  await expect(page.getByRole("columnheader", { name: "Shown as" })).toBeVisible();
});

test("a connection with questions cannot be deleted", async ({ page, library, browserErrors }) => {
  browserErrors.expect(/status of 409/);
  const connection = await library.connection();
  const question = await library.question(connection, "select 1");
  await page.goto("/connections");
  await page.getByRole("button", { name: `Actions for ${connection.name}` }).click();
  await page.getByRole("menuitem", { name: "Delete" }).click();
  const dialog = page.getByRole("alertdialog");
  await dialog.getByRole("button", { name: "Delete connection" }).click();
  await expect(dialog.getByText(/^1 question uses this connection/)).toBeVisible();
  await library.deleteForGood("question", question);
  await dialog.getByRole("button", { name: "Delete connection" }).click();
  await expect(page.getByRole("link", { name: connection.name, exact: true })).toBeHidden();
});

test("a stored password can be removed", async ({ page, library, browserErrors }) => {
  browserErrors.expect(/status of 422/);
  const connection = await library.connection();
  await page.goto(`/connections/${connection.id}`);
  await page.getByLabel("Remove the stored password").check();
  await expect(page.getByLabel("Password", { exact: true })).toBeDisabled();
  await page.getByRole("button", { name: "Test connection" }).click();
  await expect(page.getByText("The connection does not work")).toBeVisible();
  await page.getByRole("button", { name: "Save connection" }).click();
  // Until then, the tab of this page is a link of the same name.
  await expect(page.getByRole("heading", { name: "Connections", level: 1 })).toBeVisible();
  await page.getByRole("link", { name: connection.name, exact: true }).click();
  await expect(page.getByLabel("Name", { exact: true })).toHaveValue(connection.name);
  await expect(page.getByLabel("Remove the stored password")).toBeHidden();
  expect(await library.send("GET", `/api/connections/${connection.id}`)).toMatchObject({ has_password: false });
});

test("a user that controls the server needs a decision", async ({ page, library, browserErrors }) => {
  browserErrors.expect(/status of 422/);
  const connection = await library.connection();
  const allow = page.getByLabel("Allow a user that can control the database server");
  await page.goto(`/connections/${connection.id}`);
  await page.getByText("More rules", { exact: true }).click();
  await expect(allow).not.toBeChecked();
  await allow.check();
  await screenshot(page, "connection-server-programs");
  await expect(page.getByLabel("Do not suggest values of the data")).not.toBeChecked();
  await page.getByRole("button", { name: "Save connection" }).click();
  // The tab of the form has the same name until it is saved.
  await page
    .getByRole("table", { name: "Connections" })
    .getByRole("link", { name: connection.name, exact: true })
    .click();
  await expect(allow).toBeChecked();
  // The data of Plotgres is on the same server, where the decision makes no difference.
  await page.getByLabel("User", { exact: true }).fill("plotgres");
  await page.getByLabel(/^Password/).fill("plotgres");
  await page.getByRole("button", { name: "Test connection" }).click();
  await expect(page.getByText(/can reach the files of the server that stores the Plotgres metadata/)).toBeVisible();
  await expect(page.getByRole("link", { name: /security\/#a-read-only-role-for-your-data/ })).toBeVisible();
  await screenshot(page, "connection-refused-role");
});
