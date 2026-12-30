import { randomUUID } from "node:crypto";

import { metadata, sample } from "../environment.ts";
import { expect, screenshot, signedOut, signIn, test } from "../fixtures.ts";
import { connect } from "../sample.ts";

test.use({ role: "administrator" });

test("a database checks who runs a query", async ({ page, library, browser, browserErrors }) => {
  browserErrors.expect(/status of 422/);
  const database = `rows_${randomUUID().slice(0, 8)}`;
  await using server = await connect(metadata.login);
  await server.client.query(`CREATE DATABASE ${database}`);
  try {
    await using owner = await connect(metadata.login, database);
    const person = await library.user("editor");
    await owner.client.query(`
      CREATE TABLE orders (owner text, item text);
      INSERT INTO orders VALUES ('${person.email}', 'A lamp'), ('somebody@example.com', 'A chair');
      ALTER TABLE orders ENABLE ROW LEVEL SECURITY;
      CREATE POLICY own_rows ON orders USING (owner = current_setting('plotgres.user', true));
      GRANT SELECT ON orders TO ${sample.reader.user}`);
    // Only for this person: other tests take the first connection that they may use.
    const connection = await library.connection({ database, default_access: "none" });
    await library.grant(connection, person, "sql");

    await page.goto(`/connections/${connection.id}`);
    await page.getByText("More rules", { exact: true }).click();
    await page.getByLabel("Tell the database who runs a query").check();
    await page.getByLabel("Let the database check it").check();
    await page.getByRole("button", { name: "Save connection" }).click();
    await expect(page.getByText("Write the SQL first, and let the owner of the database run it.")).toBeVisible();
    await page.getByRole("button", { name: "Write the SQL" }).click();
    const sql = await page.getByLabel("For the database").inputValue();
    await page.getByLabel("Let the database check it").scrollIntoViewIfNeeded();
    await screenshot(page, "row-security-sql");
    await page.getByRole("button", { name: "Test connection" }).click();
    await expect(page.getByText(/The database cannot check yet who runs a query/)).toBeVisible();
    await screenshot(page, "row-security-not-set-up");

    await owner.client.query(sql);
    await page.getByRole("button", { name: "Test connection" }).click();
    await expect(
      page.getByText(/The policy own_rows of public\.orders in this database reads plotgres\.user/),
    ).toBeVisible();
    await screenshot(page, "row-security-old-policy");
    await owner.client.query("ALTER POLICY own_rows ON orders USING (owner = (SELECT plotgres_identity.email()))");
    await page.getByRole("button", { name: "Test connection" }).click();
    await expect(page.getByText(/It checks who runs a query/)).toBeVisible();
    await page.getByRole("button", { name: "Save connection" }).click();
    await expect(page).toHaveURL(/\/connections$/); // The tab of this page has the name of the connection too, so its link says nothing.
    await expect(page.getByRole("link", { name: connection.name, exact: true })).toBeVisible();

    await page.goto(`/connections/${connection.id}`);
    await expect(page.getByText(/^This connection has the key/)).toBeVisible();
    await screenshot(page, "row-security-stored");
    // As if somebody ran SQL that was never saved.
    await owner.client.query("INSERT INTO plotgres_identity.keys VALUES ('00112233aabbccdd', '', '')");
    await page.getByRole("button", { name: "Test connection" }).click();
    await expect(page.getByText(/WHERE id IN \('00112233aabbccdd'\)/)).toBeVisible();
    await screenshot(page, "row-security-unused-key");
    const size = page.viewportSize();
    await page.setViewportSize({ width: 390, height: 844 });
    await page.getByLabel("Let the database check it").scrollIntoViewIfNeeded();
    await screenshot(page, "row-security-phone");
    if (size !== null) {
      await page.setViewportSize(size);
    }

    const context = await browser.newContext({ storageState: signedOut });
    await signIn(context.request, person);
    const run = async (query: string) =>
      (await context.request.post(`/api/connections/${connection.id}/run`, { data: { sql: query } })).text();
    expect(await run("SELECT item FROM orders")).toContain("A lamp");
    // The first changes nothing any more, and the second is no signature, so the statement fails.
    for (const [setting, expected] of [
      ["plotgres.user", "A lamp"],
      ["plotgres.signed_user", "connection_refused"],
    ] as const) {
      const answer = await run(
        `SELECT query_to_xml(CASE WHEN set_config('${setting}', 'somebody@example.com', true) IS NOT NULL THEN 'SELECT item FROM orders' END, true, false, '')::text`,
      );
      expect(answer).toContain(expected);
      expect(answer).not.toContain("A chair");
    }
    await context.close();
  } finally {
    await server.client.query(`DROP DATABASE ${database} WITH (FORCE)`);
  }
});
