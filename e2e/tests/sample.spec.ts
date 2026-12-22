import { Client } from "pg";

import { sample } from "../environment.ts";
import { expect, test } from "../fixtures.ts";

async function connect(login: { user: string; password: string }) {
  const client = new Client({
    ...sample.local,
    ...login,
    database: sample.database,
    // The certificate was made for this run, so no authority vouches for it.
    ssl: { rejectUnauthorized: false },
  });
  await client.connect();
  return { client, [Symbol.asyncDispose]: () => client.end() };
}

test("the sample database has the data that other tests need", async () => {
  await using connection = await connect(sample.reader);
  const { client } = connection;
  const value = async (sql: string) => (await client.query<{ value: unknown }>(sql)).rows[0]?.value;

  expect(await value("SELECT count(*)::int AS value FROM events")).toBe(500_000);
  // All events of a session have the same customer, or none.
  expect(
    await value(`SELECT count(*)::int AS value FROM (
      SELECT FROM events GROUP BY session_id HAVING min(coalesce(customer_id, 0)) <> max(coalesce(customer_id, 0))
    ) AS mixed`),
  ).toBe(0);
  // Depends on most of the data, and must never change between runs.
  expect(await value("SELECT sum(revenue) AS value FROM monthly_sales")).toBe("8956547.49");
  expect(await value("SELECT max(ordered_at)::date::text AS value FROM orders")).toBe("2026-06-30");
  expect(await value(`SELECT count("希望日")::int AS value FROM "Kundenwünsche 2025"`)).toBe(80);
  expect(await value("SELECT count(*)::int AS value FROM pg_constraint WHERE contype = 'f' AND cardinality(conkey) > 1")).toBe(1);
  expect(await value("SELECT count(*)::int AS value FROM pg_constraint WHERE contype = 'f' AND conrelid = confrelid")).toBe(1);
});

test("the reader cannot write or read everything", async () => {
  await using connection = await connect(sample.reader);
  for (const sql of [
    "UPDATE products SET price = 1",
    "DELETE FROM events",
    "INSERT INTO warehouse.stock VALUES ('East', 1, 1)",
    "CREATE TABLE new_table ()",
    "CREATE TEMPORARY TABLE new_table ()",
    "SELECT * FROM salaries",
  ]) {
    await expect(connection.client.query(sql), sql).rejects.toMatchObject({ code: "42501" });
  }
});

test("the writer can write", async () => {
  await using connection = await connect(sample.writer);
  await connection.client.query("BEGIN");
  const { rowCount } = await connection.client.query("UPDATE products SET price = price WHERE id = 1");
  expect(rowCount).toBe(1);
  await connection.client.query("ROLLBACK");
});
