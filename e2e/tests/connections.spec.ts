import { sample } from "../environment.ts";
import { expect, screenshot, signedOut, signIn, test } from "../fixtures.ts";

test.use({ role: "administrator" });

test("editing keeps the password, unless it would go elsewhere", async ({ page, library }) => {
  const connection = await library.connection();
  await page.goto(`/connections/${connection.id}`);
  await expect(page.getByLabel("Name", { exact: true })).toHaveValue(connection.name);
  await page.getByLabel("Name").fill(`${connection.name} renamed`);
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
  await expect(page.getByText(/0\.250\.250\.254 is in the reserved network .* set PLOTGRES_ALLOWED_HOSTS to 0\.250\.250\.254\./)).toBeVisible();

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
  await expect(page.getByLabel("Rows in one result")).toBeHidden();
  await page.getByRole("button", { name: "Test connection" }).click();
  await expect(page.getByText(/enter host\.docker\.internal, or the name of its service/)).toBeVisible();
  await expect(page.getByRole("link", { name: /a-database-on-the-same-machine/ })).toBeVisible();
  await screenshot(page, "connection-advice");

  await page.getByLabel("Host", { exact: true }).fill(sample.host);
  await page.getByLabel("Port", { exact: true }).fill("5432");
  await page.getByLabel("TLS mode").selectOption("verify-full");
  await page.getByRole("button", { name: "Test connection" }).click();
  await expect(page.getByText(/An authority that this machine does not know signed the certificate/)).toBeVisible();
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
  await page.getByRole("table", { name: "Connections" }).getByRole("link", { name: connection.name, exact: true }).click();
  await expect(allow).toBeChecked();
  // The data of Plotgres is on the same server, where the decision makes no difference.
  await page.getByLabel("User", { exact: true }).fill("plotgres");
  await page.getByLabel(/^Password/).fill("plotgres");
  await page.getByRole("button", { name: "Test connection" }).click();
  await expect(page.getByText(/can reach the files of the server that stores the Plotgres metadata/)).toBeVisible();
  await expect(page.getByRole("link", { name: /security\/#a-read-only-role-for-your-data/ })).toBeVisible();
  await screenshot(page, "connection-refused-role");
});
