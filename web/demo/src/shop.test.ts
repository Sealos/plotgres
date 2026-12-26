import { PGlite } from "@electric-sql/pglite";
import { afterAll, beforeAll, expect, test } from "vitest";

import { shopFor } from "./shop";

let database: PGlite;
beforeAll(async () => { database = await PGlite.create(); }, 60_000);
afterAll(() => database.close());

/** How much more each country bought in the last month than in the one before, the largest first. */
async function growth(now: string, zone: string, browserZone = zone) {
  await database.exec(`DROP SCHEMA public CASCADE; CREATE SCHEMA public; DROP ROLE IF EXISTS plotgres_reader`);
  const moment = `timestamptz '${now}'`;
  const month = `date_trunc('month', ${moment}::timestamptz)`;
  await database.exec(shopFor(browserZone).replaceAll("now()", moment));
  await database.exec(`SET timezone = '${zone}'`); // As the connection, and not as the shop leaves it.
  const { rows } = await database.query<{ country: string; change: number }>(`
    SELECT country, (coalesce(sum(total) FILTER (WHERE ordered_at >= ${month} - interval '1 month'), 0)
      - coalesce(sum(total) FILTER (WHERE ordered_at < ${month} - interval '1 month'), 0))::float AS change
    FROM orders JOIN customers ON customers.id = customer_id
    WHERE status <> 'cancelled' AND ordered_at >= ${month} - interval '2 months' AND ordered_at < ${month}
    GROUP BY country ORDER BY change DESC`);
  return rows;
}

/** It is the first in the list of "What changed?", so nobody lost more either. */
function expectItaly(rows: { country: string; change: number }[]) {
  const others = rows.filter(({ country }) => country !== "Italy").map(({ change }) => Math.abs(change));
  expect(others).toHaveLength(5);
  expect(rows.find(({ country }) => country === "Italy")?.change).toBeGreaterThan(Math.max(...others));
}

// The first dashboard says so. December and January are the hardest, because everything else changes too.
test.each([
  ["2026-12-26 15:00+00", "UTC"], ["2027-01-01 00:30+00", "UTC"], ["2027-01-31 23:59+00", "UTC"], ["2027-02-10 09:00+00", "UTC"],
  ["2027-03-15 12:00+00", "UTC"], ["2027-07-01 06:00+00", "UTC"], ["2027-08-20 18:00+00", "UTC"], ["2027-09-30 12:00+00", "UTC"],
  // Where the month is another one than in UTC.
  ["2027-02-01 03:00+00", "America/New_York"], ["2027-04-30 20:00+00", "Asia/Tokyo"],
])("Italy grew the most last month, seen at %s in %s", async (now, zone) => {
  expectItaly(await growth(now, zone));
}, 60_000);

test("a time zone that PostgreSQL does not know is UTC for the shop as for the connection", async () => {
  expectItaly(await growth("2027-02-01 03:00+00", "UTC", "Mars/Olympus' Mons"));
}, 60_000);
