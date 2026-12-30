import { randomUUID } from "node:crypto";

import { metadata, sample } from "../environment.ts";
import { expect, screenshot, test } from "../fixtures.ts";
import { connect } from "../sample.ts";

test.use({ role: "administrator" });

test("one question combines two databases", async ({ page, library }) => {
  const id = randomUUID().slice(0, 8);
  const [here, there] = [`crm_${id}`, `support_${id}`];
  await using server = await connect(metadata.login);
  await server.client.query(`CREATE DATABASE ${here}`);
  await server.client.query(`CREATE DATABASE ${there}`);
  try {
    await using crm = await connect(metadata.login, here);
    await using support = await connect(metadata.login, there);
    await crm.client.query(`
      CREATE TABLE customers (id integer PRIMARY KEY, name text NOT NULL);
      INSERT INTO customers VALUES (1, 'Ada'), (2, 'Bob'), (3, 'Cleo');
      GRANT SELECT ON customers TO ${sample.reader.user}`);
    await support.client.query(`
      CREATE TABLE tickets (id integer PRIMARY KEY, customer_id integer NOT NULL, subject text NOT NULL, minutes integer NOT NULL);
      INSERT INTO tickets VALUES (1, 1, 'Late parcel', 30), (2, 1, 'Wrong size', 12), (3, 3, 'Refund', 45);
      CREATE TABLE agents (id integer PRIMARY KEY, name text NOT NULL);
      GRANT SELECT ON tickets, agents TO ${sample.reader.user}`);
    const connection = await library.connection({ name: `Customers ${id}`, database: here });
    const other = await library.connection({ name: `Support ${id}`, database: there });

    await page.goto(`/connections/${connection.id}`);
    await page.getByRole("tab", { name: "Other databases" }).click();
    await expect(page.getByRole("heading", { name: "What this means for access" })).toBeVisible();
    await expect(page.getByText("None yet.")).toBeVisible();
    await page.getByLabel("Other database", { exact: true }).selectOption({ label: other.name });
    await expect(page.getByLabel("Host", { exact: true })).toHaveValue(sample.host);
    await page.getByLabel("tickets").check();
    await page.getByLabel("New schema for them here").fill("support");
    await screenshot(page, "combine-databases-choose");
    await page.getByRole("button", { name: "Write the SQL" }).click();

    // The administrators of the databases run it, with a password that Plotgres never sees.
    const script = async (label: string) =>
      (await page.getByLabel(label).inputValue()).replaceAll("<password>", `'made-up ${id}'`);
    const first = await script("Part 1, for the other database");
    const role = /GRANT SELECT ON "public"\."tickets" TO "(plotgres_crm_[a-z0-9_]+)"/.exec(first)?.[1] ?? "";
    expect(role).toContain(`_support_${id}_`);
    expect(first).not.toContain("agents");
    await screenshot(page, "combine-databases-sql");
    await page.getByText("How to undo it").click();
    const undo = [await script("Undo 1, for this database"), await script("Undo 2, for the other database")];
    await page.getByRole("button", { name: "Check the new tables" }).click();
    await expect(page.getByText("It does not work yet.")).toBeVisible();
    await expect(page.getByText(/^Run part 2 of the SQL/)).toBeVisible();
    await support.client.query(first);
    await crm.client.query(await script("Part 2, for this database"));
    await page.getByRole("button", { name: "Check the new tables" }).click();
    await expect(page.getByText("It works.")).toBeVisible();
    await expect(page.getByText("One row was read from 1 table.")).toBeVisible();
    await screenshot(page, "combine-databases-check");
    const size = page.viewportSize();
    await page.setViewportSize({ width: 390, height: 844 });
    await expect(page.getByText("It works.")).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390);
    await screenshot(page, "combine-databases-phone");
    await page.setViewportSize(size ?? { width: 1280, height: 720 });

    await page.getByRole("link", { name: "See the tables" }).click();
    await page.getByRole("treeitem", { name: "support", exact: true }).click();
    await page.getByRole("treeitem", { name: /^tickets/ }).click();
    const details = page.getByRole("complementary", { name: "Details" });
    await expect(details).toContainText("Shows public.tickets of the foreign server");
    await expect(details).toContainText(`Which is ${there} on ${sample.host}, port 5432`);
    await screenshot(page, "combine-databases-schema");

    await page.goto(`/questions/build?connection=${connection.id}`);
    await page.getByRole("combobox", { name: "Search tables" }).fill("customers");
    await page.getByRole("option", { name: /^customers/ }).click();
    await expect(page.getByText(/^3 rows in/)).toBeVisible();
    await page.getByRole("button", { name: "Add a table" }).click();
    await expect(page.getByText("Could belong together")).toBeVisible();
    await screenshot(page, "combine-databases-suggestion", { fullPage: false });
    await page.getByRole("option", { name: /Check that they mean the same/ }).click();
    await expect(page.getByLabel("Where customers")).toHaveValue("id");
    await expect(page.getByLabel("is the same as tickets")).toHaveValue("customer_id");
    await expect(page.getByText(/^4 rows in/)).toBeVisible();
    await expect(page.getByRole("gridcell", { name: "Late parcel" })).toBeVisible();
    await screenshot(page, "combine-databases-question");

    await crm.client.query(undo[0] ?? "");
    await support.client.query(undo[1] ?? "");
    // Neither the user there nor the owner of the tables here is left.
    const { rows } = await server.client.query("SELECT FROM pg_roles WHERE rolname LIKE $1", [
      `plotgres_%support_${id}%`,
    ]);
    expect(rows).toHaveLength(0);
  } finally {
    await server.client.query(`DROP DATABASE ${here} WITH (FORCE)`);
    await server.client.query(`DROP DATABASE ${there} WITH (FORCE)`);
    const { rows } = await server.client.query<{ rolname: string }>(
      "SELECT rolname FROM pg_roles WHERE rolname LIKE $1",
      [`plotgres_%support_${id}%`],
    );
    for (const { rolname } of rows) {
      await server.client.query(`DROP ROLE ${rolname}`);
    }
  }
});
