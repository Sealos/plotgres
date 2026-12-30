import { randomUUID } from "node:crypto";

import { expectAccessible } from "../accessibility.ts";
import { accounts, metadata, sample } from "../environment.ts";
import { expect, screenshot, signedOut, signIn, test } from "../fixtures.ts";
import { unique } from "../library.ts";
import { connect } from "../sample.ts";

// Nobody is signed in at first. All tests of a role share its session, and a look is a state of a session.

test("an administrator sees what somebody else sees, and can only look", async ({
  page,
  library,
  browser,
  browserErrors,
}) => {
  browserErrors.expect(/status of 40[349]/);
  const database = `looks_${randomUUID().slice(0, 8)}`;
  await using server = await connect(metadata.login);
  await server.client.query(`CREATE DATABASE ${database}`);
  try {
    await using owner = await connect(metadata.login, database);
    const person = await library.user("editor");
    await owner.client.query(`
      CREATE TABLE orders (owner text, item text);
      INSERT INTO orders VALUES ('${person.email}', 'A lamp'), ('${accounts.administrator.email}', 'A chair');
      ALTER TABLE orders ENABLE ROW LEVEL SECURITY;
      CREATE POLICY own_rows ON orders USING (owner = current_setting('plotgres.user', true));
      GRANT SELECT ON orders TO ${sample.reader.user}`);
    const connection = await library.connection({ database, default_access: "none", expose_user_identity: true });
    await library.grant(connection, person, "sql");
    const hidden = await library.connection({ default_access: "none" });
    const question = await library.question(connection, "SELECT item FROM orders", { name: unique("My orders") });
    const secret = await library.question(hidden, "SELECT 1 AS n");
    const dashboard = await library.dashboard(
      [
        { question, title: "Mine" },
        { question: secret, title: "Others", x: 6 },
      ],
      { name: unique("Orders") },
    );

    await using other = await browser.newContext({ storageState: signedOut });
    await signIn(other.request, person);
    const own = await other.request.post("/api/questions", {
      data: {
        connection_id: connection.id,
        name: unique("Diary"),
        description: "",
        kind: "sql",
        sql: "SELECT 1",
        parameters: [],
        visualization: { type: "table" },
        folder_id: "personal",
      },
    });
    expect(own.status()).toBe(201);
    const { id: diary, name: diaryName } = (await own.json()) as { id: string; name: string };

    await signIn(page.request, accounts.administrator);
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(page.getByText("A chair")).toBeVisible();
    const old = await page.context().newPage();
    await old.goto(`/dashboards/${dashboard.id}`);
    await expect(old.getByText("A chair")).toBeVisible();

    await page.goto(`/users/${person.id}`);
    await page.getByRole("button", { name: "See as this user" }).click();
    await screenshot(page, "look-question", { fullPage: false });
    await page.getByRole("button", { name: "Start looking" }).click();
    const bar = page.getByRole("region", { name: "Viewing as someone else" });
    await expect(bar).toContainText(`You see Plotgres as ${person.name}, editor.`);
    await expect(page.getByRole("navigation", { name: "Main" }).getByRole("link")).toHaveText([
      "Dashboards",
      "Questions",
      "Library",
    ]);

    await page.getByRole("link", { name: dashboard.name, exact: true }).first().click();
    await expect(page.getByText("A lamp")).toBeVisible();
    await expect(page.getByText("You do not have access to the data of this card.")).toBeVisible();
    await expect(page.getByText("A chair")).toBeHidden();
    await expect(page.getByRole("link", { name: "Edit" })).toBeHidden();
    await screenshot(page, "look-dashboard");

    await page.goto(`/questions/${question.id}`);
    await expect(bar).toBeVisible();
    await expect(page.getByText("A lamp")).toBeVisible();
    await expect(page.getByRole("button", { name: /^Export/ })).toBeHidden();
    await page.goto(`/questions/${diary}`);
    await expect(page.getByText("This does not exist, or you do not have access to it.")).toBeVisible();
    await page.goto("/library");
    await expect(page.getByRole("link", { name: dashboard.name, exact: true }).first()).toBeVisible();
    await expect(page.getByText(diaryName)).toBeHidden();

    // Whatever the page offers, the server refuses.
    const refused = await page.request.post("/api/folders", { data: { name: "New" } });
    expect(refused.status()).toBe(403);
    expect(await refused.text()).toContain("only_looking");
    // The other tab shows the same as soon as it asks for something.
    await old.getByRole("button", { name: "Refresh" }).click();
    await expect(old.getByRole("region", { name: "Viewing as someone else" })).toBeVisible();
    await expect(old.getByText("A chair")).toBeHidden();
    await old.close();

    await bar.getByRole("button", { name: "Exit preview" }).click();
    await expect(page.getByRole("button", { name: "See as this user" })).toBeVisible();
    await expect(bar).toBeHidden();
    await page.goto(`/dashboards/${dashboard.id}`);
    await expect(page.getByText("A chair")).toBeVisible();
    await page.goto("/activity/audit?kind=look");
    await expect(page.getByText(`Stopped seeing Plotgres as ${person.name}`)).toBeVisible();
    await expect(page.getByText(`Started to see Plotgres as ${person.name}`)).toBeVisible();
    await page.goto("/activity/queries");
    await expect(page.getByText(`As ${person.name}`).first()).toBeVisible();
    await screenshot(page, "look-history", { fullPage: false });
  } finally {
    await server.client.query(`DROP DATABASE ${database} WITH (FORCE)`);
  }
});

test("the pages of somebody who looks can be used by everyone", async ({ page, library }) => {
  const connection = await library.connection();
  const question = await library.question(connection, "SELECT id, name FROM products ORDER BY id LIMIT 5");
  const dashboard = await library.dashboard([{ question, title: "Products" }]);
  const person = await library.user("viewer");
  await signIn(page.request, accounts.administrator);
  expect((await page.request.post("/api/look", { data: { user_id: person.id } })).status()).toBe(201);
  const ready = async () => {
    await expect(page.getByRole("region", { name: "Viewing as someone else" })).toContainText(person.name);
    await expect(page.getByRole("grid")).toBeVisible();
  };
  await page.goto(`/dashboards/${dashboard.id}`);
  await expectAccessible(page, ready);
  await page.setViewportSize({ width: 390, height: 844 });
  await ready();
  await screenshot(page, "look-phone", { fullPage: false });
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto(`/questions/${question.id}`);
  await expectAccessible(page, ready);
});

test("the page of a connection shows what its user may do too much", async ({ page, library }) => {
  const connection = await library.connection({ username: sample.writer.user, password: sample.writer.password });
  await signIn(page.request, accounts.administrator);
  await page.goto(`/connections/${connection.id}`);
  await page.getByRole("tab", { name: "Database user" }).click();
  const own = page.getByRole("region", { name: "More than reading" });
  await expect(own.getByRole("heading", { name: /add rows/i })).toBeVisible();
  await own
    .getByText(/^SQL to revoke it/)
    .first()
    .click();
  await expect(own.getByLabel("SQL").first()).toHaveValue(/^REVOKE /);
  await screenshot(page, "database-user");
  await expectAccessible(page, async () => {
    await expect(own.getByRole("heading", { name: /add rows/i })).toBeVisible();
  });
});
